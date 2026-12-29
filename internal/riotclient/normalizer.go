package riotclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"riftsensei/internal/contracts"
	"riftsensei/internal/gamedata"
)

const (
	blueBaseX = 400.0
	blueBaseY = 400.0
	redBaseX  = 14600.0
	redBaseY  = 14600.0
)

var queueNameByID = map[int]string{
	400:  "匹配征召",
	420:  "单双排位",
	430:  "匹配模式",
	440:  "灵活组排",
	450:  "大乱斗",
	480:  "迅捷模式",
	490:  "快速匹配",
	700:  "冠军杯赛",
	1700: "斗魂竞技场",
}

// Raw JSON shapes compatible with both Riot SGP (wrapped in `json`/`metadata` or `info`)
// and local LCU `/lol-match-history/v1/games/{id}` payloads.
type rawGameEnvelope struct {
	Metadata *struct {
		MatchID      string   `json:"matchId"`
		Participants []string `json:"participants"`
	} `json:"metadata"`
	JSON json.RawMessage `json:"json"`
	Info json.RawMessage `json:"info"`
}

type rawGame struct {
	GameID                int64                    `json:"gameId"`
	PlatformID            string                   `json:"platformId"`
	GameCreation          int64                    `json:"gameCreation"`
	GameStartTimestamp    int64                    `json:"gameStartTimestamp"`
	GameDuration          float64                  `json:"gameDuration"`
	GameVersion           string                   `json:"gameVersion"`
	QueueID               int                      `json:"queueId"`
	Participants          []rawParticipant         `json:"participants"`
	ParticipantIdentities []rawParticipantIdentity `json:"participantIdentities"`
}

type rawParticipantIdentity struct {
	ParticipantID int `json:"participantId"`
	Player        struct {
		PUUID        string `json:"puuid"`
		SummonerName string `json:"summonerName"`
		GameName     string `json:"gameName"`
		TagLine      string `json:"tagLine"`
	} `json:"player"`
}

type rawParticipant struct {
	ParticipantID               int    `json:"participantId"`
	TeamID                      int    `json:"teamId"`
	PUUID                       string `json:"puuid"`
	SummonerName                string `json:"summonerName"`
	RiotIDGameName              string `json:"riotIdGameName"`
	RiotIDTagline               string `json:"riotIdTagline"`
	ChampionID                  int    `json:"championId"`
	ChampionName                string `json:"championName"`
	TeamPosition                string `json:"teamPosition"`
	IndividualPosition          string `json:"individualPosition"`
	Lane                        string `json:"lane"`
	Win                         bool   `json:"win"`
	Kills                       int    `json:"kills"`
	Deaths                      int    `json:"deaths"`
	Assists                     int    `json:"assists"`
	GoldEarned                  int    `json:"goldEarned"`
	Spell1ID                    int    `json:"spell1Id"`
	Summoner1ID                 int    `json:"summoner1Id"`
	Spell2ID                    int    `json:"spell2Id"`
	Summoner2ID                 int    `json:"summoner2Id"`
	Item6                       int    `json:"item6"`
	TotalDamageDealtToChampions int    `json:"totalDamageDealtToChampions"`
	TotalDamageTaken            int    `json:"totalDamageTaken"`
	VisionScore                 int    `json:"visionScore"`
	Perks                       *struct {
		Styles []struct {
			Description string `json:"description"`
			Selections  []struct {
				Perk int `json:"perk"`
			} `json:"selections"`
		} `json:"styles"`
	} `json:"perks"`
	Timeline *struct {
		Lane string `json:"lane"`
		Role string `json:"role"`
	} `json:"timeline"`
	Stats *struct {
		Win                         bool `json:"win"`
		Kills                       int  `json:"kills"`
		Deaths                      int  `json:"deaths"`
		Assists                     int  `json:"assists"`
		Perk0                       int  `json:"perk0"`
		Item6                       int  `json:"item6"`
		TotalDamageDealtToChampions int  `json:"totalDamageDealtToChampions"`
		TotalDamageTaken            int  `json:"totalDamageTaken"`
		VisionScore                 int  `json:"visionScore"`
		GoldEarned                  int  `json:"goldEarned"`
	} `json:"stats"`
}

type rawTimeline struct {
	Frames []rawFrame `json:"frames"`
}

type rawFrame struct {
	Timestamp         int64                        `json:"timestamp"`
	ParticipantFrames map[string]rawParticipantFrame `json:"participantFrames"`
	Events            []rawEvent                   `json:"events"`
}

type rawParticipantFrame struct {
	ParticipantID       int `json:"participantId"`
	Position            *rawPosition `json:"position"`
	Level               int `json:"level"`
	TotalGold           int `json:"totalGold"`
	CurrentGold         int `json:"currentGold"`
	MinionsKilled       int `json:"minionsKilled"`
	JungleMinionsKilled int `json:"jungleMinionsKilled"`
	ChampionStats       *struct {
		Health    float64 `json:"health"`
		HealthMax float64 `json:"healthMax"`
	} `json:"championStats"`
}

type rawPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type rawEvent struct {
	Timestamp             int64        `json:"timestamp"`
	Type                  string       `json:"type"`
	KillerID              int          `json:"killerId"`
	VictimID              int          `json:"victimId"`
	ParticipantID         int          `json:"participantId"`
	CreatorID             int          `json:"creatorId"`
	TeamID                int          `json:"teamId"`
	KillerTeamID          int          `json:"killerTeamId"`
	AssistingParticipants []int        `json:"assistingParticipantIds"`
	Position              *rawPosition `json:"position"`
	BuildingType          string       `json:"buildingType"`
	TowerType             string       `json:"towerType"`
	LaneType              string       `json:"laneType"`
	MonsterType           string       `json:"monsterType"`
	MonsterSubType        string       `json:"monsterSubType"`
	ItemID                int          `json:"itemId"`
	BeforeID              int          `json:"beforeId"`
	AfterID               int          `json:"afterId"`
	WardType              string       `json:"wardType"`
}

// NormalizeSummary converts a single raw SGP SUMMARY or LCU match-history entry into contracts.MatchSummary.
func NormalizeSummary(raw json.RawMessage, focalPuuid, serverId string) (contracts.MatchSummary, error) {
	game, matchID, err := unwrapRawGame(raw)
	if err != nil {
		return contracts.MatchSummary{}, err
	}
	if game.GameID == 0 && matchID == "" {
		return contracts.MatchSummary{}, errors.New("game payload missing gameId")
	}
	if game.GameID == 0 {
		game.GameID = parseGameIDFromMatchID(matchID)
	}
	if matchID == "" {
		platform := game.PlatformID
		if platform == "" {
			platform = strings.TrimPrefix(strings.ToUpper(serverId), "TENCENT_")
		}
		if platform != "" && game.GameID > 0 {
			matchID = fmt.Sprintf("%s_%d", platform, game.GameID)
		} else {
			matchID = strconv.FormatInt(game.GameID, 10)
		}
	}

	participants := buildParticipantInfos(game, focalPuuid)
	focalIdx := findFocalParticipantIdx(participants)
	oppIdx := findOpponentIdx(participants, focalIdx)

	sum := contracts.MatchSummary{
		MatchId:     matchID,
		GameId:      game.GameID,
		QueueName:   queueLabel(game.QueueID),
		GameVersion: shortVersion(game.GameVersion),
		TimestampMs: gameTimestampMs(game),
		DurationSec: normalizeDurationSec(game.GameDuration),
		Source:      "live",
	}

	if focalIdx >= 0 && focalIdx < len(participants) {
		fp := participants[focalIdx]
		sum.FocalParticipantId = fp.ParticipantId
		sum.FocalChampionKey = fp.ChampionKey
		sum.FocalChampionCn = fp.ChampionCn
		sum.Side = fp.Side
		sum.Kills = fp.FinalKills
		sum.Deaths = fp.FinalDeaths
		sum.Assists = fp.FinalAssists
		for _, rp := range game.Participants {
			if rp.ParticipantID == fp.ParticipantId {
				if rp.Stats != nil {
					sum.Win = rp.Stats.Win
				} else {
					sum.Win = rp.Win
				}
				break
			}
		}
	}
	if oppIdx >= 0 && oppIdx < len(participants) {
		op := participants[oppIdx]
		sum.OpponentChampionKey = op.ChampionKey
		sum.OpponentChampionCn = op.ChampionCn
	}
	return sum, nil
}

// NormalizeSGPOrLCU converts raw SGP or LCU game + timeline JSON (typically 1-minute frames)
// into contracts.MatchDetail with smooth linear interpolation to 10-second TimelineSample points
// (`0, 10, 20, ..., durationSec`), plus extracted MatchEvent, ParticipantInfo, and ItemEvent data.
func NormalizeSGPOrLCU(gameRaw, timelineRaw json.RawMessage, focalPuuid string, serverId string) (*contracts.MatchDetail, error) {
	game, matchID, err := unwrapRawGame(gameRaw)
	if err != nil {
		return nil, fmt.Errorf("parse game payload: %w", err)
	}
	if game.GameID == 0 && matchID == "" {
		return nil, errors.New("game payload missing gameId")
	}
	if game.GameID == 0 {
		game.GameID = parseGameIDFromMatchID(matchID)
	}
	if matchID == "" {
		platform := game.PlatformID
		if platform == "" {
			platform = strings.TrimPrefix(strings.ToUpper(serverId), "TENCENT_")
		}
		if platform != "" && game.GameID > 0 {
			matchID = fmt.Sprintf("%s_%d", platform, game.GameID)
		} else {
			matchID = strconv.FormatInt(game.GameID, 10)
		}
	}

	tl, err := unwrapRawTimeline(timelineRaw)
	if err != nil {
		return nil, fmt.Errorf("parse timeline payload: %w", err)
	}

	participants := buildParticipantInfos(game, focalPuuid)
	sideByID := make(map[int]string, len(participants))
	partIdxByID := make(map[int]int, len(participants))
	for i, p := range participants {
		sideByID[p.ParticipantId] = p.Side
		partIdxByID[p.ParticipantId] = i
	}

	durationSec := normalizeDurationSec(game.GameDuration)
	if tl != nil && len(tl.Frames) > 0 {
		lastFrameSec := int(math.Round(float64(tl.Frames[len(tl.Frames)-1].Timestamp) / 1000.0))
		if durationSec <= 0 || lastFrameSec > durationSec {
			durationSec = lastFrameSec
		}
	}
	if durationSec < 0 {
		durationSec = 0
	}

	var events []contracts.MatchEvent
	var deathIntervals map[int][]deathSpan
	var itemEventsByID map[int][]contracts.ItemEvent
	var wardKills []wardKillRecord

	if tl != nil && len(tl.Frames) > 0 {
		events, deathIntervals, itemEventsByID, wardKills = extractTimelineEvents(tl, sideByID, participants, durationSec)
		for pid, items := range itemEventsByID {
			if idx, ok := partIdxByID[pid]; ok {
				participants[idx].ItemEvents = items
			}
		}
	}
	if events == nil {
		events = []contracts.MatchEvent{}
	}

	var samples []contracts.TimelineSample
	if tl != nil && len(tl.Frames) > 0 {
		samples = interpolateTimelineSamples(tl.Frames, durationSec, participants, sideByID, events, deathIntervals)
		snapZeroCoordWards(events, samples)
	} else {
		samples = []contracts.TimelineSample{}
	}
	if len(wardKills) > 0 {
		applyWardKills(events, wardKills)
	}

	focalIdx := findFocalParticipantIdx(participants)
	oppIdx := findOpponentIdx(participants, focalIdx)

	summary := contracts.MatchSummary{
		MatchId:     matchID,
		GameId:      game.GameID,
		QueueName:   queueLabel(game.QueueID),
		GameVersion: shortVersion(game.GameVersion),
		TimestampMs: gameTimestampMs(game),
		DurationSec: durationSec,
		PivotCount:  0,
		Source:      "live",
	}
	if focalIdx >= 0 && focalIdx < len(participants) {
		fp := participants[focalIdx]
		summary.FocalParticipantId = fp.ParticipantId
		summary.FocalChampionKey = fp.ChampionKey
		summary.FocalChampionCn = fp.ChampionCn
		summary.Side = fp.Side
		summary.Kills = fp.FinalKills
		summary.Deaths = fp.FinalDeaths
		summary.Assists = fp.FinalAssists
		for _, rp := range game.Participants {
			if rp.ParticipantID == fp.ParticipantId {
				if rp.Stats != nil {
					summary.Win = rp.Stats.Win
				} else {
					summary.Win = rp.Win
				}
				break
			}
		}
		if oppIdx >= 0 && oppIdx < len(participants) {
			op := participants[oppIdx]
			summary.OpponentChampionKey = op.ChampionKey
			summary.OpponentChampionCn = op.ChampionCn
			summary.GoldDiff14 = computeGoldDiffAt(samples, fp.ParticipantId, op.ParticipantId, 840)
		}
	}

	return &contracts.MatchDetail{
		Summary:      summary,
		Participants: participants,
		Samples:      samples,
		Events:       events,
		Pivots:       []contracts.PivotPoint{},
		AuditMarks:   []contracts.RuleAuditMark{},
	}, nil
}

type deathSpan struct {
	startSec float64
	endSec   float64
	x        float64
	y        float64
}

func unwrapRawGame(raw json.RawMessage) (*rawGame, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, "", errors.New("empty game json")
	}
	var env rawGameEnvelope
	_ = json.Unmarshal(raw, &env)

	payload := raw
	var matchID string
	if env.Metadata != nil {
		matchID = env.Metadata.MatchID
	}
	if len(env.JSON) > 0 && string(env.JSON) != "null" {
		payload = env.JSON
	} else if len(env.Info) > 0 && string(env.Info) != "null" {
		payload = env.Info
	}

	var g rawGame
	if err := json.Unmarshal(payload, &g); err != nil {
		return nil, "", err
	}
	return &g, matchID, nil
}

func unwrapRawTimeline(raw json.RawMessage) (*rawTimeline, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var env rawGameEnvelope
	_ = json.Unmarshal(raw, &env)

	payload := raw
	if len(env.JSON) > 0 && string(env.JSON) != "null" {
		payload = env.JSON
	} else if len(env.Info) > 0 && string(env.Info) != "null" {
		payload = env.Info
	}

	var tl rawTimeline
	if err := json.Unmarshal(payload, &tl); err != nil {
		return nil, err
	}
	sort.Slice(tl.Frames, func(i, j int) bool {
		return tl.Frames[i].Timestamp < tl.Frames[j].Timestamp
	})
	return &tl, nil
}

func buildParticipantInfos(game *rawGame, focalPuuid string) []contracts.ParticipantInfo {
	identByID := make(map[int]rawParticipantIdentity, len(game.ParticipantIdentities))
	for _, id := range game.ParticipantIdentities {
		identByID[id.ParticipantID] = id
	}

	out := make([]contracts.ParticipantInfo, 0, len(game.Participants))
	hasFocal := false
	focalLower := strings.ToLower(strings.TrimSpace(focalPuuid))

	for i, rp := range game.Participants {
		pid := rp.ParticipantID
		if pid == 0 {
			pid = i + 1
		}
		side := "blue"
		if rp.TeamID == 200 || (rp.TeamID == 0 && i >= 5) {
			side = "red"
		}

		puuid := rp.PUUID
		name := rp.RiotIDGameName
		if name != "" && rp.RiotIDTagline != "" {
			name = name + "#" + rp.RiotIDTagline
		}
		if name == "" {
			name = rp.SummonerName
		}
		if ident, ok := identByID[pid]; ok {
			if puuid == "" {
				puuid = ident.Player.PUUID
			}
			if name == "" {
				if ident.Player.GameName != "" {
					name = ident.Player.GameName
					if ident.Player.TagLine != "" {
						name += "#" + ident.Player.TagLine
					}
				} else {
					name = ident.Player.SummonerName
				}
			}
		}

		champKey, champCn := resolveChampion(rp.ChampionID, rp.ChampionName)
		role := normalizeRole(rp.TeamPosition, rp.IndividualPosition, rp.Lane, rp.Timeline, i%5)

		kills, deaths, assists := rp.Kills, rp.Deaths, rp.Assists
		if rp.Stats != nil {
			kills, deaths, assists = rp.Stats.Kills, rp.Stats.Deaths, rp.Stats.Assists
		}

		spell1 := firstPosInt(rp.Summoner1ID, rp.Spell1ID)
		spell2 := firstPosInt(rp.Summoner2ID, rp.Spell2ID)
		spell1Name, _ := gamedata.LookupSummonerSpell(spell1)
		spell2Name, _ := gamedata.LookupSummonerSpell(spell2)

		keystone := extractKeystoneID(rp)
		keystoneName := gamedata.LookupKeystone(keystone)

		trinket := rp.Item6
		if trinket == 0 && rp.Stats != nil {
			trinket = rp.Stats.Item6
		}
		trinketName := gamedata.LookupTrinket(trinket)

		dmgDealt := rp.TotalDamageDealtToChampions
		if dmgDealt == 0 && rp.Stats != nil {
			dmgDealt = rp.Stats.TotalDamageDealtToChampions
		}
		dmgTaken := rp.TotalDamageTaken
		if dmgTaken == 0 && rp.Stats != nil {
			dmgTaken = rp.Stats.TotalDamageTaken
		}
		vision := rp.VisionScore
		if vision == 0 && rp.Stats != nil {
			vision = rp.Stats.VisionScore
		}
		finalGold := rp.GoldEarned
		if finalGold == 0 && rp.Stats != nil {
			finalGold = rp.Stats.GoldEarned
		}

		isFocal := focalLower != "" && strings.ToLower(strings.TrimSpace(puuid)) == focalLower
		if isFocal {
			hasFocal = true
		}

		out = append(out, contracts.ParticipantInfo{
			ParticipantId:  pid,
			Side:           side,
			Role:           role,
			SummonerName:   name,
			ChampionKey:    champKey,
			ChampionCn:     champCn,
			ChampionId:     rp.ChampionID,
			IsFocal:        isFocal,
			FinalKills:     kills,
			FinalDeaths:    deaths,
			FinalAssists:   assists,
			ItemEvents:     []contracts.ItemEvent{},
			Spell1Id:       spell1,
			Spell2Id:       spell2,
			Spell1NameCn:   spell1Name,
			Spell2NameCn:   spell2Name,
			KeystoneId:     keystone,
			KeystoneNameCn: keystoneName,
			TrinketItemId:  trinket,
			TrinketNameCn:  trinketName,
			DamageDealt:    dmgDealt,
			DamageTaken:    dmgTaken,
			VisionScore:    vision,
			FinalGold:      finalGold,
		})
	}

	populateCombatRatios(out)

	if !hasFocal && len(out) > 0 {
		out[0].IsFocal = true
	}
	return out
}

func extractKeystoneID(rp rawParticipant) int {
	if rp.Perks != nil {
		for _, st := range rp.Perks.Styles {
			if strings.EqualFold(st.Description, "primaryStyle") && len(st.Selections) > 0 && st.Selections[0].Perk > 0 {
				return st.Selections[0].Perk
			}
		}
		for _, st := range rp.Perks.Styles {
			if len(st.Selections) > 0 && st.Selections[0].Perk > 0 {
				return st.Selections[0].Perk
			}
		}
	}
	if rp.Stats != nil && rp.Stats.Perk0 > 0 {
		return rp.Stats.Perk0
	}
	return 0
}

func populateCombatRatios(participants []contracts.ParticipantInfo) {
	var blueDmg, redDmg int
	for _, p := range participants {
		if p.Side == "blue" {
			blueDmg += p.DamageDealt
		} else if p.Side == "red" {
			redDmg += p.DamageDealt
		}
	}
	for i := range participants {
		teamDmg := blueDmg
		if participants[i].Side == "red" {
			teamDmg = redDmg
		}
		if teamDmg > 0 && participants[i].DamageDealt > 0 {
			participants[i].DamageSharePct = math.Round(float64(participants[i].DamageDealt)/float64(teamDmg)*1000.0) / 10.0
		}
		if participants[i].DamageDealt > 0 {
			denom := participants[i].FinalGold
			if denom < 1 {
				denom = 1
			}
			participants[i].DamagePerGoldPct = math.Round(float64(participants[i].DamageDealt)/float64(denom)*1000.0) / 10.0
		}
	}
}

func firstPosInt(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func resolveChampion(champID int, rawName string) (key, cn string) {
	if meta, ok := gamedata.LookupChampionByID(champID); ok {
		return meta.Key, meta.NameCn
	}
	trimmed := strings.TrimSpace(rawName)
	if trimmed != "" {
		if meta, ok := gamedata.LookupChampionByKey(trimmed); ok {
			return meta.Key, meta.NameCn
		}
		norm := gamedata.NormalizeChampionKey(trimmed)
		if norm != "" {
			return norm, trimmed
		}
		return trimmed, trimmed
	}
	fallback := fmt.Sprintf("Champ%d", champID)
	return fallback, fallback
}

func normalizeRole(teamPos, indivPos, lane string, tl *struct {
	Lane string `json:"lane"`
	Role string `json:"role"`
}, fallbackIdx int) string {
	for _, candidate := range []string{teamPos, indivPos, lane} {
		switch strings.ToUpper(strings.TrimSpace(candidate)) {
		case "TOP":
			return "TOP"
		case "JUNGLE":
			return "JUNGLE"
		case "MIDDLE", "MID":
			return "MIDDLE"
		case "BOTTOM", "BOT", "ADC":
			return "BOTTOM"
		case "UTILITY", "SUPPORT", "SUP":
			return "UTILITY"
		}
	}
	if tl != nil {
		switch strings.ToUpper(strings.TrimSpace(tl.Lane)) {
		case "TOP":
			return "TOP"
		case "JUNGLE":
			return "JUNGLE"
		case "MIDDLE", "MID":
			return "MIDDLE"
		case "BOTTOM", "BOT":
			if strings.Contains(strings.ToUpper(tl.Role), "SUPPORT") {
				return "UTILITY"
			}
			return "BOTTOM"
		}
	}
	defaults := []string{"TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY"}
	if fallbackIdx >= 0 && fallbackIdx < len(defaults) {
		return defaults[fallbackIdx]
	}
	return "MIDDLE"
}

type wardKillRecord struct {
	tsSec      int
	killerSide string
	wardType   string // normalized, or "" if unknown
	x          float64
	y          float64
}

func normalizeWardType(raw string) (wardType, label string, visionRadius float64) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "CONTROL_WARD", "VISION_WARD":
		return "CONTROL_WARD", "真眼", 900
	case "BLUE_TRINKET":
		return "BLUE_TRINKET", "远见守卫", 500
	case "SIGHT_WARD":
		return "SIGHT_WARD", "假眼", 900
	default:
		return "YELLOW_TRINKET", "饰品眼", 900
	}
}

func extractTimelineEvents(tl *rawTimeline, sideByID map[int]string, participants []contracts.ParticipantInfo, durationSec int) (
	events []contracts.MatchEvent,
	deaths map[int][]deathSpan,
	itemsByID map[int][]contracts.ItemEvent,
	wardKills []wardKillRecord,
) {
	events = make([]contracts.MatchEvent, 0, 64)
	deaths = make(map[int][]deathSpan)
	itemsByID = make(map[int][]contracts.ItemEvent)
	wardKills = make([]wardKillRecord, 0, 16)

	champByID := make(map[int]string, len(participants))
	for _, p := range participants {
		champByID[p.ParticipantId] = p.ChampionCn
	}

	evSeq := 0
	nextID := func(prefix string, tsSec int) string {
		evSeq++
		return fmt.Sprintf("%s_%d_%d", prefix, tsSec, evSeq)
	}

	// Track approximate levels from participantFrames so respawn estimation matches LoL pacing.
	lastLevelByID := make(map[int]int)

	for _, frame := range tl.Frames {
		for k, pf := range frame.ParticipantFrames {
			pid := pf.ParticipantID
			if pid == 0 {
				pid, _ = strconv.Atoi(k)
			}
			if pid > 0 && pf.Level > 0 {
				lastLevelByID[pid] = pf.Level
			}
		}

		for _, ev := range frame.Events {
			tsSec := int(math.Round(float64(ev.Timestamp) / 1000.0))
			if tsSec < 0 {
				tsSec = 0
			}
			x, y := 0.0, 0.0
			if ev.Position != nil {
				x, y = ev.Position.X, ev.Position.Y
			}

			switch ev.Type {
			case "CHAMPION_KILL":
				killerSide := sideByID[ev.KillerID]
				if killerSide == "" {
					if victimSide := sideByID[ev.VictimID]; victimSide != "" {
						killerSide = oppositeSide(victimSide)
					}
				}
				killerName := champByID[ev.KillerID]
				victimName := champByID[ev.VictimID]
				label := "击杀"
				if killerName != "" && victimName != "" {
					label = fmt.Sprintf("%s 击杀 %s", killerName, victimName)
				}
				events = append(events, contracts.MatchEvent{
					Id:           nextID("kill", tsSec),
					TimestampSec: tsSec,
					Type:         "KILL",
					Side:         killerSide,
					ActorId:      ev.KillerID,
					TargetId:     ev.VictimID,
					Assisters:    ev.AssistingParticipants,
					X:            x,
					Y:            y,
					LabelCn:      label,
				})
				if ev.VictimID > 0 {
					lvl := lastLevelByID[ev.VictimID]
					if lvl < 1 {
						lvl = 1 + tsSec/120
					}
					respawn := estimateRespawnSec(lvl, tsSec)
					deaths[ev.VictimID] = append(deaths[ev.VictimID], deathSpan{
						startSec: float64(ev.Timestamp) / 1000.0,
						endSec:   float64(ev.Timestamp)/1000.0 + respawn,
						x:        x,
						y:        y,
					})
				}

			case "BUILDING_KILL":
				if ev.BuildingType != "" && ev.BuildingType != "TOWER_BUILDING" {
					continue
				}
				// Riot API sets teamId to the team that LOST the building.
				takerSide := sideByID[ev.KillerID]
				if ev.TeamID == 100 {
					takerSide = "red"
				} else if ev.TeamID == 200 {
					takerSide = "blue"
				}
				label := "摧毁防御塔"
				if takerSide == "blue" {
					label = "蓝方推塔"
				} else if takerSide == "red" {
					label = "红方推塔"
				}
				events = append(events, contracts.MatchEvent{
					Id:           nextID("tower", tsSec),
					TimestampSec: tsSec,
					Type:         "TOWER",
					Side:         takerSide,
					ActorId:      ev.KillerID,
					X:            x,
					Y:            y,
					LabelCn:      label,
				})

			case "ELITE_MONSTER_KILL":
				side := sideByID[ev.KillerID]
				if side == "" {
					if ev.KillerTeamID == 100 {
						side = "blue"
					} else if ev.KillerTeamID == 200 {
						side = "red"
					}
				}
				evType, label := classifyMonster(ev.MonsterType, side)
				if evType != "" {
					events = append(events, contracts.MatchEvent{
						Id:           nextID(strings.ToLower(evType), tsSec),
						TimestampSec: tsSec,
						Type:         evType,
						Side:         side,
						ActorId:      ev.KillerID,
						X:            x,
						Y:            y,
						LabelCn:      label,
					})
				}

			case "WARD_PLACED":
				actor := ev.CreatorID
				if actor == 0 {
					actor = ev.ParticipantID
				}
				wardType, wardLabel, radius := normalizeWardType(ev.WardType)
				expiresAt := tsSec + 90
				switch wardType {
				case "CONTROL_WARD":
					expiresAt = durationSec + 60
				case "BLUE_TRINKET":
					expiresAt = tsSec + 60
				}
				events = append(events, contracts.MatchEvent{
					Id:           nextID("ward", tsSec),
					TimestampSec: tsSec,
					Type:         "WARD",
					Side:         sideByID[actor],
					ActorId:      actor,
					X:            x,
					Y:            y,
					LabelCn:      wardLabel,
					WardType:     wardType,
					ExpiresAtSec: expiresAt,
					VisionRadius: radius,
				})

			case "WARD_KILL":
				killer := ev.KillerID
				if killer == 0 {
					killer = ev.ParticipantID
				}
				normType := ""
				rawWT := strings.ToUpper(strings.TrimSpace(ev.WardType))
				if rawWT != "" && rawWT != "UNDEFINED" {
					normType, _, _ = normalizeWardType(rawWT)
				}
				wardKills = append(wardKills, wardKillRecord{
					tsSec:      tsSec,
					killerSide: sideByID[killer],
					wardType:   normType,
					x:          x,
					y:          y,
				})

			case "ITEM_PURCHASED":
				if ev.ParticipantID <= 0 || ev.ItemID <= 0 {
					continue
				}
				name, cost := resolveItem(ev.ItemID)
				itemsByID[ev.ParticipantID] = append(itemsByID[ev.ParticipantID], contracts.ItemEvent{
					TimestampSec: tsSec,
					ItemId:       ev.ItemID,
					ItemNameCn:   name,
					Cost:         cost,
				})

			case "ITEM_UNDO":
				if ev.ParticipantID <= 0 || ev.BeforeID <= 0 {
					continue
				}
				list := itemsByID[ev.ParticipantID]
				for i := len(list) - 1; i >= 0; i-- {
					if list[i].ItemId == ev.BeforeID {
						itemsByID[ev.ParticipantID] = append(list[:i], list[i+1:]...)
						break
					}
				}
			}
		}
	}

	sort.SliceStable(events, func(i, j int) bool {
		return events[i].TimestampSec < events[j].TimestampSec
	})
	return events, deaths, itemsByID, wardKills
}

func snapZeroCoordWards(events []contracts.MatchEvent, samples []contracts.TimelineSample) {
	if len(samples) == 0 {
		return
	}
	for i := range events {
		if events[i].Type != "WARD" || (events[i].X != 0 || events[i].Y != 0) || events[i].ActorId <= 0 {
			continue
		}
		targetSec := events[i].TimestampSec
		best := samples[0]
		bestDist := absInt(best.TimestampSec - targetSec)
		for _, s := range samples[1:] {
			if d := absInt(s.TimestampSec - targetSec); d < bestDist {
				best = s
				bestDist = d
			}
		}
		for _, ps := range best.Participants {
			if ps.ParticipantId == events[i].ActorId {
				events[i].X = ps.X
				events[i].Y = ps.Y
				break
			}
		}
	}
}

func applyWardKills(events []contracts.MatchEvent, wardKills []wardKillRecord) {
	sort.SliceStable(wardKills, func(i, j int) bool {
		return wardKills[i].tsSec < wardKills[j].tsSec
	})
	for _, wk := range wardKills {
		enemySide := oppositeSide(wk.killerSide)
		hasKillCoords := wk.x != 0 || wk.y != 0
		bestIdx := -1
		bestDist := math.MaxFloat64
		bestTs := -1

		for i := range events {
			ev := &events[i]
			if ev.Type != "WARD" {
				continue
			}
			if ev.TimestampSec > wk.tsSec || ev.ExpiresAtSec <= wk.tsSec {
				continue
			}
			if enemySide != "" && ev.Side != "" && ev.Side != enemySide {
				continue
			}
			hasWardCoords := ev.X != 0 || ev.Y != 0
			if hasKillCoords && hasWardCoords {
				dist := math.Hypot(ev.X-wk.x, ev.Y-wk.y)
				if dist <= 550.0 && (dist < bestDist || (dist == bestDist && ev.TimestampSec > bestTs)) {
					bestIdx = i
					bestDist = dist
					bestTs = ev.TimestampSec
				}
			} else {
				// Fallback when either side lacks coordinates: match by wardType (if specified)
				// and prefer the most recently placed active enemy ward.
				if wk.wardType != "" && ev.WardType != wk.wardType {
					continue
				}
				if ev.TimestampSec >= bestTs {
					bestIdx = i
					bestTs = ev.TimestampSec
				}
			}
		}
		if bestIdx >= 0 {
			events[bestIdx].ExpiresAtSec = wk.tsSec
		}
	}
}

func interpolateTimelineSamples(
	frames []rawFrame,
	durationSec int,
	participants []contracts.ParticipantInfo,
	sideByID map[int]string,
	events []contracts.MatchEvent,
	deathIntervals map[int][]deathSpan,
) []contracts.TimelineSample {
	frameTimes := make([]float64, len(frames))
	frameStates := make([]map[int]contracts.ParticipantSample, len(frames))

	for i, f := range frames {
		frameTimes[i] = float64(f.Timestamp) / 1000.0
		m := make(map[int]contracts.ParticipantSample, len(participants))
		for k, pf := range f.ParticipantFrames {
			pid := pf.ParticipantID
			if pid == 0 {
				pid, _ = strconv.Atoi(k)
			}
			if pid <= 0 {
				continue
			}
			side := sideByID[pid]
			bx, by := blueBaseX, blueBaseY
			if side == "red" {
				bx, by = redBaseX, redBaseY
			}
			x, y := bx, by
			if pf.Position != nil {
				x, y = pf.Position.X, pf.Position.Y
			}
			lvl := pf.Level
			if lvl < 1 {
				lvl = 1
			}
			hpPct := 100.0
			if pf.ChampionStats != nil && pf.ChampionStats.HealthMax > 0 {
				hpPct = clamp((pf.ChampionStats.Health/pf.ChampionStats.HealthMax)*100.0, 0, 100)
			}
			m[pid] = contracts.ParticipantSample{
				ParticipantId: pid,
				X:             x,
				Y:             y,
				Level:         lvl,
				TotalGold:     pf.TotalGold,
				UnspentGold:   pf.CurrentGold,
				Cs:            pf.MinionsKilled + pf.JungleMinionsKilled,
				HpPct:         hpPct,
				Alive:         true,
			}
		}
		frameStates[i] = m
	}

	// Build event-anchored & terrain-aware spatial tracks so champions visit kills/wards/objectives
	// and curve around solid jungle walls between sparse 60s LCU/SGP frames.
	anchorTracks := BuildEventAnchors(frames, events, participants, sideByID, deathIntervals)

	// Build exact 10s sample timestamps: 0, 10, 20, ..., durationSec.
	timestamps := make([]int, 0, durationSec/10+2)
	for t := 0; t <= durationSec; t += 10 {
		timestamps = append(timestamps, t)
	}
	if len(timestamps) == 0 || timestamps[len(timestamps)-1] != durationSec {
		timestamps = append(timestamps, durationSec)
	}

	samples := make([]contracts.TimelineSample, 0, len(timestamps))
	evIdx := 0
	blueTowers, redTowers := 11, 11
	blueDragons, redDragons := 0, 0
	blueGrubs, redGrubs := 0, 0
	baronSide := ""
	baronExpireSec := -1

	for _, tSec := range timestamps {
		t := float64(tSec)

		// Advance cumulative objective state up to tSec.
		for evIdx < len(events) && events[evIdx].TimestampSec <= tSec {
			ev := events[evIdx]
			switch ev.Type {
			case "TOWER":
				if ev.Side == "blue" && redTowers > 0 {
					redTowers--
				} else if ev.Side == "red" && blueTowers > 0 {
					blueTowers--
				}
			case "DRAGON":
				if ev.Side == "blue" {
					blueDragons++
				} else if ev.Side == "red" {
					redDragons++
				}
			case "GRUB":
				if ev.Side == "blue" {
					blueGrubs++
				} else if ev.Side == "red" {
					redGrubs++
				}
			case "BARON":
				baronSide = ev.Side
				baronExpireSec = ev.TimestampSec + 180
			}
			evIdx++
		}
		activeBaron := ""
		if baronSide != "" && tSec < baronExpireSec {
			activeBaron = baronSide
		}

		// Locate surrounding raw frames [lo, hi].
		hi := sort.Search(len(frameTimes), func(i int) bool {
			return frameTimes[i] >= t
		})
		lo := hi - 1
		if hi == 0 {
			lo, hi = 0, 0
		} else if hi >= len(frameTimes) {
			lo, hi = len(frameTimes)-1, len(frameTimes)-1
		}

		alpha := 0.0
		if hi != lo && frameTimes[hi] > frameTimes[lo] {
			alpha = clamp((t-frameTimes[lo])/(frameTimes[hi]-frameTimes[lo]), 0, 1)
		}

		ps := make([]contracts.ParticipantSample, 0, len(participants))
		blueGold, redGold := 0, 0

		for _, p := range participants {
			pid := p.ParticipantId
			s0, ok0 := frameStates[lo][pid]
			s1, ok1 := frameStates[hi][pid]
			if !ok0 && !ok1 {
				bx, by := blueBaseX, blueBaseY
				if p.Side == "red" {
					bx, by = redBaseX, redBaseY
				}
				s0 = contracts.ParticipantSample{ParticipantId: pid, X: bx, Y: by, Level: 1, HpPct: 100, Alive: true}
				s1 = s0
			} else if !ok0 {
				s0 = s1
			} else if !ok1 {
				s1 = s0
			}

			sx, sy := lerp(s0.X, s1.X, alpha), lerp(s0.Y, s1.Y, alpha)
			if tx, ty, ok := SampleTrajectory(anchorTracks[pid], t); ok {
				sx, sy = tx, ty
			}

			sample := contracts.ParticipantSample{
				ParticipantId: pid,
				X:             sx,
				Y:             sy,
				Level:         int(math.Round(lerp(float64(s0.Level), float64(s1.Level), alpha))),
				TotalGold:     int(math.Round(lerp(float64(s0.TotalGold), float64(s1.TotalGold), alpha))),
				UnspentGold:   int(math.Round(lerp(float64(s0.UnspentGold), float64(s1.UnspentGold), alpha))),
				Cs:            int(math.Round(lerp(float64(s0.Cs), float64(s1.Cs), alpha))),
				HpPct:         clamp(lerp(s0.HpPct, s1.HpPct, alpha), 0, 100),
				Alive:         true,
			}
			if sample.Level < 1 {
				sample.Level = 1
			}

			// Hold corpse at death spot instead of interpolating dead champions to fountain.
			for _, d := range deathIntervals[pid] {
				if t >= d.startSec && t < d.endSec {
					sample.Alive = false
					sample.HpPct = 0
					if d.x > 0 || d.y > 0 {
						sample.X = d.x
						sample.Y = d.y
					}
					break
				}
			}

			// Clamp to Summoner's Rift coordinate space.
			sample.X = clamp(sample.X, 0, 15000)
			sample.Y = clamp(sample.Y, 0, 15000)

			if p.Side == "blue" {
				blueGold += sample.TotalGold
			} else {
				redGold += sample.TotalGold
			}
			ps = append(ps, sample)
		}

		wp := estimateBlueWP(tSec, blueGold-redGold, blueTowers-redTowers, blueDragons-redDragons, blueGrubs-redGrubs, activeBaron)

		samples = append(samples, contracts.TimelineSample{
			TimestampSec: tSec,
			BlueGold:     blueGold,
			RedGold:      redGold,
			WpPct:        math.Round(wp*10) / 10,
			BlueTowers:   blueTowers,
			RedTowers:    redTowers,
			BlueDragons:  blueDragons,
			RedDragons:   redDragons,
			BlueGrubs:    blueGrubs,
			RedGrubs:     redGrubs,
			BaronSide:    activeBaron,
			Participants: ps,
		})
	}

	return samples
}

func estimateBlueWP(tSec, goldDiff, towerDiff, dragonDiff, grubDiff int, baronSide string) float64 {
	// Time-decayed logistic baseline (smoothly refined later by internal/pivots.ComputeWinProb).
	scale := 3000.0 + float64(tSec)*1.6
	z := float64(goldDiff)/scale +
		float64(towerDiff)*0.16 +
		float64(dragonDiff)*0.22 +
		float64(grubDiff)*0.07
	if baronSide == "blue" {
		z += 0.55
	} else if baronSide == "red" {
		z -= 0.55
	}
	wp := 100.0 / (1.0 + math.Exp(-z))
	return clamp(wp, 3.0, 97.0)
}

func estimateRespawnSec(level, matchSec int) float64 {
	base := 10.0 + float64(level)*2.5
	if matchSec > 900 {
		extra := float64(matchSec-900) / 60.0 * 1.2
		base += extra
	}
	return clamp(base, 8.0, 65.0)
}

func classifyMonster(monsterType, side string) (evType, label string) {
	prefix := ""
	if side == "blue" {
		prefix = "蓝方"
	} else if side == "red" {
		prefix = "红方"
	}
	switch strings.ToUpper(strings.TrimSpace(monsterType)) {
	case "DRAGON", "ELDER_DRAGON":
		if strings.ToUpper(monsterType) == "ELDER_DRAGON" {
			return "DRAGON", prefix + "控下远古龙"
		}
		return "DRAGON", prefix + "控下小龙"
	case "HORDE":
		return "GRUB", prefix + "控下巢虫"
	case "RIFTHERALD":
		return "HERALD", prefix + "控下先锋"
	case "BARON_NASHOR":
		return "BARON", prefix + "拿下大龙"
	default:
		return "", ""
	}
}

func resolveItem(itemID int) (name string, cost int) {
	if meta, ok := gamedata.LookupItemByID(itemID); ok {
		return meta.NameCn, meta.Cost
	}
	return fmt.Sprintf("Item %d", itemID), 0
}

// ResolveParticipantInventory returns the participant's recipe-consumed <=6-slot inventory
// at upToSec using gamedata.ResolveInventoryAtTime (while preserving full ItemEvents history).
func ResolveParticipantInventory(p contracts.ParticipantInfo, upToSec int) []contracts.ItemEvent {
	return gamedata.ResolveInventoryAtTime(p.ItemEvents, upToSec)
}

// ResolveAllInventories returns recipe-consumed <=6-slot inventories for every participant at upToSec.
func ResolveAllInventories(detail *contracts.MatchDetail, upToSec int) map[int][]contracts.ItemEvent {
	out := make(map[int][]contracts.ItemEvent)
	if detail == nil {
		return out
	}
	for _, p := range detail.Participants {
		out[p.ParticipantId] = gamedata.ResolveInventoryAtTime(p.ItemEvents, upToSec)
	}
	return out
}

func queueLabel(queueID int) string {
	if name, ok := queueNameByID[queueID]; ok {
		return name
	}
	if queueID == 0 {
		return "自定义对局"
	}
	return fmt.Sprintf("模式 %d", queueID)
}

func shortVersion(v string) string {
	parts := strings.Split(strings.TrimSpace(v), ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return strings.TrimSpace(v)
}

func gameTimestampMs(g *rawGame) int64 {
	if g.GameCreation > 0 {
		return g.GameCreation
	}
	return g.GameStartTimestamp
}

func normalizeDurationSec(d float64) int {
	if d <= 0 {
		return 0
	}
	// Legacy LCU or millisecond payloads exceed 10,000 for a single match.
	if d > 10000 {
		return int(math.Round(d / 1000.0))
	}
	return int(math.Round(d))
}

func findFocalParticipantIdx(participants []contracts.ParticipantInfo) int {
	for i, p := range participants {
		if p.IsFocal {
			return i
		}
	}
	if len(participants) > 0 {
		return 0
	}
	return -1
}

func findOpponentIdx(participants []contracts.ParticipantInfo, focalIdx int) int {
	if focalIdx < 0 || focalIdx >= len(participants) {
		return -1
	}
	fp := participants[focalIdx]
	for i, p := range participants {
		if p.Side != fp.Side && p.Role == fp.Role {
			return i
		}
	}
	for i, p := range participants {
		if p.Side != fp.Side {
			return i
		}
	}
	return -1
}

func computeGoldDiffAt(samples []contracts.TimelineSample, focalID, oppID, targetSec int) int {
	if len(samples) == 0 {
		return 0
	}
	best := samples[0]
	bestDist := absInt(best.TimestampSec - targetSec)
	for _, s := range samples[1:] {
		if d := absInt(s.TimestampSec - targetSec); d < bestDist {
			best = s
			bestDist = d
		}
	}
	var focalGold, oppGold int
	for _, ps := range best.Participants {
		if ps.ParticipantId == focalID {
			focalGold = ps.TotalGold
		} else if ps.ParticipantId == oppID {
			oppGold = ps.TotalGold
		}
	}
	return focalGold - oppGold
}

func oppositeSide(side string) string {
	if side == "blue" {
		return "red"
	}
	if side == "red" {
		return "blue"
	}
	return ""
}

func lerp(a, b, alpha float64) float64 {
	return a + (b-a)*alpha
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

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
