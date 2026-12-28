package director

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"riftsensei/internal/contracts"
)

const (
	// DefaultReplayBaseURL is Riot's official local Replay API endpoint.
	DefaultReplayBaseURL = "https://127.0.0.1:2999"

	// ModeLive3D indicates commands were delivered directly to the live 3D Replay API.
	ModeLive3D = "live_3d"
	// ModeLCULaunching indicates a replay launch was requested via the configured LCU launcher.
	ModeLCULaunching = "lcu_launching"
	// ModeSandboxSim indicates offline sandbox simulation mode (e.g., macOS without client).
	ModeSandboxSim = "sandbox_sim"

	// Summoner's Rift playable coordinate bounds.
	RiftMinCoord = 0.0
	RiftMaxCoord = 15000.0

	// Default Riot 3D isometric camera geometry.
	DefaultCameraHeight   = 2250.0
	DefaultGroundHeight   = 50.0
	DefaultCameraPitchDeg = 56.0
	DefaultCameraYawDeg   = 0.0

	minPlaybackSpeed     = 0.25
	maxPlaybackSpeed     = 2.0
	defaultPlaybackSpeed = 0.5
	defaultProbeTimeout       = 600 * time.Millisecond
	defaultReqTimeout         = 2 * time.Second
	defaultAsyncWaitTimeout   = 35 * time.Second
	defaultAsyncPollInterval  = 500 * time.Millisecond
	defaultFollowPollInterval = 250 * time.Millisecond
	maxMessageRunes           = 24
	pinnedReplayHostPort      = "127.0.0.1:2999"
)

// ReplayLauncher starts the League 3D replay client for a given gameId.
type ReplayLauncher func(gameId int64) error

// SelectionResolver resolves a participantId into a Riot Replay API selectionName.
type SelectionResolver func(participantId int) string

// Director controls Riot's official local Replay API (https://127.0.0.1:2999/replay/*)
// with graceful fallback to LCU launch and offline sandbox simulation.
type Director struct {
	baseURL string
	client  *http.Client

	mu                 sync.RWMutex
	replayLauncher     ReplayLauncher
	selectionResolver  SelectionResolver
	followEnabled      bool
	asyncWaitTimeout   time.Duration
	asyncPollInterval  time.Duration
	followPollInterval time.Duration
}

type playbackPayload struct {
	Time    float64 `json:"time"`
	Speed   float64 `json:"speed"`
	Paused  bool    `json:"paused"`
	Seeking bool    `json:"seeking"`
}

type vector3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type renderPayload struct {
	CameraMode     string  `json:"cameraMode"`
	CameraPosition vector3 `json:"cameraPosition"`
	CameraRotation vector3 `json:"cameraRotation"`
	SelectionName  string  `json:"selectionName"`
	InterfaceScore bool    `json:"interfaceScore"`
}

// New constructs a Director targeting Riot's official loopback Replay API at 127.0.0.1:2999.
// Self-signed TLS certificates are accepted strictly for 127.0.0.1:2999.
func New() *Director {
	return &Director{
		baseURL: DefaultReplayBaseURL,
		client:  newLoopbackReplayClient(),
	}
}

// NewWithClient constructs a Director with a custom base URL and HTTP client (primarily for tests).
func NewWithClient(baseURL string, client *http.Client) *Director {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = DefaultReplayBaseURL
	}
	if client == nil {
		client = newLoopbackReplayClient()
	}
	return &Director{
		baseURL: trimmed,
		client:  client,
	}
}

func newLoopbackReplayClient() *http.Client {
	dialer := &net.Dialer{Timeout: defaultProbeTimeout}
	transport := &http.Transport{
		Proxy: nil,
		// Strictly pin connections to 127.0.0.1:2999 so InsecureSkipVerify can never apply elsewhere.
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != pinnedReplayHostPort {
				return nil, fmt.Errorf("replay api restricted to %s, refused %s", pinnedReplayHostPort, addr)
			}
			return dialer.DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // Riot Replay API uses a local self-signed cert on 127.0.0.1:2999 only.
			MinVersion:         tls.VersionTLS12,
		},
		TLSHandshakeTimeout: defaultProbeTimeout,
		DisableKeepAlives:   true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   defaultReqTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// SetReplayLauncher registers a callback invoked to launch a replay when 127.0.0.1:2999 is offline.
func (d *Director) SetReplayLauncher(fn func(gameId int64) error) {
	d.mu.Lock()
	d.replayLauncher = fn
	d.mu.Unlock()
}

// SetSelectionResolver registers an optional callback mapping focusParticipantId to a Replay API selectionName.
func (d *Director) SetSelectionResolver(fn SelectionResolver) {
	d.mu.Lock()
	d.selectionResolver = fn
	d.mu.Unlock()
}

// SetFollowEnabled toggles whether StartLiveFollow polls GET /replay/playback.
func (d *Director) SetFollowEnabled(enabled bool) {
	d.mu.Lock()
	d.followEnabled = enabled
	d.mu.Unlock()
}

// IsFollowEnabled reports whether live 3D playhead following is currently enabled.
func (d *Director) IsFollowEnabled() bool {
	d.mu.RLock()
	enabled := d.followEnabled
	d.mu.RUnlock()
	return enabled
}

// StartLiveFollow blocks until ctx is canceled, polling GET /replay/playback every 250ms
// whenever follow mode is enabled and reporting live playhead state via onPlayhead.
// Call in a goroutine.
func (d *Director) StartLiveFollow(ctx context.Context, onPlayhead func(sec float64, paused bool, speed float64)) {
	if ctx == nil {
		return
	}
	interval := d.getFollowPollInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !d.IsFollowEnabled() {
				continue
			}
			pb, err := d.fetchPlaybackState(ctx)
			if err != nil {
				continue
			}
			if onPlayhead != nil {
				onPlayhead(pb.Time, pb.Paused, pb.Speed)
			}
		}
	}
}

func (d *Director) getFollowPollInterval() time.Duration {
	d.mu.RLock()
	iv := d.followPollInterval
	d.mu.RUnlock()
	if iv <= 0 {
		return defaultFollowPollInterval
	}
	return iv
}

func (d *Director) getAsyncWaitConfig() (timeout, pollInterval time.Duration) {
	d.mu.RLock()
	timeout = d.asyncWaitTimeout
	pollInterval = d.asyncPollInterval
	d.mu.RUnlock()
	if timeout <= 0 {
		timeout = defaultAsyncWaitTimeout
	}
	if pollInterval <= 0 {
		pollInterval = defaultAsyncPollInterval
	}
	return timeout, pollInterval
}

// MapRiftToCamera converts 2D Summoner's Rift coordinates (0..15000) into Riot 3D camera ground coordinates
// (camX, camZ), applying the isometric pitch offset so the target point sits centered in the viewport.
func (d *Director) MapRiftToCamera(x, y float64) (camX, camZ float64) {
	clampedX := clampFloat(x, RiftMinCoord, RiftMaxCoord)
	clampedY := clampFloat(y, RiftMinCoord, RiftMaxCoord)
	pitchRad := DefaultCameraPitchDeg * math.Pi / 180.0
	isoOffsetZ := (DefaultCameraHeight - DefaultGroundHeight) / math.Tan(pitchRad)
	camX = clampedX
	camZ = clampFloat(clampedY-isoOffsetZ, -1800.0, RiftMaxCoord)
	return camX, camZ
}

// ProbeReplayAPI checks whether Riot's local Replay API responds on GET /replay/game.
func (d *Director) ProbeReplayAPI(ctx context.Context) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeCtx, cancel = context.WithTimeout(ctx, defaultProbeTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, d.baseURL+"/replay/game", nil)
	if err != nil {
		return false
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return false
	}
	defer drainAndClose(resp.Body)
	return resp.StatusCode == http.StatusOK
}

// Seek jumps the replay timeline and camera to cmd's target moment.
// Returns live_3d when the Replay API is reachable, lcu_launching when an LCU launcher succeeds,
// or sandbox_sim cleanly when running without a live client.
func (d *Director) Seek(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse {
	if ctx == nil {
		ctx = context.Background()
	}

	seekedTo := math.Max(0, cmd.TimestampSec-cmd.PreRollSec)
	speed := clampSpeed(cmd.Speed)

	targetX, targetY := resolveTargetCoords(cmd.CameraX, cmd.CameraY)
	camX, camZ := d.MapRiftToCamera(targetX, targetY)

	if d.ProbeReplayAPI(ctx) {
		if err := d.applyLiveSeek(ctx, seekedTo, speed, camX, camZ, cmd.FocusParticipantId); err != nil {
			return contracts.DirectorResponse{
				Ok:          false,
				Mode:        ModeLive3D,
				SeekedToSec: seekedTo,
				Speed:       speed,
				CameraX:     targetX,
				CameraY:     targetY,
				MessageCn:   clampRunes("3D导播失败 · 回放接口异常", maxMessageRunes),
			}
		}
		return contracts.DirectorResponse{
			Ok:          true,
			Mode:        ModeLive3D,
			SeekedToSec: seekedTo,
			Speed:       speed,
			CameraX:     targetX,
			CameraY:     targetY,
			MessageCn:   formatDirectorMsg("3D导播", seekedTo, speed),
		}
	}

	d.mu.RLock()
	launcher := d.replayLauncher
	d.mu.RUnlock()

	if launcher != nil {
		if err := launcher(cmd.GameId); err == nil {
			return contracts.DirectorResponse{
				Ok:          true,
				Mode:        ModeLCULaunching,
				SeekedToSec: seekedTo,
				Speed:       speed,
				CameraX:     targetX,
				CameraY:     targetY,
				MessageCn:   formatLaunchingMsg(seekedTo),
			}
		}
	}

	return contracts.DirectorResponse{
		Ok:          true,
		Mode:        ModeSandboxSim,
		SeekedToSec: seekedTo,
		Speed:       speed,
		CameraX:     targetX,
		CameraY:     targetY,
		MessageCn:   formatDirectorMsg("模拟导播", seekedTo, speed),
	}
}

// SeekAsync jumps immediately when the Replay API is live; otherwise it runs ensureAndLaunchFn
// (e.g., downloading the .rofl and launching the 3D client), polls GET /replay/playback for up to
// 35s until ready, and then applies the target seek and camera framing.
func (d *Director) SeekAsync(
	ctx context.Context,
	cmd contracts.DirectorCommand,
	ensureAndLaunchFn func(context.Context, int64, func(int)) error,
	onProgress func(msg string, pct int),
) contracts.DirectorResponse {
	if ctx == nil {
		ctx = context.Background()
	}

	report := func(msg string, pct int) {
		if onProgress == nil {
			return
		}
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		onProgress(msg, pct)
	}

	seekedTo := math.Max(0, cmd.TimestampSec-cmd.PreRollSec)
	speed := clampSpeed(cmd.Speed)
	targetX, targetY := resolveTargetCoords(cmd.CameraX, cmd.CameraY)
	camX, camZ := d.MapRiftToCamera(targetX, targetY)

	if d.ProbeReplayAPI(ctx) {
		if err := d.applyLiveSeek(ctx, seekedTo, speed, camX, camZ, cmd.FocusParticipantId); err != nil {
			return contracts.DirectorResponse{
				Ok:          false,
				Mode:        ModeLive3D,
				SeekedToSec: seekedTo,
				Speed:       speed,
				CameraX:     targetX,
				CameraY:     targetY,
				MessageCn:   clampRunes("3D导播失败 · 回放接口异常", maxMessageRunes),
			}
		}
		report("已定位 3D 镜头", 100)
		return contracts.DirectorResponse{
			Ok:          true,
			Mode:        ModeLive3D,
			SeekedToSec: seekedTo,
			Speed:       speed,
			CameraX:     targetX,
			CameraY:     targetY,
			MessageCn:   formatDirectorMsg("3D导播", seekedTo, speed),
		}
	}

	if ensureAndLaunchFn == nil {
		return d.Seek(ctx, cmd)
	}

	report("正在准备 3D 回放文件", 5)
	if err := ensureAndLaunchFn(ctx, cmd.GameId, func(pct int) {
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		// Reserve 100% for verified live seek completion.
		mapped := pct
		if mapped > 85 {
			mapped = 85
		}
		if pct >= 100 {
			report("正在拉起 3D 回放客户端", 85)
			return
		}
		report(fmt.Sprintf("正在下载回放 (%d%%)", pct), mapped)
	}); err != nil {
		report("回放拉起失败，已切换模拟导播", 100)
		return contracts.DirectorResponse{
			Ok:          true,
			Mode:        ModeSandboxSim,
			SeekedToSec: seekedTo,
			Speed:       speed,
			CameraX:     targetX,
			CameraY:     targetY,
			MessageCn:   formatDirectorMsg("模拟导播", seekedTo, speed),
		}
	}

	waitTimeout, pollInterval := d.getAsyncWaitConfig()
	waitCtx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()

	report("正在等待 3D 客户端就绪", 90)
	if !d.waitForPlaybackReady(waitCtx, pollInterval) {
		return contracts.DirectorResponse{
			Ok:          true,
			Mode:        ModeLCULaunching,
			SeekedToSec: seekedTo,
			Speed:       speed,
			CameraX:     targetX,
			CameraY:     targetY,
			MessageCn:   formatLaunchingMsg(seekedTo),
		}
	}

	if err := d.applyLiveSeek(ctx, seekedTo, speed, camX, camZ, cmd.FocusParticipantId); err != nil {
		return contracts.DirectorResponse{
			Ok:          false,
			Mode:        ModeLive3D,
			SeekedToSec: seekedTo,
			Speed:       speed,
			CameraX:     targetX,
			CameraY:     targetY,
			MessageCn:   clampRunes("3D导播失败 · 回放接口异常", maxMessageRunes),
		}
	}

	report("已定位 3D 镜头", 100)
	return contracts.DirectorResponse{
		Ok:          true,
		Mode:        ModeLive3D,
		SeekedToSec: seekedTo,
		Speed:       speed,
		CameraX:     targetX,
		CameraY:     targetY,
		MessageCn:   formatDirectorMsg("3D导播", seekedTo, speed),
	}
}

func (d *Director) waitForPlaybackReady(ctx context.Context, pollInterval time.Duration) bool {
	if _, err := d.fetchPlaybackState(ctx); err == nil {
		return true
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			if _, err := d.fetchPlaybackState(ctx); err == nil {
				return true
			}
		}
	}
}

func (d *Director) fetchPlaybackState(ctx context.Context) (playbackPayload, error) {
	reqCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		reqCtx, cancel = context.WithTimeout(ctx, defaultProbeTimeout)
		defer cancel()
	}
	data, err := d.getJSON(reqCtx, "/replay/playback")
	if err != nil {
		return playbackPayload{}, err
	}
	var pb playbackPayload
	if err := json.Unmarshal(data, &pb); err != nil {
		return playbackPayload{}, err
	}
	return pb, nil
}

func (d *Director) applyLiveSeek(ctx context.Context, seekedTo, speed, camX, camZ float64, focusParticipantID int) error {
	// Read current playback & render state best-effort before posting updates.
	_, _ = d.getJSON(ctx, "/replay/playback")
	playback := playbackPayload{
		Time:    seekedTo,
		Speed:   speed,
		Paused:  false,
		Seeking: false,
	}
	if err := d.postJSON(ctx, "/replay/playback", playback); err != nil {
		return fmt.Errorf("post /replay/playback: %w", err)
	}

	_, _ = d.getJSON(ctx, "/replay/render")
	selectionName := d.resolveSelectionName(focusParticipantID)
	render := renderPayload{
		CameraMode: "top",
		CameraPosition: vector3{
			X: camX,
			Y: DefaultCameraHeight,
			Z: camZ,
		},
		CameraRotation: vector3{
			X: DefaultCameraYawDeg,
			Y: DefaultCameraPitchDeg,
			Z: 0,
		},
		SelectionName:  selectionName,
		InterfaceScore: true,
	}
	if err := d.postJSON(ctx, "/replay/render", render); err != nil {
		return fmt.Errorf("post /replay/render: %w", err)
	}
	return nil
}

func (d *Director) resolveSelectionName(participantID int) string {
	if participantID <= 0 {
		return ""
	}
	d.mu.RLock()
	resolver := d.selectionResolver
	d.mu.RUnlock()
	if resolver == nil {
		return ""
	}
	return strings.TrimSpace(resolver(participantID))
}

func (d *Director) getJSON(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer drainAndClose(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func (d *Director) postJSON(ctx context.Context, path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New(http.StatusText(resp.StatusCode))
	}
	return nil
}

func resolveTargetCoords(x, y float64) (float64, float64) {
	if x == 0 && y == 0 {
		return (RiftMinCoord + RiftMaxCoord) / 2, (RiftMinCoord + RiftMaxCoord) / 2
	}
	return clampFloat(x, RiftMinCoord, RiftMaxCoord), clampFloat(y, RiftMinCoord, RiftMaxCoord)
}

func clampSpeed(speed float64) float64 {
	if speed <= 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return defaultPlaybackSpeed
	}
	return clampFloat(speed, minPlaybackSpeed, maxPlaybackSpeed)
}

func clampFloat(v, minV, maxV float64) float64 {
	if math.IsNaN(v) {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func formatClock(sec float64) string {
	total := int(math.Round(math.Max(0, sec)))
	m := total / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d", m, s)
}

func formatSpeed(speed float64) string {
	return fmt.Sprintf("%g×", math.Round(speed*100)/100)
}

func formatDirectorMsg(prefix string, seekedTo, speed float64) string {
	clock := formatClock(seekedTo)
	spd := formatSpeed(speed)
	full := fmt.Sprintf("%s · 已跳转 %s (%s)", prefix, clock, spd)
	if utf8.RuneCountInString(full) <= maxMessageRunes {
		return full
	}
	compact := fmt.Sprintf("%s · 跳转 %s (%s)", prefix, clock, spd)
	if utf8.RuneCountInString(compact) <= maxMessageRunes {
		return compact
	}
	return clampRunes(fmt.Sprintf("%s %s (%s)", prefix, clock, spd), maxMessageRunes)
}

func formatLaunchingMsg(seekedTo float64) string {
	return clampRunes(fmt.Sprintf("正在拉起 3D 回放 · %s", formatClock(seekedTo)), maxMessageRunes)
}

func clampRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

func drainAndClose(rc io.ReadCloser) {
	if rc == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(rc, 64<<10))
	_ = rc.Close()
}
