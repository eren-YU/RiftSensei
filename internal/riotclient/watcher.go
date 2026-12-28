package riotclient

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"riftsensei/internal/contracts"
)

const (
	defaultWatcherPollInterval = 3 * time.Second
	defaultIdleRefreshInterval = 15 * time.Second
)

// WatcherStatus captures the current live League Client watcher state.
type WatcherStatus struct {
	Connected     bool   `json:"connected"`
	GameflowPhase string `json:"gameflowPhase"`
	SgpServerID   string `json:"sgpServerId"`
	SummonerName  string `json:"summonerName"`
	PUUID         string `json:"puuid"`
}

// WatcherConfig configures a background LCU Watcher.
type WatcherConfig struct {
	PollInterval        time.Duration
	IdleRefreshInterval time.Duration
	Logger              *log.Logger
	DiscoverFn          func() (*LCUAuth, error)
	ClientFactory       func(*LCUAuth) *Client
	// HistoryLimitFn optionally returns how many recent match summaries to pull on initial connect/sync (defaults to 20).
	HistoryLimitFn func() int
	// OnConnected is invoked once when a new LCU connection succeeds (e.g. for gamedata.SyncFromLCU).
	OnConnected func(ctx context.Context, client *Client)
	// OnInitialMatches is invoked when initial match history summaries are fetched on connect so the server can register them immediately.
	OnInitialMatches func([]contracts.MatchSummary)
	// OnStatusChanged fires whenever Connected, GameflowPhase, SgpServerID, or SummonerName changes.
	OnStatusChanged func(WatcherStatus)
	// OnMatchAdded fires whenever a newly completed match is fetched after connecting.
	OnMatchAdded func(*contracts.MatchDetail)
}

// Watcher monitors the local League Client in the background:
//   - auto-connects when the client launches after RiftSensei
//   - disconnects cleanly when the client closes
//   - sleeps quietly during InProgress matches (zero in-game interference)
//   - auto-fetches newly finished matches within 3s of EndOfGame
type Watcher struct {
	cfg WatcherConfig

	mu             sync.RWMutex
	client         *Client
	status         WatcherStatus
	seenGameIDs    map[int64]bool
	seeded         bool
	wasInGame      bool
	lastMatchCheck time.Time
	running        bool
	cancel         context.CancelFunc
	wg             sync.WaitGroup
}

// NewWatcher creates a background LCU watcher with safe defaults.
func NewWatcher(cfg WatcherConfig) *Watcher {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultWatcherPollInterval
	}
	if cfg.IdleRefreshInterval <= 0 {
		cfg.IdleRefreshInterval = defaultIdleRefreshInterval
	}
	if cfg.DiscoverFn == nil {
		cfg.DiscoverFn = DiscoverLCU
	}
	if cfg.ClientFactory == nil {
		cfg.ClientFactory = func(auth *LCUAuth) *Client {
			return NewClient(auth, WithLogger(cfg.Logger))
		}
	}
	return &Watcher{
		cfg:         cfg,
		seenGameIDs: make(map[int64]bool),
	}
}

// Start begins polling in a background goroutine. Calling Start while already running is a no-op.
func (w *Watcher) Start(ctx context.Context) {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.running = true
	w.wg.Add(1)
	w.mu.Unlock()

	go func() {
		defer w.wg.Done()
		defer func() {
			w.mu.Lock()
			w.running = false
			w.mu.Unlock()
		}()

		// Perform an initial probe immediately so startup reflects live LCU state right away.
		w.Step(runCtx)

		ticker := time.NewTicker(w.cfg.PollInterval)
		defer ticker.Stop()

		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				w.Step(runCtx)
			}
		}
	}()
}

// Stop cancels the background watcher and waits for its goroutine to exit cleanly.
func (w *Watcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	w.cancel = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	w.wg.Wait()
}

// Client returns the active connected LCU Client, or nil if offline.
func (w *Watcher) Client() *Client {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.client
}

// Status returns a snapshot of the watcher's current status.
func (w *Watcher) Status() WatcherStatus {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.status
}

// Step executes a single poll cycle. Exported for deterministic unit testing.
func (w *Watcher) Step(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	w.mu.RLock()
	client := w.client
	prevPhase := w.status.GameflowPhase
	wasInGame := w.wasInGame
	lastCheck := w.lastMatchCheck
	w.mu.RUnlock()

	if client == nil {
		w.tryConnect(ctx)
		return
	}

	// Probe gameflow phase; connection errors cleanly disconnect.
	phase, err := client.GetGameflowPhase(ctx)
	if err != nil {
		if w.cfg.Logger != nil {
			w.cfg.Logger.Printf("riotclient watcher: LCU disconnected (%v)", err)
		}
		w.disconnect()
		return
	}
	phase = strings.TrimSpace(phase)
	w.updateStatus(func(s *WatcherStatus) {
		s.GameflowPhase = phase
	})

	// Zero in-game interference: sleep quietly while the player is actively inside a match.
	if strings.EqualFold(phase, "InProgress") {
		w.mu.Lock()
		w.wasInGame = true
		w.mu.Unlock()
		return
	}

	// Refresh summoner/region metadata lazily if still empty.
	if w.Status().PUUID == "" || w.Status().SgpServerID == "" {
		w.refreshMeta(ctx, client)
	}

	now := time.Now()
	isPostGame := isPostGamePhase(phase)
	justLeftGame := wasInGame && !strings.EqualFold(phase, "InProgress")
	idleDue := lastCheck.IsZero() || now.Sub(lastCheck) >= w.cfg.IdleRefreshInterval

	if isPostGame || justLeftGame || (prevPhase != phase && isPostGame) || idleDue {
		w.mu.Lock()
		w.wasInGame = false
		w.lastMatchCheck = now
		w.mu.Unlock()
		w.pollNewMatches(ctx, client)
	}
}

func (w *Watcher) tryConnect(ctx context.Context) {
	auth, err := w.cfg.DiscoverFn()
	if err != nil || auth == nil {
		return
	}
	client := w.cfg.ClientFactory(auth)
	if client == nil {
		return
	}

	// Verify the LCU is actually responding before announcing connected.
	phase, err := client.GetGameflowPhase(ctx)
	if err != nil {
		// Fall back to checking current-summoner in case gameflow plugin isn't mounted yet.
		if _, sumErr := client.GetCurrentSummoner(ctx); sumErr != nil {
			return
		}
		phase = "None"
	}

	var sumName, puuid, sgpID string
	if s, err := client.GetCurrentSummoner(ctx); err == nil && s != nil {
		sumName = s.Name()
		puuid = s.PUUID
	}
	_, _, _ = client.GetRegionLocale(ctx)
	sgpID = client.SgpServerID()

	w.mu.Lock()
	w.client = client
	w.seeded = false
	w.seenGameIDs = make(map[int64]bool)
	w.wasInGame = strings.EqualFold(phase, "InProgress")
	w.lastMatchCheck = time.Time{}
	prev := w.status
	next := WatcherStatus{
		Connected:     true,
		GameflowPhase: phase,
		SgpServerID:   sgpID,
		SummonerName:  sumName,
		PUUID:         puuid,
	}
	w.status = next
	w.mu.Unlock()

	if prev != next && w.cfg.OnStatusChanged != nil {
		w.cfg.OnStatusChanged(next)
	}
	if w.cfg.OnConnected != nil {
		w.cfg.OnConnected(ctx, client)
	}

	// If not currently in-game, seed recent match IDs immediately so only future games trigger OnMatchAdded.
	if !strings.EqualFold(phase, "InProgress") {
		w.pollNewMatches(ctx, client)
		w.mu.Lock()
		w.lastMatchCheck = time.Now()
		w.mu.Unlock()
	}
}

func (w *Watcher) refreshMeta(ctx context.Context, client *Client) {
	var sumName, puuid string
	if s, err := client.GetCurrentSummoner(ctx); err == nil && s != nil {
		sumName = s.Name()
		puuid = s.PUUID
	}
	_, _, _ = client.GetRegionLocale(ctx)
	sgpID := client.SgpServerID()

	w.updateStatus(func(s *WatcherStatus) {
		if sumName != "" {
			s.SummonerName = sumName
		}
		if puuid != "" {
			s.PUUID = puuid
		}
		if sgpID != "" {
			s.SgpServerID = sgpID
		}
	})
}

func (w *Watcher) historyLimit() int {
	if w.cfg.HistoryLimitFn != nil {
		n := w.cfg.HistoryLimitFn()
		if n >= 5 && n <= 100 {
			return n
		}
	}
	return 20
}

// SyncRecentSummaries actively queries up to limit recent match summaries via the live LCU/SGP client
// (or attempts a fresh connection probe first) and updates seenGameIDs safely.
func (w *Watcher) SyncRecentSummaries(ctx context.Context, limit int) ([]contracts.MatchSummary, error) {
	if limit <= 0 {
		limit = w.historyLimit()
	}
	w.mu.RLock()
	client := w.client
	phase := w.status.GameflowPhase
	w.mu.RUnlock()

	if client == nil {
		w.tryConnect(ctx)
		w.mu.RLock()
		client = w.client
		phase = w.status.GameflowPhase
		w.mu.RUnlock()
	}
	if client == nil {
		return nil, ErrLCUNotFound
	}
	if strings.EqualFold(phase, "InProgress") {
		return nil, nil
	}

	summaries, _, err := client.ListMatches(ctx, 0, limit)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	for _, m := range summaries {
		if m.GameId > 0 {
			w.seenGameIDs[m.GameId] = true
		}
	}
	w.seeded = true
	w.lastMatchCheck = time.Now()
	w.mu.Unlock()
	return summaries, nil
}

func (w *Watcher) pollNewMatches(ctx context.Context, client *Client) {
	limit := w.historyLimit()
	summaries, _, err := client.ListMatches(ctx, 0, limit)
	if err != nil {
		return
	}

	w.mu.Lock()
	seeded := w.seeded
	if !seeded {
		for _, m := range summaries {
			if m.GameId > 0 {
				w.seenGameIDs[m.GameId] = true
			}
		}
		w.seeded = true
		w.mu.Unlock()
		if w.cfg.OnInitialMatches != nil && len(summaries) > 0 {
			w.cfg.OnInitialMatches(summaries)
		}
		return
	}

	var fresh []contracts.MatchSummary
	for _, m := range summaries {
		if m.GameId <= 0 || w.seenGameIDs[m.GameId] {
			continue
		}
		fresh = append(fresh, m)
	}
	w.mu.Unlock()

	for _, m := range fresh {
		if ctx.Err() != nil {
			return
		}
		detail, _, err := client.GetMatchDetail(ctx, m.GameId, m.MatchId)
		if err != nil || detail == nil {
			continue
		}
		w.mu.Lock()
		if w.seenGameIDs[m.GameId] {
			w.mu.Unlock()
			continue
		}
		w.seenGameIDs[m.GameId] = true
		w.mu.Unlock()

		if w.cfg.OnMatchAdded != nil {
			w.cfg.OnMatchAdded(detail)
		}
	}
}

func (w *Watcher) disconnect() {
	w.mu.Lock()
	w.client = nil
	w.seeded = false
	w.wasInGame = false
	w.seenGameIDs = make(map[int64]bool)
	prev := w.status
	next := WatcherStatus{}
	w.status = next
	w.mu.Unlock()

	if prev != next && w.cfg.OnStatusChanged != nil {
		w.cfg.OnStatusChanged(next)
	}
}

func (w *Watcher) updateStatus(mutate func(*WatcherStatus)) {
	w.mu.Lock()
	prev := w.status
	next := prev
	mutate(&next)
	w.status = next
	w.mu.Unlock()

	if prev != next && w.cfg.OnStatusChanged != nil {
		w.cfg.OnStatusChanged(next)
	}
}

func isPostGamePhase(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "endofgame", "preendofgame", "waitingforstats":
		return true
	default:
		return false
	}
}
