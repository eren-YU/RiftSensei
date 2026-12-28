package byok

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"riftsensei/internal/contracts"
	"riftsensei/internal/store"
)

type fakeMatchProvider struct {
	match contracts.MatchDetail
}

func (f fakeMatchProvider) GetMatch(matchId string) (contracts.MatchDetail, bool) {
	if matchId == f.match.Summary.MatchId {
		return f.match, true
	}
	return contracts.MatchDetail{}, false
}

func (f fakeMatchProvider) ListMatchSummaries() []contracts.MatchSummary {
	return []contracts.MatchSummary{f.match.Summary}
}

func sampleMatchDetail() contracts.MatchDetail {
	return contracts.MatchDetail{
		Summary: contracts.MatchSummary{
			MatchId:            "HN10_TEST_01",
			GameId:             2624121701,
			QueueName:          "单双排",
			GameVersion:        "26.24",
			DurationSec:        1980,
			Win:                true,
			Side:               "blue",
			FocalParticipantId: 2,
			FocalChampionKey:   "Chogath",
			FocalChampionCn:    "科加斯",
			OpponentChampionCn: "魔腾",
			Kills:              6,
			Deaths:             2,
			Assists:            9,
			GoldDiff14:         -2100,
			PivotCount:         2,
		},
		Participants: []contracts.ParticipantInfo{
			{
				ParticipantId: 2,
				Side:          "blue",
				Role:          "JUG",
				ChampionKey:   "Chogath",
				ChampionCn:    "科加斯",
				IsFocal:       true,
				ItemEvents: []contracts.ItemEvent{
					{TimestampSec: 520, ItemId: 3111, ItemNameCn: "水银之靴", Cost: 1200},
				},
			},
		},
		Samples: []contracts.TimelineSample{
			{
				TimestampSec: 470,
				BlueGold:     12000,
				RedGold:      13200,
				WpPct:        42.5,
				BlueDragons:  0,
				RedDragons:   1,
				BlueGrubs:    0,
				RedGrubs:     0,
				BaronSide:    "",
				Participants: []contracts.ParticipantSample{
					{ParticipantId: 2, X: 4950, Y: 10350, Level: 6, TotalGold: 2980, UnspentGold: 1380, Cs: 48, HpPct: 68, Alive: true},
				},
			},
			{
				TimestampSec: 1720,
				BlueGold:     51200,
				RedGold:      50400,
				WpPct:        64.2,
				BlueDragons:  2,
				RedDragons:   2,
				BlueGrubs:    3,
				RedGrubs:     3,
				BaronSide:    "blue",
				Participants: []contracts.ParticipantSample{
					{ParticipantId: 2, X: 5000, Y: 10300, Level: 16, TotalGold: 12900, UnspentGold: 450, Cs: 210, HpPct: 82, Alive: true},
				},
			},
		},
		Events: []contracts.MatchEvent{
			{Id: "e1", TimestampSec: 475, Type: "KILL", Side: "red", ActorId: 7, TargetId: 2, X: 4950, Y: 10350, LabelCn: "巢虫前被击杀"},
			{Id: "e2", TimestampSec: 1720, Type: "BARON", Side: "blue", ActorId: 2, X: 4950, Y: 10350, LabelCn: "大龙坑口抢龙"},
		},
		Pivots: []contracts.PivotPoint{
			{Rank: 1, TimestampSec: 1720, DeltaWp: 24.8, HeadlineCn: "大龙坑口沉默双惩斩杀", DetailCn: "W 沉默魔腾后 R+惩戒 2920 斩杀大龙。"},
			{Rank: 2, TimestampSec: 470, DeltaWp: -16.4, HeadlineCn: "巢虫前揣千金接团阵亡", DetailCn: "手握 1380g 未回城强接河道团阵亡。"},
		},
	}
}

func TestStoreMaskingCRUDAndAtomicPermissions(t *testing.T) {
	dir := t.TempDir()
	s, err := store.NewWithOptions(dir, store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}

	// Default config should be gemini / gemini-helium and unmasked key empty.
	cfg := s.GetConfig()
	if cfg.Provider != "gemini" || cfg.Model != "gemini-helium" || cfg.HasApiKey {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	// Pre-seeded 6 S16 rules on first run.
	rules := s.ListRules()
	if len(rules) != 6 {
		t.Fatalf("expected 6 seeded rules, got %d", len(rules))
	}

	// Save secret key and verify config.json has 0600 permissions and API view is masked.
	savedCfg, err := s.SaveConfig(contracts.ByokConfigInput{
		Provider: "openai",
		Model:    "gpt-4o",
		ApiKey:   "sk-proj-secretvalue1234",
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if !savedCfg.HasApiKey || savedCfg.ApiKeyMasked != "sk-...1234" {
		t.Fatalf("expected masked key sk-...1234, got %+v", savedCfg)
	}
	if strings.Contains(savedCfg.ApiKeyMasked, "secretvalue") {
		t.Fatalf("masked key leaked secret: %q", savedCfg.ApiKeyMasked)
	}

	fi, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("stat config.json: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected config.json perm 0600, got %o", fi.Mode().Perm())
	}

	// Blank apiKey with same provider preserves stored key.
	updatedCfg, err := s.SaveConfig(contracts.ByokConfigInput{
		Provider: "openai",
		Model:    "gpt-4o-mini",
		ApiKey:   "",
	})
	if err != nil {
		t.Fatalf("SaveConfig preserve key: %v", err)
	}
	if !updatedCfg.HasApiKey || s.GetRawConfig().APIKey != "sk-proj-secretvalue1234" {
		t.Fatalf("expected existing apiKey preserved on same provider update")
	}

	// Switching provider with blank key must NOT carry old provider key across.
	switchedCfg, err := s.SaveConfig(contracts.ByokConfigInput{
		Provider: "anthropic",
		ApiKey:   "",
	})
	if err != nil {
		t.Fatalf("SaveConfig switch provider: %v", err)
	}
	if switchedCfg.HasApiKey || s.GetRawConfig().APIKey != "" {
		t.Fatalf("expected apiKey cleared when switching provider with empty key")
	}

	// CRUD rules + concurrent safety + persistence across reopen.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.SaveRule(contracts.TacticalRule{
				Title:   "并发测试信条",
				Content: "控龙前清真眼",
				Scope:   "全局",
				Enabled: true,
			})
		}()
	}
	wg.Wait()
	if got := len(s.ListRules()); got != 10 {
		t.Fatalf("expected 10 rules after concurrent saves, got %d", got)
	}

	firstID := s.ListRules()[0].Id
	if err := s.DeleteRule(firstID); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}

	if err := s.SaveAuditMarks("HN10_TEST_01", []contracts.RuleAuditMark{
		{RuleId: "rule-grub-recall", RuleTitle: "巢虫前强制回城", Passed: false, TimestampSec: 470, VerdictCn: "未回城揣1380g阵亡"},
	}); err != nil {
		t.Fatalf("SaveAuditMarks: %v", err)
	}

	reopened, err := store.New(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if got := len(reopened.ListRules()); got != 9 {
		t.Fatalf("expected 9 persisted rules, got %d", got)
	}
	if got := len(reopened.GetAuditMarks("HN10_TEST_01")); got != 1 {
		t.Fatalf("expected 1 persisted audit mark, got %d", got)
	}
}

func TestOpenAIToolCallingRoundtrip(t *testing.T) {
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected OpenAI path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test-openai-9999" {
			t.Errorf("unexpected Authorization header: %q", r.Header.Get("Authorization"))
		}
		var reqBody map[string]any
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Errorf("decode request: %v", err)
		}

		n := atomic.AddInt32(&round, 1)
		w.Header().Set("Content-Type", "application/json")
		switch n {
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "gpt-4o",
				"choices": []map[string]any{{
					"message": map[string]any{
						"role": "assistant",
						"tool_calls": []map[string]any{
							{
								"id":   "call_1",
								"type": "function",
								"function": map[string]any{
									"name":      "inspect_timeline_window",
									"arguments": `{"matchId":"HN10_TEST_01","startSec":460,"endSec":485}`,
								},
							},
							{
								"id":   "call_2",
								"type": "function",
								"function": map[string]any{
									"name":      "seek_replay_director",
									"arguments": `{"matchId":"HN10_TEST_01","timestampSec":470,"speed":0.5,"labelCn":"巢虫前未回城"}`,
								},
							},
						},
					},
				}},
			})
		default:
			// Verify tool outputs were fed back.
			msgs, _ := reqBody["messages"].([]any)
			foundToolMsg := false
			for _, m := range msgs {
				if mm, ok := m.(map[string]any); ok && mm["role"] == "tool" {
					foundToolMsg = true
					break
				}
			}
			if !foundToolMsg {
				t.Errorf("expected tool result messages in round 2")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "gpt-4o",
				"choices": []map[string]any{{
					"message": map[string]any{
						"role":    "assistant",
						"content": "在 [07:50] 你手握 1380g 未回城强接巢虫团，已为你跳转至该节点。",
					},
				}},
			})
		}
	}))
	defer srv.Close()

	s, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	directorCalled := false
	var gotCmd contracts.DirectorCommand
	resp := RunChatTurn(context.Background(), ToolContext{
		Store:   s,
		Matches: fakeMatchProvider{match: sampleMatchDetail()},
		Director: func(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse {
			directorCalled = true
			gotCmd = cmd
			return contracts.DirectorResponse{
				Ok:          true,
				Mode:        "sandbox_sim",
				SeekedToSec: cmd.TimestampSec,
				Speed:       cmd.Speed,
				MessageCn:   "模拟导播已跳转 07:50",
			}
		},
		Gateway: NewGatewayWithClient(srv.Client()),
	}, store.RawByokConfig{
		Provider: "openai",
		Model:    "gpt-4o",
		BaseURL:  srv.URL,
		APIKey:   "sk-test-openai-9999",
	}, contracts.ChatRequest{
		MatchId:    "HN10_TEST_01",
		CurrentSec: 470,
		Messages:   []contracts.ChatMessage{{Role: "user", Content: "07:50 我该不该接巢虫？"}},
	})

	if !directorCalled || gotCmd.TimestampSec != 470 || gotCmd.Speed != 0.5 {
		t.Fatalf("expected director called at 470s 0.5x, called=%v cmd=%+v", directorCalled, gotCmd)
	}
	if len(resp.ToolCallsExecuted) != 2 {
		t.Fatalf("expected 2 tool calls, got %v", resp.ToolCallsExecuted)
	}
	if len(resp.ClientActions) != 1 || resp.ClientActions[0].Type != "SEEK_TIMELINE" || resp.ClientActions[0].TimestampSec != 470 {
		t.Fatalf("expected SEEK_TIMELINE action at 470, got %+v", resp.ClientActions)
	}
	if !strings.Contains(resp.ReplyMarkdown, "[07:50]") {
		t.Fatalf("unexpected reply: %q", resp.ReplyMarkdown)
	}
}

func TestGeminiToolCallingRoundtrip(t *testing.T) {
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-helium:generateContent" {
			t.Errorf("unexpected Gemini path: %s", r.URL.Path)
		}
		if r.Header.Get("x-goog-api-key") != "AIzaFakeGeminiKey1234" {
			t.Errorf("unexpected Gemini key header: %q", r.Header.Get("x-goog-api-key"))
		}
		var reqBody map[string]any
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Errorf("decode gemini request: %v", err)
		}

		n := atomic.AddInt32(&round, 1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-helium",
				"candidates": []map[string]any{{
					"content": map[string]any{
						"role": "model",
						"parts": []map[string]any{
							{
								"functionCall": map[string]any{
									"name": "seek_replay_director",
									"args": map[string]any{"matchId": "HN10_TEST_01", "timestampSec": 1720, "speed": 0.5, "labelCn": "大龙抢龙"},
								},
								"thoughtSignature": "sig-abc",
							},
							{
								"functionCall": map[string]any{
									"name": "save_tactical_rule",
									"args": map[string]any{"title": "大龙先沉默", "content": "拼惩前先 W 沉默敌方打野", "scope": "科加斯"},
								},
							},
						},
					},
				}},
			})
			return
		}
		// Ensure thoughtSignature echoed back on functionCall part in round 2.
		raw, _ := json.Marshal(reqBody)
		if !strings.Contains(string(raw), "sig-abc") || !strings.Contains(string(raw), "functionResponse") {
			t.Errorf("expected thoughtSignature and functionResponse in round 2 payload: %s", string(raw))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"modelVersion": "gemini-helium",
			"candidates": []map[string]any{{
				"content": map[string]any{
					"role":  "model",
					"parts": []map[string]any{{"text": "已跳转 [28:40] 并保存新信条「大龙先沉默」。"}},
				},
			}},
		})
	}))
	defer srv.Close()

	s, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	directorCalled := false
	resp := RunChatTurn(context.Background(), ToolContext{
		Store:   s,
		Matches: fakeMatchProvider{match: sampleMatchDetail()},
		Director: func(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse {
			directorCalled = true
			return contracts.DirectorResponse{Ok: true, Mode: "sandbox_sim", SeekedToSec: cmd.TimestampSec, Speed: cmd.Speed, MessageCn: "已跳转"}
		},
		Gateway: NewGatewayWithClient(srv.Client()),
	}, store.RawByokConfig{
		Provider: "gemini",
		Model:    "gemini-helium",
		BaseURL:  srv.URL,
		APIKey:   "AIzaFakeGeminiKey1234",
	}, contracts.ChatRequest{
		MatchId:    "HN10_TEST_01",
		CurrentSec: 1700,
		Messages:   []contracts.ChatMessage{{Role: "user", Content: "看 28:40 并保存结论"}},
	})

	if !directorCalled {
		t.Fatalf("expected director callback to execute")
	}
	hasSeek, hasRuleSaved := false, false
	for _, a := range resp.ClientActions {
		if a.Type == "SEEK_TIMELINE" && a.TimestampSec == 1720 {
			hasSeek = true
		}
		if a.Type == "RULE_SAVED" && a.CaptionCn == "大龙先沉默" {
			hasRuleSaved = true
		}
	}
	if !hasSeek || !hasRuleSaved {
		t.Fatalf("missing expected client actions: %+v", resp.ClientActions)
	}
	if len(s.ListRules()) != 7 {
		t.Fatalf("expected rule persisted (7 total), got %d", len(s.ListRules()))
	}
}

func TestUnconfiguredChatDirectJumpAndSemanticAuditError(t *testing.T) {
	s, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}

	// Unconfigured audit MUST return ErrBYOKNotConfigured (no fake hardcoded verdicts).
	_, err = RunSemanticAudit(context.Background(), store.RawByokConfig{Provider: "gemini"}, sampleMatchDetail(), s.ListRules())
	if !errors.Is(err, ErrBYOKNotConfigured) {
		t.Fatalf("expected ErrBYOKNotConfigured, got %v", err)
	}

	// Unconfigured chat with direct timestamp still jumps.
	resp := RunChatTurn(context.Background(), ToolContext{
		Store:   s,
		Matches: fakeMatchProvider{match: sampleMatchDetail()},
		Director: func(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse {
			return contracts.DirectorResponse{Ok: true, Mode: "sandbox_sim", SeekedToSec: cmd.TimestampSec, Speed: cmd.Speed, MessageCn: "模拟跳转"}
		},
	}, store.RawByokConfig{Provider: "gemini"}, contracts.ChatRequest{
		MatchId:  "HN10_TEST_01",
		Messages: []contracts.ChatMessage{{Role: "user", Content: "帮我看看 [28:40]"}},
	})
	if len(resp.ClientActions) != 1 || resp.ClientActions[0].TimestampSec != 1720 {
		t.Fatalf("expected direct seek to 1720, got %+v", resp.ClientActions)
	}
	if !strings.Contains(resp.ReplyMarkdown, "⌘,") {
		t.Fatalf("expected ⌘, prompt in reply, got %q", resp.ReplyMarkdown)
	}
}

func TestDistillRulesAndSemanticAuditSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(raw), "规则提纯器") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "deepseek-chat",
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": "```json\n{\"rules\":[{\"title\":\"双河蟹先看中线\",\"content\":\"中路没线权绝不拼第一波河蟹\",\"scope\":\"打野\"},{\"title\":\"大龙前留扫描\",\"content\":\"大龙刷新前 60 秒提前布视野\"}]}\n```",
					},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-chat",
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"marks":[{"ruleId":"rule-grub-recall","ruleTitle":"巢虫前强制回城","passed":false,"timestampSec":470,"verdictCn":"这是一个超过二十六个字符长度用于检验截断保护逻辑的审片裁决文本测试","vectors":[{"fromX":4950,"fromY":10350,"toX":400,"toY":400,"kind":"optimal","labelCn":"提前回城补装"}]}]}`,
				},
			}},
		})
	}))
	defer srv.Close()

	gw := NewGatewayWithClient(srv.Client())
	cfg := store.RawByokConfig{
		Provider: "deepseek",
		Model:    "deepseek-chat",
		BaseURL:  srv.URL,
		APIKey:   "sk-ds-testkey5678",
	}

	distilled, err := gw.DistillRulesFromText(context.Background(), cfg, "中路没线权千万别抢河蟹，大龙前一分钟提前占视野。", "打野")
	if err != nil {
		t.Fatalf("DistillRulesFromText: %v", err)
	}
	if len(distilled) != 2 || distilled[0].Title != "双河蟹先看中线" || distilled[1].Scope != "打野" {
		t.Fatalf("unexpected distilled rules: %+v", distilled)
	}

	marks, err := gw.RunSemanticAudit(context.Background(), cfg, sampleMatchDetail(), []contracts.TacticalRule{
		{Id: "rule-grub-recall", Title: "巢虫前强制回城", Content: "巢虫前 45 秒必回城花光金币", Scope: "打野", Enabled: true},
	})
	if err != nil {
		t.Fatalf("RunSemanticAudit: %v", err)
	}
	if len(marks) != 1 || marks[0].Passed || marks[0].TimestampSec != 470 {
		t.Fatalf("unexpected audit marks: %+v", marks)
	}
	if utf8.RuneCountInString(marks[0].VerdictCn) > 26 {
		t.Fatalf("verdictCn exceeds 26 runes: %q", marks[0].VerdictCn)
	}
}

func TestTestConnectionOllamaNoKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("expected no Authorization header for keyless Ollama, got %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "qwen2.5:14b",
			"choices": []map[string]any{{"message": map[string]any{"content": "OK"}}},
		})
	}))
	defer srv.Close()

	gw := NewGatewayWithClient(srv.Client())
	res := gw.TestConnection(context.Background(), store.RawByokConfig{
		Provider: "ollama",
		Model:    "qwen2.5:14b",
		BaseURL:  srv.URL,
	})
	if !res.Ok || res.Model != "qwen2.5:14b" {
		t.Fatalf("expected ollama test connection ok, got %+v", res)
	}
}

func TestEnvDiscoveryAndAliasNormalization(t *testing.T) {
	dir := t.TempDir()
	envDir := t.TempDir()
	envPath := filepath.Join(envDir, "personal-credentials.env")
	// Synthetic dummy credential only — never use real tokens in tests.
	envContent := "# dummy test file\nexport ANTHROPIC_AUTH_TOKEN=sk-dummy-test-0000ABCD\nANTHROPIC_BASE_URL=\"https://gateway.example.invalid/anthropic\"\nANTHROPIC_MODEL=\"claude-sonnet-4\"\n"
	if err := os.WriteFile(envPath, []byte(envContent), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	s, err := store.NewWithOptions(dir, store.Options{
		EnvFiles:  []string{envPath},
		LookupEnv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatalf("store.NewWithOptions: %v", err)
	}
	if s.CredentialSource() != "env" {
		t.Fatalf("expected credentialSource=env, got %q", s.CredentialSource())
	}
	raw := s.GetRawConfig()
	if raw.Provider != "deepseek" || raw.Model != "deepseek-v4.1-flash-1214" || raw.BaseURL != "https://gateway.example.invalid" {
		t.Fatalf("unexpected hydrated env config: %+v", raw)
	}
	masked := s.GetConfig()
	if !masked.HasApiKey || masked.ApiKeyMasked != "sk-...ABCD" || strings.Contains(masked.ApiKeyMasked, "dummy-test") {
		t.Fatalf("expected masked env key, got %+v", masked)
	}

	// Alias normalization for spaced / compact DeepSeek V4.1 Flash typos.
	for _, alias := range []string{"deepseek- v4.1flash-1214", "deepseek-v4.1flash-1214", "  DEEPSEEK-V4.1FLASH-1214 "} {
		norm := NormalizeConfig(store.RawByokConfig{Provider: "deepseek", Model: alias, APIKey: "sk-x"})
		if norm.Model != "deepseek-v4.1-flash-1214" {
			t.Fatalf("alias %q normalized to %q", alias, norm.Model)
		}
	}

	// Saving an explicit key in config.json overrides env source.
	if _, err := s.SaveConfig(contracts.ByokConfigInput{
		Provider: "openai",
		Model:    "gpt-4o",
		ApiKey:   "sk-explicit-9999",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if s.CredentialSource() != "config" || s.GetRawConfig().Provider != "openai" {
		t.Fatalf("expected config override, source=%s cfg=%+v", s.CredentialSource(), s.GetRawConfig())
	}
}

func TestReasoningOnlyTestConnectionAndMaxTokens(t *testing.T) {
	var gotMaxTokens float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if mt, ok := body["max_tokens"].(float64); ok {
			gotMaxTokens = mt
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v4.1-flash-1214",
			"choices": []map[string]any{{
				"message": map[string]any{
					"content":           "",
					"reasoning_content": "The user wants me to reply OK.",
				},
			}},
		})
	}))
	defer srv.Close()

	gw := NewGatewayWithClient(srv.Client())
	res := gw.TestConnection(context.Background(), store.RawByokConfig{
		Provider: "deepseek",
		Model:    "deepseek- v4.1flash-1214",
		BaseURL:  srv.URL,
		APIKey:   "sk-test-reason-1234",
	})
	if !res.Ok || res.Model != "deepseek-v4.1-flash-1214" {
		t.Fatalf("expected reasoning-only probe ok, got %+v", res)
	}
	if gotMaxTokens != 256 {
		t.Fatalf("expected TestConnection max_tokens=256, got %v", gotMaxTokens)
	}
}

func TestMatchArchiveAndRuleComplianceSparkline(t *testing.T) {
	s, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.NewWithOptions: %v", err)
	}

	m1 := sampleMatchDetail()
	m1.Summary.MatchId = "HN10_OLD"
	m1.Summary.TimestampMs = 1000
	m2 := sampleMatchDetail()
	m2.Summary.MatchId = "HN10_NEW"
	m2.Summary.TimestampMs = 2000

	if err := s.SaveMatch(m1); err != nil {
		t.Fatalf("SaveMatch m1: %v", err)
	}
	if err := s.SaveMatch(m2); err != nil {
		t.Fatalf("SaveMatch m2: %v", err)
	}
	if err := s.SaveMatch(contracts.MatchDetail{Summary: contracts.MatchSummary{MatchId: "../escape"}}); err == nil {
		t.Fatalf("expected path traversal rejection")
	}
	if s.CountMatches() != 2 {
		t.Fatalf("expected 2 archived matches, got %d", s.CountMatches())
	}
	list, err := s.ListMatches()
	if err != nil || len(list) != 2 || list[0].MatchId != "HN10_NEW" {
		t.Fatalf("expected newest-first match list, got %+v err=%v", list, err)
	}
	loaded, err := s.LoadMatch("HN10_OLD")
	if err != nil || loaded.Summary.MatchId != "HN10_OLD" {
		t.Fatalf("LoadMatch failed: %+v err=%v", loaded.Summary, err)
	}

	// Save 12 audits for rule-grub-recall to verify last-10 window cap.
	for i := 0; i < 12; i++ {
		mid := "HN10_A" + strconv.Itoa(10+i)
		passed := i%2 == 0 // even=true, odd=false; last 10 (i=2..11) has 5 true, 5 false
		if err := s.SaveAuditMarks(mid, []contracts.RuleAuditMark{
			{RuleId: "rule-grub-recall", RuleTitle: "巢虫前强制回城", Passed: passed, TimestampSec: 470, VerdictCn: "test"},
		}); err != nil {
			t.Fatalf("SaveAuditMarks: %v", err)
		}
	}
	var target contracts.TacticalRule
	for _, r := range s.ListRules() {
		if r.Id == "rule-grub-recall" {
			target = r
			break
		}
	}
	if target.RecentTotalCount != 10 || target.RecentPassCount != 5 || len(target.RecentOutcomes) != 10 {
		t.Fatalf("unexpected rule compliance stats: %+v", target)
	}
}

func TestRunChatTurnStreamSSEWithReasoningAndTools(t *testing.T) {
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody map[string]any
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["stream"] != true {
			t.Errorf("expected stream=true in SSE request")
		}
		if reqBody["max_tokens"] != float64(4096) {
			t.Errorf("expected max_tokens=4096, got %v", reqBody["max_tokens"])
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		send := func(line string) {
			_, _ = w.Write([]byte("data: " + line + "\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}

		if atomic.AddInt32(&round, 1) == 1 {
			send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"reasoning_content":"先跳到 07:50 "}}]}`)
			send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"tool_calls":[{"index":0,"id":"tc_1","function":{"name":"seek_replay_director","arguments":"{\"timestampSec\":470,"}}]}}]}`)
			send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"speed\":0.5,\"labelCn\":\"巢虫节点\"}"}}]}}]}`)
			send("[DONE]")
			return
		}
		send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"reasoning_content":"整合结论"}}]}`)
		send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"content":"已在 [07:50] "}}]}`)
		send(`{"model":"deepseek-v4.1-flash-1214","choices":[{"delta":{"content":"完成回放跳转。"}}]}`)
		send("[DONE]")
	}))
	defer srv.Close()

	s, err := store.NewWithOptions(t.TempDir(), store.Options{DisableEnvAutoLoad: true})
	if err != nil {
		t.Fatalf("store.NewWithOptions: %v", err)
	}

	var events []contracts.ChatStreamEvent
	directorCalled := false
	RunChatTurnStream(context.Background(), store.RawByokConfig{
		Provider: "deepseek",
		Model:    "deepseek-v4.1-flash-1214",
		BaseURL:  srv.URL,
		APIKey:   "sk-stream-test-1234",
	}, ToolContext{
		Store:   s,
		Matches: fakeMatchProvider{match: sampleMatchDetail()},
		Director: func(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse {
			directorCalled = true
			return contracts.DirectorResponse{Ok: true, Mode: "sandbox_sim", SeekedToSec: cmd.TimestampSec, Speed: cmd.Speed, MessageCn: "已跳转 07:50"}
		},
		Gateway: NewGatewayWithClient(srv.Client()),
	}, contracts.ChatRequest{
		MatchId:    "HN10_TEST_01",
		CurrentSec: 470,
		Messages:   []contracts.ChatMessage{{Role: "user", Content: "看看 07:50"}},
	}, func(ev contracts.ChatStreamEvent) {
		events = append(events, ev)
	})

	if !directorCalled {
		t.Fatalf("expected director called during streaming tool round")
	}
	var sawThinking, sawToolCall, sawToolResult, sawClientAction, sawDelta, sawDone bool
	var doneReply string
	for _, ev := range events {
		switch ev.Type {
		case "thinking":
			sawThinking = true
		case "tool_call":
			sawToolCall = ev.ToolName == "seek_replay_director"
		case "tool_result":
			sawToolResult = ev.ToolName == "seek_replay_director"
		case "client_action":
			if ev.ClientAction != nil && ev.ClientAction.Type == "SEEK_TIMELINE" && ev.ClientAction.TimestampSec == 470 {
				sawClientAction = true
			}
		case "delta":
			sawDelta = true
		case "done":
			sawDone = true
			doneReply = ev.ReplyMarkdown
		}
	}
	if !sawThinking || !sawToolCall || !sawToolResult || !sawClientAction || !sawDelta || !sawDone {
		t.Fatalf("missing SSE event phases: thinking=%v tc=%v tr=%v ca=%v delta=%v done=%v events=%+v",
			sawThinking, sawToolCall, sawToolResult, sawClientAction, sawDelta, sawDone, events)
	}
	if doneReply != "已在 [07:50] 完成回放跳转。" {
		t.Fatalf("unexpected final streamed reply: %q", doneReply)
	}
}

func TestAnalyzeFrameAndAuditReasoning(t *testing.T) {
	var auditAttempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(raw), "单帧战术解帧师") {
			if body["max_tokens"] != float64(6144) {
				t.Errorf("expected AnalyzeFrame max_tokens=6144, got %v", body["max_tokens"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "deepseek-v4.1-flash-1214",
				"choices": []map[string]any{{
					"message": map[string]any{
						"reasoning_content": "470s 时科加斯手握 1380g 且血量仅 68%。",
						"content":           `{"headlineCn":"揣千金强接巢虫亏节奏","analysisCn":"此时未回城补出双抗且血量偏低，应先撤回泉水再图下半区。","vectors":[{"fromX":4950,"fromY":10350,"toX":400,"toY":400,"kind":"optimal","labelCn":"回城补装"}]}`,
					},
				}},
			})
			return
		}
		if body["max_tokens"] != float64(8192) {
			t.Errorf("expected RunSemanticAudit max_tokens=8192, got %v", body["max_tokens"])
		}
		if atomic.AddInt32(&auditAttempts, 1) == 1 {
			// Simulate truncated/empty JSON squeezed by long reasoning on attempt 1.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "deepseek-v4.1-flash-1214",
				"choices": []map[string]any{{
					"message": map[string]any{
						"reasoning_content": "很长的思考过程导致输出提前截断...",
						"content":           "",
					},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v4.1-flash-1214",
			"choices": []map[string]any{{
				"message": map[string]any{
					"reasoning_content": "对比 470s 与 520s 装备购买时间，确认未提前回城。",
					"content":           `{"marks":[{"ruleId":"rule-grub-recall","ruleTitle":"巢虫前强制回城","passed":false,"timestampSec":470,"verdictCn":"巢虫前未回城揣1380g"}]}`,
				},
			}},
		})
	}))
	defer srv.Close()

	gw := NewGatewayWithClient(srv.Client())
	cfg := store.RawByokConfig{
		Provider: "deepseek",
		Model:    "deepseek-v4.1-flash-1214",
		BaseURL:  srv.URL,
		APIKey:   "sk-frame-test-5678",
	}

	if _, err := gw.AnalyzeFrame(context.Background(), store.RawByokConfig{Provider: "gemini"}, sampleMatchDetail(), contracts.FrameAnalysisRequest{TimestampSec: 470}); !errors.Is(err, ErrBYOKNotConfigured) {
		t.Fatalf("expected ErrBYOKNotConfigured for unconfigured AnalyzeFrame, got %v", err)
	}

	frame, err := gw.AnalyzeFrame(context.Background(), cfg, sampleMatchDetail(), contracts.FrameAnalysisRequest{
		MatchId:      "HN10_TEST_01",
		TimestampSec: 470,
		PivotRank:    2,
	})
	if err != nil {
		t.Fatalf("AnalyzeFrame: %v", err)
	}
	if frame.HeadlineCn != "揣千金强接巢虫亏节奏" || frame.ReasoningCn == "" || len(frame.Vectors) != 1 || frame.Model != "deepseek-v4.1-flash-1214" {
		t.Fatalf("unexpected frame analysis: %+v", frame)
	}

	marks, err := gw.RunSemanticAudit(context.Background(), cfg, sampleMatchDetail(), []contracts.TacticalRule{
		{Id: "rule-grub-recall", Title: "巢虫前强制回城", Content: "巢虫前 45 秒必回城花光金币", Scope: "打野", Enabled: true},
	})
	if err != nil || len(marks) != 1 || marks[0].ReasoningCn == "" {
		t.Fatalf("expected reasoningCn populated on audit mark after retry, got %+v err=%v", marks, err)
	}
	if got := atomic.LoadInt32(&auditAttempts); got != 2 {
		t.Fatalf("expected 1 automatic retry (2 total attempts), got %d", got)
	}
}
