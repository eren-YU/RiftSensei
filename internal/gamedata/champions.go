// Code generated from Riot DataDragon 16.24.1 (zh_CN); DO NOT EDIT manually.
// Runtime updates are merged safely via SyncFromLCU.
package gamedata

import (
	"sort"
	"strings"
	"sync"
)

// ChampionMeta holds canonical champion identity matching DataDragon/CommunityDragon.
type ChampionMeta struct {
	ID     int
	Key    string
	NameCn string
}

var defaultChampions = []ChampionMeta{
	{ID: 266, Key: "Aatrox", NameCn: "亚托克斯"},
	{ID: 103, Key: "Ahri", NameCn: "阿狸"},
	{ID: 84, Key: "Akali", NameCn: "阿卡丽"},
	{ID: 166, Key: "Akshan", NameCn: "阿克尚"},
	{ID: 12, Key: "Alistar", NameCn: "阿利斯塔"},
	{ID: 799, Key: "Ambessa", NameCn: "安蓓萨"},
	{ID: 32, Key: "Amumu", NameCn: "阿木木"},
	{ID: 34, Key: "Anivia", NameCn: "艾尼维亚"},
	{ID: 1, Key: "Annie", NameCn: "安妮"},
	{ID: 523, Key: "Aphelios", NameCn: "厄斐琉斯"},
	{ID: 22, Key: "Ashe", NameCn: "艾希"},
	{ID: 136, Key: "AurelionSol", NameCn: "奥瑞利安·索尔"},
	{ID: 893, Key: "Aurora", NameCn: "阿萝拉"},
	{ID: 268, Key: "Azir", NameCn: "阿兹尔"},
	{ID: 432, Key: "Bard", NameCn: "巴德"},
	{ID: 200, Key: "Belveth", NameCn: "卑尔维斯"},
	{ID: 53, Key: "Blitzcrank", NameCn: "布里茨"},
	{ID: 63, Key: "Brand", NameCn: "布兰德"},
	{ID: 201, Key: "Braum", NameCn: "布隆"},
	{ID: 233, Key: "Briar", NameCn: "贝蕾亚"},
	{ID: 51, Key: "Caitlyn", NameCn: "凯特琳"},
	{ID: 164, Key: "Camille", NameCn: "卡蜜尔"},
	{ID: 69, Key: "Cassiopeia", NameCn: "卡西奥佩娅"},
	{ID: 31, Key: "Chogath", NameCn: "科加斯"},
	{ID: 42, Key: "Corki", NameCn: "库奇"},
	{ID: 122, Key: "Darius", NameCn: "德莱厄斯"},
	{ID: 131, Key: "Diana", NameCn: "黛安娜"},
	{ID: 36, Key: "DrMundo", NameCn: "蒙多医生"},
	{ID: 119, Key: "Draven", NameCn: "德莱文"},
	{ID: 245, Key: "Ekko", NameCn: "艾克"},
	{ID: 60, Key: "Elise", NameCn: "伊莉丝"},
	{ID: 28, Key: "Evelynn", NameCn: "伊芙琳"},
	{ID: 81, Key: "Ezreal", NameCn: "伊泽瑞尔"},
	{ID: 9, Key: "Fiddlesticks", NameCn: "费德提克"},
	{ID: 114, Key: "Fiora", NameCn: "菲奥娜"},
	{ID: 105, Key: "Fizz", NameCn: "菲兹"},
	{ID: 3, Key: "Galio", NameCn: "加里奥"},
	{ID: 41, Key: "Gangplank", NameCn: "普朗克"},
	{ID: 86, Key: "Garen", NameCn: "盖伦"},
	{ID: 150, Key: "Gnar", NameCn: "纳尔"},
	{ID: 79, Key: "Gragas", NameCn: "古拉加斯"},
	{ID: 104, Key: "Graves", NameCn: "格雷福斯"},
	{ID: 887, Key: "Gwen", NameCn: "格温"},
	{ID: 120, Key: "Hecarim", NameCn: "赫卡里姆"},
	{ID: 74, Key: "Heimerdinger", NameCn: "黑默丁格"},
	{ID: 910, Key: "Hwei", NameCn: "彗"},
	{ID: 420, Key: "Illaoi", NameCn: "俄洛伊"},
	{ID: 39, Key: "Irelia", NameCn: "艾瑞莉娅"},
	{ID: 427, Key: "Ivern", NameCn: "艾翁"},
	{ID: 40, Key: "Janna", NameCn: "迦娜"},
	{ID: 59, Key: "JarvanIV", NameCn: "嘉文四世"},
	{ID: 24, Key: "Jax", NameCn: "贾克斯"},
	{ID: 126, Key: "Jayce", NameCn: "杰斯"},
	{ID: 202, Key: "Jhin", NameCn: "烬"},
	{ID: 222, Key: "Jinx", NameCn: "金克丝"},
	{ID: 897, Key: "KSante", NameCn: "奎桑提"},
	{ID: 145, Key: "Kaisa", NameCn: "卡莎"},
	{ID: 429, Key: "Kalista", NameCn: "卡莉丝塔"},
	{ID: 43, Key: "Karma", NameCn: "卡尔玛"},
	{ID: 30, Key: "Karthus", NameCn: "卡尔萨斯"},
	{ID: 38, Key: "Kassadin", NameCn: "卡萨丁"},
	{ID: 55, Key: "Katarina", NameCn: "卡特琳娜"},
	{ID: 10, Key: "Kayle", NameCn: "凯尔"},
	{ID: 141, Key: "Kayn", NameCn: "凯隐"},
	{ID: 85, Key: "Kennen", NameCn: "凯南"},
	{ID: 121, Key: "Khazix", NameCn: "卡兹克"},
	{ID: 203, Key: "Kindred", NameCn: "千珏"},
	{ID: 240, Key: "Kled", NameCn: "克烈"},
	{ID: 96, Key: "KogMaw", NameCn: "克格莫"},
	{ID: 7, Key: "Leblanc", NameCn: "乐芙兰"},
	{ID: 64, Key: "LeeSin", NameCn: "李青"},
	{ID: 89, Key: "Leona", NameCn: "蕾欧娜"},
	{ID: 876, Key: "Lillia", NameCn: "莉莉娅"},
	{ID: 127, Key: "Lissandra", NameCn: "丽桑卓"},
	{ID: 805, Key: "Locke", NameCn: "洛克"},
	{ID: 236, Key: "Lucian", NameCn: "卢锡安"},
	{ID: 117, Key: "Lulu", NameCn: "璐璐"},
	{ID: 99, Key: "Lux", NameCn: "拉克丝"},
	{ID: 54, Key: "Malphite", NameCn: "墨菲特"},
	{ID: 90, Key: "Malzahar", NameCn: "玛尔扎哈"},
	{ID: 57, Key: "Maokai", NameCn: "茂凯"},
	{ID: 11, Key: "MasterYi", NameCn: "易"},
	{ID: 800, Key: "Mel", NameCn: "梅尔"},
	{ID: 902, Key: "Milio", NameCn: "米利欧"},
	{ID: 21, Key: "MissFortune", NameCn: "厄运小姐"},
	{ID: 62, Key: "MonkeyKing", NameCn: "孙悟空"},
	{ID: 82, Key: "Mordekaiser", NameCn: "莫德凯撒"},
	{ID: 25, Key: "Morgana", NameCn: "莫甘娜"},
	{ID: 950, Key: "Naafiri", NameCn: "纳亚菲利"},
	{ID: 267, Key: "Nami", NameCn: "娜美"},
	{ID: 75, Key: "Nasus", NameCn: "内瑟斯"},
	{ID: 111, Key: "Nautilus", NameCn: "诺提勒斯"},
	{ID: 518, Key: "Neeko", NameCn: "妮蔻"},
	{ID: 76, Key: "Nidalee", NameCn: "奈德丽"},
	{ID: 895, Key: "Nilah", NameCn: "尼菈"},
	{ID: 56, Key: "Nocturne", NameCn: "魔腾"},
	{ID: 20, Key: "Nunu", NameCn: "努努和威朗普"},
	{ID: 2, Key: "Olaf", NameCn: "奥拉夫"},
	{ID: 61, Key: "Orianna", NameCn: "奥莉安娜"},
	{ID: 516, Key: "Ornn", NameCn: "奥恩"},
	{ID: 80, Key: "Pantheon", NameCn: "潘森"},
	{ID: 78, Key: "Poppy", NameCn: "波比"},
	{ID: 555, Key: "Pyke", NameCn: "派克"},
	{ID: 246, Key: "Qiyana", NameCn: "奇亚娜"},
	{ID: 133, Key: "Quinn", NameCn: "奎因"},
	{ID: 497, Key: "Rakan", NameCn: "洛"},
	{ID: 33, Key: "Rammus", NameCn: "拉莫斯"},
	{ID: 421, Key: "RekSai", NameCn: "雷克塞"},
	{ID: 526, Key: "Rell", NameCn: "芮尔"},
	{ID: 888, Key: "Renata", NameCn: "烈娜塔"},
	{ID: 58, Key: "Renekton", NameCn: "雷克顿"},
	{ID: 107, Key: "Rengar", NameCn: "雷恩加尔"},
	{ID: 92, Key: "Riven", NameCn: "锐雯"},
	{ID: 68, Key: "Rumble", NameCn: "兰博"},
	{ID: 13, Key: "Ryze", NameCn: "瑞兹"},
	{ID: 360, Key: "Samira", NameCn: "莎弥拉"},
	{ID: 113, Key: "Sejuani", NameCn: "瑟庄妮"},
	{ID: 235, Key: "Senna", NameCn: "赛娜"},
	{ID: 147, Key: "Seraphine", NameCn: "萨勒芬妮"},
	{ID: 875, Key: "Sett", NameCn: "瑟提"},
	{ID: 35, Key: "Shaco", NameCn: "萨科"},
	{ID: 98, Key: "Shen", NameCn: "慎"},
	{ID: 102, Key: "Shyvana", NameCn: "希瓦娜"},
	{ID: 27, Key: "Singed", NameCn: "辛吉德"},
	{ID: 14, Key: "Sion", NameCn: "赛恩"},
	{ID: 15, Key: "Sivir", NameCn: "希维尔"},
	{ID: 72, Key: "Skarner", NameCn: "斯卡纳"},
	{ID: 901, Key: "Smolder", NameCn: "斯莫德"},
	{ID: 37, Key: "Sona", NameCn: "娑娜"},
	{ID: 16, Key: "Soraka", NameCn: "索拉卡"},
	{ID: 50, Key: "Swain", NameCn: "斯维因"},
	{ID: 517, Key: "Sylas", NameCn: "塞拉斯"},
	{ID: 134, Key: "Syndra", NameCn: "辛德拉"},
	{ID: 223, Key: "TahmKench", NameCn: "塔姆"},
	{ID: 163, Key: "Taliyah", NameCn: "塔莉垭"},
	{ID: 91, Key: "Talon", NameCn: "泰隆"},
	{ID: 44, Key: "Taric", NameCn: "塔里克"},
	{ID: 17, Key: "Teemo", NameCn: "提莫"},
	{ID: 412, Key: "Thresh", NameCn: "锤石"},
	{ID: 18, Key: "Tristana", NameCn: "崔丝塔娜"},
	{ID: 48, Key: "Trundle", NameCn: "特朗德尔"},
	{ID: 23, Key: "Tryndamere", NameCn: "泰达米尔"},
	{ID: 4, Key: "TwistedFate", NameCn: "崔斯特"},
	{ID: 29, Key: "Twitch", NameCn: "图奇"},
	{ID: 77, Key: "Udyr", NameCn: "乌迪尔"},
	{ID: 6, Key: "Urgot", NameCn: "厄加特"},
	{ID: 110, Key: "Varus", NameCn: "韦鲁斯"},
	{ID: 67, Key: "Vayne", NameCn: "薇恩"},
	{ID: 45, Key: "Veigar", NameCn: "维迦"},
	{ID: 161, Key: "Velkoz", NameCn: "维克兹"},
	{ID: 711, Key: "Vex", NameCn: "薇古丝"},
	{ID: 254, Key: "Vi", NameCn: "蔚"},
	{ID: 234, Key: "Viego", NameCn: "佛耶戈"},
	{ID: 112, Key: "Viktor", NameCn: "维克托"},
	{ID: 8, Key: "Vladimir", NameCn: "弗拉基米尔"},
	{ID: 106, Key: "Volibear", NameCn: "沃利贝尔"},
	{ID: 19, Key: "Warwick", NameCn: "沃里克"},
	{ID: 498, Key: "Xayah", NameCn: "霞"},
	{ID: 101, Key: "Xerath", NameCn: "泽拉斯"},
	{ID: 5, Key: "XinZhao", NameCn: "赵信"},
	{ID: 157, Key: "Yasuo", NameCn: "亚索"},
	{ID: 777, Key: "Yone", NameCn: "永恩"},
	{ID: 83, Key: "Yorick", NameCn: "约里克"},
	{ID: 804, Key: "Yunara", NameCn: "芸阿娜"},
	{ID: 350, Key: "Yuumi", NameCn: "悠米"},
	{ID: 904, Key: "Zaahen", NameCn: "亚恒"},
	{ID: 154, Key: "Zac", NameCn: "扎克"},
	{ID: 238, Key: "Zed", NameCn: "劫"},
	{ID: 221, Key: "Zeri", NameCn: "泽丽"},
	{ID: 115, Key: "Ziggs", NameCn: "吉格斯"},
	{ID: 26, Key: "Zilean", NameCn: "基兰"},
	{ID: 142, Key: "Zoe", NameCn: "佐伊"},
	{ID: 143, Key: "Zyra", NameCn: "婕拉"},
}

var championAliases = map[string]string{
	"wukong":         "MonkeyKing",
	"nunuwillump":    "Nunu",
	"nunuandwillump": "Nunu",
	"renataglasc":    "Renata",
	"jarvan4":        "JarvanIV",
	"fiddlesticks":   "Fiddlesticks",
	"drmundo":        "DrMundo",
	"leblanc":        "Leblanc",
	"masteryi":       "MasterYi",
	"missfortune":    "MissFortune",
	"monkeyking":     "MonkeyKing",
	"reksai":         "RekSai",
	"belveth":        "Belveth",
	"velkoz":         "Velkoz",
	"khazix":         "Khazix",
	"kaisa":          "Kaisa",
	"ksante":         "KSante",
	"chogath":        "Chogath",
	"tahmkench":      "TahmKench",
	"twistedfate":    "TwistedFate",
	"aurelionsol":    "AurelionSol",
	"leesin":         "LeeSin",
	"xinzhao":        "XinZhao",
	"kogmaw":         "KogMaw",
}

var (
	champMu      sync.RWMutex
	champsByID   map[int]ChampionMeta
	champsByKey  map[string]ChampionMeta
	champsSorted []ChampionMeta
)

func init() {
	champsByID = make(map[int]ChampionMeta, len(defaultChampions))
	champsByKey = make(map[string]ChampionMeta, len(defaultChampions)+len(championAliases))
	for _, c := range defaultChampions {
		champsByID[c.ID] = c
		champsByKey[normalizeRawKey(c.Key)] = c
	}
	for alias, canonical := range championAliases {
		if c, ok := champsByKey[normalizeRawKey(canonical)]; ok {
			champsByKey[alias] = c
		}
	}
	rebuildChampsSortedLocked()
}

func rebuildChampsSortedLocked() {
	out := make([]ChampionMeta, 0, len(champsByID))
	for _, c := range champsByID {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	champsSorted = out
}

// normalizeRawKey strips punctuation/whitespace and lowercases for canonical lookup.
func normalizeRawKey(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch >= 'A' && ch <= 'Z' {
			b.WriteByte(ch + ('a' - 'A'))
		} else if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// NormalizeChampionKey maps raw champion names/aliases (e.g. "Cho'Gath", "Wukong",
// "K'Sante") to canonical DataDragon/CommunityDragon casing.
func NormalizeChampionKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	norm := normalizeRawKey(trimmed)
	if norm == "" {
		return trimmed
	}
	champMu.RLock()
	c, ok := champsByKey[norm]
	champMu.RUnlock()
	if ok {
		return c.Key
	}
	if canonical, ok := championAliases[norm]; ok {
		return canonical
	}
	return trimmed
}

// LookupChampionByID returns champion metadata by Riot numeric champion ID.
func LookupChampionByID(id int) (ChampionMeta, bool) {
	champMu.RLock()
	c, ok := champsByID[id]
	champMu.RUnlock()
	return c, ok
}

// LookupChampionByKey returns champion metadata by key or common alias (case/punctuation-insensitive).
func LookupChampionByKey(key string) (ChampionMeta, bool) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ChampionMeta{}, false
	}
	norm := normalizeRawKey(trimmed)
	champMu.RLock()
	c, ok := champsByKey[norm]
	if !ok {
		for _, candidate := range champsByID {
			if candidate.NameCn == trimmed {
				c = candidate
				ok = true
				break
			}
		}
	}
	champMu.RUnlock()
	return c, ok
}

// AllChampions returns a snapshot slice of all known champions sorted by canonical Key.
func AllChampions() []ChampionMeta {
	champMu.RLock()
	out := make([]ChampionMeta, len(champsSorted))
	copy(out, champsSorted)
	champMu.RUnlock()
	return out
}
