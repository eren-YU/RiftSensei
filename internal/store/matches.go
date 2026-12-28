package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"riftsensei/internal/contracts"
)

const (
	matchesDirName     = "matches"
	maxArchivedMatches = 200
)

var (
	// ErrMatchNotFound indicates the requested archived match does not exist.
	ErrMatchNotFound = errors.New("未找到归档对局")
	// ErrInvalidMatchID indicates an empty or unsafe match identifier.
	ErrInvalidMatchID = errors.New("无效的对局 ID")
)

type matchEntry struct {
	id      string
	path    string
	summary contracts.MatchSummary
	modTime time.Time
}

// SaveMatch atomically persists a MatchDetail under <storeDir>/matches/{matchId}.json
// and keeps at most 200 archived matches (pruning the oldest entries).
func (s *Store) SaveMatch(match contracts.MatchDetail) error {
	safeID, err := sanitizeMatchID(match.Summary.MatchId)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Join(s.dir, matchesDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create matches dir: %w", err)
	}

	data, err := json.Marshal(match)
	if err != nil {
		return fmt.Errorf("marshal match: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(dir, safeID+".json"), data, 0o600); err != nil {
		return fmt.Errorf("write archived match: %w", err)
	}
	return s.pruneMatchesLocked(dir)
}

// ListMatches returns summaries for all archived matches sorted newest-first.
func (s *Store) ListMatches() ([]contracts.MatchSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := s.readMatchEntriesLocked()
	if err != nil {
		return nil, err
	}
	sortMatchEntriesNewestFirst(entries)
	out := make([]contracts.MatchSummary, len(entries))
	for i, e := range entries {
		out[i] = e.summary
	}
	return out, nil
}

// LoadMatch reads an archived MatchDetail from disk by matchId.
func (s *Store) LoadMatch(matchId string) (contracts.MatchDetail, error) {
	safeID, err := sanitizeMatchID(matchId)
	if err != nil {
		return contracts.MatchDetail{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	path := filepath.Join(s.dir, matchesDirName, safeID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return contracts.MatchDetail{}, ErrMatchNotFound
		}
		return contracts.MatchDetail{}, fmt.Errorf("read archived match: %w", err)
	}
	var detail contracts.MatchDetail
	if err := json.Unmarshal(data, &detail); err != nil {
		return contracts.MatchDetail{}, fmt.Errorf("parse archived match: %w", err)
	}
	return detail, nil
}

// CountMatches returns the number of archived match files on disk.
func (s *Store) CountMatches() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dir := filepath.Join(s.dir, matchesDirName)
	items, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, it := range items {
		if !it.IsDir() && strings.HasSuffix(it.Name(), ".json") {
			count++
		}
	}
	return count
}

func (s *Store) readMatchEntriesLocked() ([]matchEntry, error) {
	dir := filepath.Join(s.dir, matchesDirName)
	items, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []matchEntry{}, nil
		}
		return nil, fmt.Errorf("read matches dir: %w", err)
	}
	entries := make([]matchEntry, 0, len(items))
	for _, it := range items {
		if it.IsDir() || !strings.HasSuffix(it.Name(), ".json") {
			continue
		}
		p := filepath.Join(dir, it.Name())
		data, rErr := os.ReadFile(p)
		if rErr != nil {
			continue
		}
		var env struct {
			Summary contracts.MatchSummary `json:"summary"`
		}
		if uErr := json.Unmarshal(data, &env); uErr != nil || env.Summary.MatchId == "" {
			continue
		}
		var mod time.Time
		if info, sErr := it.Info(); sErr == nil {
			mod = info.ModTime()
		}
		entries = append(entries, matchEntry{
			id:      env.Summary.MatchId,
			path:    p,
			summary: env.Summary,
			modTime: mod,
		})
	}
	return entries, nil
}

func (s *Store) pruneMatchesLocked(dir string) error {
	capLimit := s.prefs.MaxArchivedMatches
	if capLimit <= 0 {
		capLimit = maxArchivedMatches
	}
	return s.pruneMatchesWithCapLocked(dir, capLimit)
}

func (s *Store) pruneMatchesWithCapLocked(dir string, capLimit int) error {
	if capLimit <= 0 {
		capLimit = maxArchivedMatches
	}
	entries, err := s.readMatchEntriesLocked()
	if err != nil || len(entries) <= capLimit {
		return err
	}
	sortMatchEntriesNewestFirst(entries)
	for _, stale := range entries[capLimit:] {
		_ = os.Remove(stale.path)
	}
	return nil
}

func sortMatchEntriesNewestFirst(entries []matchEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].summary.TimestampMs != entries[j].summary.TimestampMs {
			return entries[i].summary.TimestampMs > entries[j].summary.TimestampMs
		}
		if !entries[i].modTime.Equal(entries[j].modTime) {
			return entries[i].modTime.After(entries[j].modTime)
		}
		return entries[i].id < entries[j].id
	})
}

func sanitizeMatchID(matchId string) (string, error) {
	id := strings.TrimSpace(matchId)
	if id == "" || len(id) > 128 || id == "." || id == ".." {
		return "", ErrInvalidMatchID
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		valid := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-' || c == '.'
		if !valid {
			return "", fmt.Errorf("%w: %s", ErrInvalidMatchID, id)
		}
	}
	return id, nil
}
