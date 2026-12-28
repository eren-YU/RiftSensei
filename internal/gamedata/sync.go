package gamedata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const (
	lcuChampionSummaryPath = "/lol-game-data/assets/v1/champion-summary.json"
	lcuItemsPath           = "/lol-game-data/assets/v1/items.json"
)

type lcuChampionSummary struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Alias string `json:"alias"`
}

type lcuItemEntry struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	PriceTotal int      `json:"priceTotal"`
	From       []int    `json:"from"`
	Categories []string `json:"categories"`
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func inferItemFlags(entry lcuItemEntry) (isBoot, isConsumable, isTrinket bool, tier int) {
	for _, cat := range entry.Categories {
		switch strings.ToLower(strings.TrimSpace(cat)) {
		case "boots":
			isBoot = true
		case "consumable":
			isConsumable = true
		case "trinket":
			isTrinket = true
		}
	}
	switch entry.ID {
	case 3330, 3340, 3363, 3364:
		isTrinket = true
	case 1001, 2422, 3006, 3008, 3009, 3010, 3013, 3020, 3047, 3111, 3117, 3158, 3168, 3170, 3171, 3173, 3174, 3175, 3176:
		isBoot = true
	}
	if isTrinket || isConsumable {
		tier = 1
		return
	}
	if isBoot {
		if entry.ID == 1001 || entry.ID == 2422 {
			tier = 1
		} else if entry.ID == 3013 || entry.ID >= 3168 && entry.ID <= 3176 {
			tier = 3
		} else {
			tier = 2
		}
		return
	}
	if entry.PriceTotal >= 2000 {
		tier = 3
	} else if len(entry.From) > 0 {
		tier = 2
	} else {
		tier = 1
	}
	return
}

// SyncFromLCU fetches live champion and item catalogs from the League Client
// game-data endpoints and merges new or updated entries into the runtime registry.
// It preserves existing Chinese localized names when an English client returns ASCII.
func SyncFromLCU(ctx context.Context, fetchJSON func(ctx context.Context, path string) ([]byte, error)) (champsAdded, itemsAdded int, err error) {
	if fetchJSON == nil {
		return 0, 0, errors.New("gamedata: fetchJSON callback is nil")
	}

	var errs []error

	if raw, ferr := fetchJSON(ctx, lcuChampionSummaryPath); ferr != nil {
		errs = append(errs, fmt.Errorf("fetch champion-summary: %w", ferr))
	} else {
		var entries []lcuChampionSummary
		if uerr := json.Unmarshal(raw, &entries); uerr != nil {
			errs = append(errs, fmt.Errorf("decode champion-summary: %w", uerr))
		} else {
			champsAdded = mergeChampions(entries)
		}
	}

	if raw, ferr := fetchJSON(ctx, lcuItemsPath); ferr != nil {
		errs = append(errs, fmt.Errorf("fetch items: %w", ferr))
	} else {
		var entries []lcuItemEntry
		if uerr := json.Unmarshal(raw, &entries); uerr != nil {
			errs = append(errs, fmt.Errorf("decode items: %w", uerr))
		} else {
			itemsAdded = mergeItems(entries)
		}
	}

	return champsAdded, itemsAdded, errors.Join(errs...)
}

func mergeChampions(entries []lcuChampionSummary) int {
	champMu.Lock()
	defer champMu.Unlock()

	added := 0
	dirty := false
	for _, e := range entries {
		key := strings.TrimSpace(e.Alias)
		name := strings.TrimSpace(e.Name)
		if e.ID <= 0 || key == "" || strings.EqualFold(key, "none") {
			continue
		}
		if name == "" {
			name = key
		}
		existing, exists := champsByID[e.ID]
		if !exists {
			meta := ChampionMeta{
				ID:     e.ID,
				Key:    key,
				NameCn: name,
			}
			champsByID[e.ID] = meta
			champsByKey[normalizeRawKey(meta.Key)] = meta
			added++
			dirty = true
			continue
		}

		updated := existing
		changed := false
		if existing.Key != key {
			// Avoid overriding a canonical DataDragon key only if incoming key is valid non-empty.
			delete(champsByKey, normalizeRawKey(existing.Key))
			updated.Key = key
			changed = true
		}
		if name != existing.NameCn && (existing.NameCn == "" || hasHan(name) || !hasHan(existing.NameCn)) {
			updated.NameCn = name
			changed = true
		}
		if changed {
			champsByID[e.ID] = updated
			champsByKey[normalizeRawKey(updated.Key)] = updated
			dirty = true
		}
	}

	if dirty {
		for alias, canonical := range championAliases {
			if c, ok := champsByKey[normalizeRawKey(canonical)]; ok {
				champsByKey[alias] = c
			}
		}
		rebuildChampsSortedLocked()
	}
	return added
}

func mergeItems(entries []lcuItemEntry) int {
	itemMu.Lock()
	defer itemMu.Unlock()

	added := 0
	for _, e := range entries {
		name := strings.TrimSpace(e.Name)
		if e.ID <= 0 || e.ID >= 10000 || name == "" {
			continue
		}
		isBoot, isConsumable, isTrinket, tier := inferItemFlags(e)
		var frm []int
		if len(e.From) > 0 {
			frm = make([]int, len(e.From))
			copy(frm, e.From)
		}

		existing, exists := itemsByID[e.ID]
		if !exists {
			itemsByID[e.ID] = ItemMeta{
				ID:           e.ID,
				NameCn:       name,
				Cost:         e.PriceTotal,
				From:         frm,
				IsBoot:       isBoot,
				IsConsumable: isConsumable,
				IsTrinket:    isTrinket,
				Tier:         tier,
			}
			added++
			continue
		}

		// Update existing item safely while preserving localized Chinese name against EN client ASCII.
		updated := cloneItemMeta(existing)
		if existing.NameCn == "" || hasHan(name) || !hasHan(existing.NameCn) {
			updated.NameCn = name
		}
		if e.PriceTotal > 0 {
			updated.Cost = e.PriceTotal
		}
		if len(e.From) > 0 {
			updated.From = frm
		}
		if isBoot {
			updated.IsBoot = true
		}
		if isConsumable {
			updated.IsConsumable = true
		}
		if isTrinket {
			updated.IsTrinket = true
		}
		if tier > 0 && (len(e.From) > 0 || e.PriceTotal > 0 || updated.Tier == 0) {
			updated.Tier = tier
		}
		itemsByID[e.ID] = updated
	}
	return added
}
