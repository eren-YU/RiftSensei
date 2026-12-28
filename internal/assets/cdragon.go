package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"riftsensei/internal/gamedata"
)

const (
	defaultDDragonVersion = "15.24.1"
	defaultVersionsURL    = "https://ddragon.leagueoflegends.com/api/versions.json"
	defaultFetchTimeout   = 3500 * time.Millisecond
	defaultMapTimeout     = 4500 * time.Millisecond
	defaultVersionTTL     = 6 * time.Hour
	defaultNegativeTTL    = 2 * time.Minute
	maxAssetBytes         = 8 << 20 // 8 MiB safety cap (supports high-res map textures)
)

var safeKeyRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)
var digitsOnlyRe = regexp.MustCompile(`[^0-9]`)

type championMeta struct {
	canonicalKey string
	id           int
	glyph        string
	accentHex    string
}

var championRegistry = map[string]championMeta{
	"aatrox":       {canonicalKey: "Aatrox", id: 266, glyph: "亚", accentHex: "#991B1B"},
	"ahri":         {canonicalKey: "Ahri", id: 103, glyph: "狐", accentHex: "#3B82F6"},
	"azir":         {canonicalKey: "Azir", id: 268, glyph: "沙", accentHex: "#D97706"},
	"braum":        {canonicalKey: "Braum", id: 201, glyph: "布", accentHex: "#2563EB"},
	"caitlyn":      {canonicalKey: "Caitlyn", id: 51, glyph: "女", accentHex: "#475569"},
	"chogath":      {canonicalKey: "Chogath", id: 31, glyph: "科", accentHex: "#7C3AED"},
	"ezreal":       {canonicalKey: "Ezreal", id: 81, glyph: "伊", accentHex: "#D97706"},
	"gnar":         {canonicalKey: "Gnar", id: 150, glyph: "纳", accentHex: "#EA580C"},
	"graves":       {canonicalKey: "Graves", id: 104, glyph: "男", accentHex: "#B45309"},
	"jarvaniv":     {canonicalKey: "JarvanIV", id: 59, glyph: "皇", accentHex: "#CA8A04"},
	"jax":          {canonicalKey: "Jax", id: 24, glyph: "贾", accentHex: "#4F46E5"},
	"jinx":         {canonicalKey: "Jinx", id: 222, glyph: "金", accentHex: "#2563EB"},
	"kaisa":        {canonicalKey: "Kaisa", id: 145, glyph: "卡", accentHex: "#6D28D9"},
	"khazix":       {canonicalKey: "Khazix", id: 121, glyph: "螳", accentHex: "#7E22CE"},
	"ksante":       {canonicalKey: "KSante", id: 897, glyph: "奎", accentHex: "#9A3412"},
	"leesin":       {canonicalKey: "LeeSin", id: 64, glyph: "盲", accentHex: "#B91C1C"},
	"leona":        {canonicalKey: "Leona", id: 89, glyph: "曙", accentHex: "#CA8A04"},
	"lillia":       {canonicalKey: "Lillia", id: 876, glyph: "莉", accentHex: "#10B981"},
	"lulu":         {canonicalKey: "Lulu", id: 117, glyph: "璐", accentHex: "#9333EA"},
	"nautilus":     {canonicalKey: "Nautilus", id: 111, glyph: "泰", accentHex: "#0284C7"},
	"nocturne":     {canonicalKey: "Nocturne", id: 56, glyph: "梦", accentHex: "#4338CA"},
	"orianna":      {canonicalKey: "Orianna", id: 61, glyph: "发", accentHex: "#0891B2"},
	"renekton":     {canonicalKey: "Renekton", id: 58, glyph: "鳄", accentHex: "#059669"},
	"shyvana":      {canonicalKey: "Shyvana", id: 102, glyph: "龙", accentHex: "#DC2626"},
	"syndra":       {canonicalKey: "Syndra", id: 134, glyph: "辛", accentHex: "#6D28D9"},
	"thresh":       {canonicalKey: "Thresh", id: 412, glyph: "锤", accentHex: "#10B981"},
	"varus":        {canonicalKey: "Varus", id: 110, glyph: "韦", accentHex: "#BE123C"},
	"vi":           {canonicalKey: "Vi", id: 254, glyph: "蔚", accentHex: "#E11D48"},
	"viktor":       {canonicalKey: "Viktor", id: 112, glyph: "维", accentHex: "#0284C7"},
	"xinzhao":      {canonicalKey: "XinZhao", id: 5, glyph: "赵", accentHex: "#1D4ED8"},
	"drmundo":      {canonicalKey: "DrMundo", id: 36, glyph: "蒙", accentHex: "#6D28D9"},
	"fiddlesticks": {canonicalKey: "Fiddlesticks", id: 9, glyph: "稻", accentHex: "#991B1B"},
	"leblanc":      {canonicalKey: "Leblanc", id: 7, glyph: "妖", accentHex: "#9333EA"},
	"masteryi":     {canonicalKey: "MasterYi", id: 11, glyph: "易", accentHex: "#059669"},
	"missfortune":  {canonicalKey: "MissFortune", id: 21, glyph: "运", accentHex: "#DC2626"},
	"monkeyking":   {canonicalKey: "MonkeyKing", id: 62, glyph: "猴", accentHex: "#D97706"},
	"wukong":       {canonicalKey: "MonkeyKing", id: 62, glyph: "猴", accentHex: "#D97706"},
	"reksai":       {canonicalKey: "RekSai", id: 421, glyph: "雷", accentHex: "#4F46E5"},
	"belveth":      {canonicalKey: "Belveth", id: 200, glyph: "卑", accentHex: "#7C3AED"},
	"velkoz":       {canonicalKey: "Velkoz", id: 161, glyph: "维", accentHex: "#7E22CE"},
	"tahmkench":    {canonicalKey: "TahmKench", id: 223, glyph: "塔", accentHex: "#0F766E"},
	"twistedfate":  {canonicalKey: "TwistedFate", id: 4, glyph: "卡", accentHex: "#1D4ED8"},
	"aurelionsol":  {canonicalKey: "AurelionSol", id: 136, glyph: "星", accentHex: "#2563EB"},
	"nunu":         {canonicalKey: "Nunu", id: 20, glyph: "努", accentHex: "#0284C7"},
	"nunuwillump":  {canonicalKey: "Nunu", id: 20, glyph: "努", accentHex: "#0284C7"},
}

type cachedEntry struct {
	data        []byte
	contentType string
}

// Cache resolves champion and item icons via local disk cache, memory fallback,
// upstream CommunityDragon/DataDragon fetches, and deterministic SVG fallbacks.
type Cache struct {
	mu               sync.RWMutex
	cacheDir         string
	diskWritable     bool
	client           *http.Client
	cdragonBase      string
	ddragonBase      string
	ddragonVersion   string
	versionsURL      string
	versionFetchedAt time.Time
	versionFailUntil time.Time
	versionTTL       time.Duration
	negativeTTL      time.Duration
	mem              map[string]cachedEntry
	neg              map[string]time.Time
}

// Option customizes a Cache instance.
type Option func(*Cache)

// WithBaseURLs overrides upstream CommunityDragon and DataDragon base URLs (useful for testing).
// When overriding base URLs without WithDDragonVersionsURL, external version polling is disabled.
func WithBaseURLs(cdragonBase, ddragonBase string) Option {
	return func(c *Cache) {
		c.cdragonBase = strings.TrimRight(cdragonBase, "/")
		c.ddragonBase = strings.TrimRight(ddragonBase, "/")
		if c.versionsURL == defaultVersionsURL {
			c.versionsURL = ""
		}
	}
}

// WithDDragonVersionsURL overrides the DataDragon /api/versions.json endpoint (useful for testing).
func WithDDragonVersionsURL(versionsURL string) Option {
	return func(c *Cache) {
		c.versionsURL = strings.TrimSpace(versionsURL)
	}
}

// WithNegativeTTL overrides how long failed upstream lookups stay cached in memory.
func WithNegativeTTL(ttl time.Duration) Option {
	return func(c *Cache) {
		c.negativeTTL = ttl
	}
}

// NewCache creates an icon and map-texture cache rooted at cacheDir. If cacheDir is empty or unwritable,
// caching transparently falls back to memory.
func NewCache(cacheDir string, client *http.Client, opts ...Option) *Cache {
	if client == nil {
		client = &http.Client{Timeout: defaultFetchTimeout}
	}
	c := &Cache{
		cacheDir:       cacheDir,
		diskWritable:   false,
		client:         client,
		cdragonBase:    "https://raw.communitydragon.org/latest",
		ddragonBase:    "https://ddragon.leagueoflegends.com/cdn",
		ddragonVersion: defaultDDragonVersion,
		versionsURL:    defaultVersionsURL,
		versionTTL:     defaultVersionTTL,
		negativeTTL:    defaultNegativeTTL,
		mem:            make(map[string]cachedEntry),
		neg:            make(map[string]time.Time),
	}
	for _, opt := range opts {
		opt(c)
	}
	if cacheDir != "" {
		if err := ensureWritableDir(filepath.Join(cacheDir, "champions")); err == nil {
			if err := ensureWritableDir(filepath.Join(cacheDir, "items")); err == nil {
				if err := ensureWritableDir(filepath.Join(cacheDir, "maps")); err == nil {
					c.diskWritable = true
				}
			}
		}
	}
	return c
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

func defaultCacheDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".riftsensei", "assets-cache")
}

var (
	defaultOnce  sync.Once
	defaultCache *Cache
)

func getDefaultCache() *Cache {
	defaultOnce.Do(func() {
		defaultCache = NewCache(defaultCacheDir(), &http.Client{Timeout: defaultFetchTimeout})
	})
	return defaultCache
}

// ServeChampionIcon writes a cached or fetched champion icon PNG/image,
// always falling back to a 200 OK minimalist SVG avatar when offline or unavailable.
func ServeChampionIcon(w http.ResponseWriter, r *http.Request, key string) {
	getDefaultCache().ServeChampionIcon(w, r, key)
}

// ServeItemIcon writes a cached or fetched item icon PNG/image,
// always falling back to a 200 OK minimalist SVG glyph when offline or unavailable.
func ServeItemIcon(w http.ResponseWriter, r *http.Request, itemId string) {
	getDefaultCache().ServeItemIcon(w, r, itemId)
}

// ServeRiftMapTexture writes a cached or fetched official CommunityDragon 2D Summoner's Rift
// minimap texture, always falling back to a 200 OK obsidian architectural SVG when offline.
func ServeRiftMapTexture(w http.ResponseWriter, r *http.Request) {
	getDefaultCache().ServeRiftMapTexture(w, r)
}

// DefaultCacheStats returns the file count and total bytes stored on disk by the default icon cache.
func DefaultCacheStats() (files int, totalBytes int64) {
	return getDefaultCache().Stats()
}

// ClearDefaultCache clears both in-memory and on-disk cached icons/textures in the default icon cache.
func ClearDefaultCache() error {
	return getDefaultCache().Clear()
}

// Stats returns the file count and total disk bytes occupied under cacheDir.
func (c *Cache) Stats() (files int, totalBytes int64) {
	if c == nil || c.cacheDir == "" {
		return 0, 0
	}
	_ = filepath.WalkDir(c.cacheDir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		files++
		if info, iErr := d.Info(); iErr == nil {
			totalBytes += info.Size()
		}
		return nil
	})
	return files, totalBytes
}

// Clear removes all cached entries from memory and disk under cacheDir.
func (c *Cache) Clear() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	c.mem = make(map[string]cachedEntry)
	c.neg = make(map[string]time.Time)
	dir := c.cacheDir
	c.mu.Unlock()

	if dir == "" {
		return nil
	}
	for _, sub := range []string{"champions", "items", "maps"} {
		target := filepath.Join(dir, sub)
		entries, err := os.ReadDir(target)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				_ = os.Remove(filepath.Join(target, e.Name()))
			}
		}
	}
	return nil
}

// NormalizeChampionKey converts variant Riot champion keys (e.g. "KhaZix.png", "ChoGath")
// into their canonical DataDragon key (e.g. "Khazix", "Chogath") using the full 170+ gamedata catalog.
func NormalizeChampionKey(raw string) string {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimSuffix(cleaned, ".png")
	cleaned = strings.TrimSuffix(cleaned, ".webp")
	cleaned = strings.TrimSuffix(cleaned, ".jpg")
	cleaned = safeKeyRe.ReplaceAllString(cleaned, "")
	if cleaned == "" {
		return "Unknown"
	}
	if meta, ok := gamedata.LookupChampionByKey(cleaned); ok && meta.Key != "" {
		return meta.Key
	}
	if meta, ok := championRegistry[strings.ToLower(cleaned)]; ok {
		return meta.canonicalKey
	}
	return cleaned
}

// ServeChampionIcon handles a champion icon request using this cache instance.
func (c *Cache) ServeChampionIcon(w http.ResponseWriter, r *http.Request, key string) {
	norm := NormalizeChampionKey(key)
	cacheKey := "champions/" + norm

	if entry, ok := c.getCached(cacheKey); ok {
		writeAsset(w, entry.data, entry.contentType, "public, max-age=86400")
		return
	}

	if !c.isNegCached(cacheKey) {
		urls := c.championURLs(r.Context(), norm)
		if data, ct, ok := c.fetchFirst(r.Context(), urls, defaultFetchTimeout); ok {
			entry := cachedEntry{data: data, contentType: ct}
			c.storeCached(cacheKey, entry)
			writeAsset(w, data, ct, "public, max-age=86400")
			return
		}
		c.markNegCached(cacheKey)
	}

	svg := buildChampionSVG(norm)
	writeAsset(w, svg, "image/svg+xml; charset=utf-8", "public, max-age=300")
}

// ServeItemIcon handles an item icon request using this cache instance.
func (c *Cache) ServeItemIcon(w http.ResponseWriter, r *http.Request, itemId string) {
	id := strings.TrimSpace(itemId)
	id = strings.TrimSuffix(id, ".png")
	id = digitsOnlyRe.ReplaceAllString(id, "")
	if id == "" {
		svg := buildItemSVG("0")
		writeAsset(w, svg, "image/svg+xml; charset=utf-8", "public, max-age=300")
		return
	}

	cacheKey := "items/" + id
	if entry, ok := c.getCached(cacheKey); ok {
		writeAsset(w, entry.data, entry.contentType, "public, max-age=86400")
		return
	}

	if !c.isNegCached(cacheKey) {
		ver := c.resolveDDragonVersion(r.Context())
		urls := []string{
			fmt.Sprintf("%s/%s/img/item/%s.png", c.ddragonBase, ver, id),
		}
		if ver != defaultDDragonVersion {
			urls = append(urls, fmt.Sprintf("%s/%s/img/item/%s.png", c.ddragonBase, defaultDDragonVersion, id))
		}
		if data, ct, ok := c.fetchFirst(r.Context(), urls, defaultFetchTimeout); ok {
			entry := cachedEntry{data: data, contentType: ct}
			c.storeCached(cacheKey, entry)
			writeAsset(w, data, ct, "public, max-age=86400")
			return
		}
		c.markNegCached(cacheKey)
	}

	svg := buildItemSVG(id)
	writeAsset(w, svg, "image/svg+xml; charset=utf-8", "public, max-age=300")
}

// ServeRiftMapTexture serves the cached/upstream CommunityDragon Summoner's Rift 2D minimap
// texture, always falling back to a 200 OK obsidian architectural SVG when offline.
func (c *Cache) ServeRiftMapTexture(w http.ResponseWriter, r *http.Request) {
	const cacheKey = "maps/rift-minimap"
	if entry, ok := c.getCached(cacheKey); ok {
		writeAsset(w, entry.data, entry.contentType, "public, max-age=86400")
		return
	}

	if !c.isNegCached(cacheKey) {
		urls := []string{
			fmt.Sprintf("%s/game/levels/map11/info/2dlevelminimap.png", c.cdragonBase),
		}
		if data, ct, ok := c.fetchFirst(r.Context(), urls, defaultMapTimeout); ok {
			entry := cachedEntry{data: data, contentType: ct}
			c.storeCached(cacheKey, entry)
			writeAsset(w, data, ct, "public, max-age=86400")
			return
		}
		c.markNegCached(cacheKey)
	}

	writeAsset(w, buildRiftMapSVG(), "image/svg+xml; charset=utf-8", "public, max-age=300")
}

func (c *Cache) resolveDDragonVersion(parent context.Context) string {
	c.mu.RLock()
	ver := c.ddragonVersion
	fetchedAt := c.versionFetchedAt
	failUntil := c.versionFailUntil
	versionsURL := c.versionsURL
	ttl := c.versionTTL
	c.mu.RUnlock()

	if versionsURL == "" {
		return ver
	}
	now := time.Now()
	if !fetchedAt.IsZero() && now.Sub(fetchedAt) < ttl {
		return ver
	}
	if !failUntil.IsZero() && now.Before(failUntil) {
		return ver
	}

	ctx, cancel := context.WithTimeout(parent, 1800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, versionsURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "RiftSensei/1.0")
		resp, doErr := c.client.Do(req)
		if doErr == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				var versions []string
				if json.Unmarshal(body, &versions) == nil && len(versions) > 0 {
					latest := strings.TrimSpace(versions[0])
					if latest != "" && safeKeyRe.ReplaceAllString(strings.ReplaceAll(latest, ".", ""), "") == strings.ReplaceAll(latest, ".", "") {
						c.mu.Lock()
						c.ddragonVersion = latest
						c.versionFetchedAt = now
						c.versionFailUntil = time.Time{}
						c.mu.Unlock()
						return latest
					}
				}
			}
		}
	}

	c.mu.Lock()
	c.versionFailUntil = now.Add(c.negativeTTL)
	c.mu.Unlock()
	return ver
}

func (c *Cache) championURLs(ctx context.Context, normKey string) []string {
	var urls []string
	if gd, ok := gamedata.LookupChampionByKey(normKey); ok && gd.ID > 0 {
		urls = append(urls, fmt.Sprintf("%s/plugins/rcp-be-lol-game-data/global/default/v1/champion-icons/%d.png", c.cdragonBase, gd.ID))
	} else if meta, ok := championRegistry[strings.ToLower(normKey)]; ok && meta.id > 0 {
		urls = append(urls, fmt.Sprintf("%s/plugins/rcp-be-lol-game-data/global/default/v1/champion-icons/%d.png", c.cdragonBase, meta.id))
	}
	ver := c.resolveDDragonVersion(ctx)
	urls = append(urls, fmt.Sprintf("%s/%s/img/champion/%s.png", c.ddragonBase, ver, normKey))
	if ver != defaultDDragonVersion {
		urls = append(urls, fmt.Sprintf("%s/%s/img/champion/%s.png", c.ddragonBase, defaultDDragonVersion, normKey))
	}
	return urls
}

func (c *Cache) getCached(cacheKey string) (cachedEntry, bool) {
	c.mu.RLock()
	entry, ok := c.mem[cacheKey]
	c.mu.RUnlock()
	if ok && len(entry.data) > 0 {
		return entry, true
	}

	if !c.diskWritable {
		return cachedEntry{}, false
	}

	diskPath := c.diskPath(cacheKey)
	data, err := os.ReadFile(diskPath)
	if err != nil || len(data) == 0 {
		return cachedEntry{}, false
	}
	ct := detectImageContentType(data, "")
	if ct == "" {
		return cachedEntry{}, false
	}
	entry = cachedEntry{data: data, contentType: ct}
	c.mu.Lock()
	c.mem[cacheKey] = entry
	c.mu.Unlock()
	return entry, true
}

func (c *Cache) storeCached(cacheKey string, entry cachedEntry) {
	c.mu.Lock()
	c.mem[cacheKey] = entry
	delete(c.neg, cacheKey)
	c.mu.Unlock()

	if !c.diskWritable {
		return
	}

	diskPath := c.diskPath(cacheKey)
	dir := filepath.Dir(diskPath)
	tmp, err := os.CreateTemp(dir, ".asset-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(entry.data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, diskPath); err != nil {
		_ = os.Remove(tmpName)
	}
}

func (c *Cache) diskPath(cacheKey string) string {
	return filepath.Join(c.cacheDir, filepath.FromSlash(cacheKey)+".img")
}

func (c *Cache) isNegCached(cacheKey string) bool {
	c.mu.RLock()
	until, ok := c.neg[cacheKey]
	c.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(until) {
		c.mu.Lock()
		delete(c.neg, cacheKey)
		c.mu.Unlock()
		return false
	}
	return true
}

func (c *Cache) markNegCached(cacheKey string) {
	if c.negativeTTL <= 0 {
		return
	}
	c.mu.Lock()
	c.neg[cacheKey] = time.Now().Add(c.negativeTTL)
	c.mu.Unlock()
}

func (c *Cache) fetchFirst(parent context.Context, urls []string, timeout time.Duration) ([]byte, string, bool) {
	if timeout <= 0 {
		timeout = defaultFetchTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "RiftSensei/1.0")
		resp, err := c.client.Do(req)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAssetBytes+1))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(data) == 0 || len(data) > maxAssetBytes {
			continue
		}
		ct := detectImageContentType(data, resp.Header.Get("Content-Type"))
		if ct == "" {
			continue
		}
		return data, ct, true
	}
	return nil, "", false
}

func detectImageContentType(data []byte, header string) string {
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png"
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	h := strings.ToLower(strings.TrimSpace(header))
	if strings.HasPrefix(h, "image/png") || strings.HasPrefix(h, "image/jpeg") || strings.HasPrefix(h, "image/webp") || strings.HasPrefix(h, "image/svg+xml") {
		return header
	}
	return ""
}

func writeAsset(w http.ResponseWriter, data []byte, contentType, cacheControl string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func buildChampionSVG(normKey string) []byte {
	accent := "#52525B"
	label := fallbackInitial(normKey)
	if meta, ok := championRegistry[strings.ToLower(normKey)]; ok {
		accent = meta.accentHex
		label = meta.glyph
	} else if gd, ok := gamedata.LookupChampionByKey(normKey); ok {
		if r, size := utf8.DecodeRuneInString(gd.NameCn); size > 0 && r != utf8.RuneError {
			label = string(r)
		}
		palette := []string{"#3B82F6", "#6366F1", "#10B981", "#D97706", "#0891B2", "#7C3AED", "#B91C1C"}
		accent = palette[gd.ID%len(palette)]
	}
	escapedLabel := html.EscapeString(label)
	gradID := "g_" + html.EscapeString(strings.ToLower(normKey))
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64" role="img" aria-label="%s">
  <defs>
    <radialGradient id="%s" cx="50%%" cy="30%%" r="75%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="0.34"/>
      <stop offset="68%%" stop-color="#141418" stop-opacity="1"/>
      <stop offset="100%%" stop-color="#0B0B0F" stop-opacity="1"/>
    </radialGradient>
  </defs>
  <rect x="0.5" y="0.5" width="63" height="63" rx="14" fill="url(#%s)" stroke="rgba(255,255,255,0.12)" stroke-width="1"/>
  <path d="M12 48 L32 10 L52 48 Z" fill="none" stroke="%s" stroke-opacity="0.22" stroke-width="1"/>
  <text x="32" y="39" text-anchor="middle" fill="#FAFAFA" font-family="-apple-system,BlinkMacSystemFont,'PingFang SC','Microsoft YaHei',sans-serif" font-size="24" font-weight="600" letter-spacing="-0.02em">%s</text>
</svg>`, html.EscapeString(normKey), gradID, accent, gradID, accent, escapedLabel)
	return []byte(svg)
}

func fallbackInitial(normKey string) string {
	r, size := utf8.DecodeRuneInString(normKey)
	if size == 0 || r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}

func buildRiftMapSVG() []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 1000" width="1000" height="1000" role="img" aria-label="Summoners Rift">
  <defs>
    <pattern id="rs_grid" width="50" height="50" patternUnits="userSpaceOnUse">
      <path d="M50 0H0V50" fill="none" stroke="rgba(255,255,255,0.03)" stroke-width="1"/>
    </pattern>
  </defs>
  <rect width="1000" height="1000" fill="#0B0B0F"/>
  <rect width="1000" height="1000" fill="url(#rs_grid)"/>
  <!-- Diagonal river corridor -->
  <path d="M120 120 Q500 500 880 880" fill="none" stroke="rgba(59,130,246,0.08)" stroke-width="110" stroke-linecap="round"/>
  <!-- Outer lane corridors -->
  <path d="M72 928 L72 72 L928 72" fill="none" stroke="rgba(255,255,255,0.045)" stroke-width="70" stroke-linejoin="round" stroke-linecap="round"/>
  <path d="M72 928 L928 928 L928 72" fill="none" stroke="rgba(255,255,255,0.045)" stroke-width="70" stroke-linejoin="round" stroke-linecap="round"/>
  <path d="M72 928 L928 72" fill="none" stroke="rgba(255,255,255,0.045)" stroke-width="64" stroke-linecap="round"/>
  <!-- Base terraces -->
  <circle cx="72" cy="928" r="145" fill="rgba(59,130,246,0.05)" stroke="rgba(59,130,246,0.16)" stroke-width="1.5"/>
  <circle cx="928" cy="72" r="145" fill="rgba(239,68,68,0.05)" stroke="rgba(239,68,68,0.16)" stroke-width="1.5"/>
  <!-- Baron & Dragon pit rings (y flipped for SVG top-down) -->
  <circle cx="330" cy="310" r="46" fill="#0E1016" stroke="rgba(212,212,216,0.16)" stroke-width="1.5"/>
  <circle cx="658" cy="706" r="46" fill="#0E1016" stroke="rgba(212,212,216,0.16)" stroke-width="1.5"/>
</svg>`)
}

func buildItemSVG(itemID string) []byte {
	glyph, stroke := classifyItemGlyph(itemID)
	escapedID := html.EscapeString(itemID)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32" role="img" aria-label="item-%s">
  <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="6" fill="#141418" stroke="rgba(255,255,255,0.10)" stroke-width="1"/>
  %s
</svg>`, escapedID, fmt.Sprintf(glyph, stroke))
	return []byte(svg)
}

func classifyItemGlyph(itemID string) (string, string) {
	switch itemID {
	// Boots
	case "1001", "3006", "3009", "3020", "3047", "3111", "3117", "3158", "3010":
		return `<path d="M11 8v8l-3 5h16v-3l-5-3V8h-8z" fill="none" stroke="%s" stroke-width="1.6" stroke-linejoin="round"/>`, "#A1A1AA"
	// Tank / Defense / Shield
	case "1028", "1029", "1033", "3067", "3068", "6660", "2502", "6662", "6664", "3084", "3742", "4401", "3110", "3075", "3065", "3083", "3143", "6665", "2501", "3190", "3109", "3050", "1054", "3053":
		return `<path d="M16 7l8 3.2v5.8c0 4.9-3.4 8-8 9.2-4.6-1.2-8-4.3-8-9.2v-5.8L16 7z" fill="none" stroke="%s" stroke-width="1.6" stroke-linejoin="round"/>`, "#60A5FA"
	// AP / Magic
	case "1052", "1058", "3108", "3145", "3802", "3157", "3089", "3135", "4645", "6655", "6653", "3116", "3115", "3152", "3118", "2503", "3040", "3003", "6657", "3137", "4629", "4646", "3100", "1056":
		return `<circle cx="16" cy="16" r="6.5" fill="none" stroke="%s" stroke-width="1.6"/><circle cx="16" cy="16" r="2.2" fill="%s"/>`, "#A78BFA"
	// AD / Weapons / Bruiser
	case "1036", "1037", "1038", "1042", "3044", "3057", "3133", "3134", "3078", "3071", "6610", "6692", "3156", "3074", "3748", "6333", "6694", "3036", "6676", "3031", "3094", "3085", "3046", "3153", "6672", "3124", "3072", "3004", "3042", "3508", "3032", "6696", "6698", "3142", "6697", "3179", "3181", "3073", "3026", "1055":
		return `<path d="M9 23L22 10M18 9h5v5M11 17l4 4" fill="none" stroke="%s" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>`, "#F59E0B"
	// Support / Jungle / Consumables / Wards
	case "1101", "1102", "1103", "2003", "2055", "3340", "3363", "3364", "3107", "3504", "6617", "3222", "3865", "3869", "3871", "3877":
		return `<path d="M16 8l6 8-6 8-6-8 6-8z" fill="none" stroke="%s" stroke-width="1.6" stroke-linejoin="round"/>`, "#34D399"
	default:
		return `<rect x="11" y="11" width="10" height="10" rx="2" fill="none" stroke="%s" stroke-width="1.6"/>`, "#71717A"
	}
}
