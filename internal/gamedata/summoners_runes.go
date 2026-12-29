package gamedata

import "strings"

type spellMeta struct {
	NameCn string
	Key    string
}

var summonerSpellsByID = map[int]spellMeta{
	1:  {NameCn: "净化", Key: "Cleanse"},
	3:  {NameCn: "虚弱", Key: "Exhaust"},
	4:  {NameCn: "闪现", Key: "Flash"},
	6:  {NameCn: "疾跑", Key: "Ghost"},
	7:  {NameCn: "治疗", Key: "Heal"},
	11: {NameCn: "惩戒", Key: "Smite"},
	12: {NameCn: "传送", Key: "Teleport"},
	14: {NameCn: "引燃", Key: "Ignite"},
	21: {NameCn: "屏障", Key: "Barrier"},
	32: {NameCn: "雪球", Key: "Mark"},
}

var keystonesByID = map[int]string{
	8005: "强攻",
	8008: "致命节奏",
	8021: "迅捷步法",
	8010: "征服者",
	8112: "电刑",
	8128: "黑暗收割",
	9923: "丛刃",
	8214: "艾黎",
	8229: "奥术彗星",
	8230: "相位猛冲",
	8437: "不灭之握",
	8439: "余震",
	8465: "守护者",
	8351: "冰川增幅",
	8360: "启封的秘籍",
	8369: "先攻",
}

var trinketsByID = map[int]string{
	3340: "监视图腾",
	3363: "远见改造",
	3364: "神谕透镜",
	3513: "幽灵魄罗",
}

var tierCnByKey = map[string]string{
	"IRON":        "黑铁",
	"BRONZE":      "青铜",
	"SILVER":      "白银",
	"GOLD":        "黄金",
	"PLATINUM":    "铂金",
	"EMERALD":     "翡翠",
	"DIAMOND":     "钻石",
	"MASTER":      "超凡大师",
	"GRANDMASTER": "傲世宗师",
	"CHALLENGER":  "最强王者",
	"UNRANKED":    "未定级",
	"NONE":        "未定级",
}

// LookupSummonerSpell returns the localized Chinese name and canonical key for a Riot summoner spell ID.
func LookupSummonerSpell(id int) (nameCn string, key string) {
	if meta, ok := summonerSpellsByID[id]; ok {
		return meta.NameCn, meta.Key
	}
	return "", ""
}

// LookupKeystone returns the localized Chinese name for a Riot keystone rune ID.
func LookupKeystone(id int) (nameCn string) {
	return keystonesByID[id]
}

// LookupTrinket returns the localized Chinese name for a Riot trinket item ID.
func LookupTrinket(id int) string {
	return trinketsByID[id]
}

// TranslateTierCn translates a Riot ranked tier string into its Chinese label.
func TranslateTierCn(tier string) string {
	trimmed := strings.TrimSpace(tier)
	if trimmed == "" {
		return "未定级"
	}
	if cn, ok := tierCnByKey[strings.ToUpper(trimmed)]; ok {
		return cn
	}
	return trimmed
}
