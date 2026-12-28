package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"riftsensei/internal/assets"
	"riftsensei/internal/byok"
	"riftsensei/internal/contracts"
	"riftsensei/internal/director"
	"riftsensei/internal/sandbox"
	"riftsensei/internal/store"
)

func newTestServer(t *testing.T, opts ...func(*Config)) (*Server, *store.Store, http.Handler) {
	t.Helper()
	// Always disable .env auto-load so tests stay 100% hermetic and never touch external networks.
	st, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.NewWithOptions: %v", err)
	}
	iconCache := assets.NewCache(
		t.TempDir(),
		&http.Client{},
		assets.WithBaseURLs("http://127.0.0.1:1", "http://127.0.0.1:1"),
	)
	cfg := Config{
		Store:        st,
		Director:     director.NewWithClient("http://127.0.0.1:1", &http.Client{}),
		Matches:      sandbox.LoadSandboxMatches(),
		ForceSandbox: true,
		StaticFS: fstest.MapFS{
			"index.html": {Data: []byte("<!doctype html><html><body>RiftSensei SPA</body></html>")},
		},
		ChampionIconFn: iconCache.ServeChampionIcon,
		ItemIconFn:     iconCache.ServeItemIcon,
		MapTextureFn:   iconCache.ServeRiftMapTexture,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	srv := New(cfg)
	return srv, st, srv.Handler()
}

func TestStatusAndMatches(t *testing.T) {
	_, _, h := newTestServer(t)

	// GET /api/status
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status status=%d body=%s", rec.Code, rec.Body.String())
	}
	var status contracts.EngineStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.Mode != "sandbox" || status.LcuConnected {
		t.Fatalf("unexpected status mode: %+v", status)
	}
	if status.ByokConfigured || status.CredentialSource != "none" || status.AppSignature != "riftsensei" {
		t.Fatalf("unexpected v1 status fields: %+v", status)
	}

	// GET /api/matches
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/matches", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/matches status=%d", rec.Code)
	}
	var list []contracts.MatchSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode matches: %v", err)
	}
	if len(list) != 5 {
		t.Fatalf("expected 5 sandbox matches, got %d", len(list))
	}

	// GET /api/matches/{id}
	id := "HN10_2624121701"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/matches/"+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/matches/%s status=%d body=%s", id, rec.Code, rec.Body.String())
	}
	var detail contracts.MatchDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.Summary.MatchId != id || len(detail.Pivots) != 3 || detail.AuditMarks == nil {
		t.Fatalf("unexpected detail: id=%s pivots=%d auditNil=%v", detail.Summary.MatchId, len(detail.Pivots), detail.AuditMarks == nil)
	}
}

func TestDirectorSeekFollowAndEnableCfg(t *testing.T) {
	_, _, h := newTestServer(t)

	body := `{"matchId":"HN10_2624121701","gameId":2624121701,"timestampSec":1720,"preRollSec":5,"speed":0.5,"cameraX":4950,"cameraY":10350,"focusParticipantId":2}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/seek", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("seek status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp contracts.DirectorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode seek resp: %v", err)
	}
	if !resp.Ok || resp.Mode != "sandbox_sim" || resp.SeekedToSec != 1715 || resp.Speed != 0.5 {
		t.Fatalf("unexpected director response: %+v", resp)
	}

	// Follow toggle
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/follow", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("follow toggle status=%d body=%s", rec.Code, rec.Body.String())
	}
	var st contracts.EngineStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.DirectorFollow {
		t.Fatalf("expected directorFollow=true after toggle, got false")
	}

	// Follow explicit false
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/follow", strings.NewReader(`{"enabled":false}`)))
	st = contracts.EngineStatus{}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.DirectorFollow {
		t.Fatalf("expected directorFollow=false after explicit false, got true")
	}

	// Enable cfg (sandbox toggle)
	director.SetSandboxReplayApiEnabled(false)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/director/enable-cfg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable-cfg status=%d body=%s", rec.Code, rec.Body.String())
	}
	var cfgResp struct {
		contracts.EngineStatus
		Ok        bool   `json:"ok"`
		MessageCn string `json:"messageCn"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatalf("decode enable-cfg: %v", err)
	}
	if !cfgResp.Ok || !cfgResp.ReplayCfgEnabled || cfgResp.MessageCn == "" {
		t.Fatalf("unexpected enable-cfg response: %+v", cfgResp)
	}
}

func TestRulesCRUD(t *testing.T) {
	_, _, h := newTestServer(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rules", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/rules status=%d", rec.Code)
	}
	var seeded []contracts.TacticalRule
	if err := json.Unmarshal(rec.Body.Bytes(), &seeded); err != nil {
		t.Fatalf("decode rules: %v", err)
	}
	if len(seeded) < 6 {
		t.Fatalf("expected >= 6 seeded rules, got %d", len(seeded))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rules", strings.NewReader(`{"title":"测试信条","content":"先清线再动河道","scope":"打野"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/rules status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created contracts.TacticalRule
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created rule: %v", err)
	}
	if created.Id == "" || !created.Enabled {
		t.Fatalf("unexpected created rule: %+v", created)
	}

	updBytes, _ := json.Marshal(map[string]any{
		"id":      created.Id,
		"title":   "更新信条",
		"content": "控线后再进野",
		"scope":   "全局",
		"enabled": false,
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rules", bytes.NewReader(updBytes)))
	if rec.Code != http.StatusOK {
		t.Fatalf("update rule status=%d body=%s", rec.Code, rec.Body.String())
	}
	var updated contracts.TacticalRule
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Id != created.Id || updated.Enabled || updated.Title != "更新信条" {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules/"+created.Id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete rule status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules/"+created.Id, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting missing rule, got %d", rec.Code)
	}
}

func TestConfigMasking(t *testing.T) {
	_, _, h := newTestServer(t)

	const secret = "sk-super-secret-value-9876"
	payload := `{"provider":"openai","model":"gpt-4o","baseUrl":"https://api.openai.com","apiKey":"` + secret + `"}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/config status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("POST /api/config leaked raw apiKey: %s", rec.Body.String())
	}
	var cfg contracts.ByokConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if !cfg.HasApiKey || cfg.ApiKeyMasked != "sk-...9876" {
		t.Fatalf("unexpected masked config: %+v", cfg)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config status=%d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("GET /api/config leaked raw apiKey: %s", rec.Body.String())
	}
}

func TestSemanticAuditAndAIFrame(t *testing.T) {
	var callCount atomic.Int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callCount.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "deepseek-v4.1-flash-1214",
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"reasoning_content": "先检查 07:50 未花金币与位置",
							"content":           `{"marks":[{"ruleId":"rule-grub-recall","ruleTitle":"巢虫前强制回城","passed":false,"timestampSec":470,"verdictCn":"07:50带1380g接巢虫"}]}`,
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v4.1-flash-1214",
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"reasoning_content": "观察科加斯站位与魔腾大招窗口",
						"content":           `{"headlineCn":"大龙坑口沉默稳拿男爵","analysisCn":"W沉默限制拼惩，双惩斩杀稳收男爵。","vectors":[{"fromX":2550,"fromY":8450,"toX":4850,"toY":10350,"kind":"optimal","labelCn":"最优：绕河道"}]}`,
					},
				},
			},
		})
	}))
	defer mockLLM.Close()

	_, st, h := newTestServer(t, func(c *Config) {
		c.Gateway = byok.NewGatewayWithClient(mockLLM.Client())
	})

	// Unconfigured -> HTTP 400 on both semantic-audit and ai-frame
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/matches/HN10_2624121701/semantic-audit", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unconfigured semantic-audit, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/matches/HN10_2624121701/ai-frame", strings.NewReader(`{"timestampSec":1720}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unconfigured ai-frame, got %d", rec.Code)
	}

	if _, err := st.SaveConfig(contracts.ByokConfigInput{
		Provider: "deepseek",
		Model:    "deepseek-v4.1-flash-1214",
		BaseUrl:  mockLLM.URL,
		ApiKey:   "sk-test-12345678",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// Semantic audit 200 + merged persistence + reasoningCn
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/matches/HN10_2624121701/semantic-audit", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 semantic-audit, got %d body=%s", rec.Code, rec.Body.String())
	}
	var marks []contracts.RuleAuditMark
	if err := json.Unmarshal(rec.Body.Bytes(), &marks); err != nil {
		t.Fatalf("decode marks: %v", err)
	}
	if len(marks) != 1 || marks[0].RuleId != "rule-grub-recall" || marks[0].ReasoningCn == "" {
		t.Fatalf("unexpected marks: %+v", marks)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/matches/HN10_2624121701", nil))
	var detail contracts.MatchDetail
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if len(detail.AuditMarks) != 1 || detail.AuditMarks[0].TimestampSec != 470 {
		t.Fatalf("expected merged audit marks in match detail, got %+v", detail.AuditMarks)
	}

	// AI frame 200
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/matches/HN10_2624121701/ai-frame", strings.NewReader(`{"timestampSec":1720,"pivotRank":1}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 ai-frame, got %d body=%s", rec.Code, rec.Body.String())
	}
	var frame contracts.FrameAnalysisResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &frame); err != nil {
		t.Fatalf("decode frame: %v", err)
	}
	if frame.HeadlineCn == "" || frame.ReasoningCn == "" || len(frame.Vectors) != 1 {
		t.Fatalf("unexpected frame response: %+v", frame)
	}
}

func TestChatStreamSSEAndUnconfiguredChat(t *testing.T) {
	var round atomic.Int32
	mockSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if n == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"定位大龙坑时间点\"}}]}\n\n")
			flusher.Flush()
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"seek_replay_director\",\"arguments\":\"{\\\"timestampSec\\\":1720,\\\"speed\\\":0.5,\\\"labelCn\\\":\\\"大龙\\\"}\"}}]}}]}\n\n")
			flusher.Flush()
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"已跳转至 [28:40]。\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer mockSSE.Close()

	_, st, h := newTestServer(t, func(c *Config) {
		c.Gateway = byok.NewGatewayWithClient(mockSSE.Client())
	})

	// Unconfigured POST /api/chat direct jump
	body := `{"matchId":"HN10_2624121701","currentSec":100,"messages":[{"role":"user","content":"帮我跳转到 [28:40]"}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp contracts.ChatTurnResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.DirectorResult == nil || resp.DirectorResult.SeekedToSec != 1720 {
		t.Fatalf("expected direct jump to 1720s, got %+v", resp)
	}

	// Configured POST /api/chat/stream SSE
	if _, err := st.SaveConfig(contracts.ByokConfigInput{
		Provider: "deepseek",
		Model:    "deepseek-v4.1-flash-1214",
		BaseUrl:  mockSSE.URL,
		ApiKey:   "sk-stream-test-1234",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ts := httptest.NewServer(h)
	defer ts.Close()

	httpResp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", strings.NewReader(`{"matchId":"HN10_2624121701","currentSec":100,"messages":[{"role":"user","content":"带我看大龙"}]}`))
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("stream status=%d", httpResp.StatusCode)
	}

	seen := map[string]bool{}
	sc := bufio.NewScanner(httpResp.Body)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var evt contracts.ChatStreamEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &evt); err == nil {
			seen[evt.Type] = true
		}
	}
	for _, want := range []string{"thinking", "tool_call", "client_action", "tool_result", "delta", "done"} {
		if !seen[want] {
			t.Fatalf("missing SSE event %q in stream; seen=%v", want, seen)
		}
	}
}

func TestLiveEventsSSEAndAdminShutdown(t *testing.T) {
	var shutdownCalled atomic.Bool
	srv, _, h := newTestServer(t, func(c *Config) {
		c.ShutdownFn = func() { shutdownCalled.Store(true) }
	})

	ts := httptest.NewServer(h)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	sc := bufio.NewScanner(resp.Body)
	gotStatus := false
	gotProgress := false
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var evt contracts.LiveServerEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &evt); err != nil {
			t.Fatalf("decode live event: %v", err)
		}
		if evt.Type == "status" && evt.Status != nil && evt.Status.AppSignature == "riftsensei" {
			gotStatus = true
			srv.BroadcastEvent(contracts.LiveServerEvent{Type: "director_progress", MessageCn: "下载中", ProgressPct: 45})
		}
		if evt.Type == "director_progress" && evt.ProgressPct == 45 {
			gotProgress = true
			break
		}
	}
	if !gotStatus || !gotProgress {
		t.Fatalf("expected status+director_progress SSE events; gotStatus=%v gotProgress=%v", gotStatus, gotProgress)
	}

	// Admin shutdown returns 200 and invokes callback asynchronously
	rec := httptest.NewRecorder()
	sreq := httptest.NewRequest(http.MethodPost, "/api/admin/shutdown", nil)
	sreq.RemoteAddr = "127.0.0.1:54321"
	h.ServeHTTP(rec, sreq)
	if rec.Code != http.StatusOK {
		t.Fatalf("shutdown status=%d body=%s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && !shutdownCalled.Load() {
		time.Sleep(15 * time.Millisecond)
	}
	if !shutdownCalled.Load() {
		t.Fatalf("expected ShutdownFn to be invoked")
	}
}

func TestImportMatchDetailAndSPAAndAssets(t *testing.T) {
	_, st, h := newTestServer(t)

	importJSON := `{
		"summary": {
			"matchId": "TEST_IMPORT_001",
			"gameId": 99001,
			"queueName": "单双排位",
			"gameVersion": "26.24",
			"timestampMs": 1999999999999,
			"durationSec": 120,
			"win": true,
			"side": "blue",
			"focalParticipantId": 1,
			"focalChampionKey": "Chogath",
			"focalChampionCn": "科加斯",
			"opponentChampionKey": "Nocturne",
			"opponentChampionCn": "魔腾"
		},
		"participants": [{"participantId":1,"side":"blue","role":"JUNGLE","championKey":"Chogath","championCn":"科加斯","isFocal":true}],
		"samples": [
			{"timestampSec":0,"blueGold":2500,"redGold":2500,"blueTowers":11,"redTowers":11,"participants":[{"participantId":1,"x":400,"y":400,"level":1,"totalGold":500,"unspentGold":0,"cs":0,"hpPct":100,"alive":true}]},
			{"timestampSec":60,"blueGold":3200,"redGold":2900,"blueTowers":11,"redTowers":11,"participants":[{"participantId":1,"x":4950,"y":10350,"level":3,"totalGold":900,"unspentGold":400,"cs":12,"hpPct":90,"alive":true}]},
			{"timestampSec":120,"blueGold":6000,"redGold":3500,"blueTowers":11,"redTowers":10,"baronSide":"blue","participants":[{"participantId":1,"x":4950,"y":10350,"level":4,"totalGold":1600,"unspentGold":1100,"cs":24,"hpPct":85,"alive":true}]}
		],
		"events": [
			{"id":"ev1","timestampSec":110,"type":"BARON","side":"blue","actorId":1,"x":4950,"y":10350,"labelCn":"蓝方拿下大龙"}
		]
	}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/matches/import", strings.NewReader(importJSON)))
	if rec.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", rec.Code, rec.Body.String())
	}
	var imported contracts.MatchDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode imported: %v", err)
	}
	if imported.Summary.MatchId != "TEST_IMPORT_001" || len(imported.Pivots) == 0 {
		t.Fatalf("expected imported match with computed pivots, got %+v", imported.Summary)
	}
	if st.CountMatches() != 1 {
		t.Fatalf("expected imported match archived to store, got count=%d", st.CountMatches())
	}

	// Champion icon 200 OK SVG fallback
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/assets/champion/Chogath.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("champion icon status=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("expected SVG fallback content-type, got %q", ct)
	}

	// Rift map texture 200 OK SVG fallback
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/assets/map/rift.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("rift map status=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("expected SVG fallback for rift map, got %q", ct)
	}

	// SPA root /
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	bodyBytes, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || !strings.Contains(string(bodyBytes), "RiftSensei SPA") {
		t.Fatalf("unexpected SPA root status=%d body=%s", rec.Code, string(bodyBytes))
	}

	// Unknown SPA route falls back to index.html
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/matches/unknown", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "RiftSensei SPA") {
		t.Fatalf("expected SPA fallback for unknown non-api route, got %d", rec.Code)
	}

	// Unknown /api/* route returns 404 JSON
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /api route, got %d", rec.Code)
	}

	// Reject non-loopback Origin on mutating /api/* (zero wildcard CORS)
	req := httptest.NewRequest(http.MethodPost, "/api/rules", strings.NewReader(`{"title":"x","content":"y"}`))
	req.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback origin POST, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("expected empty ACAO for evil origin, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestByokTestInheritsSavedCustomEndpointOnPartialDraft(t *testing.T) {
	var hits int
	var lastModel string
	var lastAuth string
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		lastAuth = r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		lastModel = body.Model
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": body.Model,
			"choices": []map[string]any{
				{"message": map[string]any{"content": "OK"}},
			},
		})
	}))
	defer mockLLM.Close()

	_, st, h := newTestServer(t, func(c *Config) {
		c.Gateway = byok.NewGatewayWithClient(mockLLM.Client())
	})

	if _, err := st.SaveConfig(contracts.ByokConfigInput{
		Provider: "openai",
		Model:    "saved-custom-model",
		BaseUrl:  mockLLM.URL,
		ApiKey:   "sk-custom-key-1234",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/byok/test", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/byok/test {} status=%d body=%s", rec.Code, rec.Body.String())
	}
	var res contracts.ByokTestResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Ok || hits != 1 || lastModel != "saved-custom-model" || lastAuth != "Bearer sk-custom-key-1234" {
		t.Fatalf("unexpected {} test result: res=%+v hits=%d model=%q auth=%q", res, hits, lastModel, lastAuth)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/byok/test", strings.NewReader(`{"model":"override-model"}`)))
	res = contracts.ByokTestResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Ok || hits != 2 || lastModel != "override-model" || lastAuth != "Bearer sk-custom-key-1234" {
		t.Fatalf("unexpected partial test result: res=%+v hits=%d model=%q auth=%q", res, hits, lastModel, lastAuth)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/byok/test", strings.NewReader(`{"provider":"anthropic"}`)))
	res = contracts.ByokTestResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Ok || hits != 2 {
		t.Fatalf("expected cross-provider draft without key to fail without hitting mock: res=%+v hits=%d", res, hits)
	}
}
