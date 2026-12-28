package gamedata

import (
	"context"
	"errors"
	"testing"

	"riftsensei/internal/contracts"
)

func TestChampionCatalogCoverageAndNormalization(t *testing.T) {
	all := AllChampions()
	if len(all) < 165 {
		t.Fatalf("expected >= 165 champions, got %d", len(all))
	}

	// Verify slice isolation (mutating returned copy must not mutate registry).
	origKey := all[0].Key
	all[0].Key = "MUTATED"
	if AllChampions()[0].Key != origKey {
		t.Fatal("AllChampions returned a shared slice instead of a copy")
	}

	required := []struct {
		id     int
		key    string
		nameCn string
	}{
		{799, "Ambessa", "安蓓萨"},
		{893, "Aurora", "阿萝拉"},
		{901, "Smolder", "斯莫德"},
		{910, "Hwei", "彗"},
		{800, "Mel", "梅尔"},
		{804, "Yunara", "芸阿娜"},
		{31, "Chogath", "科加斯"},
		{897, "KSante", "奎桑提"},
		{102, "Shyvana", "希瓦娜"},
		{121, "Khazix", "卡兹克"},
		{59, "JarvanIV", "嘉文四世"},
		{5, "XinZhao", "赵信"},
		{145, "Kaisa", "卡莎"},
		{200, "Belveth", "卑尔维斯"},
		{64, "LeeSin", "李青"},
		{421, "RekSai", "雷克塞"},
		{62, "MonkeyKing", "孙悟空"},
		{233, "Briar", "贝蕾亚"},
		{950, "Naafiri", "纳亚菲利"},
		{902, "Milio", "米利欧"},
		{895, "Nilah", "尼菈"},
		{888, "Renata", "烈娜塔"},
		{221, "Zeri", "泽丽"},
		{711, "Vex", "薇古丝"},
		{166, "Akshan", "阿克尚"},
		{887, "Gwen", "格温"},
		{234, "Viego", "佛耶戈"},
		{526, "Rell", "芮尔"},
		{147, "Seraphine", "萨勒芬妮"},
		{360, "Samira", "莎弥拉"},
		{777, "Yone", "永恩"},
		{876, "Lillia", "莉莉娅"},
		{875, "Sett", "瑟提"},
		{523, "Aphelios", "厄斐琉斯"},
		{235, "Senna", "赛娜"},
		{246, "Qiyana", "奇亚娜"},
		{350, "Yuumi", "悠米"},
	}

	for _, tc := range required {
		byID, ok := LookupChampionByID(tc.id)
		if !ok {
			t.Errorf("missing champion ID %d (%s)", tc.id, tc.key)
			continue
		}
		if byID.Key != tc.key || byID.NameCn != tc.nameCn {
			t.Errorf("ID %d mismatch: got {%d %q %q}, want {%d %q %q}",
				tc.id, byID.ID, byID.Key, byID.NameCn, tc.id, tc.key, tc.nameCn)
		}
		byKey, ok := LookupChampionByKey(tc.key)
		if !ok || byKey.ID != tc.id {
			t.Errorf("LookupChampionByKey(%q) failed: got %+v ok=%v", tc.key, byKey, ok)
		}
	}

	normCases := map[string]string{
		"Cho'Gath":       "Chogath",
		"k'sante":        "KSante",
		"Kha'Zix":        "Khazix",
		"Kai'Sa":         "Kaisa",
		"Bel'Veth":       "Belveth",
		"Vel'Koz":        "Velkoz",
		"Rek'Sai":        "RekSai",
		"Wukong":         "MonkeyKing",
		"Nunu & Willump": "Nunu",
		"Renata Glasc":   "Renata",
		"Jarvan IV":      "JarvanIV",
		"Dr. Mundo":      "DrMundo",
		"Lee Sin":        "LeeSin",
		"Master Yi":      "MasterYi",
		"Miss Fortune":   "MissFortune",
		"Tahm Kench":     "TahmKench",
		"Twisted Fate":   "TwistedFate",
		"Aurelion Sol":   "AurelionSol",
		"LeBlanc":        "Leblanc",
		"FiddleSticks":   "Fiddlesticks",
	}
	for raw, want := range normCases {
		if got := NormalizeChampionKey(raw); got != want {
			t.Errorf("NormalizeChampionKey(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestItemCatalogCoverage(t *testing.T) {
	items := AllItems()
	if len(items) < 160 {
		t.Fatalf("expected >= 160 items, got %d", len(items))
	}

	mustHave := []int{
		// Requested S16 legendaries
		3084, 3078, 3071, 6610, 3161, 3742, 4401, 6665,
		6697, 6676, 6673, 3814, 6631, 3073, 6698, 3748,
		3152, 4633, 6653, 3118, 4646, 3157, 3102, 6701,
		6696, 6692, 6333, 3053, 3026, 3075, 3143, 3065,
		2502, 6664, 2504,
		// Core components & boots & trinkets
		1028, 1029, 1033, 1036, 1037, 1038, 1052, 3067,
		3134, 3057, 3044, 3077, 3133, 3024, 3082, 3108,
		3145, 3802, 2022, 1001, 3047, 3111, 3340, 3364,
	}
	for _, id := range mustHave {
		it, ok := LookupItemByID(id)
		if !ok {
			t.Errorf("missing required item ID %d", id)
			continue
		}
		if it.NameCn == "" {
			t.Errorf("item ID %d has empty NameCn", id)
		}
	}

	// Verify Heartsteel recipe includes Giant's Belt (1011) and Crystalline Bracer (3801).
	hs, ok := LookupItemByID(3084)
	if !ok || len(hs.From) == 0 {
		t.Fatalf("expected Heartsteel (3084) with recipe From, got %+v", hs)
	}
	// Verify trinket & boot flags.
	if w, _ := LookupItemByID(3340); !w.IsTrinket {
		t.Errorf("expected 3340 to be marked IsTrinket")
	}
	if b, _ := LookupItemByID(3047); !b.IsBoot || b.Tier < 2 {
		t.Errorf("expected 3047 to be marked IsBoot Tier>=2, got %+v", b)
	}
	if p, _ := LookupItemByID(2003); !p.IsConsumable {
		t.Errorf("expected 2003 to be marked IsConsumable")
	}
}

func TestResolveInventoryRecursiveConsumption(t *testing.T) {
	// Scenario 1: Heartsteel built directly over Ruby Crystal + Giant's Belt + Crystalline Bracer leaves only Heartsteel.
	events := []contracts.ItemEvent{
		{TimestampSec: 60, ItemId: 3340, ItemNameCn: "侦察守卫", Cost: 0},    // trinket -> excluded
		{TimestampSec: 60, ItemId: 2003, ItemNameCn: "生命药水", Cost: 50},   // consumable
		{TimestampSec: 200, ItemId: 1028, ItemNameCn: "红水晶", Cost: 400},  // consumed by 2nd 1011 branch of Heartsteel
		{TimestampSec: 320, ItemId: 1011, ItemNameCn: "巨人腰带", Cost: 900}, // direct component of Heartsteel
		{TimestampSec: 400, ItemId: 3801, ItemNameCn: "晶体护腕", Cost: 800}, // direct component of Heartsteel
		{TimestampSec: 520, ItemId: 3084, ItemNameCn: "心之钢", Cost: 3000}, // consumes 1011, 3801, and recursive 1028
	}
	inv := ResolveInventoryAtTime(events, 520)
	if len(inv) != 2 || inv[0].ItemId != 3084 || inv[1].ItemId != 2003 {
		t.Fatalf("expected [3084, 2003] after Heartsteel recursive consumption, got %+v", inv)
	}

	// Scenario 2: Full Heartsteel build from raw Ruby Crystals + Rejuvenation Bead (no intermediate 1011/3801 events).
	rawEvents := []contracts.ItemEvent{
		{TimestampSec: 100, ItemId: 1028, Cost: 400},
		{TimestampSec: 150, ItemId: 1028, Cost: 400},
		{TimestampSec: 200, ItemId: 1028, Cost: 400},
		{TimestampSec: 250, ItemId: 1006, Cost: 300}, // Rejuvenation Bead -> inside 3801
		{TimestampSec: 450, ItemId: 3084, Cost: 3000},
	}
	rawInv := ResolveInventoryAtTime(rawEvents, 500)
	if len(rawInv) != 1 || rawInv[0].ItemId != 3084 {
		t.Fatalf("expected strictly [3084] with zero orphaned basic components, got %+v", rawInv)
	}

	// Scenario 3: Late game > 6 slots drops consumables/filler and sorts legendary > boots > epic > component.
	lateEvents := []contracts.ItemEvent{
		{TimestampSec: 10, ItemId: 1054, Cost: 450},    // Doran's Shield (starter)
		{TimestampSec: 10, ItemId: 2003, Cost: 50},     // Potion (consumable)
		{TimestampSec: 120, ItemId: 2055, Cost: 75},    // Control Ward (consumable)
		{TimestampSec: 200, ItemId: 2055, Cost: 75},    // Stacked Control Ward
		{TimestampSec: 300, ItemId: 1001, Cost: 300},   // Boots T1
		{TimestampSec: 420, ItemId: 3047, Cost: 1200},  // Plated Steelcaps T2 (consumes 1001)
		{TimestampSec: 600, ItemId: 3084, Cost: 3000},  // Heartsteel (legendary)
		{TimestampSec: 800, ItemId: 3067, Cost: 800},   // Kindlegem (epic)
		{TimestampSec: 900, ItemId: 3068, Cost: 2800},  // Sunfire (legendary)
		{TimestampSec: 1100, ItemId: 3075, Cost: 2450}, // Thornmail (legendary)
		{TimestampSec: 1300, ItemId: 6665, Cost: 3200}, // Jak'Sho (legendary)
		{TimestampSec: 1500, ItemId: 4401, Cost: 2800}, // Force of Nature (legendary)
		{TimestampSec: 1700, ItemId: 3111, Cost: 1250}, // Boot swap -> replaces 3047
		{TimestampSec: 1800, ItemId: 3364, Cost: 0},    // Sweeper trinket -> excluded
		{TimestampSec: 1850, ItemId: 2138, Cost: 500},  // Elixir of Iron -> excluded
	}
	lateInv := ResolveInventoryAtTime(lateEvents, 2000)
	if len(lateInv) != 6 {
		t.Fatalf("expected 6 active slots, got %d: %+v", len(lateInv), lateInv)
	}
	wantOrder := []int{6665, 3084, 3068, 4401, 3075, 3111}
	for i, wantID := range wantOrder {
		if lateInv[i].ItemId != wantID {
			t.Errorf("slot %d: got %d (%s), want %d (full: %+v)", i, lateInv[i].ItemId, lateInv[i].ItemNameCn, wantID, lateInv)
		}
	}
}

func TestSyncFromLCU(t *testing.T) {
	// Snapshot and restore global registries after test so other tests remain isolated.
	origChampsByID := make(map[int]ChampionMeta, len(champsByID))
	for k, v := range champsByID {
		origChampsByID[k] = v
	}
	origItemsByID := make(map[int]ItemMeta, len(itemsByID))
	for k, v := range itemsByID {
		origItemsByID[k] = v
	}
	defer func() {
		champMu.Lock()
		champsByID = origChampsByID
		champsByKey = make(map[string]ChampionMeta, len(origChampsByID)+len(championAliases))
		for _, c := range champsByID {
			champsByKey[normalizeRawKey(c.Key)] = c
		}
		for alias, canonical := range championAliases {
			if c, ok := champsByKey[normalizeRawKey(canonical)]; ok {
				champsByKey[alias] = c
			}
		}
		rebuildChampsSortedLocked()
		champMu.Unlock()

		itemMu.Lock()
		itemsByID = origItemsByID
		itemMu.Unlock()
	}()

	mockFetch := func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case "/lol-game-data/assets/v1/champion-summary.json":
			return []byte(`[
				{"id": -1, "name": "None", "alias": "None"},
				{"id": 31, "name": "Cho'Gath", "alias": "Chogath"},
				{"id": 999, "name": "星渊旅者", "alias": "AstralNomad"}
			]`), nil
		case "/lol-game-data/assets/v1/items.json":
			return []byte(`[
				{"id": 3084, "name": "Heartsteel", "priceTotal": 3000, "from": [1011, 3801, 1011], "categories": ["Health"]},
				{"id": 9991, "name": "裂界权杖", "priceTotal": 3100, "from": [1052, 3108], "categories": ["SpellDamage"]}
			]`), nil
		default:
			return nil, errors.New("unexpected path: " + path)
		}
	}

	cAdded, iAdded, err := SyncFromLCU(context.Background(), mockFetch)
	if err != nil {
		t.Fatalf("SyncFromLCU unexpected error: %v", err)
	}
	if cAdded != 1 || iAdded != 1 {
		t.Fatalf("expected champsAdded=1 itemsAdded=1, got %d %d", cAdded, iAdded)
	}

	// Existing Chinese localized names must NOT be overwritten by EN client ASCII names.
	cho, ok := LookupChampionByID(31)
	if !ok || cho.NameCn != "科加斯" {
		t.Errorf("expected Chogath NameCn preserved as 科加斯, got %+v", cho)
	}
	hs, ok := LookupItemByID(3084)
	if !ok || hs.NameCn != "心之钢" {
		t.Errorf("expected Heartsteel NameCn preserved as 心之钢, got %+v", hs)
	}

	// Newly synced entries must be immediately discoverable.
	newChamp, ok := LookupChampionByKey("astralnomad")
	if !ok || newChamp.ID != 999 || newChamp.NameCn != "星渊旅者" {
		t.Errorf("expected new synced champion 999, got %+v ok=%v", newChamp, ok)
	}
	newItem, ok := LookupItemByID(9991)
	if !ok || newItem.Tier != 3 || newItem.Cost != 3100 {
		t.Errorf("expected new synced legendary item 9991, got %+v ok=%v", newItem, ok)
	}
}
