package contracts

type EngineStatus struct {
	Mode               string `json:"mode"`
	LcuConnected       bool   `json:"lcuConnected"`
	SgpServerId        string `json:"sgpServerId"`
	SummonerName       string `json:"summonerName"`
	ReplayApiReady     bool   `json:"replayApiReady"`
	ReplayCfgEnabled   bool   `json:"replayCfgEnabled"`
	ByokConfigured     bool   `json:"byokConfigured"`
	ActiveProvider     string `json:"activeProvider"`
	ActiveModel        string `json:"activeModel"`
	LcuWatcherActive   bool   `json:"lcuWatcherActive,omitempty"`
	ArchivedMatchCount int    `json:"archivedMatchCount,omitempty"`
	DirectorFollow     bool   `json:"directorFollow,omitempty"`
	CredentialSource   string `json:"credentialSource,omitempty"` // "config" | "env" | "none"
	AppSignature       string `json:"appSignature,omitempty"`     // "riftsensei"
	RealMatchCount     int    `json:"realMatchCount,omitempty"`
	ShowingSandbox     bool   `json:"showingSandbox,omitempty"`
	HydratingCount     int    `json:"hydratingCount,omitempty"`
	AppVersion         string `json:"appVersion,omitempty"`
}

type MatchSummary struct {
	MatchId             string `json:"matchId"`
	GameId              int64  `json:"gameId"`
	QueueName           string `json:"queueName"`
	GameVersion         string `json:"gameVersion"`
	TimestampMs         int64  `json:"timestampMs"`
	DurationSec         int    `json:"durationSec"`
	Win                 bool   `json:"win"`
	Side                string `json:"side"`
	FocalParticipantId  int    `json:"focalParticipantId"`
	FocalChampionKey    string `json:"focalChampionKey"`
	FocalChampionCn     string `json:"focalChampionCn"`
	OpponentChampionKey string `json:"opponentChampionKey"`
	OpponentChampionCn  string `json:"opponentChampionCn"`
	Kills               int    `json:"kills"`
	Deaths              int    `json:"deaths"`
	Assists             int    `json:"assists"`
	GoldDiff14          int    `json:"goldDiff14"`
	PivotCount          int    `json:"pivotCount"`
	Source              string `json:"source,omitempty"`           // "sandbox" | "live" | "rofl" | "import"
	RoflMetadataOnly    bool   `json:"roflMetadataOnly,omitempty"` // true when .rofl stats loaded without 10s spatial timeline
	RoflPath            string `json:"roflPath,omitempty"`
}

type ItemEvent struct {
	TimestampSec int    `json:"timestampSec"`
	ItemId       int    `json:"itemId"`
	ItemNameCn   string `json:"itemNameCn"`
	Cost         int    `json:"cost"`
}

type ParticipantInfo struct {
	ParticipantId int         `json:"participantId"`
	Side          string      `json:"side"`
	Role          string      `json:"role"`
	SummonerName  string      `json:"summonerName"`
	ChampionKey   string      `json:"championKey"`
	ChampionCn    string      `json:"championCn"`
	ChampionId    int         `json:"championId"`
	IsFocal       bool        `json:"isFocal"`
	FinalKills       int         `json:"finalKills"`
	FinalDeaths      int         `json:"finalDeaths"`
	FinalAssists     int         `json:"finalAssists"`
	ItemEvents       []ItemEvent `json:"itemEvents"`
	Spell1Id         int         `json:"spell1Id,omitempty"`
	Spell2Id         int         `json:"spell2Id,omitempty"`
	Spell1NameCn     string      `json:"spell1NameCn,omitempty"`
	Spell2NameCn     string      `json:"spell2NameCn,omitempty"`
	KeystoneId       int         `json:"keystoneId,omitempty"`
	KeystoneNameCn   string      `json:"keystoneNameCn,omitempty"`
	TrinketItemId    int         `json:"trinketItemId,omitempty"`
	TrinketNameCn    string      `json:"trinketNameCn,omitempty"`
	DamageDealt      int         `json:"damageDealt,omitempty"`
	DamageSharePct   float64     `json:"damageSharePct,omitempty"`
	DamagePerGoldPct float64     `json:"damagePerGoldPct,omitempty"`
	DamageTaken      int         `json:"damageTaken,omitempty"`
	VisionScore      int         `json:"visionScore,omitempty"`
	FinalGold        int         `json:"finalGold,omitempty"`
}

type ParticipantSample struct {
	ParticipantId int     `json:"participantId"`
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
	Level         int     `json:"level"`
	TotalGold     int     `json:"totalGold"`
	UnspentGold   int     `json:"unspentGold"`
	Cs            int     `json:"cs"`
	HpPct         float64 `json:"hpPct"`
	Alive         bool    `json:"alive"`
}

type TimelineSample struct {
	TimestampSec int                 `json:"timestampSec"`
	BlueGold     int                 `json:"blueGold"`
	RedGold      int                 `json:"redGold"`
	WpPct        float64             `json:"wpPct"`
	BlueTowers   int                 `json:"blueTowers"`
	RedTowers    int                 `json:"redTowers"`
	BlueDragons  int                 `json:"blueDragons"`
	RedDragons   int                 `json:"redDragons"`
	BlueGrubs    int                 `json:"blueGrubs"`
	RedGrubs     int                 `json:"redGrubs"`
	BaronSide    string              `json:"baronSide"`
	Participants []ParticipantSample `json:"participants"`
}

type MatchEvent struct {
	Id           string  `json:"id"`
	TimestampSec int     `json:"timestampSec"`
	Type         string  `json:"type"`
	Side         string  `json:"side"`
	ActorId      int     `json:"actorId"`
	TargetId     int     `json:"targetId,omitempty"`
	Assisters    []int   `json:"assisters,omitempty"`
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	LabelCn      string  `json:"labelCn"`
	WardType     string  `json:"wardType,omitempty"` // "YELLOW_TRINKET" | "CONTROL_WARD" | "SIGHT_WARD" | "BLUE_TRINKET"
	ExpiresAtSec int     `json:"expiresAtSec,omitempty"`
	VisionRadius float64 `json:"visionRadius,omitempty"`
}

type TacticalVector struct {
	FromX   float64 `json:"fromX"`
	FromY   float64 `json:"fromY"`
	ToX     float64 `json:"toX"`
	ToY     float64 `json:"toY"`
	Kind    string  `json:"kind"` // "actual" | "optimal"
	LabelCn string  `json:"labelCn"`
}

type CounterfactualPoint struct {
	TimestampSec int     `json:"timestampSec"`
	WpPct        float64 `json:"wpPct"`
}

type CounterfactualBranch struct {
	TitleCn        string                `json:"titleCn"`
	SummaryCn      string                `json:"summaryCn"`
	ActualWpAfter  float64               `json:"actualWpAfter"`
	OptimalWpAfter float64               `json:"optimalWpAfter"`
	RecoveredWp    float64               `json:"recoveredWp"`
	GoldSwing60s   int                   `json:"goldSwing60s"`
	Samples        []CounterfactualPoint `json:"samples"`
}

type PivotPoint struct {
	Rank               int                   `json:"rank"`
	TimestampSec       int                   `json:"timestampSec"`
	DeltaWp            float64               `json:"deltaWp"`
	HeadlineCn         string                `json:"headlineCn"`
	DetailCn           string                `json:"detailCn"`
	FocusParticipantId int                   `json:"focusParticipantId"`
	CameraX            float64               `json:"cameraX"`
	CameraY            float64               `json:"cameraY"`
	PreRollSec         int                   `json:"preRollSec"`
	RecommendedSpeed   float64               `json:"recommendedSpeed"`
	Vectors            []TacticalVector      `json:"vectors"`
	Counterfactual     *CounterfactualBranch `json:"counterfactual,omitempty"`
}

type RuleAuditMark struct {
	RuleId       string           `json:"ruleId"`
	RuleTitle    string           `json:"ruleTitle"`
	Passed       bool             `json:"passed"`
	TimestampSec int              `json:"timestampSec"`
	VerdictCn    string           `json:"verdictCn"`
	ReasoningCn  string           `json:"reasoningCn,omitempty"`
	Vectors      []TacticalVector `json:"vectors,omitempty"`
}

type MatchDetail struct {
	Summary      MatchSummary      `json:"summary"`
	Participants []ParticipantInfo `json:"participants"`
	Samples      []TimelineSample  `json:"samples"`
	Events       []MatchEvent      `json:"events"`
	Pivots       []PivotPoint      `json:"pivots"`
	AuditMarks   []RuleAuditMark   `json:"auditMarks"`
}

type DirectorCommand struct {
	MatchId            string  `json:"matchId"`
	GameId             int64   `json:"gameId"`
	TimestampSec       float64 `json:"timestampSec"`
	PreRollSec         float64 `json:"preRollSec"`
	Speed              float64 `json:"speed"`
	CameraX            float64 `json:"cameraX,omitempty"`
	CameraY            float64 `json:"cameraY,omitempty"`
	FocusParticipantId int     `json:"focusParticipantId,omitempty"`
}

type DirectorResponse struct {
	Ok          bool    `json:"ok"`
	Mode        string  `json:"mode"`
	SeekedToSec float64 `json:"seekedToSec"`
	Speed       float64 `json:"speed"`
	CameraX     float64 `json:"cameraX"`
	CameraY     float64 `json:"cameraY"`
	MessageCn   string  `json:"messageCn"`
}

type TacticalRule struct {
	Id               string `json:"id"`
	Title            string `json:"title"`
	Content          string `json:"content"`
	Scope            string `json:"scope"`
	Enabled          bool   `json:"enabled"`
	CreatedAt        string `json:"createdAt"`
	RecentPassCount  int    `json:"recentPassCount,omitempty"`
	RecentTotalCount int    `json:"recentTotalCount,omitempty"`
	RecentOutcomes   []bool `json:"recentOutcomes,omitempty"`
}

type ByokConfig struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	BaseUrl      string `json:"baseUrl"`
	ApiKeyMasked string `json:"apiKeyMasked"`
	HasApiKey    bool   `json:"hasApiKey"`
}

type ByokConfigInput struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseUrl  string `json:"baseUrl"`
	ApiKey   string `json:"apiKey"`
}

type ByokTestResponse struct {
	Ok        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Model     string `json:"model"`
	Error     string `json:"error,omitempty"`
}

type ClientAction struct {
	Type         string           `json:"type"`
	TimestampSec float64          `json:"timestampSec,omitempty"`
	Speed        float64          `json:"speed,omitempty"`
	Vectors      []TacticalVector `json:"vectors,omitempty"`
	CaptionCn    string           `json:"captionCn,omitempty"`
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	MatchId    string        `json:"matchId"`
	CurrentSec float64       `json:"currentSec"`
	Messages   []ChatMessage `json:"messages"`
}

type ChatTurnResponse struct {
	ReplyMarkdown     string            `json:"replyMarkdown"`
	ToolCallsExecuted []string          `json:"toolCallsExecuted"`
	ClientActions     []ClientAction    `json:"clientActions"`
	DirectorResult    *DirectorResponse `json:"directorResult,omitempty"`
}

type DistillRequest struct {
	RawText string `json:"rawText"`
	Scope   string `json:"scope"`
}

type FrameAnalysisRequest struct {
	MatchId      string  `json:"matchId"`
	TimestampSec float64 `json:"timestampSec"`
	PivotRank    int     `json:"pivotRank,omitempty"`
}

type FrameAnalysisResponse struct {
	TimestampSec float64          `json:"timestampSec"`
	HeadlineCn   string           `json:"headlineCn"`
	AnalysisCn   string           `json:"analysisCn"`
	ReasoningCn  string           `json:"reasoningCn"`
	Vectors      []TacticalVector `json:"vectors"`
	Model        string           `json:"model"`
	LatencyMs    int64            `json:"latencyMs"`
}

type ChatStreamEvent struct {
	Type              string            `json:"type"` // "thinking" | "tool_call" | "tool_result" | "client_action" | "delta" | "done" | "error"
	Text              string            `json:"text,omitempty"`
	ToolName          string            `json:"toolName,omitempty"`
	ClientAction      *ClientAction     `json:"clientAction,omitempty"`
	ReplyMarkdown     string            `json:"replyMarkdown,omitempty"`
	ToolCallsExecuted []string          `json:"toolCallsExecuted,omitempty"`
	DirectorResult    *DirectorResponse `json:"directorResult,omitempty"`
}

type LiveServerEvent struct {
	Type        string         `json:"type"` // "status" | "match_added" | "matches_synced" | "director_progress" | "director_playhead" | "audit_done"
	Status      *EngineStatus  `json:"status,omitempty"`
	Match       *MatchSummary  `json:"match,omitempty"`
	Matches     []MatchSummary `json:"matches,omitempty"`
	MessageCn   string         `json:"messageCn,omitempty"`
	ProgressPct int            `json:"progressPct,omitempty"`
	PlayheadSec float64        `json:"playheadSec,omitempty"`
	Playing     bool           `json:"playing,omitempty"`
	Speed       float64        `json:"speed,omitempty"`
}

type AppPreferences struct {
	// 1. Stage & Director
	DefaultTerrainMode string  `json:"defaultTerrainMode"` // "terrain" | "wireframe"
	DefaultPreRollSec  int     `json:"defaultPreRollSec"`  // 3 | 5 | 8
	DefaultReplaySpeed float64 `json:"defaultReplaySpeed"` // 0.25 | 0.5 | 1.0
	UnspentGoldAlert   int     `json:"unspentGoldAlert"`   // 1000 | 1200 | 1500
	AutoFocusNewMatch  bool    `json:"autoFocusNewMatch"`
	ShowSandboxMatches bool    `json:"showSandboxMatches"`

	// 2. League Client & Replays
	LeagueInstallDir string `json:"leagueInstallDir"`
	GameCfgPath      string `json:"gameCfgPath"`
	ReplayFolderDir  string `json:"replayFolderDir"`
	HistorySyncLimit int    `json:"historySyncLimit"` // 10 | 20 | 50

	// 3. AI & Automation
	AutoPostGameAudit bool   `json:"autoPostGameAudit"`
	MainRole          string `json:"mainRole"`  // "" | "TOP" | "JUNGLE" | "MIDDLE" | "BOTTOM" | "UTILITY"
	CoachNote         string `json:"coachNote"` // <= 200 runes

	// 4. Storage
	MaxArchivedMatches int `json:"maxArchivedMatches"` // 50 | 200 | 500

	// 5. Desktop & Startup
	OpenBrowserOnLaunch bool `json:"openBrowserOnLaunch"`
	LaunchAtLogin       bool `json:"launchAtLogin"`
}

type StorageStats struct {
	DataDir                string   `json:"dataDir"`
	ArchivedMatchCount     int      `json:"archivedMatchCount"`
	MaxArchivedMatches     int      `json:"maxArchivedMatches"`
	ArchivedMatchesBytes   int64    `json:"archivedMatchesBytes"`
	AssetsCacheBytes       int64    `json:"assetsCacheBytes"`
	AssetsCacheFiles       int      `json:"assetsCacheFiles"`
	AuditMatchCount        int      `json:"auditMatchCount"`
	RulesCount             int      `json:"rulesCount"`
	DetectedGameCfgPath    string   `json:"detectedGameCfgPath,omitempty"`
	DetectedReplayDirs     []string `json:"detectedReplayDirs,omitempty"`
	ListenAddr             string   `json:"listenAddr,omitempty"`
	AppVersion             string   `json:"appVersion,omitempty"`
	OsArch                 string   `json:"osArch,omitempty"`
	LaunchAtLoginSupported bool     `json:"launchAtLoginSupported"`
	LaunchAtLoginEnabled   bool     `json:"launchAtLoginEnabled"`
}

type StorageClearRequest struct {
	Target string `json:"target"` // "assets_cache" | "audits" | "archived_matches"
}

type StorageClearResponse struct {
	Ok        bool         `json:"ok"`
	MessageCn string       `json:"messageCn"`
	Stats     StorageStats `json:"stats"`
}

type RulesImportRequest struct {
	Rules   []TacticalRule `json:"rules"`
	Replace bool           `json:"replace"`
}

type SyncMatchesResponse struct {
	Ok               bool           `json:"ok"`
	SyncedCount      int            `json:"syncedCount"`
	RoflScannedCount int            `json:"roflScannedCount"`
	TotalMatches     int            `json:"totalMatches"`
	MessageCn        string         `json:"messageCn"`
	Matches          []MatchSummary `json:"matches"`
}

type EvolutionDeathPoint struct {
	MatchId            string  `json:"matchId"`
	TimestampMs        int64   `json:"timestampMs"`
	TimestampSec       int     `json:"timestampSec"`
	Side               string  `json:"side"`
	Role               string  `json:"role"`
	ChampionKey        string  `json:"championKey"`
	ChampionCn         string  `json:"championCn"`
	OpponentChampionCn string  `json:"opponentChampionCn"`
	KillerChampionCn   string  `json:"killerChampionCn,omitempty"`
	X                  float64 `json:"x"`
	Y                  float64 `json:"y"`
	UnspentGold        int     `json:"unspentGold"`
	Win                bool    `json:"win"`
}

type EvolutionMatchTrend struct {
	MatchId        string `json:"matchId"`
	TimestampMs    int64  `json:"timestampMs"`
	ChampionKey    string `json:"championKey"`
	ChampionCn     string `json:"championCn"`
	OpponentCn     string `json:"opponentCn"`
	Side           string `json:"side"`
	Role           string `json:"role"`
	Win            bool   `json:"win"`
	Kills          int    `json:"kills"`
	Deaths         int    `json:"deaths"`
	Assists        int    `json:"assists"`
	GoldDiff14     int    `json:"goldDiff14"`
	DurationSec    int    `json:"durationSec"`
	HighGoldDeaths int    `json:"highGoldDeaths"`
	Audited        bool   `json:"audited"`
	AuditPassCount int    `json:"auditPassCount"`
	AuditFailCount int    `json:"auditFailCount"`
}

type EvolutionViolationRef struct {
	MatchId      string `json:"matchId"`
	ChampionCn   string `json:"championCn"`
	TimestampSec int    `json:"timestampSec"`
	VerdictCn    string `json:"verdictCn"`
}

type EvolutionRuleStat struct {
	RuleId           string                  `json:"ruleId"`
	Title            string                  `json:"title"`
	Scope            string                  `json:"scope"`
	Enabled          bool                    `json:"enabled"`
	EvaluatedCount   int                     `json:"evaluatedCount"`
	PassCount        int                     `json:"passCount"`
	FailCount        int                     `json:"failCount"`
	ViolationRatePct int                     `json:"violationRatePct"`
	RecentOutcomes   []bool                  `json:"recentOutcomes"`
	RecentViolations []EvolutionViolationRef `json:"recentViolations"`
}

type DeliberatePracticeBrief struct {
	HeadlineCn string `json:"headlineCn"`
	ActionCn   string `json:"actionCn"`
	EvidenceCn string `json:"evidenceCn"`
	FocusScope string `json:"focusScope"`
	Severity   string `json:"severity"` // "high" | "medium" | "calm"
}

type SummonerRankedEntry struct {
	QueueType    string `json:"queueType"`
	QueueLabelCn string `json:"queueLabelCn"`
	Tier         string `json:"tier"`
	TierCn       string `json:"tierCn"`
	Division     string `json:"division,omitempty"`
	LeaguePoints int    `json:"leaguePoints"`
	Wins         int    `json:"wins"`
	Losses       int    `json:"losses"`
	WinRatePct   int    `json:"winRatePct"`
}

type SummonerScoutResponse struct {
	Puuid         string                `json:"puuid"`
	SummonerName  string                `json:"summonerName"`
	SummonerLevel int                   `json:"summonerLevel"`
	ProfileIconId int                   `json:"profileIconId"`
	SgpServerId   string                `json:"sgpServerId"`
	Ranked        []SummonerRankedEntry `json:"ranked"`
	Matches       []MatchSummary        `json:"matches"`
}

type EvolutionSummary struct {
	SourceMode            string                   `json:"sourceMode"` // "live" | "sandbox"
	TotalMatches          int                      `json:"totalMatches"`
	HydratedMatches       int                      `json:"hydratedMatches"`
	PendingHydrationCount int                      `json:"pendingHydrationCount"`
	UnauditedMatchIds     []string                 `json:"unauditedMatchIds"`
	UnspentGoldThreshold  int                      `json:"unspentGoldThreshold"`
	Deaths                []EvolutionDeathPoint    `json:"deaths"`
	Trends                []EvolutionMatchTrend    `json:"trends"`
	RuleStats             []EvolutionRuleStat      `json:"ruleStats"`
	PracticeBrief         *DeliberatePracticeBrief `json:"practiceBrief,omitempty"`
}
