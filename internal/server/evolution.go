package server

import (
	"math"
	"net/http"
	"sort"
	"strings"

	"riftsensei/internal/contracts"
	"riftsensei/internal/sandbox"
)

func (s *Server) handleGetEvolution(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.BuildEvolutionSummary())
}

// BuildEvolutionSummary aggregates spatial death hotspots, unspent-gold death leaks,
// GD@14 match trends, and tactical rule violation rates across real matches
// (gracefully falling back to sandbox matches when zero real matches exist).
func (s *Server) BuildEvolutionSummary() contracts.EvolutionSummary {
	prefs := s.currentPreferences()
	goldThreshold := prefs.UnspentGoldAlert
	if goldThreshold <= 0 {
		goldThreshold = 1200
	}

	s.mu.RLock()
	realSummaries := make([]contracts.MatchSummary, 0, len(s.summaries))
	sandboxSummaries := make([]contracts.MatchSummary, 0, 5)
	for _, sum := range s.summaries {
		if sandbox.IsSandboxMatch(sum) {
			sandboxSummaries = append(sandboxSummaries, sum)
		} else {
			realSummaries = append(realSummaries, sum)
		}
	}

	useSandbox := s.forceSandbox || len(realSummaries) == 0
	sourceMode := "live"
	targetSummaries := realSummaries
	if useSandbox {
		sourceMode = "sandbox"
		targetSummaries = sandboxSummaries
	} else if prefs.ShowSandboxMatches {
		targetSummaries = append(targetSummaries, sandboxSummaries...)
	}

	sortSummariesNewestFirst(targetSummaries)

	detailsByID := make(map[string]contracts.MatchDetail, len(targetSummaries))
	for _, sum := range targetSummaries {
		if d, ok := s.matches[sum.MatchId]; ok {
			detailsByID[sum.MatchId] = d
		}
	}
	s.mu.RUnlock()

	var allAudits map[string][]contracts.RuleAuditMark
	var allRules []contracts.TacticalRule
	if s.store != nil {
		allAudits = s.store.AllAudits()
		allRules = s.store.ListRules()
	}

	deaths := make([]contracts.EvolutionDeathPoint, 0, len(targetSummaries)*3)
	trends := make([]contracts.EvolutionMatchTrend, 0, len(targetSummaries))
	unauditedIDs := make([]string, 0)
	hydratedCount := 0
	pendingHydration := 0

	// Track per-rule stats strictly across the active target match pool.
	type ruleAcc struct {
		rule       contracts.TacticalRule
		evalCount  int
		passCount  int
		failCount  int
		outcomes   []bool
		violations []contracts.EvolutionViolationRef
	}
	ruleMap := make(map[string]*ruleAcc, len(allRules))
	ruleOrder := make([]string, 0, len(allRules))
	for _, r := range allRules {
		ruleMap[r.Id] = &ruleAcc{
			rule:       r,
			outcomes:   make([]bool, 0, 10),
			violations: make([]contracts.EvolutionViolationRef, 0, 6),
		}
		ruleOrder = append(ruleOrder, r.Id)
	}

	// Iterate oldest -> newest when building chronological outcomes, then sort trends newest-first or oldest-first cleanly.
	chronological := make([]contracts.MatchSummary, len(targetSummaries))
	copy(chronological, targetSummaries)
	for i, j := 0, len(chronological)-1; i < j; i, j = i+1, j-1 {
		chronological[i], chronological[j] = chronological[j], chronological[i]
	}

	for _, sum := range chronological {
		detail, hasDetail := detailsByID[sum.MatchId]
		isFullTimeline := hasDetail && !detail.Summary.RoflMetadataOnly && len(detail.Samples) > 0
		if isFullTimeline {
			hydratedCount++
		} else if !sum.RoflMetadataOnly {
			pendingHydration++
		}

		marks := allAudits[sum.MatchId]
		if len(marks) == 0 && hasDetail && len(detail.AuditMarks) > 0 {
			marks = detail.AuditMarks
		}
		audited := len(marks) > 0
		if !audited && isFullTimeline {
			unauditedIDs = append(unauditedIDs, sum.MatchId)
		}

		passCnt, failCnt := 0, 0
		for _, mk := range marks {
			if mk.Passed {
				passCnt++
			} else {
				failCnt++
			}
			acc, exists := ruleMap[mk.RuleId]
			if !exists && mk.RuleId != "" {
				acc = &ruleAcc{
					rule: contracts.TacticalRule{
						Id:      mk.RuleId,
						Title:   firstNonEmptyStr(mk.RuleTitle, mk.RuleId),
						Scope:   "全局",
						Enabled: true,
					},
					outcomes:   make([]bool, 0, 10),
					violations: make([]contracts.EvolutionViolationRef, 0, 6),
				}
				ruleMap[mk.RuleId] = acc
				ruleOrder = append(ruleOrder, mk.RuleId)
			}
			if acc != nil {
				acc.evalCount++
				if mk.Passed {
					acc.passCount++
				} else {
					acc.failCount++
					acc.violations = append(acc.violations, contracts.EvolutionViolationRef{
						MatchId:      sum.MatchId,
						ChampionCn:   sum.FocalChampionCn,
						TimestampSec: mk.TimestampSec,
						VerdictCn:    mk.VerdictCn,
					})
				}
				acc.outcomes = append(acc.outcomes, mk.Passed)
			}
		}

		focalRole := ""
		highGoldDeaths := 0
		if hasDetail {
			champByPID := make(map[int]string, len(detail.Participants))
			for _, p := range detail.Participants {
				champByPID[p.ParticipantId] = p.ChampionCn
				if p.ParticipantId == detail.Summary.FocalParticipantId || p.IsFocal {
					focalRole = p.Role
				}
			}

			focalPID := detail.Summary.FocalParticipantId
			if focalPID <= 0 {
				for _, p := range detail.Participants {
					if p.IsFocal {
						focalPID = p.ParticipantId
						break
					}
				}
			}

			if isFullTimeline && focalPID > 0 {
				for _, ev := range detail.Events {
					if !strings.EqualFold(ev.Type, "KILL") || ev.TargetId != focalPID {
						continue
					}
					if ev.X <= 0 && ev.Y <= 0 {
						continue
					}
					unspent := lookupUnspentBeforeDeath(detail.Samples, focalPID, ev.TimestampSec)
					if unspent >= goldThreshold {
						highGoldDeaths++
					}
					deaths = append(deaths, contracts.EvolutionDeathPoint{
						MatchId:            sum.MatchId,
						TimestampMs:        sum.TimestampMs,
						TimestampSec:       ev.TimestampSec,
						Side:               sum.Side,
						Role:               focalRole,
						ChampionKey:        sum.FocalChampionKey,
						ChampionCn:         sum.FocalChampionCn,
						OpponentChampionCn: sum.OpponentChampionCn,
						KillerChampionCn:   champByPID[ev.ActorId],
						X:                  ev.X,
						Y:                  ev.Y,
						UnspentGold:        unspent,
						Win:                sum.Win,
					})
				}
			}
		}

		trends = append(trends, contracts.EvolutionMatchTrend{
			MatchId:        sum.MatchId,
			TimestampMs:    sum.TimestampMs,
			ChampionKey:    sum.FocalChampionKey,
			ChampionCn:     sum.FocalChampionCn,
			OpponentCn:     sum.OpponentChampionCn,
			Side:           sum.Side,
			Role:           focalRole,
			Win:            sum.Win,
			Kills:          sum.Kills,
			Deaths:         sum.Deaths,
			Assists:        sum.Assists,
			GoldDiff14:     sum.GoldDiff14,
			DurationSec:    sum.DurationSec,
			HighGoldDeaths: highGoldDeaths,
			Audited:        audited,
			AuditPassCount: passCnt,
			AuditFailCount: failCnt,
		})
	}

	// Order unauditedMatchIds newest-first so batch backfill prioritizes latest games.
	for i, j := 0, len(unauditedIDs)-1; i < j; i, j = i+1, j-1 {
		unauditedIDs[i], unauditedIDs[j] = unauditedIDs[j], unauditedIDs[i]
	}

	ruleStats := make([]contracts.EvolutionRuleStat, 0, len(ruleOrder))
	for _, id := range ruleOrder {
		acc := ruleMap[id]
		if acc == nil {
			continue
		}
		outcomes := acc.outcomes
		if len(outcomes) > 10 {
			outcomes = outcomes[len(outcomes)-10:]
		}
		// Newest violations first, capped at 8.
		violations := acc.violations
		for i, j := 0, len(violations)-1; i < j; i, j = i+1, j-1 {
			violations[i], violations[j] = violations[j], violations[i]
		}
		if len(violations) > 8 {
			violations = violations[:8]
		}
		rate := 0
		if acc.evalCount > 0 {
			rate = int(math.Round(float64(acc.failCount) * 100.0 / float64(acc.evalCount)))
		}
		ruleStats = append(ruleStats, contracts.EvolutionRuleStat{
			RuleId:           acc.rule.Id,
			Title:            acc.rule.Title,
			Scope:            acc.rule.Scope,
			Enabled:          acc.rule.Enabled,
			EvaluatedCount:   acc.evalCount,
			PassCount:        acc.passCount,
			FailCount:        acc.failCount,
			ViolationRatePct: rate,
			RecentOutcomes:   outcomes,
			RecentViolations: violations,
		})
	}

	sort.SliceStable(ruleStats, func(i, j int) bool {
		if ruleStats[i].FailCount != ruleStats[j].FailCount {
			return ruleStats[i].FailCount > ruleStats[j].FailCount
		}
		if ruleStats[i].ViolationRatePct != ruleStats[j].ViolationRatePct {
			return ruleStats[i].ViolationRatePct > ruleStats[j].ViolationRatePct
		}
		return ruleStats[i].EvaluatedCount > ruleStats[j].EvaluatedCount
	})

	return contracts.EvolutionSummary{
		SourceMode:            sourceMode,
		TotalMatches:          len(targetSummaries),
		HydratedMatches:       hydratedCount,
		PendingHydrationCount: pendingHydration,
		UnauditedMatchIds:     unauditedIDs,
		UnspentGoldThreshold:  goldThreshold,
		Deaths:                deaths,
		Trends:                trends,
		RuleStats:             ruleStats,
	}
}

func lookupUnspentBeforeDeath(samples []contracts.TimelineSample, pid int, deathSec int) int {
	maxUnspent := 0
	for _, s := range samples {
		if s.TimestampSec < deathSec-20 || s.TimestampSec > deathSec+2 {
			continue
		}
		for _, p := range s.Participants {
			if p.ParticipantId == pid && p.UnspentGold > maxUnspent {
				maxUnspent = p.UnspentGold
			}
		}
	}
	return maxUnspent
}

func firstNonEmptyStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}
