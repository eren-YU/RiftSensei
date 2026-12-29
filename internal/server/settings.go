package server

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"

	"riftsensei/internal/assets"
	"riftsensei/internal/contracts"
	"riftsensei/internal/desktop"
	"riftsensei/internal/director"
	"riftsensei/internal/riotclient"
	"riftsensei/internal/sandbox"
	"riftsensei/internal/store"
)

const AppVersion = "v1.3.0"

func (s *Server) currentPreferences() contracts.AppPreferences {
	if s.store == nil {
		return store.DefaultPreferences()
	}
	return s.store.GetPreferences()
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	prefs := s.currentPreferences()
	if desktop.IsLaunchAtLoginSupported() {
		prefs.LaunchAtLogin = desktop.IsLaunchAtLoginEnabled()
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleSavePreferences(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "偏好存储未初始化")
		return
	}
	var input contracts.AppPreferences
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "偏好设置 JSON 无效")
		return
	}

	if desktop.IsLaunchAtLoginSupported() {
		if err := desktop.SetLaunchAtLogin(input.LaunchAtLogin); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "设置开机自启失败: "+err.Error())
			return
		}
		input.LaunchAtLogin = desktop.IsLaunchAtLoginEnabled()
	} else {
		input.LaunchAtLogin = false
	}

	saved, err := s.store.SavePreferences(input)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Refresh game.cfg lookup path and rescan custom replay dir when configured.
	if !s.forceSandbox {
		resolvedCfg := director.DetectGameCfgWithCustom(saved.GameCfgPath, saved.LeagueInstallDir)
		if resolvedCfg != "" {
			s.mu.Lock()
			s.cfgPath = resolvedCfg
			s.mu.Unlock()
		}
		_ = s.ScanLocalReplays()
		s.ensureNonSandboxActiveMatch()
		s.WakeHydrator()
	}

	list := s.ListMatchSummaries()
	st := s.buildStatus(r.Context())
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:    "matches_synced",
		Status:  &st,
		Matches: list,
	})
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) buildStorageStats() contracts.StorageStats {
	prefs := s.currentPreferences()
	var (
		dataDir      string
		matchCount   int
		matchBytes   int64
		maxMatches   = prefs.MaxArchivedMatches
		auditMatches int
		rulesCount   int
	)
	if s.store != nil {
		dataDir = s.store.Dir()
		matchCount, matchBytes, maxMatches, auditMatches, rulesCount = s.store.LocalDiskMetrics()
	}

	cacheFiles, cacheBytes := assets.DefaultCacheStats()
	if s.cacheStatsFn != nil {
		cacheFiles, cacheBytes = s.cacheStatsFn()
	}

	var detectedCfg string
	var detectedReplayDirs []string
	if !s.forceSandbox {
		detectedCfg = director.DetectGameCfgWithCustom(prefs.GameCfgPath, prefs.LeagueInstallDir)
		detectedReplayDirs = riotclient.DefaultReplayDirs(prefs.ReplayFolderDir, prefs.LeagueInstallDir)
	}

	s.mu.RLock()
	listenAddr := s.listenAddr
	s.mu.RUnlock()

	return contracts.StorageStats{
		DataDir:                dataDir,
		ArchivedMatchCount:     matchCount,
		MaxArchivedMatches:     maxMatches,
		ArchivedMatchesBytes:   matchBytes,
		AssetsCacheBytes:       cacheBytes,
		AssetsCacheFiles:       cacheFiles,
		AuditMatchCount:        auditMatches,
		RulesCount:             rulesCount,
		DetectedGameCfgPath:    detectedCfg,
		DetectedReplayDirs:     detectedReplayDirs,
		ListenAddr:             listenAddr,
		AppVersion:             AppVersion,
		OsArch:                 runtime.GOOS + "/" + runtime.GOARCH,
		LaunchAtLoginSupported: desktop.IsLaunchAtLoginSupported(),
		LaunchAtLoginEnabled:   desktop.IsLaunchAtLoginEnabled(),
	}
}

func (s *Server) handleStorageStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildStorageStats())
}

func (s *Server) handleStorageClear(w http.ResponseWriter, r *http.Request) {
	var req contracts.StorageClearRequest
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "清理请求 JSON 无效")
		return
	}

	var msg string
	switch strings.ToLower(strings.TrimSpace(req.Target)) {
	case "assets_cache":
		if s.cacheClearFn != nil {
			_ = s.cacheClearFn()
		} else {
			_ = assets.ClearDefaultCache()
		}
		msg = "已清空本地图标与地图缓存"

	case "audits":
		if s.store != nil {
			if err := s.store.ClearAudits(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		s.BroadcastEvent(contracts.LiveServerEvent{Type: "audit_done"})
		msg = "已清空全部历史审片记录"

	case "archived_matches":
		if s.store != nil {
			if err := s.store.ClearArchivedMatches(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		// Keep built-in sandbox matches so studio stage stays usable immediately.
		sbx := sandbox.LoadSandboxMatches()
		s.mu.Lock()
		s.matches = make(map[string]contracts.MatchDetail, len(sbx))
		s.summaries = make(map[string]contracts.MatchSummary, len(sbx))
		s.hydrationFailed = make(map[string]bool)
		s.activeMatchID = ""
		for _, m := range sbx {
			norm := s.prepareMatch(m)
			s.matches[norm.Summary.MatchId] = norm
			s.summaries[norm.Summary.MatchId] = norm.Summary
			if s.activeMatchID == "" {
				s.activeMatchID = norm.Summary.MatchId
			}
		}
		s.mu.Unlock()
		list := s.ListMatchSummaries()
		st := s.buildStatus(r.Context())
		s.BroadcastEvent(contracts.LiveServerEvent{
			Type:    "matches_synced",
			Status:  &st,
			Matches: list,
		})
		msg = "已清空本地归档对局"

	default:
		writeJSONError(w, http.StatusBadRequest, "不支持的清理目标")
		return
	}

	writeJSON(w, http.StatusOK, contracts.StorageClearResponse{
		Ok:        true,
		MessageCn: msg,
		Stats:     s.buildStorageStats(),
	})
}

func (s *Server) handleImportRules(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "规则存储未初始化")
		return
	}
	body, err := readLimitedBody(w, r, defaultMaxBodyBytes)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体过大")
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		writeJSONError(w, http.StatusBadRequest, "信条导入内容为空")
		return
	}

	var req contracts.RulesImportRequest
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &req.Rules); err != nil {
			writeJSONError(w, http.StatusBadRequest, "信条 JSON 数组格式无效")
			return
		}
	} else {
		if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "信条导入 JSON 格式无效")
			return
		}
	}
	if len(req.Rules) == 0 {
		writeJSONError(w, http.StatusBadRequest, "未包含任何有效信条")
		return
	}

	merged, err := s.store.ImportRules(req.Rules, req.Replace)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, merged)
}
