package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"riftsensei/internal/contracts"
	"riftsensei/internal/desktop"
	"riftsensei/internal/director"
	"riftsensei/internal/gamedata"
	"riftsensei/internal/riotclient"
	"riftsensei/internal/sandbox"
	"riftsensei/internal/server"
	"riftsensei/internal/store"
)

func main() {
	portFlag := flag.Int("port", 18765, "starting loopback port on 127.0.0.1")
	noOpenFlag := flag.Bool("no-open", false, "do not auto-open browser on startup")
	noWakeFlag := flag.Bool("no-wake", false, "do not wake an existing running instance")
	dataDirFlag := flag.String("data-dir", "", "optional override for ~/.riftsensei data directory")
	sandboxFlag := flag.Bool("sandbox", false, "force sandbox demo mode")
	consoleFlag := flag.Bool("console", false, "keep startup diagnostics concise for console inspection")
	flag.Parse()

	startPort := *portFlag
	maxPort := 18800
	if startPort > maxPort {
		maxPort = startPort + 35
	}

	// Skip single-instance wake when running isolated test/override instances.
	if !*noWakeFlag && !*noOpenFlag && *dataDirFlag == "" && *portFlag == 18765 && !*sandboxFlag {
		if desktop.TryWakeExistingInstance(startPort, maxPort, desktop.OpenBrowser) {
			return
		}
	}

	st, err := store.New(*dataDirFlag)
	if err != nil {
		log.Fatalf("init store failed: %v", err)
	}

	prefs := st.GetPreferences()

	dir := director.New()
	var (
		cfgPath     string
		matches     []contracts.MatchDetail
		initialMode = "sandbox"
	)

	// Always load built-in sandbox matches into the server registry (tagged Source="sandbox")
	// so offline mode works seamlessly and real matches cleanly supersede them once present.
	matches = append(matches, sandbox.LoadSandboxMatches()...)

	if !*sandboxFlag {
		cfgPath = director.DetectGameCfgWithCustom(prefs.GameCfgPath, prefs.LeagueInstallDir)
		if archived, lErr := st.ListMatches(); lErr == nil && len(archived) > 0 {
			for _, sum := range archived {
				if detail, dErr := st.LoadMatch(sum.MatchId); dErr == nil {
					if detail.Summary.Source == "" && !sandbox.IsSandboxMatch(detail.Summary) {
						detail.Summary.Source = "live"
					}
					matches = append(matches, detail)
				}
			}
		}
	}

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	var shutdownOnce sync.Once
	shutdownCh := make(chan struct{})
	triggerShutdown := func() {
		shutdownOnce.Do(func() {
			close(shutdownCh)
		})
	}

	var watcher *riotclient.Watcher
	var srv *server.Server

	if !*sandboxFlag {
		watcher = riotclient.NewWatcher(riotclient.WatcherConfig{
			DiscoverFn: func() (*riotclient.LCUAuth, error) {
				p := st.GetPreferences()
				return riotclient.DiscoverLCUWithCustomDir(p.LeagueInstallDir)
			},
			HistoryLimitFn: func() int {
				return st.GetPreferences().HistorySyncLimit
			},
			OnConnected: func(ctx context.Context, client *riotclient.Client) {
				if client == nil {
					return
				}
				if auth := client.Auth(); auth != nil {
					if rootDir := auth.RootInstallDir(); rootDir != "" {
						p := st.GetPreferences()
						_ = director.DetectGameCfgWithCustom(p.GameCfgPath, rootDir)
						if srv != nil {
							srv.SetDetectedInstallDir(rootDir)
						}
					}
				}
				syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_, _, _ = gamedata.SyncFromLCU(syncCtx, client.FetchLCUJSON)
				cancel()

				dir.SetReplayLauncher(func(gameId int64) error {
					if gameId <= 0 {
						return errors.New("invalid gameId")
					}
					lctx, lcancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer lcancel()
					return client.WatchReplay(lctx, gameId)
				})
			},
			OnInitialMatches: func(summaries []contracts.MatchSummary) {
				if srv == nil {
					return
				}
				srv.OnInitialLiveMatches(summaries)
			},
			OnStatusChanged: func(ws riotclient.WatcherStatus) {
				if srv == nil {
					return
				}
				var cl *riotclient.Client
				if watcher != nil {
					cl = watcher.Client()
				}
				srv.SetLCUState(ws.Connected, cl, ws.SgpServerID, ws.SummonerName)
			},
			OnMatchAdded: func(detail *contracts.MatchDetail) {
				if srv == nil || detail == nil {
					return
				}
				srv.OnNewLiveMatchFinished(*detail)
			},
		})
	}

	srv = server.New(server.Config{
		Store:         st,
		Director:      dir,
		Matches:       matches,
		Watcher:       watcher,
		WatcherActive: watcher != nil,
		ReplayCfgPath: cfgPath,
		ForceSandbox:  *sandboxFlag,
		ShutdownFn:    triggerShutdown,
	})

	if !*sandboxFlag {
		_ = srv.ScanLocalReplays()
		srv.StartBackgroundHydrator(appCtx)
	}

	if watcher != nil {
		watcher.Start(appCtx)
		if watcher.Status().Connected {
			initialMode = "live"
		}
	}

	go dir.StartLiveFollow(appCtx, func(sec float64, paused bool, speed float64) {
		srv.BroadcastEvent(contracts.LiveServerEvent{
			Type:        "director_playhead",
			PlayheadSec: sec,
			Playing:     !paused,
			Speed:       speed,
		})
	})

	ln, boundPort, err := server.ListenLoopback(startPort, maxPort)
	if err != nil {
		log.Fatalf("listen failed: %v", err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d", boundPort)
	srv.SetListenAddr(url)

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	if *consoleFlag {
		fmt.Printf("RiftSensei Studio listening at %s (mode=%s, cred=%s, watcher=%v)\n",
			url, initialMode, st.CredentialSource(), watcher != nil)
	} else {
		fmt.Printf("RiftSensei Studio listening at %s (mode=%s)\n", url, initialMode)
	}

	stopTray := desktop.StartTray(url, func() {
		desktop.OpenBrowser(url)
	}, triggerShutdown, func() {
		if srv != nil && !*sandboxFlag {
			go func() {
				_ = srv.SyncNow(appCtx)
			}()
		}
	})
	defer stopTray()

	if !*noOpenFlag && st.GetPreferences().OpenBrowserOnLaunch {
		go desktop.OpenBrowser(url)
	}

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case sig := <-stopCh:
		fmt.Printf("\nShutting down (%s)...\n", sig)
	case <-shutdownCh:
		fmt.Printf("\nShutting down (requested)...\n")
	case serveErr := <-errCh:
		if serveErr != nil {
			appCancel()
			if watcher != nil {
				watcher.Stop()
			}
			log.Fatalf("server error: %v", serveErr)
		}
		return
	}

	appCancel()
	if watcher != nil {
		watcher.Stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
