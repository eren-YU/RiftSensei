package pivots

import (
	"fmt"
	"math"
	"strings"

	"riftsensei/internal/contracts"
)

const (
	counterfactualPreSec   = 10
	counterfactualPostSec  = 90
	counterfactualEvalSec  = 60
	counterfactualStepSec  = 10
	maxCounterfactualTitle = 18
	maxCounterfactualSum   = 38
)

// ComputeCounterfactual builds a deterministic 10s-step counterfactual win-probability
// branch over [max(0, ts-10) .. min(durationSec, ts+90)] branching cleanly off the real
// timeline at ts-10.
//
// For negative pivots (DeltaWp < 0), it models the optimal stop-loss/trade line
// recovering ~55%-75% of the negative gold & objective shock (with positive GoldSwing60s
// saved and positive RecoveredWp).
//
// For positive pivots (DeltaWp >= 0), it models the passive baseline that misses
// ~45%-65% of the gain (with positive GoldSwing60s earned over baseline and positive
// RecoveredWp representing the WP margin earned over passive play).
func ComputeCounterfactual(detail *contracts.MatchDetail, pivot contracts.PivotPoint) *contracts.CounterfactualBranch {
	if detail == nil || len(detail.Samples) == 0 {
		return nil
	}

	focalSide := normalizeSide(detail.Summary.Side)
	enemySide := oppositeSide(focalSide)
	samples := ensureWinProb(detail.Samples, focalSide)
	if len(samples) == 0 {
		return nil
	}

	durationSec := detail.Summary.DurationSec
	lastSampleTS := samples[len(samples)-1].TimestampSec
	if durationSec <= 0 || durationSec < lastSampleTS {
		durationSec = lastSampleTS
	}
	if durationSec < 0 {
		durationSec = 0
	}

	ts := pivot.TimestampSec
	if ts < 0 {
		ts = 0
	}
	if ts > durationSec {
		ts = durationSec
	}

	startSec := ts - counterfactualPreSec
	if startSec < 0 {
		startSec = 0
	}
	endSec := ts + counterfactualPostSec
	if endSec > durationSec {
		endSec = durationSec
	}
	evalSec := ts + counterfactualEvalSec
	if evalSec > durationSec {
		evalSec = durationSec
	}

	baseSample := interpolateSample(samples, startSec)
	afterSample := interpolateSample(samples, evalSec)
	actualBaseWp := interpolateWp(samples, startSec)
	actualWpAfter := round1(clamp(interpolateWp(samples, evalSec), minWinProb, maxWinProb))

	baseRelGold := focalGold(baseSample, focalSide) - focalGold(baseSample, enemySide)
	afterRelGold := focalGold(afterSample, focalSide) - focalGold(afterSample, enemySide)
	relGoldDelta := afterRelGold - baseRelGold

	headline := pivot.HeadlineCn
	var (
		optimalWpAfter float64
		recoveredWp    float64
		goldSwing60s   int
		titleCn        string
		summaryCn      string
	)

	if pivot.DeltaWp < 0 {
		shockMag := math.Max(actualBaseWp-actualWpAfter, math.Abs(pivot.DeltaWp)*0.8)
		if shockMag < 2.0 {
			shockMag = 2.0
		}

		// Target recovery fraction within 55%-75%, guided by objective/gold context.
		ratio := 0.63
		switch {
		case strings.Contains(headline, "千金") || strings.Contains(headline, "带金") || strings.Contains(headline, "巢虫"):
			ratio = 0.70
		case strings.Contains(headline, "大龙") || strings.Contains(headline, "男爵") || strings.Contains(headline, "远古"):
			ratio = 0.58
		case strings.Contains(headline, "小龙") || strings.Contains(headline, "先锋"):
			ratio = 0.65
		}

		// Evaluate physics-based counterfactual state via rawWinProb.
		cfSample := buildStopLossSample(baseSample, afterSample, focalSide, enemySide, ratio)
		cfRaw := rawWinProb(cfSample, focalSide, enemySide)
		physicsGain := cfRaw - rawWinProb(afterSample, focalSide, enemySide)

		minGain := shockMag * 0.55
		maxGain := shockMag * 0.75
		targetGain := clamp(physicsGain, minGain, maxGain)
		if physicsGain <= 0 {
			targetGain = shockMag * ratio
		}

		optimalWpAfter = round1(clamp(actualWpAfter+targetGain, minWinProb, maxWinProb))
		recoveredWp = round1(math.Max(0, optimalWpAfter-actualWpAfter))

		rawGoldSaved := int(math.Round(math.Max(0, float64(-relGoldDelta))*ratio))
		if rawGoldSaved < 950 {
			rawGoldSaved = int(math.Round(950 + math.Min(1450, shockMag*85)))
		}
		if rawGoldSaved > 2400 {
			rawGoldSaved = 2400
		}
		goldSwing60s = rawGoldSaved

		titleCn = buildStopLossTitle(headline)
		summaryCn = fmt.Sprintf("避战止损换发育，60s 少丢 %dg 与 %.1f%% 胜率", goldSwing60s, recoveredWp)
	} else {
		gainMag := math.Max(actualWpAfter-actualBaseWp, math.Abs(pivot.DeltaWp)*0.8)
		if gainMag < 2.0 {
			gainMag = 2.0
		}

		// Passive baseline misses 45%-65% of the play's upside.
		missRatio := 0.55
		switch {
		case strings.Contains(headline, "大龙") || strings.Contains(headline, "男爵") || strings.Contains(headline, "龙魂"):
			missRatio = 0.62
		case strings.Contains(headline, "塔") || strings.Contains(headline, "小龙"):
			missRatio = 0.52
		case strings.Contains(headline, "河蟹") || strings.Contains(headline, "抓单"):
			missRatio = 0.48
		}

		cfSample := buildPassiveBaselineSample(baseSample, afterSample, focalSide, enemySide, missRatio)
		cfRaw := rawWinProb(cfSample, focalSide, enemySide)
		physicsLoss := rawWinProb(afterSample, focalSide, enemySide) - cfRaw

		minMiss := gainMag * 0.45
		maxMiss := gainMag * 0.65
		targetMiss := clamp(physicsLoss, minMiss, maxMiss)
		if physicsLoss <= 0 {
			targetMiss = gainMag * missRatio
		}

		optimalWpAfter = round1(clamp(actualWpAfter-targetMiss, minWinProb, maxWinProb))
		recoveredWp = round1(math.Max(0, actualWpAfter-optimalWpAfter))

		rawGoldEarned := int(math.Round(math.Max(0, float64(relGoldDelta))*missRatio))
		if rawGoldEarned < 600 {
			rawGoldEarned = int(math.Round(600 + math.Min(1300, gainMag*72)))
		}
		if rawGoldEarned > 1900 {
			rawGoldEarned = 1900
		}
		goldSwing60s = rawGoldEarned

		titleCn = "基线对照：错过抓机会窗口"
		summaryCn = fmt.Sprintf("果断抓窗多赚 %dg，胜率领先基线 %.1f%%", goldSwing60s, recoveredWp)
	}

	targetOffsetAtEval := optimalWpAfter - actualWpAfter
	timestamps := buildCounterfactualTimestamps(startSec, endSec, counterfactualStepSec)
	points := make([]contracts.CounterfactualPoint, 0, len(timestamps))

	for _, t := range timestamps {
		actualT := interpolateWp(samples, t)
		var wpT float64
		switch {
		case t <= startSec:
			// Branch strictly from the exact actual WP at ts-10.
			wpT = round1(clamp(actualT, minWinProb, maxWinProb))
		case t <= ts:
			wpT = round1(clamp(actualT, minWinProb, maxWinProb))
		case t < evalSec:
			denom := float64(evalSec - ts)
			u := 1.0
			if denom > 0 {
				u = clamp(float64(t-ts)/denom, 0.0, 1.0)
			}
			ease := u * u * (3.0 - 2.0*u)
			wpT = round1(clamp(actualT+targetOffsetAtEval*ease, minWinProb, maxWinProb))
		case t == evalSec:
			wpT = optimalWpAfter
		default:
			tail := clamp(float64(t-evalSec)/30.0, 0.0, 1.0)
			decay := 1.0 - 0.12*tail
			wpT = round1(clamp(actualT+targetOffsetAtEval*decay, minWinProb, maxWinProb))
		}
		points = append(points, contracts.CounterfactualPoint{
			TimestampSec: t,
			WpPct:        wpT,
		})
	}

	return &contracts.CounterfactualBranch{
		TitleCn:        clampRunes(titleCn, maxCounterfactualTitle),
		SummaryCn:      clampRunes(summaryCn, maxCounterfactualSum),
		ActualWpAfter:  actualWpAfter,
		OptimalWpAfter: optimalWpAfter,
		RecoveredWp:    recoveredWp,
		GoldSwing60s:   goldSwing60s,
		Samples:        points,
	}
}

func buildStopLossTitle(headline string) string {
	switch {
	case strings.Contains(headline, "千金") || strings.Contains(headline, "带金"):
		return "最优止损：先回城补装避战"
	case strings.Contains(headline, "巢虫"):
		return "最优止损：放巢虫换发育"
	case strings.Contains(headline, "大龙") || strings.Contains(headline, "男爵"):
		return "最优止损：让龙拉扯保人"
	case strings.Contains(headline, "小龙") || strings.Contains(headline, "龙魂"):
		return "最优止损：放龙换塔止损"
	default:
		return "最优止损：放资源保发育"
	}
}

func buildStopLossSample(base, after contracts.TimelineSample, focalSide, enemySide string, ratio float64) contracts.TimelineSample {
	cf := after
	baseGoldDiff := focalGold(base, focalSide) - focalGold(base, enemySide)
	afterGoldDiff := focalGold(after, focalSide) - focalGold(after, enemySide)
	if afterGoldDiff < baseGoldDiff {
		reclaim := int(math.Round(float64(baseGoldDiff-afterGoldDiff) * ratio))
		if focalSide == "red" {
			cf.RedGold += reclaim
		} else {
			cf.BlueGold += reclaim
		}
	}
	// If enemy secured Baron inside the window, model mitigating the powerplay shock.
	if strings.EqualFold(strings.TrimSpace(after.BaronSide), enemySide) &&
		!strings.EqualFold(strings.TrimSpace(base.BaronSide), enemySide) {
		cf.BaronSide = ""
	}
	// Recover partial objective swing via cross-map trade.
	if focalTowers(after, focalSide)-focalTowers(base, focalSide) <
		focalTowers(after, enemySide)-focalTowers(base, enemySide) {
		if focalSide == "red" {
			cf.RedTowers++
		} else {
			cf.BlueTowers++
		}
	}
	return cf
}

func buildPassiveBaselineSample(base, after contracts.TimelineSample, focalSide, enemySide string, missRatio float64) contracts.TimelineSample {
	cf := after
	baseGoldDiff := focalGold(base, focalSide) - focalGold(base, enemySide)
	afterGoldDiff := focalGold(after, focalSide) - focalGold(after, enemySide)
	if afterGoldDiff > baseGoldDiff {
		giveBack := int(math.Round(float64(afterGoldDiff-baseGoldDiff) * missRatio))
		if focalSide == "red" {
			cf.RedGold -= giveBack
		} else {
			cf.BlueGold -= giveBack
		}
	}
	if strings.EqualFold(strings.TrimSpace(after.BaronSide), focalSide) &&
		!strings.EqualFold(strings.TrimSpace(base.BaronSide), focalSide) {
		cf.BaronSide = ""
	}
	if focalDragons(after, focalSide) > focalDragons(base, focalSide) {
		if focalSide == "red" {
			cf.RedDragons--
		} else {
			cf.BlueDragons--
		}
	}
	return cf
}

func buildCounterfactualTimestamps(startSec, endSec, stepSec int) []int {
	if endSec <= startSec {
		return []int{startSec}
	}
	if stepSec <= 0 {
		stepSec = 10
	}
	out := make([]int, 0, (endSec-startSec)/stepSec+2)
	for t := startSec; t <= endSec; t += stepSec {
		out = append(out, t)
	}
	if out[len(out)-1] < endSec {
		out = append(out, endSec)
	}
	return out
}

func interpolateWp(samples []contracts.TimelineSample, targetSec int) float64 {
	if len(samples) == 0 {
		return 50.0
	}
	if targetSec <= samples[0].TimestampSec {
		return samples[0].WpPct
	}
	last := samples[len(samples)-1]
	if targetSec >= last.TimestampSec {
		return last.WpPct
	}
	for i := 1; i < len(samples); i++ {
		prev, cur := samples[i-1], samples[i]
		if targetSec == cur.TimestampSec {
			return cur.WpPct
		}
		if targetSec < cur.TimestampSec {
			span := float64(cur.TimestampSec - prev.TimestampSec)
			if span <= 0 {
				return cur.WpPct
			}
			t := float64(targetSec-prev.TimestampSec) / span
			return prev.WpPct + (cur.WpPct-prev.WpPct)*t
		}
	}
	return last.WpPct
}

func interpolateSample(samples []contracts.TimelineSample, targetSec int) contracts.TimelineSample {
	if len(samples) == 0 {
		return contracts.TimelineSample{}
	}
	if targetSec <= samples[0].TimestampSec {
		return samples[0]
	}
	last := samples[len(samples)-1]
	if targetSec >= last.TimestampSec {
		return last
	}
	for i := 1; i < len(samples); i++ {
		prev, cur := samples[i-1], samples[i]
		if targetSec == cur.TimestampSec {
			return cur
		}
		if targetSec < cur.TimestampSec {
			span := float64(cur.TimestampSec - prev.TimestampSec)
			if span <= 0 {
				return cur
			}
			t := float64(targetSec-prev.TimestampSec) / span
			return contracts.TimelineSample{
				TimestampSec: targetSec,
				BlueGold:     int(math.Round(float64(prev.BlueGold) + float64(cur.BlueGold-prev.BlueGold)*t)),
				RedGold:      int(math.Round(float64(prev.RedGold) + float64(cur.RedGold-prev.RedGold)*t)),
				WpPct:        prev.WpPct + (cur.WpPct-prev.WpPct)*t,
				BlueTowers:   prev.BlueTowers,
				RedTowers:    prev.RedTowers,
				BlueDragons:  prev.BlueDragons,
				RedDragons:   prev.RedDragons,
				BlueGrubs:    prev.BlueGrubs,
				RedGrubs:     prev.RedGrubs,
				BaronSide:    prev.BaronSide,
			}
		}
	}
	return last
}

func focalGold(s contracts.TimelineSample, side string) int {
	if side == "red" {
		return s.RedGold
	}
	return s.BlueGold
}

func focalTowers(s contracts.TimelineSample, side string) int {
	if side == "red" {
		return s.RedTowers
	}
	return s.BlueTowers
}

func focalDragons(s contracts.TimelineSample, side string) int {
	if side == "red" {
		return s.RedDragons
	}
	return s.BlueDragons
}
