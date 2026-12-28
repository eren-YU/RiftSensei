package pivots

import (
	"math"
	"strings"

	"riftsensei/internal/contracts"
)

const (
	minWinProb = 3.0
	maxWinProb = 97.0
)

// ComputeWinProb calculates a smooth, calibrated Logistic win probability curve
// (bounded to 3.0..97.0) from the given focalSide perspective ("blue" or "red").
// It returns a new slice and does not mutate the caller's input.
func ComputeWinProb(samples []contracts.TimelineSample, focalSide string) []contracts.TimelineSample {
	if len(samples) == 0 {
		return []contracts.TimelineSample{}
	}

	side := normalizeSide(focalSide)
	enemySide := oppositeSide(side)
	out := make([]contracts.TimelineSample, len(samples))

	for i, s := range samples {
		cp := s
		if len(s.Participants) > 0 {
			cp.Participants = make([]contracts.ParticipantSample, len(s.Participants))
			copy(cp.Participants, s.Participants)
		}

		raw := rawWinProb(s, side, enemySide)
		if i == 0 {
			cp.WpPct = round1(clamp(raw, minWinProb, maxWinProb))
		} else {
			dt := float64(s.TimestampSec - samples[i-1].TimestampSec)
			if dt < 0 {
				dt = 0
			}
			// Time-aware causal EMA smooths jagged 10s ticks while preserving
			// sharp responsiveness to objective captures and Baron steals.
			alpha := 1.0 - math.Exp(-dt/12.0)
			alpha = clamp(alpha, 0.58, 0.92)
			smoothed := alpha*raw + (1.0-alpha)*out[i-1].WpPct
			cp.WpPct = round1(clamp(smoothed, minWinProb, maxWinProb))
		}
		out[i] = cp
	}

	return out
}

func rawWinProb(s contracts.TimelineSample, side, enemySide string) float64 {
	tMin := float64(s.TimestampSec) / 60.0
	if tMin < 0 {
		tMin = 0
	}

	focalGold, enemyGold := s.BlueGold, s.RedGold
	focalTowers, enemyTowers := s.BlueTowers, s.RedTowers
	focalDragons, enemyDragons := s.BlueDragons, s.RedDragons
	focalGrubs, enemyGrubs := s.BlueGrubs, s.RedGrubs
	if side == "red" {
		focalGold, enemyGold = s.RedGold, s.BlueGold
		focalTowers, enemyTowers = s.RedTowers, s.BlueTowers
		focalDragons, enemyDragons = s.RedDragons, s.BlueDragons
		focalGrubs, enemyGrubs = s.RedGrubs, s.BlueGrubs
	}

	// Time-scaled gold advantage: a 2k lead at 8:00 weighs far more than at 35:00.
	goldDiff := float64(focalGold - enemyGold)
	goldScale := 2200.0 + 160.0*math.Min(tMin, 40.0)
	goldTerm := goldDiff / goldScale

	// Tower diff works with identical sign under both destroyed-count (0->11)
	// and remaining-count (11->0) representations.
	towerDiff := float64(focalTowers - enemyTowers)
	towerWeight := 0.19 + 0.004*math.Min(tMin, 30.0)
	towerTerm := towerDiff * towerWeight

	// Dragons plus soul threshold pressure (3 = soul point, >=4 = soul secured).
	dragonDiff := float64(focalDragons - enemyDragons)
	dragonTerm := dragonDiff * 0.24
	if focalDragons >= 4 && enemyDragons < 4 {
		dragonTerm += 0.65
	} else if enemyDragons >= 4 && focalDragons < 4 {
		dragonTerm -= 0.65
	} else if focalDragons == 3 && enemyDragons <= 2 {
		dragonTerm += 0.12
	} else if enemyDragons == 3 && focalDragons <= 2 {
		dragonTerm -= 0.12
	}

	// Voidgrub siege control remains positively valued throughout the match,
	// tapering modestly in late game.
	grubDiff := float64(focalGrubs - enemyGrubs)
	grubWeight := 0.075 * (1.0 - 0.35*clamp((tMin-20.0)/20.0, 0.0, 1.0))
	grubTerm := grubDiff * grubWeight

	// Baron buff powerplay window.
	baronTerm := 0.0
	baronSide := strings.ToLower(strings.TrimSpace(s.BaronSide))
	switch baronSide {
	case side:
		baronTerm = 0.95
	case enemySide:
		baronTerm = -0.95
	}

	logit := goldTerm + towerTerm + dragonTerm + grubTerm + baronTerm
	prob := 100.0 / (1.0 + math.Exp(-logit))
	return clamp(prob, minWinProb, maxWinProb)
}

func normalizeSide(side string) string {
	if strings.EqualFold(strings.TrimSpace(side), "red") {
		return "red"
	}
	return "blue"
}

func oppositeSide(side string) string {
	if side == "red" {
		return "blue"
	}
	return "red"
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round1(v float64) float64 {
	return math.Round(v*10.0) / 10.0
}
