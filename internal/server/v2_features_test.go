package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riftsensei/internal/contracts"
	"riftsensei/internal/sandbox"
)

func makeTestRoflPayload() []byte {
	stats := `[{"SKIN":"Chogath","RIOT_ID_GAME_NAME":"TestPlayer","RIOT_ID_TAG_LINE":"CN1","TEAM":"100","INDIVIDUAL_POSITION":"JUNGLE","WIN":"Win","CHAMPIONS_KILLED":"9","NUM_DEATHS":"1","ASSISTS":"8","GOLD_EARNED":"15100","ITEM0":"3068"},{"SKIN":"Nocturne","TEAM":"200","INDIVIDUAL_POSITION":"JUNGLE","WIN":"Fail","CHAMPIONS_KILLED":"2","NUM_DEATHS":"7","ASSISTS":"3","GOLD_EARNED":"10200"}]`
	meta, _ := json.Marshal(map[string]any{
		"gameLength":  1740000,
		"gameVersion": "16.24.1",
		"statsJson":   stats,
	})
	header := make([]byte, 288)
	copy(header[:6], []byte("RIOT\x00\x00"))
	binary.LittleEndian.PutUint32(header[270:274], 288)
	binary.LittleEndian.PutUint32(header[274:278], uint32(len(meta)))
	var buf bytes.Buffer
	buf.Write(header)
	buf.Write(meta)
	return buf.Bytes()
}

func TestSandboxAutoHidePreferencesAndRoflImport(t *testing.T) {
	srv, _, h := newTestServer(t, func(c *Config) {
		c.ForceSandbox = false
		c.Matches = sandbox.LoadSandboxMatches()
	})

	// 1. Before any real match exists, all 5 sandbox demo matches remain visible.
	if got := len(srv.ListMatchSummaries()); got != 5 {
		t.Fatalf("expected 5 sandbox fallback matches when zero real matches exist, got %d", got)
	}

	// 2. Import a real .rofl file via POST /api/matches/import-rofl -> sandbox matches auto-hide!
	req := httptest.NewRequest(http.MethodPost, "/api/matches/import-rofl", bytes.NewReader(makeTestRoflPayload()))
	req.Header.Set("X-Rofl-Filename", "HN1-8899001122.rofl")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import-rofl status=%d body=%s", rec.Code, rec.Body.String())
	}
	var imported contracts.MatchDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode imported rofl: %v", err)
	}
	if imported.Summary.MatchId != "HN1_8899001122" || !imported.Summary.RoflMetadataOnly {
		t.Fatalf("unexpected imported rofl summary: %+v", imported.Summary)
	}

	visible := srv.ListMatchSummaries()
	if len(visible) != 1 || visible[0].MatchId != "HN1_8899001122" {
		t.Fatalf("expected sandbox matches auto-hidden once real match exists, got %+v", visible)
	}

	// 3. Enable showSandboxMatches via POST /api/preferences -> 1 real + 5 sandbox = 6 visible.
	prefBody := `{"defaultTerrainMode":"wireframe","defaultPreRollSec":8,"defaultReplaySpeed":0.25,"unspentGoldAlert":1500,"autoFocusNewMatch":true,"showSandboxMatches":true,"historySyncLimit":50,"mainRole":"JUNGLE","coachNote":"重点盯控巢虫前未花金币","maxArchivedMatches":200,"openBrowserOnLaunch":false}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/preferences", strings.NewReader(prefBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/preferences status=%d body=%s", rec.Code, rec.Body.String())
	}
	var savedPrefs contracts.AppPreferences
	if err := json.Unmarshal(rec.Body.Bytes(), &savedPrefs); err != nil {
		t.Fatalf("decode saved prefs: %v", err)
	}
	if !savedPrefs.ShowSandboxMatches || savedPrefs.UnspentGoldAlert != 1500 || savedPrefs.MainRole != "JUNGLE" || savedPrefs.OpenBrowserOnLaunch {
		t.Fatalf("unexpected saved preferences: %+v", savedPrefs)
	}
	if got := len(srv.ListMatchSummaries()); got != 6 {
		t.Fatalf("expected 6 matches when showSandboxMatches=true, got %d", got)
	}
}

func TestBidirectionalGameCfgStorageAndEvolution(t *testing.T) {
	cfgFile := filepath.Join(t.TempDir(), "game.cfg")
	if err := os.WriteFile(cfgFile, []byte("[General]\r\nWindowMode=2\r\n"), 0o644); err != nil {
		t.Fatalf("write temp game.cfg: %v", err)
	}

	_, st, h := newTestServer(t, func(c *Config) {
		c.ForceSandbox = false
		c.ReplayCfgPath = cfgFile
	})

	// Enable EnableReplayApi=1
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/enable-cfg", strings.NewReader(`{"enabled":true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable game.cfg failed: %d %s", rec.Code, rec.Body.String())
	}
	raw, _ := os.ReadFile(cfgFile)
	if !strings.Contains(string(raw), "EnableReplayApi=1") {
		t.Fatalf("expected EnableReplayApi=1 in game.cfg, got:\n%s", string(raw))
	}

	// Disable EnableReplayApi=0
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/enable-cfg", strings.NewReader(`{"enabled":false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("disable game.cfg failed: %d %s", rec.Code, rec.Body.String())
	}
	raw, _ = os.ReadFile(cfgFile)
	if !strings.Contains(string(raw), "EnableReplayApi=0") {
		t.Fatalf("expected EnableReplayApi=0 in game.cfg, got:\n%s", string(raw))
	}

	// Seed an audit mark and verify GET /api/evolution aggregates deaths, trends, and rule violations.
	_ = st.SaveAuditMarks("HN10_2624121701", []contracts.RuleAuditMark{
		{
			RuleId:       "rule-grub-recall",
			RuleTitle:    "巢虫前强制回城",
			Passed:       false,
			TimestampSec: 470,
			VerdictCn:    "07:50 携 1450g 未回城接团阵亡",
		},
	})

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/evolution", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/evolution status=%d body=%s", rec.Code, rec.Body.String())
	}
	var evo contracts.EvolutionSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &evo); err != nil {
		t.Fatalf("decode evolution: %v", err)
	}
	if evo.TotalMatches != 5 || evo.HydratedMatches != 5 || len(evo.Deaths) == 0 || len(evo.Trends) != 5 {
		t.Fatalf("unexpected evolution summary counts: total=%d hydrated=%d deaths=%d trends=%d",
			evo.TotalMatches, evo.HydratedMatches, len(evo.Deaths), len(evo.Trends))
	}
	if len(evo.RuleStats) == 0 || evo.RuleStats[0].FailCount != 1 {
		t.Fatalf("expected top violated rule failCount=1, got %+v", evo.RuleStats)
	}

	// Storage stats & clear audits + rules import
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/storage/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/storage/stats status=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rules/import", strings.NewReader(`{"replace":false,"rules":[{"title":"导入测试信条","content":"龙魂团前60秒落真眼","scope":"辅助","enabled":true}]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/rules/import status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/storage/clear", strings.NewReader(`{"target":"audits"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/storage/clear status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(st.GetAuditMarks("HN10_2624121701")) != 0 {
		t.Fatalf("expected audits cleared")
	}
}
