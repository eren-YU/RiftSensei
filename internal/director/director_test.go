package director

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"riftsensei/internal/contracts"
)

func TestMapRiftToCamera(t *testing.T) {
	d := New()

	expectedOffset := (DefaultCameraHeight - DefaultGroundHeight) / math.Tan(DefaultCameraPitchDeg*math.Pi/180.0)

	// Dragon pit (9866, 4414)
	camX, camZ := d.MapRiftToCamera(9866, 4414)
	if math.Abs(camX-9866) > 0.01 {
		t.Fatalf("dragon camX = %v, want 9866", camX)
	}
	if math.Abs(camZ-(4414-expectedOffset)) > 0.01 {
		t.Fatalf("dragon camZ = %v, want %v", camZ, 4414-expectedOffset)
	}

	// Baron pit (4950, 10350)
	camX, camZ = d.MapRiftToCamera(4950, 10350)
	if math.Abs(camX-4950) > 0.01 {
		t.Fatalf("baron camX = %v, want 4950", camX)
	}
	if math.Abs(camZ-(10350-expectedOffset)) > 0.01 {
		t.Fatalf("baron camZ = %v, want %v", camZ, 10350-expectedOffset)
	}

	// Out-of-bounds clamping
	camX, camZ = d.MapRiftToCamera(-500, 20000)
	if camX != 0 {
		t.Fatalf("clamped low camX = %v, want 0", camX)
	}
	if math.Abs(camZ-(15000-expectedOffset)) > 0.01 {
		t.Fatalf("clamped high camZ = %v, want %v", camZ, 15000-expectedOffset)
	}

	// Blue fountain allows slight negative south offset so camera centers on fountain
	camX, camZ = d.MapRiftToCamera(400, 400)
	if camX != 400 || camZ >= 400 {
		t.Fatalf("expected south offset at fountain, got (%v, %v)", camX, camZ)
	}
	if camZ < -1800 {
		t.Fatalf("camZ below min bound: %v", camZ)
	}
}

func TestDirectorLive3DSeek(t *testing.T) {
	var (
		mu             sync.Mutex
		gotGameGet     bool
		gotPlaybackGet bool
		gotRenderGet   bool
		gotPlayback    playbackPayload
		gotRender      renderPayload
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/replay/game":
			gotGameGet = true
			_, _ = w.Write([]byte(`{"processID":4242}`))
		case r.Method == http.MethodGet && r.URL.Path == "/replay/playback":
			gotPlaybackGet = true
			_, _ = w.Write([]byte(`{"time":120.0,"speed":1.0,"paused":false,"seeking":false}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/playback":
			if err := json.NewDecoder(r.Body).Decode(&gotPlayback); err != nil {
				t.Errorf("decode playback: %v", err)
			}
			_ = json.NewEncoder(w).Encode(gotPlayback)
		case r.Method == http.MethodGet && r.URL.Path == "/replay/render":
			gotRenderGet = true
			_, _ = w.Write([]byte(`{"cameraMode":"top","interfaceScore":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/render":
			if err := json.NewDecoder(r.Body).Decode(&gotRender); err != nil {
				t.Errorf("decode render: %v", err)
			}
			_ = json.NewEncoder(w).Encode(gotRender)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	d.SetSelectionResolver(func(participantId int) string {
		if participantId == 2 {
			return "Chogath"
		}
		return ""
	})

	cmd := contracts.DirectorCommand{
		MatchId:            "HN10_2624121701",
		GameId:             2624121701,
		TimestampSec:       1720,
		PreRollSec:         5,
		Speed:              0.1, // should clamp to 0.25
		CameraX:            4950,
		CameraY:            10350,
		FocusParticipantId: 2,
	}

	resp := d.Seek(context.Background(), cmd)
	if !resp.Ok {
		t.Fatalf("expected ok=true, got false (%s)", resp.MessageCn)
	}
	if resp.Mode != ModeLive3D {
		t.Fatalf("mode = %q, want %q", resp.Mode, ModeLive3D)
	}
	if resp.SeekedToSec != 1715 {
		t.Fatalf("seekedToSec = %v, want 1715", resp.SeekedToSec)
	}
	if resp.Speed != 0.25 {
		t.Fatalf("speed = %v, want 0.25", resp.Speed)
	}
	if resp.CameraX != 4950 || resp.CameraY != 10350 {
		t.Fatalf("camera = (%v, %v), want (4950, 10350)", resp.CameraX, resp.CameraY)
	}
	if rc := utf8.RuneCountInString(resp.MessageCn); rc == 0 || rc > 24 {
		t.Fatalf("messageCn %q rune len = %d, want 1..24", resp.MessageCn, rc)
	}

	mu.Lock()
	defer mu.Unlock()
	if !gotGameGet || !gotPlaybackGet || !gotRenderGet {
		t.Fatalf("expected GET calls game=%v playback=%v render=%v", gotGameGet, gotPlaybackGet, gotRenderGet)
	}
	if gotPlayback.Time != 1715 || gotPlayback.Speed != 0.25 || gotPlayback.Paused || gotPlayback.Seeking {
		t.Fatalf("unexpected playback payload: %+v", gotPlayback)
	}
	wantCamX, wantCamZ := d.MapRiftToCamera(4950, 10350)
	if gotRender.CameraMode != "top" || !gotRender.InterfaceScore {
		t.Fatalf("unexpected render flags: %+v", gotRender)
	}
	if math.Abs(gotRender.CameraPosition.X-wantCamX) > 0.01 ||
		math.Abs(gotRender.CameraPosition.Y-DefaultCameraHeight) > 0.01 ||
		math.Abs(gotRender.CameraPosition.Z-wantCamZ) > 0.01 {
		t.Fatalf("unexpected cameraPosition: %+v (want %v, %v, %v)",
			gotRender.CameraPosition, wantCamX, DefaultCameraHeight, wantCamZ)
	}
	if gotRender.CameraRotation.Y != DefaultCameraPitchDeg {
		t.Fatalf("unexpected cameraRotation: %+v", gotRender.CameraRotation)
	}
	if gotRender.SelectionName != "Chogath" {
		t.Fatalf("selectionName = %q, want Chogath", gotRender.SelectionName)
	}
}

func TestDirectorSpeedClampHighAndNegativeSeek(t *testing.T) {
	var gotPlayback playbackPayload
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/replay/game":
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/playback":
			_ = json.NewDecoder(r.Body).Decode(&gotPlayback)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/render":
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	resp := d.Seek(context.Background(), contracts.DirectorCommand{
		TimestampSec: 3,
		PreRollSec:   10,
		Speed:        4.0, // should clamp to 2.0
	})
	if !resp.Ok || resp.Mode != ModeLive3D {
		t.Fatalf("unexpected resp: %+v", resp)
	}
	if resp.SeekedToSec != 0 || gotPlayback.Time != 0 {
		t.Fatalf("expected seek clamped to 0, got resp=%v payload=%v", resp.SeekedToSec, gotPlayback.Time)
	}
	if resp.Speed != 2.0 || gotPlayback.Speed != 2.0 {
		t.Fatalf("expected speed clamped to 2.0, got resp=%v payload=%v", resp.Speed, gotPlayback.Speed)
	}
}

func TestDirectorSandboxAndLauncherFallback(t *testing.T) {
	// Start and immediately close a TLS server to get a guaranteed unreachable loopback URL.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	deadURL := srv.URL
	srv.Close()

	d := NewWithClient(deadURL, srv.Client())
	if d.ProbeReplayAPI(context.Background()) {
		t.Fatal("expected ProbeReplayAPI=false for closed server")
	}

	cmd := contracts.DirectorCommand{
		MatchId:      "HN10_2624121701",
		GameId:       2624121701,
		TimestampSec: 1720,
		PreRollSec:   5,
		Speed:        0.5,
		CameraX:      4950,
		CameraY:      10350,
	}

	// No launcher -> sandbox_sim
	resp := d.Seek(context.Background(), cmd)
	if !resp.Ok || resp.Mode != ModeSandboxSim {
		t.Fatalf("expected ok sandbox_sim, got %+v", resp)
	}
	if resp.SeekedToSec != 1715 || resp.Speed != 0.5 || resp.CameraX != 4950 || resp.CameraY != 10350 {
		t.Fatalf("unexpected sandbox resp fields: %+v", resp)
	}
	if want := "模拟导播 · 已跳转 28:35 (0.5×)"; resp.MessageCn != want {
		t.Fatalf("sandbox messageCn = %q, want %q", resp.MessageCn, want)
	}
	if rc := utf8.RuneCountInString(resp.MessageCn); rc > 24 {
		t.Fatalf("sandbox messageCn exceeds 24 runes (%d): %q", rc, resp.MessageCn)
	}

	// Launcher fails -> falls back to sandbox_sim
	d.SetReplayLauncher(func(int64) error {
		return errors.New("lcu offline")
	})
	resp = d.Seek(context.Background(), cmd)
	if !resp.Ok || resp.Mode != ModeSandboxSim {
		t.Fatalf("expected sandbox_sim on launcher failure, got %+v", resp)
	}

	// Launcher succeeds -> lcu_launching
	var launchedID int64
	d.SetReplayLauncher(func(gameID int64) error {
		launchedID = gameID
		return nil
	})
	resp = d.Seek(context.Background(), cmd)
	if !resp.Ok || resp.Mode != ModeLCULaunching {
		t.Fatalf("expected lcu_launching, got %+v", resp)
	}
	if launchedID != 2624121701 {
		t.Fatalf("launched gameId = %d, want 2624121701", launchedID)
	}
	if rc := utf8.RuneCountInString(resp.MessageCn); rc == 0 || rc > 24 {
		t.Fatalf("launching messageCn %q rune len = %d, want 1..24", resp.MessageCn, rc)
	}
}

func TestDirectorLiveSeekPostFailure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/replay/game" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/replay/playback" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	resp := d.Seek(context.Background(), contracts.DirectorCommand{TimestampSec: 600, Speed: 1.0})
	if resp.Ok || resp.Mode != ModeLive3D {
		t.Fatalf("expected ok=false live_3d on POST failure, got %+v", resp)
	}
}

func TestDefaultClientRefusesNonLoopback(t *testing.T) {
	d := New()
	if d.baseURL != DefaultReplayBaseURL {
		t.Fatalf("baseURL = %q, want %q", d.baseURL, DefaultReplayBaseURL)
	}
	// Dialing anything other than 127.0.0.1:2999 must fail immediately in DialContext.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://example.com/replay/game", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.client.Do(req); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatalf("expected non-loopback refusal error, got %v", err)
	}
}

func TestGameCfgReadEnableIdempotencyCRLF(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "game.cfg")
	orig := "[General]\r\nWidth=1920\r\nHeight=1080\r\nEnableReplayApi=0\r\n\r\n[HUD]\r\nMinimapScale=1.0\r\n"
	if err := os.WriteFile(cfgPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	enabled, err := IsReplayApiEnabled(cfgPath)
	if err != nil || enabled {
		t.Fatalf("IsReplayApiEnabled = (%v, %v), want (false, nil)", enabled, err)
	}

	if err := EnableReplayApi(cfgPath); err != nil {
		t.Fatalf("EnableReplayApi #1 failed: %v", err)
	}
	afterFirst, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "[General]\r\nWidth=1920\r\nHeight=1080\r\nEnableReplayApi=1\r\n\r\n[HUD]\r\nMinimapScale=1.0\r\n"
	if string(afterFirst) != want {
		t.Fatalf("after #1 =\n%q\nwant\n%q", string(afterFirst), want)
	}

	// Verify backup matches original bytes
	bak, err := os.ReadFile(cfgPath + ".bak")
	if err != nil {
		t.Fatalf("expected .bak file: %v", err)
	}
	if string(bak) != orig {
		t.Fatalf("backup mismatch: got %q want %q", string(bak), orig)
	}

	enabled, err = IsReplayApiEnabled(cfgPath)
	if err != nil || !enabled {
		t.Fatalf("IsReplayApiEnabled after #1 = (%v, %v), want (true, nil)", enabled, err)
	}

	// Record modtime to ensure second call is a true no-op
	info1, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := EnableReplayApi(cfgPath); err != nil {
		t.Fatalf("EnableReplayApi #2 failed: %v", err)
	}
	info2, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatalf("expected idempotent no-op modtime unchanged: %v vs %v", info1.ModTime(), info2.ModTime())
	}
	afterSecond, _ := os.ReadFile(cfgPath)
	if string(afterSecond) != want {
		t.Fatalf("after #2 changed: %q", string(afterSecond))
	}
}

func TestGameCfgInsertUnderGeneralLFAndNoGeneral(t *testing.T) {
	dir := t.TempDir()

	// Case 1: [General] exists without EnableReplayApi, LF line endings
	p1 := filepath.Join(dir, "game1.cfg")
	orig1 := "[General]\nWindowMode=2\n\n[Performance]\nShadowsEnabled=1\n"
	if err := os.WriteFile(p1, []byte(orig1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnableReplayApi(p1); err != nil {
		t.Fatal(err)
	}
	got1, _ := os.ReadFile(p1)
	want1 := "[General]\nWindowMode=2\nEnableReplayApi=1\n\n[Performance]\nShadowsEnabled=1\n"
	if string(got1) != want1 {
		t.Fatalf("case 1 got:\n%q\nwant:\n%q", string(got1), want1)
	}
	if strings.Contains(string(got1), "\r\n") {
		t.Fatal("expected LF line endings preserved")
	}

	// Case 2: No [General] section at all, no trailing newline
	p2 := filepath.Join(dir, "game2.cfg")
	orig2 := "[HUD]\nMinimapScale=1.2"
	if err := os.WriteFile(p2, []byte(orig2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnableReplayApi(p2); err != nil {
		t.Fatal(err)
	}
	got2, _ := os.ReadFile(p2)
	want2 := "[HUD]\nMinimapScale=1.2\n\n[General]\nEnableReplayApi=1"
	if string(got2) != want2 {
		t.Fatalf("case 2 got:\n%q\nwant:\n%q", string(got2), want2)
	}
	if ok, err := IsReplayApiEnabled(p2); err != nil || !ok {
		t.Fatalf("case 2 enabled = (%v, %v), want (true, nil)", ok, err)
	}

	// Case 3: EnableReplayApi=1 in another section must NOT count as enabled
	p3 := filepath.Join(dir, "game3.cfg")
	orig3 := "[HUD]\nEnableReplayApi=1\n[General]\nWindowMode=0\n"
	if err := os.WriteFile(p3, []byte(orig3), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := IsReplayApiEnabled(p3); err != nil || ok {
		t.Fatalf("case 3 expected false when key is outside [General], got (%v, %v)", ok, err)
	}
}

func TestGameCfgSandboxToggle(t *testing.T) {
	SetSandboxReplayApiEnabled(false)
	t.Cleanup(func() { SetSandboxReplayApiEnabled(false) })

	if ok, err := IsReplayApiEnabled(""); err != nil || ok {
		t.Fatalf("expected sandbox disabled, got (%v, %v)", ok, err)
	}
	if err := EnableReplayApi(""); err != nil {
		t.Fatalf("EnableReplayApi(\"\") failed: %v", err)
	}
	if ok, err := IsReplayApiEnabled(""); err != nil || !ok {
		t.Fatalf("expected sandbox enabled, got (%v, %v)", ok, err)
	}
}

func TestFormatDirectorMsgRuneBudget(t *testing.T) {
	cases := []struct {
		prefix string
		sec    float64
		speed  float64
	}{
		{"模拟导播", 1715, 0.5},
		{"模拟导播", 1715, 0.25},
		{"模拟导播", 6000, 0.25},
		{"3D导播", 1715, 0.5},
		{"3D导播", 6000, 0.25},
	}
	for _, tc := range cases {
		msg := formatDirectorMsg(tc.prefix, tc.sec, tc.speed)
		if rc := utf8.RuneCountInString(msg); rc > 24 {
			t.Errorf("formatDirectorMsg(%q, %v, %v) = %q (%d runes > 24)", tc.prefix, tc.sec, tc.speed, msg, rc)
		}
	}
}

func TestDirectorSeekAsyncDownloadPollSeek(t *testing.T) {
	var (
		ready       atomic.Bool
		playbackGet atomic.Int32
		mu          sync.Mutex
		gotPlayback playbackPayload
		gotRender   renderPayload
		pcts        []int
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			if r.URL.Path == "/replay/playback" && playbackGet.Add(1) >= 2 {
				ready.Store(true)
			} else {
				http.Error(w, "loading", http.StatusServiceUnavailable)
				return
			}
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/replay/playback":
			_, _ = w.Write([]byte(`{"time":0,"speed":1,"paused":true,"seeking":false}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/playback":
			if err := json.NewDecoder(r.Body).Decode(&gotPlayback); err != nil {
				t.Errorf("decode playback: %v", err)
			}
			_ = json.NewEncoder(w).Encode(gotPlayback)
		case r.Method == http.MethodGet && r.URL.Path == "/replay/render":
			_, _ = w.Write([]byte(`{"cameraMode":"top","interfaceScore":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/replay/render":
			if err := json.NewDecoder(r.Body).Decode(&gotRender); err != nil {
				t.Errorf("decode render: %v", err)
			}
			_ = json.NewEncoder(w).Encode(gotRender)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	d.asyncWaitTimeout = 2 * time.Second
	d.asyncPollInterval = 15 * time.Millisecond
	d.SetSelectionResolver(func(id int) string {
		if id == 2 {
			return "Chogath"
		}
		return ""
	})

	var launchedGameID int64
	cmd := contracts.DirectorCommand{
		MatchId:            "HN10_2624121701",
		GameId:             2624121701,
		TimestampSec:       1720,
		PreRollSec:         5,
		Speed:              0.5,
		CameraX:            4950,
		CameraY:            10350,
		FocusParticipantId: 2,
	}

	resp := d.SeekAsync(
		context.Background(),
		cmd,
		func(_ context.Context, gameID int64, onPct func(int)) error {
			launchedGameID = gameID
			onPct(25)
			onPct(60)
			onPct(100)
			return nil
		},
		func(_ string, pct int) {
			mu.Lock()
			pcts = append(pcts, pct)
			mu.Unlock()
		},
	)

	if !resp.Ok || resp.Mode != ModeLive3D {
		t.Fatalf("expected ok live_3d, got %+v", resp)
	}
	if launchedGameID != 2624121701 {
		t.Fatalf("launchedGameID = %d, want 2624121701", launchedGameID)
	}
	if resp.SeekedToSec != 1715 || resp.Speed != 0.5 {
		t.Fatalf("unexpected seek/speed: %+v", resp)
	}
	if resp.CameraX != 4950 || resp.CameraY != 10350 {
		t.Fatalf("unexpected camera coords: %+v", resp)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotPlayback.Time != 1715 || gotPlayback.Speed != 0.5 {
		t.Fatalf("unexpected playback POST: %+v", gotPlayback)
	}
	if gotRender.SelectionName != "Chogath" || gotRender.CameraMode != "top" {
		t.Fatalf("unexpected render POST: %+v", gotRender)
	}
	if len(pcts) < 4 || pcts[len(pcts)-1] != 100 {
		t.Fatalf("unexpected progress sequence: %v", pcts)
	}
	for i := 1; i < len(pcts); i++ {
		if pcts[i] < pcts[i-1] {
			t.Fatalf("progress moved backwards: %v", pcts)
		}
	}
}

func TestDirectorSeekAsyncErrorAndTimeoutFallback(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	d.asyncWaitTimeout = 60 * time.Millisecond
	d.asyncPollInterval = 15 * time.Millisecond

	cmd := contracts.DirectorCommand{GameId: 123, TimestampSec: 500, PreRollSec: 5, Speed: 0.5}

	// Launch error -> sandbox_sim
	resp := d.SeekAsync(context.Background(), cmd, func(context.Context, int64, func(int)) error {
		return errors.New("download failed")
	}, nil)
	if !resp.Ok || resp.Mode != ModeSandboxSim {
		t.Fatalf("expected sandbox_sim on launch error, got %+v", resp)
	}

	// Poll timeout -> lcu_launching
	resp = d.SeekAsync(context.Background(), cmd, func(context.Context, int64, func(int)) error {
		return nil
	}, nil)
	if !resp.Ok || resp.Mode != ModeLCULaunching {
		t.Fatalf("expected lcu_launching on poll timeout, got %+v", resp)
	}
}

func TestDirectorSeekAsyncAlreadyLiveSkipsLauncher(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	var called atomic.Bool
	resp := d.SeekAsync(context.Background(), contracts.DirectorCommand{TimestampSec: 120, Speed: 1}, func(context.Context, int64, func(int)) error {
		called.Store(true)
		return nil
	}, nil)
	if !resp.Ok || resp.Mode != ModeLive3D {
		t.Fatalf("expected live_3d, got %+v", resp)
	}
	if called.Load() {
		t.Fatal("expected ensureAndLaunchFn NOT to be called when Replay API is already live")
	}
}

func TestDirectorStartLiveFollowAndCancel(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/replay/playback" {
			n := hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(playbackPayload{
				Time:   100.0 + float64(n)*0.5,
				Speed:  0.5,
				Paused: false,
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	d := NewWithClient(srv.URL, srv.Client())
	d.followPollInterval = 15 * time.Millisecond

	if d.IsFollowEnabled() {
		t.Fatal("expected follow disabled by default")
	}

	ctx, cancel := context.WithCancel(context.Background())
	gotCh := make(chan playbackPayload, 8)
	done := make(chan struct{})
	go func() {
		d.StartLiveFollow(ctx, func(sec float64, paused bool, speed float64) {
			select {
			case gotCh <- playbackPayload{Time: sec, Paused: paused, Speed: speed}:
			default:
			}
		})
		close(done)
	}()

	// Disabled: must not poll.
	time.Sleep(50 * time.Millisecond)
	if h := hits.Load(); h != 0 {
		cancel()
		<-done
		t.Fatalf("expected 0 polls while disabled, got %d", h)
	}

	// Enabled: must deliver playhead updates.
	d.SetFollowEnabled(true)
	if !d.IsFollowEnabled() {
		cancel()
		<-done
		t.Fatal("expected IsFollowEnabled()=true")
	}
	select {
	case pb := <-gotCh:
		if pb.Time <= 100.0 || pb.Speed != 0.5 || pb.Paused {
			cancel()
			<-done
			t.Fatalf("unexpected playhead update: %+v", pb)
		}
	case <-time.After(1 * time.Second):
		cancel()
		<-done
		t.Fatal("timed out waiting for live follow playhead update")
	}

	// Disable again and verify polling stops.
	d.SetFollowEnabled(false)
	time.Sleep(25 * time.Millisecond)
	before := hits.Load()
	time.Sleep(60 * time.Millisecond)
	if after := hits.Load(); after != before {
		cancel()
		<-done
		t.Fatalf("expected polling to stop after SetFollowEnabled(false): %d -> %d", before, after)
	}

	// Cancel stops goroutine cleanly.
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("StartLiveFollow did not exit promptly on context cancel")
	}
}
