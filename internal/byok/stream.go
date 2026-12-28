package byok

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"riftsensei/internal/contracts"
	"riftsensei/internal/store"
)

// RunChatTurnStream executes the multi-turn BYOK tool-calling loop with real SSE streaming
// on OpenAI/DeepSeek/Ollama (and chunked fallback on Gemini/Anthropic).
func RunChatTurnStream(ctx context.Context, cfg store.RawByokConfig, tc ToolContext, req contracts.ChatRequest, emit func(contracts.ChatStreamEvent)) {
	if emit == nil {
		emit = func(contracts.ChatStreamEvent) {}
	}
	norm := NormalizeConfig(cfg)
	out := contracts.ChatTurnResponse{
		ToolCallsExecuted: []string{},
		ClientActions:     []contracts.ClientAction{},
	}

	if !IsConfigured(norm) {
		res := handleUnconfiguredChat(ctx, tc, req, out)
		for _, act := range res.ClientActions {
			a := act
			emit(contracts.ChatStreamEvent{Type: "client_action", ClientAction: &a})
		}
		emitChunkedDeltas(res.ReplyMarkdown, emit)
		emit(contracts.ChatStreamEvent{
			Type:              "done",
			ReplyMarkdown:     res.ReplyMarkdown,
			ToolCallsExecuted: res.ToolCallsExecuted,
			DirectorResult:    res.DirectorResult,
		})
		return
	}

	gw := tc.Gateway
	if gw == nil {
		gw = NewGateway()
	}

	sysPrompt := buildChatSystemPrompt(tc, req)
	msgs := make([]LLMMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, LLMMessage{
			Role: role,
			Text: m.Content,
		})
	}
	if len(msgs) == 0 {
		msg := "请输入要分析的战术问题，例如：`分析本局最大败因` 或 `07:50 我该不该接巢虫`。"
		emit(contracts.ChatStreamEvent{Type: "delta", Text: msg})
		emit(contracts.ChatStreamEvent{Type: "done", ReplyMarkdown: msg, ToolCallsExecuted: []string{}})
		return
	}

	isOpenAICompat := norm.Provider == "openai" || norm.Provider == "deepseek" || norm.Provider == "ollama"
	temp := 0.25
	var finalText strings.Builder

	for round := 0; round < maxToolRounds; round++ {
		if ctx.Err() != nil {
			emit(contracts.ChatStreamEvent{Type: "error", Text: "对话已取消"})
			return
		}

		llmReq := LLMRequest{
			SystemPrompt: sysPrompt,
			Messages:     msgs,
			Tools:        chatTools,
			Temperature:  &temp,
			MaxTokens:    4096,
		}

		var (
			resp LLMResponse
			err  error
		)
		roundStreamedText := false
		if isOpenAICompat {
			resp, err = gw.callOpenAICompatStream(ctx, norm, llmReq, func(kind, text string) {
				if kind == "thinking" {
					emit(contracts.ChatStreamEvent{Type: "thinking", Text: text})
				} else if kind == "delta" {
					roundStreamedText = true
					emit(contracts.ChatStreamEvent{Type: "delta", Text: text})
				}
			})
		} else {
			resp, err = gw.Generate(ctx, norm, llmReq)
			if err == nil && resp.Reasoning != "" {
				emit(contracts.ChatStreamEvent{Type: "thinking", Text: resp.Reasoning})
			}
		}
		if err != nil {
			errMsg := fmt.Sprintf("模型调用失败：%s。请按 `⌘,` 检查模型密钥、Base URL 或网络连通性。", redactSecret(err.Error(), norm.APIKey))
			emit(contracts.ChatStreamEvent{Type: "error", Text: errMsg, ReplyMarkdown: errMsg})
			return
		}

		if len(resp.ToolCalls) == 0 {
			text := strings.TrimSpace(resp.Text)
			if text == "" {
				text = "已完成处理。"
				emit(contracts.ChatStreamEvent{Type: "delta", Text: text})
			} else if !roundStreamedText {
				emitChunkedDeltas(text, emit)
			}
			finalText.WriteString(text)
			emit(contracts.ChatStreamEvent{
				Type:              "done",
				ReplyMarkdown:     finalText.String(),
				ToolCallsExecuted: out.ToolCallsExecuted,
				DirectorResult:    out.DirectorResult,
			})
			return
		}

		msgs = append(msgs, LLMMessage{
			Role:      "assistant",
			Text:      resp.Text,
			ToolCalls: resp.ToolCalls,
		})

		results := make([]ToolResult, 0, len(resp.ToolCalls))
		for _, call := range resp.ToolCalls {
			emit(contracts.ChatStreamEvent{Type: "tool_call", ToolName: call.Name})
			prevActionLen := len(out.ClientActions)
			resStr := executeTool(ctx, tc, req, call, &out)
			out.ToolCallsExecuted = append(out.ToolCallsExecuted, call.Name)
			emit(contracts.ChatStreamEvent{
				Type:     "tool_result",
				ToolName: call.Name,
				Text:     summarizeToolResult(call.Name, resStr),
			})
			for _, act := range out.ClientActions[prevActionLen:] {
				a := act
				emit(contracts.ChatStreamEvent{Type: "client_action", ClientAction: &a})
			}
			results = append(results, ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				Content: resStr,
			})
		}
		msgs = append(msgs, LLMMessage{
			Role:        "tool",
			ToolResults: results,
		})
	}

	// Final synthesis turn without tools after hitting maxToolRounds.
	synthReq := LLMRequest{
		SystemPrompt: sysPrompt + "\n\n已达到工具调用上限，请直接基于已有工具结果给出简洁结论，引用时间戳用 [mm:ss]。",
		Messages:     msgs,
		Temperature:  &temp,
		MaxTokens:    4096,
	}
	var (
		finalResp         LLMResponse
		err               error
		roundStreamedText bool
	)
	if isOpenAICompat {
		finalResp, err = gw.callOpenAICompatStream(ctx, norm, synthReq, func(kind, text string) {
			if kind == "thinking" {
				emit(contracts.ChatStreamEvent{Type: "thinking", Text: text})
			} else if kind == "delta" {
				roundStreamedText = true
				emit(contracts.ChatStreamEvent{Type: "delta", Text: text})
			}
		})
	} else {
		finalResp, err = gw.Generate(ctx, norm, synthReq)
		if err == nil && finalResp.Reasoning != "" {
			emit(contracts.ChatStreamEvent{Type: "thinking", Text: finalResp.Reasoning})
		}
	}

	reply := strings.TrimSpace(finalResp.Text)
	if err != nil || reply == "" {
		reply = fmt.Sprintf("已执行工具：%s。", strings.Join(out.ToolCallsExecuted, "、"))
		emit(contracts.ChatStreamEvent{Type: "delta", Text: reply})
	} else if !roundStreamedText {
		emitChunkedDeltas(reply, emit)
	}
	emit(contracts.ChatStreamEvent{
		Type:              "done",
		ReplyMarkdown:     reply,
		ToolCallsExecuted: out.ToolCallsExecuted,
		DirectorResult:    out.DirectorResult,
	})
}

type partialToolCall struct {
	id   string
	name string
	args strings.Builder
}

func (g *Gateway) callOpenAICompatStream(ctx context.Context, cfg store.RawByokConfig, req LLMRequest, onChunk func(kind, text string)) (LLMResponse, error) {
	endpoint := openaiEndpoint(cfg.BaseURL)
	body := buildOpenAICompatBody(cfg, req, true)

	payload, err := json.Marshal(body)
	if err != nil {
		return LLMResponse{}, fmt.Errorf("编码请求失败: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return LLMResponse{}, fmt.Errorf("构造请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	// Copy transport from configured client without a rigid short total timeout for long SSE streams.
	streamClient := &http.Client{
		Transport: g.client.Transport,
	}
	resp, err := streamClient.Do(httpReq)
	if err != nil {
		return LLMResponse{}, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		msg := extractAPIError(errBody)
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return LLMResponse{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}

	var (
		textBuf   strings.Builder
		reasonBuf strings.Builder
		model     string
		partials  = make(map[int]*partialToolCall)
	)

	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	for {
		line, rErr := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if data == "[DONE]" {
					break
				}
				if data != "" {
					if pErr := parseSSEChunk(data, &model, &textBuf, &reasonBuf, partials, onChunk); pErr != nil {
						return LLMResponse{}, pErr
					}
				}
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			return LLMResponse{}, fmt.Errorf("读取流式响应失败: %w", rErr)
		}
	}

	indices := make([]int, 0, len(partials))
	for idx := range partials {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	calls := make([]ToolCall, 0, len(indices))
	for _, idx := range indices {
		pt := partials[idx]
		if pt.name == "" {
			continue
		}
		id := pt.id
		if id == "" {
			id = nextCallID("oai")
		}
		args := map[string]any{}
		if rawArgs := strings.TrimSpace(pt.args.String()); rawArgs != "" {
			if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
				args = map[string]any{}
			}
		}
		calls = append(calls, ToolCall{
			ID:   id,
			Name: pt.name,
			Args: args,
		})
	}

	if strings.TrimSpace(model) == "" {
		model = cfg.Model
	}
	return LLMResponse{
		Text:      textBuf.String(),
		Reasoning: reasonBuf.String(),
		ToolCalls: calls,
		Model:     model,
	}, nil
}

func parseSSEChunk(data string, model *string, textBuf, reasonBuf *strings.Builder, partials map[int]*partialToolCall, onChunk func(kind, text string)) error {
	var chunk struct {
		Model   string `json:"model"`
		Error   any    `json:"error"`
		Choices []struct {
			Delta struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					Index    int    `json:"index"`
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		// Ignore malformed heartbeat/comment lines instead of aborting valid SSE streams.
		return nil
	}
	if chunk.Error != nil {
		return fmt.Errorf("%s", extractAPIError([]byte(data)))
	}
	if chunk.Model != "" {
		*model = chunk.Model
	}
	if len(chunk.Choices) == 0 {
		return nil
	}
	d := chunk.Choices[0].Delta
	reasoning := d.ReasoningContent
	if reasoning == "" {
		reasoning = d.Reasoning
	}
	if reasoning != "" {
		reasonBuf.WriteString(reasoning)
		if onChunk != nil {
			onChunk("thinking", reasoning)
		}
	}
	if d.Content != "" {
		textBuf.WriteString(d.Content)
		if onChunk != nil {
			onChunk("delta", d.Content)
		}
	}
	for _, tc := range d.ToolCalls {
		pt, ok := partials[tc.Index]
		if !ok {
			pt = &partialToolCall{}
			partials[tc.Index] = pt
		}
		if tc.ID != "" {
			pt.id = tc.ID
		}
		if tc.Function.Name != "" {
			pt.name += tc.Function.Name
		}
		if tc.Function.Arguments != "" {
			pt.args.WriteString(tc.Function.Arguments)
		}
	}
	return nil
}

func emitChunkedDeltas(text string, emit func(contracts.ChatStreamEvent)) {
	runes := []rune(text)
	const step = 18
	for i := 0; i < len(runes); i += step {
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		emit(contracts.ChatStreamEvent{
			Type: "delta",
			Text: string(runes[i:end]),
		})
	}
}

func summarizeToolResult(toolName, rawJSON string) string {
	switch toolName {
	case "inspect_timeline_window":
		return "已提取窗口站位、未花金币与事件"
	case "seek_replay_director":
		var res contracts.DirectorResponse
		if json.Unmarshal([]byte(rawJSON), &res) == nil && res.MessageCn != "" {
			return res.MessageCn
		}
		return "已触发导播跳转"
	case "list_tactical_rules":
		return "已读取私人信条列表"
	case "save_tactical_rule":
		return "已保存新战术信条"
	case "get_pool_summary":
		return "已汇总英雄池胜率与场次"
	default:
		return truncateRunes(strings.TrimSpace(rawJSON), 48)
	}
}
