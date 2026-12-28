package director

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const replayAPIKey = "EnableReplayApi"

// ErrGameCfgNotFound indicates that no League of Legends game.cfg file could be located.
var ErrGameCfgNotFound = errors.New("未找到英雄联盟 Config/game.cfg")

var sandboxReplayCfgState = struct {
	mu      sync.RWMutex
	enabled bool
}{}

// DefaultGameCfgCandidates returns standard Windows and macOS locations for League's Config/game.cfg.
func DefaultGameCfgCandidates() []string {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		candidates = append(candidates,
			`C:\Riot Games\League of Legends\Config\game.cfg`,
			`C:\Program Files\Tencent Games\英雄联盟\Game\Config\game.cfg`,
			`D:\Program Files\Tencent Games\英雄联盟\Game\Config\game.cfg`,
			`C:\WeGameApps\英雄联盟\Game\Config\game.cfg`,
			`D:\WeGameApps\英雄联盟\Game\Config\game.cfg`,
			`E:\WeGameApps\英雄联盟\Game\Config\game.cfg`,
			`C:\Program Files (x86)\WeGameApps\英雄联盟\Game\Config\game.cfg`,
		)
	case "darwin":
		candidates = append(candidates,
			`/Applications/League of Legends.app/Contents/LoL/Config/game.cfg`,
		)
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates,
				filepath.Join(home, "Applications", "League of Legends.app", "Contents", "LoL", "Config", "game.cfg"),
			)
		}
	default:
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates,
				filepath.Join(home, "League of Legends", "Config", "game.cfg"),
			)
		}
	}
	return candidates
}

// DetectGameCfg searches standard Windows/macOS install paths for League's Config/game.cfg.
// Returns the first existing regular file path, or an empty string if none is found.
func DetectGameCfg() string {
	return DetectGameCfgWithCustom("", "")
}

// DetectGameCfgWithCustom checks user-supplied game.cfg or League install directories first
// before scanning standard Windows/macOS install paths.
func DetectGameCfgWithCustom(customCfgPath, customInstallDir string) string {
	var candidates []string
	if c := strings.TrimSpace(customCfgPath); c != "" {
		if strings.HasSuffix(strings.ToLower(c), "game.cfg") {
			candidates = append(candidates, c)
		} else {
			candidates = append(candidates,
				filepath.Join(c, "game.cfg"),
				filepath.Join(c, "Config", "game.cfg"),
				filepath.Join(c, "Game", "Config", "game.cfg"),
			)
		}
	}
	if inst := strings.TrimSpace(customInstallDir); inst != "" {
		candidates = append(candidates,
			filepath.Join(inst, "Config", "game.cfg"),
			filepath.Join(inst, "Game", "Config", "game.cfg"),
		)
	}
	candidates = append(candidates, DefaultGameCfgCandidates()...)
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// IsReplayApiEnabled reports whether [General] -> EnableReplayApi=1 is configured in cfgPath.
// If cfgPath is empty, it falls back to the in-memory sandbox toggle state.
func IsReplayApiEnabled(cfgPath string) (bool, error) {
	if strings.TrimSpace(cfgPath) == "" {
		return IsSandboxReplayApiEnabled(), nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return false, err
	}
	return parseReplayAPIEnabled(string(data)), nil
}

// EnableReplayApi idempotently sets EnableReplayApi=1 under the [General] section of cfgPath,
// creating a one-time .bak backup (refreshed before modification when content changes) and
// preserving original line endings and unrelated sections.
// If cfgPath is empty, it enables the safe in-memory sandbox toggle without touching disk.
func EnableReplayApi(cfgPath string) error {
	return SetReplayApi(cfgPath, true)
}

// DisableReplayApi idempotently sets EnableReplayApi=0 under the [General] section of cfgPath
// (creating a .bak backup before modifying), or disables the safe in-memory sandbox toggle when cfgPath is empty.
func DisableReplayApi(cfgPath string) error {
	return SetReplayApi(cfgPath, false)
}

// SetReplayApi idempotently sets EnableReplayApi=1 or EnableReplayApi=0 under [General] in cfgPath.
func SetReplayApi(cfgPath string, enabled bool) error {
	if strings.TrimSpace(cfgPath) == "" {
		SetSandboxReplayApiEnabled(enabled)
		return nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	orig := string(data)
	updated, changed := setReplayAPIValue(orig, enabled)
	if !changed {
		return nil
	}

	bakPath := cfgPath + ".bak"
	info, statErr := os.Stat(cfgPath)
	perm := os.FileMode(0o644)
	if statErr == nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(bakPath, data, perm); err != nil {
		return fmt.Errorf("backup game.cfg: %w", err)
	}

	if err := writeFileAtomic(cfgPath, []byte(updated), perm); err != nil {
		return fmt.Errorf("write game.cfg: %w", err)
	}
	return nil
}

// IsSandboxReplayApiEnabled returns the in-memory sandbox toggle state used when no game.cfg exists.
func IsSandboxReplayApiEnabled() bool {
	sandboxReplayCfgState.mu.RLock()
	defer sandboxReplayCfgState.mu.RUnlock()
	return sandboxReplayCfgState.enabled
}

// SetSandboxReplayApiEnabled updates the in-memory sandbox toggle state safely without touching disk.
func SetSandboxReplayApiEnabled(enabled bool) {
	sandboxReplayCfgState.mu.Lock()
	sandboxReplayCfgState.enabled = enabled
	sandboxReplayCfgState.mu.Unlock()
}

// EnableReplayApiOrSandbox updates cfgPath when present (or auto-detected), otherwise toggles
// the safe in-memory sandbox flag. Returns the path updated (or empty string in sandbox mode)
// and whether the sandbox toggle was used.
func EnableReplayApiOrSandbox(cfgPath string) (resolvedPath string, usedSandbox bool, err error) {
	return SetReplayApiOrSandbox(cfgPath, true)
}

// SetReplayApiOrSandbox sets EnableReplayApi=1 or 0 on cfgPath when present (or auto-detected),
// otherwise updates the safe in-memory sandbox flag.
func SetReplayApiOrSandbox(cfgPath string, enabled bool) (resolvedPath string, usedSandbox bool, err error) {
	path := strings.TrimSpace(cfgPath)
	if path == "" {
		path = DetectGameCfg()
	}
	if path == "" {
		SetSandboxReplayApiEnabled(enabled)
		return "", true, nil
	}
	if err := SetReplayApi(path, enabled); err != nil {
		return path, false, err
	}
	return path, false, nil
}

func parseReplayAPIEnabled(content string) bool {
	lines := strings.Split(content, "\n")
	inGeneral := false
	for _, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section := strings.TrimSpace(line[1 : len(line)-1])
			inGeneral = strings.EqualFold(section, "General")
			continue
		}
		if !inGeneral {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if strings.EqualFold(key, replayAPIKey) {
			val := strings.TrimSpace(line[idx+1:])
			return val == "1"
		}
	}
	return false
}

func setReplayAPIEnabled(content string) (string, bool) {
	return setReplayAPIValue(content, true)
}

func setReplayAPIValue(content string, enabled bool) (string, bool) {
	targetVal := "0"
	if enabled {
		targetVal = "1"
	}
	targetLine := replayAPIKey + "=" + targetVal
	eol := detectLineEnding(content)
	hasTrailingNewline := strings.HasSuffix(content, "\n")
	trimmed := content
	if hasTrailingNewline {
		trimmed = content[:len(content)-1]
	}

	var lines []string
	if trimmed == "" {
		lines = nil
	} else {
		lines = strings.Split(trimmed, "\n")
	}

	// Track raw line text (without trailing '\r') and its original line ending.
	type lineEntry struct {
		text string
		cr   bool
	}
	entries := make([]lineEntry, len(lines))
	for i, l := range lines {
		if strings.HasSuffix(l, "\r") {
			entries[i] = lineEntry{text: l[:len(l)-1], cr: true}
		} else {
			entries[i] = lineEntry{text: l, cr: false}
		}
	}

	inGeneral := false
	generalStart := -1
	generalEnd := len(entries)
	keyIdx := -1
	alreadyEnabled := false

	for i, e := range entries {
		t := strings.TrimSpace(e.text)
		if t == "" || strings.HasPrefix(t, ";") || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section := strings.TrimSpace(t[1 : len(t)-1])
			if inGeneral {
				generalEnd = i
				inGeneral = false
			}
			if strings.EqualFold(section, "General") {
				inGeneral = true
				generalStart = i
				generalEnd = len(entries)
			}
			continue
		}
		if !inGeneral {
			continue
		}
		eq := strings.IndexByte(t, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(t[:eq])
		if strings.EqualFold(key, replayAPIKey) {
			val := strings.TrimSpace(t[eq+1:])
			keyIdx = i
			if val == targetVal {
				alreadyEnabled = true
			}
		}
	}

	defaultCR := eol == "\r\n"

	switch {
	case keyIdx >= 0:
		if alreadyEnabled {
			return content, false
		}
		entries[keyIdx].text = targetLine
	case generalStart >= 0:
		// Insert EnableReplayApi=<val> right before trailing blank lines at the end of [General].
		insertAt := generalEnd
		for insertAt > generalStart+1 && strings.TrimSpace(entries[insertAt-1].text) == "" {
			insertAt--
		}
		entry := lineEntry{text: targetLine, cr: defaultCR}
		entries = append(entries, lineEntry{})
		copy(entries[insertAt+1:], entries[insertAt:])
		entries[insertAt] = entry
	default:
		if len(entries) > 0 && strings.TrimSpace(entries[len(entries)-1].text) != "" {
			entries = append(entries, lineEntry{text: "", cr: defaultCR})
		}
		entries = append(entries,
			lineEntry{text: "[General]", cr: defaultCR},
			lineEntry{text: targetLine, cr: defaultCR},
		)
	}

	var b strings.Builder
	for i, e := range entries {
		b.WriteString(e.text)
		if i < len(entries)-1 {
			if e.cr {
				b.WriteString("\r\n")
			} else {
				b.WriteByte('\n')
			}
		} else if hasTrailingNewline || len(content) == 0 {
			if e.cr {
				b.WriteString("\r\n")
			} else {
				b.WriteByte('\n')
			}
		}
	}

	out := b.String()
	return out, out != content
}

func detectLineEnding(content string) string {
	if strings.Contains(content, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gamecfg-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// On Windows, rename fails if target exists; remove then rename fallback.
		_ = os.Remove(path)
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			return err
		}
	}
	cleanup = false
	return nil
}
