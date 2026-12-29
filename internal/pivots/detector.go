package pivots

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"riftsensei/internal/contracts"
)

const (
	maxPivots        = 3
	minPivotGapSec   = 60
	defaultPreRoll   = 5
	defaultSpeed     = 0.5
	riftMaxCoord     = 15000.0
	riftSafeMargin   = 300.0
	maxHeadlineRunes = 26
	maxLabelRunes    = 10

	blueFountainX = 400.0
	blueFountainY = 400.0
	redFountainX  = 14600.0
	redFountainY  = 14600.0

	baronPitX  = 4950.0
	baronPitY  = 10350.0
	dragonPitX = 9866.0
	dragonPitY = 4414.0
	midCenterX = 7500.0
	midCenterY = 7500.0
)

type pivotContext struct {
	timestampSec     int
	deltaWp          float64
	beforeWp         float64
	afterWp          float64
	cameraX          float64
	cameraY          float64
	focalSide        string
	focalID          int
	focalStartX      float64
	focalStartY      float64
	hasFocalStart    bool
	focalUnspentGold int
	focalDied        bool
	focalKilled      bool
	allyDeaths       int
	enemyDeaths      int
	hasBaron         bool
	hasElder         bool
	hasSoul          bool
	hasDragon        bool
	hasHerald        bool
	hasGrub          bool
	hasTower         bool
	nearBaronPit     bool
	nearDragonPit    bool
	nearBotLane      bool
	nearMidLane      bool
	nearTopLane      bool
	earlyScuttle     bool
	inEnemyJungle    bool
	eventBonus       float64
}

type pivotCandidate struct {
	ctx   pivotContext
	score float64
}

// DetectTopPivots identifies up to 3 distinct, temporally separated (>= 60s apart)
// highest-impact turning points ranked 1..3 by |deltaWp|.
func DetectTopPivots(detail *contracts.MatchDetail) []contracts.PivotPoint {
	if detail == nil || len(detail.Samples) == 0 {
		return []contracts.PivotPoint{}
	}

	focalSide := normalizeSide(detail.Summary.Side)
	focalID := resolveFocalParticipantID(detail)
	samples := ensureWinProb(detail.Samples, focalSide)
	sideByID := buildSideMap(detail.Participants, focalID, focalSide)

	var candidates []pivotCandidate
	seenTS := make(map[int]bool)

	addCandidate := func(ts int, hintX, hintY float64, hasHint bool) {
		if seenTS[ts] {
			return
		}
		seenTS[ts] = true
		ctx := analyzeWindow(samples, detail.Events, sideByID, focalSide, focalID, ts, hintX, hintY, hasHint)
		score := math.Abs(ctx.deltaWp) + ctx.eventBonus
		candidates = append(candidates, pivotCandidate{ctx: ctx, score: score})
	}

	// 1. Anchor on high-signal event clusters (objectives, kills, towers).
	eventAnchors := extractEventAnchors(detail.Events, sideByID, focalID)
	for _, clusterTS := range eventAnchors {
		ev := pickAnchorEvent(detail.Events, clusterTS, focalID)
		hasHint := isValidRiftCoord(ev.X, ev.Y)
		addCandidate(clusterTS, ev.X, ev.Y, hasHint)
	}

	// 2. Also scan timeline samples that aren't already covered by a nearby event
	// anchor, so pure WP swings without events are caught without drifting off exact
	// event timestamps by 10-20s due to EMA settling.
	for _, s := range samples {
		if nearAnyTimestamp(s.TimestampSec, eventAnchors, 20) {
			continue
		}
		addCandidate(s.TimestampSec, 0, 0, false)
	}

	// Sort by composite significance to pick distinct key fights >= 60s apart.
	sort.Slice(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].score-candidates[j].score) > 1e-6 {
			return candidates[i].score > candidates[j].score
		}
		if math.Abs(candidates[i].ctx.deltaWp) != math.Abs(candidates[j].ctx.deltaWp) {
			return math.Abs(candidates[i].ctx.deltaWp) > math.Abs(candidates[j].ctx.deltaWp)
		}
		return candidates[i].ctx.timestampSec < candidates[j].ctx.timestampSec
	})

	selected := make([]pivotContext, 0, maxPivots)
	for _, cand := range candidates {
		if len(selected) >= maxPivots {
			break
		}
		if isSeparated(cand.ctx.timestampSec, selected, minPivotGapSec) {
			selected = append(selected, cand.ctx)
		}
	}

	// Final ranking strictly by |deltaWp| descending (tie-break: earlier timestamp).
	sort.Slice(selected, func(i, j int) bool {
		ai := math.Abs(selected[i].deltaWp)
		aj := math.Abs(selected[j].deltaWp)
		if math.Abs(ai-aj) > 1e-6 {
			return ai > aj
		}
		return selected[i].timestampSec < selected[j].timestampSec
	})

	cfDetail := &contracts.MatchDetail{
		Summary:      detail.Summary,
		Participants: detail.Participants,
		Samples:      samples,
		Events:       detail.Events,
	}

	pivots := make([]contracts.PivotPoint, 0, len(selected))
	for idx, ctx := range selected {
		headline := clampRunes(buildHeadline(ctx), maxHeadlineRunes)
		detailText := buildDetail(ctx)
		vectors := buildVectors(ctx)
		p := contracts.PivotPoint{
			Rank:               idx + 1,
			TimestampSec:       ctx.timestampSec,
			DeltaWp:            round1(ctx.deltaWp),
			HeadlineCn:         headline,
			DetailCn:           detailText,
			FocusParticipantId: focalID,
			CameraX:            round1(clamp(ctx.cameraX, 0, riftMaxCoord)),
			CameraY:            round1(clamp(ctx.cameraY, 0, riftMaxCoord)),
			PreRollSec:         defaultPreRoll,
			RecommendedSpeed:   defaultSpeed,
			Vectors:            vectors,
		}
		p.Counterfactual = ComputeCounterfactual(cfDetail, p)
		pivots = append(pivots, p)
	}

	return pivots
}

func ensureWinProb(samples []contracts.TimelineSample, focalSide string) []contracts.TimelineSample {
	sorted := make([]contracts.TimelineSample, len(samples))
	copy(sorted, samples)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].TimestampSec < sorted[j].TimestampSec
	})

	needsCompute := false
	allEqual := true
	firstWP := sorted[0].WpPct
	for _, s := range sorted {
		if s.WpPct < minWinProb || s.WpPct > maxWinProb {
			needsCompute = true
			break
		}
		if math.Abs(s.WpPct-firstWP) > 1e-6 {
			allEqual = false
		}
	}
	if needsCompute || allEqual {
		return ComputeWinProb(sorted, focalSide)
	}
	return sorted
}

func resolveFocalParticipantID(detail *contracts.MatchDetail) int {
	if detail.Summary.FocalParticipantId > 0 {
		return detail.Summary.FocalParticipantId
	}
	for _, p := range detail.Participants {
		if p.IsFocal && p.ParticipantId > 0 {
			return p.ParticipantId
		}
	}
	if len(detail.Participants) > 0 && detail.Participants[0].ParticipantId > 0 {
		return detail.Participants[0].ParticipantId
	}
	return 1
}

func buildSideMap(participants []contracts.ParticipantInfo, focalID int, focalSide string) map[int]string {
	m := make(map[int]string, len(participants)+1)
	for _, p := range participants {
		m[p.ParticipantId] = normalizeSide(p.Side)
	}
	if _, ok := m[focalID]; !ok {
		m[focalID] = focalSide
	}
	return m
}

func extractEventAnchors(events []contracts.MatchEvent, sideByID map[int]string, focalID int) []int {
	if len(events) == 0 {
		return nil
	}

	type scoredEvent struct {
		ts       int
		priority int
	}
	var significant []scoredEvent
	for _, ev := range events {
		p := eventPriority(ev, sideByID, focalID)
		if p > 0 {
			significant = append(significant, scoredEvent{ts: ev.TimestampSec, priority: p})
		}
	}
	sort.Slice(significant, func(i, j int) bool {
		if significant[i].ts != significant[j].ts {
			return significant[i].ts < significant[j].ts
		}
		return significant[i].priority > significant[j].priority
	})

	var anchors []int
	clusterEnd := -9999
	bestTS := 0
	bestPri := -1
	for _, ev := range significant {
		if ev.ts > clusterEnd {
			if bestPri > 0 {
				anchors = append(anchors, bestTS)
			}
			clusterEnd = ev.ts + 25
			bestTS = ev.ts
			bestPri = ev.priority
		} else if ev.priority > bestPri {
			bestTS = ev.ts
			bestPri = ev.priority
		}
	}
	if bestPri > 0 {
		anchors = append(anchors, bestTS)
	}
	return anchors
}

func eventPriority(ev contracts.MatchEvent, sideByID map[int]string, focalID int) int {
	t := strings.ToUpper(ev.Type)
	label := ev.LabelCn
	isFocal := ev.ActorId == focalID || ev.TargetId == focalID || containsInt(ev.Assisters, focalID)

	switch {
	case strings.Contains(t, "BARON") || strings.Contains(label, "大龙") || strings.Contains(label, "男爵"):
		return 100
	case strings.Contains(t, "ELDER") || strings.Contains(label, "远古龙"):
		return 100
	case strings.Contains(t, "HERALD") || strings.Contains(label, "先锋"):
		return 85
	case strings.Contains(t, "GRUB") || strings.Contains(label, "巢虫"):
		return 82
	case strings.Contains(t, "DRAGON") || strings.Contains(t, "DRAKE") || strings.Contains(label, "小龙") || strings.Contains(label, "龙魂"):
		return 88
	case strings.Contains(t, "ACE") || strings.Contains(label, "团灭"):
		return 92
	case strings.Contains(t, "INHIB") || strings.Contains(label, "水晶"):
		return 78
	case strings.Contains(t, "TOWER") || strings.Contains(t, "TURRET") || strings.Contains(label, "塔"):
		return 70
	case strings.Contains(t, "KILL") || strings.Contains(t, "DEATH"):
		if isFocal && ev.TargetId == focalID {
			return 90
		}
		if isFocal {
			return 76
		}
		if sideByID[ev.ActorId] != "" {
			return 60
		}
		return 50
	default:
		return 0
	}
}

func pickAnchorEvent(events []contracts.MatchEvent, ts int, focalID int) contracts.MatchEvent {
	var best contracts.MatchEvent
	bestScore := -1
	for _, ev := range events {
		if math.Abs(float64(ev.TimestampSec-ts)) > 5 {
			continue
		}
		if !isValidRiftCoord(ev.X, ev.Y) {
			continue
		}
		score := 1
		if ev.TimestampSec == ts {
			score += 4
		}
		if ev.ActorId == focalID || ev.TargetId == focalID {
			score += 3
		}
		t := strings.ToUpper(ev.Type)
		if strings.Contains(t, "BARON") || strings.Contains(t, "DRAGON") || strings.Contains(t, "GRUB") || strings.Contains(t, "HERALD") {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			best = ev
		}
	}
	return best
}

func analyzeWindow(
	samples []contracts.TimelineSample,
	events []contracts.MatchEvent,
	sideByID map[int]string,
	focalSide string,
	focalID int,
	ts int,
	hintX, hintY float64,
	hasHint bool,
) pivotContext {
	enemySide := oppositeSide(focalSide)
	beforeIdx := nearestSampleIdx(samples, ts-20)
	afterIdx := nearestSampleIdx(samples, ts+40)
	currIdx := nearestSampleIdx(samples, ts)
	preFightIdx := nearestSampleIdx(samples, ts-12)

	before := samples[beforeIdx]
	after := samples[afterIdx]
	curr := samples[currIdx]
	preFight := samples[preFightIdx]

	deltaWp := round1(after.WpPct - before.WpPct)

	ctx := pivotContext{
		timestampSec: ts,
		deltaWp:      deltaWp,
		beforeWp:     before.WpPct,
		afterWp:      after.WpPct,
		focalSide:    focalSide,
		focalID:      focalID,
	}

	// Track focal unspent gold right before/at the fight (while alive).
	for _, s := range samples {
		if s.TimestampSec < ts-25 || s.TimestampSec > ts {
			continue
		}
		if ps, ok := findParticipant(s, focalID); ok && ps.Alive && ps.UnspentGold > ctx.focalUnspentGold {
			ctx.focalUnspentGold = ps.UnspentGold
		}
	}

	if ps, ok := findParticipant(preFight, focalID); ok && isValidRiftCoord(ps.X, ps.Y) {
		ctx.focalStartX = ps.X
		ctx.focalStartY = ps.Y
		ctx.hasFocalStart = true
	}

	// Camera center: event hint -> focal current location -> Rift center.
	if hasHint && isValidRiftCoord(hintX, hintY) {
		ctx.cameraX = hintX
		ctx.cameraY = hintY
	} else if ps, ok := findParticipant(curr, focalID); ok && isValidRiftCoord(ps.X, ps.Y) {
		ctx.cameraX = ps.X
		ctx.cameraY = ps.Y
	} else {
		ctx.cameraX = midCenterX
		ctx.cameraY = midCenterY
	}

	// Objective changes deduced from state deltas across the window.
	if strings.EqualFold(before.BaronSide, after.BaronSide) == false && strings.TrimSpace(after.BaronSide) != "" {
		ctx.hasBaron = true
	}
	if focalDragonsDelta(before, after, focalSide) != 0 {
		ctx.hasDragon = true
		if afterDragonsFor(after, focalSide) >= 4 || afterDragonsFor(after, enemySide) >= 4 {
			ctx.hasSoul = true
		}
	}
	if focalGrubsDelta(before, after, focalSide) != 0 {
		ctx.hasGrub = true
	}
	if focalTowersDelta(before, after, focalSide) != 0 {
		ctx.hasTower = true
	}

	// Enrich with event details inside [ts-20, ts+40].
	for _, ev := range events {
		if ev.TimestampSec < ts-20 || ev.TimestampSec > ts+40 {
			continue
		}
		t := strings.ToUpper(ev.Type)
		label := ev.LabelCn
		evSide := normalizeEventSide(ev.Side, ev.ActorId, sideByID)

		if strings.Contains(t, "BARON") || strings.Contains(label, "大龙") || strings.Contains(label, "男爵") {
			ctx.hasBaron = true
		}
		if strings.Contains(t, "ELDER") || strings.Contains(label, "远古龙") {
			ctx.hasElder = true
			ctx.hasDragon = true
		}
		if strings.Contains(t, "DRAGON") || strings.Contains(t, "DRAKE") || strings.Contains(label, "小龙") {
			ctx.hasDragon = true
		}
		if strings.Contains(label, "龙魂") {
			ctx.hasSoul = true
			ctx.hasDragon = true
		}
		if strings.Contains(t, "HERALD") || strings.Contains(label, "先锋") {
			ctx.hasHerald = true
		}
		if strings.Contains(t, "GRUB") || strings.Contains(label, "巢虫") {
			ctx.hasGrub = true
		}
		if strings.Contains(t, "TOWER") || strings.Contains(t, "TURRET") || strings.Contains(label, "塔") {
			ctx.hasTower = true
		}

		if strings.Contains(t, "KILL") || strings.Contains(t, "DEATH") {
			if ev.TargetId == focalID {
				ctx.focalDied = true
				ctx.allyDeaths++
			} else if ev.ActorId == focalID || containsInt(ev.Assisters, focalID) {
				if ev.ActorId == focalID {
					ctx.focalKilled = true
				}
				ctx.enemyDeaths++
			} else if evSide == focalSide {
				ctx.enemyDeaths++
			} else if evSide == enemySide {
				ctx.allyDeaths++
			}
		}
	}

	// Spatial landmark classification.
	ctx.nearBaronPit = dist(ctx.cameraX, ctx.cameraY, baronPitX, baronPitY) <= 2900
	ctx.nearDragonPit = dist(ctx.cameraX, ctx.cameraY, dragonPitX, dragonPitY) <= 2900
	ctx.nearBotLane = (ctx.cameraX > 9200 && ctx.cameraY < 5800)
	ctx.nearTopLane = (ctx.cameraX < 5800 && ctx.cameraY > 9200)
	ctx.nearMidLane = math.Abs(ctx.cameraX-ctx.cameraY) <= 2200 && ctx.cameraX >= 3500 && ctx.cameraX <= 11500
	ctx.earlyScuttle = ts >= 150 && ts <= 300 && math.Abs(ctx.cameraX+ctx.cameraY-15000) <= 2600

	if focalSide == "blue" {
		ctx.inEnemyJungle = ctx.cameraX+ctx.cameraY > 16800 && !ctx.nearBotLane && !ctx.nearTopLane
	} else {
		ctx.inEnemyJungle = ctx.cameraX+ctx.cameraY < 13200 && !ctx.nearBotLane && !ctx.nearTopLane
	}

	// Infer grub/herald contest near baron pit if timeline lacks explicit event labels.
	if ctx.nearBaronPit && !ctx.hasBaron {
		if !ctx.hasGrub && ts >= 440 && ts <= 860 {
			ctx.hasGrub = true
		} else if !ctx.hasHerald && ts >= 870 && ts <= 1170 {
			ctx.hasHerald = true
		}
	}

	// Subtle ranking bonus so focal/objective turning points beat empty gold drift.
	if ctx.hasBaron || ctx.hasElder {
		ctx.eventBonus += 4.5
	} else if ctx.hasSoul {
		ctx.eventBonus += 4.0
	} else if ctx.hasDragon || ctx.hasGrub || ctx.hasHerald {
		ctx.eventBonus += 2.5
	}
	if ctx.hasTower {
		ctx.eventBonus += 1.5
	}
	if ctx.focalDied {
		ctx.eventBonus += 2.5
	}
	if ctx.focalKilled {
		ctx.eventBonus += 2.0
	}
	if ctx.focalUnspentGold >= 1000 && ctx.focalDied {
		ctx.eventBonus += 2.0
	}
	if ctx.allyDeaths+ctx.enemyDeaths >= 2 {
		ctx.eventBonus += 1.5
	}

	return ctx
}

func buildHeadline(ctx pivotContext) string {
	if ctx.deltaWp < 0 {
		switch {
		case ctx.hasBaron && ctx.nearBaronPit:
			return "大龙团失守丢男爵失节奏"
		case ctx.hasGrub && ctx.focalUnspentGold >= 1000 && ctx.focalDied:
			return "巢虫前揣千金接团阵亡"
		case ctx.hasGrub && ctx.nearBaronPit:
			return "巢虫争夺失利丢控图权"
		case ctx.hasHerald && ctx.nearBaronPit:
			return "先锋团失利丢中路压制"
		case ctx.hasElder && ctx.nearDragonPit:
			return "远古龙团失利丢失胜机"
		case ctx.hasSoul && ctx.nearDragonPit:
			return "龙魂团失守让出龙魂"
		case ctx.hasDragon && ctx.nearDragonPit:
			return "小龙坑拉扯失利丢龙"
		case ctx.earlyScuttle && ctx.focalDied:
			return "无线权争蟹被双人包夹"
		case ctx.nearBotLane && ctx.allyDeaths >= 2:
			return "下路越塔失利丢双人头"
		case ctx.hasTower && ctx.allyDeaths >= 2:
			return "守塔强接减员连丢外塔"
		case ctx.inEnemyJungle && ctx.focalDied:
			return "深入敌方野区被抓单"
		case ctx.focalUnspentGold >= 1200 && ctx.focalDied:
			return "揣千金滞留野区被抓阵亡"
		case ctx.focalDied && ctx.allyDeaths >= 2:
			return "关键团战阵亡连掉多人头"
		case ctx.focalDied:
			return "走位冒进被先手击杀"
		case ctx.hasDragon && ctx.hasTower:
			return "龙塔双失丢失下半区节奏"
		case ctx.hasDragon:
			return "下半区失守让出小龙"
		case ctx.hasTower:
			return "防守脱节连丢防御塔"
		case ctx.hasBaron:
			return "大龙拱手相让丢主动权"
		default:
			return "关键窗口失利胜率骤降"
		}
	}

	switch {
	case ctx.hasBaron && ctx.nearBaronPit:
		if ctx.enemyDeaths >= 1 {
			return "大龙坑口拼惩斩杀拿男爵"
		}
		return "大龙坑口拼惩抢下男爵"
	case ctx.hasElder && ctx.nearDragonPit:
		return "远古龙团斩杀锁定胜局"
	case ctx.hasSoul && ctx.nearDragonPit:
		return "龙魂团击溃敌军收龙魂"
	case ctx.hasDragon && ctx.hasTower:
		return "跨图换龙拆塔赚取节奏"
	case ctx.hasDragon && ctx.nearDragonPit:
		return "控下小龙赢下关键团战"
	case ctx.hasHerald && ctx.nearBaronPit:
		return "先锋团反打稳拿先锋"
	case ctx.hasGrub && ctx.nearBaronPit:
		return "巢虫团先手全收虫群"
	case ctx.earlyScuttle && ctx.enemyDeaths >= 1:
		return "河道先手击杀控下双蟹"
	case ctx.nearBotLane && ctx.enemyDeaths >= 2:
		return "下路越塔得手滚起雪球"
	case ctx.hasTower && ctx.enemyDeaths >= 2:
		return "团战大胜连续推进拔塔"
	case ctx.hasTower:
		return "抓单成功顺势拔掉外塔"
	case ctx.enemyDeaths >= 2:
		return "关键团战大胜拉开胜率"
	case ctx.focalKilled:
		return "精准先手斩杀扭转局势"
	case ctx.hasBaron:
		return "拿下男爵稳固推进节奏"
	default:
		return "资源交换得利胜率拉升"
	}
}

func buildDetail(ctx pivotContext) string {
	tsLabel := formatClock(ctx.timestampSec)
	deltaStr := fmt.Sprintf("%+.1f%%", ctx.deltaWp)
	area := describeArea(ctx)

	if ctx.deltaWp < 0 {
		switch {
		case ctx.hasGrub && ctx.focalUnspentGold >= 1000 && ctx.focalDied:
			return fmt.Sprintf("%s 于%s携 %dg 未回城接团阵亡，胜率变动 %s。", tsLabel, area, ctx.focalUnspentGold, deltaStr)
		case ctx.focalUnspentGold >= 1200 && ctx.focalDied:
			return fmt.Sprintf("%s 于%s未及时消费 %dg 遭击杀，胜率变动 %s。", tsLabel, area, ctx.focalUnspentGold, deltaStr)
		case ctx.hasBaron:
			return fmt.Sprintf("%s %s争夺失利导致男爵易手，胜率从 %.1f%% 跌至 %.1f%%（%s）。", tsLabel, area, ctx.beforeWp, ctx.afterWp, deltaStr)
		case ctx.hasDragon && ctx.hasTower:
			return fmt.Sprintf("%s 于%s失守并连丢小龙与防御塔，胜率变动 %s。", tsLabel, area, deltaStr)
		case ctx.hasDragon:
			return fmt.Sprintf("%s %s失利并让出小龙控制权，胜率变动 %s。", tsLabel, area, deltaStr)
		case ctx.hasTower:
			return fmt.Sprintf("%s 于%s防守失利丢失防御塔，胜率变动 %s。", tsLabel, area, deltaStr)
		case ctx.allyDeaths >= 2:
			return fmt.Sprintf("%s 于%s减员 %d 人并丢失地图节奏，胜率变动 %s。", tsLabel, area, ctx.allyDeaths, deltaStr)
		default:
			return fmt.Sprintf("%s 于%s局面失守，胜率从 %.1f%% 降至 %.1f%%（%s）。", tsLabel, area, ctx.beforeWp, ctx.afterWp, deltaStr)
		}
	}

	switch {
	case ctx.hasBaron:
		return fmt.Sprintf("%s 于%s赢下争夺并拿下男爵，胜率从 %.1f%% 升至 %.1f%%（%s）。", tsLabel, area, ctx.beforeWp, ctx.afterWp, deltaStr)
	case ctx.hasDragon && ctx.hasTower:
		return fmt.Sprintf("%s 完成跨图小龙与防御塔交换，胜率变动 %s。", tsLabel, deltaStr)
	case ctx.hasDragon:
		return fmt.Sprintf("%s 于%s建立优势并收下小龙，胜率变动 %s。", tsLabel, area, deltaStr)
	case ctx.hasTower:
		return fmt.Sprintf("%s 于%s打开突破口并拔除防御塔，胜率变动 %s。", tsLabel, area, deltaStr)
	default:
		return fmt.Sprintf("%s 于%s打赢关键窗口，胜率从 %.1f%% 升至 %.1f%%（%s）。", tsLabel, area, ctx.beforeWp, ctx.afterWp, deltaStr)
	}
}

func buildVectors(ctx pivotContext) []contracts.TacticalVector {
	baseX, baseY := blueFountainX, blueFountainY
	enemyBaseX, enemyBaseY := redFountainX, redFountainY
	if ctx.focalSide == "red" {
		baseX, baseY = redFountainX, redFountainY
		enemyBaseX, enemyBaseY = blueFountainX, blueFountainY
	}

	toX := clamp(ctx.cameraX, riftSafeMargin, riftMaxCoord-riftSafeMargin)
	toY := clamp(ctx.cameraY, riftSafeMargin, riftMaxCoord-riftSafeMargin)

	var fromX, fromY float64
	if ctx.hasFocalStart && dist(ctx.focalStartX, ctx.focalStartY, toX, toY) >= 900 {
		fromX = clamp(ctx.focalStartX, riftSafeMargin, riftMaxCoord-riftSafeMargin)
		fromY = clamp(ctx.focalStartY, riftSafeMargin, riftMaxCoord-riftSafeMargin)
	} else {
		fromX, fromY = stepToward(toX, toY, baseX, baseY, 1750)
	}
	toX, toY = ensureMinLen(fromX, fromY, toX, toY, 1200)

	var actualLabel, optimalLabel string
	var optToX, optToY float64

	if ctx.deltaWp < 0 {
		switch {
		case ctx.hasGrub && ctx.focalUnspentGold >= 1000:
			actualLabel = "实际：接巢虫"
			optimalLabel = "最优：回城/换龙"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2200)
		case ctx.hasGrub:
			actualLabel = "实际：接巢虫"
			optimalLabel = "最优：换小龙"
			optToX, optToY = stepToward(fromX, fromY, dragonPitX, dragonPitY, 2600)
		case ctx.hasHerald:
			actualLabel = "实际：接先锋"
			optimalLabel = "最优：换外塔"
			optToX, optToY = stepToward(fromX, fromY, dragonPitX, dragonPitY, 2400)
		case ctx.hasBaron:
			actualLabel = "实际：守大龙"
			optimalLabel = "最优：拉扯止损"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2300)
		case ctx.hasDragon:
			actualLabel = "实际：接小龙"
			optimalLabel = "最优：放龙保塔"
			optToX, optToY = stepToward(fromX, fromY, baronPitX, baronPitY, 2500)
		case ctx.earlyScuttle:
			actualLabel = "实际：争河蟹"
			optimalLabel = "最优：避蟹反刷"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2100)
		case ctx.nearBotLane && ctx.allyDeaths >= 2:
			actualLabel = "实际：强越下塔"
			optimalLabel = "最优：控线撤退"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2200)
		case ctx.hasTower:
			actualLabel = "实际：守塔强接"
			optimalLabel = "最优：放塔止损"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2300)
		case ctx.focalUnspentGold >= 1200:
			actualLabel = "实际：带金强接"
			optimalLabel = "最优：回城补装"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2300)
		case ctx.inEnemyJungle:
			actualLabel = "实际：野区冒进"
			optimalLabel = "最优：回撤保命"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2300)
		default:
			actualLabel = "实际：强接团"
			optimalLabel = "最优：后撤止损"
			optToX, optToY = stepToward(fromX, fromY, baseX, baseY, 2200)
		}
	} else {
		switch {
		case ctx.hasBaron:
			actualLabel = "实际：抢大龙"
			optimalLabel = "最优：转中推进"
			optToX, optToY = stepToward(toX, toY, enemyBaseX, enemyBaseY, 2600)
		case ctx.hasDragon && ctx.hasTower:
			actualLabel = "实际：控小龙"
			optimalLabel = "最优：换塔止盈"
			optToX, optToY = stepToward(toX, toY, enemyBaseX, enemyBaseY, 2400)
		case ctx.hasDragon:
			actualLabel = "实际：控小龙"
			optimalLabel = "最优：转中压制"
			optToX, optToY = stepToward(toX, toY, midCenterX, midCenterY, 2400)
		case ctx.hasHerald:
			actualLabel = "实际：拿先锋"
			optimalLabel = "最优：撞中一塔"
			optToX, optToY = stepToward(toX, toY, midCenterX, midCenterY, 2500)
		case ctx.hasGrub:
			actualLabel = "实际：收巢虫"
			optimalLabel = "最优：借势推塔"
			optToX, optToY = stepToward(toX, toY, enemyBaseX, enemyBaseY, 2300)
		case ctx.hasTower:
			actualLabel = "实际：推进拔塔"
			optimalLabel = "最优：控下一资源"
			optToX, optToY = stepToward(toX, toY, dragonPitX, dragonPitY, 2400)
		default:
			actualLabel = "实际：先手斩杀"
			optimalLabel = "最优：转资源"
			targetX, targetY := baronPitX, baronPitY
			if dist(toX, toY, dragonPitX, dragonPitY) < dist(toX, toY, baronPitX, baronPitY) {
				targetX, targetY = dragonPitX, dragonPitY
			}
			optToX, optToY = stepToward(toX, toY, targetX, targetY, 2400)
		}
	}

	optFromX, optFromY := fromX, fromY
	if ctx.deltaWp >= 0 {
		optFromX, optFromY = toX, toY
	}
	optToX, optToY = ensureMinLen(optFromX, optFromY, optToX, optToY, 1200)

	return []contracts.TacticalVector{
		{
			FromX:   round1(optFromX),
			FromY:   round1(optFromY),
			ToX:     round1(optToX),
			ToY:     round1(optToY),
			Kind:    "optimal",
			LabelCn: clampRunes(optimalLabel, maxLabelRunes),
		},
		{
			FromX:   round1(fromX),
			FromY:   round1(fromY),
			ToX:     round1(toX),
			ToY:     round1(toY),
			Kind:    "actual",
			LabelCn: clampRunes(actualLabel, maxLabelRunes),
		},
	}
}

func describeArea(ctx pivotContext) string {
	switch {
	case ctx.nearBaronPit && ctx.hasGrub:
		return "巢虫坑口"
	case ctx.nearBaronPit && ctx.hasHerald:
		return "先锋坑口"
	case ctx.nearBaronPit:
		return "大龙坑口"
	case ctx.nearDragonPit:
		return "小龙坑口"
	case ctx.nearBotLane:
		return "下路"
	case ctx.nearTopLane:
		return "上路"
	case ctx.nearMidLane:
		return "中路"
	case ctx.inEnemyJungle:
		return "敌方野区"
	default:
		return "河道"
	}
}

func nearestSampleIdx(samples []contracts.TimelineSample, targetSec int) int {
	best := 0
	bestDiff := math.Abs(float64(samples[0].TimestampSec - targetSec))
	for i := 1; i < len(samples); i++ {
		d := math.Abs(float64(samples[i].TimestampSec - targetSec))
		if d < bestDiff {
			best = i
			bestDiff = d
		}
	}
	return best
}

func findParticipant(s contracts.TimelineSample, participantID int) (contracts.ParticipantSample, bool) {
	for _, p := range s.Participants {
		if p.ParticipantId == participantID {
			return p, true
		}
	}
	return contracts.ParticipantSample{}, false
}

func focalDragonsDelta(before, after contracts.TimelineSample, focalSide string) int {
	if focalSide == "red" {
		return (after.RedDragons - before.RedDragons) - (after.BlueDragons - before.BlueDragons)
	}
	return (after.BlueDragons - before.BlueDragons) - (after.RedDragons - before.RedDragons)
}

func afterDragonsFor(s contracts.TimelineSample, side string) int {
	if side == "red" {
		return s.RedDragons
	}
	return s.BlueDragons
}

func focalGrubsDelta(before, after contracts.TimelineSample, focalSide string) int {
	if focalSide == "red" {
		return (after.RedGrubs - before.RedGrubs) - (after.BlueGrubs - before.BlueGrubs)
	}
	return (after.BlueGrubs - before.BlueGrubs) - (after.RedGrubs - before.RedGrubs)
}

func focalTowersDelta(before, after contracts.TimelineSample, focalSide string) int {
	if focalSide == "red" {
		return (after.RedTowers - before.RedTowers) - (after.BlueTowers - before.BlueTowers)
	}
	return (after.BlueTowers - before.BlueTowers) - (after.RedTowers - before.RedTowers)
}

func normalizeEventSide(rawSide string, actorID int, sideByID map[int]string) string {
	s := strings.ToLower(strings.TrimSpace(rawSide))
	if s == "blue" || s == "red" {
		return s
	}
	if mapped, ok := sideByID[actorID]; ok {
		return mapped
	}
	return ""
}

func nearAnyTimestamp(ts int, anchors []int, radius int) bool {
	for _, a := range anchors {
		diff := ts - a
		if diff < 0 {
			diff = -diff
		}
		if diff <= radius {
			return true
		}
	}
	return false
}

func isSeparated(ts int, chosen []pivotContext, minGap int) bool {
	for _, p := range chosen {
		diff := ts - p.timestampSec
		if diff < 0 {
			diff = -diff
		}
		if diff < minGap {
			return false
		}
	}
	return true
}

func isValidRiftCoord(x, y float64) bool {
	return !(x == 0 && y == 0) && x >= 0 && x <= riftMaxCoord && y >= 0 && y <= riftMaxCoord
}

func dist(x1, y1, x2, y2 float64) float64 {
	return math.Hypot(x2-x1, y2-y1)
}

func stepToward(x1, y1, x2, y2, step float64) (float64, float64) {
	d := dist(x1, y1, x2, y2)
	if d < 1e-3 {
		return clamp(x1+step, riftSafeMargin, riftMaxCoord-riftSafeMargin),
			clamp(y1, riftSafeMargin, riftMaxCoord-riftSafeMargin)
	}
	nx := x1 + (x2-x1)/d*step
	ny := y1 + (y2-y1)/d*step
	return clamp(nx, riftSafeMargin, riftMaxCoord-riftSafeMargin),
		clamp(ny, riftSafeMargin, riftMaxCoord-riftSafeMargin)
}

func ensureMinLen(x1, y1, x2, y2, minLen float64) (float64, float64) {
	if dist(x1, y1, x2, y2) >= minLen {
		return clamp(x2, riftSafeMargin, riftMaxCoord-riftSafeMargin),
			clamp(y2, riftSafeMargin, riftMaxCoord-riftSafeMargin)
	}
	dirX, dirY := midCenterX-x1, midCenterY-y1
	if math.Hypot(dirX, dirY) < 1e-3 {
		dirX, dirY = 1, 1
	}
	return stepToward(x1, y1, x1+dirX, y1+dirY, minLen)
}

func containsInt(slice []int, target int) bool {
	for _, v := range slice {
		if v == target {
			return true
		}
	}
	return false
}

func formatClock(sec int) string {
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func clampRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}
