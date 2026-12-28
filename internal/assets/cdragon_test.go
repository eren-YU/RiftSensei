package assets

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Minimal valid 1x1 PNG header bytes for cache & upstream mock verification.
var samplePNG = []byte{
	0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde,
}

func TestNormalizeChampionKey(t *testing.T) {
	cases := map[string]string{
		"Chogath":     "Chogath",
		"ChoGath.png": "Chogath",
		"KhaZix":      "Khazix",
		"JarvanIV":    "JarvanIV",
		"XinZhao":     "XinZhao",
		"Kaisa":       "Kaisa",
		"KSante":      "KSante",
		"Wukong":      "MonkeyKing",
		"../LeeSin":   "LeeSin",
	}
	for in, want := range cases {
		if got := NormalizeChampionKey(in); got != want {
			t.Fatalf("NormalizeChampionKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOfflineFallbackReturns200SVG(t *testing.T) {
	failingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer failingSrv.Close()

	cache := NewCache(
		t.TempDir(),
		failingSrv.Client(),
		WithBaseURLs(failingSrv.URL+"/cd", failingSrv.URL+"/dd"),
		WithNegativeTTL(5*time.Second),
	)

	// Champion offline fallback
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/assets/champion/Chogath.png", nil)
	cache.ServeChampionIcon(rec, req, "Chogath")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for offline champion fallback, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("expected image/svg+xml, got %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<svg") || !strings.Contains(body, "科") {
		t.Fatalf("unexpected champion fallback SVG: %s", body)
	}

	// Item offline fallback
	recItem := httptest.NewRecorder()
	reqItem := httptest.NewRequest(http.MethodGet, "/api/assets/item/3068.png", nil)
	cache.ServeItemIcon(recItem, reqItem, "3068")
	if recItem.Code != http.StatusOK {
		t.Fatalf("expected 200 for offline item fallback, got %d", recItem.Code)
	}
	if ct := recItem.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("expected image/svg+xml, got %q", ct)
	}
	if !strings.Contains(recItem.Body.String(), "<svg") {
		t.Fatalf("expected SVG body for item fallback, got %s", recItem.Body.String())
	}
}

func TestFetchAndDiskCacheHit(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(samplePNG)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cache := NewCache(
		dir,
		srv.Client(),
		WithBaseURLs(srv.URL+"/cd", srv.URL+"/dd"),
	)

	// First champion request fetches and writes disk cache
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/api/assets/champion/KhaZix.png", nil)
	cache.ServeChampionIcon(rec1, req1, "KhaZix")
	if rec1.Code != http.StatusOK || rec1.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png on fetch, got %d %q", rec1.Code, rec1.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec1.Body.Bytes(), samplePNG) {
		t.Fatalf("fetched payload mismatch")
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 upstream hit, got %d", hits.Load())
	}

	diskFile := filepath.Join(dir, "champions", "Khazix.img")
	if _, err := os.Stat(diskFile); err != nil {
		t.Fatalf("expected disk cache file %s to exist: %v", diskFile, err)
	}

	// Second cache instance sharing disk dir must serve from disk without hitting upstream
	cache2 := NewCache(
		dir,
		srv.Client(),
		WithBaseURLs(srv.URL+"/cd", srv.URL+"/dd"),
	)
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/assets/champion/Khazix.png", nil)
	cache2.ServeChampionIcon(rec2, req2, "Khazix")
	if rec2.Code != http.StatusOK || !bytes.Equal(rec2.Body.Bytes(), samplePNG) {
		t.Fatalf("disk cache hit failed: code=%d len=%d", rec2.Code, rec2.Body.Len())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected disk cache hit with zero extra upstream requests, got %d", hits.Load())
	}

	// Item fetch and cache hit
	recItem := httptest.NewRecorder()
	reqItem := httptest.NewRequest(http.MethodGet, "/api/assets/item/3078.png", nil)
	cache2.ServeItemIcon(recItem, reqItem, "3078")
	if recItem.Code != http.StatusOK || !bytes.Equal(recItem.Body.Bytes(), samplePNG) {
		t.Fatalf("item fetch failed: code=%d", recItem.Code)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 total upstream hits, got %d", hits.Load())
	}
}

func TestUnwritableCacheDirFallsBackGracefully(t *testing.T) {
	// Point cacheDir at an existing regular file so MkdirAll fails cleanly.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	cache := NewCache(blocker, srv.Client(), WithBaseURLs(srv.URL, srv.URL))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/assets/champion/Shyvana.png", nil)
	cache.ServeChampionIcon(rec, req, "Shyvana")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("expected graceful 200 SVG fallback with unwritable cache dir, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestDynamicDDragonVersionResolution(t *testing.T) {
	var versionHits atomic.Int32
	var gotItemPath atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/versions.json":
			versionHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`["16.24.1","16.23.1"]`))
		default:
			gotItemPath.Store(r.URL.Path)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(samplePNG)
		}
	}))
	defer srv.Close()

	cache := NewCache(
		t.TempDir(),
		srv.Client(),
		WithBaseURLs(srv.URL+"/cd", srv.URL+"/dd"),
		WithDDragonVersionsURL(srv.URL+"/api/versions.json"),
	)

	rec1 := httptest.NewRecorder()
	cache.ServeItemIcon(rec1, httptest.NewRequest(http.MethodGet, "/api/assets/item/3084.png", nil), "3084")
	if rec1.Code != http.StatusOK || rec1.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png with dynamic version, got %d %q", rec1.Code, rec1.Header().Get("Content-Type"))
	}
	if p, _ := gotItemPath.Load().(string); p != "/dd/16.24.1/img/item/3084.png" {
		t.Fatalf("expected item fetch using latest version 16.24.1, got %q", p)
	}

	// Second distinct item must reuse cached version without hitting /api/versions.json again.
	rec2 := httptest.NewRecorder()
	cache.ServeItemIcon(rec2, httptest.NewRequest(http.MethodGet, "/api/assets/item/3078.png", nil), "3078")
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for second item, got %d", rec2.Code)
	}
	if versionHits.Load() != 1 {
		t.Fatalf("expected versions.json to be cached (1 hit), got %d", versionHits.Load())
	}
}

func TestServeRiftMapTextureFallbackAndCache(t *testing.T) {
	// 1. Offline fallback returns 200 obsidian SVG.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer failSrv.Close()

	offCache := NewCache(t.TempDir(), failSrv.Client(), WithBaseURLs(failSrv.URL, failSrv.URL))
	recOff := httptest.NewRecorder()
	offCache.ServeRiftMapTexture(recOff, httptest.NewRequest(http.MethodGet, "/api/assets/map/rift.png", nil))
	if recOff.Code != http.StatusOK || !strings.HasPrefix(recOff.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("expected 200 SVG fallback for offline map, got %d %q", recOff.Code, recOff.Header().Get("Content-Type"))
	}
	if !strings.Contains(recOff.Body.String(), "<svg") {
		t.Fatalf("expected SVG map markup, got %s", recOff.Body.String())
	}

	// 2. Online fetch caches map PNG to disk and serves subsequent calls from disk.
	var mapHits atomic.Int32
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cd/game/levels/map11/info/2dlevelminimap.png" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mapHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(samplePNG)
	}))
	defer okSrv.Close()

	dir := t.TempDir()
	c1 := NewCache(dir, okSrv.Client(), WithBaseURLs(okSrv.URL+"/cd", okSrv.URL+"/dd"))
	r1 := httptest.NewRecorder()
	c1.ServeRiftMapTexture(r1, httptest.NewRequest(http.MethodGet, "/api/assets/map/rift.png", nil))
	if r1.Code != http.StatusOK || r1.Header().Get("Content-Type") != "image/png" || !bytes.Equal(r1.Body.Bytes(), samplePNG) {
		t.Fatalf("map fetch failed: code=%d ct=%q", r1.Code, r1.Header().Get("Content-Type"))
	}
	if _, err := os.Stat(filepath.Join(dir, "maps", "rift-minimap.img")); err != nil {
		t.Fatalf("expected map disk cache file: %v", err)
	}

	c2 := NewCache(dir, okSrv.Client(), WithBaseURLs(okSrv.URL+"/cd", okSrv.URL+"/dd"))
	r2 := httptest.NewRecorder()
	c2.ServeRiftMapTexture(r2, httptest.NewRequest(http.MethodGet, "/api/assets/map/rift.png", nil))
	if r2.Code != http.StatusOK || !bytes.Equal(r2.Body.Bytes(), samplePNG) || mapHits.Load() != 1 {
		t.Fatalf("expected map disk cache hit (hits=%d), code=%d", mapHits.Load(), r2.Code)
	}
}

func TestGamedataModernChampionsCDragonAndSVG(t *testing.T) {
	var gotPath atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath.Store(r.URL.Path)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(samplePNG)
	}))
	defer srv.Close()

	// Online: Ambessa (ID 799) resolves directly via CommunityDragon champion-icons/799.png.
	c := NewCache(t.TempDir(), srv.Client(), WithBaseURLs(srv.URL+"/cd", srv.URL+"/dd"))
	rec := httptest.NewRecorder()
	c.ServeChampionIcon(rec, httptest.NewRequest(http.MethodGet, "/api/assets/champion/Ambessa.png", nil), "Ambessa")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for Ambessa, got %d", rec.Code)
	}
	if p, _ := gotPath.Load().(string); p != "/cd/plugins/rcp-be-lol-game-data/global/default/v1/champion-icons/799.png" {
		t.Fatalf("expected CDragon ID 799 path for Ambessa, got %q", p)
	}

	// Offline: Aurora resolves Chinese glyph "阿" from gamedata catalog.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer failSrv.Close()
	off := NewCache(t.TempDir(), failSrv.Client(), WithBaseURLs(failSrv.URL, failSrv.URL))
	recOff := httptest.NewRecorder()
	off.ServeChampionIcon(recOff, httptest.NewRequest(http.MethodGet, "/api/assets/champion/Aurora.png", nil), "Aurora")
	if recOff.Code != http.StatusOK || !strings.HasPrefix(recOff.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("expected 200 SVG fallback for Aurora, got %d %q", recOff.Code, recOff.Header().Get("Content-Type"))
	}
	if !strings.Contains(recOff.Body.String(), "阿") {
		t.Fatalf("expected Aurora SVG fallback to contain Chinese glyph 阿, got %s", recOff.Body.String())
	}
}
