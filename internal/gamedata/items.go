// Code generated from Riot DataDragon 16.24.1 (zh_CN); DO NOT EDIT manually.
// Runtime updates are merged safely via SyncFromLCU.
package gamedata

import (
	"sort"
	"sync"

	"riftsensei/internal/contracts"
)

// ItemMeta holds League of Legends S16 item metadata and recipe links.
type ItemMeta struct {
	ID           int
	NameCn       string
	Cost         int
	From         []int
	IsBoot       bool
	IsConsumable bool
	IsTrinket    bool
	Tier         int
}

var defaultItems = []ItemMeta{
	{ID: 1001, NameCn: "鞋子", Cost: 300, IsBoot: true, Tier: 1},
	{ID: 1004, NameCn: "仙女护符", Cost: 200, Tier: 1},
	{ID: 1006, NameCn: "治疗宝珠", Cost: 300, Tier: 1},
	{ID: 1011, NameCn: "巨人腰带", Cost: 900, From: []int{1028}, Tier: 2},
	{ID: 1018, NameCn: "灵巧披风", Cost: 600, Tier: 1},
	{ID: 1026, NameCn: "爆裂魔杖", Cost: 850, Tier: 1},
	{ID: 1027, NameCn: "蓝水晶", Cost: 300, Tier: 1},
	{ID: 1028, NameCn: "红水晶", Cost: 400, Tier: 1},
	{ID: 1029, NameCn: "布甲", Cost: 300, Tier: 1},
	{ID: 1031, NameCn: "锁子甲", Cost: 800, From: []int{1029}, Tier: 2},
	{ID: 1033, NameCn: "抗魔斗篷", Cost: 400, Tier: 1},
	{ID: 1036, NameCn: "长剑", Cost: 350, Tier: 1},
	{ID: 1037, NameCn: "十字镐", Cost: 875, Tier: 1},
	{ID: 1038, NameCn: "暴风之剑", Cost: 1300, Tier: 1},
	{ID: 1042, NameCn: "短剑", Cost: 250, Tier: 1},
	{ID: 1043, NameCn: "反曲之弓", Cost: 700, From: []int{1042}, Tier: 2},
	{ID: 1052, NameCn: "增幅典籍", Cost: 400, Tier: 1},
	{ID: 1053, NameCn: "吸血鬼节杖", Cost: 900, From: []int{1036}, Tier: 2},
	{ID: 1054, NameCn: "多兰之盾", Cost: 450, Tier: 1},
	{ID: 1055, NameCn: "多兰之刃", Cost: 450, Tier: 1},
	{ID: 1056, NameCn: "多兰之戒", Cost: 400, Tier: 1},
	{ID: 1057, NameCn: "负极斗篷", Cost: 850, From: []int{1033}, Tier: 2},
	{ID: 1058, NameCn: "无用大棒", Cost: 1200, Tier: 1},
	{ID: 1082, NameCn: "黑暗封印", Cost: 350, Tier: 1},
	{ID: 1083, NameCn: "萃取", Cost: 450, Tier: 1},
	{ID: 1086, NameCn: "多兰之弓", Cost: 400, Tier: 1},
	{ID: 1101, NameCn: "焰爪猫幼崽", Cost: 450, Tier: 1},
	{ID: 1102, NameCn: "风行狐幼体", Cost: 450, Tier: 1},
	{ID: 1103, NameCn: "踏苔蜥幼苗", Cost: 450, Tier: 1},
	{ID: 1105, NameCn: "踏苔蜥幼苗", Cost: 450, Tier: 1},
	{ID: 1106, NameCn: "风行狐幼体", Cost: 450, Tier: 1},
	{ID: 1107, NameCn: "焰爪猫幼崽", Cost: 450, Tier: 1},
	{ID: 1120, NameCn: "多兰之盔", Cost: 450, Tier: 1},
	{ID: 2003, NameCn: "生命药水", Cost: 50, IsConsumable: true, Tier: 1},
	{ID: 2010, NameCn: "永续意志夹心饼干", Cost: 50, IsConsumable: true, Tier: 1},
	{ID: 2019, NameCn: "钢铁印章", Cost: 1100, From: []int{1029, 1036, 1029}, Tier: 2},
	{ID: 2020, NameCn: "残暴之力", Cost: 1337, From: []int{2022, 1037}, Tier: 2},
	{ID: 2021, NameCn: "掘道钻头", Cost: 1150, From: []int{1036, 1028}, Tier: 2},
	{ID: 2022, NameCn: "荧尘", Cost: 250, Tier: 1},
	{ID: 2031, NameCn: "复用型药水", Cost: 150, IsConsumable: true, Tier: 1},
	{ID: 2033, NameCn: "腐败药水", Cost: 500, From: []int{2031}, IsConsumable: true, Tier: 1},
	{ID: 2051, NameCn: "守护者号角", Cost: 950, Tier: 1},
	{ID: 2055, NameCn: "控制守卫", Cost: 75, IsConsumable: true, Tier: 1},
	{ID: 2065, NameCn: "舒瑞娅的战歌", Cost: 2200, From: []int{3113, 4642}, Tier: 3},
	{ID: 2138, NameCn: "钢铁合剂", Cost: 500, IsConsumable: true, Tier: 1},
	{ID: 2139, NameCn: "巫术合剂", Cost: 500, IsConsumable: true, Tier: 1},
	{ID: 2140, NameCn: "愤怒合剂", Cost: 500, IsConsumable: true, Tier: 1},
	{ID: 2141, NameCn: "帽子饮品", Cost: 300, IsConsumable: true, Tier: 1},
	{ID: 2150, NameCn: "技能合剂", Cost: 0, IsConsumable: true, Tier: 1},
	{ID: 2151, NameCn: "贪财合剂", Cost: 50, IsConsumable: true, Tier: 1},
	{ID: 2152, NameCn: "原力合剂", Cost: 50, IsConsumable: true, Tier: 1},
	{ID: 2420, NameCn: "探索者的护臂", Cost: 1600, From: []int{1052, 1029, 1052}, Tier: 2},
	{ID: 2421, NameCn: "碎裂的护臂", Cost: 1600, From: []int{1052, 1029, 1052}, Tier: 2},
	{ID: 2422, NameCn: "有点神奇之鞋", Cost: 300, IsBoot: true, Tier: 1},
	{ID: 2501, NameCn: "霸王血铠", Cost: 3300, From: []int{2021, 2021}, Tier: 3},
	{ID: 2502, NameCn: "无终恨意", Cost: 2800, From: []int{1031, 3067, 1028}, Tier: 3},
	{ID: 2503, NameCn: "黯炎火炬", Cost: 2800, From: []int{3802, 2508}, Tier: 3},
	{ID: 2504, NameCn: "败魔", Cost: 2900, From: []int{3211, 1057}, Tier: 3},
	{ID: 2508, NameCn: "命定灰烬", Cost: 900, From: []int{1052}, Tier: 2},
	{ID: 2510, NameCn: "黄昏与黎明", Cost: 3100, From: []int{3057, 1026, 3067, 1042}, Tier: 3},
	{ID: 2512, NameCn: "猎魔人弩箭", Cost: 2650, From: []int{3086, 3144}, Tier: 3},
	{ID: 2517, NameCn: "无穷饥渴", Cost: 3100, From: []int{3133, 1037, 1036}, Tier: 3},
	{ID: 2520, NameCn: "破垒者", Cost: 3000, From: []int{2020, 3134}, Tier: 3},
	{ID: 2522, NameCn: "实现器", Cost: 2800, From: []int{3802, 1026}, Tier: 3},
	{ID: 2523, NameCn: "海克斯镜片 C44", Cost: 2800, From: []int{1037, 6670, 1036}, Tier: 3},
	{ID: 2524, NameCn: "班德尔音管", Cost: 2300, From: []int{3067, 1029, 1033}, Tier: 3},
	{ID: 2525, NameCn: "原生质护带", Cost: 2600, From: []int{3067, 1011}, Tier: 3},
	{ID: 2526, NameCn: "耳语头环", Cost: 2250, From: []int{3114, 1028, 3070}, Tier: 3},
	{ID: 2530, NameCn: "歌之权冠", Cost: 2250, Tier: 3},
	{ID: 3002, NameCn: "引路者", Cost: 2400, From: []int{3066, 1031}, Tier: 3},
	{ID: 3003, NameCn: "大天使之杖", Cost: 2900, From: []int{3070, 3802, 3108}, Tier: 3},
	{ID: 3004, NameCn: "魔宗", Cost: 2900, From: []int{3070, 3133, 1036}, Tier: 3},
	{ID: 3006, NameCn: "狂战士胫甲", Cost: 1100, From: []int{1001, 1042, 1042}, IsBoot: true, Tier: 2},
	{ID: 3008, NameCn: "暴食胫甲", Cost: 1100, From: []int{1001}, IsBoot: true, Tier: 2},
	{ID: 3009, NameCn: "轻灵之靴", Cost: 1000, From: []int{1001}, IsBoot: true, Tier: 2},
	{ID: 3010, NameCn: "共生鞋鱼", Cost: 900, From: []int{1001}, IsBoot: true, Tier: 2},
	{ID: 3011, NameCn: "炼金科技纯化器", Cost: 1900, From: []int{3916, 3114}, Tier: 3},
	{ID: 3013, NameCn: "灵犀众魂", Cost: 900, From: []int{3010}, IsBoot: true, Tier: 3},
	{ID: 3020, NameCn: "法师之靴", Cost: 1100, From: []int{1001}, IsBoot: true, Tier: 2},
	{ID: 3024, NameCn: "冰川圆盾", Cost: 900, From: []int{1029, 1027, 2022}, Tier: 2},
	{ID: 3026, NameCn: "守护天使", Cost: 3200, From: []int{2019, 1038}, Tier: 3},
	{ID: 3031, NameCn: "无尽之刃", Cost: 3500, From: []int{1038, 1037, 1018}, Tier: 3},
	{ID: 3032, NameCn: "育恩塔尔荒野箭", Cost: 3000, From: []int{1038, 3144, 1036}, Tier: 3},
	{ID: 3033, NameCn: "凡性的提醒", Cost: 3000, From: []int{3123, 3035, 1018}, Tier: 3},
	{ID: 3035, NameCn: "最后的轻语", Cost: 1450, From: []int{1036, 1036}, Tier: 2},
	{ID: 3036, NameCn: "多米尼克领主的致意", Cost: 3300, From: []int{3035, 6670}, Tier: 3},
	{ID: 3040, NameCn: "炽天使之拥", Cost: 2900, From: []int{3003}, Tier: 3},
	{ID: 3041, NameCn: "梅贾的窃魂卷", Cost: 1500, From: []int{1082}, Tier: 2},
	{ID: 3042, NameCn: "魔切", Cost: 2900, From: []int{3004}, Tier: 3},
	{ID: 3044, NameCn: "净蚀", Cost: 1100, From: []int{1028, 1036}, Tier: 2},
	{ID: 3046, NameCn: "幻影之舞", Cost: 2650, From: []int{1042, 3086, 1042}, Tier: 3},
	{ID: 3047, NameCn: "铁板靴", Cost: 1200, From: []int{1001, 1029}, IsBoot: true, Tier: 2},
	{ID: 3050, NameCn: "基克的聚合", Cost: 2200, From: []int{3067, 1029, 1033}, Tier: 3},
	{ID: 3051, NameCn: "缚炉之斧", Cost: 1200, From: []int{1036, 1042, 1036}, Tier: 2},
	{ID: 3053, NameCn: "斯特拉克的挑战护手", Cost: 3200, From: []int{1037, 2021, 1028}, Tier: 3},
	{ID: 3057, NameCn: "耀光", Cost: 900, From: []int{2022}, Tier: 2},
	{ID: 3065, NameCn: "振奋盔甲", Cost: 2700, From: []int{3211, 3067}, Tier: 3},
	{ID: 3066, NameCn: "带翼的月板甲", Cost: 800, From: []int{1028}, Tier: 2},
	{ID: 3067, NameCn: "燃烧宝石", Cost: 800, From: []int{1028, 2022}, Tier: 2},
	{ID: 3068, NameCn: "日炎圣盾", Cost: 2800, From: []int{6660, 1031, 1028}, Tier: 3},
	{ID: 3070, NameCn: "女神之泪", Cost: 400, Tier: 1},
	{ID: 3071, NameCn: "黑色切割者", Cost: 3000, From: []int{3044, 3067, 1037}, Tier: 3},
	{ID: 3072, NameCn: "饮血剑", Cost: 3400, From: []int{1038, 1037, 1053}, Tier: 3},
	{ID: 3073, NameCn: "海克斯注力刚壁", Cost: 3000, From: []int{2021, 1042, 3044}, Tier: 3},
	{ID: 3074, NameCn: "贪欲九头蛇", Cost: 3300, From: []int{3077, 1053, 3133}, Tier: 3},
	{ID: 3075, NameCn: "荆棘之甲", Cost: 2450, From: []int{3076, 1031, 1028}, Tier: 3},
	{ID: 3076, NameCn: "棘刺背心", Cost: 800, From: []int{1029, 1029}, Tier: 2},
	{ID: 3077, NameCn: "提亚马特", Cost: 1200, From: []int{1036, 1036}, Tier: 2},
	{ID: 3078, NameCn: "三相之力", Cost: 3333, From: []int{3057, 3044, 3051}, Tier: 3},
	{ID: 3082, NameCn: "守望者铠甲", Cost: 1000, From: []int{1029, 1029}, Tier: 2},
	{ID: 3083, NameCn: "狂徒铠甲", Cost: 3100, From: []int{1011, 1011, 3801}, Tier: 3},
	{ID: 3084, NameCn: "心之钢", Cost: 3000, From: []int{1011, 3801, 1011}, Tier: 3},
	{ID: 3085, NameCn: "卢安娜的飓风", Cost: 2650, From: []int{3086, 3144}, Tier: 3},
	{ID: 3086, NameCn: "狂热", Cost: 1200, From: []int{1018, 1042}, Tier: 2},
	{ID: 3087, NameCn: "斯塔缇克电刃", Cost: 3000, From: []int{3144, 3113, 1037}, Tier: 3},
	{ID: 3089, NameCn: "灭世者的死亡之帽", Cost: 3500, From: []int{1058, 1058}, Tier: 3},
	{ID: 3091, NameCn: "智慧末刃", Cost: 2800, From: []int{1043, 1057, 1043}, Tier: 3},
	{ID: 3094, NameCn: "疾射火炮", Cost: 2650, From: []int{3086, 3144}, Tier: 3},
	{ID: 3095, NameCn: "岚切", Cost: 3200, From: []int{1038, 1018, 3144}, Tier: 3},
	{ID: 3100, NameCn: "巫妖之祸", Cost: 2900, From: []int{3057, 3113, 1026}, Tier: 3},
	{ID: 3102, NameCn: "女妖面纱", Cost: 3000, From: []int{1058, 4632}, Tier: 3},
	{ID: 3107, NameCn: "救赎", Cost: 2300, From: []int{3108, 3114}, Tier: 3},
	{ID: 3108, NameCn: "恶魔法典", Cost: 850, From: []int{1052, 2022}, Tier: 2},
	{ID: 3109, NameCn: "骑士之誓", Cost: 2300, From: []int{3067, 1031, 1006}, Tier: 3},
	{ID: 3110, NameCn: "冰霜之心", Cost: 2500, From: []int{3082, 3024}, Tier: 3},
	{ID: 3111, NameCn: "水银之靴", Cost: 1250, From: []int{1001, 1033}, IsBoot: true, Tier: 2},
	{ID: 3112, NameCn: "守护者法球", Cost: 950, Tier: 1},
	{ID: 3113, NameCn: "以太精魂", Cost: 900, From: []int{1052}, Tier: 2},
	{ID: 3114, NameCn: "禁忌雕像", Cost: 600, From: []int{1004}, Tier: 2},
	{ID: 3115, NameCn: "纳什之牙", Cost: 2900, From: []int{1043, 1026, 3108}, Tier: 3},
	{ID: 3116, NameCn: "瑞莱的冰晶节杖", Cost: 2600, From: []int{1026, 1011, 1052}, Tier: 3},
	{ID: 3117, NameCn: "疾行之靴", Cost: 1000, From: []int{1001}, IsBoot: true, Tier: 2},
	{ID: 3118, NameCn: "残疫", Cost: 2700, From: []int{3802, 1026}, Tier: 3},
	{ID: 3119, NameCn: "凛冬之临", Cost: 2400, From: []int{3070, 1011, 3067}, Tier: 3},
	{ID: 3121, NameCn: "末日寒冬", Cost: 2400, From: []int{3119}, Tier: 3},
	{ID: 3123, NameCn: "死刑宣告", Cost: 800, From: []int{1036}, Tier: 2},
	{ID: 3124, NameCn: "鬼索的狂暴之刃", Cost: 3000, From: []int{1052, 1043, 1037}, Tier: 3},
	{ID: 3133, NameCn: "考尔菲德的战锤", Cost: 1050, From: []int{1036, 2022, 1036}, Tier: 2},
	{ID: 3134, NameCn: "锯齿短匕", Cost: 1000, From: []int{1036, 1036}, Tier: 2},
	{ID: 3135, NameCn: "虚空之杖", Cost: 3000, From: []int{4630, 1026}, Tier: 3},
	{ID: 3137, NameCn: "蜕生", Cost: 3000, From: []int{4630, 3108, 3108}, Tier: 3},
	{ID: 3139, NameCn: "水银弯刀", Cost: 3200, From: []int{3140, 1037, 1053}, Tier: 3},
	{ID: 3140, NameCn: "水银饰带", Cost: 1300, From: []int{1033}, Tier: 2},
	{ID: 3142, NameCn: "幽梦之灵", Cost: 2800, From: []int{3134, 6690, 1036}, Tier: 3},
	{ID: 3143, NameCn: "兰顿之兆", Cost: 2700, From: []int{3082, 1011}, Tier: 3},
	{ID: 3144, NameCn: "斥候弹弓", Cost: 600, From: []int{1042, 1042}, Tier: 2},
	{ID: 3145, NameCn: "海克斯科技发电机", Cost: 1100, From: []int{1052, 1052}, Tier: 2},
	{ID: 3146, NameCn: "海克斯科技枪刃", Cost: 3000, From: []int{1053, 3145, 1052}, Tier: 3},
	{ID: 3147, NameCn: "幽魂面具", Cost: 1300, From: []int{1052, 1028}, Tier: 2},
	{ID: 3152, NameCn: "海克斯科技火箭腰带", Cost: 2650, From: []int{3145, 3067, 1028}, Tier: 3},
	{ID: 3153, NameCn: "破败王者之刃", Cost: 3200, From: []int{1053, 1043, 1037}, Tier: 3},
	{ID: 3155, NameCn: "海克斯饮魔刀", Cost: 1300, From: []int{1036, 1033, 1036}, Tier: 2},
	{ID: 3156, NameCn: "玛莫提乌斯之噬", Cost: 3100, From: []int{3155, 3133}, Tier: 3},
	{ID: 3157, NameCn: "中娅沙漏", Cost: 3250, From: []int{1058, 2420}, Tier: 3},
	{ID: 3158, NameCn: "明朗之靴", Cost: 900, From: []int{1001, 2022}, IsBoot: true, Tier: 2},
	{ID: 3161, NameCn: "朔极之矛", Cost: 3100, From: []int{1037, 2021, 1028}, Tier: 3},
	{ID: 3165, NameCn: "莫雷洛秘典", Cost: 2850, From: []int{3916, 1026, 3067}, Tier: 3},
	{ID: 3168, NameCn: "不朽之路", Cost: 1100, From: []int{3008}, IsBoot: true, Tier: 3},
	{ID: 3170, NameCn: "迅速进军", Cost: 1000, From: []int{3009}, IsBoot: true, Tier: 3},
	{ID: 3171, NameCn: "猩红明朗", Cost: 900, From: []int{3158}, IsBoot: true, Tier: 3},
	{ID: 3172, NameCn: "炮铜胫甲", Cost: 1100, From: []int{3006}, Tier: 3},
	{ID: 3173, NameCn: "带链碾碎者", Cost: 1250, From: []int{3111}, IsBoot: true, Tier: 3},
	{ID: 3174, NameCn: "装甲战靴", Cost: 1200, From: []int{3047}, IsBoot: true, Tier: 3},
	{ID: 3175, NameCn: "灵能使之靴", Cost: 1100, From: []int{3020}, IsBoot: true, Tier: 3},
	{ID: 3176, NameCn: "永远前进", Cost: 900, From: []int{3013}, IsBoot: true, Tier: 3},
	{ID: 3177, NameCn: "守护者之刃", Cost: 950, Tier: 1},
	{ID: 3179, NameCn: "黯影阔剑", Cost: 2800, From: []int{3134, 3133}, Tier: 3},
	{ID: 3181, NameCn: "破舰者", Cost: 3000, From: []int{2021, 3066, 1037}, Tier: 3},
	{ID: 3184, NameCn: "守护者战锤", Cost: 950, Tier: 1},
	{ID: 3190, NameCn: "钢铁烈阳之匣", Cost: 2200, From: []int{3067, 1029, 1033}, Tier: 3},
	{ID: 3211, NameCn: "幽魂斗篷", Cost: 1250, From: []int{1028, 1033, 1006}, Tier: 2},
	{ID: 3222, NameCn: "米凯尔的祝福", Cost: 2300, From: []int{3067, 3114}, Tier: 3},
	{ID: 3302, NameCn: "界弓", Cost: 3000, From: []int{3051, 1043}, Tier: 3},
	{ID: 3330, NameCn: "草间人", Cost: 0, IsTrinket: true, Tier: 1},
	{ID: 3340, NameCn: "侦察守卫", Cost: 0, IsTrinket: true, Tier: 1},
	{ID: 3363, NameCn: "远见改造", Cost: 0, IsTrinket: true, Tier: 1},
	{ID: 3364, NameCn: "神谕透镜", Cost: 0, IsTrinket: true, Tier: 1},
	{ID: 3504, NameCn: "炽热香炉", Cost: 2200, From: []int{3113, 3114}, Tier: 3},
	{ID: 3508, NameCn: "夺萃之镰", Cost: 3050, From: []int{3057, 3133, 1018}, Tier: 3},
	{ID: 3742, NameCn: "亡者的板甲", Cost: 2900, From: []int{3066, 1028, 1031}, Tier: 3},
	{ID: 3748, NameCn: "巨型九头蛇", Cost: 3300, From: []int{3077, 2021, 1011}, Tier: 3},
	{ID: 3801, NameCn: "晶体护腕", Cost: 800, From: []int{1028, 1006}, Tier: 2},
	{ID: 3802, NameCn: "遗失的章节", Cost: 1200, From: []int{1052, 1027, 2022}, Tier: 2},
	{ID: 3803, NameCn: "万世催化石", Cost: 1300, From: []int{1028, 1028, 1027}, Tier: 2},
	{ID: 3814, NameCn: "夜之锋刃", Cost: 3000, From: []int{3134, 2021}, Tier: 3},
	{ID: 3850, NameCn: "窃法之刃", Cost: 400, Tier: 1},
	{ID: 3865, NameCn: "云游图鉴", Cost: 400, Tier: 1},
	{ID: 3866, NameCn: "符文罗盘", Cost: 400, From: []int{3865}, Tier: 2},
	{ID: 3867, NameCn: "异世珍藏", Cost: 400, From: []int{3866}, Tier: 2},
	{ID: 3869, NameCn: "星界据守", Cost: 400, From: []int{3867}, Tier: 3},
	{ID: 3870, NameCn: "圆梦使者", Cost: 400, From: []int{3867}, Tier: 3},
	{ID: 3871, NameCn: "扎兹沙克的溃口", Cost: 400, From: []int{3867}, Tier: 3},
	{ID: 3876, NameCn: "摩天雪橇", Cost: 400, From: []int{3867}, Tier: 3},
	{ID: 3877, NameCn: "血鸣", Cost: 400, From: []int{3867}, Tier: 3},
	{ID: 3916, NameCn: "湮灭宝珠", Cost: 800, From: []int{1052}, Tier: 2},
	{ID: 4005, NameCn: "帝国指令", Cost: 2400, From: []int{1052, 4642, 1052}, Tier: 3},
	{ID: 4401, NameCn: "自然之力", Cost: 2800, From: []int{1057, 1028, 3066}, Tier: 3},
	{ID: 4628, NameCn: "视界专注", Cost: 2700, From: []int{3108, 3108, 1052}, Tier: 3},
	{ID: 4629, NameCn: "星界驱驰", Cost: 3000, From: []int{3067, 3113, 3108}, Tier: 3},
	{ID: 4630, NameCn: "枯萎珠宝", Cost: 1100, From: []int{1052}, Tier: 2},
	{ID: 4632, NameCn: "翠绿屏障", Cost: 1600, From: []int{1052, 1033, 1052}, Tier: 2},
	{ID: 4633, NameCn: "裂隙制造者", Cost: 3100, From: []int{3147, 3108}, Tier: 3},
	{ID: 4635, NameCn: "榨血睥睨", Cost: 1265, From: []int{1028, 1052}, Tier: 2},
	{ID: 4636, NameCn: "暗夜收割者", Cost: 2765, From: []int{3145, 3108}, Tier: 3},
	{ID: 4637, NameCn: "恶魔之拥", Cost: 3000, From: []int{1026, 1011, 1052}, Tier: 3},
	{ID: 4642, NameCn: "班德尔玻璃镜", Cost: 900, From: []int{1004, 1052, 2022}, Tier: 2},
	{ID: 4645, NameCn: "影焰", Cost: 3200, From: []int{3145, 1058}, Tier: 3},
	{ID: 4646, NameCn: "风暴狂涌", Cost: 2800, From: []int{3145, 3113}, Tier: 3},
	{ID: 6333, NameCn: "死亡之舞", Cost: 3300, From: []int{2019, 1037, 3133}, Tier: 3},
	{ID: 6609, NameCn: "炼金朋克链锯剑", Cost: 3000, From: []int{3123, 1011, 3133}, Tier: 3},
	{ID: 6610, NameCn: "焚天", Cost: 3100, From: []int{2021, 3133}, Tier: 3},
	{ID: 6616, NameCn: "流水法杖", Cost: 2250, From: []int{3108, 3114}, Tier: 3},
	{ID: 6617, NameCn: "月石再生器", Cost: 2200, From: []int{3067, 4642}, Tier: 3},
	{ID: 6620, NameCn: "海力亚的回响", Cost: 2200, From: []int{3067, 4642}, Tier: 3},
	{ID: 6621, NameCn: "黎明核心", Cost: 2500, From: []int{1026, 3114, 3114}, Tier: 3},
	{ID: 6631, NameCn: "挺进破坏者", Cost: 3300, From: []int{3077, 3044, 1042}, Tier: 3},
	{ID: 6653, NameCn: "兰德里的折磨", Cost: 3000, From: []int{3147, 2508}, Tier: 3},
	{ID: 6655, NameCn: "卢登的回声", Cost: 2750, From: []int{3802, 3145}, Tier: 3},
	{ID: 6657, NameCn: "时光之杖", Cost: 2600, From: []int{1026, 3803}, Tier: 3},
	{ID: 6660, NameCn: "斑比的熔渣", Cost: 900, From: []int{1028, 2022}, Tier: 2},
	{ID: 6662, NameCn: "冰脉护手", Cost: 2900, From: []int{3057, 1028, 1031}, Tier: 3},
	{ID: 6664, NameCn: "璀璨回响", Cost: 2800, From: []int{6660, 3211}, Tier: 3},
	{ID: 6665, NameCn: "千变者贾修", Cost: 3200, From: []int{1011, 1031, 1057}, Tier: 3},
	{ID: 6670, NameCn: "正午箭袋", Cost: 1300, From: []int{1036, 1018}, Tier: 2},
	{ID: 6672, NameCn: "海妖杀手", Cost: 3000, From: []int{6690, 3051, 1043}, Tier: 3},
	{ID: 6673, NameCn: "不朽盾弓", Cost: 3000, From: []int{1037, 6670}, Tier: 3},
	{ID: 6675, NameCn: "纳沃利烁刃", Cost: 2650, From: []int{1042, 3086, 1042}, Tier: 3},
	{ID: 6676, NameCn: "收集者", Cost: 3000, From: []int{1037, 3134, 1018}, Tier: 3},
	{ID: 6690, NameCn: "剑翎", Cost: 775, From: []int{1036}, Tier: 2},
	{ID: 6692, NameCn: "星蚀", Cost: 2900, From: []int{3133, 1037, 1036}, Tier: 3},
	{ID: 6693, NameCn: "暗行者之爪", Cost: 2850, From: []int{3134, 3133}, Tier: 3},
	{ID: 6694, NameCn: "赛瑞尔达的怨恨", Cost: 3000, From: []int{3133, 3035}, Tier: 3},
	{ID: 6695, NameCn: "巨蛇之牙", Cost: 2500, From: []int{3134, 1037}, Tier: 3},
	{ID: 6696, NameCn: "公理圆弧", Cost: 2750, From: []int{2020, 3133}, Tier: 3},
	{ID: 6697, NameCn: "狂妄", Cost: 2800, From: []int{3134, 3133}, Tier: 3},
	{ID: 6698, NameCn: "亵渎九头蛇", Cost: 2850, From: []int{3077, 2020}, Tier: 3},
	{ID: 6699, NameCn: "电震涡流剑", Cost: 3000, From: []int{2020, 1036, 1036}, Tier: 3},
	{ID: 6701, NameCn: "禁忌时机", Cost: 2700, From: []int{1037, 3134, 1036}, Tier: 3},
	{ID: 8001, NameCn: "厌恨锁链", Cost: 2500, From: []int{3067, 1011}, Tier: 3},
	{ID: 8010, NameCn: "放血者的诅咒", Cost: 2900, From: []int{3147, 3108}, Tier: 3},
	{ID: 8020, NameCn: "深渊面具", Cost: 2650, From: []int{3067, 1057}, Tier: 3},
}

var (
	itemMu    sync.RWMutex
	itemsByID map[int]ItemMeta
)

func init() {
	itemsByID = make(map[int]ItemMeta, len(defaultItems))
	for _, it := range defaultItems {
		itemsByID[it.ID] = cloneItemMeta(it)
	}
}

func cloneItemMeta(it ItemMeta) ItemMeta {
	if len(it.From) > 0 {
		cp := make([]int, len(it.From))
		copy(cp, it.From)
		it.From = cp
	}
	return it
}

// LookupItemByID returns a copy of item metadata by Riot numeric item ID.
func LookupItemByID(id int) (ItemMeta, bool) {
	itemMu.RLock()
	it, ok := itemsByID[id]
	itemMu.RUnlock()
	if !ok {
		return ItemMeta{}, false
	}
	return cloneItemMeta(it), true
}

// AllItems returns a snapshot slice of all known items sorted by numeric ID.
func AllItems() []ItemMeta {
	itemMu.RLock()
	out := make([]ItemMeta, 0, len(itemsByID))
	for _, it := range itemsByID {
		out = append(out, cloneItemMeta(it))
	}
	itemMu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// itemSlotPriority returns Riot-style sorting weight: legendary > upgraded boots > epic > component/starter > consumable.
func itemSlotPriority(meta ItemMeta, hasMeta bool, cost int) int {
	if !hasMeta {
		if cost >= 2000 {
			return 4
		}
		if cost >= 800 {
			return 2
		}
		return 1
	}
	if meta.IsConsumable {
		return 0
	}
	if meta.IsBoot {
		if meta.Tier >= 2 {
			return 3
		}
		return 1
	}
	if meta.Tier >= 3 {
		return 4
	}
	if meta.Tier == 2 {
		return 2
	}
	return 1
}

func isInstantElixir(id int) bool {
	switch id {
	case 2138, 2139, 2140, 2141, 2150, 2151, 2152:
		return true
	default:
		return false
	}
}

// consumeComponent removes one matching component (or recursively its owned sub-components) from held.
func consumeComponent(held *[]contracts.ItemEvent, targetID int, catalog map[int]ItemMeta, visited map[int]bool, depth int) bool {
	if depth > 8 || visited[targetID] {
		return false
	}
	slice := *held
	for i := 0; i < len(slice); i++ {
		if slice[i].ItemId == targetID {
			*held = append(slice[:i], slice[i+1:]...)
			return true
		}
	}
	meta, ok := catalog[targetID]
	if !ok || len(meta.From) == 0 {
		return false
	}
	visited[targetID] = true
	defer delete(visited, targetID)
	consumedAny := false
	for _, subID := range meta.From {
		if consumeComponent(held, subID, catalog, visited, depth+1) {
			consumedAny = true
		}
	}
	return consumedAny
}

// ResolveInventoryAtTime computes a player's active <=6-slot Riot-style inventory at upToSec.
// It recursively consumes From recipe sub-components on purchase, excludes trinkets,
// stacks identical consumables, drops consumables/low-tier filler if active slots exceed 6,
// and sorts remaining items legendary > boots > epic > component > consumable.
func ResolveInventoryAtTime(events []contracts.ItemEvent, upToSec int) []contracts.ItemEvent {
	if len(events) == 0 {
		return nil
	}
	filtered := make([]contracts.ItemEvent, 0, len(events))
	for _, ev := range events {
		if ev.ItemId <= 0 || ev.TimestampSec > upToSec {
			continue
		}
		filtered = append(filtered, ev)
	}
	if len(filtered) == 0 {
		return nil
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].TimestampSec < filtered[j].TimestampSec
	})

	itemMu.RLock()
	snap := make(map[int]ItemMeta, len(itemsByID))
	for id, it := range itemsByID {
		snap[id] = it
	}
	itemMu.RUnlock()

	held := make([]contracts.ItemEvent, 0, 8)
	for _, ev := range filtered {
		meta, ok := snap[ev.ItemId]
		if ok && meta.IsTrinket {
			continue
		}
		if isInstantElixir(ev.ItemId) {
			continue
		}
		if ok {
			if ev.ItemNameCn == "" {
				ev.ItemNameCn = meta.NameCn
			}
			if ev.Cost == 0 {
				ev.Cost = meta.Cost
			}
			if meta.IsConsumable {
				replaced := false
				for i := range held {
					if held[i].ItemId == ev.ItemId {
						held[i] = ev
						replaced = true
						break
					}
				}
				if replaced {
					continue
				}
			}
			if len(meta.From) > 0 {
				visited := map[int]bool{ev.ItemId: true}
				for _, compID := range meta.From {
					consumeComponent(&held, compID, snap, visited, 0)
				}
			}
			// League enforces a single boot slot when switching between completed boot tiers.
			if meta.IsBoot && meta.Tier >= 2 {
				next := held[:0]
				for _, existing := range held {
					if em, eok := snap[existing.ItemId]; eok && em.IsBoot {
						continue
					}
					next = append(next, existing)
				}
				held = next
			}
		}
		held = append(held, ev)
	}

	// Cap active inventory to 6 slots by dropping consumables and lowest-priority filler first.
	if len(held) > 6 {
		for len(held) > 6 {
			dropIdx := 0
			dropMeta, dropOk := snap[held[0].ItemId]
			dropPrio := itemSlotPriority(dropMeta, dropOk, held[0].Cost)
			for i := 1; i < len(held); i++ {
				m, ok := snap[held[i].ItemId]
				p := itemSlotPriority(m, ok, held[i].Cost)
				if p < dropPrio || (p == dropPrio && held[i].Cost < held[dropIdx].Cost) || (p == dropPrio && held[i].Cost == held[dropIdx].Cost && held[i].TimestampSec < held[dropIdx].TimestampSec) {
					dropIdx = i
					dropPrio = p
				}
			}
			held = append(held[:dropIdx], held[dropIdx+1:]...)
		}
	}

	// Sort crisp Riot-style order: legendary > upgraded boots > epic > component/starter > consumable.
	sort.SliceStable(held, func(i, j int) bool {
		mi, oki := snap[held[i].ItemId]
		mj, okj := snap[held[j].ItemId]
		pi := itemSlotPriority(mi, oki, held[i].Cost)
		pj := itemSlotPriority(mj, okj, held[j].Cost)
		if pi != pj {
			return pi > pj
		}
		if held[i].Cost != held[j].Cost {
			return held[i].Cost > held[j].Cost
		}
		if held[i].TimestampSec != held[j].TimestampSec {
			return held[i].TimestampSec < held[j].TimestampSec
		}
		return held[i].ItemId < held[j].ItemId
	})
	return held
}
