package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"riftsensei/internal/contracts"
	"riftsensei/internal/pivots"
	"riftsensei/internal/riotclient"
	"riftsensei/internal/sandbox"
)

func TestV13CounterfactualLoadoutAndPracticeBrief(t *testing.T) {
	srv, st, h := newTestServer(t)

	// 1. Verify sandbox matches include full v1.3 spells/keystones/trinket/damage/ward lifecycle & counterfactuals.
	detail, ok := srv.GetMatch("HN10_2624121701")
	if !ok {
		t.Fatal("missing sandbox match HN10_2624121701")
	}
	if len(detail.Participants) != 10 {
		t.Fatalf("expected 10 participants, got %d", len(detail.Participants))
	}
	for _, p := range detail.Participants {
		if p.Spell1Id == 0 || p.Spell2Id == 0 || p.Spell1NameCn == "" || p.KeystoneNameCn == "" || p.TrinketItemId == 0 {
			t.Fatalf("participant %s missing loadout metadata: %+v", p.ChampionCn, p)
		}
		if p.DamageDealt <= 0 || p.DamageSharePct <= 0 || p.DamagePerGoldPct <= 0 || p.VisionScore <= 0 {
			t.Fatalf("participant %s missing combat metrics: %+v", p.ChampionCn, p)
		}
	}
	wardCount := 0
	for _, ev := range detail.Events {
		if ev.Type == "WARD" {
			wardCount++
			if ev.VisionRadius <= 0 || ev.ExpiresAtSec <= ev.TimestampSec || ev.WardType == "" {
				t.Fatalf("incomplete ward lifecycle event: %+v", ev)
			}
		}
	}
	if wardCount == 0 {
		t.Fatal("expected ward events in sandbox match")
	}
	for _, pv := range detail.Pivots {
		cf := pv.Counterfactual
		if cf == nil || len(cf.Samples) < 2 || cf.TitleCn == "" || cf.SummaryCn == "" {
			t.Fatalf("pivot #%d missing valid counterfactual: %+v", pv.Rank, cf)
		}
		for _, pt := range cf.Samples {
			if pt.WpPct < 3.0 || pt.WpPct > 97.0 {
				t.Fatalf("counterfactual wp out of bounds: %+v", pt)
			}
		}
	}

	// Ensure standalone ComputeCounterfactual works on raw sandbox fixture.
	rawSbx := sandbox.LoadSandboxMatches()
	cf := pivots.ComputeCounterfactual(&rawSbx[0], rawSbx[0].Pivots[0])
	if cf == nil || len(cf.Samples) == 0 {
		t.Fatal("expected non-empty counterfactual from pivots.ComputeCounterfactual")
	}

	// 2. Verify GET /api/evolution attaches zero-token PracticeBrief.
	_ = st.SaveAuditMarks("HN10_2624121701", []contracts.RuleAuditMark{
		{
			RuleId:       "rule-grub-recall",
			RuleTitle:    "巢虫前强制回城",
			Passed:       false,
			TimestampSec: 470,
			VerdictCn:    "07:50 携 1450g 未回城接团",
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/evolution", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/evolution status=%d body=%s", rec.Code, rec.Body.String())
	}
	var evo contracts.EvolutionSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &evo); err != nil {
		t.Fatalf("decode evolution: %v", err)
	}
	if evo.PracticeBrief == nil || evo.PracticeBrief.HeadlineCn == "" || evo.PracticeBrief.ActionCn == "" {
		t.Fatalf("expected non-empty practiceBrief, got %+v", evo.PracticeBrief)
	}
}

func TestV13ScoutEndpointsIsolatedFromPersonalHistory(t *testing.T) {
	// Offline sandbox mode returns 503 for scout summoner lookup and 400 when name is empty.
	_, _, h := newTestServer(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scout/summoner", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty scout query, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scout/summoner?name=Faker%23KR1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 offline scout response, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Online mock LCU + SGP client: scout match MUST NOT pollute personal ListMatchSummaries or archive.
	mockLCU := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lol-match-history/v1/games/999000111":
			_, _ = w.Write([]byte(`{"gameId":999000111,"platformId":"KR","queueId":420,"gameDuration":1500,"gameVersion":"16.24","participants":[{"participantId":1,"teamId":100,"puuid":"target-puuid-1","championId":103,"spell1Id":4,"spell2Id":14,"win":true,"stats":{"win":true,"kills":10,"deaths":1,"assists":7,"perk0":8112,"item6":3340,"totalDamageDealtToChampions":28000,"totalDamageTaken":12000,"visionScore":24,"goldEarned":14000}}]}`))
		case "/lol-match-history/v1/game-timelines/999000111":
			_, _ = w.Write([]byte(`{"frames":[{"timestamp":0,"participantFrames":{"1":{"participantId":1,"position":{"x":400,"y":400},"level":1,"totalGold":500,"currentGold":500}},"events":[]},{"timestamp":1500000,"participantFrames":{"1":{"participantId":1,"position":{"x":13000,"y":13000},"level":16,"totalGold":14000,"currentGold":400}},"events":[]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockLCU.Close()

	lcuClient := riotclient.NewClient(
		&riotclient.LCUAuth{BaseURL: mockLCU.URL, Token: "tok", Protocol: "http"},
		riotclient.WithLCUHTTPClient(mockLCU.Client()),
		riotclient.WithSGPBaseURL("http://127.0.0.1:1"),
	)

	srvLive, stLive, hLive := newTestServer(t, func(c *Config) {
		c.ForceSandbox = false
		c.LCUConnected = true
		c.LCUClient = lcuClient
	})
	beforeCount := len(srvLive.ListMatchSummaries())
	beforeArchive := stLive.CountMatches()

	rec = httptest.NewRecorder()
	hLive.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scout/matches/KR_999000111?puuid=target-puuid-1&gameId=999000111", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scout/matches status=%d body=%s", rec.Code, rec.Body.String())
	}
	var scouted contracts.MatchDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &scouted); err != nil {
		t.Fatalf("decode scout match: %v", err)
	}
	if scouted.Summary.Source != "scout" {
		t.Fatalf("expected scout source tag, got %+v", scouted.Summary)
	}
	if scouted.Participants[0].Spell1NameCn != "闪现" || scouted.Participants[0].KeystoneNameCn != "电刑" {
		t.Fatalf("expected decoded spells & keystone in scouted match: %+v", scouted.Participants[0])
	}
	if len(srvLive.ListMatchSummaries()) != beforeCount {
		t.Fatalf("scout match leaked into personal ListMatchSummaries (%d -> %d)", beforeCount, len(srvLive.ListMatchSummaries()))
	}
	if stLive.CountMatches() != beforeArchive {
		t.Fatalf("scout match leaked into disk archive (%d -> %d)", beforeArchive, stLive.CountMatches())
	}
}
