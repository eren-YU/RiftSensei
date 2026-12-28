package pivots

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"riftsensei/internal/contracts"
)

var bannedTerms = []string{
	"知行合一", "证据锚定", "Slop", "slop", "Playbook", "playbook",
	"闭环", "赋能", "抓手", "沉淀", "心智", "颗粒度", "底层逻辑", "方法论",
}

func TestComputeWinProbBoundsAndImmutability(t *testing.T) {
	input := []contracts.TimelineSample{
		{
			TimestampSec: 600,
			BlueGold:     80000,
			RedGold:      10000,
			BlueTowers:   11,
			RedTowers:    0,
			BlueDragons:  4,
			RedDragons:   0,
			BlueGrubs:    6,
			RedGrubs:     0,
			BaronSide:    "blue",
		},
		{
			TimestampSec: 1800,
			BlueGold:     10000,
			RedGold:      80000,
			BlueTowers:   0,
			RedTowers:    11,
			BlueDragons:  0,
			RedDragons:   4,
			BlueGrubs:    0,
			RedGrubs:     6,
			BaronSide:    "red",
		},
	}

	got := ComputeWinProb(input, "blue")
	if len(got) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(got))
	}
	if input[0].WpPct != 0 || input[1].WpPct != 0 {
		t.Fatalf("ComputeWinProb mutated input slice: %+v", input)
	}
	for i, s := range got {
		if s.WpPct < 3.0 || s.WpPct > 97.0 {
			t.Fatalf("sample %d wpPct out of [3.0,97.0]: %.2f", i, s.WpPct)
		}
	}
	if got[0].WpPct != 97.0 {
		t.Fatalf("expected capped high wpPct 97.0, got %.1f", got[0].WpPct)
	}
	if got[1].WpPct > 45.0 {
		t.Fatalf("expected steep drop on extreme red swing, got %.1f", got[1].WpPct)
	}

	// Verify empty input.
	if empty := ComputeWinProb(nil, "blue"); len(empty) != 0 {
		t.Fatalf("expected empty slice for nil input, got %d", len(empty))
	}
}

func TestComputeWinProbMonotonicityAndSymmetry(t *testing.T) {
	// Gold monotonicity (at identical timestamp).
	prevWP := -1.0
	for diff := -6000; diff <= 6000; diff += 1500 {
		s := []contracts.TimelineSample{
			{TimestampSec: 900, BlueGold: 25000 + diff, RedGold: 25000},
		}
		blue := ComputeWinProb(s, "blue")[0].WpPct
		red := ComputeWinProb(s, "red")[0].WpPct
		if blue <= prevWP {
			t.Fatalf("expected strictly increasing wpPct for gold diff %d: prev=%.1f curr=%.1f", diff, prevWP, blue)
		}
		if math.Abs((blue+red)-100.0) > 0.2 {
			t.Fatalf("expected blue+red≈100 symmetry for diff %d: blue=%.1f red=%.1f", diff, blue, red)
		}
		prevWP = blue
	}

	// Baron window monotonicity.
	enemyBaron := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BaronSide: "red"}}, "blue")[0].WpPct
	noBaron := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BaronSide: ""}}, "blue")[0].WpPct
	allyBaron := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BaronSide: "blue"}}, "blue")[0].WpPct
	if !(enemyBaron < noBaron && noBaron < allyBaron) {
		t.Fatalf("expected baron monotonicity: enemy=%.1f < none=%.1f < ally=%.1f", enemyBaron, noBaron, allyBaron)
	}

	// Dragons & Soul, Grubs, Towers monotonicity.
	d0 := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BlueDragons: 0}}, "blue")[0].WpPct
	d2 := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BlueDragons: 2}}, "blue")[0].WpPct
	d4 := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1500, BlueGold: 45000, RedGold: 45000, BlueDragons: 4}}, "blue")[0].WpPct
	if !(d0 < d2 && d2 < d4) {
		t.Fatalf("expected dragon/soul monotonicity: d0=%.1f < d2=%.1f < d4=%.1f", d0, d2, d4)
	}

	g0 := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 600, BlueGold: 18000, RedGold: 18000, BlueGrubs: 0, RedGrubs: 3}}, "blue")[0].WpPct
	g6 := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 600, BlueGold: 18000, RedGold: 18000, BlueGrubs: 6, RedGrubs: 0}}, "blue")[0].WpPct
	if !(g0 < g6) {
		t.Fatalf("expected grub monotonicity: g0=%.1f < g6=%.1f", g0, g6)
	}

	// Towers work identically whether expressed as destroyed-count or remaining-count.
	twAheadDestroyed := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1200, BlueGold: 35000, RedGold: 35000, BlueTowers: 3, RedTowers: 1}}, "blue")[0].WpPct
	twAheadRemaining := ComputeWinProb([]contracts.TimelineSample{{TimestampSec: 1200, BlueGold: 35000, RedGold: 35000, BlueTowers: 10, RedTowers: 8}}, "blue")[0].WpPct
	if twAheadDestroyed != twAheadRemaining || twAheadDestroyed <= 50.0 {
		t.Fatalf("expected consistent positive tower diff: destroyed=%.1f remaining=%.1f", twAheadDestroyed, twAheadRemaining)
	}
}

func TestDetectTopPivotsFullMatch(t *testing.T) {
	detail := buildSyntheticMatch("blue")
	pivots := DetectTopPivots(detail)

	if len(pivots) != 3 {
		t.Fatalf("expected 3 pivots, got %d", len(pivots))
	}

	for i, p := range pivots {
		if p.Rank != i+1 {
			t.Fatalf("pivot %d has unexpected rank %d", i, p.Rank)
		}
		if i > 0 && math.Abs(p.DeltaWp) > math.Abs(pivots[i-1].DeltaWp)+1e-6 {
			t.Fatalf("pivots not sorted by |deltaWp|: rank %d (%.1f) > rank %d (%.1f)",
				p.Rank, p.DeltaWp, pivots[i-1].Rank, pivots[i-1].DeltaWp)
		}
		for j := i + 1; j < len(pivots); j++ {
			gap := p.TimestampSec - pivots[j].TimestampSec
			if gap < 0 {
				gap = -gap
			}
			if gap < 60 {
				t.Fatalf("pivots %d (%ds) and %d (%ds) closer than 60s", p.Rank, p.TimestampSec, pivots[j].Rank, pivots[j].TimestampSec)
			}
		}

		if p.PreRollSec != 5 || p.RecommendedSpeed != 0.5 {
			t.Fatalf("pivot %d unexpected playback defaults: preRoll=%d speed=%.2f", p.Rank, p.PreRollSec, p.RecommendedSpeed)
		}
		if p.CameraX < 0 || p.CameraX > 15000 || p.CameraY < 0 || p.CameraY > 15000 {
			t.Fatalf("pivot %d camera out of bounds: (%.1f, %.1f)", p.Rank, p.CameraX, p.CameraY)
		}

		hLen := utf8.RuneCountInString(p.HeadlineCn)
		if hLen == 0 || hLen > 26 {
			t.Fatalf("pivot %d headlineCn rune count %d out of (0,26]: %q", p.Rank, hLen, p.HeadlineCn)
		}
		if strings.TrimSpace(p.DetailCn) == "" {
			t.Fatalf("pivot %d detailCn must be non-empty", p.Rank)
		}
		assertCleanCopy(t, p.HeadlineCn)
		assertCleanCopy(t, p.DetailCn)

		if len(p.Vectors) == 0 {
			t.Fatalf("pivot %d expected non-empty vectors", p.Rank)
		}
		var hasActual, hasOptimal bool
		for _, v := range p.Vectors {
			lLen := utf8.RuneCountInString(v.LabelCn)
			if lLen == 0 || lLen > 10 {
				t.Fatalf("pivot %d vector labelCn rune count %d out of (0,10]: %q", p.Rank, lLen, v.LabelCn)
			}
			assertCleanCopy(t, v.LabelCn)
			if v.Kind == "actual" {
				hasActual = true
			} else if v.Kind == "optimal" {
				hasOptimal = true
			} else {
				t.Fatalf("pivot %d unexpected vector kind %q", p.Rank, v.Kind)
			}
			if v.FromX < 0 || v.FromX > 15000 || v.FromY < 0 || v.FromY > 15000 ||
				v.ToX < 0 || v.ToX > 15000 || v.ToY < 0 || v.ToY > 15000 {
				t.Fatalf("pivot %d vector out of bounds: %+v", p.Rank, v)
			}
			if math.Hypot(v.ToX-v.FromX, v.ToY-v.FromY) < 100 {
				t.Fatalf("pivot %d vector is degenerate: %+v", p.Rank, v)
			}
		}
		if !hasActual || !hasOptimal {
			t.Fatalf("pivot %d vectors must contain both actual and optimal: %+v", p.Rank, p.Vectors)
		}
	}

	// Ensure both the 07:50 grub throw (negative) and 28:40 baron steal (positive) are caught.
	foundGrub := false
	foundBaron := false
	for _, p := range pivots {
		if p.TimestampSec >= 450 && p.TimestampSec <= 510 && p.DeltaWp < 0 {
			foundGrub = true
			if !strings.Contains(p.HeadlineCn, "巢虫") {
				t.Fatalf("expected grub headline at %ds, got %q", p.TimestampSec, p.HeadlineCn)
			}
		}
		if p.TimestampSec >= 1700 && p.TimestampSec <= 1740 && p.DeltaWp > 0 {
			foundBaron = true
			if !strings.Contains(p.HeadlineCn, "大龙") {
				t.Fatalf("expected baron headline at %ds, got %q", p.TimestampSec, p.HeadlineCn)
			}
		}
	}
	if !foundGrub || !foundBaron {
		t.Fatalf("expected both grub throw and baron steal pivots, got: %+v", pivots)
	}
}

func TestDetectTopPivotsEdgeCases(t *testing.T) {
	if got := DetectTopPivots(nil); len(got) != 0 {
		t.Fatalf("expected empty slice for nil match, got %d", len(got))
	}
	if got := DetectTopPivots(&contracts.MatchDetail{}); len(got) != 0 {
		t.Fatalf("expected empty slice for empty samples, got %d", len(got))
	}

	// Red-side focal match with no events still yields 3 separated pivots with clean copy.
	noEvents := buildSyntheticMatch("red")
	noEvents.Events = nil
	pivots := DetectTopPivots(noEvents)
	if len(pivots) != 3 {
		t.Fatalf("expected 3 pivots without events, got %d", len(pivots))
	}
	for _, p := range pivots {
		assertCleanCopy(t, p.HeadlineCn)
		assertCleanCopy(t, p.DetailCn)
		if utf8.RuneCountInString(p.HeadlineCn) > 26 {
			t.Fatalf("headline too long: %q", p.HeadlineCn)
		}
		if len(p.Vectors) == 0 {
			t.Fatalf("missing vectors on no-event pivot: %+v", p)
		}
		for _, v := range p.Vectors {
			if utf8.RuneCountInString(v.LabelCn) > 10 {
				t.Fatalf("label too long: %q", v.LabelCn)
			}
			assertCleanCopy(t, v.LabelCn)
		}
	}

	// Short 30s timeline can only emit 1 pivot (>=60s separation invariant).
	short := &contracts.MatchDetail{
		Summary: contracts.MatchSummary{Side: "blue", FocalParticipantId: 2},
		Samples: []contracts.TimelineSample{
			{TimestampSec: 0, BlueGold: 2500, RedGold: 2500},
			{TimestampSec: 30, BlueGold: 3000, RedGold: 2500},
		},
	}
	if got := DetectTopPivots(short); len(got) != 1 {
		t.Fatalf("expected 1 pivot on 30s match, got %d", len(got))
	}
}

func assertCleanCopy(t *testing.T, s string) {
	t.Helper()
	for _, term := range bannedTerms {
		if strings.Contains(s, term) {
			t.Fatalf("text contains banned jargon %q: %q", term, s)
		}
	}
	for _, r := range s {
		if r >= 0x1F300 {
			t.Fatalf("text contains emoji/symbol rune %U: %q", r, s)
		}
	}
}

func buildSyntheticMatch(focalSide string) *contracts.MatchDetail {
	duration := 1980
	samples := make([]contracts.TimelineSample, 0, duration/10+1)

	for tSec := 0; tSec <= duration; tSec += 10 {
		tMin := float64(tSec) / 60.0
		blueGold := int(2500 + 1850*tMin)
		redGold := int(2500 + 1850*tMin)
		blueTowers, redTowers := 0, 0
		blueDragons, redDragons := 0, 0
		blueGrubs, redGrubs := 0, 0
		baronSide := ""

		// 07:50 (470s) grub throw: blue dies holding 1380g, red takes 3 grubs & gold lead.
		if tSec >= 480 {
			redGold += 1600
			redGrubs = 3
		}
		// 15:20 (920s) cross-map dragon + bot tower trade for blue.
		if tSec >= 920 {
			blueGold += 1400
			blueDragons = 1
			blueTowers = 1
		}
		// 16:00-27:00 red gradually builds lead & takes towers/dragon (realistic cadence).
		if tSec >= 1100 {
			progress := math.Min(1.0, float64(tSec-1100)/480.0)
			redGold += int(1500 * progress)
		}
		if tSec >= 1260 {
			redTowers = 1
		}
		if tSec >= 1420 {
			redDragons = 1
		}
		if tSec >= 1560 {
			redTowers = 2
		}
		// 28:40 (1720s) Baron pit decisive steal & ace.
		if tSec >= 1720 {
			blueGold += 3800
			blueTowers += 2
			if tSec <= 1900 {
				baronSide = "blue"
			}
		}

		focalX, focalY := 7500.0, 7500.0
		unspent := 350
		alive := true
		switch {
		case tSec >= 450 && tSec <= 470:
			focalX, focalY = 5300, 9900
			unspent = 1380
		case tSec == 480:
			focalX, focalY = 4950, 10350
			unspent = 1380
			alive = false
		case tSec >= 900 && tSec <= 940:
			focalX, focalY = 9866, 4414
		case tSec >= 1700 && tSec <= 1740:
			focalX, focalY = 4950, 10350
		}

		samples = append(samples, contracts.TimelineSample{
			TimestampSec: tSec,
			BlueGold:     blueGold,
			RedGold:      redGold,
			BlueTowers:   blueTowers,
			RedTowers:    redTowers,
			BlueDragons:  blueDragons,
			RedDragons:   redDragons,
			BlueGrubs:    blueGrubs,
			RedGrubs:     redGrubs,
			BaronSide:    baronSide,
			Participants: []contracts.ParticipantSample{
				{
					ParticipantId: 2,
					X:             focalX,
					Y:             focalY,
					Level:         1 + tSec/120,
					TotalGold:     blueGold / 5,
					UnspentGold:   unspent,
					Cs:            tSec / 10,
					HpPct:         100,
					Alive:         alive,
				},
			},
		})
	}

	return &contracts.MatchDetail{
		Summary: contracts.MatchSummary{
			MatchId:            "HN10_2624121701",
			DurationSec:        duration,
			Win:                focalSide == "blue",
			Side:               focalSide,
			FocalParticipantId: 2,
		},
		Participants: []contracts.ParticipantInfo{
			{ParticipantId: 2, Side: focalSide, Role: "JUNGLE", ChampionKey: "Chogath", ChampionCn: "科加斯", IsFocal: true},
			{ParticipantId: 7, Side: oppositeSide(focalSide), Role: "JUNGLE", ChampionKey: "Nocturne", ChampionCn: "魔腾"},
		},
		Samples: ComputeWinProb(samples, focalSide),
		Events: []contracts.MatchEvent{
			{Id: "e1", TimestampSec: 470, Type: "CHAMPION_KILL", Side: "red", ActorId: 7, TargetId: 2, X: 4950, Y: 10350, LabelCn: "击杀科加斯"},
			{Id: "e2", TimestampSec: 480, Type: "VOIDGRUB_KILL", Side: "red", ActorId: 7, X: 4950, Y: 10350, LabelCn: "击杀巢虫"},
			{Id: "e3", TimestampSec: 920, Type: "DRAGON_KILL", Side: "blue", ActorId: 2, X: 9866, Y: 4414, LabelCn: "击杀小龙"},
			{Id: "e4", TimestampSec: 930, Type: "TOWER_KILL", Side: "blue", ActorId: 2, X: 13200, Y: 1600, LabelCn: "摧毁下一塔"},
			{Id: "e5", TimestampSec: 1720, Type: "BARON_KILL", Side: "blue", ActorId: 2, X: 4950, Y: 10350, LabelCn: "抢下男爵"},
			{Id: "e6", TimestampSec: 1725, Type: "CHAMPION_KILL", Side: "blue", ActorId: 2, TargetId: 7, X: 4950, Y: 10350, LabelCn: "击杀魔腾"},
		},
	}
}
