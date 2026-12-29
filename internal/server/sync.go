package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"riftsensei/internal/byok"
	"riftsensei/internal/contracts"
	"riftsensei/internal/desktop"
	"riftsensei/internal/director"
	"riftsensei/internal/riotclient"
	"riftsensei/internal/sandbox"
)

const (
	hydrationStepDelay = 1500 * time.Millisecond
	hydrationIdleTick  = 6 * time.Second
)

// WakeHydrator nudges the background hydrator goroutine to check for unhydrated summaries.
func (s *Server) WakeHydrator() {
	select {
	case s.hydrateWake <- struct{}{}:
	default:
	}
}

// OnInitialLiveMatches registers recent match history summaries pulled when LCU connects,
// hides sandbox matches automatically (unless ShowSandboxMatches is enabled), and wakes background hydration.
func (s *Server) OnInitialLiveMatches(summaries []contracts.MatchSummary) {
	if len(summaries) == 0 {
		return
	}
	for i := range summaries {
		if summaries[i].Source == "" {
			summaries[i].Source = "live"
		}
	}
	s.RegisterSummaries(summaries)
	s.ensureNonSandboxActiveMatch()
	s.WakeHydrator()

	list := s.ListMatchSummaries()
	st := s.buildStatus(context.Background())
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:    "matches_synced",
		Status:  &st,
		Matches: list,
	})
}

// OnNewLiveMatchFinished handles a newly completed post-game match from Watcher,
// archiving it, broadcasting match_added, and optionally triggering AutoPostGameAudit.
func (s *Server) OnNewLiveMatchFinished(detail contracts.MatchDetail) {
	if detail.Summary.Source == "" {
		detail.Summary.Source = "live"
	}
	added := s.AddMatch(detail, true)
	s.ensureNonSandboxActiveMatch()

	prefs := s.currentPreferences()
	if !prefs.AutoPostGameAudit || s.store == nil || s.forceSandbox {
		return
	}
	rawCfg := s.store.GetRawConfig()
	if !byok.IsConfigured(byok.NormalizeConfig(rawCfg)) {
		return
	}
	enabledRules := s.store.ListEnabledRules()
	if len(enabledRules) == 0 {
		return
	}

	go func(m contracts.MatchDetail, p contracts.AppPreferences) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		marks, err := s.gateway.RunSemanticAuditWithPrefs(ctx, s.store.GetRawConfig(), m, enabledRules, p)
		if err != nil || marks == nil {
			return
		}
		if err := s.store.SaveAuditMarks(m.Summary.MatchId, marks); err == nil {
			s.BroadcastEvent(contracts.LiveServerEvent{
				Type:      "audit_done",
				MessageCn: m.Summary.MatchId,
			})
		}
	}(added, prefs)
}

// SetDetectedInstallDir records the auto-detected League install directory when the user
// has not configured a manual override, updates game.cfg detection, and rescans local .rofl files.
func (s *Server) SetDetectedInstallDir(dir string) {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" || s.forceSandbox {
		return
	}
	prefs := s.currentPreferences()
	s.mu.Lock()
	s.detectedInstallDir = cleanDir
	if strings.TrimSpace(prefs.GameCfgPath) == "" && strings.TrimSpace(prefs.LeagueInstallDir) == "" {
		if resolvedCfg := director.DetectGameCfgWithCustom("", cleanDir); resolvedCfg != "" {
			s.cfgPath = resolvedCfg
		}
	}
	s.mu.Unlock()
	_ = s.ScanLocalReplays()
}

// ScanLocalReplays scans configured/default .rofl directories and registers discovered replays
// without overwriting already-hydrated full timeline matches. Returns count of newly registered .rofl entries.
func (s *Server) ScanLocalReplays() int {
	if s.forceSandbox {
		return 0
	}
	prefs := s.currentPreferences()
	s.mu.RLock()
	detectedDir := s.detectedInstallDir
	s.mu.RUnlock()
	installDir := firstNonEmptyStr(prefs.LeagueInstallDir, detectedDir)
	dirs := riotclient.DefaultReplayDirs(prefs.ReplayFolderDir, installDir)
	if len(dirs) == 0 {
		return 0
	}

	var puuid, summoner, serverID string
	_, client, sgpID, sumName := s.currentLCU()
	serverID = sgpID
	summoner = sumName
	if s.watcher != nil {
		ws := s.watcher.Status()
		if ws.PUUID != "" {
			puuid = ws.PUUID
		}
		if summoner == "" {
			summoner = ws.SummonerName
		}
		if serverID == "" {
			serverID = ws.SgpServerID
		}
	}
	_ = client

	limit := prefs.HistorySyncLimit
	if limit < 20 {
		limit = 20
	}
	discovered := riotclient.ScanReplayDirectory(dirs, puuid, summoner, serverID, limit)
	if len(discovered) == 0 {
		return 0
	}

	addedCount := 0
	s.mu.Lock()
	for _, d := range discovered {
		norm := s.prepareRoflMatch(d)
		id := norm.Summary.MatchId
		if id == "" {
			continue
		}
		// If we already have a full timeline match for this matchId or gameId, just attach RoflPath.
		if existing, ok := s.matches[id]; ok && !existing.Summary.RoflMetadataOnly {
			if existing.Summary.RoflPath == "" && norm.Summary.RoflPath != "" {
				existing.Summary.RoflPath = norm.Summary.RoflPath
				s.matches[id] = existing
				s.summaries[id] = existing.Summary
			}
			continue
		}
		if dupID := s.findFullMatchIDByGameIDLocked(norm.Summary.GameId); dupID != "" {
			existing := s.matches[dupID]
			if existing.Summary.RoflPath == "" && norm.Summary.RoflPath != "" {
				existing.Summary.RoflPath = norm.Summary.RoflPath
				s.matches[dupID] = existing
				s.summaries[dupID] = existing.Summary
			}
			continue
		}
		if _, exists := s.summaries[id]; !exists {
			addedCount++
		}
		s.matches[id] = norm
		s.summaries[id] = norm.Summary
	}
	s.mu.Unlock()

	if addedCount > 0 {
		s.ensureNonSandboxActiveMatch()
		s.WakeHydrator()
	}
	return addedCount
}

func (s *Server) findFullMatchIDByGameIDLocked(gameID int64) string {
	if gameID <= 0 {
		return ""
	}
	for id, m := range s.matches {
		if m.Summary.GameId == gameID && !m.Summary.RoflMetadataOnly && !sandbox.IsSandboxMatch(m.Summary) {
			return id
		}
	}
	return ""
}

func (s *Server) prepareRoflMatch(m contracts.MatchDetail) contracts.MatchDetail {
	if m.Summary.Source == "" {
		m.Summary.Source = "rofl"
	}
	if m.Participants == nil {
		m.Participants = []contracts.ParticipantInfo{}
	}
	if m.Samples == nil {
		m.Samples = []contracts.TimelineSample{}
	}
	if m.Events == nil {
		m.Events = []contracts.MatchEvent{}
	}
	if m.Pivots == nil {
		m.Pivots = []contracts.PivotPoint{}
	}
	if m.AuditMarks == nil {
		m.AuditMarks = []contracts.RuleAuditMark{}
	}
	return m
}

// StartBackgroundHydrator runs a throttled background worker that hydrates summary-only live matches
// and upgrades .rofl metadata-only matches into full 10s spatial timelines whenever LCU/SGP is online
// and no live game is InProgress.
func (s *Server) StartBackgroundHydrator(ctx context.Context) {
	if s.forceSandbox {
		return
	}
	go func() {
		ticker := time.NewTicker(hydrationIdleTick)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-s.hydrateWake:
				s.drainHydrationQueue(ctx)
			case <-ticker.C:
				s.drainHydrationQueue(ctx)
			}
		}
	}()
}

func (s *Server) drainHydrationQueue(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if s.isGameInProgress() {
			return
		}
		connected, lcuClient, _, _ := s.currentLCU()
		if !connected || lcuClient == nil {
			return
		}

		cand, ok := s.nextUnhydratedCandidate()
		if !ok {
			return
		}

		s.hydratingCount.Add(1)
		reqCtx, cancel := context.WithTimeout(ctx, 14*time.Second)
		loaded, _, err := lcuClient.GetMatchDetail(reqCtx, cand.GameId, cand.MatchId)
		cancel()
		s.hydratingCount.Add(-1)

		if err != nil || loaded == nil {
			s.markHydrationAttemptFailed(cand.MatchId)
		} else {
			if loaded.Summary.Source == "" {
				loaded.Summary.Source = "live"
			}
			if cand.RoflPath != "" {
				loaded.Summary.RoflPath = cand.RoflPath
			}
			norm := s.prepareMatch(*loaded)
			s.mu.Lock()
			// If a .rofl entry had a fallback matchId (e.g. ROFL_123) that differs from canonical HN1_123, clean up the stub.
			if cand.MatchId != norm.Summary.MatchId {
				delete(s.matches, cand.MatchId)
				delete(s.summaries, cand.MatchId)
			}
			s.matches[norm.Summary.MatchId] = norm
			s.summaries[norm.Summary.MatchId] = norm.Summary
			s.mu.Unlock()

			if s.store != nil {
				_ = s.store.SaveMatch(norm)
			}
			list := s.ListMatchSummaries()
			st := s.buildStatus(ctx)
			s.BroadcastEvent(contracts.LiveServerEvent{
				Type:    "matches_synced",
				Status:  &st,
				Matches: list,
			})
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(hydrationStepDelay):
		}
	}
}

func (s *Server) isGameInProgress() bool {
	if s.watcher == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(s.watcher.Status().GameflowPhase), "InProgress")
}

func (s *Server) nextUnhydratedCandidate() (contracts.MatchSummary, bool) {
	prefs := s.currentPreferences()
	limit := prefs.HistorySyncLimit
	if limit <= 0 {
		limit = 20
	}

	s.mu.RLock()
	all := make([]contracts.MatchSummary, 0, len(s.summaries))
	for _, sum := range s.summaries {
		if sandbox.IsSandboxMatch(sum) {
			continue
		}
		all = append(all, sum)
	}
	s.mu.RUnlock()

	sortSummariesNewestFirst(all)
	if len(all) > limit {
		all = all[:limit]
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sum := range all {
		if sum.GameId <= 0 || s.hydrationFailed[sum.MatchId] {
			continue
		}
		detail, loaded := s.matches[sum.MatchId]
		if !loaded || detail.Summary.RoflMetadataOnly {
			return sum, true
		}
	}
	return contracts.MatchSummary{}, false
}

func (s *Server) markHydrationAttemptFailed(matchID string) {
	s.mu.Lock()
	s.hydrationFailed[matchID] = true
	s.mu.Unlock()
}

func (s *Server) ensureNonSandboxActiveMatch() {
	list := s.ListMatchSummaries()
	if len(list) == 0 {
		return
	}
	s.mu.Lock()
	cur := s.activeMatchID
	stillVisible := false
	for _, m := range list {
		if m.MatchId == cur {
			stillVisible = true
			break
		}
	}
	if !stillVisible {
		s.activeMatchID = list[0].MatchId
	}
	s.mu.Unlock()
}

// SyncNow triggers an immediate match history sync from the live client and local .rofl scan.
// Reused by both POST /api/matches/sync and the Windows system tray menu action.
func (s *Server) SyncNow(ctx context.Context) contracts.SyncMatchesResponse {
	prefs := s.currentPreferences()
	limit := prefs.HistorySyncLimit
	if limit <= 0 {
		limit = 20
	}

	syncedCount := 0
	if !s.forceSandbox {
		// Clear transient hydration failure cache on explicit user sync so retriable SGP timeouts recover.
		s.mu.Lock()
		s.hydrationFailed = make(map[string]bool)
		s.mu.Unlock()

		if s.watcher != nil {
			if summaries, err := s.watcher.SyncRecentSummaries(ctx, limit); err == nil && len(summaries) > 0 {
				for i := range summaries {
					if summaries[i].Source == "" {
						summaries[i].Source = "live"
					}
				}
				s.RegisterSummaries(summaries)
				syncedCount = len(summaries)
			}
		} else {
			connected, lcuClient, _, _ := s.currentLCU()
			if connected && lcuClient != nil {
				if summaries, _, err := lcuClient.ListMatches(ctx, 0, limit); err == nil && len(summaries) > 0 {
					for i := range summaries {
						if summaries[i].Source == "" {
							summaries[i].Source = "live"
						}
					}
					s.RegisterSummaries(summaries)
					syncedCount = len(summaries)
				}
			}
		}
	}

	roflCount := s.ScanLocalReplays()
	s.ensureNonSandboxActiveMatch()
	s.WakeHydrator()

	list := s.ListMatchSummaries()
	st := s.buildStatus(ctx)
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:    "matches_synced",
		Status:  &st,
		Matches: list,
	})

	var msg string
	switch {
	case syncedCount > 0 && roflCount > 0:
		msg = fmt.Sprintf("已同步 %d 场战绩与 %d 个本地回放", syncedCount, roflCount)
	case syncedCount > 0:
		msg = fmt.Sprintf("已同步最近 %d 场客户端战绩", syncedCount)
	case roflCount > 0:
		msg = fmt.Sprintf("已发现 %d 个本地 .rofl 回放", roflCount)
	case st.LcuConnected:
		msg = "战绩列表已是最新"
	default:
		msg = "未检测到运行中的英雄联盟客户端"
	}

	return contracts.SyncMatchesResponse{
		Ok:               true,
		SyncedCount:      syncedCount,
		RoflScannedCount: roflCount,
		TotalMatches:     len(list),
		MessageCn:        msg,
		Matches:          list,
	}
}

func (s *Server) handleSyncMatches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.SyncNow(r.Context()))
}

func (s *Server) handleImportRofl(w http.ResponseWriter, r *http.Request) {
	// Allow up to 80 MiB for direct .rofl drag-and-drop binary or base64 JSON envelope.
	const maxRoflUploadBytes = 80 << 20
	body, err := readLimitedBody(w, r, maxRoflUploadBytes)
	if err != nil || len(body) == 0 {
		writeJSONError(w, http.StatusBadRequest, "读取 .rofl 回放文件失败")
		return
	}

	fileName := strings.TrimSpace(r.Header.Get("X-Rofl-Filename"))
	rawBytes := body

	// Also support JSON envelope {"fileName":"HN1-123.rofl","dataBase64":"..."}
	if len(body) > 0 && body[0] == '{' {
		var env struct {
			FileName   string `json:"fileName"`
			DataBase64 string `json:"dataBase64"`
		}
		if err := json.Unmarshal(body, &env); err == nil && env.DataBase64 != "" {
			decoded, dErr := base64.StdEncoding.DecodeString(env.DataBase64)
			if dErr != nil {
				writeJSONError(w, http.StatusBadRequest, "解码 .rofl Base64 数据失败")
				return
			}
			rawBytes = decoded
			if env.FileName != "" {
				fileName = env.FileName
			}
		}
	}
	if fileName == "" {
		fileName = "IMPORT.rofl"
	}

	var puuid, summoner, serverID string
	connected, lcuClient, sgpID, sumName := s.currentLCU()
	serverID = sgpID
	summoner = sumName
	if s.watcher != nil {
		ws := s.watcher.Status()
		if ws.PUUID != "" {
			puuid = ws.PUUID
		}
	}

	parsed, err := riotclient.ParseRoflBytes(rawBytes, fileName, puuid, summoner, serverID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// If LCU/SGP is connected and can hydrate full 10s spatial trajectory immediately, upgrade right away!
	detail := *parsed
	if connected && lcuClient != nil && !s.forceSandbox && detail.Summary.GameId > 0 {
		hCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		full, _, hErr := lcuClient.GetMatchDetail(hCtx, detail.Summary.GameId, detail.Summary.MatchId)
		cancel()
		if hErr == nil && full != nil {
			full.Summary.Source = "rofl"
			detail = s.prepareMatch(*full)
		} else {
			detail = s.prepareRoflMatch(detail)
		}
	} else {
		detail = s.prepareRoflMatch(detail)
	}

	s.mu.Lock()
	s.matches[detail.Summary.MatchId] = detail
	s.summaries[detail.Summary.MatchId] = detail.Summary
	s.activeMatchID = detail.Summary.MatchId
	s.mu.Unlock()

	if s.store != nil {
		_ = s.store.SaveMatch(detail)
	}

	sum := detail.Summary
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:  "match_added",
		Match: &sum,
	})
	writeJSON(w, http.StatusOK, s.mergeAuditMarks(detail))
}

// tryLaunchLocalRoflFile launches League of Legends.exe directly with a local .rofl file path on Windows
// when LCU WatchReplay is unavailable (e.g. offline or cross-region .rofl file).
func (s *Server) tryLaunchLocalRoflFile(roflPath string) error {
	cleanRofl := strings.TrimSpace(roflPath)
	if cleanRofl == "" || runtime.GOOS != "windows" {
		return fmt.Errorf("local rofl launch unavailable")
	}
	info, err := os.Stat(cleanRofl)
	if err != nil || info.IsDir() {
		return fmt.Errorf("rofl file missing: %s", cleanRofl)
	}

	exePath := s.detectLeagueGameExe()
	if exePath == "" {
		return fmt.Errorf("League of Legends.exe not found")
	}
	gameDir := filepath.Dir(exePath)
	cmd := exec.Command(exePath, cleanRofl, "-UseRads")
	cmd.Dir = gameDir
	desktop.ConfigureHiddenCommand(cmd)
	return cmd.Start()
}

func (s *Server) detectLeagueGameExe() string {
	prefs := s.currentPreferences()
	var candidates []string
	if inst := strings.TrimSpace(prefs.LeagueInstallDir); inst != "" {
		candidates = append(candidates,
			filepath.Join(inst, "Game", "League of Legends.exe"),
			filepath.Join(inst, "League of Legends.exe"),
		)
	}
	cfgPath := director.DetectGameCfgWithCustom(prefs.GameCfgPath, prefs.LeagueInstallDir)
	if cfgPath != "" {
		base := filepath.Dir(filepath.Dir(cfgPath))
		candidates = append(candidates,
			filepath.Join(base, "Game", "League of Legends.exe"),
			filepath.Join(base, "League of Legends.exe"),
		)
	}
	for _, d := range []string{"C:", "D:", "E:", "F:"} {
		candidates = append(candidates,
			d+`\Riot Games\League of Legends\Game\League of Legends.exe`,
			d+`\WeGameApps\英雄联盟\Game\League of Legends.exe`,
			d+`\Program Files\Tencent Games\英雄联盟\Game\League of Legends.exe`,
		)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}
