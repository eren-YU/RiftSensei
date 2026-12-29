package riotclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"

	"riftsensei/internal/contracts"
	"riftsensei/internal/gamedata"
)

type lcuRankedQueue struct {
	QueueType    string `json:"queueType"`
	Tier         string `json:"tier"`
	Division     string `json:"division"`
	LeaguePoints int    `json:"leaguePoints"`
	Wins         int    `json:"wins"`
	Losses       int    `json:"losses"`
}

type lcuRankedStats struct {
	QueueMap map[string]lcuRankedQueue `json:"queueMap"`
	Queues   []lcuRankedQueue          `json:"queues"`
}

// ScoutSummoner looks up an arbitrary summoner by Riot ID (GameName#TagLine) or legacy name
// using read-only LCU endpoints, attaches best-effort ranked stats, and fetches recent SGP matches.
func (c *Client) ScoutSummoner(ctx context.Context, riotID string, limit int) (*contracts.SummonerScoutResponse, error) {
	trimmed := strings.TrimSpace(riotID)
	if trimmed == "" {
		return nil, errors.New("请输入召唤师名称或 Riot ID")
	}
	if limit <= 0 {
		limit = 10
	} else if limit > 50 {
		limit = 50
	}

	target, err := c.lookupSummonerByRiotID(ctx, trimmed)
	if err != nil {
		return nil, err
	}
	if target == nil || strings.TrimSpace(target.PUUID) == "" {
		return nil, fmt.Errorf("未找到召唤师：%s", trimmed)
	}

	serverID := c.SgpServerID()
	if serverID == "" {
		_, _, _ = c.GetRegionLocale(ctx)
		serverID = c.SgpServerID()
	}

	ranked := c.fetchRankedEntries(ctx, target.PUUID)
	matches := make([]contracts.MatchSummary, 0)

	if c.canQuerySGP(ctx, serverID) {
		if resp, sgpErr := c.FetchSGPSummary(ctx, target.PUUID, 0, limit, ""); sgpErr == nil && resp != nil {
			for _, g := range resp.Games {
				sum, normErr := NormalizeSummary(g, target.PUUID, serverID)
				if normErr == nil && sum.GameId != 0 {
					sum.Source = "scout"
					matches = append(matches, sum)
				}
			}
		} else if sgpErr != nil && c.logger != nil {
			c.logger.Printf("riotclient: scout SGP SUMMARY failed for %s (%v)", target.PUUID, sgpErr)
		}
	}

	name := target.Name()
	if name == "" {
		name = trimmed
	}

	return &contracts.SummonerScoutResponse{
		Puuid:         target.PUUID,
		SummonerName:  name,
		SummonerLevel: target.SummonerLevel,
		ProfileIconId: target.ProfileIconID,
		SgpServerId:   serverID,
		Ranked:        ranked,
		Matches:       matches,
	}, nil
}

// GetScoutMatchDetail fetches and normalizes a scouted player's match detail with targetPuuid
// as the focal participant, reusing SGP DETAILS first with local LCU fallback.
func (c *Client) GetScoutMatchDetail(ctx context.Context, targetPuuid string, gameId int64, matchId string) (*contracts.MatchDetail, error) {
	puuid := strings.TrimSpace(targetPuuid)
	serverID := c.SgpServerID()
	if serverID == "" {
		_, _, _ = c.GetRegionLocale(ctx)
		serverID = c.SgpServerID()
	}

	resolvedMatchID := strings.TrimSpace(matchId)
	if resolvedMatchID == "" && gameId > 0 {
		resolvedMatchID = buildMatchID(serverID, gameId)
	}

	if resolvedMatchID != "" && c.canQuerySGP(ctx, serverID) {
		if rawDetail, err := c.FetchSGPGameDetails(ctx, resolvedMatchID); err == nil && len(rawDetail) > 0 {
			gameRaw, timelineRaw := splitSGPDetailsPayload(rawDetail)
			if detail, normErr := NormalizeSGPOrLCU(gameRaw, timelineRaw, puuid, serverID); normErr == nil {
				detail.Summary.Source = "scout"
				return detail, nil
			} else if c.logger != nil {
				c.logger.Printf("riotclient: scout SGP DETAILS normalize failed (%v), falling back to LCU", normErr)
			}
		} else if err != nil && c.logger != nil {
			c.logger.Printf("riotclient: scout SGP DETAILS failed (%v), falling back to LCU", err)
		}
	}

	if gameId <= 0 {
		gameId = parseGameIDFromMatchID(resolvedMatchID)
	}
	if gameId <= 0 {
		return nil, errors.New("valid gameId or matchId is required for scout match detail")
	}

	gameRaw, err := c.FetchLCUGame(ctx, gameId)
	if err != nil {
		return nil, fmt.Errorf("fetch LCU game %d: %w", gameId, err)
	}
	timelineRaw, err := c.FetchLCUTimeline(ctx, gameId)
	if err != nil {
		if c.logger != nil {
			c.logger.Printf("riotclient: scout LCU timeline %d unavailable (%v), normalizing game only", gameId, err)
		}
		timelineRaw = nil
	}

	detail, err := NormalizeSGPOrLCU(gameRaw, timelineRaw, puuid, serverID)
	if err != nil {
		return nil, fmt.Errorf("normalize scout match %d: %w", gameId, err)
	}
	detail.Summary.Source = "scout"
	return detail, nil
}

func (c *Client) lookupSummonerByRiotID(ctx context.Context, riotID string) (*Summoner, error) {
	var firstErr error
	if hash := strings.IndexByte(riotID, '#'); hash > 0 {
		gameName := strings.TrimSpace(riotID[:hash])
		tagLine := strings.TrimSpace(riotID[hash+1:])
		if gameName != "" && tagLine != "" {
			var s Summoner
			aliasPath := fmt.Sprintf("/lol-summoner/v1/alias/lookup?gameName=%s&tagLine=%s",
				url.QueryEscape(gameName),
				url.QueryEscape(tagLine),
			)
			if err := c.lcuGetJSON(ctx, aliasPath, &s); err == nil && strings.TrimSpace(s.PUUID) != "" {
				return &s, nil
			} else if err != nil {
				firstErr = err
			}
		}
	}

	var s Summoner
	legacyPath := fmt.Sprintf("/lol-summoner/v1/summoners?name=%s", url.QueryEscape(riotID))
	if err := c.lcuGetJSON(ctx, legacyPath, &s); err == nil && strings.TrimSpace(s.PUUID) != "" {
		return &s, nil
	} else if firstErr != nil {
		return nil, fmt.Errorf("alias lookup failed (%v); legacy lookup failed (%w)", firstErr, err)
	} else {
		return nil, err
	}
}

func (c *Client) fetchRankedEntries(ctx context.Context, puuid string) []contracts.SummonerRankedEntry {
	entries := make([]contracts.SummonerRankedEntry, 0, 2)
	var stats lcuRankedStats
	path := fmt.Sprintf("/lol-ranked/v1/ranked-stats/%s", url.PathEscape(puuid))
	if err := c.lcuGetJSON(ctx, path, &stats); err != nil {
		if c.logger != nil {
			c.logger.Printf("riotclient: ranked-stats unavailable for %s (%v)", puuid, err)
		}
		return entries
	}

	byQueue := make(map[string]lcuRankedQueue, 2)
	for k, q := range stats.QueueMap {
		if q.QueueType == "" {
			q.QueueType = k
		}
		byQueue[strings.ToUpper(strings.TrimSpace(q.QueueType))] = q
	}
	for _, q := range stats.Queues {
		qt := strings.ToUpper(strings.TrimSpace(q.QueueType))
		if qt == "" {
			continue
		}
		if _, exists := byQueue[qt]; !exists {
			byQueue[qt] = q
		}
	}

	orderedQueues := []struct {
		key   string
		qt    string
		label string
	}{
		{key: "RANKED_SOLO_5X5", qt: "RANKED_SOLO_5x5", label: "单双排"},
		{key: "RANKED_FLEX_SR", qt: "RANKED_FLEX_SR", label: "灵活组排"},
	}

	for _, meta := range orderedQueues {
		q, ok := byQueue[meta.key]
		if !ok {
			continue
		}
		tier := strings.ToUpper(strings.TrimSpace(q.Tier))
		if tier == "" || tier == "NONE" {
			tier = "UNRANKED"
		}
		division := strings.TrimSpace(q.Division)
		if strings.EqualFold(division, "NA") || tier == "UNRANKED" || tier == "MASTER" || tier == "GRANDMASTER" || tier == "CHALLENGER" {
			division = ""
		}
		total := q.Wins + q.Losses
		winRate := 0
		if total > 0 {
			winRate = int(math.Round(float64(q.Wins) / float64(total) * 100.0))
		}
		entries = append(entries, contracts.SummonerRankedEntry{
			QueueType:    meta.qt,
			QueueLabelCn: meta.label,
			Tier:         tier,
			TierCn:       gamedata.TranslateTierCn(tier),
			Division:     division,
			LeaguePoints: q.LeaguePoints,
			Wins:         q.Wins,
			Losses:       q.Losses,
			WinRatePct:   winRate,
		})
	}
	return entries
}
