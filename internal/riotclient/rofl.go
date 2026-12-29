package riotclient

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"riftsensei/internal/contracts"
	"riftsensei/internal/gamedata"
)

const (
	roflWindowBytes = 512 << 10 // 512 KiB head/tail scan cap for fast, bounded-RAM .rofl parsing
)

var (
	// ErrInvalidRofl indicates a file does not have a valid ROFL header or embedded metadata block.
	ErrInvalidRofl = errors.New("无效的 .rofl 回放文件")
	reRoflName     = regexp.MustCompile(`(?i)^([A-Z0-9]+)[-_](\d+)\.rofl$`)
	reTrailingID   = regexp.MustCompile(`(\d{6,})`)
)

type roflMetaEnvelope struct {
	GameLength  int64  `json:"gameLength"`
	GameVersion string `json:"gameVersion"`
	StatsJSON   string `json:"statsJson"`
}

// DefaultReplayDirs returns existing candidate .rofl directories on the host system,
// prioritizing customDir (from AppPreferences) first.
func DefaultReplayDirs(customDir, customInstallDir string) []string {
	var candidates []string
	if strings.TrimSpace(customDir) != "" {
		candidates = append(candidates, strings.TrimSpace(customDir))
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "Documents", "League of Legends", "Replays"),
			filepath.Join(home, "Documents", "英雄联盟", "Replays"),
			filepath.Join(home, "OneDrive", "Documents", "League of Legends", "Replays"),
			filepath.Join(home, "OneDrive", "文档", "League of Legends", "Replays"),
		)
	}

	if strings.TrimSpace(customInstallDir) != "" {
		inst := strings.TrimSpace(customInstallDir)
		candidates = append(candidates,
			filepath.Join(inst, "Game", "Replays"),
			filepath.Join(inst, "Replays"),
		)
	}

	if runtime.GOOS == "windows" {
		for _, d := range []string{"C:", "D:", "E:", "F:"} {
			candidates = append(candidates,
				d+`\WeGameApps\英雄联盟\Game\Replays`,
				d+`\WeGameApps\英雄联盟\LeagueClient\Replays`,
				d+`\Riot Games\League of Legends\Replays`,
			)
		}
	}

	seen := make(map[string]bool, len(candidates))
	var existing []string
	for _, dir := range candidates {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" || clean == "." {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			existing = append(existing, clean)
		}
	}
	return existing
}

// ParseRoflFilename extracts platform ID and numeric gameId from standard ROFL filenames
// such as "HN1-7382910456.rofl", "HN10_7382910456.rofl", or "KR-6812345678.rofl".
func ParseRoflFilename(fileName string) (platform string, gameID int64) {
	base := filepath.Base(strings.TrimSpace(fileName))
	if m := reRoflName.FindStringSubmatch(base); len(m) == 3 {
		platform = strings.ToUpper(m[1])
		gameID, _ = strconv.ParseInt(m[2], 10, 64)
		return platform, gameID
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if m := reTrailingID.FindAllString(stem, -1); len(m) > 0 {
		gameID, _ = strconv.ParseInt(m[len(m)-1], 10, 64)
	}
	return "", gameID
}

// ParseRoflFile parses an on-disk .rofl file with bounded head/tail reads (< 1 MiB RAM even on 60 MB files).
func ParseRoflFile(path string, focalPuuid, focalSummonerName, fallbackServerID string) (*contracts.MatchDetail, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	detail, err := parseRoflReadSeeker(f, info.Size(), filepath.Base(path), info.ModTime(), focalPuuid, focalSummonerName, fallbackServerID)
	if err != nil {
		return nil, err
	}
	detail.Summary.RoflPath = path
	return detail, nil
}

// ParseRoflBytes parses a raw .rofl byte slice (e.g. uploaded via browser drag-and-drop).
func ParseRoflBytes(data []byte, fileName string, focalPuuid, focalSummonerName, fallbackServerID string) (*contracts.MatchDetail, error) {
	r := bytes.NewReader(data)
	return parseRoflReadSeeker(r, int64(len(data)), fileName, time.Now(), focalPuuid, focalSummonerName, fallbackServerID)
}

// ScanReplayDirectory scans candidate replay directories for .rofl files (newest first, capped at maxFiles)
// and returns normalized metadata-ready MatchDetail entries.
func ScanReplayDirectory(dirs []string, focalPuuid, focalSummonerName, fallbackServerID string, maxFiles int) []contracts.MatchDetail {
	if maxFiles <= 0 {
		maxFiles = 20
	}
	type candidateFile struct {
		path    string
		modTime time.Time
	}
	var files []candidateFile
	seenPaths := make(map[string]bool)

	for _, dir := range dirs {
		clean := strings.TrimSpace(dir)
		if clean == "" {
			continue
		}
		entries, err := os.ReadDir(clean)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".rofl") {
				continue
			}
			full := filepath.Join(clean, e.Name())
			key := strings.ToLower(filepath.Clean(full))
			if seenPaths[key] {
				continue
			}
			seenPaths[key] = true
			var mod time.Time
			if info, iErr := e.Info(); iErr == nil {
				mod = info.ModTime()
			}
			files = append(files, candidateFile{path: full, modTime: mod})
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.After(files[j].modTime)
	})
	if len(files) > maxFiles {
		files = files[:maxFiles]
	}

	out := make([]contracts.MatchDetail, 0, len(files))
	for _, cf := range files {
		detail, err := ParseRoflFile(cf.path, focalPuuid, focalSummonerName, fallbackServerID)
		if err == nil && detail != nil && detail.Summary.MatchId != "" {
			out = append(out, *detail)
		}
	}
	return out
}

func parseRoflReadSeeker(
	rs io.ReadSeeker,
	size int64,
	fileName string,
	modTime time.Time,
	focalPuuid, focalSummonerName, fallbackServerID string,
) (*contracts.MatchDetail, error) {
	if size < 16 {
		return nil, ErrInvalidRofl
	}

	headLen := int64(roflWindowBytes)
	if size < headLen {
		headLen = size
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	head := make([]byte, headLen)
	n, err := io.ReadFull(rs, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	head = head[:n]

	// Verify RIOT magic header ("RIOT") OR allow pure-JSON .rofl metadata fixtures if magic present.
	if len(head) < 4 || string(head[:4]) != "RIOT" {
		return nil, ErrInvalidRofl
	}

	meta, ok := tryExtractRoflMetaFromV1Header(rs, size, head)
	if !ok {
		meta, ok = scanWindowForRoflMeta(head)
	}
	if !ok && size > headLen {
		tailLen := int64(roflWindowBytes)
		if size < tailLen {
			tailLen = size
		}
		if _, sErr := rs.Seek(size-tailLen, io.SeekStart); sErr == nil {
			tail := make([]byte, tailLen)
			tn, rErr := io.ReadFull(rs, tail)
			if tn > 0 && (rErr == nil || errors.Is(rErr, io.EOF) || errors.Is(rErr, io.ErrUnexpectedEOF)) {
				meta, ok = scanWindowForRoflMeta(tail[:tn])
			}
		}
	}

	platform, gameID := ParseRoflFilename(fileName)
	if platform == "" {
		platform = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(fallbackServerID)), "TENCENT_")
		if platform == "" {
			platform = "ROFL"
		}
	}
	if !ok && gameID <= 0 {
		return nil, ErrInvalidRofl
	}
	if gameID <= 0 {
		gameID = modTime.Unix()
	}
	matchID := fmt.Sprintf("%s_%d", platform, gameID)

	durationSec := int(math.Round(float64(meta.GameLength) / 1000.0))
	if durationSec <= 0 && meta.GameLength > 0 {
		durationSec = int(meta.GameLength)
	}
	if durationSec <= 0 {
		durationSec = 1500
	}

	participants, winByPID, goldByPID := parseRoflStatsParticipants(meta.StatsJSON, durationSec, focalPuuid, focalSummonerName)
	focalIdx := findFocalParticipantIdx(participants)
	oppIdx := findOpponentIdx(participants, focalIdx)

	tsMs := modTime.UnixMilli()
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}

	sum := contracts.MatchSummary{
		MatchId:          matchID,
		GameId:           gameID,
		QueueName:        "本地回放 (.rofl)",
		GameVersion:      shortVersion(meta.GameVersion),
		TimestampMs:      tsMs,
		DurationSec:      durationSec,
		Source:           "rofl",
		RoflMetadataOnly: true,
	}
	if sum.GameVersion == "" {
		sum.GameVersion = "S16"
	}

	if focalIdx >= 0 && focalIdx < len(participants) {
		fp := participants[focalIdx]
		sum.FocalParticipantId = fp.ParticipantId
		sum.FocalChampionKey = fp.ChampionKey
		sum.FocalChampionCn = fp.ChampionCn
		sum.Side = fp.Side
		sum.Win = winByPID[fp.ParticipantId]
		sum.Kills = fp.FinalKills
		sum.Deaths = fp.FinalDeaths
		sum.Assists = fp.FinalAssists
	} else {
		sum.Side = "blue"
		sum.FocalParticipantId = 1
		sum.FocalChampionKey = "Unknown"
		sum.FocalChampionCn = "未知英雄"
	}
	if oppIdx >= 0 && oppIdx < len(participants) {
		op := participants[oppIdx]
		sum.OpponentChampionKey = op.ChampionKey
		sum.OpponentChampionCn = op.ChampionCn
	}

	// Build two boundary samples (0s and durationSec) so Tab scoreboard & timeline clock render cleanly
	// even when SGP/LCU spatial frames are unavailable offline.
	samples := buildRoflBoundarySamples(participants, goldByPID, durationSec, sum.Side, sum.Win)

	return &contracts.MatchDetail{
		Summary:      sum,
		Participants: participants,
		Samples:      samples,
		Events:       []contracts.MatchEvent{},
		Pivots:       []contracts.PivotPoint{},
		AuditMarks:   []contracts.RuleAuditMark{},
	}, nil
}

func tryExtractRoflMetaFromV1Header(rs io.ReadSeeker, size int64, head []byte) (roflMetaEnvelope, bool) {
	// Classic ROFL v1 288-byte header stores uint32 metadataOffset at 270 and uint32 metadataLen at 274.
	if len(head) < 288 {
		return roflMetaEnvelope{}, false
	}
	metaOffset := int64(binary.LittleEndian.Uint32(head[270:274]))
	metaLen := int64(binary.LittleEndian.Uint32(head[274:278]))
	if metaOffset <= 0 || metaLen <= 2 || metaLen > (4<<20) || metaOffset+metaLen > size {
		return roflMetaEnvelope{}, false
	}
	if _, err := rs.Seek(metaOffset, io.SeekStart); err != nil {
		return roflMetaEnvelope{}, false
	}
	buf := make([]byte, metaLen)
	if _, err := io.ReadFull(rs, buf); err != nil {
		return roflMetaEnvelope{}, false
	}
	var env roflMetaEnvelope
	if err := json.Unmarshal(bytes.TrimSpace(buf), &env); err != nil {
		return roflMetaEnvelope{}, false
	}
	if env.GameLength == 0 && env.StatsJSON == "" && env.GameVersion == "" {
		return roflMetaEnvelope{}, false
	}
	return env, true
}

func scanWindowForRoflMeta(window []byte) (roflMetaEnvelope, bool) {
	for _, needle := range [][]byte{[]byte(`"statsJson"`), []byte(`"gameLength"`)} {
		idx := bytes.LastIndex(window, needle)
		if idx < 0 {
			continue
		}
		// Walk backward to find the opening '{' of the metadata JSON envelope.
		start := -1
		for i := idx; i >= 0 && idx-i <= (2<<20); i-- {
			if window[i] == '{' {
				if obj, ok := extractBalancedJSONObject(window[i:]); ok {
					var env roflMetaEnvelope
					if err := json.Unmarshal(obj, &env); err == nil && (env.StatsJSON != "" || env.GameLength > 0) {
						return env, true
					}
				}
				start = i
				_ = start
			}
		}
	}
	return roflMetaEnvelope{}, false
}

func extractBalancedJSONObject(buf []byte) ([]byte, bool) {
	if len(buf) == 0 || buf[0] != '{' {
		return nil, false
	}
	depth := 0
	inStr := false
	escaped := false
	for i := 0; i < len(buf); i++ {
		c := buf[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return buf[:i+1], true
			}
		}
	}
	return nil, false
}

func parseRoflStatsParticipants(
	statsJSON string,
	durationSec int,
	focalPuuid, focalSummonerName string,
) ([]contracts.ParticipantInfo, map[int]bool, map[int]int) {
	winByPID := make(map[int]bool, 10)
	goldByPID := make(map[int]int, 10)
	trimmed := strings.TrimSpace(statsJSON)
	if trimmed == "" {
		return nil, winByPID, goldByPID
	}

	var rows []map[string]any
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil || len(rows) == 0 {
		return nil, winByPID, goldByPID
	}

	focalPuuidLower := strings.ToLower(strings.TrimSpace(focalPuuid))
	focalNameLower := strings.ToLower(strings.TrimSpace(focalSummonerName))
	focalShortLower := focalNameLower
	if hash := strings.IndexByte(focalShortLower, '#'); hash > 0 {
		focalShortLower = focalShortLower[:hash]
	}

	out := make([]contracts.ParticipantInfo, 0, len(rows))
	hasFocal := false

	for i, row := range rows {
		pid := i + 1
		teamNum := roflInt(row, "TEAM")
		side := "blue"
		if teamNum == 200 || (teamNum == 0 && i >= 5) {
			side = "red"
		}

		rawChamp := firstNonEmpty(
			roflStr(row, "SKIN"),
			roflStr(row, "CHAMPION_NAME"),
			roflStr(row, "championName"),
		)
		champID := roflInt(row, "CHAMPION_ID")
		champKey, champCn := resolveChampion(champID, rawChamp)
		if champID == 0 {
			if meta, ok := gamedata.LookupChampionByKey(champKey); ok {
				champID = meta.ID
			}
		}

		riotGameName := firstNonEmpty(roflStr(row, "RIOT_ID_GAME_NAME"), roflStr(row, "riotIdGameName"))
		riotTag := firstNonEmpty(roflStr(row, "RIOT_ID_TAG_LINE"), roflStr(row, "riotIdTagline"))
		name := riotGameName
		if name != "" && riotTag != "" {
			name = name + "#" + riotTag
		}
		if name == "" {
			name = firstNonEmpty(roflStr(row, "NAME"), roflStr(row, "SUMMONER_NAME"), champCn)
		}

		puuid := strings.ToLower(strings.TrimSpace(firstNonEmpty(roflStr(row, "PUUID"), roflStr(row, "puuid"))))
		role := normalizeRole(
			roflStr(row, "TEAM_POSITION"),
			roflStr(row, "INDIVIDUAL_POSITION"),
			roflStr(row, "LANE"),
			nil,
			i%5,
		)

		kills := roflInt(row, "CHAMPIONS_KILLED", "kills")
		deaths := roflInt(row, "NUM_DEATHS", "deaths")
		assists := roflInt(row, "ASSISTS", "assists")
		gold := roflInt(row, "GOLD_EARNED", "goldEarned")
		if gold <= 0 {
			gold = 9500
		}
		goldByPID[pid] = gold

		spell1 := roflInt(row, "SUMMONER_SPELL_1", "SPELL1_ID", "spell1Id", "summoner1Id")
		spell2 := roflInt(row, "SUMMONER_SPELL_2", "SPELL2_ID", "spell2Id", "summoner2Id")
		spell1Name, _ := gamedata.LookupSummonerSpell(spell1)
		spell2Name, _ := gamedata.LookupSummonerSpell(spell2)

		keystone := roflInt(row, "PERK0", "perk0")
		keystoneName := gamedata.LookupKeystone(keystone)

		trinket := roflInt(row, "ITEM6", "item6")
		trinketName := gamedata.LookupTrinket(trinket)

		dmgDealt := roflInt(row, "TOTAL_DAMAGE_DEALT_TO_CHAMPIONS", "totalDamageDealtToChampions")
		dmgTaken := roflInt(row, "TOTAL_DAMAGE_TAKEN", "totalDamageTaken")
		vision := roflInt(row, "VISION_SCORE", "visionScore")

		winRaw := strings.ToLower(firstNonEmpty(roflStr(row, "WIN"), roflStr(row, "win")))
		isWin := winRaw == "win" || winRaw == "true" || winRaw == "1"
		winByPID[pid] = isWin

		var items []contracts.ItemEvent
		for slot := 0; slot < 6; slot++ {
			itemID := roflInt(row, fmt.Sprintf("ITEM%d", slot), fmt.Sprintf("item%d", slot))
			if itemID <= 0 {
				continue
			}
			iName, iCost := resolveItem(itemID)
			items = append(items, contracts.ItemEvent{
				TimestampSec: durationSec,
				ItemId:       itemID,
				ItemNameCn:   iName,
				Cost:         iCost,
			})
		}
		if items == nil {
			items = []contracts.ItemEvent{}
		}

		isFocal := false
		if focalPuuidLower != "" && puuid == focalPuuidLower {
			isFocal = true
		} else if !hasFocal && focalNameLower != "" {
			nameLow := strings.ToLower(name)
			if nameLow == focalNameLower || (focalShortLower != "" && strings.HasPrefix(nameLow, focalShortLower)) {
				isFocal = true
			}
		}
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
			ChampionId:     champID,
			IsFocal:        isFocal,
			FinalKills:     kills,
			FinalDeaths:    deaths,
			FinalAssists:   assists,
			ItemEvents:     items,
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
			FinalGold:      gold,
		})
	}

	populateCombatRatios(out)

	if !hasFocal && len(out) > 0 {
		out[0].IsFocal = true
	}
	return out, winByPID, goldByPID
}

func buildRoflBoundarySamples(
	participants []contracts.ParticipantInfo,
	goldByPID map[int]int,
	durationSec int,
	focalSide string,
	focalWin bool,
) []contracts.TimelineSample {
	if len(participants) == 0 {
		return []contracts.TimelineSample{}
	}
	startParts := make([]contracts.ParticipantSample, 0, len(participants))
	endParts := make([]contracts.ParticipantSample, 0, len(participants))
	blueEndGold, redEndGold := 0, 0

	for _, p := range participants {
		bx, by := blueBaseX+float64(p.ParticipantId*90), blueBaseY+float64(p.ParticipantId*90)
		if p.Side == "red" {
			bx, by = redBaseX-float64((p.ParticipantId-5)*90), redBaseY-float64((p.ParticipantId-5)*90)
		}
		endGold := goldByPID[p.ParticipantId]
		if endGold <= 0 {
			endGold = 10000
		}
		if p.Side == "blue" {
			blueEndGold += endGold
		} else {
			redEndGold += endGold
		}
		startParts = append(startParts, contracts.ParticipantSample{
			ParticipantId: p.ParticipantId,
			X:             bx,
			Y:             by,
			Level:         1,
			TotalGold:     500,
			UnspentGold:   0,
			Cs:            0,
			HpPct:         100,
			Alive:         true,
		})
		endParts = append(endParts, contracts.ParticipantSample{
			ParticipantId: p.ParticipantId,
			X:             bx,
			Y:             by,
			Level:         16,
			TotalGold:     endGold,
			UnspentGold:   350,
			Cs:            int(math.Round(float64(durationSec) / 60.0 * 6.5)),
			HpPct:         100,
			Alive:         true,
		})
	}

	endWP := 18.0
	if focalWin {
		endWP = 82.0
	}
	_ = focalSide

	return []contracts.TimelineSample{
		{
			TimestampSec: 0,
			BlueGold:     2500,
			RedGold:      2500,
			WpPct:        50.0,
			BlueTowers:   11,
			RedTowers:    11,
			Participants: startParts,
		},
		{
			TimestampSec: durationSec,
			BlueGold:     blueEndGold,
			RedGold:      redEndGold,
			WpPct:        endWP,
			BlueTowers:   5,
			RedTowers:    5,
			Participants: endParts,
		},
	}
}

func roflStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case string:
				return strings.TrimSpace(val)
			case float64:
				return strconv.FormatInt(int64(val), 10)
			case json.Number:
				return val.String()
			}
		}
	}
	return ""
}

func roflInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case float64:
				return int(math.Round(val))
			case int:
				return val
			case string:
				if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
