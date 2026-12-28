package sandbox

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"riftsensei/internal/contracts"
)

func TestLoadSandboxMatchesIntegrity(t *testing.T) {
	matches := LoadSandboxMatches()
	if len(matches) != 5 {
		t.Fatalf("expected 5 sandbox matches, got %d", len(matches))
	}

	expectedIDs := []string{
		"HN10_2624121701",
		"HN10_2624121702",
		"HN10_2624121703",
		"HN10_2624121704",
		"HN10_2624121705",
	}

	for i, m := range matches {
		if m.Summary.MatchId != expectedIDs[i] {
			t.Fatalf("match[%d].MatchId = %q, want %q", i, m.Summary.MatchId, expectedIDs[i])
		}
		if len(m.Participants) != 10 {
			t.Fatalf("%s: expected 10 participants, got %d", m.Summary.MatchId, len(m.Participants))
		}
		if m.AuditMarks == nil || len(m.AuditMarks) != 0 {
			t.Fatalf("%s: expected non-nil empty auditMarks slice, got %#v", m.Summary.MatchId, m.AuditMarks)
		}

		// Verify strict 10-second cadence from 0..durationSec.
		wantSamples := m.Summary.DurationSec/10 + 1
		if len(m.Samples) != wantSamples {
			t.Fatalf("%s: expected %d samples, got %d", m.Summary.MatchId, wantSamples, len(m.Samples))
		}
		for sIdx, s := range m.Samples {
			wantT := sIdx * 10
			if s.TimestampSec != wantT {
				t.Fatalf("%s: sample[%d].TimestampSec = %d, want %d", m.Summary.MatchId, sIdx, s.TimestampSec, wantT)
			}
			if s.WpPct < 3.0 || s.WpPct > 97.0 {
				t.Fatalf("%s: sample[%d].WpPct = %v out of [3, 97]", m.Summary.MatchId, sIdx, s.WpPct)
			}
			if len(s.Participants) != 10 {
				t.Fatalf("%s: sample[%d] expected 10 participant samples, got %d", m.Summary.MatchId, sIdx, len(s.Participants))
			}
			for _, ps := range s.Participants {
				if ps.X < 0 || ps.X > 15000 || ps.Y < 0 || ps.Y > 15000 {
					t.Fatalf("%s: t=%d p=%d coords (%.1f, %.1f) out of 0..15000 bounds", m.Summary.MatchId, s.TimestampSec, ps.ParticipantId, ps.X, ps.Y)
				}
				if ps.UnspentGold < 0 || ps.TotalGold < ps.UnspentGold {
					t.Fatalf("%s: t=%d p=%d invalid gold total=%d unspent=%d", m.Summary.MatchId, s.TimestampSec, ps.ParticipantId, ps.TotalGold, ps.UnspentGold)
				}
				isIntentionalLeak := m.Summary.MatchId == "HN10_2624121701" && ps.ParticipantId == 2 && s.TimestampSec >= 440 && s.TimestampSec <= 480
				if !isIntentionalLeak && ps.UnspentGold > 1150 {
					t.Fatalf("%s: t=%d p=%d unspentGold=%d exceeds realistic cap 1150", m.Summary.MatchId, s.TimestampSec, ps.ParticipantId, ps.UnspentGold)
				}
			}
		}

		// Verify itemEvents aligned inside duration.
		for _, p := range m.Participants {
			if len(p.ItemEvents) < 3 {
				t.Fatalf("%s: participant %d (%s) expected >=3 itemEvents, got %d", m.Summary.MatchId, p.ParticipantId, p.ChampionKey, len(p.ItemEvents))
			}
			for _, it := range p.ItemEvents {
				if it.TimestampSec < 0 || it.TimestampSec > m.Summary.DurationSec {
					t.Fatalf("%s: participant %d item %d timestamp %d out of bounds", m.Summary.MatchId, p.ParticipantId, it.ItemId, it.TimestampSec)
				}
				if it.ItemId <= 0 || it.ItemNameCn == "" || it.Cost <= 0 {
					t.Fatalf("%s: participant %d invalid itemEvent: %+v", m.Summary.MatchId, p.ParticipantId, it)
				}
				if it.TimestampSec > 900 && it.Cost < 900 {
					t.Fatalf("%s: participant %d (%s) late basic component %s (%dg) at t=%d", m.Summary.MatchId, p.ParticipantId, p.ChampionKey, it.ItemNameCn, it.Cost, it.TimestampSec)
				}
			}
		}

		// Verify 3 razor-sharp pivots with headlineCn <= 26 runes and actual+optimal vectors.
		bannedJargon := []string{"知行合一", "证据锚定", "Slop", "Playbook"}
		if len(m.Pivots) != 3 {
			t.Fatalf("%s: expected 3 pivots, got %d", m.Summary.MatchId, len(m.Pivots))
		}
		for _, pv := range m.Pivots {
			if n := utf8.RuneCountInString(pv.HeadlineCn); n == 0 || n > 26 {
				t.Fatalf("%s: pivot rank %d headline %q rune len %d exceeds 26", m.Summary.MatchId, pv.Rank, pv.HeadlineCn, n)
			}
			for _, bad := range bannedJargon {
				if strings.Contains(pv.HeadlineCn, bad) || strings.Contains(pv.DetailCn, bad) {
					t.Fatalf("%s: pivot rank %d contains banned jargon %q", m.Summary.MatchId, pv.Rank, bad)
				}
			}
			hasActual, hasOptimal := false, false
			for _, v := range pv.Vectors {
				if v.Kind == "actual" {
					hasActual = true
					if strings.Contains(v.LabelCn, "最优") {
						t.Fatalf("%s: pivot rank %d actual (red) vector has positive label %q", m.Summary.MatchId, pv.Rank, v.LabelCn)
					}
				}
				if v.Kind == "optimal" {
					hasOptimal = true
					if strings.Contains(v.LabelCn, "避雷") {
						t.Fatalf("%s: pivot rank %d optimal (emerald) vector has negative label %q", m.Summary.MatchId, pv.Rank, v.LabelCn)
					}
				}
				if n := utf8.RuneCountInString(v.LabelCn); n == 0 || n > 10 {
					t.Fatalf("%s: pivot rank %d vector label %q rune len %d exceeds 10", m.Summary.MatchId, pv.Rank, v.LabelCn, n)
				}
				vlen := math.Hypot(v.ToX-v.FromX, v.ToY-v.FromY)
				if vlen < 1600 {
					t.Fatalf("%s: pivot rank %d vector %q length %.1f < 1600", m.Summary.MatchId, pv.Rank, v.LabelCn, vlen)
				}
			}
			if !hasActual || !hasOptimal {
				t.Fatalf("%s: pivot rank %d must contain both actual and optimal vectors", m.Summary.MatchId, pv.Rank)
			}

			// Verify teamfight spread around pivot camera (no unreadable dogpile < 600u).
			sIdx := pv.TimestampSec / 10
			if sIdx >= 0 && sIdx < len(m.Samples) {
				ps := m.Samples[sIdx].Participants
				minDist := 1e9
				var pair [2]int
				for a := 0; a < len(ps); a++ {
					if math.Hypot(ps[a].X-pv.CameraX, ps[a].Y-pv.CameraY) > 2800 {
						continue
					}
					for b := a + 1; b < len(ps); b++ {
						if math.Hypot(ps[b].X-pv.CameraX, ps[b].Y-pv.CameraY) > 2800 {
							continue
						}
						d := math.Hypot(ps[a].X-ps[b].X, ps[a].Y-ps[b].Y)
						if d < minDist {
							minDist = d
							pair = [2]int{ps[a].ParticipantId, ps[b].ParticipantId}
						}
					}
				}
				if minDist < 600 {
					t.Fatalf("%s: pivot rank %d (t=%d) dogpile detected p=%d & p=%d dist=%.1f < 600", m.Summary.MatchId, pv.Rank, pv.TimestampSec, pair[0], pair[1], minDist)
				}
			}
		}

		// Verify team gold equals exact sum of participants' total gold and no NaNs.
		maxUnspent := 0
		for _, s := range m.Samples {
			sumB, sumR := 0, 0
			for idx, ps := range s.Participants {
				if math.IsNaN(ps.X) || math.IsNaN(ps.Y) || math.IsNaN(ps.HpPct) {
					t.Fatalf("%s: t=%d p=%d contains NaN", m.Summary.MatchId, s.TimestampSec, ps.ParticipantId)
				}
				isIntentionalLeak := m.Summary.MatchId == "HN10_2624121701" && ps.ParticipantId == 2 && s.TimestampSec >= 440 && s.TimestampSec <= 480
				if !isIntentionalLeak && ps.UnspentGold > maxUnspent {
					maxUnspent = ps.UnspentGold
				}
				if m.Participants[idx].Side == "blue" {
					sumB += ps.TotalGold
				} else {
					sumR += ps.TotalGold
				}
			}
			if sumB != s.BlueGold || sumR != s.RedGold {
				t.Fatalf("%s: t=%d team gold mismatch blue=%d/%d red=%d/%d", m.Summary.MatchId, s.TimestampSec, s.BlueGold, sumB, s.RedGold, sumR)
			}
		}

		blueKills, redKills := 0, 0
		for _, ev := range m.Events {
			if ev.Type == "KILL" {
				if ev.Side == "blue" {
					blueKills++
				} else {
					redKills++
				}
			}
		}
		if blueKills+redKills < 20 {
			t.Fatalf("%s: expected realistic SoloQ kill total >= 20, got %d (%d vs %d)", m.Summary.MatchId, blueKills+redKills, blueKills, redKills)
		}

		oppSide := "red"
		if m.Summary.Side == "red" {
			oppSide = "blue"
		}
		t.Logf("%s %s(%s) vs %s(%s) %ds win=%v score=%d-%d kda=%d/%d/%d gd14=%d maxUnspent=%d events=%d samples=%d",
			m.Summary.MatchId, m.Summary.FocalChampionKey, m.Summary.Side,
			m.Summary.OpponentChampionKey, oppSide,
			m.Summary.DurationSec, m.Summary.Win, blueKills, redKills,
			m.Summary.Kills, m.Summary.Deaths, m.Summary.Assists,
			m.Summary.GoldDiff14, maxUnspent, len(m.Events), len(m.Samples))
	}

	// Verify Match 1 Pivot 1 optimal emerald arc >= 2200u.
	m1 := matches[0]
	for _, v := range m1.Pivots[0].Vectors {
		if v.Kind == "optimal" {
			if l := math.Hypot(v.ToX-v.FromX, v.ToY-v.FromY); l < 2200 {
				t.Fatalf("match1 pivot1 optimal arc too short: %.1f < 2200", l)
			}
		}
	}

	// Verify Match 1 signature storytelling checkpoints: -2100g at 14m, 1380g unspent at 07:50, and drop after 08:35 recall.
	if math.Abs(float64(m1.Summary.GoldDiff14-(-2100))) > 5 {
		t.Fatalf("match1 GoldDiff14 = %d, want -2100 (±5)", m1.Summary.GoldDiff14)
	}
	var unspent470, unspent520 int
	for _, s := range m1.Samples {
		for _, ps := range s.Participants {
			if ps.ParticipantId == 2 {
				if s.TimestampSec == 470 {
					unspent470 = ps.UnspentGold
				}
				if s.TimestampSec == 520 {
					unspent520 = ps.UnspentGold
				}
			}
		}
	}
	if unspent470 != 1380 {
		t.Fatalf("match1 expected ChoGath unspentGold == 1380 at 07:50 (t=470), got %d", unspent470)
	}
	if unspent520 >= unspent470 {
		t.Fatalf("match1 expected ChoGath unspentGold to drop after 08:35 recall buy (t=470: %d -> t=520: %d)", unspent470, unspent520)
	}
	t.Logf("match1 ChoGath unspentGold: t=470 -> %d, t=520 (post-recall) -> %d", unspent470, unspent520)
}

func TestLoadSandboxMatchesDeterministic(t *testing.T) {
	a := LoadSandboxMatches()
	b := LoadSandboxMatches()
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("LoadSandboxMatches must be strictly deterministic across calls")
	}
}

func TestDumpSandboxJSON(t *testing.T) {
	raw, err := DumpSandboxJSON()
	if err != nil {
		t.Fatalf("DumpSandboxJSON failed: %v", err)
	}
	var decoded []contracts.MatchDetail
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("DumpSandboxJSON returned invalid JSON: %v", err)
	}
	if len(decoded) != 5 {
		t.Fatalf("expected 5 matches in dumped JSON, got %d", len(decoded))
	}
	if decoded[0].Summary.MatchId != "HN10_2624121701" {
		t.Fatalf("unexpected first match id %q", decoded[0].Summary.MatchId)
	}
}
