package store

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultPersonalEnvModel = "deepseek-v4.1-flash-1214"
)

// Options customizes Store initialization (primarily for hermetic unit tests).
type Options struct {
	DisableEnvAutoLoad bool
	EnvFiles           []string
	LookupEnv          func(string) (string, bool)
}

// EnvCredential describes an effective credential discovered from process env or local .env files.
type EnvCredential struct {
	Config RawByokConfig
	Source string // "env" | "none"
}

// NormalizeModelAlias repairs known shorthand or spaced DeepSeek model ID typos.
func NormalizeModelAlias(provider, model string) string {
	m := strings.TrimSpace(model)
	compact := strings.ReplaceAll(strings.ToLower(m), " ", "")
	if compact == "deepseek-v4.1flash-1214" || compact == "deepseek-v4.1-flash-1214" {
		return defaultPersonalEnvModel
	}
	return m
}

// CredentialSource returns "config", "env", or "none" describing where the active credential originates.
func (s *Store) CredentialSource() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.credentialSourceLocked()
}

func (s *Store) credentialSourceLocked() string {
	p := NormalizeProvider(s.config.Provider)
	if strings.TrimSpace(s.config.APIKey) != "" || p == "ollama" {
		return "config"
	}
	if IsConfigReady(s.envConfig) {
		return "env"
	}
	return "none"
}

func (s *Store) effectiveConfigLocked() RawByokConfig {
	switch s.credentialSourceLocked() {
	case "config":
		return s.config
	case "env":
		return s.envConfig
	default:
		return s.config
	}
}

func defaultEnvFiles(storeDir string) []string {
	files := []string{}
	if custom := strings.TrimSpace(os.Getenv("RIFTSENSEI_ENV_FILE")); custom != "" {
		files = append(files, custom)
	}
	files = append(files,
		"personal-credentials.env",
		".env",
		filepath.Join(storeDir, "personal-credentials.env"),
		filepath.Join(storeDir, ".env"),
	)
	return files
}

func discoverEnvCredential(storeDir string, opts Options) EnvCredential {
	if opts.DisableEnvAutoLoad {
		return EnvCredential{Source: "none"}
	}
	lookup := opts.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	files := opts.EnvFiles
	if files == nil {
		files = defaultEnvFiles(storeDir)
	}

	merged := make(map[string]string)
	personalCredsSeen := false

	// Read files in reverse priority so earlier files override later files.
	for i := len(files) - 1; i >= 0; i-- {
		path := files[i]
		if strings.TrimSpace(path) == "" {
			continue
		}
		kv, ok := parseDotEnvFile(path)
		if !ok {
			continue
		}
		if strings.EqualFold(filepath.Base(path), "personal-credentials.env") {
			personalCredsSeen = true
		}
		for k, v := range kv {
			merged[k] = v
		}
	}

	// Process environment variables take precedence over files.
	envKeys := []string{
		"RIFTSENSEI_API_KEY", "DEEPSEEK_API_KEY", "OPENAI_API_KEY",
		"GEMINI_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY",
		"RIFTSENSEI_BASE_URL", "DEEPSEEK_BASE_URL", "OPENAI_BASE_URL",
		"GEMINI_BASE_URL", "ANTHROPIC_BASE_URL",
		"RIFTSENSEI_MODEL", "DEEPSEEK_MODEL", "OPENAI_MODEL",
		"GEMINI_MODEL", "ANTHROPIC_MODEL",
	}
	for _, k := range envKeys {
		if v, ok := lookup(k); ok && strings.TrimSpace(v) != "" {
			merged[k] = strings.TrimSpace(v)
		}
	}

	keyCandidates := []struct {
		envKey   string
		provider string
		urlKey   string
		modelKey string
	}{
		{"RIFTSENSEI_API_KEY", "", "RIFTSENSEI_BASE_URL", "RIFTSENSEI_MODEL"},
		{"DEEPSEEK_API_KEY", "deepseek", "DEEPSEEK_BASE_URL", "DEEPSEEK_MODEL"},
		{"OPENAI_API_KEY", "openai", "OPENAI_BASE_URL", "OPENAI_MODEL"},
		{"GEMINI_API_KEY", "gemini", "GEMINI_BASE_URL", "GEMINI_MODEL"},
		{"ANTHROPIC_AUTH_TOKEN", "anthropic", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"},
		{"ANTHROPIC_API_KEY", "anthropic", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"},
	}

	var apiKey, provider, baseURL, model string
	for _, c := range keyCandidates {
		if v := strings.TrimSpace(merged[c.envKey]); v != "" {
			apiKey = v
			provider = c.provider
			baseURL = strings.TrimSpace(merged[c.urlKey])
			model = strings.TrimSpace(merged[c.modelKey])
			break
		}
	}
	if apiKey == "" {
		return EnvCredential{Source: "none"}
	}

	if baseURL == "" {
		for _, k := range []string{"RIFTSENSEI_BASE_URL", "DEEPSEEK_BASE_URL", "OPENAI_BASE_URL", "ANTHROPIC_BASE_URL", "GEMINI_BASE_URL"} {
			if v := strings.TrimSpace(merged[k]); v != "" {
				baseURL = v
				break
			}
		}
	}
	if model == "" {
		for _, k := range []string{"RIFTSENSEI_MODEL", "DEEPSEEK_MODEL", "OPENAI_MODEL", "GEMINI_MODEL", "ANTHROPIC_MODEL"} {
			if v := strings.TrimSpace(merged[k]); v != "" {
				model = v
				break
			}
		}
	}

	// Normalize personal-credentials.env or custom ANTHROPIC_AUTH_TOKEN proxy gateways
	// to OpenAI-compatible DeepSeek V4.1 Flash without injecting any hardcoded host.
	isCustomAuthTokenProxy := provider == "anthropic" &&
		strings.TrimSpace(merged["ANTHROPIC_AUTH_TOKEN"]) != "" &&
		baseURL != "" &&
		!strings.Contains(strings.ToLower(baseURL), "anthropic.com")
	if personalCredsSeen || isCustomAuthTokenProxy {
		provider = "deepseek"
		baseURL = sanitizeOpenAIBaseURL(baseURL)
		if model == "" || strings.HasPrefix(strings.ToLower(model), "claude") {
			model = defaultPersonalEnvModel
		} else {
			model = NormalizeModelAlias(provider, model)
		}
	} else {
		if provider == "" {
			provider = "deepseek"
		}
		if d, ok := DefaultsForProvider(provider); ok {
			if baseURL == "" {
				baseURL = d.BaseURL
			}
			if model == "" {
				model = d.Model
			}
		}
		model = NormalizeModelAlias(provider, model)
	}

	cfg := RawByokConfig{
		Provider: provider,
		Model:    model,
		BaseURL:  baseURL,
		APIKey:   apiKey,
	}
	if !IsConfigReady(cfg) {
		return EnvCredential{Source: "none"}
	}
	return EnvCredential{
		Config: cfg,
		Source: "env",
	}
}

func sanitizeOpenAIBaseURL(raw string) string {
	b := strings.TrimRight(strings.TrimSpace(raw), "/")
	lower := strings.ToLower(b)
	for _, suffix := range []string{"/anthropic/v1/messages", "/anthropic", "/v1/messages", "/v1/chat/completions", "/chat/completions"} {
		if strings.HasSuffix(lower, suffix) {
			b = strings.TrimRight(b[:len(b)-len(suffix)], "/")
			lower = strings.ToLower(b)
		}
	}
	return b
}

func parseDotEnvFile(path string) (map[string]string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	out := make(map[string]string)
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if val == "" {
			continue
		}
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		} else if idx := strings.Index(val, " #"); idx != -1 {
			val = strings.TrimSpace(val[:idx])
		}
		if key != "" && val != "" {
			out[key] = val
		}
	}
	return out, true
}
