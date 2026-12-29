package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

func portFromServer(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	return p
}

func TestTryWakeExistingInstance_MatchesRiftSenseiSignature(t *testing.T) {
	cases := []struct {
		name    string
		payload map[string]any
		status  int
		want    bool
	}{
		{
			name: "explicit appSignature",
			payload: map[string]any{
				"appSignature": "riftsensei",
			},
			status: http.StatusOK,
			want:   true,
		},
		{
			name: "canonical sandbox EngineStatus",
			payload: map[string]any{
				"mode":           "sandbox",
				"lcuConnected":   false,
				"sgpServerId":    "",
				"summonerName":   "沙盒复盘",
				"replayApiReady": false,
			},
			status: http.StatusOK,
			want:   true,
		},
		{
			name: "canonical live EngineStatus",
			payload: map[string]any{
				"mode":         "live",
				"lcuConnected": true,
				"sgpServerId":  "TENCENT_HN1",
			},
			status: http.StatusOK,
			want:   true,
		},
		{
			name: "unrelated server with mode only",
			payload: map[string]any{
				"mode": "sandbox",
			},
			status: http.StatusOK,
			want:   false,
		},
		{
			name: "unrelated server with arbitrary mode and sgpServerId",
			payload: map[string]any{
				"mode":        "production",
				"sgpServerId": "OTHER",
			},
			status: http.StatusOK,
			want:   false,
		},
		{
			name: "wrong appSignature",
			payload: map[string]any{
				"appSignature": "other-app",
			},
			status: http.StatusOK,
			want:   false,
		},
		{
			name: "non-200 status",
			payload: map[string]any{
				"appSignature": "riftsensei",
			},
			status: http.StatusServiceUnavailable,
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/status" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(tc.payload)
			}))
			defer srv.Close()

			port := portFromServer(t, srv)
			var opened string
			got := TryWakeExistingInstance(port, port, func(u string) {
				opened = u
			})
			if got != tc.want {
				t.Fatalf("TryWakeExistingInstance() = %v, want %v (opened=%q)", got, tc.want, opened)
			}
			if tc.want && opened != srv.URL {
				t.Fatalf("opened URL = %q, want %q", opened, srv.URL)
			}
			if !tc.want && opened != "" {
				t.Fatalf("expected no browser wake call, got %q", opened)
			}
		})
	}
}

func TestTryWakeExistingInstance_UnrelatedPlainTextAndRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not json at all"))
	}))
	defer srv.Close()

	port := portFromServer(t, srv)
	called := false
	if TryWakeExistingInstance(port, port+2, func(string) { called = true }) {
		t.Fatal("expected unrelated plain text server not to match")
	}
	if called {
		t.Fatal("expected openBrowserFn not to be called")
	}

	// Verify match on a port offset inside a small range.
	matchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mode":"sandbox","sgpServerId":""}`))
	}))
	defer matchSrv.Close()

	matchPort := portFromServer(t, matchSrv)
	start := matchPort - 2
	if start < 1 {
		start = 1
	}
	var wokenURL string
	if !TryWakeExistingInstance(start, matchPort+2, func(u string) { wokenURL = u }) {
		t.Fatalf("expected range %d..%d to find %s", start, matchPort+2, matchSrv.URL)
	}
	if wokenURL != matchSrv.URL {
		t.Fatalf("wokenURL = %q, want %q", wokenURL, matchSrv.URL)
	}
}

func TestStartTray_NonWindowsNoop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows no-op test")
	}
	stop := StartTray("http://127.0.0.1:18765", func() {}, func() {})
	if stop == nil {
		t.Fatal("StartTray returned nil stop function")
	}
	// Stop must be safe and idempotent.
	stop()
	stop()

	stopWithSync := StartTray("http://127.0.0.1:18765", func() {}, func() {}, func() {})
	if stopWithSync == nil {
		t.Fatal("StartTray with onSync returned nil stop function")
	}
	stopWithSync()
	stopWithSync()
}

func TestConfigureHiddenCommand_SafeCall(t *testing.T) {
	// Must safely accept nil without panicking.
	ConfigureHiddenCommand(nil)

	cmd := exec.Command("echo", "ok")
	ConfigureHiddenCommand(cmd)
}

func TestWindowsIconAndCOFFSysoArtifacts(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	icoPath := filepath.Join(repoRoot, "packaging", "windows", "riftsensei.ico")
	genPath := filepath.Join(repoRoot, "packaging", "windows", "gen_syso.go")
	tmpDir := t.TempDir()
	sysoPath := filepath.Join(tmpDir, "rsrc_windows_amd64.syso")

	// Generate fresh .syso into TempDir (and verify committed/generated .ico exists).
	if _, statErr := os.Stat(icoPath); os.IsNotExist(statErr) {
		icoPath = filepath.Join(tmpDir, "riftsensei.ico")
	}
	cmd := exec.Command("go", "run", genPath, "-ico", icoPath, "-out", sysoPath)
	cmd.Dir = repoRoot
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("gen_syso.go failed: %v\n%s", runErr, string(out))
	}

	// Verify ICO magic header 00 00 01 00 and 4 embedded PNG frames (256/48/32/16).
	icoData, err := os.ReadFile(icoPath)
	if err != nil {
		t.Fatalf("read ico: %v", err)
	}
	if len(icoData) < 6+4*16 {
		t.Fatalf("ico too small: %d bytes", len(icoData))
	}
	if !bytes.Equal(icoData[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
		t.Fatalf("invalid ICO magic header: %x", icoData[:4])
	}
	imgCount := binary.LittleEndian.Uint16(icoData[4:6])
	if imgCount != 4 {
		t.Fatalf("ICO image count = %d, want 4", imgCount)
	}
	wantDims := []byte{0, 48, 32, 16} // 256px is encoded as 0 in ICO spec.
	pngMagic := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	for i, wantDim := range wantDims {
		entry := icoData[6+i*16 : 6+(i+1)*16]
		if entry[0] != wantDim || entry[1] != wantDim {
			t.Fatalf("ICO frame %d dims = %dx%d, want %dx%d", i, entry[0], entry[1], wantDim, wantDim)
		}
		resSize := binary.LittleEndian.Uint32(entry[8:12])
		resOff := binary.LittleEndian.Uint32(entry[12:16])
		if int(resOff+resSize) > len(icoData) {
			t.Fatalf("ICO frame %d out of bounds: off=%d size=%d total=%d", i, resOff, resSize, len(icoData))
		}
		if !bytes.Equal(icoData[resOff:resOff+8], pngMagic) {
			t.Fatalf("ICO frame %d is not a valid PNG payload", i)
		}
	}

	// Verify AMD64 COFF .syso header (machine 0x8664), .rsrc section, and relocations.
	sysoData, err := os.ReadFile(sysoPath)
	if err != nil {
		t.Fatalf("read syso: %v", err)
	}
	if len(sysoData) < 60 {
		t.Fatalf("syso too small: %d bytes", len(sysoData))
	}
	machine := binary.LittleEndian.Uint16(sysoData[0:2])
	if machine != 0x8664 {
		t.Fatalf("COFF machine = 0x%04x, want 0x8664", machine)
	}
	numSections := binary.LittleEndian.Uint16(sysoData[2:4])
	if numSections != 1 {
		t.Fatalf("COFF NumberOfSections = %d, want 1", numSections)
	}
	secName := string(bytes.TrimRight(sysoData[20:28], "\x00"))
	if secName != ".rsrc" {
		t.Fatalf("COFF section name = %q, want %q", secName, ".rsrc")
	}
	sizeOfRaw := binary.LittleEndian.Uint32(sysoData[36:40])
	ptrToRaw := binary.LittleEndian.Uint32(sysoData[40:44])
	ptrToRelocs := binary.LittleEndian.Uint32(sysoData[44:48])
	numRelocs := binary.LittleEndian.Uint16(sysoData[52:54])
	if sizeOfRaw == 0 || ptrToRaw != 60 {
		t.Fatalf("unexpected .rsrc raw bounds: size=%d ptr=%d", sizeOfRaw, ptrToRaw)
	}
	if numRelocs != 6 {
		t.Fatalf("COFF .rsrc NumberOfRelocations = %d, want 6 (4 icons + 1 group + 1 manifest)", numRelocs)
	}
	if int(ptrToRelocs)+int(numRelocs)*10 > len(sysoData) {
		t.Fatalf("COFF relocations out of bounds")
	}
	for i := 0; i < int(numRelocs); i++ {
		rel := sysoData[int(ptrToRelocs)+i*10 : int(ptrToRelocs)+(i+1)*10]
		symIdx := binary.LittleEndian.Uint32(rel[4:8])
		relType := binary.LittleEndian.Uint16(rel[8:10])
		if symIdx != 0 || relType != 0x0003 {
			t.Fatalf("reloc %d = (sym=%d, type=0x%04x), want (0, 0x0003)", i, symIdx, relType)
		}
	}
}
