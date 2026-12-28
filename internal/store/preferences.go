package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"riftsensei/internal/contracts"
)

const preferencesFileName = "preferences.json"

// DefaultPreferences returns canonical studio defaults.
func DefaultPreferences() contracts.AppPreferences {
	return contracts.AppPreferences{
		DefaultTerrainMode:  "terrain",
		DefaultPreRollSec:   5,
		DefaultReplaySpeed:  0.5,
		UnspentGoldAlert:    1200,
		AutoFocusNewMatch:   true,
		ShowSandboxMatches:  false,
		LeagueInstallDir:    "",
		GameCfgPath:         "",
		ReplayFolderDir:     "",
		HistorySyncLimit:    20,
		AutoPostGameAudit:   false,
		MainRole:            "",
		CoachNote:           "",
		MaxArchivedMatches:  maxArchivedMatches,
		OpenBrowserOnLaunch: true,
		LaunchAtLogin:       false,
	}
}

// NormalizePreferences clamps and sanitizes user-provided preferences.
func NormalizePreferences(in contracts.AppPreferences) contracts.AppPreferences {
	def := DefaultPreferences()
	out := in

	mode := strings.ToLower(strings.TrimSpace(out.DefaultTerrainMode))
	if mode != "terrain" && mode != "wireframe" {
		out.DefaultTerrainMode = def.DefaultTerrainMode
	} else {
		out.DefaultTerrainMode = mode
	}

	switch out.DefaultPreRollSec {
	case 0, 3, 5, 8, 10:
		if out.DefaultPreRollSec == 0 {
			out.DefaultPreRollSec = def.DefaultPreRollSec
		}
	default:
		if out.DefaultPreRollSec < 0 || out.DefaultPreRollSec > 15 {
			out.DefaultPreRollSec = def.DefaultPreRollSec
		}
	}

	switch out.DefaultReplaySpeed {
	case 0.25, 0.5, 1.0, 1.5, 2.0:
	default:
		out.DefaultReplaySpeed = def.DefaultReplaySpeed
	}

	if out.UnspentGoldAlert < 600 || out.UnspentGoldAlert > 4000 {
		out.UnspentGoldAlert = def.UnspentGoldAlert
	}

	switch out.HistorySyncLimit {
	case 10, 20, 50:
	default:
		if out.HistorySyncLimit <= 0 {
			out.HistorySyncLimit = def.HistorySyncLimit
		} else if out.HistorySyncLimit < 10 {
			out.HistorySyncLimit = 10
		} else if out.HistorySyncLimit > 50 {
			out.HistorySyncLimit = 50
		}
	}

	role := strings.ToUpper(strings.TrimSpace(out.MainRole))
	switch role {
	case "", "TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY":
		out.MainRole = role
	case "JG":
		out.MainRole = "JUNGLE"
	case "MID":
		out.MainRole = "MIDDLE"
	case "ADC", "BOT":
		out.MainRole = "BOTTOM"
	case "SUP", "SUPPORT":
		out.MainRole = "UTILITY"
	default:
		out.MainRole = ""
	}

	out.LeagueInstallDir = strings.TrimSpace(out.LeagueInstallDir)
	out.GameCfgPath = strings.TrimSpace(out.GameCfgPath)
	out.ReplayFolderDir = strings.TrimSpace(out.ReplayFolderDir)
	out.CoachNote = truncateRunes(strings.TrimSpace(out.CoachNote), 200)

	if out.MaxArchivedMatches <= 0 {
		out.MaxArchivedMatches = def.MaxArchivedMatches
	} else if out.MaxArchivedMatches < 20 {
		out.MaxArchivedMatches = 20
	} else if out.MaxArchivedMatches > 1000 {
		out.MaxArchivedMatches = 1000
	}

	return out
}

func (s *Store) loadOrInitPreferences() error {
	path := filepath.Join(s.dir, preferencesFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read preferences.json: %w", err)
		}
		def := DefaultPreferences()
		s.prefs = def
		b, mErr := json.MarshalIndent(def, "", "  ")
		if mErr != nil {
			return fmt.Errorf("marshal default preferences: %w", mErr)
		}
		return writeFileAtomic(path, append(b, '\n'), 0o600)
	}

	// Unmarshal on top of DefaultPreferences so boolean defaults like OpenBrowserOnLaunch=true
	// remain intact when upgrading from older preference schemas.
	prefs := DefaultPreferences()
	if err := json.Unmarshal(data, &prefs); err != nil {
		return fmt.Errorf("parse preferences.json: %w", err)
	}
	s.prefs = NormalizePreferences(prefs)
	_ = os.Chmod(path, 0o600)
	return nil
}

// GetPreferences returns a thread-safe snapshot of current AppPreferences.
func (s *Store) GetPreferences() contracts.AppPreferences {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.prefs
}

// SavePreferences validates and atomically persists AppPreferences to preferences.json (0600).
func (s *Store) SavePreferences(in contracts.AppPreferences) (contracts.AppPreferences, error) {
	norm := NormalizePreferences(in)

	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return contracts.AppPreferences{}, fmt.Errorf("marshal preferences: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, preferencesFileName), append(data, '\n'), 0o600); err != nil {
		return contracts.AppPreferences{}, fmt.Errorf("write preferences.json: %w", err)
	}
	s.prefs = norm

	// Enforce updated MaxArchivedMatches cap immediately if shrunk.
	matchesDir := filepath.Join(s.dir, matchesDirName)
	_ = s.pruneMatchesWithCapLocked(matchesDir, norm.MaxArchivedMatches)

	return norm, nil
}

// ClearAudits wipes all persisted semantic audit marks.
func (s *Store) ClearAudits() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	empty := make(map[string][]contracts.RuleAuditMark)
	data, err := json.MarshalIndent(empty, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal empty audits: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, auditsFileName), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write audits.json: %w", err)
	}
	s.audits = empty
	return nil
}

// ClearArchivedMatches deletes all JSON files under <storeDir>/matches/.
func (s *Store) ClearArchivedMatches() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Join(s.dir, matchesDirName)
	items, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, it := range items {
		if !it.IsDir() && strings.HasSuffix(it.Name(), ".json") {
			_ = os.Remove(filepath.Join(dir, it.Name()))
		}
	}
	return nil
}

// ImportRules merges or replaces tactical rules atomically.
func (s *Store) ImportRules(incoming []contracts.TacticalRule, replace bool) ([]contracts.TacticalRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var base []contracts.TacticalRule
	if !replace {
		base = make([]contracts.TacticalRule, len(s.rules))
		copy(base, s.rules)
	}

	byTitle := make(map[string]int, len(base))
	byID := make(map[string]int, len(base))
	for i, r := range base {
		byID[r.Id] = i
		byTitle[strings.ToLower(strings.TrimSpace(r.Title))] = i
	}

	for _, raw := range incoming {
		title := strings.TrimSpace(raw.Title)
		content := strings.TrimSpace(raw.Content)
		if title == "" && content == "" {
			continue
		}
		if title == "" {
			title = truncateRunes(content, 16)
		}
		if content == "" {
			content = title
		}
		scope := strings.TrimSpace(raw.Scope)
		if scope == "" {
			scope = "全局"
		}
		item := contracts.TacticalRule{
			Id:        strings.TrimSpace(raw.Id),
			Title:     title,
			Content:   content,
			Scope:     scope,
			Enabled:   raw.Enabled,
			CreatedAt: strings.TrimSpace(raw.CreatedAt),
		}
		if item.Id != "" {
			if idx, ok := byID[item.Id]; ok {
				base[idx] = item
				continue
			}
		}
		if idx, ok := byTitle[strings.ToLower(title)]; ok {
			item.Id = base[idx].Id
			if item.CreatedAt == "" {
				item.CreatedAt = base[idx].CreatedAt
			}
			base[idx] = item
			continue
		}
		if item.Id == "" {
			item.Id = fmt.Sprintf("rule-imp-%d", len(base)+1)
		}
		base = append(base, item)
		byID[item.Id] = len(base) - 1
		byTitle[strings.ToLower(title)] = len(base) - 1
	}

	if err := s.persistRulesLocked(base); err != nil {
		return nil, err
	}
	s.rules = base
	return s.decorateRulesWithComplianceLocked(s.rules), nil
}

// LocalDiskMetrics returns archived match bytes/count, audit count, and rule count.
func (s *Store) LocalDiskMetrics() (matchCount int, matchBytes int64, maxMatches int, auditMatches int, rulesCount int) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	maxMatches = s.prefs.MaxArchivedMatches
	if maxMatches <= 0 {
		maxMatches = maxArchivedMatches
	}
	auditMatches = len(s.audits)
	rulesCount = len(s.rules)

	dir := filepath.Join(s.dir, matchesDirName)
	items, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, maxMatches, auditMatches, rulesCount
	}
	for _, it := range items {
		if it.IsDir() || !strings.HasSuffix(it.Name(), ".json") {
			continue
		}
		matchCount++
		if info, iErr := it.Info(); iErr == nil {
			matchBytes += info.Size()
		}
	}
	return matchCount, matchBytes, maxMatches, auditMatches, rulesCount
}
