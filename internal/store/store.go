package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"riftsensei/internal/contracts"
)

const (
	configFileName = "config.json"
	rulesFileName  = "rules.json"
	auditsFileName = "audits.json"
)

var (
	// ErrInvalidProvider indicates an unsupported BYOK provider name.
	ErrInvalidProvider = errors.New("不支持的 BYOK 模型提供商")
	// ErrRuleNotFound indicates the requested rule ID does not exist.
	ErrRuleNotFound = errors.New("未找到对应信条")
	// ErrInvalidRule indicates missing required rule content.
	ErrInvalidRule = errors.New("信条标题或内容不能为空")

	idSeq uint64
)

// ProviderDefaults holds the default base URL and model ID for a supported BYOK provider.
type ProviderDefaults struct {
	BaseURL     string
	Model       string
	RequiresKey bool
}

var providerDefaults = map[string]ProviderDefaults{
	"gemini": {
		BaseURL:     "https://generativelanguage.googleapis.com",
		Model:       "gemini-helium",
		RequiresKey: true,
	},
	"anthropic": {
		BaseURL:     "https://api.anthropic.com",
		Model:       "claude-sonnet-4-20250514",
		RequiresKey: true,
	},
	"openai": {
		BaseURL:     "https://api.openai.com",
		Model:       "gpt-4o",
		RequiresKey: true,
	},
	"deepseek": {
		BaseURL:     "https://api.deepseek.com",
		Model:       "deepseek-chat",
		RequiresKey: true,
	},
	"ollama": {
		BaseURL:     "http://127.0.0.1:11434",
		Model:       "qwen2.5:14b",
		RequiresKey: false,
	},
}

// DefaultsForProvider returns default baseUrl, model, and key requirement for a provider.
func DefaultsForProvider(provider string) (ProviderDefaults, bool) {
	p := NormalizeProvider(provider)
	d, ok := providerDefaults[p]
	return d, ok
}

// NormalizeProvider trims and lowercases a provider identifier.
func NormalizeProvider(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "claude" {
		return "anthropic"
	}
	return p
}

// RawByokConfig stores the unmasked BYOK configuration persisted in config.json.
// Never serialize this directly in HTTP API responses; use contracts.ByokConfig instead.
type RawByokConfig struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl"`
	APIKey   string `json:"apiKey"`
}

// Store is a thread-safe persistent JSON store under ~/.riftsensei/ (or a custom directory).
type Store struct {
	mu        sync.RWMutex
	dir       string
	config    RawByokConfig
	envConfig RawByokConfig
	prefs     contracts.AppPreferences
	rules     []contracts.TacticalRule
	audits    map[string][]contracts.RuleAuditMark
}

// DefaultDir returns ~/.riftsensei.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".riftsensei"), nil
}

// New opens or initializes the persistent JSON store in dir (defaults to ~/.riftsensei).
func New(dir string) (*Store, error) {
	return NewWithOptions(dir, Options{})
}

// NewWithOptions opens or initializes the persistent JSON store with optional env loading overrides.
func NewWithOptions(dir string, opts Options) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		d, err := DefaultDir()
		if err != nil {
			return nil, err
		}
		dir = d
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}

	s := &Store{
		dir:    dir,
		audits: make(map[string][]contracts.RuleAuditMark),
	}

	if err := s.loadOrInitConfig(); err != nil {
		return nil, err
	}
	if envCred := discoverEnvCredential(dir, opts); envCred.Source == "env" {
		s.envConfig = envCred.Config
	}
	if err := s.loadOrInitRules(); err != nil {
		return nil, err
	}
	if err := s.loadOrInitAudits(); err != nil {
		return nil, err
	}
	if err := s.loadOrInitPreferences(); err != nil {
		return nil, err
	}
	return s, nil
}

// Dir returns the directory backing this store.
func (s *Store) Dir() string {
	return s.dir
}

// MaskAPIKey returns a redacted display version of an API key (e.g. sk-...abcd).
func MaskAPIKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return ""
	}
	if len(k) <= 4 {
		return "****"
	}
	if len(k) <= 8 {
		return "****" + k[len(k)-2:]
	}
	last4 := k[len(k)-4:]
	if strings.HasPrefix(k, "sk-") {
		return "sk-..." + last4
	}
	return "***..." + last4
}

// IsConfigReady reports whether the BYOK config can send requests (Ollama requires no key).
func IsConfigReady(cfg RawByokConfig) bool {
	p := NormalizeProvider(cfg.Provider)
	d, ok := providerDefaults[p]
	if !ok {
		return false
	}
	if !d.RequiresKey {
		return true
	}
	return strings.TrimSpace(cfg.APIKey) != ""
}

// MaskedConfig converts a RawByokConfig to its API-safe contracts.ByokConfig representation.
func MaskedConfig(cfg RawByokConfig) contracts.ByokConfig {
	key := strings.TrimSpace(cfg.APIKey)
	return contracts.ByokConfig{
		Provider:     cfg.Provider,
		Model:        cfg.Model,
		BaseUrl:      cfg.BaseURL,
		ApiKeyMasked: MaskAPIKey(key),
		HasApiKey:    key != "",
	}
}

// GetConfig returns the masked BYOK configuration safe for HTTP API responses.
func (s *Store) GetConfig() contracts.ByokConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return MaskedConfig(s.effectiveConfigLocked())
}

// GetRawConfig returns the unmasked effective BYOK configuration for internal backend gateway calls only.
func (s *Store) GetRawConfig() RawByokConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effectiveConfigLocked()
}

// SaveConfig validates and atomically persists BYOK configuration to config.json (0600).
// Leaving apiKey blank preserves the existing key only when keeping the same provider.
func (s *Store) SaveConfig(input contracts.ByokConfigInput) (contracts.ByokConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	provider := NormalizeProvider(input.Provider)
	if provider == "" {
		provider = s.config.Provider
	}
	defaults, ok := providerDefaults[provider]
	if !ok {
		return contracts.ByokConfig{}, fmt.Errorf("%w: %s", ErrInvalidProvider, input.Provider)
	}

	model := NormalizeModelAlias(provider, input.Model)
	if model == "" {
		model = defaults.Model
	}
	baseURL := strings.TrimSpace(input.BaseUrl)
	if baseURL == "" {
		baseURL = defaults.BaseURL
	}

	rawKey := strings.TrimSpace(input.ApiKey)
	var finalKey string
	switch {
	case rawKey == "__CLEAR__":
		finalKey = ""
	case rawKey != "":
		// Ignore accidental roundtrip of the masked placeholder.
		if provider == s.config.Provider && rawKey == MaskAPIKey(s.config.APIKey) {
			finalKey = s.config.APIKey
		} else {
			finalKey = rawKey
		}
	case provider == s.config.Provider:
		finalKey = s.config.APIKey
	default:
		finalKey = ""
	}

	next := RawByokConfig{
		Provider: provider,
		Model:    model,
		BaseURL:  baseURL,
		APIKey:   finalKey,
	}

	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return contracts.ByokConfig{}, fmt.Errorf("marshal config: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, configFileName), append(data, '\n'), 0o600); err != nil {
		return contracts.ByokConfig{}, fmt.Errorf("write config.json: %w", err)
	}
	s.config = next
	return MaskedConfig(s.effectiveConfigLocked()), nil
}

// ListRules returns a copy of all saved tactical rules enriched with recent audit compliance stats.
func (s *Store) ListRules() []contracts.TacticalRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.decorateRulesWithComplianceLocked(s.rules)
}

// ListEnabledRules returns a copy of all enabled tactical rules enriched with recent audit compliance stats.
func (s *Store) ListEnabledRules() []contracts.TacticalRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	enabled := make([]contracts.TacticalRule, 0, len(s.rules))
	for _, r := range s.rules {
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	return s.decorateRulesWithComplianceLocked(enabled)
}

func (s *Store) decorateRulesWithComplianceLocked(src []contracts.TacticalRule) []contracts.TacticalRule {
	out := make([]contracts.TacticalRule, len(src))
	copy(out, src)
	if len(s.audits) == 0 || len(out) == 0 {
		return out
	}
	matchIDs := make([]string, 0, len(s.audits))
	for id := range s.audits {
		matchIDs = append(matchIDs, id)
	}
	sort.Strings(matchIDs)

	for i := range out {
		ruleID := out[i].Id
		outcomes := make([]bool, 0, 10)
		for _, mid := range matchIDs {
			for _, m := range s.audits[mid] {
				if m.RuleId == ruleID {
					outcomes = append(outcomes, m.Passed)
					break
				}
			}
		}
		if len(outcomes) > 10 {
			outcomes = outcomes[len(outcomes)-10:]
		}
		if len(outcomes) > 0 {
			passCount := 0
			for _, ok := range outcomes {
				if ok {
					passCount++
				}
			}
			out[i].RecentOutcomes = outcomes
			out[i].RecentPassCount = passCount
			out[i].RecentTotalCount = len(outcomes)
		}
	}
	return out
}

// SaveRule creates or updates a tactical rule and atomically persists rules.json.
func (s *Store) SaveRule(rule contracts.TacticalRule) (contracts.TacticalRule, error) {
	title := strings.TrimSpace(rule.Title)
	content := strings.TrimSpace(rule.Content)
	if title == "" && content == "" {
		return contracts.TacticalRule{}, ErrInvalidRule
	}
	if title == "" {
		title = truncateRunes(content, 16)
	}
	if content == "" {
		content = title
	}
	scope := strings.TrimSpace(rule.Scope)
	if scope == "" {
		scope = "全局"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id := strings.TrimSpace(rule.Id)
	createdAt := strings.TrimSpace(rule.CreatedAt)
	if createdAt == "" {
		createdAt = time.Now().UTC().Format(time.RFC3339)
	}

	updated := false
	nextRules := make([]contracts.TacticalRule, len(s.rules))
	copy(nextRules, s.rules)

	if id != "" {
		for i := range nextRules {
			if nextRules[i].Id == id {
				if rule.CreatedAt == "" && nextRules[i].CreatedAt != "" {
					createdAt = nextRules[i].CreatedAt
				}
				rule = contracts.TacticalRule{
					Id:        id,
					Title:     title,
					Content:   content,
					Scope:     scope,
					Enabled:   rule.Enabled,
					CreatedAt: createdAt,
				}
				nextRules[i] = rule
				updated = true
				break
			}
		}
	}
	if !updated {
		if id == "" {
			seq := atomic.AddUint64(&idSeq, 1)
			id = "rule-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.FormatUint(seq, 36)
		}
		rule = contracts.TacticalRule{
			Id:        id,
			Title:     title,
			Content:   content,
			Scope:     scope,
			Enabled:   rule.Enabled,
			CreatedAt: createdAt,
		}
		nextRules = append(nextRules, rule)
	}

	if err := s.persistRulesLocked(nextRules); err != nil {
		return contracts.TacticalRule{}, err
	}
	s.rules = nextRules
	return rule, nil
}

// DeleteRule removes a rule by ID and atomically persists rules.json.
func (s *Store) DeleteRule(id string) error {
	target := strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i := range s.rules {
		if s.rules[i].Id == target {
			idx = i
			break
		}
	}
	if idx == -1 {
		return ErrRuleNotFound
	}
	nextRules := make([]contracts.TacticalRule, 0, len(s.rules)-1)
	nextRules = append(nextRules, s.rules[:idx]...)
	nextRules = append(nextRules, s.rules[idx+1:]...)

	if err := s.persistRulesLocked(nextRules); err != nil {
		return err
	}
	s.rules = nextRules
	return nil
}

// GetAuditMarks returns a deep copy of saved semantic audit marks for matchId.
func (s *Store) GetAuditMarks(matchId string) []contracts.RuleAuditMark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.audits[matchId]
	if len(src) == 0 {
		return []contracts.RuleAuditMark{}
	}
	return cloneAuditMarks(src)
}

// SaveAuditMarks stores semantic audit marks for matchId and atomically persists audits.json.
func (s *Store) SaveAuditMarks(matchId string, marks []contracts.RuleAuditMark) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := make(map[string][]contracts.RuleAuditMark, len(s.audits)+1)
	for k, v := range s.audits {
		next[k] = cloneAuditMarks(v)
	}
	next[matchId] = cloneAuditMarks(marks)

	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal audits: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, auditsFileName), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write audits.json: %w", err)
	}
	s.audits = next
	return nil
}

// AllAudits returns a deep copy of all persisted audit marks keyed by matchId.
func (s *Store) AllAudits() map[string][]contracts.RuleAuditMark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string][]contracts.RuleAuditMark, len(s.audits))
	for k, v := range s.audits {
		out[k] = cloneAuditMarks(v)
	}
	return out
}

func (s *Store) loadOrInitConfig() error {
	path := filepath.Join(s.dir, configFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read config.json: %w", err)
		}
		def := providerDefaults["gemini"]
		s.config = RawByokConfig{
			Provider: "gemini",
			Model:    def.Model,
			BaseURL:  def.BaseURL,
			APIKey:   "",
		}
		b, mErr := json.MarshalIndent(s.config, "", "  ")
		if mErr != nil {
			return fmt.Errorf("marshal default config: %w", mErr)
		}
		return writeFileAtomic(path, append(b, '\n'), 0o600)
	}

	var cfg RawByokConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse config.json: %w", err)
	}
	p := NormalizeProvider(cfg.Provider)
	def, ok := providerDefaults[p]
	if !ok {
		p = "gemini"
		def = providerDefaults[p]
	}
	cfg.Provider = p
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = def.Model
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = def.BaseURL
	}
	s.config = cfg
	_ = os.Chmod(path, 0o600)
	return nil
}

func (s *Store) loadOrInitRules() error {
	path := filepath.Join(s.dir, rulesFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read rules.json: %w", err)
		}
		seeded := defaultSeedRules()
		if pErr := s.persistRulesLocked(seeded); pErr != nil {
			return pErr
		}
		s.rules = seeded
		return nil
	}

	var rules []contracts.TacticalRule
	if err := json.Unmarshal(data, &rules); err != nil {
		return fmt.Errorf("parse rules.json: %w", err)
	}
	if rules == nil {
		rules = []contracts.TacticalRule{}
	}
	s.rules = rules
	return nil
}

func (s *Store) loadOrInitAudits() error {
	path := filepath.Join(s.dir, auditsFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read audits.json: %w", err)
		}
		s.audits = make(map[string][]contracts.RuleAuditMark)
		b, mErr := json.MarshalIndent(s.audits, "", "  ")
		if mErr != nil {
			return fmt.Errorf("marshal default audits: %w", mErr)
		}
		return writeFileAtomic(path, append(b, '\n'), 0o644)
	}

	var audits map[string][]contracts.RuleAuditMark
	if err := json.Unmarshal(data, &audits); err != nil {
		return fmt.Errorf("parse audits.json: %w", err)
	}
	if audits == nil {
		audits = make(map[string][]contracts.RuleAuditMark)
	}
	s.audits = audits
	return nil
}

func (s *Store) persistRulesLocked(rules []contracts.TacticalRule) error {
	data, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal rules: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, rulesFileName), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write rules.json: %w", err)
	}
	return nil
}

func defaultSeedRules() []contracts.TacticalRule {
	ts := time.Now().UTC().Format(time.RFC3339)
	return []contracts.TacticalRule{
		{
			Id:        "rule-grub-recall",
			Title:     "巢虫前强制回城",
			Content:   "巢虫前 45 秒必回城花光金币",
			Scope:     "打野",
			Enabled:   true,
			CreatedAt: ts,
		},
		{
			Id:        "rule-no-prio-crab",
			Title:     "无线权不接河蟹",
			Content:   "无线权禁止强接河蟹与入侵",
			Scope:     "全局",
			Enabled:   true,
			CreatedAt: ts,
		},
		{
			Id:        "rule-cross-map-trade",
			Title:     "跨图止损换资源",
			Content:   "敌方动上必须下半区止损换资源",
			Scope:     "打野",
			Enabled:   true,
			CreatedAt: ts,
		},
		{
			Id:        "rule-break-shield-r",
			Title:     "先破盾再交关键 R",
			Content:   "面对法盾技能先破盾再交关键 R",
			Scope:     "全局",
			Enabled:   true,
			CreatedAt: ts,
		},
		{
			Id:        "rule-soul-discipline",
			Title:     "优势局拒追残血",
			Content:   "大优势局控听牌龙拒绝单人追残血",
			Scope:     "全局",
			Enabled:   true,
			CreatedAt: ts,
		},
		{
			Id:        "rule-chogath-build",
			Title:     "科加斯防装优先",
			Content:   "26.23 科加斯削层后优先补双抗与移速",
			Scope:     "科加斯",
			Enabled:   true,
			CreatedAt: ts,
		},
	}
}

func cloneAuditMarks(src []contracts.RuleAuditMark) []contracts.RuleAuditMark {
	if len(src) == 0 {
		return []contracts.RuleAuditMark{}
	}
	out := make([]contracts.RuleAuditMark, len(src))
	for i, m := range src {
		out[i] = m
		if len(m.Vectors) > 0 {
			vecs := make([]contracts.TacticalVector, len(m.Vectors))
			copy(vecs, m.Vectors)
			out[i].Vectors = vecs
		}
	}
	return out
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
