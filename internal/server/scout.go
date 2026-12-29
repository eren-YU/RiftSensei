package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"riftsensei/internal/contracts"
)

const errScoutLCUOffline = "请先启动并登录英雄联盟客户端"

// handleScoutSummoner handles GET /api/scout/summoner?name=<GameName#Tag>&limit=20.
// Strictly read-only: never persists scouted data into personal archives.
func (s *Server) handleScoutSummoner(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeJSONError(w, http.StatusBadRequest, "请输入召唤师名称（如 GameName#Tag）")
		return
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			if v > 50 {
				v = 50
			}
			limit = v
		}
	}

	connected, lcuClient, _, _ := s.currentLCU()
	if s.forceSandbox || !connected || lcuClient == nil {
		writeJSONError(w, http.StatusServiceUnavailable, errScoutLCUOffline)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	resp, err := lcuClient.ScoutSummoner(ctx, name, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if resp == nil {
		writeJSONError(w, http.StatusNotFound, "未找到该召唤师")
		return
	}
	if resp.Ranked == nil {
		resp.Ranked = []contracts.SummonerRankedEntry{}
	}
	if resp.Matches == nil {
		resp.Matches = []contracts.MatchSummary{}
	}
	for i := range resp.Matches {
		resp.Matches[i].Source = "scout"
	}

	writeJSON(w, http.StatusOK, resp)
}

// handleScoutMatchDetail handles GET /api/scout/matches/{matchId}?puuid=<puuid>&gameId=<gameId>.
// STRICT INVARIANT: Scouted matches MUST NEVER be inserted into s.matches, s.summaries,
// s.activeMatchID, or s.store so personal match history and Evolution stats stay 100% pure.
func (s *Server) handleScoutMatchDetail(w http.ResponseWriter, r *http.Request) {
	matchID := strings.TrimSpace(r.PathValue("matchId"))
	if matchID == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少 matchId")
		return
	}

	puuid := strings.TrimSpace(r.URL.Query().Get("puuid"))
	if puuid == "" {
		writeJSONError(w, http.StatusBadRequest, "缺少目标召唤师 puuid")
		return
	}

	var gameID int64
	if raw := strings.TrimSpace(r.URL.Query().Get("gameId")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			gameID = v
		}
	}
	if gameID == 0 {
		gameID = parseTrailingGameID(matchID)
	}

	connected, lcuClient, _, _ := s.currentLCU()
	if s.forceSandbox || !connected || lcuClient == nil {
		writeJSONError(w, http.StatusServiceUnavailable, errScoutLCUOffline)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()

	detail, err := lcuClient.GetScoutMatchDetail(ctx, puuid, gameID, matchID)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if detail == nil {
		writeJSONError(w, http.StatusNotFound, "未找到该对局详情")
		return
	}

	norm := s.prepareMatch(*detail)
	norm.Summary.Source = "scout"
	if norm.Summary.MatchId == "" {
		norm.Summary.MatchId = matchID
	}
	norm.AuditMarks = []contracts.RuleAuditMark{}
	writeJSON(w, http.StatusOK, norm)
}

func parseTrailingGameID(matchID string) int64 {
	idx := strings.LastIndex(matchID, "_")
	if idx < 0 || idx+1 >= len(matchID) {
		return 0
	}
	id, err := strconv.ParseInt(strings.TrimSpace(matchID[idx+1:]), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}
