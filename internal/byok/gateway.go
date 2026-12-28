package byok

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"riftsensei/internal/contracts"
	"riftsensei/internal/store"
)

// ErrBYOKNotConfigured indicates that no usable API key/provider is configured.
var ErrBYOKNotConfigured = errors.New("未配置 BYOK 模型密钥，请按 ⌘, 配置 Gemini / Claude / OpenAI / DeepSeek / Ollama")

const (
	defaultHTTPTimeout = 45 * time.Second
	maxErrorBodyBytes  = 240
	anthropicVersion   = "2023-06-01"
)

var toolCallSeq uint64

// ToolDef defines a model-callable function with JSON Schema parameters.
type ToolDef struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall represents a tool invocation emitted by the LLM.
type ToolCall struct {
	ID               string
	Name             string
	Args             map[string]any
	ThoughtSignature string // preserved for Gemini thinking/function-calling models
}

// ToolResult holds the JSON result returned for a prior ToolCall.
type ToolResult struct {
	CallID  string
	Name    string
	Content string
}

// LLMMessage is a provider-agnostic conversation message.
type LLMMessage struct {
	Role        string // "user", "assistant", or "tool"
	Text        string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
}

// LLMRequest is a provider-agnostic chat completion request.
type LLMRequest struct {
	SystemPrompt string
	Messages     []LLMMessage
	Tools        []ToolDef
	Temperature  *float64
	MaxTokens    int
	JSONMode     bool
}

// LLMResponse is a provider-agnostic model output.
type LLMResponse struct {
	Text      string
	Reasoning string
	ToolCalls []ToolCall
	Model     string
}

// Gateway calls Gemini, Anthropic Claude, OpenAI, DeepSeek, or Ollama over stdlib HTTP.
type Gateway struct {
	client *http.Client
}

// NewGateway constructs a BYOK Gateway with sensible timeouts.
func NewGateway() *Gateway {
	return &Gateway{
		client: &http.Client{Timeout: defaultHTTPTimeout},
	}
}

// NewGatewayWithClient constructs a BYOK Gateway using a custom http.Client.
func NewGatewayWithClient(client *http.Client) *Gateway {
	if client == nil {
		return NewGateway()
	}
	return &Gateway{client: client}
}

// NormalizeConfig fills missing defaults for known providers.
func NormalizeConfig(cfg store.RawByokConfig) store.RawByokConfig {
	p := store.NormalizeProvider(cfg.Provider)
	d, ok := store.DefaultsForProvider(p)
	if !ok {
		return store.RawByokConfig{
			Provider: p,
			Model:    strings.TrimSpace(cfg.Model),
			BaseURL:  strings.TrimSpace(cfg.BaseURL),
			APIKey:   strings.TrimSpace(cfg.APIKey),
		}
	}
	out := store.RawByokConfig{
		Provider: p,
		Model:    strings.TrimSpace(cfg.Model),
		BaseURL:  strings.TrimSpace(cfg.BaseURL),
		APIKey:   strings.TrimSpace(cfg.APIKey),
	}
	if out.Model == "" {
		out.Model = d.Model
	}
	out.Model = store.NormalizeModelAlias(out.Provider, out.Model)
	if out.BaseURL == "" {
		out.BaseURL = d.BaseURL
	}
	return out
}

// IsConfigured reports whether cfg is usable (Ollama needs no API key).
func IsConfigured(cfg store.RawByokConfig) bool {
	return store.IsConfigReady(NormalizeConfig(cfg))
}

// TestConnection verifies provider connectivity and latency using a minimal probe prompt.
func TestConnection(ctx context.Context, cfg store.RawByokConfig) contracts.ByokTestResponse {
	return NewGateway().TestConnection(ctx, cfg)
}

// TestConnection verifies provider connectivity and latency using a minimal probe prompt.
func (g *Gateway) TestConnection(ctx context.Context, cfg store.RawByokConfig) contracts.ByokTestResponse {
	norm := NormalizeConfig(cfg)
	if !IsConfigured(norm) {
		return contracts.ByokTestResponse{
			Ok:        false,
			LatencyMs: 0,
			Model:     norm.Model,
			Error:     ErrBYOKNotConfigured.Error(),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	start := time.Now()
	resp, err := g.Generate(probeCtx, norm, LLMRequest{
		Messages:  []LLMMessage{{Role: "user", Text: "Reply with OK only."}},
		MaxTokens: 256,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return contracts.ByokTestResponse{
			Ok:        false,
			LatencyMs: latency,
			Model:     norm.Model,
			Error:     redactSecret(err.Error(), norm.APIKey),
		}
	}
	if strings.TrimSpace(resp.Text) == "" && strings.TrimSpace(resp.Reasoning) == "" {
		return contracts.ByokTestResponse{
			Ok:        false,
			LatencyMs: latency,
			Model:     norm.Model,
			Error:     "模型返回空响应",
		}
	}

	model := resp.Model
	if strings.TrimSpace(model) == "" {
		model = norm.Model
	}
	return contracts.ByokTestResponse{
		Ok:        true,
		LatencyMs: latency,
		Model:     model,
	}
}

// Generate sends a unified LLMRequest to the configured provider.
func (g *Gateway) Generate(ctx context.Context, cfg store.RawByokConfig, req LLMRequest) (LLMResponse, error) {
	norm := NormalizeConfig(cfg)
	if !IsConfigured(norm) {
		return LLMResponse{}, ErrBYOKNotConfigured
	}
	if req.MaxTokens <= 0 {
		req.MaxTokens = 2048
	}

	var (
		resp LLMResponse
		err  error
	)
	switch norm.Provider {
	case "gemini":
		resp, err = g.callGemini(ctx, norm, req)
	case "anthropic":
		resp, err = g.callAnthropic(ctx, norm, req)
	case "openai", "deepseek", "ollama":
		resp, err = g.callOpenAICompat(ctx, norm, req)
	default:
		return LLMResponse{}, fmt.Errorf("不支持的 BYOK 提供商: %s", norm.Provider)
	}
	if err != nil {
		return LLMResponse{}, errors.New(redactSecret(err.Error(), norm.APIKey))
	}
	if strings.TrimSpace(resp.Model) == "" {
		resp.Model = norm.Model
	}
	return resp, nil
}

func (g *Gateway) callGemini(ctx context.Context, cfg store.RawByokConfig, req LLMRequest) (LLMResponse, error) {
	endpoint := geminiEndpoint(cfg.BaseURL, cfg.Model)

	contents := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		switch m.Role {
		case "assistant":
			parts := make([]map[string]any, 0, 1+len(m.ToolCalls))
			if m.Text != "" {
				parts = append(parts, map[string]any{"text": m.Text})
			}
			for _, tc := range m.ToolCalls {
				args := tc.Args
				if args == nil {
					args = map[string]any{}
				}
				part := map[string]any{
					"functionCall": map[string]any{
						"name": tc.Name,
						"args": args,
					},
				}
				if tc.ThoughtSignature != "" {
					part["thoughtSignature"] = tc.ThoughtSignature
				}
				parts = append(parts, part)
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{
					"role":  "model",
					"parts": parts,
				})
			}
		case "tool":
			parts := make([]map[string]any, 0, len(m.ToolResults))
			for _, tr := range m.ToolResults {
				respObj := parseJSONObjectOrWrap(tr.Content)
				parts = append(parts, map[string]any{
					"functionResponse": map[string]any{
						"name":     tr.Name,
						"response": respObj,
					},
				})
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{
					"role":  "user",
					"parts": parts,
				})
			}
		default: // "user"
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": []map[string]any{{"text": m.Text}},
			})
		}
	}

	body := map[string]any{
		"contents": contents,
	}
	if strings.TrimSpace(req.SystemPrompt) != "" {
		body["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": req.SystemPrompt}},
		}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  toGeminiSchema(t.Parameters),
			})
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	genCfg := map[string]any{
		"maxOutputTokens": req.MaxTokens,
	}
	if req.Temperature != nil {
		genCfg["temperature"] = *req.Temperature
	}
	if req.JSONMode && len(req.Tools) == 0 {
		genCfg["responseMimeType"] = "application/json"
	}
	body["generationConfig"] = genCfg

	headers := map[string]string{
		"x-goog-api-key": cfg.APIKey,
	}
	raw, err := g.postJSON(ctx, endpoint, headers, body)
	if err != nil {
		return LLMResponse{}, err
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text             string `json:"text"`
					Thought          bool   `json:"thought"`
					ThoughtSignature string `json:"thoughtSignature"`
					FunctionCall     *struct {
						Name string         `json:"name"`
						Args map[string]any `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		ModelVersion string `json:"modelVersion"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return LLMResponse{}, fmt.Errorf("解析 Gemini 响应失败: %w", err)
	}

	var textParts []string
	var reasonParts []string
	var calls []ToolCall
	if len(parsed.Candidates) > 0 {
		for _, p := range parsed.Candidates[0].Content.Parts {
			if p.Text != "" {
				if p.Thought {
					reasonParts = append(reasonParts, p.Text)
				} else {
					textParts = append(textParts, p.Text)
				}
			}
			if p.FunctionCall != nil && p.FunctionCall.Name != "" {
				args := p.FunctionCall.Args
				if args == nil {
					args = map[string]any{}
				}
				calls = append(calls, ToolCall{
					ID:               nextCallID("gem"),
					Name:             p.FunctionCall.Name,
					Args:             args,
					ThoughtSignature: p.ThoughtSignature,
				})
			}
		}
	}

	return LLMResponse{
		Text:      strings.Join(textParts, ""),
		Reasoning: strings.Join(reasonParts, ""),
		ToolCalls: calls,
		Model:     parsed.ModelVersion,
	}, nil
}

func (g *Gateway) callAnthropic(ctx context.Context, cfg store.RawByokConfig, req LLMRequest) (LLMResponse, error) {
	endpoint := anthropicEndpoint(cfg.BaseURL)

	messages := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		switch m.Role {
		case "assistant":
			blocks := make([]map[string]any, 0, 1+len(m.ToolCalls))
			if m.Text != "" {
				blocks = append(blocks, map[string]any{
					"type": "text",
					"text": m.Text,
				})
			}
			for _, tc := range m.ToolCalls {
				input := tc.Args
				if input == nil {
					input = map[string]any{}
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": input,
				})
			}
			if len(blocks) > 0 {
				messages = append(messages, map[string]any{
					"role":    "assistant",
					"content": blocks,
				})
			}
		case "tool":
			blocks := make([]map[string]any, 0, len(m.ToolResults))
			for _, tr := range m.ToolResults {
				blocks = append(blocks, map[string]any{
					"type":        "tool_result",
					"tool_use_id": tr.CallID,
					"content":     tr.Content,
				})
			}
			if len(blocks) > 0 {
				messages = append(messages, map[string]any{
					"role":    "user",
					"content": blocks,
				})
			}
		default: // "user"
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": m.Text,
			})
		}
	}

	body := map[string]any{
		"model":      cfg.Model,
		"max_tokens": req.MaxTokens,
		"messages":   messages,
	}
	if strings.TrimSpace(req.SystemPrompt) != "" {
		body["system"] = req.SystemPrompt
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": schema,
			})
		}
		body["tools"] = tools
	}

	headers := map[string]string{
		"x-api-key":         cfg.APIKey,
		"anthropic-version": anthropicVersion,
	}
	raw, err := g.postJSON(ctx, endpoint, headers, body)
	if err != nil {
		return LLMResponse{}, err
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type     string         `json:"type"`
			Text     string         `json:"text"`
			Thinking string         `json:"thinking"`
			ID       string         `json:"id"`
			Name     string         `json:"name"`
			Input    map[string]any `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return LLMResponse{}, fmt.Errorf("解析 Claude 响应失败: %w", err)
	}

	var textParts []string
	var reasonParts []string
	var calls []ToolCall
	for _, block := range parsed.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				textParts = append(textParts, block.Text)
			}
		case "thinking":
			if block.Thinking != "" {
				reasonParts = append(reasonParts, block.Thinking)
			}
		case "tool_use":
			id := block.ID
			if id == "" {
				id = nextCallID("ant")
			}
			input := block.Input
			if input == nil {
				input = map[string]any{}
			}
			calls = append(calls, ToolCall{
				ID:   id,
				Name: block.Name,
				Args: input,
			})
		}
	}

	return LLMResponse{
		Text:      strings.Join(textParts, ""),
		Reasoning: strings.Join(reasonParts, ""),
		ToolCalls: calls,
		Model:     parsed.Model,
	}, nil
}

func buildOpenAICompatBody(cfg store.RawByokConfig, req LLMRequest, stream bool) map[string]any {
	messages := make([]map[string]any, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		messages = append(messages, map[string]any{
			"role":    "system",
			"content": req.SystemPrompt,
		})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case "assistant":
			msg := map[string]any{
				"role": "assistant",
			}
			if m.Text != "" {
				msg["content"] = m.Text
			} else if len(m.ToolCalls) > 0 {
				msg["content"] = nil
			} else {
				msg["content"] = ""
			}
			if len(m.ToolCalls) > 0 {
				tcs := make([]map[string]any, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					argsJSON, _ := json.Marshal(tc.Args)
					if len(argsJSON) == 0 || string(argsJSON) == "null" {
						argsJSON = []byte("{}")
					}
					tcs = append(tcs, map[string]any{
						"id":   tc.ID,
						"type": "function",
						"function": map[string]any{
							"name":      tc.Name,
							"arguments": string(argsJSON),
						},
					})
				}
				msg["tool_calls"] = tcs
			}
			messages = append(messages, msg)
		case "tool":
			for _, tr := range m.ToolResults {
				messages = append(messages, map[string]any{
					"role":         "tool",
					"tool_call_id": tr.CallID,
					"content":      tr.Content,
				})
			}
		default: // "user"
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": m.Text,
			})
		}
	}

	body := map[string]any{
		"model":      cfg.Model,
		"messages":   messages,
		"max_tokens": req.MaxTokens,
	}
	if stream {
		body["stream"] = true
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			params := t.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  params,
				},
			})
		}
		body["tools"] = tools
	} else if req.JSONMode && (cfg.Provider == "openai" || cfg.Provider == "deepseek") {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	return body
}

func (g *Gateway) callOpenAICompat(ctx context.Context, cfg store.RawByokConfig, req LLMRequest) (LLMResponse, error) {
	endpoint := openaiEndpoint(cfg.BaseURL)
	body := buildOpenAICompatBody(cfg, req, false)

	headers := map[string]string{}
	if cfg.APIKey != "" {
		headers["Authorization"] = "Bearer " + cfg.APIKey
	}
	raw, err := g.postJSON(ctx, endpoint, headers, body)
	if err != nil {
		return LLMResponse{}, err
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          any    `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return LLMResponse{}, fmt.Errorf("解析模型响应失败: %w", err)
	}

	var text, reasoning string
	var calls []ToolCall
	if len(parsed.Choices) > 0 {
		msg := parsed.Choices[0].Message
		text = flattenContent(msg.Content)
		reasoning = msg.ReasoningContent
		if reasoning == "" {
			reasoning = msg.Reasoning
		}
		for _, tc := range msg.ToolCalls {
			if tc.Function.Name == "" {
				continue
			}
			id := tc.ID
			if id == "" {
				id = nextCallID("oai")
			}
			args := map[string]any{}
			if strings.TrimSpace(tc.Function.Arguments) != "" {
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
					args = map[string]any{}
				}
			}
			calls = append(calls, ToolCall{
				ID:   id,
				Name: tc.Function.Name,
				Args: args,
			})
		}
	}

	return LLMResponse{
		Text:      text,
		Reasoning: reasoning,
		ToolCalls: calls,
		Model:     parsed.Model,
	}, nil
}

func (g *Gateway) postJSON(ctx context.Context, endpoint string, headers map[string]string, payload any) ([]byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("编码请求失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractAPIError(body)
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return body, nil
}

func geminiEndpoint(baseURL, model string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	b = strings.TrimSuffix(b, "/v1beta")
	m := strings.TrimPrefix(strings.TrimSpace(model), "models/")
	return b + "/v1beta/models/" + m + ":generateContent"
}

func anthropicEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	b = strings.TrimSuffix(b, "/v1")
	return b + "/v1/messages"
}

func openaiEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch {
	case strings.HasSuffix(b, "/chat/completions"):
		return b
	case strings.HasSuffix(b, "/v1"):
		return b + "/chat/completions"
	default:
		return b + "/v1/chat/completions"
	}
}

func toGeminiSchema(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{"type": "OBJECT", "properties": map[string]any{}}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch k {
		case "type":
			if s, ok := v.(string); ok {
				out[k] = strings.ToUpper(s)
			} else {
				out[k] = v
			}
		case "properties":
			if props, ok := v.(map[string]any); ok {
				converted := make(map[string]any, len(props))
				for pk, pv := range props {
					if pm, ok := pv.(map[string]any); ok {
						converted[pk] = toGeminiSchema(pm)
					} else {
						converted[pk] = pv
					}
				}
				out[k] = converted
			} else {
				out[k] = v
			}
		case "items":
			if im, ok := v.(map[string]any); ok {
				out[k] = toGeminiSchema(im)
			} else {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}

func parseJSONObjectOrWrap(s string) map[string]any {
	var obj map[string]any
	if err := json.Unmarshal([]byte(s), &obj); err == nil && obj != nil {
		return obj
	}
	var anyVal any
	if err := json.Unmarshal([]byte(s), &anyVal); err == nil {
		return map[string]any{"result": anyVal}
	}
	return map[string]any{"result": s}
}

func flattenContent(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var sb strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					sb.WriteString(t)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

func extractAPIError(body []byte) string {
	var env struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && env.Error != nil {
		switch e := env.Error.(type) {
		case string:
			return truncateText(strings.TrimSpace(e), maxErrorBodyBytes)
		case map[string]any:
			if msg, ok := e["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return truncateText(strings.TrimSpace(msg), maxErrorBodyBytes)
			}
		}
	}
	return truncateText(strings.TrimSpace(string(body)), maxErrorBodyBytes)
}

func redactSecret(msg, secret string) string {
	if s := strings.TrimSpace(secret); len(s) >= 6 {
		msg = strings.ReplaceAll(msg, s, "***")
	}
	return msg
}

func truncateText(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	r := []rune(s)
	out := make([]rune, 0, len(r))
	total := 0
	for _, ru := range r {
		n := len(string(ru))
		if total+n > maxBytes {
			break
		}
		out = append(out, ru)
		total += n
	}
	return string(out) + "..."
}

func nextCallID(prefix string) string {
	seq := atomic.AddUint64(&toolCallSeq, 1)
	return prefix + "-" + strconv.FormatUint(seq, 10)
}
