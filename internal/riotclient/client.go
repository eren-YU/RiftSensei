package riotclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"riftsensei/internal/contracts"
)

const (
	defaultHTTPTimeout       = 12 * time.Second
	defaultReplayPollEvery   = 1 * time.Second
	defaultReplayWaitTimeout = 45 * time.Second
	maxResponseBytes         = 32 << 20 // 32 MiB cap for match detail/timeline payloads
)

var (
	// ErrNonLoopbackLCU prevents the loopback self-signed TLS client from ever hitting a remote host.
	ErrNonLoopbackLCU = errors.New("lcu client refuses non-loopback target host")
	// ErrSGPUnavailable indicates SGP cannot be queried (missing serverId, auth token, or remote failure).
	ErrSGPUnavailable = errors.New("sgp endpoint unavailable")
)

// Summoner represents the response from GET /lol-summoner/v1/current-summoner.
type Summoner struct {
	SummonerID    int64  `json:"summonerId"`
	AccountID     int64  `json:"accountId"`
	PUUID         string `json:"puuid"`
	DisplayName   string `json:"displayName"`
	GameName      string `json:"gameName"`
	TagLine       string `json:"tagLine"`
	ProfileIconID int    `json:"profileIconId"`
	SummonerLevel int    `json:"summonerLevel"`
}

// Name returns the preferred display name (Riot ID gameName#tagLine or legacy displayName).
func (s *Summoner) Name() string {
	if s == nil {
		return ""
	}
	if s.GameName != "" {
		if s.TagLine != "" {
			return s.GameName + "#" + s.TagLine
		}
		return s.GameName
	}
	return s.DisplayName
}

// EntitlementsToken represents the response from GET /entitlements/v1/token.
type EntitlementsToken struct {
	AccessToken  string   `json:"accessToken"`
	Token        string   `json:"token"`
	Subject      string   `json:"subject"`
	Issuer       string   `json:"issuer"`
	Entitlements []string `json:"entitlements"`
}

// ReplayMetadata represents the response from GET /lol-replays/v1/metadata/{gameId}.
type ReplayMetadata struct {
	GameID           int64  `json:"gameId"`
	State            string `json:"state"`
	DownloadProgress int    `json:"downloadProgress"`
	Lost             bool   `json:"lost"`
}

// SGPMatchesResponse represents the envelope returned by SGP match-history-query endpoints.
type SGPMatchesResponse struct {
	Games []json.RawMessage `json:"games"`
}

// Option configures a Client instance.
type Option func(*Client)

// WithLCUHTTPClient overrides the HTTP client used for loopback LCU requests.
func WithLCUHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.lcuHTTP = hc
		}
	}
}

// WithSGPHTTPClient overrides the HTTP client used for remote SGP requests (e.g. in tests).
func WithSGPHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.sgpHTTP = hc
		}
	}
}

// WithSGPBaseURL overrides the resolved SGP base URL (primarily for mock httptest servers).
func WithSGPBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.sgpBaseOverride = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// WithSGPServerID pre-populates the SGP server ID (e.g. "TENCENT_HN10").
func WithSGPServerID(serverID string) Option {
	return func(c *Client) {
		c.sgpServerID = strings.TrimSpace(serverID)
	}
}

// WithTimeout configures HTTP timeouts for both LCU and SGP clients created by default.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.timeout = d
		}
	}
}

// WithReplayPollInterval configures the polling cadence used by EnsureReplayDownloaded.
func WithReplayPollInterval(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.replayPollEvery = d
		}
	}
}

// WithLogger configures an optional logger for non-fatal SGP->LCU fallback diagnostics.
func WithLogger(l *log.Logger) Option {
	return func(c *Client) {
		c.logger = l
	}
}

// Client is a read-only HTTPS client for local LCU and remote SGP APIs,
// plus official League Client `.rofl` replay download/watch helpers.
//
// Security invariant: self-signed TLS certificates are accepted ONLY for verified
// loopback addresses (127.0.0.1 / localhost / ::1) on the LCU transport.
// The SGP transport strictly enforces TLS 1.2+ certificate verification.
type Client struct {
	auth            *LCUAuth
	lcuHTTP         *http.Client
	sgpHTTP         *http.Client
	sgpBaseOverride string
	timeout         time.Duration
	replayPollEvery time.Duration
	logger          *log.Logger

	mu                 sync.RWMutex
	summoner           *Summoner
	entitlements       *EntitlementsToken
	leagueSessionToken string
	region             string
	rsoPlatform        string
	sgpServerID        string
}

// NewClient creates a Client bound to the supplied LCUAuth credentials.
func NewClient(auth *LCUAuth, opts ...Option) *Client {
	c := &Client{
		auth:            auth,
		timeout:         defaultHTTPTimeout,
		replayPollEvery: defaultReplayPollEvery,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	if c.lcuHTTP == nil {
		c.lcuHTTP = newLoopbackLCUHTTPClient(c.timeout)
	}
	if c.sgpHTTP == nil {
		c.sgpHTTP = newStrictSGPHTTPClient(c.timeout)
	}
	return c
}

// DiscoverAndConnect locates a running League Client and returns a ready Client.
// Returns ErrLCUNotFound cleanly when no client is running.
func DiscoverAndConnect(opts ...Option) (*Client, error) {
	auth, err := DiscoverLCU()
	if err != nil {
		return nil, err
	}
	return NewClient(auth, opts...), nil
}

// newLoopbackLCUHTTPClient builds an HTTP client that tolerates League's self-signed
// certificate ONLY for loopback addresses (127.0.0.1, localhost, ::1).
func newLoopbackLCUHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			// Loopback-only: validated both in DialContext and before every request.
			InsecureSkipVerify: true, //nolint:gosec // strictly restricted to loopback LCU hosts
			MinVersion:         tls.VersionTLS12,
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !isLoopbackHost(host) {
				return nil, fmt.Errorf("%w: %s", ErrNonLoopbackLCU, host)
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

// newStrictSGPHTTPClient enforces full TLS certificate verification for remote SGP endpoints.
func newStrictSGPHTTPClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: false,
		MinVersion:         tls.VersionTLS12,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(strings.ToLower(host)), "[]")
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func validateLoopbackURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if !isLoopbackHost(u.Hostname()) {
		return fmt.Errorf("%w: %s", ErrNonLoopbackLCU, u.Hostname())
	}
	return nil
}

// Auth returns the active LCUAuth credentials.
func (c *Client) Auth() *LCUAuth {
	return c.auth
}

// SgpServerID returns the resolved SGP server ID, if known.
func (c *Client) SgpServerID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sgpServerID
}

// GetCurrentSummoner fetches GET /lol-summoner/v1/current-summoner and caches the result.
func (c *Client) GetCurrentSummoner(ctx context.Context) (*Summoner, error) {
	var s Summoner
	if err := c.lcuGetJSON(ctx, "/lol-summoner/v1/current-summoner", &s); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.summoner = &s
	c.mu.Unlock()
	return &s, nil
}

// GetEntitlementsToken fetches GET /entitlements/v1/token and caches the result.
func (c *Client) GetEntitlementsToken(ctx context.Context) (*EntitlementsToken, error) {
	var tok EntitlementsToken
	if err := c.lcuGetJSON(ctx, "/entitlements/v1/token", &tok); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.entitlements = &tok
	c.mu.Unlock()
	return &tok, nil
}

// GetLeagueSessionToken fetches GET /lol-league-session/v1/league-session-token and caches it.
// Handles both a bare JSON string ("eyJ...") and a wrapped object ({"token":"..."}).
func (c *Client) GetLeagueSessionToken(ctx context.Context) (string, error) {
	raw, err := c.lcuGetRaw(ctx, "/lol-league-session/v1/league-session-token")
	if err != nil {
		return "", err
	}
	tok, err := parseTokenPayload(raw)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.leagueSessionToken = tok
	c.mu.Unlock()
	return tok, nil
}

func parseTokenPayload(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errors.New("empty league session token response")
	}
	var asString string
	if err := json.Unmarshal(trimmed, &asString); err == nil {
		asString = strings.TrimSpace(asString)
		if asString != "" {
			return asString, nil
		}
	}
	var asObj struct {
		Token       string `json:"token"`
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(trimmed, &asObj); err == nil {
		if t := strings.TrimSpace(asObj.Token); t != "" {
			return t, nil
		}
		if t := strings.TrimSpace(asObj.AccessToken); t != "" {
			return t, nil
		}
	}
	return "", errors.New("unrecognized league session token payload")
}

// GetRegionLocale detects the client region and RSO platform ID from LCU endpoints
// and updates SgpServerID using GetSgpServerId.
func (c *Client) GetRegionLocale(ctx context.Context) (region, rsoPlatform string, err error) {
	var rsoAuth struct {
		Region      string `json:"region"`
		RSOPlatform string `json:"currentPlatformId"`
		PlatformID  string `json:"platformId"`
	}
	if rsoErr := c.lcuGetJSON(ctx, "/lol-rso-auth/v1/authorization", &rsoAuth); rsoErr == nil {
		region = rsoAuth.Region
		rsoPlatform = rsoAuth.RSOPlatform
		if rsoPlatform == "" {
			rsoPlatform = rsoAuth.PlatformID
		}
	}

	if region == "" || rsoPlatform == "" {
		var rl struct {
			Region string `json:"region"`
			Locale string `json:"locale"`
		}
		if rlErr := c.lcuGetJSON(ctx, "/riotclient/region-locale", &rl); rlErr == nil && region == "" {
			region = rl.Region
		}
	}

	if rsoPlatform == "" {
		var env struct {
			PlatformID string `json:"platformId"`
			Region     string `json:"region"`
		}
		if envErr := c.lcuGetJSON(ctx, "/lol-platform-config/v1/initial-configuration-complete", &env); envErr == nil {
			if rsoPlatform == "" {
				rsoPlatform = env.PlatformID
			}
			if region == "" {
				region = env.Region
			}
		}
	}

	serverID := GetSgpServerId(region, rsoPlatform)
	c.mu.Lock()
	if region != "" {
		c.region = region
	}
	if rsoPlatform != "" {
		c.rsoPlatform = rsoPlatform
	}
	if serverID != "" {
		c.sgpServerID = serverID
	}
	c.mu.Unlock()

	if region == "" && rsoPlatform == "" {
		return "", "", errors.New("unable to detect region or rsoPlatformId from LCU")
	}
	return region, rsoPlatform, nil
}

// FetchSGPSummary calls SGP GET /match-history-query/v1/products/lol/player/{puuid}/SUMMARY.
func (c *Client) FetchSGPSummary(ctx context.Context, puuid string, begIndex, endIndex int, tag string) (*SGPMatchesResponse, error) {
	if strings.TrimSpace(puuid) == "" {
		return nil, errors.New("puuid is required for SGP summary query")
	}
	count := endIndex - begIndex
	if count <= 0 {
		count = 20
	}
	if begIndex < 0 {
		begIndex = 0
	}

	q := url.Values{}
	q.Set("startIndex", strconv.Itoa(begIndex))
	q.Set("count", strconv.Itoa(count))
	if strings.TrimSpace(tag) != "" {
		q.Set("tag", strings.TrimSpace(tag))
	}

	path := fmt.Sprintf("/match-history-query/v1/products/lol/player/%s/SUMMARY?%s", url.PathEscape(puuid), q.Encode())
	raw, err := c.sgpGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}

	var resp SGPMatchesResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		// Some mock or legacy servers return a bare array of games.
		var games []json.RawMessage
		if arrErr := json.Unmarshal(raw, &games); arrErr == nil {
			return &SGPMatchesResponse{Games: games}, nil
		}
		return nil, fmt.Errorf("decode SGP SUMMARY response: %w", err)
	}
	return &resp, nil
}

// FetchSGPPlayerDetails calls SGP GET /match-history-query/v1/products/lol/player/{puuid}/DETAILS.
func (c *Client) FetchSGPPlayerDetails(ctx context.Context, puuid string, begIndex, endIndex int, tag string) (*SGPMatchesResponse, error) {
	if strings.TrimSpace(puuid) == "" {
		return nil, errors.New("puuid is required for SGP player details query")
	}
	count := endIndex - begIndex
	if count <= 0 {
		count = 20
	}
	if begIndex < 0 {
		begIndex = 0
	}

	q := url.Values{}
	q.Set("startIndex", strconv.Itoa(begIndex))
	q.Set("count", strconv.Itoa(count))
	if strings.TrimSpace(tag) != "" {
		q.Set("tag", strings.TrimSpace(tag))
	}

	path := fmt.Sprintf("/match-history-query/v1/products/lol/player/%s/DETAILS?%s", url.PathEscape(puuid), q.Encode())
	raw, err := c.sgpGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}

	var resp SGPMatchesResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode SGP DETAILS response: %w", err)
	}
	return &resp, nil
}

// FetchSGPGameDetails calls SGP GET /match-history-query/v1/products/lol/{matchId}/DETAILS.
func (c *Client) FetchSGPGameDetails(ctx context.Context, matchId string) (json.RawMessage, error) {
	id := strings.TrimSpace(matchId)
	if id == "" {
		return nil, errors.New("matchId is required for SGP game details query")
	}
	path := fmt.Sprintf("/match-history-query/v1/products/lol/%s/DETAILS", url.PathEscape(id))
	raw, err := c.sgpGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// FetchLCUMatchHistory calls GET /lol-match-history/v1/products/lol/current-summoner/matches.
func (c *Client) FetchLCUMatchHistory(ctx context.Context, begIndex, endIndex int) ([]json.RawMessage, error) {
	if begIndex < 0 {
		begIndex = 0
	}
	if endIndex <= begIndex {
		endIndex = begIndex + 20
	}
	path := fmt.Sprintf("/lol-match-history/v1/products/lol/current-summoner/matches?begIndex=%d&endIndex=%d", begIndex, endIndex)
	raw, err := c.lcuGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}

	var wrapper struct {
		Games struct {
			Games []json.RawMessage `json:"games"`
		} `json:"games"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Games.Games != nil {
		return wrapper.Games.Games, nil
	}

	// Alternative flat shape: { "games": [...] }
	var flat struct {
		Games []json.RawMessage `json:"games"`
	}
	if err := json.Unmarshal(raw, &flat); err == nil && flat.Games != nil {
		return flat.Games, nil
	}

	return nil, errors.New("unrecognized LCU match history response shape")
}

// FetchLCUGame calls GET /lol-match-history/v1/games/{gameId}.
func (c *Client) FetchLCUGame(ctx context.Context, gameId int64) (json.RawMessage, error) {
	path := fmt.Sprintf("/lol-match-history/v1/games/%d", gameId)
	raw, err := c.lcuGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// FetchLCUTimeline calls GET /lol-match-history/v1/game-timelines/{gameId}.
func (c *Client) FetchLCUTimeline(ctx context.Context, gameId int64) (json.RawMessage, error) {
	path := fmt.Sprintf("/lol-match-history/v1/game-timelines/%d", gameId)
	raw, err := c.lcuGetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// ListMatches fetches recent matches via SGP SUMMARY first and seamlessly falls back
// to the local LCU match-history endpoint on any SGP failure.
// Returns the normalized summaries and the source used ("sgp" or "lcu").
func (c *Client) ListMatches(ctx context.Context, begIndex, endIndex int) ([]contracts.MatchSummary, string, error) {
	puuid, serverID := c.ensureSessionMeta(ctx)

	if puuid != "" && c.canQuerySGP(ctx, serverID) {
		if resp, err := c.FetchSGPSummary(ctx, puuid, begIndex, endIndex, ""); err == nil && len(resp.Games) > 0 {
			summaries := make([]contracts.MatchSummary, 0, len(resp.Games))
			for _, g := range resp.Games {
				sum, normErr := NormalizeSummary(g, puuid, serverID)
				if normErr == nil && sum.GameId != 0 {
					summaries = append(summaries, sum)
				}
			}
			if len(summaries) > 0 {
				return summaries, "sgp", nil
			}
		} else if err != nil && c.logger != nil {
			c.logger.Printf("riotclient: SGP SUMMARY failed (%v), falling back to LCU", err)
		}
	}

	rawGames, err := c.FetchLCUMatchHistory(ctx, begIndex, endIndex)
	if err != nil {
		return nil, "", fmt.Errorf("fetch LCU match history: %w", err)
	}
	summaries := make([]contracts.MatchSummary, 0, len(rawGames))
	for _, g := range rawGames {
		sum, normErr := NormalizeSummary(g, puuid, serverID)
		if normErr == nil && sum.GameId != 0 {
			summaries = append(summaries, sum)
		}
	}
	return summaries, "lcu", nil
}

// GetMatchDetail fetches a complete match detail + 10s interpolated timeline.
// Tries SGP DETAILS first and seamlessly falls back to local LCU /games/{id} + /game-timelines/{id}.
// Returns the normalized MatchDetail and the source used ("sgp" or "lcu").
func (c *Client) GetMatchDetail(ctx context.Context, gameId int64, matchId string) (*contracts.MatchDetail, string, error) {
	puuid, serverID := c.ensureSessionMeta(ctx)
	resolvedMatchID := strings.TrimSpace(matchId)
	if resolvedMatchID == "" && gameId > 0 {
		resolvedMatchID = buildMatchID(serverID, gameId)
	}

	if resolvedMatchID != "" && c.canQuerySGP(ctx, serverID) {
		if rawDetail, err := c.FetchSGPGameDetails(ctx, resolvedMatchID); err == nil && len(rawDetail) > 0 {
			gameRaw, timelineRaw := splitSGPDetailsPayload(rawDetail)
			if detail, normErr := NormalizeSGPOrLCU(gameRaw, timelineRaw, puuid, serverID); normErr == nil {
				return detail, "sgp", nil
			} else if c.logger != nil {
				c.logger.Printf("riotclient: SGP DETAILS normalize failed (%v), falling back to LCU", normErr)
			}
		} else if err != nil && c.logger != nil {
			c.logger.Printf("riotclient: SGP DETAILS failed (%v), falling back to LCU", err)
		}
	}

	if gameId <= 0 {
		gameId = parseGameIDFromMatchID(resolvedMatchID)
	}
	if gameId <= 0 {
		return nil, "", errors.New("valid gameId is required for LCU match detail fallback")
	}

	gameRaw, err := c.FetchLCUGame(ctx, gameId)
	if err != nil {
		return nil, "", fmt.Errorf("fetch LCU game %d: %w", gameId, err)
	}
	timelineRaw, err := c.FetchLCUTimeline(ctx, gameId)
	if err != nil {
		if c.logger != nil {
			c.logger.Printf("riotclient: LCU timeline %d unavailable (%v), normalizing game only", gameId, err)
		}
		timelineRaw = nil
	}

	detail, err := NormalizeSGPOrLCU(gameRaw, timelineRaw, puuid, serverID)
	if err != nil {
		return nil, "", fmt.Errorf("normalize match %d: %w", gameId, err)
	}
	return detail, "lcu", nil
}

// DownloadReplay triggers POST /lol-replays/v1/rofls/{gameId}/download via the local LCU.
func (c *Client) DownloadReplay(ctx context.Context, gameId int64) error {
	path := fmt.Sprintf("/lol-replays/v1/rofls/%d/download", gameId)
	body := map[string]string{"componentType": "replay-button_match-history"}
	_, err := c.lcuPostJSON(ctx, path, body)
	return err
}

// WatchReplay triggers POST /lol-replays/v1/rofls/{gameId}/watch via the local LCU.
func (c *Client) WatchReplay(ctx context.Context, gameId int64) error {
	path := fmt.Sprintf("/lol-replays/v1/rofls/%d/watch", gameId)
	body := map[string]string{"componentType": "replay-button_match-history"}
	_, err := c.lcuPostJSON(ctx, path, body)
	return err
}

// GetReplayMetadata fetches GET /lol-replays/v1/metadata/{gameId} via the local LCU.
func (c *Client) GetReplayMetadata(ctx context.Context, gameId int64) (*ReplayMetadata, error) {
	path := fmt.Sprintf("/lol-replays/v1/metadata/%d", gameId)
	var meta ReplayMetadata
	if err := c.lcuGetJSON(ctx, path, &meta); err != nil {
		return nil, err
	}
	if meta.GameID == 0 {
		meta.GameID = gameId
	}
	return &meta, nil
}

// GetGameflowPhase reads GET /lol-gameflow/v1/gameflow-phase (e.g. "None", "ChampSelect", "InProgress", "EndOfGame").
func (c *Client) GetGameflowPhase(ctx context.Context) (string, error) {
	raw, err := c.lcuGetRaw(ctx, "/lol-gameflow/v1/gameflow-phase")
	if err != nil {
		return "", err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", nil
	}
	var phase string
	if err := json.Unmarshal(trimmed, &phase); err == nil {
		return strings.TrimSpace(phase), nil
	}
	return strings.Trim(strings.TrimSpace(string(trimmed)), `"`), nil
}

// FetchLCUJSON performs a read-only authenticated GET against an LCU asset/JSON endpoint
// (suitable for passing directly to gamedata.SyncFromLCU).
func (c *Client) FetchLCUJSON(ctx context.Context, path string) ([]byte, error) {
	return c.lcuGetRaw(ctx, path)
}

// EnsureReplayDownloaded verifies replay availability via /lol-replays/v1/metadata/{gameId},
// triggers /download when needed, polls until downloadable/watchable (emitting progress percentages),
// and finally launches the official 3D client via WatchReplay.
func (c *Client) EnsureReplayDownloaded(ctx context.Context, gameId int64, onProgress func(pct int)) error {
	if gameId <= 0 {
		return errors.New("valid gameId is required to launch replay")
	}

	report := func(pct int) {
		if onProgress == nil {
			return
		}
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		onProgress(pct)
	}

	meta, err := c.GetReplayMetadata(ctx, gameId)
	if err == nil && meta != nil {
		state := strings.ToLower(strings.TrimSpace(meta.State))
		if isReplayReadyState(state) {
			report(100)
			return c.WatchReplay(ctx, gameId)
		}
		if state == "lost" || meta.Lost || state == "incompatible" {
			return fmt.Errorf("replay %d unavailable (state=%s)", gameId, meta.State)
		}
		if meta.DownloadProgress > 0 {
			report(meta.DownloadProgress)
		}
		if state != "downloading" && state != "checking" {
			if dlErr := c.DownloadReplay(ctx, gameId); dlErr != nil {
				return fmt.Errorf("trigger replay %d download: %w", gameId, dlErr)
			}
		}
	} else {
		if dlErr := c.DownloadReplay(ctx, gameId); dlErr != nil {
			return fmt.Errorf("trigger replay %d download: %w", gameId, dlErr)
		}
		report(5)
	}

	pollEvery := c.replayPollEvery
	if pollEvery <= 0 {
		pollEvery = defaultReplayPollEvery
	}
	waitCtx, cancel := context.WithTimeout(ctx, defaultReplayWaitTimeout)
	defer cancel()

	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()

	for {
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("timed out waiting for replay %d download: %w", gameId, waitCtx.Err())
		case <-ticker.C:
			m, mErr := c.GetReplayMetadata(waitCtx, gameId)
			if mErr != nil || m == nil {
				continue
			}
			state := strings.ToLower(strings.TrimSpace(m.State))
			if isReplayReadyState(state) {
				report(100)
				return c.WatchReplay(waitCtx, gameId)
			}
			if state == "lost" || m.Lost || state == "incompatible" {
				return fmt.Errorf("replay %d download failed (state=%s)", gameId, m.State)
			}
			if m.DownloadProgress > 0 {
				report(m.DownloadProgress)
			}
		}
	}
}

func isReplayReadyState(state string) bool {
	switch state {
	case "found", "watch", "downloaded":
		return true
	default:
		return false
	}
}

func (c *Client) ensureSessionMeta(ctx context.Context) (puuid, serverID string) {
	c.mu.RLock()
	if c.summoner != nil {
		puuid = c.summoner.PUUID
	}
	serverID = c.sgpServerID
	c.mu.RUnlock()

	if puuid == "" {
		if s, err := c.GetCurrentSummoner(ctx); err == nil && s != nil {
			puuid = s.PUUID
		}
	}
	if serverID == "" {
		_, _, _ = c.GetRegionLocale(ctx)
		c.mu.RLock()
		serverID = c.sgpServerID
		c.mu.RUnlock()
	}
	return puuid, serverID
}

func (c *Client) canQuerySGP(ctx context.Context, serverID string) bool {
	if _, err := c.sgpBaseURL(serverID); err != nil {
		return false
	}
	if _, err := c.resolveSGToken(ctx); err != nil {
		return false
	}
	return true
}

func (c *Client) sgpBaseURL(serverID string) (string, error) {
	if c.sgpBaseOverride != "" {
		return c.sgpBaseOverride, nil
	}
	if serverID == "" {
		return "", ErrSGPUnavailable
	}
	base, ok := SGPServerURL(serverID)
	if !ok {
		return "", fmt.Errorf("%w: unknown serverId %q", ErrSGPUnavailable, serverID)
	}
	return strings.TrimRight(base, "/"), nil
}

func (c *Client) resolveSGToken(ctx context.Context) (string, error) {
	c.mu.RLock()
	cachedSession := c.leagueSessionToken
	var cachedEnt string
	if c.entitlements != nil {
		cachedEnt = c.entitlements.AccessToken
		if cachedEnt == "" {
			cachedEnt = c.entitlements.Token
		}
	}
	c.mu.RUnlock()

	if cachedSession != "" {
		return cachedSession, nil
	}
	if tok, err := c.GetLeagueSessionToken(ctx); err == nil && tok != "" {
		return tok, nil
	}
	if cachedEnt != "" {
		return cachedEnt, nil
	}
	if ent, err := c.GetEntitlementsToken(ctx); err == nil && ent != nil {
		if ent.AccessToken != "" {
			return ent.AccessToken, nil
		}
		if ent.Token != "" {
			return ent.Token, nil
		}
	}
	return "", errors.New("missing SGP bearer token (league-session-token / entitlements)")
}

func (c *Client) lcuGetJSON(ctx context.Context, path string, out any) error {
	raw, err := c.lcuGetRaw(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode LCU %s: %w", path, err)
	}
	return nil
}

func (c *Client) lcuGetRaw(ctx context.Context, path string) ([]byte, error) {
	return c.lcuDo(ctx, http.MethodGet, path, nil)
}

func (c *Client) lcuPostJSON(ctx context.Context, path string, payload any) ([]byte, error) {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	return c.lcuDo(ctx, http.MethodPost, path, body)
}

func (c *Client) lcuDo(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	if c.auth == nil || c.auth.BaseURL == "" {
		return nil, ErrLCUNotFound
	}
	fullURL := strings.TrimRight(c.auth.BaseURL, "/") + path
	if err := validateLoopbackURL(fullURL); err != nil {
		return nil, err
	}

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	authVal := base64.StdEncoding.EncodeToString([]byte("riot:" + c.auth.Token))
	req.Header.Set("Authorization", "Basic "+authVal)

	resp, err := c.lcuHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("LCU %s %s returned HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func (c *Client) sgpGetRaw(ctx context.Context, path string) ([]byte, error) {
	c.mu.RLock()
	serverID := c.sgpServerID
	c.mu.RUnlock()

	base, err := c.sgpBaseURL(serverID)
	if err != nil {
		return nil, err
	}
	tok, err := c.resolveSGToken(ctx)
	if err != nil {
		return nil, err
	}

	fullURL := base + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := c.sgpHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("SGP GET %s returned HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// splitSGPDetailsPayload separates combined SGP DETAILS payloads (which may contain both
// game json and timeline frames) into gameRaw and timelineRaw for NormalizeSGPOrLCU.
func splitSGPDetailsPayload(raw json.RawMessage) (gameRaw, timelineRaw json.RawMessage) {
	var env struct {
		Game     json.RawMessage `json:"game"`
		Timeline json.RawMessage `json:"timeline"`
		JSON     struct {
			Frames json.RawMessage `json:"frames"`
		} `json:"json"`
		Frames json.RawMessage `json:"frames"`
	}
	if err := json.Unmarshal(raw, &env); err == nil {
		if len(env.Game) > 0 && string(env.Game) != "null" {
			return env.Game, env.Timeline
		}
		if len(env.Timeline) > 0 && string(env.Timeline) != "null" {
			return raw, env.Timeline
		}
		if len(env.JSON.Frames) > 0 && string(env.JSON.Frames) != "null" {
			return raw, raw
		}
		if len(env.Frames) > 0 && string(env.Frames) != "null" {
			return raw, raw
		}
	}
	return raw, nil
}

func buildMatchID(serverID string, gameId int64) string {
	if gameId <= 0 {
		return ""
	}
	if serverID == "" {
		return strconv.FormatInt(gameId, 10)
	}
	if srv, ok := LookupSGPServer(serverID); ok && srv.RSOPlatform != "" {
		return fmt.Sprintf("%s_%d", srv.RSOPlatform, gameId)
	}
	platform := strings.TrimPrefix(strings.ToUpper(serverID), "TENCENT_")
	return fmt.Sprintf("%s_%d", platform, gameId)
}

func parseGameIDFromMatchID(matchId string) int64 {
	if matchId == "" {
		return 0
	}
	if idx := strings.LastIndex(matchId, "_"); idx >= 0 && idx+1 < len(matchId) {
		if id, err := strconv.ParseInt(matchId[idx+1:], 10, 64); err == nil {
			return id
		}
	}
	if id, err := strconv.ParseInt(matchId, 10, 64); err == nil {
		return id
	}
	return 0
}
