package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"riftsensei/internal/assets"
	"riftsensei/internal/byok"
	"riftsensei/internal/contracts"
	"riftsensei/internal/director"
	"riftsensei/internal/pivots"
	"riftsensei/internal/riotclient"
	"riftsensei/internal/sandbox"
	"riftsensei/internal/store"
	"riftsensei/internal/webui"
)

const (
	defaultMaxBodyBytes = 2 << 20  // 2 MiB for standard API payloads
	importMaxBodyBytes  = 20 << 20 // 20 MiB for raw match/timeline imports
	statusProbeTimeout  = 250 * time.Millisecond
	sseHeartbeatPeriod  = 15 * time.Second
)

// Config configures the local RiftSensei HTTP server.
type Config struct {
	Store          *store.Store
	Director       *director.Director
	Matches        []contracts.MatchDetail
	LCUClient      *riotclient.Client
	LCUConnected   bool
	Watcher        *riotclient.Watcher
	WatcherActive  bool
	SGPServerID    string
	SummonerName   string
	ReplayCfgPath  string
	ForceSandbox   bool
	Gateway        *byok.Gateway
	StaticFS       fs.FS
	ChampionIconFn func(w http.ResponseWriter, r *http.Request, key string)
	ItemIconFn     func(w http.ResponseWriter, r *http.Request, itemId string)
	MapTextureFn   func(w http.ResponseWriter, r *http.Request)
	CacheStatsFn   func() (files int, totalBytes int64)
	CacheClearFn   func() error
	ShutdownFn     func()
}

// Server serves the canonical local /api/* contract and embedded SPA studio.
type Server struct {
	store          *store.Store
	director       *director.Director
	watcher        *riotclient.Watcher
	watcherActive  bool
	cfgPath        string
	forceSandbox   bool
	gateway        *byok.Gateway
	staticFS       fs.FS
	champIconFn    func(w http.ResponseWriter, r *http.Request, key string)
	itemIconFn     func(w http.ResponseWriter, r *http.Request, itemId string)
	mapTextureFn   func(w http.ResponseWriter, r *http.Request)
	cacheStatsFn   func() (files int, totalBytes int64)
	cacheClearFn   func() error
	shutdownFn     func()
	hydrateWake    chan struct{}
	hydratingCount atomic.Int32

	mu                   sync.RWMutex
	listenAddr           string
	detectedInstallDir   string
	lcuClient            *riotclient.Client
	lcuConnected    bool
	sgpServerID     string
	summonerName    string
	activeMatchID   string
	matches         map[string]contracts.MatchDetail
	summaries       map[string]contracts.MatchSummary
	hydrationFailed map[string]bool

	eventsMu  sync.Mutex
	eventSubs map[chan contracts.LiveServerEvent]struct{}
}

// New constructs a Server wired to the provided dependencies.
func New(cfg Config) *Server {
	dir := cfg.Director
	if dir == nil {
		dir = director.New()
	}
	gw := cfg.Gateway
	if gw == nil {
		gw = byok.NewGateway()
	}
	staticFS := cfg.StaticFS
	if staticFS == nil {
		staticFS = webui.DistFS
	}
	champFn := cfg.ChampionIconFn
	if champFn == nil {
		champFn = assets.ServeChampionIcon
	}
	itemFn := cfg.ItemIconFn
	if itemFn == nil {
		itemFn = assets.ServeItemIcon
	}
	mapFn := cfg.MapTextureFn
	if mapFn == nil {
		mapFn = assets.ServeRiftMapTexture
	}

	s := &Server{
		store:           cfg.Store,
		director:        dir,
		watcher:         cfg.Watcher,
		watcherActive:   cfg.WatcherActive || cfg.Watcher != nil,
		lcuClient:       cfg.LCUClient,
		lcuConnected:    cfg.LCUConnected,
		sgpServerID:     strings.TrimSpace(cfg.SGPServerID),
		summonerName:    strings.TrimSpace(cfg.SummonerName),
		cfgPath:         strings.TrimSpace(cfg.ReplayCfgPath),
		forceSandbox:    cfg.ForceSandbox,
		gateway:         gw,
		staticFS:        staticFS,
		champIconFn:     champFn,
		itemIconFn:      itemFn,
		mapTextureFn:    mapFn,
		cacheStatsFn:    cfg.CacheStatsFn,
		cacheClearFn:    cfg.CacheClearFn,
		shutdownFn:      cfg.ShutdownFn,
		hydrateWake:     make(chan struct{}, 1),
		matches:         make(map[string]contracts.MatchDetail, len(cfg.Matches)),
		summaries:       make(map[string]contracts.MatchSummary, len(cfg.Matches)),
		hydrationFailed: make(map[string]bool),
		eventSubs:       make(map[chan contracts.LiveServerEvent]struct{}),
	}

	dir.SetSelectionResolver(s.resolveSelectionName)

	for _, m := range cfg.Matches {
		norm := s.prepareMatch(m)
		if norm.Summary.MatchId != "" {
			s.matches[norm.Summary.MatchId] = norm
			s.summaries[norm.Summary.MatchId] = norm.Summary
			if s.activeMatchID == "" {
				s.activeMatchID = norm.Summary.MatchId
			}
		}
	}
	return s
}

// SetListenAddr records the bound loopback URL for diagnostics in StorageStats.
func (s *Server) SetListenAddr(addr string) {
	s.mu.Lock()
	s.listenAddr = strings.TrimSpace(addr)
	s.mu.Unlock()
}

// BroadcastEvent delivers a LiveServerEvent to all active /api/events SSE subscribers without blocking.
func (s *Server) BroadcastEvent(evt contracts.LiveServerEvent) {
	s.eventsMu.Lock()
	for ch := range s.eventSubs {
		select {
		case ch <- evt:
		default:
		}
	}
	s.eventsMu.Unlock()
}

// SetLCUState updates live LCU connection metadata thread-safely and notifies SSE subscribers.
func (s *Server) SetLCUState(connected bool, client *riotclient.Client, sgpServerID, summonerName string) {
	s.mu.Lock()
	s.lcuConnected = connected
	if connected {
		if client != nil {
			s.lcuClient = client
		}
		if strings.TrimSpace(sgpServerID) != "" {
			s.sgpServerID = strings.TrimSpace(sgpServerID)
		}
		if strings.TrimSpace(summonerName) != "" {
			s.summonerName = strings.TrimSpace(summonerName)
		}
	} else {
		s.lcuClient = nil
		s.sgpServerID = ""
		s.summonerName = ""
	}
	s.mu.Unlock()

	st := s.buildStatus(context.Background())
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:   "status",
		Status: &st,
	})
}

// AddMatch inserts or updates a match in memory, optionally archives it to disk, and broadcasts match_added.
func (s *Server) AddMatch(m contracts.MatchDetail, persist bool) contracts.MatchDetail {
	norm := s.prepareMatch(m)
	if norm.Summary.MatchId == "" {
		return norm
	}

	s.mu.Lock()
	s.matches[norm.Summary.MatchId] = norm
	s.summaries[norm.Summary.MatchId] = norm.Summary
	s.mu.Unlock()

	if persist && s.store != nil {
		_ = s.store.SaveMatch(norm)
	}

	sum := norm.Summary
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:  "match_added",
		Match: &sum,
	})
	return s.mergeAuditMarks(norm)
}

// RegisterSummaries adds summary-only LCU match entries that are lazily hydrated on GET /api/matches/{matchId}.
func (s *Server) RegisterSummaries(list []contracts.MatchSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sum := range list {
		if strings.TrimSpace(sum.MatchId) == "" {
			continue
		}
		if _, loaded := s.matches[sum.MatchId]; !loaded {
			s.summaries[sum.MatchId] = sum
		}
	}
}

// ListenLoopback binds strictly to 127.0.0.1, auto-incrementing from startPort up to maxPort if busy.
func ListenLoopback(startPort, maxPort int) (net.Listener, int, error) {
	if startPort <= 0 {
		startPort = 18765
	}
	if maxPort < startPort {
		maxPort = startPort
	}
	var lastErr error
	for port := startPort; port <= maxPort; port++ {
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, port, nil
		}
		lastErr = err
	}
	return nil, 0, fmt.Errorf("no free loopback port in %d..%d: %w", startPort, maxPort, lastErr)
}

// Handler builds the HTTP handler with all API routes, SPA static serving, and loopback origin guards.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/matches", s.handleListMatches)
	mux.HandleFunc("POST /api/matches/sync", s.handleSyncMatches)
	mux.HandleFunc("POST /api/matches/import", s.handleImportMatches)
	mux.HandleFunc("POST /api/matches/import-rofl", s.handleImportRofl)
	mux.HandleFunc("GET /api/matches/{matchId}", s.handleGetMatch)
	mux.HandleFunc("POST /api/matches/{matchId}/semantic-audit", s.handleSemanticAudit)
	mux.HandleFunc("POST /api/matches/{matchId}/ai-frame", s.handleAIFrame)
	mux.HandleFunc("GET /api/evolution", s.handleGetEvolution)
	mux.HandleFunc("GET /api/scout/summoner", s.handleScoutSummoner)
	mux.HandleFunc("GET /api/scout/matches/{matchId}", s.handleScoutMatchDetail)

	mux.HandleFunc("POST /api/director/seek", s.handleDirectorSeek)
	mux.HandleFunc("POST /api/director/enable-cfg", s.handleDirectorEnableCfg)
	mux.HandleFunc("POST /api/director/follow", s.handleDirectorFollow)

	mux.HandleFunc("GET /api/rules", s.handleListRules)
	mux.HandleFunc("POST /api/rules", s.handleSaveRule)
	mux.HandleFunc("POST /api/rules/import", s.handleImportRules)
	mux.HandleFunc("DELETE /api/rules/{id}", s.handleDeleteRule)
	mux.HandleFunc("POST /api/rules/distill", s.handleDistillRules)

	mux.HandleFunc("GET /api/preferences", s.handleGetPreferences)
	mux.HandleFunc("POST /api/preferences", s.handleSavePreferences)
	mux.HandleFunc("GET /api/storage/stats", s.handleStorageStats)
	mux.HandleFunc("POST /api/storage/clear", s.handleStorageClear)

	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("POST /api/config", s.handleSaveConfig)
	mux.HandleFunc("POST /api/byok/test", s.handleTestBYOK)

	mux.HandleFunc("POST /api/chat", s.handleChat)
	mux.HandleFunc("POST /api/chat/stream", s.handleChatStream)

	mux.HandleFunc("GET /api/assets/champion/{file}", s.handleChampionIcon)
	mux.HandleFunc("GET /api/assets/item/{file}", s.handleItemIcon)
	mux.HandleFunc("GET /api/assets/map/rift.png", s.handleRiftMapTexture)

	mux.HandleFunc("POST /api/admin/shutdown", s.handleAdminShutdown)

	// Reject any unknown /api/* path cleanly with JSON 404 instead of serving index.html.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSONError(w, http.StatusNotFound, "接口不存在")
	})

	mux.HandleFunc("/", s.handleStaticSPA)

	return s.withOriginGuard(mux)
}

// GetMatch implements byok.MatchProvider, returning a copy merged with persisted audit marks.
func (s *Server) GetMatch(matchId string) (contracts.MatchDetail, bool) {
	id := strings.TrimSpace(matchId)
	if id == "" {
		return contracts.MatchDetail{}, false
	}
	s.mu.RLock()
	m, ok := s.matches[id]
	s.mu.RUnlock()
	if !ok {
		return contracts.MatchDetail{}, false
	}
	return s.mergeAuditMarks(m), true
}

// ListMatchSummaries implements byok.MatchProvider, returning visible match summaries sorted newest first.
// When not in ForceSandbox mode and at least one real match exists, built-in sandbox demo matches are hidden
// unless AppPreferences.ShowSandboxMatches is enabled.
func (s *Server) ListMatchSummaries() []contracts.MatchSummary {
	prefs := s.currentPreferences()

	s.mu.RLock()
	realList := make([]contracts.MatchSummary, 0, len(s.summaries))
	sandboxList := make([]contracts.MatchSummary, 0, 5)
	for _, sum := range s.summaries {
		if d, ok := s.matches[sum.MatchId]; ok {
			sum.PivotCount = len(d.Pivots)
		}
		if sandbox.IsSandboxMatch(sum) {
			sandboxList = append(sandboxList, sum)
		} else {
			realList = append(realList, sum)
		}
	}
	s.mu.RUnlock()

	var out []contracts.MatchSummary
	switch {
	case s.forceSandbox:
		out = append(realList, sandboxList...)
	case len(realList) == 0:
		out = sandboxList
	case prefs.ShowSandboxMatches:
		out = append(realList, sandboxList...)
	default:
		out = realList
	}

	sortSummariesNewestFirst(out)
	return out
}

func sortSummariesNewestFirst(out []contracts.MatchSummary) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].TimestampMs != out[j].TimestampMs {
			return out[i].TimestampMs > out[j].TimestampMs
		}
		return out[i].MatchId > out[j].MatchId
	})
}

func (s *Server) resolveSelectionName(participantID int) string {
	if participantID <= 0 {
		return ""
	}
	s.mu.RLock()
	matchID := s.activeMatchID
	m, ok := s.matches[matchID]
	s.mu.RUnlock()
	if !ok {
		return ""
	}
	for _, p := range m.Participants {
		if p.ParticipantId == participantID {
			if strings.TrimSpace(p.SummonerName) != "" {
				return p.SummonerName
			}
			return p.ChampionCn
		}
	}
	return ""
}

func (s *Server) withOriginGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" {
				if isLoopbackOrigin(origin) {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Add("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
					if r.Method == http.MethodOptions {
						w.WriteHeader(http.StatusNoContent)
						return
					}
				} else if r.Method != http.MethodGet && r.Method != http.MethodHead {
					writeJSONError(w, http.StatusForbidden, "拒绝非本机来源请求")
					return
				}
			} else if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := strings.Trim(strings.ToLower(u.Hostname()), "[]")
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	if strings.TrimSpace(remoteAddr) == "" {
		return true
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	h := strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func (s *Server) currentLCU() (connected bool, client *riotclient.Client, sgpID, summoner string) {
	s.mu.RLock()
	connected = s.lcuConnected
	client = s.lcuClient
	sgpID = s.sgpServerID
	summoner = s.summonerName
	s.mu.RUnlock()
	if sgpID == "" && client != nil {
		sgpID = client.SgpServerID()
	}
	return connected, client, sgpID, summoner
}

func (s *Server) buildStatus(ctx context.Context) contracts.EngineStatus {
	lcuConnected, _, sgpID, summonerName := s.currentLCU()
	mode := "sandbox"
	if lcuConnected && !s.forceSandbox {
		mode = "live"
	}

	replayReady := false
	if !s.forceSandbox && s.director != nil {
		probeCtx, cancel := context.WithTimeout(ctx, statusProbeTimeout)
		replayReady = s.director.ProbeReplayAPI(probeCtx)
		cancel()
	}

	cfgLookupPath := s.cfgPath
	if s.forceSandbox {
		cfgLookupPath = ""
	}
	cfgEnabled, _ := director.IsReplayApiEnabled(cfgLookupPath)

	rawCfg := store.RawByokConfig{Provider: "gemini"}
	credSource := "none"
	archivedCount := 0
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
		credSource = s.store.CredentialSource()
		archivedCount = s.store.CountMatches()
	}
	normCfg := byok.NormalizeConfig(rawCfg)

	if summonerName == "" && mode == "sandbox" {
		summonerName = "沙盒复盘"
	}

	followEnabled := false
	if s.director != nil {
		followEnabled = s.director.IsFollowEnabled()
	}

	prefs := s.currentPreferences()
	s.mu.RLock()
	realCount := 0
	for _, sum := range s.summaries {
		if !sandbox.IsSandboxMatch(sum) {
			realCount++
		}
	}
	s.mu.RUnlock()
	showingSandbox := s.forceSandbox || realCount == 0 || prefs.ShowSandboxMatches

	return contracts.EngineStatus{
		Mode:               mode,
		LcuConnected:       lcuConnected && !s.forceSandbox,
		SgpServerId:        sgpID,
		SummonerName:       summonerName,
		ReplayApiReady:     replayReady,
		ReplayCfgEnabled:   cfgEnabled,
		ByokConfigured:     byok.IsConfigured(normCfg),
		ActiveProvider:     normCfg.Provider,
		ActiveModel:        normCfg.Model,
		LcuWatcherActive:   s.watcherActive && !s.forceSandbox,
		ArchivedMatchCount: archivedCount,
		DirectorFollow:     followEnabled,
		CredentialSource:   credSource,
		AppSignature:       "riftsensei",
		RealMatchCount:     realCount,
		ShowingSandbox:     showingSandbox,
		HydratingCount:     int(s.hydratingCount.Load()),
		AppVersion:         AppVersion,
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildStatus(r.Context()))
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "SSE 不受支持")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch := make(chan contracts.LiveServerEvent, 32)
	s.eventsMu.Lock()
	s.eventSubs[ch] = struct{}{}
	s.eventsMu.Unlock()
	defer func() {
		s.eventsMu.Lock()
		delete(s.eventSubs, ch)
		s.eventsMu.Unlock()
	}()

	initial := s.buildStatus(r.Context())
	_ = writeSSEEvent(w, flusher, contracts.LiveServerEvent{
		Type:   "status",
		Status: &initial,
	})

	ticker := time.NewTicker(sseHeartbeatPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case evt := <-ch:
			if err := writeSSEEvent(w, flusher, evt); err != nil {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w io.Writer, flusher http.Flusher, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func (s *Server) handleListMatches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ListMatchSummaries())
}

func (s *Server) handleGetMatch(w http.ResponseWriter, r *http.Request) {
	matchID := strings.TrimSpace(r.PathValue("matchId"))
	if matchID == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少 matchId")
		return
	}

	if detail, ok := s.GetMatch(matchID); ok {
		// If this is a metadata-only .rofl match and LCU/SGP is now connected, try upgrading it on demand.
		if detail.Summary.RoflMetadataOnly && !s.forceSandbox && detail.Summary.GameId > 0 {
			_, lcuClient, _, _ := s.currentLCU()
			if lcuClient != nil {
				if loaded, _, err := lcuClient.GetMatchDetail(r.Context(), detail.Summary.GameId, detail.Summary.MatchId); err == nil && loaded != nil {
					loaded.Summary.Source = "rofl"
					loaded.Summary.RoflPath = detail.Summary.RoflPath
					norm := s.prepareMatch(*loaded)
					s.mu.Lock()
					s.matches[norm.Summary.MatchId] = norm
					s.summaries[norm.Summary.MatchId] = norm.Summary
					s.activeMatchID = norm.Summary.MatchId
					s.mu.Unlock()
					if s.store != nil {
						_ = s.store.SaveMatch(norm)
					}
					writeJSON(w, http.StatusOK, s.mergeAuditMarks(norm))
					return
				}
			}
		}
		s.mu.Lock()
		s.activeMatchID = detail.Summary.MatchId
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, detail)
		return
	}

	// Lazy hydrate from LCU/SGP when summary was registered without full timeline.
	s.mu.RLock()
	sum, hasSummary := s.summaries[matchID]
	s.mu.RUnlock()
	_, lcuClient, _, _ := s.currentLCU()
	if hasSummary && lcuClient != nil && !s.forceSandbox {
		loaded, _, err := lcuClient.GetMatchDetail(r.Context(), sum.GameId, sum.MatchId)
		if err == nil && loaded != nil {
			norm := s.prepareMatch(*loaded)
			s.mu.Lock()
			s.matches[norm.Summary.MatchId] = norm
			s.summaries[norm.Summary.MatchId] = norm.Summary
			s.activeMatchID = norm.Summary.MatchId
			s.mu.Unlock()
			if s.store != nil {
				_ = s.store.SaveMatch(norm)
			}
			writeJSON(w, http.StatusOK, s.mergeAuditMarks(norm))
			return
		}
	}

	writeJSONError(w, http.StatusNotFound, "未找到对局")
}

func (s *Server) handleImportMatches(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, importMaxBodyBytes)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "导入文件过大")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "导入内容为空")
		return
	}

	imported, err := s.parseImportedMatches(trimmed)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(imported) == 0 {
		writeJSONError(w, http.StatusBadRequest, "未解析到有效对局")
		return
	}

	var stored []contracts.MatchDetail
	for _, m := range imported {
		if m.Summary.Source == "" {
			m.Summary.Source = "import"
		}
		norm := s.prepareMatch(m)
		if norm.Summary.MatchId == "" {
			continue
		}
		s.mu.Lock()
		s.matches[norm.Summary.MatchId] = norm
		s.summaries[norm.Summary.MatchId] = norm.Summary
		s.activeMatchID = norm.Summary.MatchId
		s.mu.Unlock()

		if s.store != nil {
			_ = s.store.SaveMatch(norm)
		}
		sum := norm.Summary
		s.BroadcastEvent(contracts.LiveServerEvent{
			Type:  "match_added",
			Match: &sum,
		})
		stored = append(stored, s.mergeAuditMarks(norm))
	}

	if len(stored) == 0 {
		writeJSONError(w, http.StatusBadRequest, "导入对局缺少有效 matchId")
		return
	}
	// Return the first imported MatchDetail directly to match frontend store contract.
	writeJSON(w, http.StatusOK, stored[0])
}

func (s *Server) parseImportedMatches(raw []byte) ([]contracts.MatchDetail, error) {
	// Support top-level array of matches.
	if raw[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("JSON 数组格式错误: %w", err)
		}
		return s.parseMatchList(items)
	}

	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("JSON 格式错误: %w", err)
	}

	// Envelope { "matches": [...] }
	if matchesRaw, ok := envelope["matches"]; ok && len(matchesRaw) > 0 && string(matchesRaw) != "null" {
		var items []json.RawMessage
		if err := json.Unmarshal(matchesRaw, &items); err != nil {
			return nil, fmt.Errorf("matches 字段格式错误: %w", err)
		}
		return s.parseMatchList(items)
	}

	single, err := s.parseSingleMatch(raw, envelope)
	if err != nil {
		return nil, err
	}
	return []contracts.MatchDetail{single}, nil
}

func (s *Server) parseMatchList(items []json.RawMessage) ([]contracts.MatchDetail, error) {
	out := make([]contracts.MatchDetail, 0, len(items))
	var firstErr error
	for _, it := range items {
		t := bytes.TrimSpace(it)
		if len(t) == 0 {
			continue
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal(t, &env); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		m, err := s.parseSingleMatch(t, env)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("matches 列表为空")
	}
	return out, nil
}

func (s *Server) parseSingleMatch(raw []byte, env map[string]json.RawMessage) (contracts.MatchDetail, error) {
	// Direct MatchDetail payload.
	if sumRaw, hasSummary := env["summary"]; hasSummary && len(sumRaw) > 0 && string(sumRaw) != "null" {
		var detail contracts.MatchDetail
		if err := json.Unmarshal(raw, &detail); err != nil {
			return contracts.MatchDetail{}, fmt.Errorf("解析 MatchDetail 失败: %w", err)
		}
		if detail.Summary.MatchId == "" && detail.Summary.GameId > 0 {
			detail.Summary.MatchId = fmt.Sprintf("IMPORT_%d", detail.Summary.GameId)
		}
		if detail.Summary.MatchId == "" {
			return contracts.MatchDetail{}, errors.New("MatchDetail 缺少 summary.matchId")
		}
		return detail, nil
	}

	// Raw combined payload { "game": {...}, "timeline": {...} }.
	gameRaw := raw
	var timelineRaw json.RawMessage
	if g, ok := env["game"]; ok && len(g) > 0 && string(g) != "null" {
		gameRaw = g
	}
	if tl, ok := env["timeline"]; ok && len(tl) > 0 && string(tl) != "null" {
		timelineRaw = tl
	} else if frames, ok := env["frames"]; ok && len(frames) > 0 && string(frames) != "null" {
		timelineRaw = raw
	}

	_, _, serverID, _ := s.currentLCU()
	if serverID == "" {
		serverID = "TENCENT_HN10"
	}
	normalized, err := riotclient.NormalizeSGPOrLCU(gameRaw, timelineRaw, "", serverID)
	if err != nil {
		return contracts.MatchDetail{}, fmt.Errorf("解析 SGP/LCU 对局失败: %w", err)
	}
	return *normalized, nil
}

func (s *Server) prepareMatch(m contracts.MatchDetail) contracts.MatchDetail {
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
	if m.Summary.MatchId == "" && m.Summary.GameId > 0 {
		m.Summary.MatchId = fmt.Sprintf("IMPORT_%d", m.Summary.GameId)
	}

	if len(m.Samples) > 0 && needsWinProb(m.Samples) {
		m.Samples = pivots.ComputeWinProb(m.Samples, m.Summary.Side)
	}
	if len(m.Pivots) == 0 && len(m.Samples) > 0 {
		m.Pivots = pivots.DetectTopPivots(&m)
	}
	if len(m.Samples) > 0 {
		for i := range m.Pivots {
			if m.Pivots[i].Counterfactual == nil {
				m.Pivots[i].Counterfactual = pivots.ComputeCounterfactual(&m, m.Pivots[i])
			}
		}
	}
	m.Summary.PivotCount = len(m.Pivots)
	return m
}

func (s *Server) mergeAuditMarks(m contracts.MatchDetail) contracts.MatchDetail {
	if s.store != nil {
		m.AuditMarks = s.store.GetAuditMarks(m.Summary.MatchId)
	} else if m.AuditMarks == nil {
		m.AuditMarks = []contracts.RuleAuditMark{}
	}
	if m.Pivots == nil {
		m.Pivots = []contracts.PivotPoint{}
	}
	if m.Events == nil {
		m.Events = []contracts.MatchEvent{}
	}
	if m.Samples == nil {
		m.Samples = []contracts.TimelineSample{}
	}
	if m.Participants == nil {
		m.Participants = []contracts.ParticipantInfo{}
	}
	m.Summary.PivotCount = len(m.Pivots)
	return m
}

func needsWinProb(samples []contracts.TimelineSample) bool {
	if len(samples) == 0 {
		return false
	}
	first := samples[0].WpPct
	allEqual := true
	for _, s := range samples {
		if s.WpPct < 3.0 || s.WpPct > 97.0 {
			return true
		}
		if math.Abs(s.WpPct-first) > 1e-6 {
			allEqual = false
		}
	}
	return allEqual
}

func (s *Server) handleDirectorSeek(w http.ResponseWriter, r *http.Request) {
	var cmd contracts.DirectorCommand
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &cmd); err != nil {
		writeJSONError(w, http.StatusBadRequest, "导播指令 JSON 无效")
		return
	}
	var roflPath string
	if cmd.MatchId != "" {
		s.mu.Lock()
		s.activeMatchID = cmd.MatchId
		if existing, ok := s.matches[cmd.MatchId]; ok {
			roflPath = existing.Summary.RoflPath
		}
		s.mu.Unlock()
	}

	var ensureAndLaunchFn func(context.Context, int64, func(int)) error
	connected, lcuClient, _, _ := s.currentLCU()
	if connected && lcuClient != nil && !s.forceSandbox && cmd.GameId > 0 {
		ensureAndLaunchFn = func(ctx context.Context, gameId int64, onPct func(int)) error {
			err := lcuClient.EnsureReplayDownloaded(ctx, gameId, onPct)
			if err != nil && roflPath != "" {
				if lErr := s.tryLaunchLocalRoflFile(roflPath); lErr == nil {
					if onPct != nil {
						onPct(100)
					}
					return nil
				}
			}
			return err
		}
	} else if !s.forceSandbox && roflPath != "" {
		ensureAndLaunchFn = func(_ context.Context, _ int64, onPct func(int)) error {
			if err := s.tryLaunchLocalRoflFile(roflPath); err != nil {
				return err
			}
			if onPct != nil {
				onPct(100)
			}
			return nil
		}
	}

	resp := s.director.SeekAsync(r.Context(), cmd, ensureAndLaunchFn, func(msg string, pct int) {
		s.BroadcastEvent(contracts.LiveServerEvent{
			Type:        "director_progress",
			MessageCn:   msg,
			ProgressPct: pct,
		})
	})
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDirectorFollow(w http.ResponseWriter, r *http.Request) {
	next := !s.director.IsFollowEnabled()
	body, err := readLimitedBody(w, r, defaultMaxBodyBytes)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体过大")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.Unmarshal(trimmed, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "跟随指令 JSON 无效")
			return
		}
		if req.Enabled != nil {
			next = *req.Enabled
		}
	}

	s.director.SetFollowEnabled(next)
	status := s.buildStatus(r.Context())
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:   "status",
		Status: &status,
	})
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleDirectorEnableCfg(w http.ResponseWriter, r *http.Request) {
	targetEnabled := true
	if r.Body != nil {
		body, err := readLimitedBody(w, r, defaultMaxBodyBytes)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体过大")
			return
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 && string(trimmed) != "null" {
			var req struct {
				Enabled *bool `json:"enabled"`
			}
			if err := json.Unmarshal(trimmed, &req); err != nil {
				writeJSONError(w, http.StatusBadRequest, "开关参数 JSON 无效")
				return
			}
			if req.Enabled != nil {
				targetEnabled = *req.Enabled
			}
		}
	}

	prefs := s.currentPreferences()
	cfgLookupPath := s.cfgPath
	if prefs.GameCfgPath != "" || prefs.LeagueInstallDir != "" {
		if custom := director.DetectGameCfgWithCustom(prefs.GameCfgPath, prefs.LeagueInstallDir); custom != "" {
			cfgLookupPath = custom
		}
	}
	if s.forceSandbox {
		cfgLookupPath = ""
	}
	resolvedPath, usedSandbox, err := director.SetReplayApiOrSandbox(cfgLookupPath, targetEnabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":        false,
			"error":     err.Error(),
			"messageCn": "写入 game.cfg 失败",
		})
		return
	}

	if !usedSandbox && resolvedPath != "" {
		s.mu.Lock()
		s.cfgPath = resolvedPath
		s.mu.Unlock()
	}

	status := s.buildStatus(r.Context())
	valLabel := "1"
	actionVerb := "已启用"
	if !targetEnabled {
		valLabel = "0"
		actionVerb = "已关闭"
	}
	msg := fmt.Sprintf("已写入 game.cfg · EnableReplayApi=%s", valLabel)
	if usedSandbox {
		msg = fmt.Sprintf("沙盒模拟 · %s EnableReplayApi=%s", actionVerb, valLabel)
	}

	payload := struct {
		contracts.EngineStatus
		Ok        bool   `json:"ok"`
		MessageCn string `json:"messageCn"`
	}{
		EngineStatus: status,
		Ok:           true,
		MessageCn:    msg,
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusOK, []contracts.TacticalRule{})
		return
	}
	writeJSON(w, http.StatusOK, s.store.ListRules())
}

func (s *Server) handleSaveRule(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "规则存储未初始化")
		return
	}
	var req struct {
		Id        string `json:"id"`
		Title     string `json:"title"`
		Content   string `json:"content"`
		Scope     string `json:"scope"`
		Enabled   *bool  `json:"enabled"`
		CreatedAt string `json:"createdAt"`
	}
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "信条 JSON 无效")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	saved, err := s.store.SaveRule(contracts.TacticalRule{
		Id:        req.Id,
		Title:     req.Title,
		Content:   req.Content,
		Scope:     req.Scope,
		Enabled:   enabled,
		CreatedAt: req.CreatedAt,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidRule) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "规则存储未初始化")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少信条 ID")
		return
	}
	if err := s.store.DeleteRule(id); err != nil {
		if errors.Is(err, store.ErrRuleNotFound) {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDistillRules(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "规则存储未初始化")
		return
	}
	var req contracts.DistillRequest
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "提纯请求 JSON 无效")
		return
	}

	distilled, err := s.gateway.DistillRulesFromText(r.Context(), s.store.GetRawConfig(), req.RawText, req.Scope)
	if err != nil {
		if errors.Is(err, byok.ErrBYOKNotConfigured) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved := make([]contracts.TacticalRule, 0, len(distilled))
	for _, rule := range distilled {
		rule.Enabled = true
		item, saveErr := s.store.SaveRule(rule)
		if saveErr != nil {
			writeJSONError(w, http.StatusInternalServerError, saveErr.Error())
			return
		}
		saved = append(saved, item)
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleSemanticAudit(w http.ResponseWriter, r *http.Request) {
	matchID := strings.TrimSpace(r.PathValue("matchId"))
	if matchID == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少 matchId")
		return
	}
	detail, ok := s.GetMatch(matchID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "未找到对局")
		return
	}

	var rawCfg store.RawByokConfig
	var enabledRules []contracts.TacticalRule
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
		enabledRules = s.store.ListEnabledRules()
	}

	marks, err := s.gateway.RunSemanticAuditWithPrefs(r.Context(), rawCfg, detail, enabledRules, s.currentPreferences())
	if err != nil {
		if errors.Is(err, byok.ErrBYOKNotConfigured) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if marks == nil {
		marks = []contracts.RuleAuditMark{}
	}
	if s.store != nil {
		if err := s.store.SaveAuditMarks(matchID, marks); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:      "audit_done",
		MessageCn: matchID,
	})
	writeJSON(w, http.StatusOK, marks)
}

func (s *Server) handleAIFrame(w http.ResponseWriter, r *http.Request) {
	matchID := strings.TrimSpace(r.PathValue("matchId"))
	if matchID == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少 matchId")
		return
	}
	detail, ok := s.GetMatch(matchID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "未找到对局")
		return
	}

	req := contracts.FrameAnalysisRequest{MatchId: matchID}
	body, err := readLimitedBody(w, r, defaultMaxBodyBytes)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体过大")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		if err := json.Unmarshal(trimmed, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "解帧请求 JSON 无效")
			return
		}
		req.MatchId = matchID
	}

	var rawCfg store.RawByokConfig
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
	}

	resp, err := s.gateway.AnalyzeFrameWithPrefs(r.Context(), rawCfg, detail, req, s.currentPreferences())
	if err != nil {
		if errors.Is(err, byok.ErrBYOKNotConfigured) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusOK, contracts.ByokConfig{
			Provider: "gemini",
			Model:    "gemini-helium",
			BaseUrl:  "https://generativelanguage.googleapis.com",
		})
		return
	}
	writeJSON(w, http.StatusOK, s.store.GetConfig())
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusInternalServerError, "配置存储未初始化")
		return
	}
	var input contracts.ByokConfigInput
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "配置 JSON 无效")
		return
	}
	masked, err := s.store.SaveConfig(input)
	if err != nil {
		if errors.Is(err, store.ErrInvalidProvider) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	st := s.buildStatus(r.Context())
	s.BroadcastEvent(contracts.LiveServerEvent{
		Type:   "status",
		Status: &st,
	})
	writeJSON(w, http.StatusOK, masked)
}

func (s *Server) handleTestBYOK(w http.ResponseWriter, r *http.Request) {
	var rawCfg store.RawByokConfig
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
	}

	body, err := readLimitedBody(w, r, defaultMaxBodyBytes)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体过大")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		var input contracts.ByokConfigInput
		if err := json.Unmarshal(trimmed, &input); err != nil {
			writeJSONError(w, http.StatusBadRequest, "测试配置 JSON 无效")
			return
		}
		provider := store.NormalizeProvider(input.Provider)
		if provider == "" {
			provider = rawCfg.Provider
		}
		candidate := store.RawByokConfig{
			Provider: provider,
			Model:    strings.TrimSpace(input.Model),
			BaseURL:  strings.TrimSpace(input.BaseUrl),
		}
		if provider == rawCfg.Provider {
			if candidate.Model == "" {
				candidate.Model = rawCfg.Model
			}
			if candidate.BaseURL == "" {
				candidate.BaseURL = rawCfg.BaseURL
			}
		}
		inKey := strings.TrimSpace(input.ApiKey)
		switch {
		case inKey == "__CLEAR__":
			candidate.APIKey = ""
		case inKey != "" && !(provider == rawCfg.Provider && inKey == store.MaskAPIKey(rawCfg.APIKey)):
			candidate.APIKey = inKey
		case provider == rawCfg.Provider:
			candidate.APIKey = rawCfg.APIKey
		}
		rawCfg = byok.NormalizeConfig(candidate)
	}

	res := s.gateway.TestConnection(r.Context(), rawCfg)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req contracts.ChatRequest
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "对话请求 JSON 无效")
		return
	}

	var rawCfg store.RawByokConfig
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
	}

	resp := byok.RunChatTurn(r.Context(), byok.ToolContext{
		Store:    s.store,
		Matches:  s,
		Director: s.director.Seek,
		Gateway:  s.gateway,
	}, rawCfg, req)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	var req contracts.ChatRequest
	if err := decodeJSONBody(w, r, defaultMaxBodyBytes, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "对话请求 JSON 无效")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "SSE 不受支持")
		return
	}

	var rawCfg store.RawByokConfig
	if s.store != nil {
		rawCfg = s.store.GetRawConfig()
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var writeMu sync.Mutex
	byok.RunChatTurnStream(r.Context(), rawCfg, byok.ToolContext{
		Store:    s.store,
		Matches:  s,
		Director: s.director.Seek,
		Gateway:  s.gateway,
	}, req, func(evt contracts.ChatStreamEvent) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = writeSSEEvent(w, flusher, evt)
	})
}

func (s *Server) handleChampionIcon(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("file"))
	key = strings.TrimSuffix(key, ".png")
	key = strings.TrimSuffix(key, ".PNG")
	s.champIconFn(w, r, key)
}

func (s *Server) handleItemIcon(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("file"))
	id = strings.TrimSuffix(id, ".png")
	id = strings.TrimSuffix(id, ".PNG")
	s.itemIconFn(w, r, id)
}

func (s *Server) handleRiftMapTexture(w http.ResponseWriter, r *http.Request) {
	s.mapTextureFn(w, r)
}

func (s *Server) handleAdminShutdown(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		writeJSONError(w, http.StatusForbidden, "仅允许本机关闭服务")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	if s.shutdownFn != nil {
		fn := s.shutdownFn
		go func() {
			time.Sleep(80 * time.Millisecond)
			fn()
		}()
	}
}

func (s *Server) handleStaticSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	cleanPath := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(cleanPath, "/")

	if rel != "" && rel != "." {
		if data, info, ok := readStaticFile(s.staticFS, rel); ok && !info.IsDir() {
			if strings.HasPrefix(rel, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if rel == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			ct := mime.TypeByExtension(path.Ext(rel))
			if ct == "" {
				ct = http.DetectContentType(data)
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write(data)
			}
			return
		}
	}

	indexData, _, ok := readStaticFile(s.staticFS, "index.html")
	if !ok {
		http.Error(w, "embedded studio index.html not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(indexData)
	}
}

func readStaticFile(fsys fs.FS, rel string) ([]byte, fs.FileInfo, bool) {
	if fsys == nil || strings.Contains(rel, "..") {
		return nil, nil, false
	}
	f, err := fsys.Open(rel)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil, nil, false
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, false
	}
	return data, info, true
}

func readLimitedBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	limited := http.MaxBytesReader(w, r.Body, limit)
	defer limited.Close()
	return io.ReadAll(limited)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	data, err := readLimitedBody(w, r, limit)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("empty json body")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
