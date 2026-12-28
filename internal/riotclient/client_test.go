package riotclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"riftsensei/internal/contracts"
)

func TestSGPServersAndLookup(t *testing.T) {
	all := AllSGPServers()
	tencentCount := 0
	globalCount := 0
	for _, s := range all {
		if !strings.HasPrefix(s.MatchHistoryURL, "https://") {
			t.Fatalf("server %s must use https URL, got %q", s.ID, s.MatchHistoryURL)
		}
		if s.IsTencent {
			tencentCount++
		} else {
			globalCount++
		}
	}
	if tencentCount != 10 {
		t.Fatalf("expected 10 Tencent CN clusters, got %d", tencentCount)
	}
	if globalCount != 16 {
		t.Fatalf("expected 16 global servers, got %d", globalCount)
	}

	hn1, ok := SGPServerURL("TENCENT_HN1")
	if !ok || hn1 != "https://hn1-k8s-sgp.lol.qq.com:21019" {
		t.Fatalf("unexpected TENCENT_HN1 URL: %q (ok=%v)", hn1, ok)
	}

	cases := []struct {
		region   string
		platform string
		want     string
	}{
		{"TENCENT", "HN1", "TENCENT_HN1"},
		{"tencent", "hn10", "TENCENT_HN10"},
		{"TENCENT", "TJ100", "TENCENT_TJ100"},
		{"TENCENT", "TJ101", "TENCENT_TJ101"},
		{"TENCENT", "NJ100", "TENCENT_NJ100"},
		{"TENCENT", "GZ100", "TENCENT_GZ100"},
		{"TENCENT", "CQ100", "TENCENT_CQ100"},
		{"TENCENT", "BGP2", "TENCENT_BGP2"},
		{"TENCENT", "PBE", "TENCENT_PBE"},
		{"TENCENT", "PREPBE", "TENCENT_PREPBE"},
		{"", "BGP2", "TENCENT_BGP2"},
		{"TENCENT_HN1", "", "TENCENT_HN1"},
		{"KR", "KR", "KR"},
		{"EUW", "EUW1", "EUW"},
		{"", "EUW1", "EUW"},
		{"NA", "NA1", "NA1"},
		{"JP", "JP1", "JP"},
		{"", "TW2", "TW2"},
		{"", "SG2", "SG2"},
		{"", "PH2", "PH2"},
		{"", "VN2", "VN2"},
		{"", "TH2", "TH2"},
		{"BR", "BR1", "BR1"},
		{"OCE", "OC1", "OC1"},
		{"TR", "TR1", "TR1"},
		{"LAN", "LA1", "LA1"},
		{"LAS", "LA2", "LA2"},
		{"RU", "RU", "RU"},
		{"PBE", "PBE1", "PBE"},
		{"UNKNOWN", "FOO99", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		got := GetSgpServerId(tc.region, tc.platform)
		if got != tc.want {
			t.Errorf("GetSgpServerId(%q, %q) = %q, want %q", tc.region, tc.platform, got, tc.want)
		}
	}
}

func TestParseLockfileAndDiscovery(t *testing.T) {
	auth, err := ParseLockfile("\ufeffLeagueClient:12345:54321:secret_tok-123:https\r\n")
	if err != nil {
		t.Fatalf("ParseLockfile failed: %v", err)
	}
	if auth.ProcessName != "LeagueClient" || auth.PID != 12345 || auth.Port != 54321 || auth.Token != "secret_tok-123" || auth.Protocol != "https" {
		t.Fatalf("unexpected parsed lockfile auth: %+v", auth)
	}
	if auth.BaseURL != "https://127.0.0.1:54321" {
		t.Fatalf("unexpected base URL: %q", auth.BaseURL)
	}

	invalidCases := []string{
		"",
		"only:three:fields",
		"LeagueClient:notapid:54321:tok:https",
		"LeagueClient:100:99999:tok:https",
		"LeagueClient:100:54321::https",
		"LeagueClient:100:54321:tok:ftp",
	}
	for _, bad := range invalidCases {
		if _, err := ParseLockfile(bad); err == nil {
			t.Errorf("expected error for invalid lockfile %q", bad)
		}
	}

	cmd := `"D:\WeGameApps\英雄联盟\LeagueClient\LeagueClientUx.exe" "--install-directory=D:\WeGameApps\英雄联盟\LeagueClient" --app-port=51234 --remoting-auth-token=WinToken_ABC --app-pid=8888`
	cmdAuth, err := ParseCommandLineAuth(cmd)
	if err != nil {
		t.Fatalf("ParseCommandLineAuth failed: %v", err)
	}
	if cmdAuth.Port != 51234 || cmdAuth.Token != "WinToken_ABC" || cmdAuth.PID != 8888 || cmdAuth.Source != "cmdline" {
		t.Fatalf("unexpected cmdline auth: %+v", cmdAuth)
	}
	if cmdAuth.InstallDir != `D:\WeGameApps\英雄联盟\LeagueClient` {
		t.Fatalf("unexpected install dir: %q", cmdAuth.InstallDir)
	}

	cmdWithSpaces := `"C:\Program Files\Riot Games\LeagueClientUx.exe" "--install-directory=C:\Program Files\Riot Games\League of Legends" --app-port=52000 --remoting-auth-token=SpaceTok`
	cmdAuth2, err := ParseCommandLineAuth(cmdWithSpaces)
	if err != nil || cmdAuth2.InstallDir != `C:\Program Files\Riot Games\League of Legends` {
		t.Fatalf("expected spaced install dir parsed cleanly, got %+v err=%v", cmdAuth2, err)
	}

	dir := t.TempDir()
	missingPath := filepath.Join(dir, "missing-lockfile")
	if _, err := DiscoverLCUWithPaths([]string{missingPath}); !errors.Is(err, ErrLCUNotFound) {
		t.Fatalf("expected ErrLCUNotFound, got %v", err)
	}

	validPath := filepath.Join(dir, "lockfile")
	if err := os.WriteFile(validPath, []byte("LeagueClient:999:41000:abc123:https"), 0600); err != nil {
		t.Fatal(err)
	}
	found, err := DiscoverLCUWithPaths([]string{missingPath, validPath})
	if err != nil {
		t.Fatalf("DiscoverLCUWithPaths failed: %v", err)
	}
	if found.Port != 41000 || found.LockfilePath != validPath || found.InstallDir != dir {
		t.Fatalf("unexpected discovered auth: %+v", found)
	}
}

func TestLoopbackAndStrictTLSEnforcement(t *testing.T) {
	// LCU client must refuse non-loopback hosts.
	remoteLCU := NewClient(&LCUAuth{
		Port:     443,
		Token:    "tok",
		Protocol: "https",
		BaseURL:  "https://example.com:443",
	})
	if _, err := remoteLCU.GetCurrentSummoner(context.Background()); !errors.Is(err, ErrNonLoopbackLCU) {
		t.Fatalf("expected ErrNonLoopbackLCU for non-loopback LCU host, got %v", err)
	}

	// Default SGP client must strictly reject self-signed TLS certs.
	selfSignedSGP := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"games":[]}`))
	}))
	defer selfSignedSGP.Close()

	lcuSrv := newMockLCUServer(t, "test-token", "puuid-1", "TENCENT", "HN10", 2624121701, false)
	defer lcuSrv.Close()

	u, _ := url.Parse(lcuSrv.URL)
	port, _ := strconv.Atoi(u.Port())
	c := NewClient(&LCUAuth{
		Port:     port,
		Token:    "test-token",
		Protocol: "https",
		BaseURL:  lcuSrv.URL,
	},
		WithLCUHTTPClient(lcuSrv.Client()),
		WithSGPBaseURL(selfSignedSGP.URL),
		WithSGPServerID("TENCENT_HN10"),
		WithTimeout(3*time.Second),
	)
	if _, err := c.FetchSGPSummary(context.Background(), "puuid-1", 0, 5, ""); err == nil {
		t.Fatal("expected strict SGP client to reject self-signed TLS certificate")
	}
}

func TestSGPSuccessAndFallbackToLCU(t *testing.T) {
	ctx := context.Background()
	const gameID int64 = 2624121701
	const puuid = "player-puuid-1"

	// Case 1: SGP succeeds with Bearer token.
	var gotAuthHeader string
	sgpOK := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/match-history-query/v1/products/lol/player/"+puuid+"/SUMMARY"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"games": []any{sampleSGPGameEnvelope(gameID, puuid)},
			})
		case r.URL.Path == "/match-history-query/v1/products/lol/HN10_2624121701/DETAILS":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"game":     sampleLCUGameJSON(gameID, puuid),
				"timeline": sampleLCUTimelineJSON(),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer sgpOK.Close()

	lcuSrv := newMockLCUServer(t, "lcu-secret", puuid, "TENCENT", "HN10", gameID, true)
	defer lcuSrv.Close()

	lcuURL, _ := url.Parse(lcuSrv.URL)
	lcuPort, _ := strconv.Atoi(lcuURL.Port())
	client := NewClient(&LCUAuth{
		Port:     lcuPort,
		Token:    "lcu-secret",
		Protocol: "https",
		BaseURL:  lcuSrv.URL,
	},
		WithLCUHTTPClient(lcuSrv.Client()),
		WithSGPHTTPClient(sgpOK.Client()),
		WithSGPBaseURL(sgpOK.URL),
	)

	// Verify summoner, entitlements, league-session-token, and region detection.
	sum, err := client.GetCurrentSummoner(ctx)
	if err != nil || sum.PUUID != puuid || sum.Name() != "RiftHero#CN1" {
		t.Fatalf("unexpected summoner: %+v err=%v", sum, err)
	}
	ent, err := client.GetEntitlementsToken(ctx)
	if err != nil || ent.AccessToken != "ent-access-token" {
		t.Fatalf("unexpected entitlements: %+v err=%v", ent, err)
	}
	lst, err := client.GetLeagueSessionToken(ctx)
	if err != nil || lst != "session-jwt-xyz" {
		t.Fatalf("unexpected league session token: %q err=%v", lst, err)
	}
	reg, plat, err := client.GetRegionLocale(ctx)
	if err != nil || reg != "TENCENT" || plat != "HN10" || client.SgpServerID() != "TENCENT_HN10" {
		t.Fatalf("unexpected region detection: reg=%q plat=%q sgp=%q err=%v", reg, plat, client.SgpServerID(), err)
	}

	matches, source, err := client.ListMatches(ctx, 0, 10)
	if err != nil {
		t.Fatalf("ListMatches (SGP) failed: %v", err)
	}
	if source != "sgp" || len(matches) != 1 || matches[0].MatchId != "HN10_2624121701" {
		t.Fatalf("unexpected SGP ListMatches result: source=%q matches=%+v", source, matches)
	}
	if gotAuthHeader != "Bearer session-jwt-xyz" {
		t.Fatalf("expected Bearer session token header, got %q", gotAuthHeader)
	}

	detail, source, err := client.GetMatchDetail(ctx, gameID, "")
	if err != nil {
		t.Fatalf("GetMatchDetail (SGP) failed: %v", err)
	}
	if source != "sgp" || detail.Summary.FocalChampionKey != "Chogath" {
		t.Fatalf("unexpected SGP detail: source=%q summary=%+v", source, detail.Summary)
	}

	// Verify replay helpers.
	if err := client.DownloadReplay(ctx, gameID); err != nil {
		t.Fatalf("DownloadReplay failed: %v", err)
	}
	if err := client.WatchReplay(ctx, gameID); err != nil {
		t.Fatalf("WatchReplay failed: %v", err)
	}
	meta, err := client.GetReplayMetadata(ctx, gameID)
	if err != nil || meta.State != "found" {
		t.Fatalf("GetReplayMetadata unexpected: %+v err=%v", meta, err)
	}

	// Case 2: SGP returns HTTP 503 -> seamless fallback to LCU.
	sgpDown := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
	}))
	defer sgpDown.Close()

	fallbackClient := NewClient(&LCUAuth{
		Port:     lcuPort,
		Token:    "lcu-secret",
		Protocol: "https",
		BaseURL:  lcuSrv.URL,
	},
		WithLCUHTTPClient(lcuSrv.Client()),
		WithSGPHTTPClient(sgpDown.Client()),
		WithSGPBaseURL(sgpDown.URL),
		WithSGPServerID("TENCENT_HN10"),
	)

	matches, source, err = fallbackClient.ListMatches(ctx, 0, 10)
	if err != nil {
		t.Fatalf("ListMatches (LCU fallback) failed: %v", err)
	}
	if source != "lcu" || len(matches) != 1 || matches[0].GameId != gameID {
		t.Fatalf("unexpected LCU fallback matches: source=%q matches=%+v", source, matches)
	}

	detail, source, err = fallbackClient.GetMatchDetail(ctx, gameID, "HN10_2624121701")
	if err != nil {
		t.Fatalf("GetMatchDetail (LCU fallback) failed: %v", err)
	}
	if source != "lcu" || len(detail.Samples) == 0 {
		t.Fatalf("unexpected LCU fallback detail: source=%q samples=%d", source, len(detail.Samples))
	}
}

func TestNormalize10sLinearInterpolationAndEvents(t *testing.T) {
	gameRaw, _ := json.Marshal(sampleLCUGameJSON(2624121701, "player-puuid-1"))
	tlRaw, _ := json.Marshal(sampleLCUTimelineJSON())

	detail, err := NormalizeSGPOrLCU(gameRaw, tlRaw, "player-puuid-1", "TENCENT_HN10")
	if err != nil {
		t.Fatalf("NormalizeSGPOrLCU failed: %v", err)
	}

	// 180s match -> exact 19 samples: 0, 10, 20, ..., 180.
	if len(detail.Samples) != 19 {
		t.Fatalf("expected 19 10s samples for 180s game, got %d", len(detail.Samples))
	}
	for i, s := range detail.Samples {
		if s.TimestampSec != i*10 {
			t.Fatalf("sample[%d].TimestampSec = %d, want %d", i, s.TimestampSec, i*10)
		}
		if s.WpPct < 3.0 || s.WpPct > 97.0 {
			t.Fatalf("sample[%d].WpPct out of bounds: %v", i, s.WpPct)
		}
	}

	// Check exact midpoint linear interpolation at t=30s between frame 0 (0ms) and frame 1 (60000ms) for participant 1.
	p1At30 := findParticipantSample(t, detail.Samples[3], 1)
	if math.Abs(p1At30.X-3000) > 1.0 || math.Abs(p1At30.Y-3000) > 1.0 {
		t.Fatalf("expected p1 interpolated pos (3000,3000) at t=30s, got (%.1f, %.1f)", p1At30.X, p1At30.Y)
	}
	if p1At30.TotalGold != 800 || p1At30.UnspentGold != 450 || p1At30.Cs != 12 {
		t.Fatalf("unexpected p1 interpolated economy at t=30s: %+v", p1At30)
	}

	// Check death-hold at t=90s after participant 2 dies at t=85s at (7200, 7100): must stay dead at kill spot.
	p2At90 := findParticipantSample(t, detail.Samples[9], 2)
	if p2At90.Alive || p2At90.HpPct != 0 {
		t.Fatalf("expected p2 dead at t=90s, got alive=%v hpPct=%.1f", p2At90.Alive, p2At90.HpPct)
	}
	if math.Abs(p2At90.X-7200) > 1.0 || math.Abs(p2At90.Y-7100) > 1.0 {
		t.Fatalf("expected p2 corpse held at (7200,7100), got (%.1f, %.1f)", p2At90.X, p2At90.Y)
	}

	// Check cumulative objectives at t=180s.
	final := detail.Samples[len(detail.Samples)-1]
	if final.BlueGrubs != 3 || final.RedTowers != 10 || final.BlueDragons != 1 || final.BaronSide != "blue" {
		t.Fatalf("unexpected objective state at 180s: %+v", final)
	}

	// Check ItemEvent + ITEM_UNDO handling for participant 1: bought 1001, bought 3047, undid 1001 -> only 3047 remains.
	var p1Items []int
	for _, p := range detail.Participants {
		if p.ParticipantId == 1 {
			for _, ie := range p.ItemEvents {
				p1Items = append(p1Items, ie.ItemId)
			}
		}
	}
	if len(p1Items) != 1 || p1Items[0] != 3047 {
		t.Fatalf("expected participant 1 ItemEvents [3047] after undo, got %v", p1Items)
	}

	// Ensure non-nil empty slices for Pivots and AuditMarks.
	if detail.Pivots == nil || detail.AuditMarks == nil {
		t.Fatal("expected non-nil empty slices for Pivots and AuditMarks")
	}

	// Check millisecond duration normalization (>10000).
	msGame := sampleLCUGameJSON(2624121701, "player-puuid-1")
	msGame["gameDuration"] = 180000
	msRaw, _ := json.Marshal(msGame)
	msDetail, err := NormalizeSGPOrLCU(msRaw, tlRaw, "player-puuid-1", "TENCENT_HN10")
	if err != nil {
		t.Fatalf("NormalizeSGPOrLCU ms duration failed: %v", err)
	}
	if msDetail.Summary.DurationSec != 180 {
		t.Fatalf("expected DurationSec 180 from 180000ms, got %d", msDetail.Summary.DurationSec)
	}
}

func findParticipantSample(t *testing.T, ts contracts.TimelineSample, pid int) contracts.ParticipantSample {
	t.Helper()
	for _, p := range ts.Participants {
		if p.ParticipantId == pid {
			return p
		}
	}
	t.Fatalf("participant %d not found at t=%d", pid, ts.TimestampSec)
	return contracts.ParticipantSample{}
}

func newMockLCUServer(t *testing.T, token, puuid, region, platform string, gameID int64, wrappedSessionToken bool) *httptest.Server {
	t.Helper()
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("riot:"+token))

	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != wantAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/lol-summoner/v1/current-summoner":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"summonerId": 1001,
				"puuid":      puuid,
				"gameName":   "RiftHero",
				"tagLine":    "CN1",
			})
		case "/entitlements/v1/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accessToken": "ent-access-token",
				"token":       "ent-id-token",
			})
		case "/lol-league-session/v1/league-session-token":
			if wrappedSessionToken {
				_ = json.NewEncoder(w).Encode(map[string]any{"token": "session-jwt-xyz"})
			} else {
				_ = json.NewEncoder(w).Encode("session-jwt-xyz")
			}
		case "/lol-rso-auth/v1/authorization":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"region":            region,
				"currentPlatformId": platform,
			})
		case "/lol-match-history/v1/products/lol/current-summoner/matches":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"games": map[string]any{
					"games": []any{sampleLCUGameJSON(gameID, puuid)},
				},
			})
		case "/lol-match-history/v1/games/" + strconv.FormatInt(gameID, 10):
			_ = json.NewEncoder(w).Encode(sampleLCUGameJSON(gameID, puuid))
		case "/lol-match-history/v1/game-timelines/" + strconv.FormatInt(gameID, 10):
			_ = json.NewEncoder(w).Encode(sampleLCUTimelineJSON())
		case "/lol-replays/v1/rofls/" + strconv.FormatInt(gameID, 10) + "/download":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/lol-replays/v1/rofls/" + strconv.FormatInt(gameID, 10) + "/watch":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/lol-replays/v1/metadata/" + strconv.FormatInt(gameID, 10):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"gameId":           gameID,
				"state":            "found",
				"downloadProgress": 100,
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func sampleSGPGameEnvelope(gameID int64, puuid string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{
			"matchId":      "HN10_" + strconv.FormatInt(gameID, 10),
			"participants": []string{puuid, "opp-puuid-2"},
		},
		"json": sampleLCUGameJSON(gameID, puuid),
	}
}

func sampleLCUGameJSON(gameID int64, puuid string) map[string]any {
	return map[string]any{
		"gameId":       gameID,
		"platformId":   "HN10",
		"gameCreation": int64(1766899200000),
		"gameDuration": 180,
		"gameVersion":  "26.24.1.512",
		"queueId":      420,
		"participantIdentities": []any{
			map[string]any{
				"participantId": 1,
				"player":        map[string]any{"puuid": puuid, "summonerName": "RiftHero"},
			},
			map[string]any{
				"participantId": 2,
				"player":        map[string]any{"puuid": "opp-puuid-2", "summonerName": "EnemyJG"},
			},
		},
		"participants": []any{
			map[string]any{
				"participantId": 1,
				"teamId":        100,
				"championId":    31,
				"championName":  "Chogath",
				"teamPosition":  "JUNGLE",
				"stats":         map[string]any{"win": true, "kills": 3, "deaths": 0, "assists": 2},
			},
			map[string]any{
				"participantId": 2,
				"teamId":        200,
				"championId":    56,
				"championName":  "Nocturne",
				"teamPosition":  "JUNGLE",
				"stats":         map[string]any{"win": false, "kills": 0, "deaths": 3, "assists": 0},
			},
		},
	}
}

func sampleLCUTimelineJSON() map[string]any {
	return map[string]any{
		"frames": []any{
			map[string]any{
				"timestamp": 0,
				"participantFrames": map[string]any{
					"1": map[string]any{
						"participantId":       1,
						"position":            map[string]any{"x": 1000, "y": 1000},
						"level":               1,
						"totalGold":           500,
						"currentGold":         500,
						"minionsKilled":       0,
						"jungleMinionsKilled": 0,
					},
					"2": map[string]any{
						"participantId":       2,
						"position":            map[string]any{"x": 14000, "y": 14000},
						"level":               1,
						"totalGold":           500,
						"currentGold":         500,
						"minionsKilled":       0,
						"jungleMinionsKilled": 0,
					},
				},
				"events": []any{},
			},
			map[string]any{
				"timestamp": 60000,
				"participantFrames": map[string]any{
					"1": map[string]any{
						"participantId":       1,
						"position":            map[string]any{"x": 5000, "y": 5000},
						"level":               2,
						"totalGold":           1100,
						"currentGold":         400,
						"minionsKilled":       4,
						"jungleMinionsKilled": 20,
					},
					"2": map[string]any{
						"participantId":       2,
						"position":            map[string]any{"x": 8000, "y": 8000},
						"level":               2,
						"totalGold":           900,
						"currentGold":         300,
						"minionsKilled":       2,
						"jungleMinionsKilled": 16,
					},
				},
				"events": []any{
					map[string]any{"timestamp": 45000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 1001},
					map[string]any{"timestamp": 48000, "type": "ITEM_UNDO", "participantId": 1, "beforeId": 1001, "afterId": 0},
					map[string]any{"timestamp": 50000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 3047},
				},
			},
			map[string]any{
				"timestamp": 120000,
				"participantFrames": map[string]any{
					"1": map[string]any{
						"participantId":       1,
						"position":            map[string]any{"x": 7000, "y": 7000},
						"level":               4,
						"totalGold":           2100,
						"currentGold":         200,
						"minionsKilled":       8,
						"jungleMinionsKilled": 36,
					},
					"2": map[string]any{
						"participantId":       2,
						"position":            map[string]any{"x": 14600, "y": 14600},
						"level":               3,
						"totalGold":           1400,
						"currentGold":         500,
						"minionsKilled":       4,
						"jungleMinionsKilled": 22,
					},
				},
				"events": []any{
					map[string]any{
						"timestamp":    85000,
						"type":         "CHAMPION_KILL",
						"killerId":     1,
						"victimId":     2,
						"position":     map[string]any{"x": 7200, "y": 7100},
						"assistingIds": []int{},
					},
					map[string]any{
						"timestamp":   100000,
						"type":        "ELITE_MONSTER_KILL",
						"killerId":    1,
						"monsterType": "HORDE",
						"position":    map[string]any{"x": 4950, "y": 10350},
					},
					map[string]any{
						"timestamp":   102000,
						"type":        "ELITE_MONSTER_KILL",
						"killerId":    1,
						"monsterType": "HORDE",
						"position":    map[string]any{"x": 4950, "y": 10350},
					},
					map[string]any{
						"timestamp":   104000,
						"type":        "ELITE_MONSTER_KILL",
						"killerId":    1,
						"monsterType": "HORDE",
						"position":    map[string]any{"x": 4950, "y": 10350},
					},
				},
			},
			map[string]any{
				"timestamp": 180000,
				"participantFrames": map[string]any{
					"1": map[string]any{
						"participantId":       1,
						"position":            map[string]any{"x": 10000, "y": 4500},
						"level":               6,
						"totalGold":           3400,
						"currentGold":         800,
						"minionsKilled":       12,
						"jungleMinionsKilled": 52,
					},
					"2": map[string]any{
						"participantId":       2,
						"position":            map[string]any{"x": 12000, "y": 12000},
						"level":               5,
						"totalGold":           2300,
						"currentGold":         600,
						"minionsKilled":       8,
						"jungleMinionsKilled": 32,
					},
				},
				"events": []any{
					map[string]any{
						"timestamp":    140000,
						"type":         "BUILDING_KILL",
						"buildingType": "TOWER_BUILDING",
						"killerId":     1,
						"teamId":       200,
						"position":     map[string]any{"x": 10481, "y": 13650},
					},
					map[string]any{
						"timestamp":   155000,
						"type":        "ELITE_MONSTER_KILL",
						"killerId":    1,
						"monsterType": "DRAGON",
						"position":    map[string]any{"x": 9866, "y": 4414},
					},
					map[string]any{
						"timestamp":   165000,
						"type":        "ELITE_MONSTER_KILL",
						"killerId":    1,
						"monsterType": "BARON_NASHOR",
						"position":    map[string]any{"x": 4950, "y": 10350},
					},
				},
			},
		},
	}
}

func TestTrajectoryEventAnchorsAndTerrainBend(t *testing.T) {
	// 1. Long segment crossing Baron pit back wall (4550, 10850, r=580) must arc away from wall center.
	anchors := []AnchorPoint{
		{TimeSec: 0, X: 3000, Y: 10850},
		{TimeSec: 60, X: 6500, Y: 10850},
	}
	mx, my, ok := SampleTrajectory(anchors, 30)
	if !ok {
		t.Fatal("expected valid trajectory sample")
	}
	distToBlocker := math.Hypot(mx-4550, my-10850)
	if distToBlocker < 250 {
		t.Fatalf("expected terrain bend away from Baron back wall (4550,10850), got midpoint (%.1f, %.1f) dist=%.1f", mx, my, distToBlocker)
	}

	// 2. Event anchor pulls champion through a WARD_PLACED coordinate between 60s frames.
	frames := []rawFrame{
		{
			Timestamp: 0,
			ParticipantFrames: map[string]rawParticipantFrame{
				"1": {ParticipantID: 1, Position: &rawPosition{X: 2000, Y: 2000}, Level: 1},
			},
		},
		{
			Timestamp: 60000,
			ParticipantFrames: map[string]rawParticipantFrame{
				"1": {ParticipantID: 1, Position: &rawPosition{X: 2500, Y: 2500}, Level: 2},
			},
		},
	}
	events := []contracts.MatchEvent{
		{Id: "ward_30", TimestampSec: 30, Type: "WARD", Side: "blue", ActorId: 1, X: 6800, Y: 4200},
	}
	participants := []contracts.ParticipantInfo{
		{ParticipantId: 1, Side: "blue", ChampionKey: "Chogath", ChampionCn: "科加斯"},
	}
	tracks := BuildEventAnchors(frames, events, participants, map[int]string{1: "blue"}, nil)
	wx, wy, ok := SampleTrajectory(tracks[1], 30)
	if !ok {
		t.Fatal("expected sample at ward anchor")
	}
	if math.Abs(wx-6800) > 5 || math.Abs(wy-4200) > 5 {
		t.Fatalf("expected champion anchored at ward (6800,4200) at t=30s, got (%.1f, %.1f)", wx, wy)
	}
}

func TestEnsureReplayDownloadedFlow(t *testing.T) {
	const gameID int64 = 987654
	var metaCalls int32
	var downloadCalls int32
	var watchCalls int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/lol-replays/v1/metadata/" + strconv.FormatInt(gameID, 10):
			n := atomic.AddInt32(&metaCalls, 1)
			switch n {
			case 1:
				_ = json.NewEncoder(w).Encode(map[string]any{"gameId": gameID, "state": "download", "downloadProgress": 0})
			case 2:
				_ = json.NewEncoder(w).Encode(map[string]any{"gameId": gameID, "state": "downloading", "downloadProgress": 55})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"gameId": gameID, "state": "found", "downloadProgress": 100})
			}
		case "/lol-replays/v1/rofls/" + strconv.FormatInt(gameID, 10) + "/download":
			atomic.AddInt32(&downloadCalls, 1)
			w.WriteHeader(http.StatusNoContent)
		case "/lol-replays/v1/rofls/" + strconv.FormatInt(gameID, 10) + "/watch":
			atomic.AddInt32(&watchCalls, 1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client := NewClient(&LCUAuth{Port: port, Token: "tok", Protocol: "https", BaseURL: srv.URL},
		WithLCUHTTPClient(srv.Client()),
		WithReplayPollInterval(10*time.Millisecond),
	)

	var pcts []int
	if err := client.EnsureReplayDownloaded(context.Background(), gameID, func(pct int) {
		pcts = append(pcts, pct)
	}); err != nil {
		t.Fatalf("EnsureReplayDownloaded failed: %v", err)
	}
	if atomic.LoadInt32(&downloadCalls) != 1 || atomic.LoadInt32(&watchCalls) != 1 {
		t.Fatalf("expected 1 download + 1 watch call, got download=%d watch=%d", downloadCalls, watchCalls)
	}
	if len(pcts) < 2 || pcts[len(pcts)-1] != 100 {
		t.Fatalf("expected progress updates ending at 100, got %v", pcts)
	}
}

func TestWatcherLifecycleAndInProgressSleep(t *testing.T) {
	var (
		mu             sync.Mutex
		lcuOnline      bool
		phase          = "Lobby"
		matches        = []map[string]any{sampleLCUGameJSON(1001, "puuid-w")}
		historyCalls   int32
		connectedCalls int32
		statuses       []WatcherStatus
		addedMatches   []int64
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		online := lcuOnline
		curPhase := phase
		curMatches := append([]map[string]any(nil), matches...)
		mu.Unlock()

		if !online {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/lol-gameflow/v1/gameflow-phase":
			_ = json.NewEncoder(w).Encode(curPhase)
		case "/lol-summoner/v1/current-summoner":
			_ = json.NewEncoder(w).Encode(map[string]any{"puuid": "puuid-w", "gameName": "Sensei", "tagLine": "CN1"})
		case "/lol-rso-auth/v1/authorization":
			_ = json.NewEncoder(w).Encode(map[string]any{"region": "TENCENT", "currentPlatformId": "HN10"})
		case "/lol-match-history/v1/products/lol/current-summoner/matches":
			atomic.AddInt32(&historyCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{"games": map[string]any{"games": curMatches}})
		case "/lol-match-history/v1/games/1002":
			_ = json.NewEncoder(w).Encode(sampleLCUGameJSON(1002, "puuid-w"))
		case "/lol-match-history/v1/game-timelines/1002":
			_ = json.NewEncoder(w).Encode(sampleLCUTimelineJSON())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	ctx := context.Background()

	w := NewWatcher(WatcherConfig{
		PollInterval:        time.Hour,
		IdleRefreshInterval: time.Hour,
		DiscoverFn: func() (*LCUAuth, error) {
			mu.Lock()
			online := lcuOnline
			mu.Unlock()
			if !online {
				return nil, ErrLCUNotFound
			}
			return &LCUAuth{Port: port, Token: "tok", Protocol: "https", BaseURL: srv.URL}, nil
		},
		ClientFactory: func(auth *LCUAuth) *Client {
			return NewClient(auth, WithLCUHTTPClient(srv.Client()))
		},
		OnConnected: func(_ context.Context, _ *Client) {
			atomic.AddInt32(&connectedCalls, 1)
		},
		OnStatusChanged: func(s WatcherStatus) {
			mu.Lock()
			statuses = append(statuses, s)
			mu.Unlock()
		},
		OnMatchAdded: func(d *contracts.MatchDetail) {
			mu.Lock()
			addedMatches = append(addedMatches, d.Summary.GameId)
			mu.Unlock()
		},
	})

	// 1. Offline initially.
	w.Step(ctx)
	if w.Status().Connected {
		t.Fatal("expected watcher offline initially")
	}

	// 2. Client launches -> auto-connects and seeds game 1001 without emitting OnMatchAdded.
	mu.Lock()
	lcuOnline = true
	mu.Unlock()
	w.Step(ctx)
	if !w.Status().Connected || atomic.LoadInt32(&connectedCalls) != 1 {
		t.Fatalf("expected watcher connected once, status=%+v connectedCalls=%d", w.Status(), connectedCalls)
	}
	if len(addedMatches) != 0 {
		t.Fatalf("seeded historical match must not trigger OnMatchAdded, got %v", addedMatches)
	}

	// 3. InProgress phase -> sleeps quietly (zero match-history calls!).
	beforeInGame := atomic.LoadInt32(&historyCalls)
	mu.Lock()
	phase = "InProgress"
	mu.Unlock()
	w.Step(ctx)
	w.Step(ctx)
	if atomic.LoadInt32(&historyCalls) != beforeInGame {
		t.Fatalf("expected zero match-history polls during InProgress, got +%d", atomic.LoadInt32(&historyCalls)-beforeInGame)
	}

	// 4. EndOfGame -> auto-fetches newly finished game 1002 and emits OnMatchAdded.
	mu.Lock()
	phase = "EndOfGame"
	matches = append([]map[string]any{sampleLCUGameJSON(1002, "puuid-w")}, matches...)
	mu.Unlock()
	w.Step(ctx)
	mu.Lock()
	gotAdded := append([]int64(nil), addedMatches...)
	mu.Unlock()
	if len(gotAdded) != 1 || gotAdded[0] != 1002 {
		t.Fatalf("expected OnMatchAdded([1002]) after EndOfGame, got %v", gotAdded)
	}

	// 5. Client closes -> cleanly disconnects.
	mu.Lock()
	lcuOnline = false
	mu.Unlock()
	w.Step(ctx)
	if w.Status().Connected {
		t.Fatal("expected watcher disconnected after LCU shutdown")
	}
	if len(statuses) < 4 {
		t.Fatalf("expected multiple status transitions, got %+v", statuses)
	}
}

func TestGamedataIntegrationAndRecipeInventory(t *testing.T) {
	gameRaw, _ := json.Marshal(map[string]any{
		"gameId":       int64(777001),
		"platformId":   "HN10",
		"gameDuration": 120,
		"queueId":      420,
		"participants": []any{
			map[string]any{"participantId": 1, "teamId": 100, "championId": 799, "championName": "ambessa", "teamPosition": "TOP", "puuid": "p-ambessa", "win": true},
			map[string]any{"participantId": 2, "teamId": 200, "championId": 800, "championName": "mel", "teamPosition": "MIDDLE", "puuid": "p-mel", "win": false},
		},
	})
	tlRaw, _ := json.Marshal(map[string]any{
		"frames": []any{
			map[string]any{
				"timestamp": 0,
				"participantFrames": map[string]any{
					"1": map[string]any{"participantId": 1, "position": map[string]any{"x": 1000, "y": 1000}, "level": 1},
					"2": map[string]any{"participantId": 2, "position": map[string]any{"x": 14000, "y": 14000}, "level": 1},
				},
				"events": []any{
					map[string]any{"timestamp": 20000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 1028}, // Ruby Crystal
					map[string]any{"timestamp": 30000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 1011}, // Giant's Belt
					map[string]any{"timestamp": 40000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 3801}, // Crystalline Bracer
				},
			},
			map[string]any{
				"timestamp": 120000,
				"participantFrames": map[string]any{
					"1": map[string]any{"participantId": 1, "position": map[string]any{"x": 2000, "y": 12000}, "level": 6},
					"2": map[string]any{"participantId": 2, "position": map[string]any{"x": 7500, "y": 7500}, "level": 6},
				},
				"events": []any{
					map[string]any{"timestamp": 90000, "type": "ITEM_PURCHASED", "participantId": 1, "itemId": 3084}, // Heartsteel
				},
			},
		},
	})

	detail, err := NormalizeSGPOrLCU(gameRaw, tlRaw, "p-ambessa", "TENCENT_HN10")
	if err != nil {
		t.Fatalf("NormalizeSGPOrLCU failed: %v", err)
	}
	if detail.Participants[0].ChampionKey != "Ambessa" || detail.Participants[0].ChampionCn != "安蓓萨" {
		t.Fatalf("expected Ambessa/安蓓萨 from gamedata, got %s/%s", detail.Participants[0].ChampionKey, detail.Participants[0].ChampionCn)
	}
	if detail.Participants[1].ChampionKey != "Mel" || detail.Participants[1].ChampionCn != "梅尔" {
		t.Fatalf("expected Mel/梅尔 from gamedata, got %s/%s", detail.Participants[1].ChampionKey, detail.Participants[1].ChampionCn)
	}

	// Full chronological history stays intact (4 purchases), while ResolveParticipantInventory consumes components.
	if len(detail.Participants[0].ItemEvents) != 4 {
		t.Fatalf("expected 4 chronological item events preserved, got %d", len(detail.Participants[0].ItemEvents))
	}
	inv := ResolveParticipantInventory(detail.Participants[0], 120)
	if len(inv) != 1 || inv[0].ItemId != 3084 || inv[0].ItemNameCn != "心之钢" {
		t.Fatalf("expected recipe-consumed inventory [3084 心之钢], got %+v", inv)
	}
	allInv := ResolveAllInventories(detail, 120)
	if len(allInv[1]) != 1 || allInv[1][0].ItemId != 3084 {
		t.Fatalf("unexpected ResolveAllInventories result: %+v", allInv)
	}
}
