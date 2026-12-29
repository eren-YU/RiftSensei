export interface EngineStatus {
  mode: string;
  lcuConnected: boolean;
  sgpServerId: string;
  summonerName: string;
  replayApiReady: boolean;
  replayCfgEnabled: boolean;
  byokConfigured: boolean;
  activeProvider: string;
  activeModel: string;
  lcuWatcherActive?: boolean;
  archivedMatchCount?: number;
  directorFollow?: boolean;
  credentialSource?: string; // 'config' | 'env' | 'none'
  appSignature?: string; // 'riftsensei'
  realMatchCount?: number;
  showingSandbox?: boolean;
  hydratingCount?: number;
  appVersion?: string;
}

export interface MatchSummary {
  matchId: string;
  gameId: number;
  queueName: string;
  gameVersion: string;
  timestampMs: number;
  durationSec: number;
  win: boolean;
  side: 'blue' | 'red';
  focalParticipantId: number;
  focalChampionKey: string;
  focalChampionCn: string;
  opponentChampionKey: string;
  opponentChampionCn: string;
  kills: number;
  deaths: number;
  assists: number;
  goldDiff14: number;
  pivotCount: number;
  source?: 'sandbox' | 'live' | 'rofl' | 'import' | string;
  roflMetadataOnly?: boolean;
  roflPath?: string;
}

export interface ItemEvent {
  timestampSec: number;
  itemId: number;
  itemNameCn: string;
  cost: number;
}

export interface ParticipantInfo {
  participantId: number;
  side: 'blue' | 'red';
  role: string;
  summonerName: string;
  championKey: string;
  championCn: string;
  championId: number;
  isFocal: boolean;
  finalKills: number;
  finalDeaths: number;
  finalAssists: number;
  itemEvents: ItemEvent[];
  spell1Id?: number;
  spell2Id?: number;
  spell1NameCn?: string;
  spell2NameCn?: string;
  keystoneId?: number;
  keystoneNameCn?: string;
  trinketItemId?: number;
  trinketNameCn?: string;
  damageDealt?: number;
  damageSharePct?: number;
  damagePerGoldPct?: number;
  damageTaken?: number;
  visionScore?: number;
  finalGold?: number;
}

export interface ParticipantSample {
  participantId: number;
  x: number;
  y: number;
  level: number;
  totalGold: number;
  unspentGold: number;
  cs: number;
  hpPct: number;
  alive: boolean;
}

export interface TimelineSample {
  timestampSec: number;
  blueGold: number;
  redGold: number;
  wpPct: number;
  blueTowers: number;
  redTowers: number;
  blueDragons: number;
  redDragons: number;
  blueGrubs: number;
  redGrubs: number;
  baronSide: string;
  participants: ParticipantSample[];
}

export interface MatchEvent {
  id: string;
  timestampSec: number;
  type: string;
  side: string;
  actorId: number;
  targetId?: number;
  assisters?: number[];
  x: number;
  y: number;
  labelCn: string;
  wardType?: 'YELLOW_TRINKET' | 'CONTROL_WARD' | 'SIGHT_WARD' | 'BLUE_TRINKET' | string;
  expiresAtSec?: number;
  visionRadius?: number;
}

export interface TacticalVector {
  fromX: number;
  fromY: number;
  toX: number;
  toY: number;
  kind: 'actual' | 'optimal';
  labelCn: string;
}

export interface CounterfactualPoint {
  timestampSec: number;
  wpPct: number;
}

export interface CounterfactualBranch {
  titleCn: string;
  summaryCn: string;
  actualWpAfter: number;
  optimalWpAfter: number;
  recoveredWp: number;
  goldSwing60s: number;
  samples: CounterfactualPoint[];
}

export interface PivotPoint {
  rank: number;
  timestampSec: number;
  deltaWp: number;
  headlineCn: string;
  detailCn: string;
  focusParticipantId: number;
  cameraX: number;
  cameraY: number;
  preRollSec: number;
  recommendedSpeed: number;
  vectors: TacticalVector[];
  counterfactual?: CounterfactualBranch;
}

export interface RuleAuditMark {
  ruleId: string;
  ruleTitle: string;
  passed: boolean;
  timestampSec: number;
  verdictCn: string;
  reasoningCn?: string;
  vectors?: TacticalVector[];
}

export interface MatchDetail {
  summary: MatchSummary;
  participants: ParticipantInfo[];
  samples: TimelineSample[];
  events: MatchEvent[];
  pivots: PivotPoint[];
  auditMarks: RuleAuditMark[];
}

export interface DirectorCommand {
  matchId: string;
  gameId: number;
  timestampSec: number;
  preRollSec: number;
  speed: number;
  cameraX?: number;
  cameraY?: number;
  focusParticipantId?: number;
}

export interface DirectorResponse {
  ok: boolean;
  mode: string;
  seekedToSec: number;
  speed: number;
  cameraX: number;
  cameraY: number;
  messageCn: string;
}

export interface TacticalRule {
  id: string;
  title: string;
  content: string;
  scope: string;
  enabled: boolean;
  createdAt: string;
  recentPassCount?: number;
  recentTotalCount?: number;
  recentOutcomes?: boolean[];
}

export interface ByokConfig {
  provider: string;
  model: string;
  baseUrl: string;
  apiKeyMasked: string;
  hasApiKey: boolean;
}

export interface ByokConfigInput {
  provider: string;
  model: string;
  baseUrl: string;
  apiKey: string;
}

export interface ByokTestResponse {
  ok: boolean;
  latencyMs: number;
  model: string;
  error?: string;
}

export interface ClientAction {
  type: string;
  timestampSec?: number;
  speed?: number;
  vectors?: TacticalVector[];
  captionCn?: string;
}

export interface ChatMessage {
  role: 'user' | 'assistant';
  content: string;
}

export interface ChatRequest {
  matchId: string;
  currentSec: number;
  messages: ChatMessage[];
}

export interface ChatTurnResponse {
  replyMarkdown: string;
  toolCallsExecuted: string[];
  clientActions: ClientAction[];
  directorResult?: DirectorResponse;
}

export interface DistillRequest {
  rawText: string;
  scope: string;
}

export interface FrameAnalysisRequest {
  matchId: string;
  timestampSec: number;
  pivotRank?: number;
}

export interface FrameAnalysisResponse {
  timestampSec: number;
  headlineCn: string;
  analysisCn: string;
  reasoningCn: string;
  vectors: TacticalVector[];
  model: string;
  latencyMs: number;
}

export interface ChatStreamEvent {
  type: 'thinking' | 'tool_call' | 'tool_result' | 'client_action' | 'delta' | 'done' | 'error';
  text?: string;
  toolName?: string;
  clientAction?: ClientAction;
  replyMarkdown?: string;
  toolCallsExecuted?: string[];
  directorResult?: DirectorResponse;
}

export interface LiveServerEvent {
  type:
    | 'status'
    | 'match_added'
    | 'matches_synced'
    | 'director_progress'
    | 'director_playhead'
    | 'audit_done';
  status?: EngineStatus;
  match?: MatchSummary;
  matches?: MatchSummary[];
  messageCn?: string;
  progressPct?: number;
  playheadSec?: number;
  playing?: boolean;
  speed?: number;
}

export interface AppPreferences {
  defaultTerrainMode: 'terrain' | 'wireframe';
  defaultPreRollSec: number;
  defaultReplaySpeed: number;
  unspentGoldAlert: number;
  autoFocusNewMatch: boolean;
  showSandboxMatches: boolean;

  leagueInstallDir: string;
  gameCfgPath: string;
  replayFolderDir: string;
  historySyncLimit: number;

  autoPostGameAudit: boolean;
  mainRole: string;
  coachNote: string;

  maxArchivedMatches: number;

  openBrowserOnLaunch: boolean;
  launchAtLogin: boolean;
}

export interface StorageStats {
  dataDir: string;
  archivedMatchCount: number;
  maxArchivedMatches: number;
  archivedMatchesBytes: number;
  assetsCacheBytes: number;
  assetsCacheFiles: number;
  auditMatchCount: number;
  rulesCount: number;
  detectedGameCfgPath?: string;
  detectedReplayDirs?: string[];
  listenAddr?: string;
  appVersion?: string;
  osArch?: string;
  launchAtLoginSupported: boolean;
  launchAtLoginEnabled: boolean;
}

export interface StorageClearRequest {
  target: 'assets_cache' | 'audits' | 'archived_matches';
}

export interface StorageClearResponse {
  ok: boolean;
  messageCn: string;
  stats: StorageStats;
}

export interface RulesImportRequest {
  rules: TacticalRule[];
  replace: boolean;
}

export interface SyncMatchesResponse {
  ok: boolean;
  syncedCount: number;
  roflScannedCount: number;
  totalMatches: number;
  messageCn: string;
  matches: MatchSummary[];
}

export interface EvolutionDeathPoint {
  matchId: string;
  timestampMs: number;
  timestampSec: number;
  side: string;
  role: string;
  championKey: string;
  championCn: string;
  opponentChampionCn: string;
  killerChampionCn?: string;
  x: number;
  y: number;
  unspentGold: number;
  win: boolean;
}

export interface EvolutionMatchTrend {
  matchId: string;
  timestampMs: number;
  championKey: string;
  championCn: string;
  opponentCn: string;
  side: string;
  role: string;
  win: boolean;
  kills: number;
  deaths: number;
  assists: number;
  goldDiff14: number;
  durationSec: number;
  highGoldDeaths: number;
  audited: boolean;
  auditPassCount: number;
  auditFailCount: number;
}

export interface EvolutionViolationRef {
  matchId: string;
  championCn: string;
  timestampSec: number;
  verdictCn: string;
}

export interface EvolutionRuleStat {
  ruleId: string;
  title: string;
  scope: string;
  enabled: boolean;
  evaluatedCount: number;
  passCount: number;
  failCount: number;
  violationRatePct: number;
  recentOutcomes: boolean[];
  recentViolations: EvolutionViolationRef[];
}

export interface DeliberatePracticeBrief {
  headlineCn: string;
  actionCn: string;
  evidenceCn: string;
  focusScope: string;
  severity: 'high' | 'medium' | 'calm' | string;
}

export interface SummonerRankedEntry {
  queueType: string;
  queueLabelCn: string;
  tier: string;
  tierCn: string;
  division?: string;
  leaguePoints: number;
  wins: number;
  losses: number;
  winRatePct: number;
}

export interface SummonerScoutResponse {
  puuid: string;
  summonerName: string;
  summonerLevel: number;
  profileIconId: number;
  sgpServerId: string;
  ranked: SummonerRankedEntry[];
  matches: MatchSummary[];
}

export interface EvolutionSummary {
  sourceMode: 'live' | 'sandbox' | string;
  totalMatches: number;
  hydratedMatches: number;
  pendingHydrationCount: number;
  unauditedMatchIds: string[];
  unspentGoldThreshold: number;
  deaths: EvolutionDeathPoint[];
  trends: EvolutionMatchTrend[];
  ruleStats: EvolutionRuleStat[];
  practiceBrief?: DeliberatePracticeBrief;
}
