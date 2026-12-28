package byok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"riftsensei/internal/contracts"
	"riftsensei/internal/store"
)

const maxToolRounds = 4

// DirectorFunc executes a replay seek/camera command (live 3D Replay API or sandbox simulator).
type DirectorFunc func(ctx context.Context, cmd contracts.DirectorCommand) contracts.DirectorResponse

// MatchProvider gives BYOK tools read access to loaded matches.
type MatchProvider interface {
	GetMatch(matchId string) (contracts.MatchDetail, bool)
	ListMatchSummaries() []contracts.MatchSummary
}

// ToolContext bundles runtime dependencies for a tool-calling chat turn.
type ToolContext struct {
	Store    *store.Store
	Matches  MatchProvider
	Director DirectorFunc
	Gateway  *Gateway
}

var timestampRe = regexp.MustCompile(`(?:\[|\b)(\d{1,2}):([0-5]\d)(?:\]|\b)`)

var chatTools = []ToolDef{
	{
		Name:        "inspect_timeline_window",
		Description: "检查指定对局时间窗口内的压缩站位、未花金币、经济差、关键事件与拐点。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"matchId": map[string]any{
					"type":        "string",
					"description": "对局 ID，留空则使用当前打开的对局",
				},
				"startSec": map[string]any{
					"type":        "number",
					"description": "窗口起始秒数",
				},
				"endSec": map[string]any{
					"type":        "number",
					"description": "窗口结束秒数",
				},
			},
			"required": []string{"startSec", "endSec"},
		},
	},
	{
		Name:        "seek_replay_director",
		Description: "驱动画布与官方 3D 回放导播跳转到指定时间戳与倍速。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"matchId": map[string]any{
					"type":        "string",
					"description": "对局 ID，留空则使用当前打开的对局",
				},
				"timestampSec": map[string]any{
					"type":        "number",
					"description": "目标时间戳（秒）",
				},
				"speed": map[string]any{
					"type":        "number",
					"description": "回放倍速，推荐 0.5 或 1.0",
				},
				"labelCn": map[string]any{
					"type":        "string",
					"description": "简短中文跳转说明（<= 16 字）",
				},
			},
			"required": []string{"timestampSec"},
		},
	},
	{
		Name:        "list_tactical_rules",
		Description: "读取用户当前保存的全部私人自然语言战术信条。",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Name:        "save_tactical_rule",
		Description: "将提炼出的战术结论持久化保存为用户的新私人信条。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": map[string]any{
					"type":        "string",
					"description": "简短标题（<= 12 字）",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "一句可直接执行的自然语言信条",
				},
				"scope": map[string]any{
					"type":        "string",
					"description": "适用范围，如 全局 / 打野 / 科加斯",
				},
			},
			"required": []string{"title", "content"},
		},
	},
	{
		Name:        "get_pool_summary",
		Description: "统计当前已加载对局的胜负场次、胜率与常用英雄表现。",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Name:        "draw_tactical_vectors",
		Description: "在 2D 召唤师峡谷舞台上直接绘制 1 到 3 条战术走位矢量箭头（0..15000 坐标，optimal 为翠绿建议线，actual 为绯红实际错误线）。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"captionCn": map[string]any{
					"type":        "string",
					"description": "舞台顶部简短战术标题（<= 20 字）",
				},
				"vectors": map[string]any{
					"type":        "array",
					"description": "1 到 3 条矢量箭头",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"fromX":   map[string]any{"type": "number"},
							"fromY":   map[string]any{"type": "number"},
							"toX":     map[string]any{"type": "number"},
							"toY":     map[string]any{"type": "number"},
							"kind":    map[string]any{"type": "string", "description": "optimal 或 actual"},
							"labelCn": map[string]any{"type": "string", "description": "<= 10 字标签"},
						},
						"required": []string{"fromX", "fromY", "toX", "toY", "kind"},
					},
				},
			},
			"required": []string{"vectors"},
		},
	},
}

// RunChatTurn runs the unified multi-turn BYOK tool-calling loop (max 4 tool rounds).
// When BYOK is unconfigured, it still executes direct timestamp jump requests and prompts ⌘,.
func RunChatTurn(ctx context.Context, tc ToolContext, cfg store.RawByokConfig, req contracts.ChatRequest) contracts.ChatTurnResponse {
	norm := NormalizeConfig(cfg)
	out := contracts.ChatTurnResponse{
		ToolCallsExecuted: []string{},
		ClientActions:     []contracts.ClientAction{},
	}

	if !IsConfigured(norm) {
		return handleUnconfiguredChat(ctx, tc, req, out)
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
		out.ReplyMarkdown = "请输入要分析的战术问题，例如：`分析本局最大败因` 或 `07:50 我该不该接巢虫`。"
		return out
	}

	temp := 0.25
	for round := 0; round < maxToolRounds; round++ {
		resp, err := gw.Generate(ctx, norm, LLMRequest{
			SystemPrompt: sysPrompt,
			Messages:     msgs,
			Tools:        chatTools,
			Temperature:  &temp,
			MaxTokens:    4096,
		})
		if err != nil {
			out.ReplyMarkdown = fmt.Sprintf("模型调用失败：%s。请按 `⌘,` 检查模型密钥、Base URL 或网络连通性。", err.Error())
			return out
		}

		if len(resp.ToolCalls) == 0 {
			out.ReplyMarkdown = strings.TrimSpace(resp.Text)
			if out.ReplyMarkdown == "" {
				out.ReplyMarkdown = "已完成处理。"
			}
			return out
		}

		msgs = append(msgs, LLMMessage{
			Role:      "assistant",
			Text:      resp.Text,
			ToolCalls: resp.ToolCalls,
		})

		results := make([]ToolResult, 0, len(resp.ToolCalls))
		for _, call := range resp.ToolCalls {
			resStr := executeTool(ctx, tc, req, call, &out)
			out.ToolCallsExecuted = append(out.ToolCallsExecuted, call.Name)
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
	finalResp, err := gw.Generate(ctx, norm, LLMRequest{
		SystemPrompt: sysPrompt + "\n\n已达到工具调用上限，请直接基于已有工具结果给出简洁结论，引用时间戳用 [mm:ss]。",
		Messages:     msgs,
		Temperature:  &temp,
		MaxTokens:    4096,
	})
	if err != nil || strings.TrimSpace(finalResp.Text) == "" {
		out.ReplyMarkdown = fmt.Sprintf("已执行工具：%s。", strings.Join(out.ToolCallsExecuted, "、"))
		return out
	}
	out.ReplyMarkdown = strings.TrimSpace(finalResp.Text)
	return out
}

// DistillRulesFromText distills 1-5 crisp natural-language tactical rules from raw subtitles/notes.
func DistillRulesFromText(ctx context.Context, cfg store.RawByokConfig, rawText, scope string) ([]contracts.TacticalRule, error) {
	return NewGateway().DistillRulesFromText(ctx, cfg, rawText, scope)
}

// DistillRulesFromText distills 1-5 crisp natural-language tactical rules from raw subtitles/notes.
func (g *Gateway) DistillRulesFromText(ctx context.Context, cfg store.RawByokConfig, rawText, scope string) ([]contracts.TacticalRule, error) {
	norm := NormalizeConfig(cfg)
	if !IsConfigured(norm) {
		return nil, ErrBYOKNotConfigured
	}
	text := strings.TrimSpace(rawText)
	if text == "" {
		return nil, errors.New("请先粘贴字幕或复盘笔记")
	}
	if len(text) > 12000 {
		text = truncateText(text, 12000)
	}
	defaultScope := strings.TrimSpace(scope)
	if defaultScope == "" {
		defaultScope = "全局"
	}

	sysPrompt := "你是英雄联盟 S16 战术规则提纯器。从用户粘贴的 B 站字幕或笔记中提炼 1 到 5 条可直接用于复盘审计的简短中文信条。\n" +
		"要求：\n" +
		"1. 严格只返回 JSON 对象：{\"rules\":[{\"title\":\"<=12字标题\",\"content\":\"<=32字可执行信条\",\"scope\":\"全局|打野|具体英雄名\"}]}\n" +
		"2. 禁止空话套话、禁止 emoji、禁止输出 JSON 以外的文字。\n" +
		"3. 默认 scope 为 \"" + defaultScope + "\"。"

	temp := 0.2
	resp, err := g.Generate(ctx, norm, LLMRequest{
		SystemPrompt: sysPrompt,
		Messages: []LLMMessage{{
			Role: "user",
			Text: "请提纯以下文本中的核心战术信条：\n\n" + text,
		}},
		Temperature: &temp,
		MaxTokens:   4096,
		JSONMode:    true,
	})
	if err != nil {
		return nil, err
	}

	return parseDistilledRules(resp.Text, defaultScope)
}

func parseDistilledRules(raw, defaultScope string) ([]contracts.TacticalRule, error) {
	payload := extractJSONPayload(raw)
	if payload == "" {
		return nil, errors.New("模型未返回有效 JSON 信条列表")
	}

	type rawRule struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Scope   string `json:"scope"`
	}

	var items []rawRule
	var wrapped struct {
		Rules []rawRule `json:"rules"`
	}
	if err := json.Unmarshal([]byte(payload), &wrapped); err == nil && len(wrapped.Rules) > 0 {
		items = wrapped.Rules
	} else if err := json.Unmarshal([]byte(payload), &items); err != nil {
		return nil, fmt.Errorf("解析提纯信条 JSON 失败: %w", err)
	}

	if len(items) == 0 {
		return nil, errors.New("未从文本中提炼出可用信条")
	}
	if len(items) > 5 {
		items = items[:5]
	}

	ts := time.Now().UTC().Format(time.RFC3339)
	out := make([]contracts.TacticalRule, 0, len(items))
	for i, it := range items {
		title := strings.TrimSpace(it.Title)
		content := strings.TrimSpace(it.Content)
		if title == "" && content == "" {
			continue
		}
		if title == "" {
			title = truncateRunes(content, 12)
		}
		if content == "" {
			content = title
		}
		sc := strings.TrimSpace(it.Scope)
		if sc == "" {
			sc = defaultScope
		}
		out = append(out, contracts.TacticalRule{
			Id:        fmt.Sprintf("rule-distill-%s-%d", strconv.FormatInt(time.Now().UnixMilli(), 36), i+1),
			Title:     truncateRunes(title, 18),
			Content:   truncateRunes(content, 60),
			Scope:     sc,
			Enabled:   true,
			CreatedAt: ts,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("未从文本中提炼出可用信条")
	}
	return out, nil
}

func handleUnconfiguredChat(ctx context.Context, tc ToolContext, req contracts.ChatRequest, out contracts.ChatTurnResponse) contracts.ChatTurnResponse {
	lastText := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if strings.ToLower(req.Messages[i].Role) == "user" {
			lastText = strings.TrimSpace(req.Messages[i].Content)
			break
		}
	}

	if sec, ok := parseDirectTimestamp(lastText); ok && tc.Director != nil {
		res := invokeDirector(ctx, tc, req.MatchId, sec, 0.5)
		out.DirectorResult = &res
		out.ToolCallsExecuted = append(out.ToolCallsExecuted, "seek_replay_director")
		out.ClientActions = append(out.ClientActions, contracts.ClientAction{
			Type:         "SEEK_TIMELINE",
			TimestampSec: res.SeekedToSec,
			Speed:        res.Speed,
			CaptionCn:    fmt.Sprintf("跳转 %s", formatClock(res.SeekedToSec)),
		})
		out.ReplyMarkdown = fmt.Sprintf(
			"已为你直接跳转至 **[%s]**（%s）。\n\n如需完整 AI 战术拷问、规则保存与语义审片，请按 `⌘,` 配置你的 BYOK 模型密钥（支持 **Gemini / Claude / OpenAI / DeepSeek / Ollama**）。",
			formatClock(res.SeekedToSec),
			res.MessageCn,
		)
		return out
	}

	out.ReplyMarkdown = "尚未配置 BYOK 模型密钥。请按 `⌘,` 添加你的 API Key（支持 **Gemini / Claude / OpenAI / DeepSeek**，或本机 **Ollama** 免密钥直连）。\n\n未配置前仍可直接输入时间戳跳转回放，例如：`[28:40]`。"
	return out
}

func parseDirectTimestamp(text string) (float64, bool) {
	if text == "" {
		return 0, false
	}
	m := timestampRe.FindStringSubmatch(text)
	if len(m) != 3 {
		return 0, false
	}
	min, err1 := strconv.Atoi(m[1])
	sec, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || min > 90 || sec >= 60 {
		return 0, false
	}
	return float64(min*60 + sec), true
}

func buildChatSystemPrompt(tc ToolContext, req contracts.ChatRequest) string {
	var sb strings.Builder
	sb.WriteString("你是 RiftSensei 的私人英雄联盟 S16 战术复盘大脑。回答必须克制、精准、直接、中文优先，零客套废话、零 emoji。\n")
	sb.WriteString("引用关键时间点时一律使用 `[mm:ss]` 格式（前端会自动转为可点击导播按钮）。\n")
	sb.WriteString("如需核查站位、未花金币、经济差或事件，必须先调用 `inspect_timeline_window`；需要带用户看某波团战时调用 `seek_replay_director`；需要在峡谷地图上标绘走位路线时调用 `draw_tactical_vectors`；用户要求记住结论时调用 `save_tactical_rule`；对比英雄池时调用 `get_pool_summary`。\n")
	if tc.Store != nil {
		prefs := tc.Store.GetPreferences()
		if prefs.MainRole != "" || prefs.CoachNote != "" {
			sb.WriteString(fmt.Sprintf("玩家个人档案: 主玩位置=%s", prefs.MainRole))
			if prefs.CoachNote != "" {
				sb.WriteString(fmt.Sprintf(" | 补充偏好=%s", prefs.CoachNote))
			}
			sb.WriteByte('\n')
		}
	}
	if req.MatchId != "" {
		sb.WriteString(fmt.Sprintf("\n当前打开对局: `%s`，当前播放头: `%s` (%.0fs)。\n", req.MatchId, formatClock(req.CurrentSec), req.CurrentSec))
		if tc.Matches != nil {
			if m, ok := tc.Matches.GetMatch(req.MatchId); ok {
				res := "负"
				if m.Summary.Win {
					res = "胜"
				}
				sb.WriteString(fmt.Sprintf("对局摘要: %s vs %s | %s | KDA %d/%d/%d | 14m经济差 %+dg | 时长 %s | 版本 %s\n",
					m.Summary.FocalChampionCn, m.Summary.OpponentChampionCn, res,
					m.Summary.Kills, m.Summary.Deaths, m.Summary.Assists,
					m.Summary.GoldDiff14, formatClock(float64(m.Summary.DurationSec)), m.Summary.GameVersion))
				if len(m.Pivots) > 0 {
					sb.WriteString("Top-3 拐点:\n")
					for _, p := range m.Pivots {
						sb.WriteString(fmt.Sprintf("- #%d [%s] (%+.1f%% WP) %s\n", p.Rank, formatClock(float64(p.TimestampSec)), p.DeltaWp, p.HeadlineCn))
					}
				}
			}
		}
	}
	return sb.String()
}

func executeTool(ctx context.Context, tc ToolContext, req contracts.ChatRequest, call ToolCall, out *contracts.ChatTurnResponse) string {
	switch call.Name {
	case "inspect_timeline_window":
		matchID := argString(call.Args, "matchId", req.MatchId)
		startSec := argFloat(call.Args, "startSec", math.Max(0, req.CurrentSec-30))
		endSec := argFloat(call.Args, "endSec", req.CurrentSec+30)
		return runInspectWindow(tc.Matches, matchID, startSec, endSec)

	case "seek_replay_director":
		matchID := argString(call.Args, "matchId", req.MatchId)
		ts := argFloat(call.Args, "timestampSec", req.CurrentSec)
		speed := argFloat(call.Args, "speed", 0.5)
		label := argString(call.Args, "labelCn", "")
		if label == "" {
			label = fmt.Sprintf("跳转 %s", formatClock(ts))
		}
		res := invokeDirector(ctx, tc, matchID, ts, speed)
		out.DirectorResult = &res
		out.ClientActions = append(out.ClientActions, contracts.ClientAction{
			Type:         "SEEK_TIMELINE",
			TimestampSec: res.SeekedToSec,
			Speed:        res.Speed,
			CaptionCn:    label,
		})
		return mustJSON(res)

	case "list_tactical_rules":
		if tc.Store == nil {
			return mustJSON(map[string]any{"rules": []any{}})
		}
		return mustJSON(map[string]any{"rules": tc.Store.ListRules()})

	case "save_tactical_rule":
		if tc.Store == nil {
			return mustJSON(map[string]any{"error": "规则存储未初始化"})
		}
		title := argString(call.Args, "title", "")
		content := argString(call.Args, "content", "")
		scope := argString(call.Args, "scope", "全局")
		saved, err := tc.Store.SaveRule(contracts.TacticalRule{
			Title:   title,
			Content: content,
			Scope:   scope,
			Enabled: true,
		})
		if err != nil {
			return mustJSON(map[string]any{"error": err.Error()})
		}
		out.ClientActions = append(out.ClientActions, contracts.ClientAction{
			Type:      "RULE_SAVED",
			CaptionCn: saved.Title,
		})
		return mustJSON(map[string]any{"saved": true, "rule": saved})

	case "get_pool_summary":
		return runPoolSummary(tc.Matches)

	case "draw_tactical_vectors":
		caption := argString(call.Args, "captionCn", "AI 战术路线标绘")
		rawVecs, _ := json.Marshal(call.Args["vectors"])
		var vecs []contracts.TacticalVector
		_ = json.Unmarshal(rawVecs, &vecs)
		clean := sanitizeVectors(vecs, 3)
		if len(clean) == 0 {
			return mustJSON(map[string]any{"error": "vectors 不能为空"})
		}
		out.ClientActions = append(out.ClientActions, contracts.ClientAction{
			Type:      "DRAW_VECTORS",
			Vectors:   clean,
			CaptionCn: truncateRunes(caption, 24),
		})
		return mustJSON(map[string]any{"drawn": len(clean), "captionCn": caption})

	default:
		return mustJSON(map[string]any{"error": "未知工具: " + call.Name})
	}
}

func invokeDirector(ctx context.Context, tc ToolContext, matchID string, ts, speed float64) contracts.DirectorResponse {
	if speed <= 0 {
		speed = 0.5
	}
	if ts < 0 {
		ts = 0
	}

	cmd := contracts.DirectorCommand{
		MatchId:      matchID,
		TimestampSec: ts,
		PreRollSec:   0,
		Speed:        speed,
	}
	if tc.Matches != nil && matchID != "" {
		if m, ok := tc.Matches.GetMatch(matchID); ok {
			cmd.GameId = m.Summary.GameId
			cmd.FocusParticipantId = m.Summary.FocalParticipantId
			if sample, ok := nearestSample(m.Samples, ts); ok {
				for _, ps := range sample.Participants {
					if ps.ParticipantId == m.Summary.FocalParticipantId {
						cmd.CameraX = ps.X
						cmd.CameraY = ps.Y
						break
					}
				}
			}
		}
	}

	if tc.Director != nil {
		return tc.Director(ctx, cmd)
	}
	return contracts.DirectorResponse{
		Ok:          true,
		Mode:        "sandbox_sim",
		SeekedToSec: cmd.TimestampSec,
		Speed:       cmd.Speed,
		CameraX:     cmd.CameraX,
		CameraY:     cmd.CameraY,
		MessageCn:   fmt.Sprintf("模拟导播 · 已跳转 %s (%.1f×)", formatClock(cmd.TimestampSec), cmd.Speed),
	}
}

func runInspectWindow(mp MatchProvider, matchID string, startSec, endSec float64) string {
	if mp == nil {
		return mustJSON(map[string]any{"error": "对局数据不可用"})
	}
	m, ok := mp.GetMatch(matchID)
	if !ok {
		return mustJSON(map[string]any{"error": "未找到对局: " + matchID})
	}
	if endSec < startSec {
		startSec, endSec = endSec, startSec
	}
	if endSec-startSec > 240 {
		endSec = startSec + 240
	}

	pMeta := make(map[int]contracts.ParticipantInfo, len(m.Participants))
	for _, p := range m.Participants {
		pMeta[p.ParticipantId] = p
	}

	type snapP struct {
		ID          int     `json:"id"`
		Champ       string  `json:"champ"`
		Side        string  `json:"side"`
		Role        string  `json:"role"`
		X           int     `json:"x"`
		Y           int     `json:"y"`
		Lv          int     `json:"lv"`
		Gold        int     `json:"gold"`
		UnspentGold int     `json:"unspentGold"`
		CS          int     `json:"cs"`
		HPPct       float64 `json:"hpPct"`
		Alive       bool    `json:"alive"`
	}
	type snap struct {
		TimeSec      int     `json:"timeSec"`
		Clock        string  `json:"clock"`
		BlueGold     int     `json:"blueGold"`
		RedGold      int     `json:"redGold"`
		GoldDiffBlue int     `json:"goldDiffBlue"`
		WPPct        float64 `json:"wpPct"`
		BlueDragons  int     `json:"blueDragons"`
		RedDragons   int     `json:"redDragons"`
		BlueGrubs    int     `json:"blueGrubs"`
		RedGrubs     int     `json:"redGrubs"`
		BaronSide    string  `json:"baronSide"`
		Participants []snapP `json:"participants"`
	}

	windowSamples := make([]contracts.TimelineSample, 0)
	for _, s := range m.Samples {
		if float64(s.TimestampSec) >= startSec && float64(s.TimestampSec) <= endSec {
			windowSamples = append(windowSamples, s)
		}
	}
	if len(windowSamples) == 0 {
		if s, ok := nearestSample(m.Samples, startSec); ok {
			windowSamples = append(windowSamples, s)
		}
	}
	// Downsample to at most 4 crisp frames to keep tool output compact.
	selected := downsampleTimeline(windowSamples, 4)
	snaps := make([]snap, 0, len(selected))
	for _, s := range selected {
		ps := make([]snapP, 0, len(s.Participants))
		for _, p := range s.Participants {
			info := pMeta[p.ParticipantId]
			ps = append(ps, snapP{
				ID:          p.ParticipantId,
				Champ:       info.ChampionCn,
				Side:        info.Side,
				Role:        info.Role,
				X:           int(math.Round(p.X)),
				Y:           int(math.Round(p.Y)),
				Lv:          p.Level,
				Gold:        p.TotalGold,
				UnspentGold: p.UnspentGold,
				CS:          p.Cs,
				HPPct:       math.Round(p.HpPct*10) / 10,
				Alive:       p.Alive,
			})
		}
		snaps = append(snaps, snap{
			TimeSec:      s.TimestampSec,
			Clock:        formatClock(float64(s.TimestampSec)),
			BlueGold:     s.BlueGold,
			RedGold:      s.RedGold,
			GoldDiffBlue: s.BlueGold - s.RedGold,
			WPPct:        math.Round(s.WpPct*10) / 10,
			BlueDragons:  s.BlueDragons,
			RedDragons:   s.RedDragons,
			BlueGrubs:    s.BlueGrubs,
			RedGrubs:     s.RedGrubs,
			BaronSide:    s.BaronSide,
			Participants: ps,
		})
	}

	events := make([]map[string]any, 0)
	for _, e := range m.Events {
		if float64(e.TimestampSec) >= startSec && float64(e.TimestampSec) <= endSec {
			events = append(events, map[string]any{
				"clock":   formatClock(float64(e.TimestampSec)),
				"timeSec": e.TimestampSec,
				"type":    e.Type,
				"side":    e.Side,
				"labelCn": e.LabelCn,
				"x":       int(math.Round(e.X)),
				"y":       int(math.Round(e.Y)),
			})
		}
	}

	pivots := make([]map[string]any, 0)
	for _, p := range m.Pivots {
		if float64(p.TimestampSec) >= startSec-15 && float64(p.TimestampSec) <= endSec+15 {
			pivots = append(pivots, map[string]any{
				"rank":       p.Rank,
				"clock":      formatClock(float64(p.TimestampSec)),
				"deltaWp":    p.DeltaWp,
				"headlineCn": p.HeadlineCn,
				"detailCn":   p.DetailCn,
			})
		}
	}

	return mustJSON(map[string]any{
		"matchId":       m.Summary.MatchId,
		"focalChampion": m.Summary.FocalChampionCn,
		"focalSide":     m.Summary.Side,
		"window":        fmt.Sprintf("%s-%s", formatClock(startSec), formatClock(endSec)),
		"goldDiff14":    m.Summary.GoldDiff14,
		"snapshots":     snaps,
		"events":        events,
		"pivots":        pivots,
	})
}

func runPoolSummary(mp MatchProvider) string {
	if mp == nil {
		return mustJSON(map[string]any{"total": 0, "champions": []any{}})
	}
	list := mp.ListMatchSummaries()
	type champAgg struct {
		ChampionKey string `json:"championKey"`
		ChampionCn  string `json:"championCn"`
		Games       int    `json:"games"`
		Wins        int    `json:"wins"`
		Kills       int    `json:"kills"`
		Deaths      int    `json:"deaths"`
		Assists     int    `json:"assists"`
		GoldDiffSum int    `json:"-"`
		AvgGD14     int    `json:"avgGoldDiff14"`
		WinRatePct  int    `json:"winRatePct"`
	}
	byChamp := make(map[string]*champAgg)
	wins := 0
	for _, ms := range list {
		if ms.Win {
			wins++
		}
		agg, ok := byChamp[ms.FocalChampionKey]
		if !ok {
			agg = &champAgg{
				ChampionKey: ms.FocalChampionKey,
				ChampionCn:  ms.FocalChampionCn,
			}
			byChamp[ms.FocalChampionKey] = agg
		}
		agg.Games++
		if ms.Win {
			agg.Wins++
		}
		agg.Kills += ms.Kills
		agg.Deaths += ms.Deaths
		agg.Assists += ms.Assists
		agg.GoldDiffSum += ms.GoldDiff14
	}
	champs := make([]champAgg, 0, len(byChamp))
	for _, agg := range byChamp {
		agg.AvgGD14 = agg.GoldDiffSum / agg.Games
		agg.WinRatePct = int(math.Round(float64(agg.Wins) * 100 / float64(agg.Games)))
		champs = append(champs, *agg)
	}
	sort.Slice(champs, func(i, j int) bool {
		if champs[i].Games != champs[j].Games {
			return champs[i].Games > champs[j].Games
		}
		return champs[i].ChampionKey < champs[j].ChampionKey
	})
	wr := 0
	if len(list) > 0 {
		wr = int(math.Round(float64(wins) * 100 / float64(len(list))))
	}
	return mustJSON(map[string]any{
		"totalMatches": len(list),
		"wins":         wins,
		"losses":       len(list) - wins,
		"winRatePct":   wr,
		"champions":    champs,
	})
}

func downsampleTimeline(samples []contracts.TimelineSample, maxCount int) []contracts.TimelineSample {
	if len(samples) <= maxCount || maxCount <= 1 {
		return samples
	}
	out := make([]contracts.TimelineSample, 0, maxCount)
	lastIdx := len(samples) - 1
	for i := 0; i < maxCount; i++ {
		idx := i * lastIdx / (maxCount - 1)
		out = append(out, samples[idx])
	}
	return out
}

func nearestSample(samples []contracts.TimelineSample, ts float64) (contracts.TimelineSample, bool) {
	if len(samples) == 0 {
		return contracts.TimelineSample{}, false
	}
	best := samples[0]
	bestDiff := math.Abs(float64(best.TimestampSec) - ts)
	for _, s := range samples[1:] {
		d := math.Abs(float64(s.TimestampSec) - ts)
		if d < bestDiff {
			best = s
			bestDiff = d
		}
	}
	return best, true
}

func extractJSONPayload(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "```"); idx != -1 {
		rest := s[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl != -1 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end != -1 {
			s = strings.TrimSpace(rest[:end])
		}
	}
	objStart := strings.IndexByte(s, '{')
	arrStart := strings.IndexByte(s, '[')
	switch {
	case objStart == -1 && arrStart == -1:
		return ""
	case objStart != -1 && (arrStart == -1 || objStart < arrStart):
		if end := strings.LastIndexByte(s, '}'); end > objStart {
			return s[objStart : end+1]
		}
	default:
		if end := strings.LastIndexByte(s, ']'); end > arrStart {
			return s[arrStart : end+1]
		}
	}
	return ""
}

func argString(args map[string]any, key, def string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s != "" {
			return s
		}
	}
	return def
}

func argFloat(args map[string]any, key string, def float64) float64 {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
			return f
		}
	}
	return def
}

func formatClock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(math.Round(sec))
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
