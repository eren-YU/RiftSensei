package sandbox

import (
	"fmt"
	"math"
	"sort"

	"riftsensei/internal/contracts"
	"riftsensei/internal/gamedata"
)

// Canonical Summoner's Rift coordinates (0..15000).
type vec2 struct {
	x float64
	y float64
}

var (
	blueFountain = vec2{400, 400}
	redFountain  = vec2{14600, 14600}

	baronPit   = vec2{4950, 10350}
	dragonPit  = vec2{9866, 4414}
	topScuttle = vec2{4250, 9650}
	botScuttle = vec2{10550, 5150}

	topMidBlue = vec2{1200, 12600}
	topCorner  = vec2{1000, 13800}
	topMidRed  = vec2{2400, 13900}

	midBlue = vec2{6850, 6850}
	midRed  = vec2{8150, 8150}

	botMidBlue = vec2{12600, 1200}
	botCorner  = vec2{13800, 1000}
	botMidRed  = vec2{13900, 2400}

	// Blue-side jungle camps.
	bBlueBuff = vec2{3800, 7900}
	bGromp    = vec2{2200, 8450}
	bWolves   = vec2{3800, 6450}
	bRaptors  = vec2{7000, 5350}
	bRedBuff  = vec2{7800, 4050}
	bKrugs    = vec2{8400, 2700}

	// Red-side jungle camps.
	rRedBuff  = vec2{7100, 10850}
	rKrugs    = vec2{6450, 12150}
	rRaptors  = vec2{7900, 9550}
	rWolves   = vec2{11000, 8400}
	rBlueBuff = vec2{11050, 6950}
	rGromp    = vec2{12650, 6350}

	// Outer/Inner turret push positions for lane phases.
	topBlueT1 = vec2{980, 10400}
	topRedT1  = vec2{4300, 13950}
	midBlueT1 = vec2{5850, 6400}
	midRedT1  = vec2{8950, 8500}
	midRedT2  = vec2{9750, 10150}
	botBlueT1 = vec2{10500, 1020}
	botRedT1  = vec2{13900, 4500}
)

type keyframe struct {
	t     int
	x     float64
	y     float64
	hpPct float64
}

type participantSpec struct {
	id           int
	side         string // "blue" | "red"
	role         string // "TOP" | "JUNGLE" | "MID" | "ADC" | "SUPPORT"
	summonerName string
	championKey  string
	championCn   string
	championId   int
	isFocal      bool
	goldRate     float64 // gold per second multiplier relative to role baseline
	csRate       float64 // CS per minute baseline
	items        []contracts.ItemEvent
	recalls      []int // recall completion times in seconds (participant sits at fountain)
	path         []keyframe
	// Overrides for specific unspent gold checkpoints (t -> exact unspentGold).
	unspentPin map[int]int
}

type matchSpec struct {
	matchId      string
	gameId       int64
	queueName    string
	gameVersion  string
	timestampMs  int64
	durationSec  int
	win          bool
	focalSide    string
	focalId      int
	oppId        int
	goldDiff14   int // exact target (blue - red) at t=840
	seed         int
	participants []participantSpec
	events       []contracts.MatchEvent
	pivots       []contracts.PivotPoint
}

// LoadSandboxMatches returns 5 deterministic, physics-accurate S16 Patch 26.24 matches
// sampled strictly every 10 seconds with 10 real participants each.
func LoadSandboxMatches() []contracts.MatchDetail {
	specs := []matchSpec{
		buildMatch1ChoGathVsNocturne(),
		buildMatch2GravesVsLeeSin(),
		buildMatch3ShyvanaVsJarvanIV(),
		buildMatch4ViVsKhaZix(),
		buildMatch5XinZhaoVsLillia(),
	}
	out := make([]contracts.MatchDetail, 0, len(specs))
	for _, sp := range specs {
		m := simulateMatch(sp)
		m.Summary.Source = "sandbox"
		out = append(out, m)
	}
	return out
}

// IsSandboxMatch reports whether summary or matchId belongs to the 5 built-in S16 sandbox demos.
func IsSandboxMatch(sum contracts.MatchSummary) bool {
	if sum.Source == "sandbox" {
		return true
	}
	switch sum.MatchId {
	case "HN10_2624121701", "HN10_2624121702", "HN10_2624121703", "HN10_2624121704", "HN10_2624121705":
		return sum.Source == ""
	default:
		return false
	}
}

func simulateMatch(sp matchSpec) contracts.MatchDetail {
	// Sort events deterministically by timestamp then id.
	events := make([]contracts.MatchEvent, len(sp.events))
	copy(events, sp.events)
	events = enrichSandboxWards(sp, events)
	sort.Slice(events, func(i, j int) bool {
		if events[i].TimestampSec != events[j].TimestampSec {
			return events[i].TimestampSec < events[j].TimestampSec
		}
		return events[i].Id < events[j].Id
	})

	// Build death windows and final K/D/A per participant from KILL events.
	type deathWindow struct {
		start int
		end   int
		x     float64
		y     float64
	}
	deathsByP := make(map[int][]deathWindow)
	killsCount := make(map[int]int)
	deathsCount := make(map[int]int)
	assistsCount := make(map[int]int)
	killBonusAt := make(map[int][]int) // timestamps of kill/assist gold

	for _, ev := range events {
		if ev.Type != "KILL" {
			continue
		}
		if ev.ActorId > 0 {
			killsCount[ev.ActorId]++
			killBonusAt[ev.ActorId] = append(killBonusAt[ev.ActorId], ev.TimestampSec)
		}
		if ev.TargetId > 0 {
			deathsCount[ev.TargetId]++
			respawn := respawnSeconds(ev.TimestampSec)
			deathsByP[ev.TargetId] = append(deathsByP[ev.TargetId], deathWindow{
				start: ev.TimestampSec,
				end:   ev.TimestampSec + respawn,
				x:     ev.X,
				y:     ev.Y,
			})
		}
		for _, aid := range ev.Assisters {
			assistsCount[aid]++
			killBonusAt[aid] = append(killBonusAt[aid], ev.TimestampSec)
		}
	}

	// Pre-sort item events, expand long gaps with authentic combine-cost components,
	// so Tab HUD reflects real recalls and unspent gold stays realistic (100-1050g)
	// except deliberate teaching leaks (e.g. Cho'Gath 1380g at 07:50).
	pInfos := make([]contracts.ParticipantInfo, 0, len(sp.participants))
	for _, ps := range sp.participants {
		items := make([]contracts.ItemEvent, len(ps.items))
		copy(items, ps.items)
		sort.Slice(items, func(i, j int) bool {
			if items[i].TimestampSec != items[j].TimestampSec {
				return items[i].TimestampSec < items[j].TimestampSec
			}
			return items[i].ItemId < items[j].ItemId
		})
		items = insertRealisticComponents(ps, items)
		pInfos = append(pInfos, contracts.ParticipantInfo{
			ParticipantId: ps.id,
			Side:          ps.side,
			Role:          ps.role,
			SummonerName:  ps.summonerName,
			ChampionKey:   ps.championKey,
			ChampionCn:    ps.championCn,
			ChampionId:    ps.championId,
			IsFocal:       ps.isFocal,
			FinalKills:    killsCount[ps.id],
			FinalDeaths:   deathsCount[ps.id],
			FinalAssists:  assistsCount[ps.id],
			ItemEvents:    items,
		})
	}

	// Build 10-second timeline samples (0, 10, 20, ..., durationSec).
	numSamples := sp.durationSec/10 + 1
	samples := make([]contracts.TimelineSample, 0, numSamples)

	for t := 0; t <= sp.durationSec; t += 10 {
		blueTowers, redTowers := 11, 11
		blueDragons, redDragons := 0, 0
		blueGrubs, redGrubs := 0, 0
		baronSide := ""
		baronExpires := -1

		for _, ev := range events {
			if ev.TimestampSec > t {
				break
			}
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
			case "VOIDGRUB":
				if ev.Side == "blue" {
					blueGrubs++
				} else if ev.Side == "red" {
					redGrubs++
				}
			case "BARON":
				baronSide = ev.Side
				baronExpires = ev.TimestampSec + 180
			}
		}
		if baronExpires > 0 && t > baronExpires {
			baronSide = ""
		}

		pSamples := make([]contracts.ParticipantSample, 0, len(sp.participants))
		blueGold, redGold := 0, 0

		for idx, ps := range sp.participants {
			info := pInfos[idx]
			x, y, hpPct := evalPath(ps.path, ps.side, t, sp.seed+ps.id*31)

			alive := true
			// Check death freeze window first.
			for _, dw := range deathsByP[ps.id] {
				if t >= dw.start && t < dw.end {
					alive = false
					x, y = dw.x, dw.y
					hpPct = 0
					break
				}
				// Spawn cleanly at fountain right after respawn.
				if t >= dw.end && t < dw.end+10 {
					f := fountainFor(ps.side)
					x, y = f.x, f.y
					hpPct = 100
				}
			}

			// Recall freeze & fountain arrival window.
			if alive {
				for _, rt := range ps.recalls {
					if t >= rt-8 && t < rt {
						// Standing still channeling recall (keep pre-recall position, slight drop).
						rx, ry, rhp := evalPath(ps.path, ps.side, rt-10, sp.seed+ps.id*31)
						x, y, hpPct = rx, ry, rhp
						break
					}
					if t >= rt && t < rt+10 {
						f := fountainFor(ps.side)
						x, y = f.x, f.y
						hpPct = 100
						break
					}
				}
			}

			x = clamp(x, 250, 14750)
			y = clamp(y, 250, 14750)
			hpPct = math.Round(clamp(hpPct, 0, 100)*10) / 10

			// Compute gold & spent gold smoothly from role baseline + kills/objectives + buys.
			spent := 0
			for _, it := range info.ItemEvents {
				if it.TimestampSec <= t {
					spent += it.Cost
				}
			}

			totalGold := computeTotalGold(ps, t, killBonusAt[ps.id], events, sp.win, sp.focalSide, sp.durationSec, sp.goldDiff14)
			if totalGold < spent {
				totalGold = spent
			}
			unspent := totalGold - spent
			if ps.unspentPin != nil {
				if pinned, ok := ps.unspentPin[t]; ok {
					unspent = pinned
					totalGold = spent + unspent
				}
			}
			if unspent < 0 {
				unspent = 0
			}
			// Keep late-game full-build excess gold spent on elixirs/wards conceptually
			// without letting normal non-pinned heroes exceed realistic wallet caps.
			if unspent > 1020 && (ps.unspentPin == nil || ps.unspentPin[t] == 0) {
				if !(sp.matchId == "HN10_2624121701" && ps.id == 2 && t >= 440 && t <= 480) {
					excess := unspent - 920
					unspent = 920
					totalGold -= excess
				}
			}

			cs := computeCS(ps, t)
			level := computeLevel(ps.role, t)

			if ps.side == "blue" {
				blueGold += totalGold
			} else {
				redGold += totalGold
			}

			pSamples = append(pSamples, contracts.ParticipantSample{
				ParticipantId: ps.id,
				X:             math.Round(x*10) / 10,
				Y:             math.Round(y*10) / 10,
				Level:         level,
				TotalGold:     totalGold,
				UnspentGold:   unspent,
				Cs:            cs,
				HpPct:         hpPct,
				Alive:         alive,
			})
		}

		// Apply exact smooth team gold shaping so match gold curves hit authentic 14m/end targets.
		blueGold, redGold = calibrateTeamGold(sp, t, blueGold, redGold, pSamples)

		wp := computeFocalWP(sp.focalSide, t, sp.durationSec, blueGold, redGold, blueTowers, redTowers, blueDragons, redDragons, blueGrubs, redGrubs, baronSide)

		samples = append(samples, contracts.TimelineSample{
			TimestampSec: t,
			BlueGold:     blueGold,
			RedGold:      redGold,
			WpPct:        wp,
			BlueTowers:   blueTowers,
			RedTowers:    redTowers,
			BlueDragons:  blueDragons,
			RedDragons:   redDragons,
			BlueGrubs:    blueGrubs,
			RedGrubs:     redGrubs,
			BaronSide:    baronSide,
			Participants: pSamples,
		})
	}

	// Ensure exact goldDiff14 recorded on summary matches sample at t=840.
	goldDiff14 := sp.goldDiff14
	for _, s := range samples {
		if s.TimestampSec == 840 {
			if sp.focalSide == "blue" {
				goldDiff14 = s.BlueGold - s.RedGold
			} else {
				goldDiff14 = s.RedGold - s.BlueGold
			}
			break
		}
	}

	enrichSandboxParticipants(sp, pInfos, samples)

	focalInfo := pInfos[sp.focalId-1]
	oppInfo := pInfos[sp.oppId-1]

	summary := contracts.MatchSummary{
		MatchId:             sp.matchId,
		GameId:              sp.gameId,
		QueueName:           sp.queueName,
		GameVersion:         sp.gameVersion,
		TimestampMs:         sp.timestampMs,
		DurationSec:         sp.durationSec,
		Win:                 sp.win,
		Side:                sp.focalSide,
		FocalParticipantId:  sp.focalId,
		FocalChampionKey:    focalInfo.ChampionKey,
		FocalChampionCn:     focalInfo.ChampionCn,
		OpponentChampionKey: oppInfo.ChampionKey,
		OpponentChampionCn:  oppInfo.ChampionCn,
		Kills:               focalInfo.FinalKills,
		Deaths:              focalInfo.FinalDeaths,
		Assists:             focalInfo.FinalAssists,
		GoldDiff14:          goldDiff14,
		PivotCount:          len(sp.pivots),
	}

	pivots := make([]contracts.PivotPoint, len(sp.pivots))
	copy(pivots, sp.pivots)

	return contracts.MatchDetail{
		Summary:      summary,
		Participants: pInfos,
		Samples:      samples,
		Events:       events,
		Pivots:       pivots,
		AuditMarks:   []contracts.RuleAuditMark{}, // Pure semantic audit stays empty until user runs BYOK R.
	}
}

func fountainFor(side string) vec2 {
	if side == "blue" {
		return blueFountain
	}
	return redFountain
}

func enrichSandboxParticipants(sp matchSpec, pInfos []contracts.ParticipantInfo, samples []contracts.TimelineSample) {
	if len(pInfos) == 0 {
		return
	}
	finalGoldByID := make(map[int]int, len(pInfos))
	if len(samples) > 0 {
		last := samples[len(samples)-1]
		for _, ps := range last.Participants {
			finalGoldByID[ps.ParticipantId] = ps.TotalGold
		}
	}

	durMin := math.Max(1.0, float64(sp.durationSec)/60.0)
	var blueDmg, redDmg int

	for i := range pInfos {
		p := &pInfos[i]
		s1, s2 := sandboxSpellsFor(p.Role, p.ChampionKey)
		p.Spell1Id = s1
		p.Spell2Id = s2
		p.Spell1NameCn, _ = gamedata.LookupSummonerSpell(s1)
		p.Spell2NameCn, _ = gamedata.LookupSummonerSpell(s2)

		ks := sandboxKeystoneFor(p.Role, p.ChampionKey)
		p.KeystoneId = ks
		p.KeystoneNameCn = gamedata.LookupKeystone(ks)

		tr := sandboxTrinketFor(p.Role)
		p.TrinketItemId = tr
		p.TrinketNameCn = gamedata.LookupTrinket(tr)

		finalGold := finalGoldByID[p.ParticipantId]
		if finalGold <= 0 {
			finalGold = 10000
		}
		p.FinalGold = finalGold

		// Deterministic pseudo-jitter in [-0.07, +0.07].
		hash := (sp.seed*31 + p.ParticipantId*17 + p.ChampionId*7) % 15
		if hash < 0 {
			hash = -hash
		}
		jitter := float64(hash-7) * 0.01

		baseDPM := 560.0
		baseTPM := 780.0
		baseVSPM := 1.0
		switch p.Role {
		case "TOP":
			baseDPM, baseTPM, baseVSPM = 650, 1140, 0.85
		case "JUNGLE":
			baseDPM, baseTPM, baseVSPM = 570, 1080, 1.32
		case "MID":
			baseDPM, baseTPM, baseVSPM = 790, 670, 1.02
		case "ADC":
			baseDPM, baseTPM, baseVSPM = 840, 610, 0.82
		case "SUPPORT":
			baseDPM, baseTPM, baseVSPM = 300, 790, 2.38
		}
		if sandboxIsTankOrBruiser(p.ChampionKey) {
			baseTPM *= 1.18
		}

		dmgMult := 0.86 + float64(p.FinalKills)*0.068 + float64(p.FinalAssists)*0.016 - float64(p.FinalDeaths)*0.018 + jitter
		dmgMult = clamp(dmgMult, 0.62, 1.65)
		p.DamageDealt = int(math.Round(baseDPM*durMin*dmgMult/10.0)) * 10

		takenMult := 0.88 + float64(p.FinalDeaths)*0.055 + float64(p.FinalKills)*0.012 + jitter*0.7
		takenMult = clamp(takenMult, 0.72, 1.65)
		p.DamageTaken = int(math.Round(baseTPM*durMin*takenMult/10.0)) * 10

		vs := baseVSPM*durMin*(0.92+jitter*0.9) + float64(p.FinalAssists)*0.4
		p.VisionScore = int(math.Round(clamp(vs, 12, 110)))

		if p.Side == "blue" {
			blueDmg += p.DamageDealt
		} else {
			redDmg += p.DamageDealt
		}
	}

	for i := range pInfos {
		p := &pInfos[i]
		teamDmg := blueDmg
		if p.Side == "red" {
			teamDmg = redDmg
		}
		if teamDmg > 0 {
			p.DamageSharePct = math.Round(float64(p.DamageDealt)/float64(teamDmg)*1000.0) / 10.0
		}
		denom := p.FinalGold
		if denom < 1 {
			denom = 1
		}
		p.DamagePerGoldPct = math.Round(float64(p.DamageDealt)/float64(denom)*1000.0) / 10.0
	}
}

func sandboxSpellsFor(role, champKey string) (int, int) {
	switch role {
	case "JUNGLE":
		return 4, 11 // 闪现 + 惩戒
	case "TOP":
		if champKey == "Renekton" {
			return 4, 14 // 闪现 + 引燃
		}
		return 4, 12 // 闪现 + 传送
	case "MID":
		if champKey == "Ahri" {
			return 4, 14 // 闪现 + 引燃
		}
		return 4, 12 // 闪现 + 传送
	case "ADC":
		if champKey == "Jinx" || champKey == "Caitlyn" || champKey == "Ezreal" {
			return 4, 21 // 闪现 + 屏障
		}
		return 4, 7 // 闪现 + 治疗
	case "SUPPORT":
		if champKey == "Lulu" || champKey == "Braum" {
			return 4, 3 // 闪现 + 虚弱
		}
		return 4, 14 // 闪现 + 引燃
	default:
		return 4, 12
	}
}

func sandboxKeystoneFor(role, champKey string) int {
	switch champKey {
	case "Aatrox", "Renekton", "LeeSin", "JarvanIV", "Vi", "Lillia":
		return 8010 // 征服者
	case "Jax", "Nocturne", "Azir", "Jinx", "Varus":
		return 8008 // 致命节奏
	case "Graves", "Caitlyn":
		return 8021 // 迅捷步法
	case "Shyvana", "Ezreal":
		return 8005 // 强攻
	case "Chogath", "Orianna":
		return 8230 // 相位猛冲
	case "Ahri":
		return 8112 // 电刑
	case "Syndra", "Khazix":
		return 8369 // 先攻
	case "Viktor":
		return 8229 // 奥术彗星
	case "Kaisa", "XinZhao":
		return 9923 // 丛刃
	case "Gnar", "KSante":
		return 8437 // 不灭之握
	case "Nautilus", "Thresh", "Leona":
		return 8439 // 余震
	case "Braum":
		return 8465 // 守护者
	case "Lulu":
		return 8214 // 艾黎
	}
	switch role {
	case "JUNGLE", "TOP":
		return 8010
	case "MID":
		return 8229
	case "ADC":
		return 8008
	default:
		return 8439
	}
}

func sandboxTrinketFor(role string) int {
	switch role {
	case "JUNGLE", "SUPPORT":
		return 3364 // 神谕透镜
	case "ADC", "MID":
		return 3363 // 远见改造
	default:
		return 3340 // 监视图腾
	}
}

func sandboxIsTankOrBruiser(champKey string) bool {
	switch champKey {
	case "Chogath", "KSante", "Nautilus", "Leona", "Braum", "JarvanIV", "Aatrox", "Renekton", "Vi", "XinZhao", "Gnar", "Thresh":
		return true
	default:
		return false
	}
}

func enrichSandboxWards(sp matchSpec, existing []contracts.MatchEvent) []contracts.MatchEvent {
	// Enrich any hand-authored WARD events with WardType, VisionRadius, and ExpiresAtSec.
	for i := range existing {
		ev := &existing[i]
		if ev.Type != "WARD" {
			continue
		}
		if ev.WardType == "" {
			if ev.Id == "m1_w2" {
				ev.WardType = "CONTROL_WARD"
			} else {
				ev.WardType = "YELLOW_TRINKET"
			}
		}
		if ev.VisionRadius <= 0 {
			if ev.WardType == "BLUE_TRINKET" {
				ev.VisionRadius = 500
			} else {
				ev.VisionRadius = 900
			}
		}
		if ev.ExpiresAtSec <= 0 {
			switch ev.WardType {
			case "CONTROL_WARD":
				ev.ExpiresAtSec = sp.durationSec + 60
			case "BLUE_TRINKET":
				ev.ExpiresAtSec = ev.TimestampSec + 60
			default:
				ev.ExpiresAtSec = ev.TimestampSec + 90
			}
		}
	}

	type wardBlueprint struct {
		t        int
		side     string
		actorID  int
		x, y     float64
		wardType string
		label    string
		earlyCut int // if > 0, simulate early sweep truncation (expires at t + earlyCut)
	}

	shift := (sp.seed % 3) * 10
	blueJG, blueSup, blueADC := 2, 5, 4
	redJG, redSup, redADC := 7, 10, 9

	blueprints := []wardBlueprint{
		// Early river & jungle entrance wards
		{t: 125 + shift, side: "blue", actorID: blueSup, x: 10950, y: 3150, wardType: "YELLOW_TRINKET", label: "下河道草眼"},
		{t: 135 + shift, side: "red", actorID: redSup, x: 9650, y: 3950, wardType: "YELLOW_TRINKET", label: "小龙河道眼"},
		{t: 195 + shift, side: "red", actorID: redJG, x: 6450, y: 8900, wardType: "YELLOW_TRINKET", label: "上半区入口眼", earlyCut: 45},
		{t: 255 + shift, side: "blue", actorID: blueJG, x: 8650, y: 5650, wardType: "YELLOW_TRINKET", label: "蓝方三角草眼"},

		// Dragon pit & river brush control wars
		{t: 300 + shift, side: "blue", actorID: blueSup, x: 9400, y: 4650, wardType: "CONTROL_WARD", label: "小龙坑真眼", earlyCut: 160},
		{t: 310 + shift, side: "red", actorID: redSup, x: 10450, y: 4950, wardType: "CONTROL_WARD", label: "下河蟹真眼"},
		{t: 445 + shift, side: "blue", actorID: blueJG, x: 4750, y: 9550, wardType: "YELLOW_TRINKET", label: "巢虫河道眼"},
		{t: 460 + shift, side: "red", actorID: redJG, x: 5450, y: 10900, wardType: "CONTROL_WARD", label: "大龙坑口真眼", earlyCut: 190},

		// Mid-game river & jungle vision
		{t: 690 + shift, side: "blue", actorID: blueSup, x: 8300, y: 6300, wardType: "YELLOW_TRINKET", label: "中路下河眼"},
		{t: 710 + shift, side: "red", actorID: redSup, x: 6750, y: 8350, wardType: "YELLOW_TRINKET", label: "中路上河眼", earlyCut: 38},
		{t: 880 + shift, side: "blue", actorID: blueADC, x: 10100, y: 4200, wardType: "BLUE_TRINKET", label: "远见探龙坑"},
		{t: 900 + shift, side: "red", actorID: redADC, x: 4850, y: 10150, wardType: "BLUE_TRINKET", label: "远见探先锋"},

		// Late-game Baron / Dragon control & Blue Trinket checks
		{t: 1120 + shift, side: "blue", actorID: blueSup, x: 9850, y: 4900, wardType: "CONTROL_WARD", label: "龙魂区真眼"},
		{t: 1140 + shift, side: "red", actorID: redSup, x: 11050, y: 5500, wardType: "YELLOW_TRINKET", label: "蓝区通道眼"},
		{t: 1290 + shift, side: "blue", actorID: blueADC, x: 5200, y: 10250, wardType: "BLUE_TRINKET", label: "远见探大龙"},
		{t: 1310 + shift, side: "red", actorID: redSup, x: 4400, y: 10550, wardType: "CONTROL_WARD", label: "大龙后墙真眼"},
		{t: 1490 + shift, side: "blue", actorID: blueSup, x: 5650, y: 9700, wardType: "CONTROL_WARD", label: "上河道真眼"},
		{t: 1510 + shift, side: "red", actorID: redADC, x: 9750, y: 4650, wardType: "BLUE_TRINKET", label: "远见照小龙"},
	}

	// Ensure focal pivot windows also enjoy fresh active wards so V fog shines at Rank 1/2/3.
	for idx, pv := range sp.pivots {
		if pv.TimestampSec >= 60 {
			wt := "BLUE_TRINKET"
			actor := blueADC
			if sp.focalSide == "red" {
				actor = redADC
			}
			if idx == 0 {
				wt = "CONTROL_WARD"
				actor = blueSup
				if sp.focalSide == "red" {
					actor = redSup
				}
			}
			blueprints = append(blueprints, wardBlueprint{
				t:        pv.TimestampSec - 20,
				side:     sp.focalSide,
				actorID:  actor,
				x:        clamp(pv.CameraX+260, 1200, 13800),
				y:        clamp(pv.CameraY-220, 1200, 13800),
				wardType: wt,
				label:    "关键团视野",
			})
			opp := oppositeSide(sp.focalSide)
			oppSup := redSup
			if opp == "blue" {
				oppSup = blueSup
			}
			blueprints = append(blueprints, wardBlueprint{
				t:        pv.TimestampSec - 15,
				side:     opp,
				actorID:  oppSup,
				x:        clamp(pv.CameraX-320, 1200, 13800),
				y:        clamp(pv.CameraY+260, 1200, 13800),
				wardType: "YELLOW_TRINKET",
				label:    "敌方河道眼",
			})
		}
	}

	for idx, wb := range blueprints {
		if wb.t < 30 || wb.t > sp.durationSec-20 {
			continue
		}
		radius := 900.0
		expires := wb.t + 90
		switch wb.wardType {
		case "CONTROL_WARD":
			expires = sp.durationSec + 60
		case "BLUE_TRINKET":
			radius = 500.0
			expires = wb.t + 60
		}
		if wb.earlyCut > 0 && wb.t+wb.earlyCut < expires {
			expires = wb.t + wb.earlyCut
		}
		existing = append(existing, contracts.MatchEvent{
			Id:           fmt.Sprintf("sb_w_%d_%d", sp.seed, idx+1),
			TimestampSec: wb.t,
			Type:         "WARD",
			Side:         wb.side,
			ActorId:      wb.actorID,
			X:            wb.x,
			Y:            wb.y,
			LabelCn:      wb.label,
			WardType:     wb.wardType,
			ExpiresAtSec: expires,
			VisionRadius: radius,
		})
	}
	return existing
}

func respawnSeconds(t int) int {
	switch {
	case t < 300:
		return 12
	case t < 600:
		return 18
	case t < 960:
		return 26
	case t < 1320:
		return 34
	default:
		return 44
	}
}

func computeLevel(role string, t int) int {
	// Solo lanes level fastest, jungle slightly behind, bot duo ~1-2 levels below solo.
	var xpCurve float64
	switch role {
	case "TOP", "MID":
		xpCurve = 1.0 + float64(t)/96.0
	case "JUNGLE":
		xpCurve = 1.0 + float64(t)/102.0
	case "ADC":
		xpCurve = 1.0 + float64(t)/112.0
	default: // SUPPORT
		xpCurve = 1.0 + float64(t)/122.0
	}
	lv := int(math.Floor(xpCurve))
	if lv < 1 {
		return 1
	}
	if lv > 18 {
		return 18
	}
	return lv
}

func computeCS(ps participantSpec, t int) int {
	if t < 60 {
		return 0
	}
	activeMin := float64(t-55) / 60.0
	if activeMin < 0 {
		return 0
	}
	// Smooth ramp after 1st clear/wave.
	rate := ps.csRate
	if t < 180 {
		rate *= 0.82
	}
	return int(math.Round(activeMin * rate))
}

func insertRealisticComponents(ps participantSpec, items []contracts.ItemEvent) []contracts.ItemEvent {
	// Keep Match 1 Cho'Gath deliberately dry before 08:35 (515s) so 07:50 leak holds 1380g.
	skipBefore := 0
	if ps.unspentPin != nil {
		for t := range ps.unspentPin {
			if t+40 > skipBefore {
				skipBefore = t + 40
			}
		}
	}

	type comp struct {
		id   int
		name string
		cost int
	}
	var pool []comp
	switch ps.role {
	case "TOP":
		pool = []comp{{1028, "红水晶", 400}, {3067, "燃烧宝石", 800}, {1036, "长剑", 350}}
	case "JUNGLE":
		if ps.championKey == "Chogath" || ps.championKey == "Shyvana" || ps.championKey == "Lillia" {
			pool = []comp{{1028, "红水晶", 400}, {3108, "恶魔法典", 850}}
		} else {
			pool = []comp{{1037, "十字镐", 875}, {1036, "长剑", 350}}
		}
	case "MID":
		pool = []comp{{3108, "恶魔法典", 850}, {1052, "增幅典籍", 400}}
	case "ADC":
		pool = []comp{{1037, "十字镐", 875}, {1036, "长剑", 350}, {1042, "短剑", 250}}
	default: // SUPPORT
		pool = []comp{{1028, "红水晶", 400}, {3067, "燃烧宝石", 800}, {2055, "控制守卫", 75}}
	}

	out := make([]contracts.ItemEvent, 0, len(items)+4)
	compIdx := 0
	for i, it := range items {
		if i > 0 && it.Cost >= 2200 && it.TimestampSec > skipBefore {
			prevT := items[i-1].TimestampSec
			gap := it.TimestampSec - prevT
			midT := prevT + gap/2
			// Only insert basic components in early/mid lane phase (<= 900s) so late-game
			// inventories stay filled with upgraded boots + completed legendaries.
			if gap >= 260 && midT > skipBefore && midT <= 900 && midT < it.TimestampSec-60 {
				c := pool[compIdx%len(pool)]
				compIdx++
				if c.cost <= 875 && c.cost < it.Cost-1300 {
					out = append(out, contracts.ItemEvent{
						TimestampSec: midT,
						ItemId:       c.id,
						ItemNameCn:   c.name,
						Cost:         c.cost,
					})
					it.Cost -= c.cost
				}
			}
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TimestampSec != out[j].TimestampSec {
			return out[i].TimestampSec < out[j].TimestampSec
		}
		return out[i].ItemId < out[j].ItemId
	})
	return out
}

func computeTotalGold(ps participantSpec, t int, killTimes []int, events []contracts.MatchEvent, focalWin bool, focalSide string, dur int, _ int) int {
	if t == 0 {
		return 500
	}
	passive := 0.0
	if t > 55 {
		passive = float64(t-55) * 1.55
	}
	farmRate := 3.45 * ps.goldRate
	switch ps.role {
	case "TOP", "MID", "ADC":
		farmRate = 3.85 * ps.goldRate
	case "JUNGLE":
		farmRate = 3.45 * ps.goldRate
	case "SUPPORT":
		farmRate = 2.05 * ps.goldRate
	}
	farm := 0.0
	if t > 55 {
		farm = float64(t-55) * farmRate
	}
	bonus := 0
	for _, kt := range killTimes {
		if kt <= t {
			bonus += 75
		}
	}
	for _, ev := range events {
		if ev.TimestampSec > t || ev.Side != ps.side {
			continue
		}
		switch ev.Type {
		case "TOWER":
			bonus += 85
		case "BARON":
			bonus += 180
		case "DRAGON":
			bonus += 45
		case "VOIDGRUB":
			bonus += 25
		}
	}
	// Gentle tempo tilt past midgame toward eventual winner.
	winnerSide := focalSide
	if !focalWin {
		winnerSide = oppositeSide(focalSide)
	}
	if t > 900 && ps.side == winnerSide {
		prog := float64(t-900) / math.Max(1, float64(dur-900))
		bonus += int(prog * 360)
	}
	return 500 + int(math.Round(passive+farm)) + bonus
}

// calibrateTeamGold ensures team gold totals stay strictly consistent with participant sums
// and gently nudges non-pinned participants so match-defining 14m gold diffs hit exact targets.
func calibrateTeamGold(sp matchSpec, t int, blueGold, redGold int, pSamples []contracts.ParticipantSample) (int, int) {
	if t < 60 {
		return blueGold, redGold
	}
	// Build smooth envelope diff (blue - red) passing through targetBlueDiff14 at t=840.
	targetBlueDiff14 := sp.goldDiff14
	if sp.focalSide == "red" {
		targetBlueDiff14 = -sp.goldDiff14
	}
	// Match-specific late swing envelope.
	winnerBlue := (sp.focalSide == "blue" && sp.win) || (sp.focalSide == "red" && !sp.win)
	lateDiff := 2800
	if !winnerBlue {
		lateDiff = -2800
	}

	var desiredDiff int
	if t <= 840 {
		prog := float64(t) / 840.0
		desiredDiff = int(math.Round(float64(targetBlueDiff14) * prog * prog * (3 - 2*prog)))
	} else {
		prog := float64(t-840) / math.Max(1, float64(sp.durationSec-840))
		// Delay comeback inflection slightly for dramatic match-1 curve.
		if sp.matchId == "HN10_2624121701" {
			prog = math.Pow(prog, 1.35)
		}
		desiredDiff = int(math.Round(float64(targetBlueDiff14)*(1-prog) + float64(lateDiff)*prog))
	}

	curDiff := blueGold - redGold
	adjust := desiredDiff - curDiff
	// Apply half to each side (avoiding pinned participants) so individual unspent pins stay exact.
	if adjust != 0 {
		blueAdj := adjust / 2
		redAdj := -(adjust - blueAdj)
		applySideGoldAdjust(sp.matchId, sp.participants, t, pSamples, "blue", blueAdj)
		applySideGoldAdjust(sp.matchId, sp.participants, t, pSamples, "red", redAdj)
		blueGold, redGold = 0, 0
		for i, ps := range sp.participants {
			if ps.side == "blue" {
				blueGold += pSamples[i].TotalGold
			} else {
				redGold += pSamples[i].TotalGold
			}
		}
	}
	return blueGold, redGold
}

func applySideGoldAdjust(matchId string, specs []participantSpec, t int, pSamples []contracts.ParticipantSample, side string, delta int) {
	if delta == 0 {
		return
	}
	idxs := make([]int, 0, 5)
	for i, ps := range specs {
		if ps.side != side {
			continue
		}
		if ps.unspentPin != nil {
			if _, pinned := ps.unspentPin[t]; pinned {
				continue
			}
		}
		idxs = append(idxs, i)
	}
	if len(idxs) == 0 {
		return
	}
	per := delta / len(idxs)
	rem := delta - per*len(idxs)
	targets := make([]int, len(idxs))
	copy(targets, idxs)
	// First pass applies equal share respecting wallet caps and spent floor.
	leftover := 0
	for k, idx := range targets {
		d := per
		if k == 0 {
			d += rem
		}
		spent := pSamples[idx].TotalGold - pSamples[idx].UnspentGold
		nt := pSamples[idx].TotalGold + d
		unspent := nt - spent
		capLimit := 1120
		isLeak := matchId == "HN10_2624121701" && specs[idx].id == 2 && t >= 440 && t <= 480
		if d > 0 && !isLeak && unspent > capLimit {
			allowed := capLimit - pSamples[idx].UnspentGold
			if allowed < 0 {
				allowed = 0
			}
			leftover += d - allowed
			nt = pSamples[idx].TotalGold + allowed
			unspent = nt - spent
		} else if d < 0 && nt < spent {
			allowed := spent - pSamples[idx].TotalGold
			leftover += d - allowed
			nt = spent
			unspent = 0
		}
		pSamples[idx].TotalGold = nt
		pSamples[idx].UnspentGold = unspent
	}
	// Redistribute any clamped delta to teammates with headroom (keeps exact gd14).
	for pass := 0; pass < 4 && leftover != 0; pass++ {
		moved := 0
		for _, idx := range targets {
			if leftover == 0 {
				break
			}
			spent := pSamples[idx].TotalGold - pSamples[idx].UnspentGold
			if leftover > 0 {
				headroom := 1120 - pSamples[idx].UnspentGold
				if headroom <= 0 {
					continue
				}
				step := leftover
				if step > headroom {
					step = headroom
				}
				pSamples[idx].TotalGold += step
				pSamples[idx].UnspentGold += step
				leftover -= step
				moved += step
			} else {
				headroom := pSamples[idx].TotalGold - spent
				if headroom <= 0 {
					continue
				}
				step := -leftover
				if step > headroom {
					step = headroom
				}
				pSamples[idx].TotalGold -= step
				pSamples[idx].UnspentGold -= step
				leftover += step
				moved += step
			}
		}
		if moved == 0 {
			break
		}
	}
	// Only if every teammate hit exact floor/cap and we are at t=840, keep 14m diff exact via ADC slot.
	if leftover != 0 && t == 840 && len(targets) > 0 {
		idx := targets[0]
		spent := pSamples[idx].TotalGold - pSamples[idx].UnspentGold
		nt := pSamples[idx].TotalGold + leftover
		if nt >= spent {
			pSamples[idx].TotalGold = nt
			pSamples[idx].UnspentGold = nt - spent
		}
	}
}

func computeFocalWP(focalSide string, t, dur, blueGold, redGold, blueTowers, redTowers, blueDragons, redDragons, blueGrubs, redGrubs int, baronSide string) float64 {
	var goldDiff, towerDiff, dragonDiff, grubDiff float64
	if focalSide == "blue" {
		goldDiff = float64(blueGold - redGold)
		towerDiff = float64(blueTowers - redTowers)
		dragonDiff = float64(blueDragons - redDragons)
		grubDiff = float64(blueGrubs - redGrubs)
	} else {
		goldDiff = float64(redGold - blueGold)
		towerDiff = float64(redTowers - blueTowers)
		dragonDiff = float64(redDragons - blueDragons)
		grubDiff = float64(redGrubs - blueGrubs)
	}

	timeScale := 0.72 + 0.48*(float64(t)/math.Max(1, float64(dur)))
	logit := (goldDiff/2600.0)*timeScale + towerDiff*0.24 + dragonDiff*0.36 + grubDiff*0.14
	if baronSide == focalSide {
		logit += 0.95
	} else if baronSide != "" {
		logit -= 0.95
	}
	wp := 100.0 / (1.0 + math.Exp(-logit))
	wp = clamp(wp, 3.0, 97.0)
	return math.Round(wp*10) / 10
}

func evalPath(path []keyframe, side string, t int, seed int) (float64, float64, float64) {
	if len(path) == 0 {
		f := fountainFor(side)
		return f.x, f.y, 100
	}
	if t <= path[0].t {
		return path[0].x, path[0].y, path[0].hpPct
	}
	last := path[len(path)-1]
	if t >= last.t {
		return last.x, last.y, last.hpPct
	}
	for i := 0; i < len(path)-1; i++ {
		a := path[i]
		b := path[i+1]
		if t >= a.t && t <= b.t {
			dt := float64(b.t - a.t)
			if dt <= 0 {
				return b.x, b.y, b.hpPct
			}
			u := float64(t-a.t) / dt
			// Smoothstep slightly so champions decelerate gently into fights/camps.
			su := u*0.65 + (u*u*(3-2*u))*0.35
			x := a.x + (b.x-a.x)*su
			y := a.y + (b.y-a.y)*su
			hp := a.hpPct + (b.hpPct-a.hpPct)*u

			// Deterministic micro-weave representing kiting/spacing while moving (zero jitter at endpoints).
			weave := math.Sin(u * math.Pi)
			ang := float64(t)*0.11 + float64(seed)*0.37
			x += math.Cos(ang) * 95 * weave
			y += math.Sin(ang*1.13) * 95 * weave
			return x, y, hp
		}
	}
	return last.x, last.y, last.hpPct
}

func oppositeSide(side string) string {
	if side == "blue" {
		return "red"
	}
	return "blue"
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

// Helper to create an authentic lane path between early lane, objective rotations, and late pushes.
func makeLanePath(side, role string, dur int, shiftX, shiftY float64, overrides []keyframe) []keyframe {
	f := fountainFor(side)
	var base []keyframe
	isBlue := side == "blue"

	switch role {
	case "TOP":
		lane := topMidBlue
		if !isBlue {
			lane = topMidRed
		}
		push := topRedT1
		if !isBlue {
			push = topBlueT1
		}
		sideOffX, sideOffY := -520.0, 260.0
		if !isBlue {
			sideOffX, sideOffY = 480.0, 920.0
		}
		base = []keyframe{
			{0, f.x, f.y, 100},
			{35, 1100, 4200, 100},
			{60, lane.x, lane.y, 100},
			{200, lane.x + shiftX, lane.y + shiftY, 82},
			{420, topCorner.x + 250 + sideOffX*0.4, topCorner.y - 450 + sideOffY*0.3, 76},
			{490, baronPit.x + sideOffX*1.6, baronPit.y + sideOffY*0.9, 68},
			{620, lane.x, lane.y, 92},
			{900, push.x*0.5 + lane.x*0.5, push.y*0.5 + lane.y*0.5, 78},
			{1220, baronPit.x + sideOffX*1.5, baronPit.y + sideOffY, 74},
			{1480, midBlue.x + sideOffX*1.2, midBlue.y + sideOffY*0.6, 80},
			{dur, pickWinEnd(isBlue, dur).x + sideOffX, pickWinEnd(isBlue, dur).y + sideOffY*0.5, 86},
		}
		if !isBlue {
			base[1] = keyframe{35, 10400, 14000, 100}
		}
	case "MID":
		lane := midBlue
		if !isBlue {
			lane = midRed
		}
		ox, oy := -580.0, -480.0
		if !isBlue {
			ox, oy = 680.0, 580.0
		}
		base = []keyframe{
			{0, f.x, f.y, 100},
			{35, 4400, 4400, 100},
			{60, lane.x, lane.y, 100},
			{190, lane.x + shiftX, lane.y + shiftY, 86},
			{260, midBlue.x*0.5 + midRed.x*0.5 + ox*0.6, midBlue.y*0.5 + midRed.y*0.5 + oy*0.6, 80},
			{460, baronPit.x + 860 + ox*0.7, baronPit.y - 680 + oy*0.7, 74},
			{620, lane.x, lane.y, 94},
			{890, dragonPit.x - 860 + ox*0.8, dragonPit.y + 820 + oy*0.8, 78},
			{1180, lane.x + ox*0.5, lane.y + oy*0.5, 84},
			{1480, midRed.x + ox*0.8, midRed.y + oy*0.8, 82},
			{dur, pickWinEnd(isBlue, dur).x + ox*0.9, pickWinEnd(isBlue, dur).y - oy*0.4, 88},
		}
		if !isBlue {
			base[1] = keyframe{35, 10600, 10600, 100}
		}
	case "ADC":
		lane := botMidBlue
		if !isBlue {
			lane = botMidRed
		}
		ax, ay := -640.0, -560.0
		if !isBlue {
			ax, ay = 420.0, 1080.0
		}
		base = []keyframe{
			{0, f.x, f.y, 100},
			{35, 4600, 1000, 100},
			{60, lane.x, lane.y, 100},
			{240, lane.x + shiftX, lane.y + shiftY, 88},
			{420, dragonPit.x + ax, dragonPit.y - 980 + ay*0.5, 80},
			{660, lane.x, lane.y, 92},
			{910, botRedT1.x - 520 + ax*0.7, botRedT1.y - 420 + ay*0.9, 84},
			{1160, midBlue.x + 250 + ax*0.9, midBlue.y + 250 + ay*0.9, 86},
			{1480, midRed.x - 450 + ax*0.9, midRed.y - 450 + ay*0.9, 84},
			{dur, pickWinEnd(isBlue, dur).x + ax*0.8, pickWinEnd(isBlue, dur).y + ay*0.8, 90},
		}
		if !isBlue {
			base[1] = keyframe{35, 14000, 10400, 100}
		}
	case "SUPPORT":
		lane := botMidBlue
		if !isBlue {
			lane = botMidRed
		}
		sx, sy := 520.0, -1080.0
		if !isBlue {
			sx, sy = -360.0, 1980.0
		}
		base = []keyframe{
			{0, f.x, f.y, 100},
			{35, 4900, 1180, 100},
			{60, lane.x + 560, lane.y - 360, 100},
			{240, lane.x + shiftX + 520, lane.y + shiftY - 380, 84},
			{450, baronPit.x + 680 + sx*0.7, baronPit.y + sy*0.6 - (map[bool]float64{true: 1100, false: 0}[isBlue]), 78},
			{680, dragonPit.x + 220 + sx*0.8, dragonPit.y + 380 + sy*0.6, 88},
			{920, botRedT1.x - 160 + sx*0.9, botRedT1.y + sy*0.65, 82},
			{1180, baronPit.x + 360 + sx*0.8, baronPit.y - 680 + sy*0.6, 76},
			{1480, midRed.x - 300 + sx*0.9, midRed.y - 600 + sy*0.7, 80},
			{dur, pickWinEnd(isBlue, dur).x + sx*0.9, pickWinEnd(isBlue, dur).y + sy*0.5, 84},
		}
		if !isBlue {
			base[1] = keyframe{35, 13800, 10100, 100}
		}
	}

	// Merge overrides replacing nearby keyframes within 15s, then sort.
	out := make([]keyframe, 0, len(base)+len(overrides))
	for _, b := range base {
		if b.t > dur {
			continue
		}
		skip := false
		for _, o := range overrides {
			if absInt(o.t-b.t) <= 18 {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, b)
		}
	}
	for _, o := range overrides {
		if o.t <= dur {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out
}

func pickWinEnd(isBlue bool, dur int) vec2 {
	_ = dur
	if isBlue {
		return vec2{11200, 11200}
	}
	return vec2{3800, 3800}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func item(t, id int, name string, cost int) contracts.ItemEvent {
	return contracts.ItemEvent{TimestampSec: t, ItemId: id, ItemNameCn: name, Cost: cost}
}

func ev(id string, t int, typ, side string, actor, target int, assisters []int, p vec2, label string) contracts.MatchEvent {
	return contracts.MatchEvent{
		Id:           id,
		TimestampSec: t,
		Type:         typ,
		Side:         side,
		ActorId:      actor,
		TargetId:     target,
		Assisters:    assisters,
		X:            p.x,
		Y:            p.y,
		LabelCn:      label,
	}
}

// =============================================================================
// Match 1: HN10_2624121701 — Chogath (blue) vs Nocturne (red), 33:00 (1980s), WIN
// Comeback: -2100g at 14:00 -> Baron steal/kill at 28:40 (W silence + R/Smite 2920) -> Victory
// =============================================================================
func buildMatch1ChoGathVsNocturne() matchSpec {
	dur := 1980
	choPath := []keyframe{
		{0, blueFountain.x, blueFountain.y, 100},
		{42, bBlueBuff.x, bBlueBuff.y, 100},
		{55, bBlueBuff.x, bBlueBuff.y, 96},    // S16 buff spawn 0:55
		{70, bGromp.x, bGromp.y, 78},          // S16 gromp spawn 1:07
		{98, bWolves.x, bWolves.y, 74},
		{128, bRaptors.x, bRaptors.y, 70},
		{150, bRedBuff.x, bRedBuff.y, 68},
		{168, bKrugs.x, bKrugs.y, 65},
		{178, botScuttle.x, botScuttle.y, 82}, // Scuttle 2:55
		{250, midBlue.x - 400, midBlue.y - 300, 88},
		{310, dragonPit.x - 200, dragonPit.y + 150, 74},
		{440, bWolves.x, bWolves.y, 86},
		{460, topScuttle.x + 150, topScuttle.y + 200, 80},
		{470, 4650, 10150, 62}, // 07:50 grub fight holding 1380g!
		{540, bBlueBuff.x, bBlueBuff.y, 96},
		{700, bRaptors.x, bRaptors.y, 84},
		{840, midBlue.x - 200, midBlue.y - 100, 72},    // 14:00 (-2100g deficit)
		{905, dragonPit.x - 120, dragonPit.y + 80, 76}, // 15:05 dragon trade
		{920, 13050, 3900, 78},                         // 15:20 cross-map bot tower trade
		{1140, bRedBuff.x, bRedBuff.y, 92},
		{1260, baronPit.x + 480, baronPit.y - 550, 74},
		{1500, dragonPit.x + 100, dragonPit.y + 120, 82},
		{1660, rRaptors.x - 350, rRaptors.y - 280, 86},
		{1710, 5650, 9650, 82},
		{1720, 5250, 9950, 68}, // 28:40 decisive Baron execute (W silence + R/Smite 2920)
		{1810, midRedT2.x, midRedT2.y, 84},
		{1920, 12800, 12800, 78},
		{dur, 13900, 13900, 88},
	}

	nocPath := []keyframe{
		{0, redFountain.x, redFountain.y, 100},
		{42, rRedBuff.x, rRedBuff.y, 100},
		{55, rRedBuff.x, rRedBuff.y, 95},
		{72, rKrugs.x, rKrugs.y, 76},
		{102, rRaptors.x, rRaptors.y, 74},
		{130, rWolves.x, rWolves.y, 70},
		{155, rBlueBuff.x, rBlueBuff.y, 68},
		{175, topScuttle.x, topScuttle.y, 80},
		{290, botRedT1.x - 500, botRedT1.y + 200, 72},
		{445, rRedBuff.x, rRedBuff.y, 90},
		{470, 5150, 10650, 76},
		{520, baronPit.x - 80, baronPit.y + 80, 70},
		{720, midRed.x + 150, midRed.y + 120, 86},
		{840, rRaptors.x, rRaptors.y, 88},
		{905, baronPit.x - 100, baronPit.y + 60, 78}, // Takes herald while Cho trades dragon + bot tower
		{1180, midRed.x, midRed.y, 84},
		{1490, dragonPit.x + 300, dragonPit.y + 380, 72},
		{1720, 4850, 10550, 42}, // Gets silenced & loses Baron + life
		{1860, 12900, 12900, 74},
		{dur, 14100, 14100, 12},
	}

	return matchSpec{
		matchId:     "HN10_2624121701",
		gameId:      2624121701,
		queueName:   "单双排位",
		gameVersion: "26.24",
		timestampMs: 1766901600000,
		durationSec: dur,
		win:         true,
		focalSide:   "blue",
		focalId:     2,
		oppId:       7,
		goldDiff14:  -2100,
		seed:        101,
		participants: []participantSpec{
			{
				id: 1, side: "blue", role: "TOP", summonerName: "山岳未动", championKey: "Aatrox", championCn: "亚托克斯", championId: 266,
				goldRate: 0.94, csRate: 7.4, recalls: []int{340, 760, 1180, 1580},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(0, 2003, "生命药水", 50),
					item(340, 3047, "铁板靴", 1200),
					item(760, 6692, "星蚀", 2900),
					item(1180, 6610, "焚天", 3100),
					item(1580, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: makeLanePath("blue", "TOP", dur, -120, 80, []keyframe{
					{470, 3650, 10850, 70},
					{1720, 4150, 10650, 76},
				}),
			},
			{
				id: 2, side: "blue", role: "JUNGLE", summonerName: "深渊巨口#CN1", championKey: "Chogath", championCn: "科加斯", championId: 31, isFocal: true,
				goldRate: 0.98, csRate: 6.4, recalls: []int{215, 515, 860, 1190, 1560, 1790},
				unspentPin: map[int]int{
					470: 1380, // Holding 1380g unspent gold at 07:50 grub fight!
				},
				items: []contracts.ItemEvent{
					item(0, 1102, "踏苔蜥", 450), item(0, 2003, "生命药水", 50),
					item(215, 1001, "速度之靴", 300),
					// No buy before 07:50 -> carries 1380g into grub pit fight!
					item(515, 3068, "日炎圣盾", 2700),
					item(860, 3111, "水银之靴", 1250),
					item(1190, 3084, "心之钢", 3000),
					item(1560, 3742, "亡者的板甲", 2900),
					item(1790, 4401, "自然之力", 2800),
				},
				path: choPath,
			},
			{
				id: 3, side: "blue", role: "MID", summonerName: "青丘夜雪", championKey: "Ahri", championCn: "阿狸", championId: 103,
				goldRate: 1.00, csRate: 8.1, recalls: []int{320, 710, 1100, 1520, 1800},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(0, 2003, "生命药水", 50),
					item(320, 3020, "法师之靴", 1100),
					item(710, 3118, "残疫", 2700),
					item(1100, 4645, "影焰", 3200),
					item(1520, 3157, "中娅沙漏", 3250),
					item(1800, 3089, "灭世者的死亡之帽", 3500),
				},
				path: makeLanePath("blue", "MID", dur, -100, -100, []keyframe{
					{470, 6150, 9150, 68},
					{1720, 6250, 9450, 80},
				}),
			},
			{
				id: 4, side: "blue", role: "ADC", summonerName: "虚空星芒", championKey: "Kaisa", championCn: "卡莎", championId: 145,
				goldRate: 1.06, csRate: 8.8, recalls: []int{360, 750, 1120, 1500, 1790},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(0, 2003, "生命药水", 50),
					item(360, 3006, "狂战士胫甲", 1100),
					item(750, 6672, "海妖杀手", 3000),
					item(1120, 3124, "鬼索的狂暴之刃", 3000),
					item(1500, 3115, "纳什之牙", 2900),
					item(1790, 3157, "中娅沙漏", 3250),
				},
				path: makeLanePath("blue", "ADC", dur, 120, -60, []keyframe{
					{905, dragonPit.x + 280, dragonPit.y - 160, 84},
					{920, 13950, 3250, 86},
					{1720, 6150, 8250, 88},
				}),
			},
			{
				id: 5, side: "blue", role: "SUPPORT", summonerName: "沉锚深海", championKey: "Nautilus", championCn: "诺提勒斯", championId: 111,
				goldRate: 0.90, csRate: 1.2, recalls: []int{390, 810, 1210, 1620},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(0, 2003, "生命药水", 50),
					item(390, 3009, "轻灵之靴", 1000),
					item(810, 3190, "钢铁烈阳之匣", 2200),
					item(1210, 3050, "基克的聚合", 2200),
					item(1620, 3109, "骑士之誓", 2300),
				},
				path: makeLanePath("blue", "SUPPORT", dur, 150, -100, []keyframe{
					{470, 5450, 8450, 56},
					{920, 13950, 4700, 74},
					{1720, 5050, 8850, 72},
				}),
			},
			{
				id: 6, side: "red", role: "TOP", summonerName: "荒漠狂鳄", championKey: "Renekton", championCn: "雷克顿", championId: 58,
				goldRate: 1.04, csRate: 8.0, recalls: []int{330, 720, 1140, 1540},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(0, 2003, "生命药水", 50),
					item(330, 3047, "铁板靴", 1200),
					item(720, 6692, "星蚀", 2900),
					item(1140, 3071, "黑色切割者", 3000),
					item(1540, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: makeLanePath("red", "TOP", dur, -180, -100, []keyframe{
					{470, 4150, 11650, 82},
					{1720, 4100, 11750, 58},
				}),
			},
			{
				id: 7, side: "red", role: "JUNGLE", summonerName: "关灯猎影", championKey: "Nocturne", championCn: "魔腾", championId: 56,
				goldRate: 1.06, csRate: 7.2, recalls: []int{230, 560, 940, 1300, 1620},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(0, 2003, "生命药水", 50),
					item(230, 3073, "实验性海克斯科技板甲", 3000),
					item(560, 3047, "铁板靴", 1200),
					item(940, 3071, "黑色切割者", 3000),
					item(1300, 6333, "死亡之舞", 3300),
					item(1620, 3026, "守护天使", 3200),
				},
				path: nocPath,
			},
			{
				id: 8, side: "red", role: "MID", summonerName: "魔偶织音", championKey: "Orianna", championCn: "奥莉安娜", championId: 61,
				goldRate: 1.05, csRate: 8.6, recalls: []int{340, 740, 1160, 1570},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(0, 2003, "生命药水", 50),
					item(340, 3020, "法师之靴", 1100),
					item(740, 6655, "卢登的伙伴", 2850),
					item(1160, 4645, "影焰", 3200),
					item(1570, 3089, "灭世者的死亡之帽", 3500),
				},
				path: makeLanePath("red", "MID", dur, 140, 100, []keyframe{
					{470, 6550, 10150, 82},
					{1720, 6200, 11050, 52},
				}),
			},
			{
				id: 9, side: "red", role: "ADC", summonerName: "暴走萝莉", championKey: "Jinx", championCn: "金克丝", championId: 222,
				goldRate: 1.03, csRate: 8.7, recalls: []int{370, 780, 1180, 1590},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(0, 2003, "生命药水", 50),
					item(370, 3006, "狂战士胫甲", 1100),
					item(780, 3032, "育恩塔尔荒野箭", 3000),
					item(1180, 3085, "卢安娜的飓风", 2650),
					item(1590, 3031, "无尽之刃", 3450),
				},
				path: makeLanePath("red", "ADC", dur, 180, 120, []keyframe{
					{1720, 7350, 10450, 48},
				}),
			},
			{
				id: 10, side: "red", role: "SUPPORT", summonerName: "幽魂锁链", championKey: "Thresh", championCn: "锤石", championId: 412,
				goldRate: 0.96, csRate: 1.1, recalls: []int{400, 820, 1240, 1650},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(0, 2003, "生命药水", 50),
					item(400, 3158, "明朗之靴", 900),
					item(820, 3190, "钢铁烈阳之匣", 2200),
					item(1240, 3109, "骑士之誓", 2300),
					item(1650, 3107, "救赎", 2300),
				},
				path: makeLanePath("red", "SUPPORT", dur, 140, 100, []keyframe{
					{470, 6050, 11250, 74},
					{1720, 5650, 11650, 40},
				}),
			},
		},
		events: []contracts.MatchEvent{
			ev("m1_w1", 170, "WARD", "blue", 2, 0, nil, botScuttle, "河道视野"),
			ev("m1_sk1", 210, "KILL", "red", 6, 1, []int{7}, vec2{1650, 12800}, "雷克顿配合魔腾击杀亚托克斯"),
			ev("m1_sk2", 245, "KILL", "blue", 2, 8, []int{3}, vec2{7200, 7400}, "科加斯中路反蹲击杀奥莉安娜"),
			ev("m1_d1", 315, "DRAGON", "red", 7, 0, []int{9, 10}, dragonPit, "土龙"),
			ev("m1_sk3", 325, "KILL", "red", 9, 5, []int{7, 10}, vec2{10200, 4200}, "金克丝小龙团收下诺提勒斯"),
			ev("m1_sk4", 370, "KILL", "blue", 4, 9, []int{5, 2}, vec2{12700, 1500}, "卡莎下路反杀金克丝"),
			ev("m1_sk5", 410, "KILL", "red", 8, 3, []int{7}, vec2{7600, 7600}, "奥莉安娜单线配合击杀阿狸"),
			ev("m1_k1", 470, "KILL", "red", 7, 2, []int{6, 8}, vec2{4650, 10150}, "魔腾击杀科加斯"),
			ev("m1_g1", 495, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 1/3"),
			ev("m1_sk6", 500, "KILL", "red", 6, 1, []int{7}, vec2{3950, 11400}, "雷克顿巢虫后追杀亚托克斯"),
			ev("m1_g2", 505, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 2/3"),
			ev("m1_g3", 515, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 3/3"),
			ev("m1_sk7", 565, "KILL", "blue", 1, 6, []int{2}, vec2{1800, 13200}, "亚托克斯上野反打雷克顿"),
			ev("m1_sk8", 590, "KILL", "red", 7, 4, []int{9, 10}, vec2{13100, 2400}, "魔腾越塔击杀卡莎"),
			ev("m1_k2", 620, "KILL", "red", 8, 3, []int{7}, vec2{7200, 7200}, "奥莉安娜单杀阿狸"),
			ev("m1_sk9", 690, "KILL", "blue", 2, 10, []int{4, 5}, vec2{10600, 4800}, "科加斯下河道一口斩杀锤石"),
			ev("m1_sk10", 710, "KILL", "red", 9, 5, []int{10}, vec2{13400, 1900}, "金克丝下路换掉诺提勒斯"),
			ev("m1_t1", 730, "TOWER", "red", 6, 0, nil, topBlueT1, "上路一塔"),
			ev("m1_d2", 740, "DRAGON", "red", 7, 0, []int{9, 10}, dragonPit, "火龙"),
			ev("m1_sk11", 755, "KILL", "red", 6, 2, []int{7, 8}, vec2{9650, 4700}, "火龙团雷克顿终结科加斯"),
			ev("m1_sk12", 800, "KILL", "blue", 3, 8, []int{2}, vec2{7450, 7350}, "阿狸魅惑反杀奥莉安娜"),
			ev("m1_sk13", 850, "KILL", "red", 8, 3, []int{7}, vec2{7800, 7850}, "奥莉安娜抓中击杀阿狸"),
			ev("m1_h1", 905, "HERALD", "red", 7, 0, []int{6}, baronPit, "峡谷先锋"),
			ev("m1_sk14", 908, "KILL", "red", 7, 1, []int{6}, vec2{4700, 10600}, "魔腾先锋团击杀亚托克斯"),
			ev("m1_d3", 910, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "水龙"),
			ev("m1_t2", 920, "TOWER", "blue", 4, 0, []int{2, 5}, botRedT1, "下路一塔"),
			ev("m1_sk15", 980, "KILL", "blue", 4, 10, []int{2, 5}, vec2{13600, 3800}, "卡莎追击收下锤石"),
			ev("m1_sk16", 1035, "KILL", "red", 9, 4, []int{8, 10}, vec2{6200, 6800}, "金克丝守塔收割卡莎"),
			ev("m1_t3", 1040, "TOWER", "red", 7, 0, []int{8}, midBlueT1, "中路一塔"),
			ev("m1_sk17", 1095, "KILL", "blue", 2, 6, []int{1, 3}, vec2{2400, 13400}, "科加斯绕后击杀雷克顿"),
			ev("m1_sk18", 1155, "KILL", "red", 6, 1, []int{7}, vec2{3200, 13800}, "雷克顿边路反杀亚托克斯"),
			ev("m1_k3", 1180, "KILL", "blue", 4, 9, []int{2, 5}, vec2{12800, 2200}, "卡莎反杀金克丝"),
			ev("m1_sk19", 1240, "KILL", "blue", 3, 7, []int{2, 5}, vec2{8100, 9400}, "阿狸抓红F6秒杀魔腾"),
			ev("m1_sk20", 1290, "KILL", "red", 8, 5, []int{7, 10}, vec2{6400, 8600}, "奥莉安娜大招留住诺提勒斯"),
			ev("m1_sk21", 1310, "KILL", "blue", 1, 6, []int{2}, vec2{2200, 13600}, "亚托克斯单带反杀雷克顿"),
			ev("m1_sk22", 1405, "KILL", "blue", 4, 9, []int{2, 5}, vec2{7900, 7900}, "卡莎飞身切死金克丝"),
			ev("m1_sk23", 1430, "KILL", "red", 7, 3, []int{8}, vec2{8600, 8300}, "魔腾关灯单抓阿狸"),
			ev("m1_d4", 1500, "DRAGON", "blue", 2, 0, []int{3, 4, 5}, dragonPit, "水龙"),
			ev("m1_k4", 1515, "KILL", "blue", 2, 10, []int{4}, vec2{10100, 4600}, "科加斯斩杀锤石"),
			ev("m1_sk24", 1520, "KILL", "blue", 2, 7, []int{3, 4, 5}, vec2{10300, 4800}, "科加斯龙坑斩杀魔腾"),
			ev("m1_sk25", 1530, "KILL", "red", 9, 5, []int{8, 10}, vec2{10500, 4500}, "金克丝换掉诺提勒斯"),
			ev("m1_sk26", 1600, "KILL", "blue", 3, 10, []int{2, 4}, vec2{5600, 9600}, "阿狸河道秒杀锤石"),
			ev("m1_sk27", 1610, "KILL", "blue", 1, 6, []int{3}, vec2{3400, 12900}, "亚托克斯击杀雷克顿"),
			ev("m1_sk28", 1640, "KILL", "red", 6, 1, []int{8}, vec2{4200, 13400}, "雷克顿边路换掉亚托克斯"),
			ev("m1_w2", 1680, "WARD", "blue", 5, 0, nil, vec2{5450, 9950}, "龙坑真眼"),
			ev("m1_b1", 1720, "BARON", "blue", 2, 0, []int{1, 3, 4, 5}, baronPit, "大龙 W沉默+双惩2920"),
			ev("m1_k5", 1724, "KILL", "blue", 2, 7, []int{1, 3}, vec2{4850, 10550}, "科加斯抢龙斩魔腾"),
			ev("m1_k6", 1729, "KILL", "blue", 4, 8, []int{3, 5}, vec2{6200, 11050}, "卡莎击杀奥莉安娜"),
			ev("m1_sk29", 1732, "KILL", "blue", 2, 6, []int{1, 4, 5}, vec2{4200, 11600}, "科加斯盛宴收下雷克顿"),
			ev("m1_sk30", 1735, "KILL", "blue", 4, 10, []int{2, 3}, vec2{5700, 11500}, "卡莎追击团灭收下锤石"),
			ev("m1_t4", 1810, "TOWER", "blue", 4, 0, []int{1, 2, 3}, midRedT1, "中路一塔"),
			ev("m1_sk31", 1855, "KILL", "red", 8, 3, []int{9}, vec2{10200, 10300}, "奥莉安娜守高地换掉阿狸"),
			ev("m1_t5", 1860, "TOWER", "blue", 1, 0, []int{2, 4}, midRedT2, "中路二塔"),
			ev("m1_sk32", 1880, "KILL", "blue", 1, 6, []int{2, 3, 5}, vec2{11200, 11200}, "亚托克斯高地斩杀雷克顿"),
			ev("m1_t6", 1920, "TOWER", "blue", 4, 0, []int{1, 2, 3, 5}, vec2{11400, 11400}, "高地塔"),
			ev("m1_k7", 1940, "KILL", "blue", 3, 9, []int{4}, vec2{12700, 12700}, "阿狸收割金克丝"),
			ev("m1_sk33", 1948, "KILL", "blue", 4, 8, []int{3, 5}, vec2{13200, 13000}, "卡莎基地击杀奥莉安娜"),
			ev("m1_t7", 1960, "TOWER", "blue", 2, 0, []int{1, 3, 4, 5}, vec2{13600, 13600}, "门牙塔"),
		},
		pivots: []contracts.PivotPoint{
			{
				Rank: 1, TimestampSec: 1720, DeltaWp: 27.4,
				HeadlineCn:         "大龙坑口沉默双惩斩杀",
				DetailCn:           "科加斯于 28:40 贴坑交 W 沉默封死魔腾惩戒，接 R 盛宴与惩戒合计 2920 斩杀纳什男爵并完成团战逆转。",
				FocusParticipantId: 2, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 2550, FromY: 8450, ToX: 4850, ToY: 10350, Kind: "optimal", LabelCn: "最优：W沉默双惩"},
					{FromX: 5450, FromY: 9650, ToX: 7750, ToY: 8450, Kind: "actual", LabelCn: "避雷：退守放龙"},
				},
			},
			{
				Rank: 2, TimestampSec: 470, DeltaWp: -14.8,
				HeadlineCn:         "巢虫前揣千金接团阵亡",
				DetailCn:           "07:50 巢虫争夺战科加斯身上携带 1380g 未回城消费，装备落后半个大件被魔腾连环收割丢三虫。",
				FocusParticipantId: 2, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 4050, FromY: 9200, ToX: 4950, ToY: 10800, Kind: "actual", LabelCn: "实际：接巢虫"},
					{FromX: 4050, FromY: 9200, ToX: 2550, ToY: 7900, Kind: "optimal", LabelCn: "最优：回城补装"},
				},
			},
			{
				Rank: 3, TimestampSec: 920, DeltaWp: 12.6,
				HeadlineCn:         "弃先锋换龙推下止损",
				DetailCn:           "14 分钟经济落后 2100g 时果断放弃上半区峡谷先锋，转下连拿水龙与下路一塔完成跨图资源止损。",
				FocusParticipantId: 2, CameraX: botRedT1.x, CameraY: botRedT1.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 9866, FromY: 4414, ToX: 13600, ToY: 4300, Kind: "optimal", LabelCn: "最优：换龙推塔"},
					{FromX: 9866, FromY: 4414, ToX: 7200, ToY: 7100, Kind: "actual", LabelCn: "避雷：硬争先锋"},
				},
			},
		},
	}
}

// =============================================================================
// Match 2: HN10_2624121702 — Graves (red) vs LeeSin (blue), 27:20 (1640s), LOSS
// =============================================================================
func buildMatch2GravesVsLeeSin() matchSpec {
	dur := 1640
	gravesPath := []keyframe{
		{0, redFountain.x, redFountain.y, 100},
		{42, rRedBuff.x, rRedBuff.y, 100},
		{55, rRedBuff.x, rRedBuff.y, 96},
		{72, rKrugs.x, rKrugs.y, 82},
		{108, rRaptors.x, rRaptors.y, 78},
		{140, rWolves.x, rWolves.y, 76},
		{168, rBlueBuff.x, rBlueBuff.y, 74},
		{200, 4950, 9650, 84},
		{220, 4650, 9750, 45}, // 03:40 scuttle skirmish without mid/top prio
		{350, rRaptors.x, rRaptors.y, 88},
		{480, 6250, 9150, 80}, // 08:00 late grubs contest
		{650, rBlueBuff.x, rBlueBuff.y, 92},
		{840, midRed.x - 100, midRed.y - 150, 76},
		{980, dragonPit.x + 260, dragonPit.y + 380, 74},
		{1190, rRaptors.x, rRaptors.y, 86},
		{1330, 6550, 6850, 52}, // 22:10 overstay mid tier-2
		{1490, 12400, 12400, 76},
		{dur, 14100, 14100, 18},
	}

	leePath := []keyframe{
		{0, blueFountain.x, blueFountain.y, 100},
		{42, bRedBuff.x, bRedBuff.y, 100},
		{55, bRedBuff.x, bRedBuff.y, 94},
		{82, bRaptors.x, bRaptors.y, 82},
		{115, bWolves.x, bWolves.y, 80},
		{145, bBlueBuff.x, bBlueBuff.y, 76},
		{180, 3850, 9150, 88},
		{220, 3950, 9550, 72}, // First blood at 03:40
		{380, botMidBlue.x + 300, botMidBlue.y + 100, 80},
		{480, 4950, 10350, 82},
		{720, midBlue.x + 250, midBlue.y + 200, 88},
		{920, baronPit.x, baronPit.y, 76},
		{1200, dragonPit.x, dragonPit.y, 84},
		{1330, 5750, 6650, 78}, // Punishes Graves overstay
		{1520, 12100, 12100, 88},
		{dur, 13800, 13800, 92},
	}

	return matchSpec{
		matchId:     "HN10_2624121702",
		gameId:      2624121702,
		queueName:   "单双排位",
		gameVersion: "26.24",
		timestampMs: 1766898000000,
		durationSec: dur,
		win:         false,
		focalSide:   "red",
		focalId:     7,
		oppId:       2,
		goldDiff14:  -1450,
		seed:        202,
		participants: []participantSpec{
			{
				id: 1, side: "blue", role: "TOP", summonerName: "宗师敲钟", championKey: "Jax", championCn: "贾克斯", championId: 24,
				goldRate: 1.05, csRate: 8.2, recalls: []int{340, 740, 1140, 1480},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(340, 3047, "铁板靴", 1200),
					item(740, 3078, "三相之力", 3333), item(1140, 6610, "焚天", 3100),
					item(1480, 3153, "破败王者之刃", 3200),
				},
				path: makeLanePath("blue", "TOP", dur, 160, 100, []keyframe{
					{220, 3650, 10550, 76},
					{480, 3850, 10950, 84},
				}),
			},
			{
				id: 2, side: "blue", role: "JUNGLE", summonerName: "神龙摆尾", championKey: "LeeSin", championCn: "李青", championId: 64,
				goldRate: 1.09, csRate: 6.8, recalls: []int{255, 580, 940, 1290},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(255, 3111, "水银之靴", 1250),
					item(580, 6692, "星蚀", 2900), item(940, 6610, "焚天", 3100),
					item(1290, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: leePath,
			},
			{
				id: 3, side: "blue", role: "MID", summonerName: "暗黑星云", championKey: "Syndra", championCn: "辛德拉", championId: 134,
				goldRate: 1.06, csRate: 8.5, recalls: []int{330, 730, 1120, 1460},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(330, 3020, "法师之靴", 1100),
					item(730, 6655, "卢登的伙伴", 2850), item(1120, 4645, "影焰", 3200),
					item(1460, 3089, "灭世者的死亡之帽", 3500),
				},
				path: makeLanePath("blue", "MID", dur, 120, 80, []keyframe{
					{220, 5050, 8750, 84},
					{1330, 5450, 5650, 82},
				}),
			},
			{
				id: 4, side: "blue", role: "ADC", summonerName: "探险秘术", championKey: "Ezreal", championCn: "伊泽瑞尔", championId: 81,
				goldRate: 1.04, csRate: 8.6, recalls: []int{360, 760, 1160, 1500},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(360, 3158, "明朗之靴", 900),
					item(760, 3078, "三相之力", 3333), item(1160, 3042, "魔切", 2900),
					item(1500, 6694, "赛瑞尔达的怨恨", 3000),
				},
				path: makeLanePath("blue", "ADC", dur, 100, 40, []keyframe{
					{1330, 4550, 6150, 88},
				}),
			},
			{
				id: 5, side: "blue", role: "SUPPORT", summonerName: "破晓铁盾", championKey: "Leona", championCn: "蕾欧娜", championId: 89,
				goldRate: 0.96, csRate: 1.1, recalls: []int{390, 820, 1220},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(390, 3047, "铁板靴", 1200),
					item(820, 3190, "钢铁烈阳之匣", 2200), item(1220, 3109, "骑士之誓", 2300),
				},
				path: makeLanePath("blue", "SUPPORT", dur, 80, 120, []keyframe{
					{1330, 6450, 5850, 78},
				}),
			},
			{
				id: 6, side: "red", role: "TOP", summonerName: "回旋镖兽", championKey: "Gnar", championCn: "纳尔", championId: 150,
				goldRate: 0.93, csRate: 7.2, recalls: []int{350, 790, 1210},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(350, 3047, "铁板靴", 1200),
					item(790, 3078, "三相之力", 3333), item(1210, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: makeLanePath("red", "TOP", dur, -120, -140, nil),
			},
			{
				id: 7, side: "red", role: "JUNGLE", summonerName: "霰弹行者#CN2", championKey: "Graves", championCn: "格雷福斯", championId: 104, isFocal: true,
				goldRate: 0.95, csRate: 6.7, recalls: []int{260, 560, 910, 1250, 1420},
				items: []contracts.ItemEvent{
					item(0, 1103, "风行狐", 450), item(0, 2003, "生命药水", 50),
					item(260, 1001, "速度之靴", 300),
					item(560, 6676, "收集者", 3000),
					item(910, 3047, "铁板靴", 1200),
					item(1250, 3142, "幽梦之灵", 2800),
					item(1420, 3036, "多米尼克领主的致意", 3100),
				},
				path: gravesPath,
			},
			{
				id: 8, side: "red", role: "MID", summonerName: "海克斯先驱", championKey: "Viktor", championCn: "维克托", championId: 112,
				goldRate: 0.94, csRate: 7.9, recalls: []int{350, 770, 1180},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(350, 3020, "法师之靴", 1100),
					item(770, 2503, "黯炎火炬", 2800), item(1180, 6653, "兰德里的折磨", 3000),
				},
				path: makeLanePath("red", "MID", dur, 140, 160, []keyframe{
					{1330, 7650, 7850, 56},
				}),
			},
			{
				id: 9, side: "red", role: "ADC", summonerName: "穿云箭矢", championKey: "Varus", championCn: "韦鲁斯", championId: 110,
				goldRate: 0.95, csRate: 7.8, recalls: []int{370, 810, 1220},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(370, 3006, "狂战士胫甲", 1100),
					item(810, 3153, "破败王者之刃", 3200), item(1220, 3124, "鬼索的狂暴之刃", 3000),
				},
				path: makeLanePath("red", "ADC", dur, -100, -100, nil),
			},
			{
				id: 10, side: "red", role: "SUPPORT", summonerName: "弗雷厚盾", championKey: "Braum", championCn: "布隆", championId: 201,
				goldRate: 0.88, csRate: 1.0, recalls: []int{420, 860, 1260},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(420, 3111, "水银之靴", 1250),
					item(860, 3190, "钢铁烈阳之匣", 2200), item(1260, 3109, "骑士之誓", 2300),
				},
				path: makeLanePath("red", "SUPPORT", dur, -80, -120, nil),
			},
		},
		events: []contracts.MatchEvent{
			ev("m2_k1", 220, "KILL", "blue", 2, 7, []int{1, 3}, vec2{4650, 9750}, "盲僧一血格雷福斯"),
			ev("m2_sk1", 285, "KILL", "red", 7, 3, []int{8}, vec2{7400, 7500}, "格雷福斯抓中击杀辛德拉"),
			ev("m2_sk2", 340, "KILL", "blue", 4, 10, []int{5, 2}, vec2{12800, 1800}, "伊泽瑞尔下路击杀布隆"),
			ev("m2_sk3", 380, "KILL", "red", 9, 5, []int{7, 10}, vec2{11200, 3200}, "韦鲁斯反杀蕾欧娜"),
			ev("m2_d1", 390, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "水龙"),
			ev("m2_sk4", 415, "KILL", "blue", 1, 6, []int{2}, vec2{2100, 13400}, "贾克斯上路单杀纳尔"),
			ev("m2_g1", 480, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 1/3"),
			ev("m2_g2", 490, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 2/3"),
			ev("m2_sk5", 495, "KILL", "blue", 2, 7, []int{1}, vec2{5300, 10100}, "盲僧巢虫后追杀男枪"),
			ev("m2_g3", 500, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 3/3"),
			ev("m2_sk6", 570, "KILL", "red", 7, 5, []int{9, 10}, vec2{12200, 2600}, "格雷福斯抓下收下蕾欧娜"),
			ev("m2_sk7", 620, "KILL", "blue", 3, 8, []int{2}, vec2{7200, 7400}, "辛德拉推球击杀维克托"),
			ev("m2_sk8", 680, "KILL", "red", 8, 3, []int{7}, vec2{7900, 7800}, "维克托反打辛德拉"),
			ev("m2_t1", 720, "TOWER", "blue", 1, 0, []int{2}, topRedT1, "上路一塔"),
			ev("m2_sk9", 745, "KILL", "red", 9, 4, []int{7, 10}, vec2{10600, 4000}, "韦鲁斯小龙团击杀伊泽"),
			ev("m2_d2", 760, "DRAGON", "red", 7, 0, []int{9, 10}, dragonPit, "风龙"),
			ev("m2_sk10", 815, "KILL", "blue", 2, 7, []int{3}, vec2{8400, 8800}, "盲僧野区抓死格雷福斯"),
			ev("m2_sk11", 870, "KILL", "blue", 1, 6, []int{2}, vec2{3800, 13800}, "贾克斯单带击杀纳尔"),
			ev("m2_sk12", 900, "KILL", "red", 7, 2, []int{8}, vec2{5600, 9800}, "格雷福斯河道反杀李青"),
			ev("m2_h1", 920, "HERALD", "blue", 2, 0, []int{3}, baronPit, "峡谷先锋"),
			ev("m2_t2", 950, "TOWER", "blue", 2, 0, []int{3}, midRedT1, "中路一塔"),
			ev("m2_sk13", 990, "KILL", "blue", 4, 9, []int{5}, vec2{11400, 2900}, "伊泽瑞尔下路击杀韦鲁斯"),
			ev("m2_sk14", 1045, "KILL", "blue", 3, 7, []int{2, 5}, vec2{8100, 8600}, "辛德拉爆发秒杀男枪"),
			ev("m2_k2", 1120, "KILL", "red", 7, 4, []int{10}, vec2{12600, 1800}, "格雷福斯击杀伊泽瑞尔"),
			ev("m2_sk15", 1140, "KILL", "red", 6, 1, []int{7}, vec2{4200, 13900}, "纳尔拍墙换掉贾克斯"),
			ev("m2_sk16", 1190, "KILL", "blue", 2, 10, []int{4, 5}, vec2{9600, 4600}, "盲僧龙团踢杀布隆"),
			ev("m2_d3", 1200, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "土龙"),
			ev("m2_sk17", 1250, "KILL", "red", 9, 5, []int{8}, vec2{8600, 7400}, "韦鲁斯中路点死蕾欧娜"),
			ev("m2_k3", 1330, "KILL", "blue", 2, 7, []int{3, 5}, vec2{6550, 6850}, "盲僧开团秒杀男枪"),
			ev("m2_k4", 1334, "KILL", "blue", 3, 8, []int{2}, vec2{7650, 7850}, "辛德拉收割维克托"),
			ev("m2_b1", 1380, "BARON", "blue", 2, 0, []int{1, 3, 4, 5}, baronPit, "大龙"),
			ev("m2_sk18", 1410, "KILL", "red", 7, 3, []int{9}, vec2{9800, 9600}, "格雷福斯高地反杀辛德拉"),
			ev("m2_sk19", 1470, "KILL", "blue", 4, 9, []int{2, 5}, vec2{9900, 10100}, "伊泽瑞尔大龙推进收韦鲁斯"),
			ev("m2_t3", 1490, "TOWER", "blue", 4, 0, []int{1, 2, 3}, midRedT2, "中路二塔"),
			ev("m2_sk20", 1525, "KILL", "blue", 1, 6, []int{2}, vec2{10800, 11000}, "贾克斯跳斩纳尔"),
			ev("m2_t4", 1560, "TOWER", "blue", 1, 0, []int{2, 4}, vec2{11400, 11400}, "高地塔"),
			ev("m2_sk21", 1595, "KILL", "blue", 2, 7, []int{3, 4}, vec2{12800, 12800}, "盲僧高地击杀格雷福斯"),
			ev("m2_t5", 1620, "TOWER", "blue", 4, 0, []int{1, 2, 3, 5}, vec2{13600, 13600}, "门牙塔"),
			ev("m2_sk22", 1630, "KILL", "blue", 3, 10, []int{4, 5}, vec2{13400, 13500}, "辛德拉收尾击杀布隆"),
		},
		pivots: []contracts.PivotPoint{
			{
				Rank: 1, TimestampSec: 1330, DeltaWp: -21.5,
				HeadlineCn:         "中路二塔贪线被开崩盘",
				DetailCn:           "22:10 无闪现状态下仍在中塔下贪炮车线，遭蕾欧娜与盲僧先手双杀连丢纳什男爵。",
				FocusParticipantId: 7, CameraX: 6550, CameraY: 6850, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 7850, FromY: 8150, ToX: 6350, ToY: 6650, Kind: "actual", LabelCn: "实际：前压贪线"},
					{FromX: 7850, FromY: 8150, ToX: 9550, ToY: 9150, Kind: "optimal", LabelCn: "最优：控河道眼"},
				},
			},
			{
				Rank: 2, TimestampSec: 220, DeltaWp: -12.3,
				HeadlineCn:         "无线权强争河蟹送一血",
				DetailCn:           "03:40 上中双线被推时强行接上河蟹，被贾克斯辛德拉包夹交出一血并丧失上半区节奏。",
				FocusParticipantId: 7, CameraX: topScuttle.x, CameraY: topScuttle.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 5800, FromY: 9600, ToX: 4150, ToY: 9700, Kind: "actual", LabelCn: "实际：硬争上蟹"},
					{FromX: 5800, FromY: 9600, ToX: 7200, ToY: 8100, Kind: "optimal", LabelCn: "最优：让上换下"},
				},
			},
			{
				Rank: 3, TimestampSec: 480, DeltaWp: -10.4,
				HeadlineCn:         "巢虫晚到被盲僧连收三只",
				DetailCn:           "08:00 巢虫刷新仍停在蓝区刷野晚到 12 秒，无法进坑导致李青无损控下全部三只巢虫。",
				FocusParticipantId: 7, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 6500, FromY: 9000, ToX: 4950, ToY: 10350, Kind: "actual", LabelCn: "实际：迟到接团"},
					{FromX: 6500, FromY: 9000, ToX: 8250, ToY: 7400, Kind: "optimal", LabelCn: "最优：转下拿龙"},
				},
			},
		},
	}
}

// =============================================================================
// Match 3: HN10_2624121703 — Shyvana (blue, 26.6 VGU) vs JarvanIV (red), 31:10 (1870s), WIN
// =============================================================================
func buildMatch3ShyvanaVsJarvanIV() matchSpec {
	dur := 1870
	shyvPath := []keyframe{
		{0, blueFountain.x, blueFountain.y, 100},
		{42, bRedBuff.x, bRedBuff.y, 100},
		{55, bRedBuff.x, bRedBuff.y, 96},
		{69, bKrugs.x, bKrugs.y, 82},
		{90, bRaptors.x, bRaptors.y, 79},
		{116, bWolves.x, bWolves.y, 78},
		{138, bBlueBuff.x, bBlueBuff.y, 76},
		{160, bGromp.x, bGromp.y, 78}, // 2:40 blazing fast full clear!
		{178, topScuttle.x, topScuttle.y, 88},
		{310, dragonPit.x, dragonPit.y, 84},
		{470, bWolves.x, bWolves.y, 96},
		{500, 4850, 10150, 80}, // 08:20 two voidgrubs secured
		{700, dragonPit.x - 150, dragonPit.y + 120, 86},
		{840, midBlue.x + 150, midBlue.y + 100, 90},
		{900, 5350, 10050, 66}, // 15:00 Herald unstoppable R escape from J4 cataclysm!
		{920, baronPit.x + 960, baronPit.y - 820, 58},
		{1140, dragonPit.x, dragonPit.y, 88},
		{1420, midRed.x - 200, midRed.y - 200, 86},
		{1530, 9650, 4550, 74}, // 25:30 Dragon soul sweep!
		{1690, baronPit.x, baronPit.y, 90},
		{dur, 13800, 13800, 92},
	}

	j4Path := []keyframe{
		{0, redFountain.x, redFountain.y, 100},
		{42, rBlueBuff.x, rBlueBuff.y, 100},
		{55, rBlueBuff.x, rBlueBuff.y, 94},
		{78, rGromp.x, rGromp.y, 80},
		{108, rWolves.x, rWolves.y, 76},
		{142, rRaptors.x, rRaptors.y, 74},
		{172, rRedBuff.x, rRedBuff.y, 72},
		{210, botScuttle.x, botScuttle.y, 82},
		{500, 5550, 10750, 60},
		{720, midRed.x, midRed.y, 84},
		{900, 4650, 10550, 76}, // Cataclysm misses escaping Shyvana
		{1160, dragonPit.x + 300, dragonPit.y + 260, 64},
		{1530, 10450, 5050, 22},
		{dur, 14100, 14100, 10},
	}

	return matchSpec{
		matchId:     "HN10_2624121703",
		gameId:      2624121703,
		queueName:   "单双排位",
		gameVersion: "26.24",
		timestampMs: 1766894400000,
		durationSec: dur,
		win:         true,
		focalSide:   "blue",
		focalId:     2,
		oppId:       7,
		goldDiff14:  1850,
		seed:        303,
		participants: []participantSpec{
			{
				id: 1, side: "blue", role: "TOP", summonerName: "纳祖芒盾", championKey: "KSante", championCn: "奎桑提", championId: 897,
				goldRate: 1.02, csRate: 7.9, recalls: []int{340, 750, 1140, 1580},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(340, 3047, "铁板靴", 1200),
					item(750, 6662, "冰脉护手", 2900), item(1140, 6664, "空灵之辉", 2900),
					item(1580, 6665, "千变者贾修", 3200),
				},
				path: makeLanePath("blue", "TOP", dur, 120, 80, []keyframe{
					{500, 3850, 10850, 84},
					{1530, 9050, 5450, 78},
				}),
			},
			{
				id: 2, side: "blue", role: "JUNGLE", summonerName: "烬焰龙裔#CN1", championKey: "Shyvana", championCn: "希瓦娜", championId: 102, isFocal: true,
				goldRate: 1.12, csRate: 8.1, recalls: []int{210, 460, 820, 1190, 1580},
				items: []contracts.ItemEvent{
					item(0, 1102, "踏苔蜥", 450), item(0, 2003, "生命药水", 50),
					item(210, 1001, "速度之靴", 300),
					item(460, 3115, "纳什之牙", 2900),
					item(820, 3158, "明朗之靴", 900),
					item(1190, 3116, "瑞莱的冰晶节杖", 2600),
					item(1580, 6653, "兰德里的折磨", 3000),
				},
				path: shyvPath,
			},
			{
				id: 3, side: "blue", role: "MID", summonerName: "黄沙帝皇", championKey: "Azir", championCn: "阿兹尔", championId: 268,
				goldRate: 1.07, csRate: 8.9, recalls: []int{330, 710, 1090, 1480},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(330, 3020, "法师之靴", 1100),
					item(710, 3115, "纳什之牙", 2900), item(1090, 4645, "影焰", 3200),
					item(1480, 3157, "中娅沙漏", 3250),
				},
				path: makeLanePath("blue", "MID", dur, 100, 100, []keyframe{
					{1530, 8450, 4750, 82},
				}),
			},
			{
				id: 4, side: "blue", role: "ADC", summonerName: "皮城准星", championKey: "Caitlyn", championCn: "凯特琳", championId: 51,
				goldRate: 1.05, csRate: 8.7, recalls: []int{360, 740, 1140, 1570},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(360, 3006, "狂战士胫甲", 1100),
					item(740, 6676, "收集者", 3000), item(1140, 3031, "无尽之刃", 3450),
					item(1570, 3094, "疾射火炮", 2650),
				},
				path: makeLanePath("blue", "ADC", dur, 120, 60, []keyframe{
					{1530, 8550, 3550, 88},
				}),
			},
			{
				id: 5, side: "blue", role: "SUPPORT", summonerName: "仙灵护盾", championKey: "Lulu", championCn: "璐璐", championId: 117,
				goldRate: 0.94, csRate: 0.9, recalls: []int{400, 820, 1240, 1600},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(400, 3158, "明朗之靴", 900),
					item(820, 6617, "月石再生器", 2200), item(1240, 3504, "炽热香炉", 2200),
					item(1600, 3107, "救赎", 2300),
				},
				path: makeLanePath("blue", "SUPPORT", dur, 100, 80, []keyframe{
					{1530, 9250, 3250, 82},
				}),
			},
			{
				id: 6, side: "red", role: "TOP", summonerName: "暗裔剑影", championKey: "Aatrox", championCn: "亚托克斯", championId: 266,
				goldRate: 0.95, csRate: 7.4, recalls: []int{340, 770, 1180},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(340, 3047, "铁板靴", 1200),
					item(770, 6692, "星蚀", 2900), item(1180, 6610, "焚天", 3100),
				},
				path: makeLanePath("red", "TOP", dur, -100, -100, []keyframe{
					{500, 4450, 11750, 78},
				}),
			},
			{
				id: 7, side: "red", role: "JUNGLE", summonerName: "德玛皇旗", championKey: "JarvanIV", championCn: "嘉文四世", championId: 59,
				goldRate: 0.92, csRate: 6.1, recalls: []int{250, 610, 990, 1380},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(250, 3047, "铁板靴", 1200),
					item(610, 6610, "焚天", 3100), item(990, 3071, "黑色切割者", 3000),
					item(1380, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: j4Path,
			},
			{
				id: 8, side: "red", role: "MID", summonerName: "灵魄魅狐", championKey: "Ahri", championCn: "阿狸", championId: 103,
				goldRate: 0.96, csRate: 7.8, recalls: []int{330, 750, 1160},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(330, 3020, "法师之靴", 1100),
					item(750, 3118, "残疫", 2700), item(1160, 4645, "影焰", 3200),
				},
				path: makeLanePath("red", "MID", dur, 120, 80, nil),
			},
			{
				id: 9, side: "red", role: "ADC", summonerName: "电浆猎手", championKey: "Kaisa", championCn: "卡莎", championId: 145,
				goldRate: 0.96, csRate: 8.0, recalls: []int{380, 790, 1200},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(380, 3006, "狂战士胫甲", 1100),
					item(790, 6672, "海妖杀手", 3000), item(1200, 3124, "鬼索的狂暴之刃", 3000),
				},
				path: makeLanePath("red", "ADC", dur, -120, -100, nil),
			},
			{
				id: 10, side: "red", role: "SUPPORT", summonerName: "深潜重锚", championKey: "Nautilus", championCn: "诺提勒斯", championId: 111,
				goldRate: 0.90, csRate: 1.1, recalls: []int{410, 850, 1260},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(410, 3111, "水银之靴", 1250),
					item(850, 3190, "钢铁烈阳之匣", 2200), item(1260, 3050, "基克的聚合", 2200),
				},
				path: makeLanePath("red", "SUPPORT", dur, -80, -80, nil),
			},
		},
		events: []contracts.MatchEvent{
			ev("m3_w1", 165, "WARD", "blue", 2, 0, nil, topScuttle, "2:40全清控视野"),
			ev("m3_sk1", 215, "KILL", "blue", 2, 7, []int{3}, vec2{10200, 5200}, "希瓦娜河道抓杀皇子"),
			ev("m3_sk2", 265, "KILL", "red", 8, 3, []int{7}, vec2{7400, 7500}, "阿狸魅惑击杀阿兹尔"),
			ev("m3_d1", 315, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "风龙"),
			ev("m3_sk3", 335, "KILL", "blue", 4, 10, []int{2, 5}, vec2{10500, 3900}, "凯特琳风龙团狙杀泰坦"),
			ev("m3_sk4", 390, "KILL", "red", 6, 1, []int{7}, vec2{2100, 13200}, "亚托克斯上野反打奎桑提"),
			ev("m3_sk5", 435, "KILL", "blue", 3, 8, []int{2}, vec2{7100, 7300}, "阿兹尔推进击杀阿狸"),
			ev("m3_g1", 500, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 1/3"),
			ev("m3_k1", 508, "KILL", "blue", 2, 7, []int{1}, vec2{5550, 10750}, "希瓦娜反打皇子"),
			ev("m3_g2", 510, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 2/3"),
			ev("m3_g3", 520, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 3/3"),
			ev("m3_sk6", 585, "KILL", "red", 9, 5, []int{10}, vec2{12800, 1900}, "卡莎下路击杀璐璐"),
			ev("m3_sk7", 635, "KILL", "blue", 2, 10, []int{4, 5}, vec2{11200, 3600}, "希瓦娜龙区抓下杀泰坦"),
			ev("m3_d2", 700, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "火龙"),
			ev("m3_sk8", 715, "KILL", "blue", 4, 9, []int{2, 5}, vec2{10200, 4200}, "凯特琳收割卡莎"),
			ev("m3_sk9", 770, "KILL", "red", 7, 2, []int{6, 8}, vec2{6200, 8800}, "皇子框杀希瓦娜"),
			ev("m3_t1", 810, "TOWER", "blue", 4, 0, []int{5}, botRedT1, "下路一塔"),
			ev("m3_sk10", 830, "KILL", "blue", 1, 6, []int{3}, vec2{3200, 13600}, "奎桑提越塔斩杀亚托克斯"),
			ev("m3_h1", 900, "HERALD", "blue", 2, 0, []int{1, 3}, baronPit, "峡谷先锋"),
			ev("m3_sk11", 965, "KILL", "red", 8, 3, []int{7}, vec2{7900, 7700}, "阿狸抓中反杀阿兹尔"),
			ev("m3_sk12", 1020, "KILL", "blue", 2, 8, []int{3, 5}, vec2{8400, 8100}, "希瓦娜喷吐秒杀阿狸"),
			ev("m3_t2", 1040, "TOWER", "blue", 2, 0, []int{3}, midRedT1, "中路一塔"),
			ev("m3_sk13", 1095, "KILL", "red", 9, 4, []int{10}, vec2{11500, 4200}, "卡莎边路换掉凯特琳"),
			ev("m3_d3", 1140, "DRAGON", "blue", 2, 0, []int{3, 4, 5}, dragonPit, "火龙听牌"),
			ev("m3_sk14", 1210, "KILL", "blue", 3, 7, []int{2}, vec2{8200, 9100}, "阿兹尔推回击杀皇子"),
			ev("m3_sk15", 1280, "KILL", "red", 6, 1, []int{8}, vec2{4100, 12800}, "亚托克斯单带击杀奎桑提"),
			ev("m3_sk16", 1345, "KILL", "blue", 2, 6, []int{1, 4}, vec2{5600, 10600}, "希瓦娜野区收割亚托克斯"),
			ev("m3_sk17", 1410, "KILL", "red", 7, 2, []int{9, 10}, vec2{7800, 7200}, "皇子卡野反杀希瓦娜"),
			ev("m3_d4", 1530, "DRAGON", "blue", 2, 0, []int{1, 3, 4, 5}, dragonPit, "炼狱龙魂"),
			ev("m3_k2", 1534, "KILL", "blue", 2, 7, []int{3, 5}, vec2{10450, 5050}, "希瓦娜喷吐秒皇子"),
			ev("m3_k3", 1539, "KILL", "blue", 4, 9, []int{2, 3}, vec2{11350, 4450}, "凯特琳收割卡莎"),
			ev("m3_sk18", 1545, "KILL", "blue", 2, 10, []int{1, 4, 5}, vec2{9800, 3900}, "希瓦娜龙团追杀泰坦"),
			ev("m3_b1", 1690, "BARON", "blue", 2, 0, []int{1, 3, 4, 5}, baronPit, "大龙"),
			ev("m3_sk19", 1710, "KILL", "blue", 3, 8, []int{2, 5}, vec2{9200, 9600}, "阿兹尔高地前击杀阿狸"),
			ev("m3_t3", 1740, "TOWER", "blue", 4, 0, []int{1, 2, 3}, midRedT2, "中路二塔"),
			ev("m3_sk20", 1785, "KILL", "blue", 2, 6, []int{1, 4}, vec2{11100, 10800}, "希瓦娜破塔斩杀亚托克斯"),
			ev("m3_t4", 1810, "TOWER", "blue", 2, 0, []int{1, 3, 4, 5}, vec2{11400, 11400}, "高地塔"),
			ev("m3_sk21", 1835, "KILL", "blue", 4, 9, []int{2, 5}, vec2{12800, 12800}, "凯特琳门牙收割卡莎"),
			ev("m3_t5", 1850, "TOWER", "blue", 4, 0, []int{1, 2, 3, 5}, vec2{13600, 13600}, "门牙塔"),
		},
		pivots: []contracts.PivotPoint{
			{
				Rank: 1, TimestampSec: 1530, DeltaWp: 22.8,
				HeadlineCn:         "龙魂团变身喷吐收割全场",
				DetailCn:           "25:30 希瓦娜满怒变身越过皇子大招直线喷吐融化前排与卡莎，稳控炼狱龙魂锁定胜局。",
				FocusParticipantId: 2, CameraX: dragonPit.x, CameraY: dragonPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 8750, FromY: 4850, ToX: 10450, ToY: 5550, Kind: "optimal", LabelCn: "最优：R飞扑喷吐"},
					{FromX: 8750, FromY: 4850, ToX: 8050, ToY: 6650, Kind: "actual", LabelCn: "避雷：原地拉龙"},
				},
			},
			{
				Rank: 2, TimestampSec: 900, DeltaWp: 14.2,
				HeadlineCn:         "先锋不可阻挡飞离皇子框",
				DetailCn:           "15:00 控下先锋瞬间遭皇子天崩地裂留人，新版希瓦娜凭 R 不可阻挡丝血飞离大招保住先锋眼。",
				FocusParticipantId: 2, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 4950, FromY: 10350, ToX: 6650, ToY: 9150, Kind: "optimal", LabelCn: "最优：R穿墙脱框"},
					{FromX: 4950, FromY: 10350, ToX: 3550, ToY: 11750, Kind: "actual", LabelCn: "避雷：交闪撞墙"},
				},
			},
			{
				Rank: 3, TimestampSec: 500, DeltaWp: 9.6,
				HeadlineCn:         "速刷压级稳控两只巢虫",
				DetailCn:           "依托 2:40 全清建立等级差，08:20 巢虫争夺战反杀嘉文四世并抢下两只巢虫稳固上半区主动。",
				FocusParticipantId: 2, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 3900, FromY: 9450, ToX: 5400, ToY: 10750, Kind: "optimal", LabelCn: "最优：卡级进坑"},
					{FromX: 3900, FromY: 9450, ToX: 2800, ToY: 7950, Kind: "actual", LabelCn: "避雷：让出巢虫"},
				},
			},
		},
	}
}

// =============================================================================
// Match 4: HN10_2624121704 — Vi (blue) vs Khazix (red), 29:40 (1780s), WIN
// =============================================================================
func buildMatch4ViVsKhaZix() matchSpec {
	dur := 1780
	viPath := []keyframe{
		{0, blueFountain.x, blueFountain.y, 100},
		{42, bBlueBuff.x, bBlueBuff.y, 100},
		{55, bBlueBuff.x, bBlueBuff.y, 96},
		{70, bGromp.x, bGromp.y, 82},
		{102, bWolves.x, bWolves.y, 80},
		{136, bRaptors.x, bRaptors.y, 78},
		{162, bRedBuff.x, bRedBuff.y, 76},
		{190, botScuttle.x, botScuttle.y, 86},
		{380, dragonPit.x, dragonPit.y, 84},
		{510, baronPit.x - 100, baronPit.y - 60, 78},
		{685, botMidRed.x - 100, botMidRed.y - 120, 90},
		{700, 13050, 4150, 62}, // 11:40 bot dive snowball
		{920, baronPit.x + 120, baronPit.y - 100, 82},
		{1140, midBlue.x + 300, midBlue.y + 300, 88},
		{1160, 9650, 4850, 72}, // 19:20 smite shield break + R lock on Kha'Zix!
		{1420, baronPit.x, baronPit.y, 84},
		{1610, 4850, 10250, 76}, // 26:50 force Baron + lock carry
		{dur, 13900, 13900, 90},
	}

	khaPath := []keyframe{
		{0, redFountain.x, redFountain.y, 100},
		{42, rRedBuff.x, rRedBuff.y, 100},
		{55, rRedBuff.x, rRedBuff.y, 92},
		{75, rKrugs.x, rKrugs.y, 78},
		{108, rRaptors.x, rRaptors.y, 76},
		{142, rWolves.x, rWolves.y, 74},
		{168, rBlueBuff.x, rBlueBuff.y, 72},
		{200, topScuttle.x, topScuttle.y, 82},
		{495, baronPit.x + 80, baronPit.y + 100, 76},
		{700, rBlueBuff.x, rBlueBuff.y, 84},
		{960, dragonPit.x + 280, dragonPit.y + 320, 70},
		{1160, 10350, 4250, 20}, // Locked by Vi R
		{1450, rRaptors.x, rRaptors.y, 82},
		{1610, 6450, 11450, 32},
		{dur, 14200, 14200, 14},
	}

	return matchSpec{
		matchId:     "HN10_2624121704",
		gameId:      2624121704,
		queueName:   "单双排位",
		gameVersion: "26.24",
		timestampMs: 1766890800000,
		durationSec: dur,
		win:         true,
		focalSide:   "blue",
		focalId:     2,
		oppId:       7,
		goldDiff14:  1620,
		seed:        404,
		participants: []participantSpec{
			{
				id: 1, side: "blue", role: "TOP", summonerName: "怒气双段", championKey: "Renekton", championCn: "雷克顿", championId: 58,
				goldRate: 1.03, csRate: 7.8, recalls: []int{340, 740, 1140, 1520},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(340, 3047, "铁板靴", 1200),
					item(740, 6692, "星蚀", 2900), item(1140, 3071, "黑色切割者", 3000),
					item(1520, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: makeLanePath("blue", "TOP", dur, 100, 60, nil),
			},
			{
				id: 2, side: "blue", role: "JUNGLE", summonerName: "皮城铁拳#CN1", championKey: "Vi", championCn: "蔚", championId: 254, isFocal: true,
				goldRate: 1.10, csRate: 6.9, recalls: []int{245, 590, 960, 1310, 1650},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(0, 2003, "生命药水", 50),
					item(245, 1001, "速度之靴", 300),
					item(590, 6610, "焚天", 3100),
					item(960, 3111, "水银之靴", 1250),
					item(1310, 3071, "黑色切割者", 3000),
					item(1650, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: viPath,
			},
			{
				id: 3, side: "blue", role: "MID", summonerName: "发条拉球", championKey: "Orianna", championCn: "奥莉安娜", championId: 61,
				goldRate: 1.05, csRate: 8.6, recalls: []int{320, 720, 1120, 1500},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(320, 3020, "法师之靴", 1100),
					item(720, 6655, "卢登的伙伴", 2850), item(1120, 4645, "影焰", 3200),
					item(1500, 3089, "灭世者的死亡之帽", 3500),
				},
				path: makeLanePath("blue", "MID", dur, 120, 100, []keyframe{
					{1160, 8650, 5250, 82},
				}),
			},
			{
				id: 4, side: "blue", role: "ADC", summonerName: "鱼骨火箭", championKey: "Jinx", championCn: "金克丝", championId: 222,
				goldRate: 1.09, csRate: 9.0, recalls: []int{350, 730, 1130, 1500},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(350, 3006, "狂战士胫甲", 1100),
					item(730, 3032, "育恩塔尔荒野箭", 3000), item(1130, 3085, "卢安娜的飓风", 2650),
					item(1500, 3031, "无尽之刃", 3450),
				},
				path: makeLanePath("blue", "ADC", dur, 100, -40, []keyframe{
					{700, 13250, 2950, 82},
				}),
			},
			{
				id: 5, side: "blue", role: "SUPPORT", summonerName: "灯笼引魂", championKey: "Thresh", championCn: "锤石", championId: 412,
				goldRate: 0.96, csRate: 1.0, recalls: []int{400, 810, 1220, 1560},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(400, 3158, "明朗之靴", 900),
					item(810, 3190, "钢铁烈阳之匣", 2200), item(1220, 3109, "骑士之誓", 2300),
					item(1560, 3107, "救赎", 2300),
				},
				path: makeLanePath("blue", "SUPPORT", dur, 120, -60, []keyframe{
					{700, 13950, 3650, 54},
				}),
			},
			{
				id: 6, side: "red", role: "TOP", summonerName: "灯柱宗师", championKey: "Jax", championCn: "贾克斯", championId: 24,
				goldRate: 0.96, csRate: 7.5, recalls: []int{350, 770, 1180},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(350, 3047, "铁板靴", 1200),
					item(770, 3078, "三相之力", 3333), item(1180, 6610, "焚天", 3100),
				},
				path: makeLanePath("red", "TOP", dur, -120, -100, nil),
			},
			{
				id: 7, side: "red", role: "JUNGLE", summonerName: "孤立无援", championKey: "Khazix", championCn: "卡兹克", championId: 121,
				goldRate: 0.94, csRate: 6.5, recalls: []int{250, 620, 990, 1380},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(250, 3158, "明朗之靴", 900),
					item(620, 6698, "渎神九头蛇", 3200), item(990, 3142, "幽梦之灵", 2800),
					item(1380, 6694, "赛瑞尔达的怨恨", 3000),
				},
				path: khaPath,
			},
			{
				id: 8, side: "red", role: "MID", summonerName: "黑暗元首", championKey: "Syndra", championCn: "辛德拉", championId: 134,
				goldRate: 0.96, csRate: 7.9, recalls: []int{340, 760, 1180},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(340, 3020, "法师之靴", 1100),
					item(760, 6655, "卢登的伙伴", 2850), item(1180, 4645, "影焰", 3200),
				},
				path: makeLanePath("red", "MID", dur, 100, 120, nil),
			},
			{
				id: 9, side: "red", role: "ADC", summonerName: "奥术跃迁", championKey: "Ezreal", championCn: "伊泽瑞尔", championId: 81,
				goldRate: 0.94, csRate: 7.8, recalls: []int{370, 780, 1200},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(370, 3158, "明朗之靴", 900),
					item(780, 3078, "三相之力", 3333), item(1200, 3042, "魔切", 2900),
				},
				path: makeLanePath("red", "ADC", dur, -100, -100, []keyframe{
					{700, 14150, 4850, 18},
				}),
			},
			{
				id: 10, side: "red", role: "SUPPORT", summonerName: "日蚀护卫", championKey: "Leona", championCn: "蕾欧娜", championId: 89,
				goldRate: 0.89, csRate: 1.0, recalls: []int{420, 840, 1240},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(420, 3047, "铁板靴", 1200),
					item(840, 3190, "钢铁烈阳之匣", 2200), item(1240, 3109, "骑士之誓", 2300),
				},
				path: makeLanePath("red", "SUPPORT", dur, -80, -80, []keyframe{
					{700, 13350, 5250, 15},
				}),
			},
		},
		events: []contracts.MatchEvent{
			ev("m4_sk1", 215, "KILL", "blue", 2, 7, []int{1}, vec2{4300, 9600}, "蔚河蟹抓死卡兹克"),
			ev("m4_sk2", 275, "KILL", "red", 8, 3, []int{7}, vec2{7500, 7400}, "辛德拉中路击杀奥莉安娜"),
			ev("m4_sk3", 335, "KILL", "blue", 4, 9, []int{2, 5}, vec2{12800, 1900}, "金克丝下路击杀伊泽"),
			ev("m4_d1", 380, "DRAGON", "blue", 2, 0, []int{4, 5}, dragonPit, "土龙"),
			ev("m4_sk4", 415, "KILL", "red", 6, 1, []int{7}, vec2{2200, 13200}, "贾克斯上野反杀雷克顿"),
			ev("m4_sk5", 455, "KILL", "blue", 2, 8, []int{3}, vec2{7200, 7200}, "蔚Q闪锁死辛德拉"),
			ev("m4_g1", 500, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 1/3"),
			ev("m4_g2", 510, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 2/3"),
			ev("m4_g3", 520, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 3/3"),
			ev("m4_sk6", 535, "KILL", "blue", 1, 6, []int{2}, vec2{4200, 10800}, "雷克顿巢虫后斩贾克斯"),
			ev("m4_sk7", 590, "KILL", "red", 7, 2, []int{8, 10}, vec2{6200, 8800}, "卡兹克野区反蹲杀蔚"),
			ev("m4_sk8", 630, "KILL", "red", 9, 5, []int{10}, vec2{12600, 2100}, "伊泽瑞尔对拼换掉锤石"),
			ev("m4_k1", 700, "KILL", "blue", 4, 9, []int{2, 5}, vec2{14150, 4850}, "越塔击杀伊泽瑞尔"),
			ev("m4_k2", 704, "KILL", "blue", 2, 10, []int{4, 5}, vec2{13350, 5250}, "蔚击杀蕾欧娜"),
			ev("m4_t1", 720, "TOWER", "blue", 4, 0, []int{2, 5}, botRedT1, "下路一塔"),
			ev("m4_sk9", 790, "KILL", "blue", 2, 7, []int{3, 4}, vec2{8400, 7400}, "蔚野区抓死卡兹克"),
			ev("m4_sk10", 850, "KILL", "red", 6, 1, []int{7}, vec2{3200, 13600}, "贾克斯单杀雷克顿"),
			ev("m4_sk11", 900, "KILL", "blue", 3, 8, []int{2}, vec2{5600, 9900}, "奥莉安娜拉球秒杀辛德拉"),
			ev("m4_h1", 920, "HERALD", "blue", 2, 0, []int{1, 3}, baronPit, "峡谷先锋"),
			ev("m4_sk12", 990, "KILL", "red", 7, 2, []int{8, 9}, vec2{8800, 8200}, "卡兹克孤立切死蔚"),
			ev("m4_t2", 1020, "TOWER", "blue", 2, 0, []int{3}, midRedT1, "中路一塔"),
			ev("m4_sk13", 1065, "KILL", "blue", 4, 10, []int{2, 5}, vec2{9200, 7600}, "金克丝触发被动杀蕾欧娜"),
			ev("m4_k3", 1160, "KILL", "blue", 2, 7, []int{3, 4}, vec2{10350, 4250}, "惩戒破盾锁杀螳螂"),
			ev("m4_sk14", 1165, "KILL", "blue", 3, 8, []int{2, 4}, vec2{9600, 4800}, "奥莉安娜冲击波收辛德拉"),
			ev("m4_d2", 1175, "DRAGON", "blue", 2, 0, []int{3, 4, 5}, dragonPit, "水龙"),
			ev("m4_sk15", 1255, "KILL", "red", 9, 4, []int{10}, vec2{10600, 6200}, "伊泽瑞尔抓下换掉金克丝"),
			ev("m4_sk16", 1315, "KILL", "blue", 2, 6, []int{1, 3}, vec2{8800, 9200}, "蔚推进锁死贾克斯"),
			ev("m4_t3", 1340, "TOWER", "blue", 4, 0, []int{2, 3}, midRedT2, "中路二塔"),
			ev("m4_sk17", 1410, "KILL", "red", 7, 2, []int{6, 8}, vec2{9400, 10200}, "卡兹克高地前偷杀蔚"),
			ev("m4_sk18", 1485, "KILL", "blue", 2, 9, []int{4, 5}, vec2{8600, 8400}, "蔚大招强开秒伊泽瑞尔"),
			ev("m4_k4", 1610, "KILL", "blue", 2, 8, []int{3, 4}, vec2{5650, 10850}, "蔚大招锁死辛德拉"),
			ev("m4_sk19", 1615, "KILL", "blue", 4, 7, []int{2, 5}, vec2{6400, 11400}, "金克丝火箭收割螳螂"),
			ev("m4_b1", 1625, "BARON", "blue", 2, 0, []int{1, 3, 4, 5}, baronPit, "大龙"),
			ev("m4_sk20", 1695, "KILL", "blue", 2, 10, []int{1, 3, 4}, vec2{11200, 11200}, "蔚破高地击杀蕾欧娜"),
			ev("m4_t4", 1710, "TOWER", "blue", 4, 0, []int{1, 2, 3}, vec2{11400, 11400}, "高地塔"),
			ev("m4_sk21", 1740, "KILL", "blue", 1, 6, []int{2, 5}, vec2{12800, 12800}, "雷克顿基地斩贾克斯"),
			ev("m4_t5", 1760, "TOWER", "blue", 2, 0, []int{1, 3, 4, 5}, vec2{13600, 13600}, "门牙塔"),
		},
		pivots: []contracts.PivotPoint{
			{
				Rank: 1, TimestampSec: 1160, DeltaWp: 19.7,
				HeadlineCn:         "惩戒破法盾大招锁死螳螂",
				DetailCn:           "19:20 龙坑前先手惩戒打掉卡兹克女妖/护盾再交 R 锁死，衔接奥莉安娜冲击波秒杀打野连控小龙。",
				FocusParticipantId: 2, CameraX: dragonPit.x, CameraY: dragonPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 9000, FromY: 5200, ToX: 10550, ToY: 4150, Kind: "optimal", LabelCn: "最优：惩戒接R"},
					{FromX: 9000, FromY: 5200, ToX: 7750, ToY: 6600, Kind: "actual", LabelCn: "避雷：空交R撞盾"},
				},
			},
			{
				Rank: 2, TimestampSec: 700, DeltaWp: 15.1,
				HeadlineCn:         "越下路塔击杀双人滚雪球",
				DetailCn:           "11:40 趁敌方卡兹克露头蓝区果断三人越下路塔零换二并拔掉一塔，金克丝提前起飞。",
				FocusParticipantId: 2, CameraX: botRedT1.x, CameraY: botRedT1.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 12600, FromY: 3200, ToX: 14150, ToY: 4650, Kind: "optimal", LabelCn: "最优：三人越塔"},
					{FromX: 12600, FromY: 3200, ToX: 11000, ToY: 2000, Kind: "actual", LabelCn: "避雷：撤退刷野"},
				},
			},
			{
				Rank: 3, TimestampSec: 1610, DeltaWp: 11.4,
				HeadlineCn:         "先手大龙逼团秒杀敌方核",
				DetailCn:           "26:50 排空视野后假开大龙逼辛德拉走位失误，蔚直接闪现 Q+R 秒杀中单顺势拿下男爵。",
				FocusParticipantId: 2, CameraX: baronPit.x, CameraY: baronPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 4450, FromY: 9650, ToX: 5850, ToY: 11050, Kind: "optimal", LabelCn: "最优：闪Q锁中单"},
					{FromX: 4450, FromY: 9650, ToX: 3050, ToY: 11050, Kind: "actual", LabelCn: "避雷：盲目拉龙"},
				},
			},
		},
	}
}

// =============================================================================
// Match 5: HN10_2624121705 — XinZhao (red) vs Lillia (blue), 25:50 (1550s), LOSS
// =============================================================================
func buildMatch5XinZhaoVsLillia() matchSpec {
	dur := 1550
	xinPath := []keyframe{
		{0, redFountain.x, redFountain.y, 100},
		{42, rBlueBuff.x, rBlueBuff.y, 100},
		{55, rBlueBuff.x, rBlueBuff.y, 95},
		{80, rGromp.x, rGromp.y, 82},
		{118, rWolves.x, rWolves.y, 80},
		{158, botScuttle.x, botScuttle.y, 90},
		{200, 7350, 5650, 72}, // 03:20 river invade kill on Lillia!
		{420, rRaptors.x, rRaptors.y, 92},
		{500, baronPit.x + 120, baronPit.y + 100, 78},
		{720, midRed.x - 200, midRed.y - 200, 86},
		{840, dragonPit.x + 300, dragonPit.y + 200, 82},
		{870, 10150, 4550, 32}, // 14:30 kited by Lillia at dragon pit
		{1100, rBlueBuff.x, rBlueBuff.y, 86},
		{1290, bBlueBuff.x + 200, bBlueBuff.y - 100, 78},
		{1310, 4150, 6550, 24}, // 21:50 caught deep in enemy jungle
		{dur, 14100, 14100, 20},
	}

	lilliaPath := []keyframe{
		{0, blueFountain.x, blueFountain.y, 100},
		{42, bRedBuff.x, bRedBuff.y, 100},
		{55, bRedBuff.x, bRedBuff.y, 92},
		{82, bKrugs.x, bKrugs.y, 80},
		{120, bRaptors.x, bRaptors.y, 72},
		{200, 6650, 5150, 22}, // Invaded at 03:20
		{380, bBlueBuff.x, bBlueBuff.y, 92},
		{510, baronPit.x - 100, baronPit.y - 60, 82},
		{870, 9250, 4950, 88}, // Kites XinZhao mercilessly
		{1140, midBlue.x + 300, midBlue.y + 300, 90},
		{1310, 3250, 6850, 84}, // Catches XinZhao with sleep!
		{1420, baronPit.x, baronPit.y, 88},
		{dur, 13800, 13800, 92},
	}

	return matchSpec{
		matchId:     "HN10_2624121705",
		gameId:      2624121705,
		queueName:   "单双排位",
		gameVersion: "26.24",
		timestampMs: 1766887200000,
		durationSec: dur,
		win:         false,
		focalSide:   "red",
		focalId:     7,
		oppId:       2,
		goldDiff14:  -980,
		seed:        505,
		participants: []participantSpec{
			{
				id: 1, side: "blue", role: "TOP", summonerName: "远古巨兽", championKey: "Gnar", championCn: "纳尔", championId: 150,
				goldRate: 1.03, csRate: 7.9, recalls: []int{340, 740, 1140},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(340, 3047, "铁板靴", 1200),
					item(740, 3078, "三相之力", 3333), item(1140, 3053, "斯特拉克的挑战护手", 3200),
				},
				path: makeLanePath("blue", "TOP", dur, 100, 80, nil),
			},
			{
				id: 2, side: "blue", role: "JUNGLE", summonerName: "梦境小鹿", championKey: "Lillia", championCn: "莉莉娅", championId: 876,
				goldRate: 1.11, csRate: 7.7, recalls: []int{270, 610, 960, 1340},
				items: []contracts.ItemEvent{
					item(0, 1102, "踏苔蜥", 450), item(270, 3009, "轻灵之靴", 1000),
					item(610, 6653, "兰德里的折磨", 3000), item(960, 4629, "星界驱驰", 3000),
					item(1340, 3157, "中娅沙漏", 3250),
				},
				path: lilliaPath,
			},
			{
				id: 3, side: "blue", role: "MID", summonerName: "光荣进化", championKey: "Viktor", championCn: "维克托", championId: 112,
				goldRate: 1.06, csRate: 8.6, recalls: []int{330, 720, 1120},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(330, 3020, "法师之靴", 1100),
					item(720, 2503, "黯炎火炬", 2800), item(1120, 6653, "兰德里的折磨", 3000),
				},
				path: makeLanePath("blue", "MID", dur, 120, 100, []keyframe{
					{870, 8450, 5650, 86},
					{1310, 4650, 5650, 82},
				}),
			},
			{
				id: 4, side: "blue", role: "ADC", summonerName: "惩戒之箭", championKey: "Varus", championCn: "韦鲁斯", championId: 110,
				goldRate: 1.04, csRate: 8.5, recalls: []int{360, 750, 1140},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(360, 3006, "狂战士胫甲", 1100),
					item(750, 3153, "破败王者之刃", 3200), item(1140, 3124, "鬼索的狂暴之刃", 3000),
				},
				path: makeLanePath("blue", "ADC", dur, 80, 40, []keyframe{
					{870, 9350, 3650, 86},
				}),
			},
			{
				id: 5, side: "blue", role: "SUPPORT", summonerName: "巍峨盾山", championKey: "Braum", championCn: "布隆", championId: 201,
				goldRate: 0.94, csRate: 1.0, recalls: []int{400, 820, 1220},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(400, 3047, "铁板靴", 1200),
					item(820, 3190, "钢铁烈阳之匣", 2200), item(1220, 3109, "骑士之誓", 2300),
				},
				path: makeLanePath("blue", "SUPPORT", dur, 100, 60, []keyframe{
					{870, 10450, 3550, 78},
				}),
			},
			{
				id: 6, side: "red", role: "TOP", summonerName: "双刃盾壁", championKey: "KSante", championCn: "奎桑提", championId: 897,
				goldRate: 0.95, csRate: 7.4, recalls: []int{350, 780, 1180},
				items: []contracts.ItemEvent{
					item(0, 1054, "多兰之盾", 450), item(350, 3047, "铁板靴", 1200),
					item(780, 6662, "冰脉护手", 2900), item(1180, 6664, "空灵之辉", 2900),
				},
				path: makeLanePath("red", "TOP", dur, -100, -100, []keyframe{
					{500, 4450, 11750, 78},
				}),
			},
			{
				id: 7, side: "red", role: "JUNGLE", summonerName: "德邦长枪#CN2", championKey: "XinZhao", championCn: "赵信", championId: 5, isFocal: true,
				goldRate: 0.94, csRate: 6.2, recalls: []int{240, 560, 920, 1200},
				items: []contracts.ItemEvent{
					item(0, 1101, "焰爪幼犬", 450), item(0, 2003, "生命药水", 50),
					item(240, 1001, "速度之靴", 300),
					item(560, 6610, "焚天", 3100),
					item(920, 3047, "铁板靴", 1200),
					item(1200, 3071, "黑色切割者", 3000),
				},
				path: xinPath,
			},
			{
				id: 8, side: "red", role: "MID", summonerName: "沙兵列阵", championKey: "Azir", championCn: "阿兹尔", championId: 268,
				goldRate: 0.95, csRate: 7.9, recalls: []int{340, 760, 1160},
				items: []contracts.ItemEvent{
					item(0, 1056, "多兰之戒", 400), item(340, 3020, "法师之靴", 1100),
					item(760, 3115, "纳什之牙", 2900), item(1160, 4645, "影焰", 3200),
				},
				path: makeLanePath("red", "MID", dur, 120, 120, nil),
			},
			{
				id: 9, side: "red", role: "ADC", summonerName: "狙击连环", championKey: "Caitlyn", championCn: "凯特琳", championId: 51,
				goldRate: 0.93, csRate: 7.8, recalls: []int{380, 790, 1210},
				items: []contracts.ItemEvent{
					item(0, 1055, "多兰之刃", 450), item(380, 3006, "狂战士胫甲", 1100),
					item(790, 6676, "收集者", 3000), item(1210, 3031, "无尽之刃", 3450),
				},
				path: makeLanePath("red", "ADC", dur, -120, -80, nil),
			},
			{
				id: 10, side: "red", role: "SUPPORT", summonerName: "奇幻变羊", championKey: "Lulu", championCn: "璐璐", championId: 117,
				goldRate: 0.89, csRate: 0.9, recalls: []int{420, 840, 1240},
				items: []contracts.ItemEvent{
					item(0, 3865, "云游图鉴", 400), item(420, 3158, "明朗之靴", 900),
					item(840, 6617, "月石再生器", 2200), item(1240, 3504, "炽热香炉", 2200),
				},
				path: makeLanePath("red", "SUPPORT", dur, -100, -80, nil),
			},
		},
		events: []contracts.MatchEvent{
			ev("m5_k1", 200, "KILL", "red", 7, 2, nil, vec2{6650, 5150}, "赵信反野击杀莉莉娅"),
			ev("m5_sk1", 265, "KILL", "blue", 3, 8, []int{2}, vec2{7200, 7300}, "维克托反蹲击杀阿兹尔"),
			ev("m5_sk2", 320, "KILL", "red", 7, 5, []int{9, 10}, vec2{12600, 1900}, "赵信抓下击杀布隆"),
			ev("m5_sk3", 365, "KILL", "blue", 2, 7, []int{4, 5}, vec2{10200, 4600}, "莉莉娅小龙前反杀赵信"),
			ev("m5_d1", 390, "DRAGON", "red", 7, 0, []int{9, 10}, dragonPit, "火龙"),
			ev("m5_sk4", 425, "KILL", "blue", 1, 6, []int{2}, vec2{2100, 13400}, "纳尔拍墙单杀奎桑提"),
			ev("m5_sk5", 455, "KILL", "red", 9, 4, []int{7, 10}, vec2{12200, 2200}, "凯特琳下路击杀韦鲁斯"),
			ev("m5_g1", 500, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 1/3"),
			ev("m5_g2", 510, "VOIDGRUB", "blue", 2, 0, []int{1}, baronPit, "巢虫 2/3"),
			ev("m5_g3", 520, "VOIDGRUB", "red", 7, 0, []int{6}, baronPit, "巢虫 3/3"),
			ev("m5_sk6", 555, "KILL", "blue", 2, 7, []int{1}, vec2{4950, 10200}, "莉莉娅巢虫后追杀赵信"),
			ev("m5_sk7", 615, "KILL", "red", 8, 3, []int{7}, vec2{7900, 7900}, "阿兹尔推回击杀维克托"),
			ev("m5_sk8", 670, "KILL", "blue", 4, 10, []int{5}, vec2{12400, 2800}, "韦鲁斯对线击杀璐璐"),
			ev("m5_t1", 730, "TOWER", "blue", 1, 0, []int{2}, topRedT1, "上路一塔"),
			ev("m5_sk9", 745, "KILL", "red", 7, 1, []int{6}, vec2{3800, 13600}, "赵信上路反蹲杀纳尔"),
			ev("m5_sk10", 805, "KILL", "blue", 2, 7, []int{3}, vec2{8400, 8100}, "莉莉娅野区反杀赵信"),
			ev("m5_k2", 870, "KILL", "blue", 2, 7, []int{3, 4}, vec2{10150, 4550}, "莉莉娅拉扯反杀赵信"),
			ev("m5_d2", 885, "DRAGON", "blue", 2, 0, []int{3, 4, 5}, dragonPit, "水龙"),
			ev("m5_h1", 960, "HERALD", "blue", 2, 0, []int{1, 3}, baronPit, "峡谷先锋"),
			ev("m5_sk11", 975, "KILL", "red", 9, 5, []int{7, 10}, vec2{10800, 3800}, "凯特琳狙杀布隆"),
			ev("m5_sk12", 1045, "KILL", "blue", 3, 8, []int{2}, vec2{7600, 7500}, "维克托推进击杀阿兹尔"),
			ev("m5_t2", 1080, "TOWER", "blue", 2, 0, []int{3}, midRedT1, "中路一塔"),
			ev("m5_sk13", 1135, "KILL", "red", 7, 4, []int{9, 10}, vec2{11200, 6200}, "赵信绕后切死韦鲁斯"),
			ev("m5_sk14", 1175, "KILL", "blue", 2, 7, []int{1, 3}, vec2{8800, 9200}, "莉莉娅中路反打杀赵信"),
			ev("m5_sk15", 1240, "KILL", "red", 6, 1, []int{7}, vec2{4200, 12800}, "奎桑提边路反杀纳尔"),
			ev("m5_k3", 1310, "KILL", "blue", 2, 7, []int{3}, vec2{4150, 6550}, "赵信野区被睡遭秒"),
			ev("m5_b1", 1350, "BARON", "blue", 2, 0, []int{1, 3, 4, 5}, baronPit, "大龙"),
			ev("m5_sk16", 1390, "KILL", "blue", 4, 9, []int{2, 5}, vec2{9800, 9900}, "韦鲁斯推进击杀凯特琳"),
			ev("m5_t3", 1420, "TOWER", "blue", 4, 0, []int{1, 2, 3}, midRedT2, "中路二塔"),
			ev("m5_sk17", 1465, "KILL", "blue", 1, 6, []int{2}, vec2{11200, 11200}, "纳尔破高地杀奎桑提"),
			ev("m5_t4", 1490, "TOWER", "blue", 1, 0, []int{2, 4}, vec2{11400, 11400}, "高地塔"),
			ev("m5_sk18", 1515, "KILL", "blue", 2, 7, []int{3, 4}, vec2{12800, 12600}, "莉莉娅高地收割赵信"),
			ev("m5_t5", 1535, "TOWER", "blue", 4, 0, []int{1, 2, 3, 5}, vec2{13600, 13600}, "门牙塔"),
		},
		pivots: []contracts.PivotPoint{
			{
				Rank: 1, TimestampSec: 870, DeltaWp: -18.2,
				HeadlineCn:         "小龙坑被莉莉娅拉扯溃败",
				DetailCn:           "14:30 赵信无大招时强追满速莉莉娅被 Q+睡眠风筝至残血反杀，小龙与先锋节奏连锁失守。",
				FocusParticipantId: 7, CameraX: dragonPit.x, CameraY: dragonPit.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 10850, FromY: 4850, ToX: 9150, ToY: 5250, Kind: "actual", LabelCn: "实际：硬追小鹿"},
					{FromX: 10850, FromY: 4850, ToX: 11550, ToY: 6650, Kind: "optimal", LabelCn: "最优：退守布控"},
				},
			},
			{
				Rank: 2, TimestampSec: 1310, DeltaWp: -15.6,
				HeadlineCn:         "无视野孤身钻野区遭围杀",
				DetailCn:           "21:50 大龙刷新窗口期单人深入敌方蓝野区三狼处踩中维克托重力场被莉莉娅睡杀直接丢龙。",
				FocusParticipantId: 7, CameraX: bWolves.x, CameraY: bWolves.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 5250, FromY: 7450, ToX: 3850, ToY: 6250, Kind: "actual", LabelCn: "实际：孤身入野"},
					{FromX: 5250, FromY: 7450, ToX: 5450, ToY: 9550, Kind: "optimal", LabelCn: "最优：大龙排眼"},
				},
			},
			{
				Rank: 3, TimestampSec: 200, DeltaWp: 11.3,
				HeadlineCn:         "三级反野击杀莉莉娅拿血",
				DetailCn:           "03:20 抢河道节奏精准卡进蓝方 F6 抓到半血莉莉娅，零损耗拿下前期一血。",
				FocusParticipantId: 7, CameraX: bRaptors.x, CameraY: bRaptors.y, PreRollSec: 5, RecommendedSpeed: 0.5,
				Vectors: []contracts.TacticalVector{
					{FromX: 8450, FromY: 5750, ToX: 6650, ToY: 5050, Kind: "optimal", LabelCn: "最优：卡F6单杀"},
					{FromX: 8450, FromY: 5750, ToX: 9950, ToY: 4450, Kind: "actual", LabelCn: "避雷：放野回刷"},
				},
			},
		},
	}
}
