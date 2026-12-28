package sandbox

import (
	"encoding/json"
)

// DumpSandboxJSON serializes all deterministic sandbox matches as compact JSON
// for static demo builds (e.g. GitHub Pages demoMatches.json).
func DumpSandboxJSON() ([]byte, error) {
	return json.Marshal(LoadSandboxMatches())
}
