package byok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"riftsensei/internal/contracts"
	"riftsensei/internal/store"
)

// RunSemanticAudit runs a pure semantic LLM audit evaluating enabled tactical rules
// against the match's compressed timeline summary. Never fabricates hardcoded verdicts.
func RunSemanticAudit(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, rules []contracts.TacticalRule) ([]contracts.RuleAuditMark, error) {
	return NewGateway().RunSemanticAudit(ctx, cfg, match, rules)
}

// RunSemanticAudit runs a pure semantic LLM audit evaluating enabled tactical rules
// against the match's compressed timeline summary.
func (g *Gateway) RunSemanticAudit(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, rules []contracts.TacticalRule) ([]contracts.RuleAuditMark, error) {
	return g.RunSemanticAuditWithPrefs(ctx, cfg, match, rules, contracts.AppPreferences{})
}

// RunSemanticAuditWithPrefs runs a pure semantic LLM audit enriched with optional player role/coach preferences.
func (g *Gateway) RunSemanticAuditWithPrefs(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, rules []contracts.TacticalRule, prefs contracts.AppPreferences) ([]contracts.RuleAuditMark, error) {
	norm := NormalizeConfig(cfg)
	if !IsConfigured(norm) {
		return nil, ErrBYOKNotConfigured
	}

	enabled := make([]contracts.TacticalRule, 0, len(rules))
	titleByID := make(map[string]string, len(rules))
	for _, r := range rules {
		titleByID[r.Id] = r.Title
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	if len(enabled) == 0 {
		return []contracts.RuleAuditMark{}, nil
	}

	digest := buildAuditDigest(match, enabled)
	sysPrompt := "你是英雄联盟 S16 私人战术审片官。你必须严格依据给定的压缩时间轴证据、未花金币、回城出装、事件与拐点，逐条对启用的私人信条做语义判断。\n" +
		"严格要求：\n" +
		"1. 只返回 JSON 对象：{\"marks\":[{\"ruleId\":\"...\",\"ruleTitle\":\"...\",\"passed\":true,\"timestampSec\":470,\"verdictCn\":\"<=26字中文裁决\",\"vectors\":[{\"fromX\":4950,\"fromY\":10350,\"toX\":400,\"toY\":400,\"kind\":\"optimal\",\"labelCn\":\"<=10字\"}]}]}\n" +
		"2. 每个 verdictCn 必须 <= 26 个汉字/字符，直接点出事实（如时间、未花金币、动作），零套话、零 emoji。\n" +
		"3. timestampSec 必须是本局内真实最相关的秒数（0.." + fmt.Sprintf("%d", match.Summary.DurationSec) + "）。\n" +
		"4. vectors 可选，坐标范围 0..15000，kind 只能是 \"actual\" 或 \"optimal\"。\n" +
		"5. 禁止输出 JSON 以外的任何解释文字。" + formatCoachPrefPrompt(prefs)

	temp := 0.1
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		prompt := sysPrompt
		if attempt == 1 {
			prompt += "\n6. 请尽量简短思考并直接输出完整闭合的 JSON 对象，切勿截断。"
		}
		resp, err := g.Generate(ctx, norm, LLMRequest{
			SystemPrompt: prompt,
			Messages: []LLMMessage{{
				Role: "user",
				Text: digest,
			}},
			Temperature: &temp,
			MaxTokens:   8192,
			JSONMode:    true,
		})
		if err != nil {
			return nil, err
		}
		marks, pErr := parseAuditMarks(resp.Text, resp.Reasoning, match.Summary.DurationSec, titleByID)
		if pErr == nil {
			return marks, nil
		}
		lastErr = pErr
	}
	return nil, lastErr
}

// AnalyzeFrame performs on-stage AI diagnosis for a ±20s window around req.TimestampSec.
func AnalyzeFrame(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, req contracts.FrameAnalysisRequest) (contracts.FrameAnalysisResponse, error) {
	return NewGateway().AnalyzeFrame(ctx, cfg, match, req)
}

// AnalyzeFrame performs on-stage AI diagnosis for a ±20s window around req.TimestampSec.
func (g *Gateway) AnalyzeFrame(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, req contracts.FrameAnalysisRequest) (contracts.FrameAnalysisResponse, error) {
	return g.AnalyzeFrameWithPrefs(ctx, cfg, match, req, contracts.AppPreferences{})
}

// AnalyzeFrameWithPrefs performs on-stage AI diagnosis enriched with optional player role/coach preferences.
func (g *Gateway) AnalyzeFrameWithPrefs(ctx context.Context, cfg store.RawByokConfig, match contracts.MatchDetail, req contracts.FrameAnalysisRequest, prefs contracts.AppPreferences) (contracts.FrameAnalysisResponse, error) {
	norm := NormalizeConfig(cfg)
	if !IsConfigured(norm) {
		return contracts.FrameAnalysisResponse{}, ErrBYOKNotConfigured
	}

	ts := req.TimestampSec
	if ts < 0 {
		ts = 0
	}
	if match.Summary.DurationSec > 0 && ts > float64(match.Summary.DurationSec) {
		ts = float64(match.Summary.DurationSec)
	}

	digest := buildFrameDigest(match, ts, req.PivotRank)
	sysPrompt := "你是英雄联盟 S16 单帧战术解帧师。根据 ±20 秒的 10 人站位、经济、未花金币、装备与事件，输出最直击要害的一帧复盘结论。\n" +
		"严格只返回 JSON 对象：\n" +
		"{\"headlineCn\":\"<=26字中文标题\",\"analysisCn\":\"<=2句精准判断\",\"vectors\":[{\"fromX\":4950,\"fromY\":10350,\"toX\":400,\"toY\":400,\"kind\":\"optimal\",\"labelCn\":\"<=10字\"}]}\n" +
		"要求：零废话、零 emoji；vectors 返回 1 到 2 条（坐标 0..15000，kind 只能是 \"actual\" 或 \"optimal\"）。禁止输出 JSON 以外的文字。" + formatCoachPrefPrompt(prefs)

	temp := 0.2
	start := time.Now()
	resp, err := g.Generate(ctx, norm, LLMRequest{
		SystemPrompt: sysPrompt,
		Messages: []LLMMessage{{
			Role: "user",
			Text: digest,
		}},
		Temperature: &temp,
		MaxTokens:   6144,
		JSONMode:    true,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return contracts.FrameAnalysisResponse{}, err
	}

	parsed, err := parseFrameAnalysis(resp.Text)
	if err != nil {
		return contracts.FrameAnalysisResponse{}, err
	}
	model := resp.Model
	if strings.TrimSpace(model) == "" {
		model = norm.Model
	}
	parsed.TimestampSec = ts
	parsed.ReasoningCn = truncateRunes(strings.TrimSpace(resp.Reasoning), 600)
	parsed.Model = model
	parsed.LatencyMs = latency
	return parsed, nil
}

func parseFrameAnalysis(raw string) (contracts.FrameAnalysisResponse, error) {
	payload := extractJSONPayload(raw)
	if payload == "" {
		return contracts.FrameAnalysisResponse{}, errors.New("AI 解帧未返回有效 JSON 结果")
	}
	var out struct {
		HeadlineCn string                     `json:"headlineCn"`
		AnalysisCn string                     `json:"analysisCn"`
		Vectors    []contracts.TacticalVector `json:"vectors"`
	}
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		return contracts.FrameAnalysisResponse{}, fmt.Errorf("解析 AI 解帧 JSON 失败: %w", err)
	}
	res := contracts.FrameAnalysisResponse{
		HeadlineCn: truncateRunes(strings.TrimSpace(out.HeadlineCn), 26),
		AnalysisCn: truncateRunes(strings.TrimSpace(out.AnalysisCn), 220),
		Vectors:    sanitizeVectors(out.Vectors, 2),
	}
	if res.HeadlineCn == "" && res.AnalysisCn == "" {
		return contracts.FrameAnalysisResponse{}, errors.New("AI 解帧返回内容为空")
	}
	return res, nil
}

func buildFrameDigest(match contracts.MatchDetail, ts float64, pivotRank int) string {
	var sb strings.Builder
	s := match.Summary
	startSec := math.Max(0, ts-20)
	endSec := ts + 20
	if s.DurationSec > 0 && endSec > float64(s.DurationSec) {
		endSec = float64(s.DurationSec)
	}
	result := "LOSS"
	if s.Win {
		result = "WIN"
	}
	sb.WriteString(fmt.Sprintf("MATCH: id=%s version=%s result=%s side=%s focal=%s(pid=%d) vs=%s\n",
		s.MatchId, s.GameVersion, result, s.Side, s.FocalChampionCn, s.FocalParticipantId, s.OpponentChampionCn))
	sb.WriteString(fmt.Sprintf("TARGET_FRAME: %.0fs (%s), WINDOW: %.0fs..%.0fs\n", ts, formatClock(ts), startSec, endSec))

	if pivotRank > 0 {
		for _, pv := range match.Pivots {
			if pv.Rank == pivotRank {
				sb.WriteString(fmt.Sprintf("PIVOT #%d: t=%ds deltaWp=%+.1f %s | %s\n", pv.Rank, pv.TimestampSec, pv.DeltaWp, pv.HeadlineCn, pv.DetailCn))
				break
			}
		}
	}

	pMeta := make(map[int]contracts.ParticipantInfo, len(match.Participants))
	for _, p := range match.Participants {
		pMeta[p.ParticipantId] = p
	}

	if fr, ok := nearestSample(match.Samples, ts); ok {
		sb.WriteString(fmt.Sprintf("SNAPSHOT t=%ds(%s) blueGold=%d redGold=%d gdBlue=%+d wp=%.1f towers=%d/%d dragons=%d/%d grubs=%d/%d baron=%s\n",
			fr.TimestampSec, formatClock(float64(fr.TimestampSec)),
			fr.BlueGold, fr.RedGold, fr.BlueGold-fr.RedGold, fr.WpPct,
			fr.BlueTowers, fr.RedTowers, fr.BlueDragons, fr.RedDragons, fr.BlueGrubs, fr.RedGrubs, fr.BaronSide))
		sb.WriteString("PLAYERS:\n")
		for _, ps := range fr.Participants {
			info := pMeta[ps.ParticipantId]
			sb.WriteString(fmt.Sprintf("- pid=%d %s(%s/%s) pos=(%d,%d) lv=%d gold=%d unspent=%dg cs=%d hp=%.0f%% alive=%t\n",
				ps.ParticipantId, info.ChampionCn, info.Side, info.Role,
				int(math.Round(ps.X)), int(math.Round(ps.Y)), ps.Level, ps.TotalGold, ps.UnspentGold, ps.Cs, ps.HpPct, ps.Alive))
		}
	}

	// Focal purchased items up to target timestamp.
	for _, p := range match.Participants {
		if p.ParticipantId == s.FocalParticipantId && len(p.ItemEvents) > 0 {
			var bought []string
			for _, it := range p.ItemEvents {
				if float64(it.TimestampSec) <= ts {
					bought = append(bought, fmt.Sprintf("%ds:%s", it.TimestampSec, it.ItemNameCn))
				}
			}
			if len(bought) > 0 {
				sb.WriteString("FOCAL_ITEMS_UP_TO_T: " + strings.Join(bought, ", ") + "\n")
			}
			break
		}
	}

	// Nearby events within ±20s.
	var evLines []string
	for _, e := range match.Events {
		if float64(e.TimestampSec) >= startSec && float64(e.TimestampSec) <= endSec {
			evLines = append(evLines, fmt.Sprintf("- %ds(%s) %s %s pos=(%d,%d) %s",
				e.TimestampSec, formatClock(float64(e.TimestampSec)), e.Type, e.Side,
				int(math.Round(e.X)), int(math.Round(e.Y)), e.LabelCn))
		}
	}
	if len(evLines) > 0 {
		sb.WriteString("WINDOW_EVENTS:\n" + strings.Join(evLines, "\n") + "\n")
	}
	return sb.String()
}

func parseAuditMarks(raw, reasoning string, durationSec int, titleByID map[string]string) ([]contracts.RuleAuditMark, error) {
	payload := extractJSONPayload(raw)
	if payload == "" {
		return nil, errors.New("语义审片未返回有效 JSON 结果")
	}

	var marks []contracts.RuleAuditMark
	var wrapped struct {
		Marks []contracts.RuleAuditMark `json:"marks"`
	}
	if err := json.Unmarshal([]byte(payload), &wrapped); err == nil && wrapped.Marks != nil {
		marks = wrapped.Marks
	} else if err := json.Unmarshal([]byte(payload), &marks); err != nil {
		return nil, fmt.Errorf("解析语义审片 JSON 失败: %w", err)
	}

	trimmedReasoning := truncateRunes(strings.TrimSpace(reasoning), 400)
	out := make([]contracts.RuleAuditMark, 0, len(marks))
	for _, m := range marks {
		m.RuleId = strings.TrimSpace(m.RuleId)
		m.RuleTitle = strings.TrimSpace(m.RuleTitle)
		if m.RuleTitle == "" {
			m.RuleTitle = titleByID[m.RuleId]
		}
		m.VerdictCn = truncateRunes(strings.TrimSpace(m.VerdictCn), 26)
		m.ReasoningCn = strings.TrimSpace(m.ReasoningCn)
		if m.ReasoningCn == "" && trimmedReasoning != "" {
			m.ReasoningCn = trimmedReasoning
		}
		if m.TimestampSec < 0 {
			m.TimestampSec = 0
		}
		if durationSec > 0 && m.TimestampSec > durationSec {
			m.TimestampSec = durationSec
		}
		if len(m.Vectors) > 0 {
			m.Vectors = sanitizeVectors(m.Vectors, 0)
		}
		out = append(out, m)
	}
	return out, nil
}

func sanitizeVectors(in []contracts.TacticalVector, maxCount int) []contracts.TacticalVector {
	if len(in) == 0 {
		return []contracts.TacticalVector{}
	}
	limit := len(in)
	if maxCount > 0 && limit > maxCount {
		limit = maxCount
	}
	vecs := make([]contracts.TacticalVector, 0, limit)
	for _, v := range in[:limit] {
		kind := strings.ToLower(strings.TrimSpace(v.Kind))
		if kind != "actual" && kind != "optimal" {
			kind = "optimal"
		}
		vecs = append(vecs, contracts.TacticalVector{
			FromX:   clampCoord(v.FromX),
			FromY:   clampCoord(v.FromY),
			ToX:     clampCoord(v.ToX),
			ToY:     clampCoord(v.ToY),
			Kind:    kind,
			LabelCn: truncateRunes(strings.TrimSpace(v.LabelCn), 12),
		})
	}
	return vecs
}

func buildAuditDigest(match contracts.MatchDetail, rules []contracts.TacticalRule) string {
	var sb strings.Builder
	s := match.Summary
	result := "LOSS"
	if s.Win {
		result = "WIN"
	}
	sb.WriteString(fmt.Sprintf("MATCH: id=%s version=%s result=%s durationSec=%d side=%s focal=%s(pid=%d) vs=%s KDA=%d/%d/%d goldDiff14=%+d\n",
		s.MatchId, s.GameVersion, result, s.DurationSec, s.Side, s.FocalChampionCn, s.FocalParticipantId, s.OpponentChampionCn, s.Kills, s.Deaths, s.Assists, s.GoldDiff14))

	// Focal player item purchase timeline.
	for _, p := range match.Participants {
		if p.ParticipantId == s.FocalParticipantId && len(p.ItemEvents) > 0 {
			sb.WriteString("FOCAL_ITEMS: ")
			for i, it := range p.ItemEvents {
				if i > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(fmt.Sprintf("%ds:%s(%dg)", it.TimestampSec, it.ItemNameCn, it.Cost))
			}
			sb.WriteByte('\n')
			break
		}
	}

	// Pivots.
	if len(match.Pivots) > 0 {
		sb.WriteString("PIVOTS:\n")
		for _, pv := range match.Pivots {
			sb.WriteString(fmt.Sprintf("- rank=%d t=%ds(%s) deltaWp=%+.1f headline=%s detail=%s\n",
				pv.Rank, pv.TimestampSec, formatClock(float64(pv.TimestampSec)), pv.DeltaWp, pv.HeadlineCn, pv.DetailCn))
		}
	}

	// Events (cap to 40 key events).
	if len(match.Events) > 0 {
		sb.WriteString("KEY_EVENTS:\n")
		limit := len(match.Events)
		if limit > 40 {
			limit = 40
		}
		for _, e := range match.Events[:limit] {
			sb.WriteString(fmt.Sprintf("- t=%ds(%s) type=%s side=%s pos=(%d,%d) %s\n",
				e.TimestampSec, formatClock(float64(e.TimestampSec)), e.Type, e.Side,
				int(math.Round(e.X)), int(math.Round(e.Y)), e.LabelCn))
		}
	}

	// Compressed focal snapshots (~every 60s plus any moment focal unspentGold >= 1000 near objective timers or death).
	sb.WriteString("TIMELINE_FRAMES (t,goldDiffBlue,wpPct,dragons,grubs,baron,focalPos,lv,unspentGold,alive):\n")
	lastAdded := -999
	for _, fr := range match.Samples {
		focal, hasFocal := findParticipantSample(fr.Participants, s.FocalParticipantId)
		nearGrub := fr.TimestampSec >= 430 && fr.TimestampSec <= 490 && focal.UnspentGold >= 900
		deadSnap := hasFocal && !focal.Alive && fr.TimestampSec-lastAdded >= 20
		if fr.TimestampSec-lastAdded < 60 && !nearGrub && !deadSnap && fr.TimestampSec != s.DurationSec {
			continue
		}
		lastAdded = fr.TimestampSec
		if hasFocal {
			sb.WriteString(fmt.Sprintf("- %ds gd=%+d wp=%.1f d=%d/%d g=%d/%d baron=%s pos=(%d,%d) lv=%d unspent=%dg alive=%t\n",
				fr.TimestampSec, fr.BlueGold-fr.RedGold, fr.WpPct,
				fr.BlueDragons, fr.RedDragons, fr.BlueGrubs, fr.RedGrubs, fr.BaronSide,
				int(math.Round(focal.X)), int(math.Round(focal.Y)), focal.Level, focal.UnspentGold, focal.Alive))
		} else {
			sb.WriteString(fmt.Sprintf("- %ds gd=%+d wp=%.1f d=%d/%d g=%d/%d baron=%s\n",
				fr.TimestampSec, fr.BlueGold-fr.RedGold, fr.WpPct,
				fr.BlueDragons, fr.RedDragons, fr.BlueGrubs, fr.RedGrubs, fr.BaronSide))
		}
	}

	sb.WriteString("\nENABLED_RULES:\n")
	for _, r := range rules {
		sb.WriteString(fmt.Sprintf("- ruleId=%q title=%q scope=%q content=%q\n", r.Id, r.Title, r.Scope, r.Content))
	}
	return sb.String()
}

func findParticipantSample(list []contracts.ParticipantSample, pid int) (contracts.ParticipantSample, bool) {
	for _, p := range list {
		if p.ParticipantId == pid {
			return p, true
		}
	}
	return contracts.ParticipantSample{}, false
}

func clampCoord(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 15000 {
		return 15000
	}
	return math.Round(v)
}

func formatCoachPrefPrompt(prefs contracts.AppPreferences) string {
	role := strings.TrimSpace(prefs.MainRole)
	note := strings.TrimSpace(prefs.CoachNote)
	if role == "" && note == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n玩家个人档案参考：")
	if role != "" {
		sb.WriteString("主玩位置=" + role + "；")
	}
	if note != "" {
		sb.WriteString("个人关注重点=" + note)
	}
	return sb.String()
}
