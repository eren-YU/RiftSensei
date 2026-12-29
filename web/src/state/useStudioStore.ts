import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type {
  AppPreferences,
  ByokConfig,
  ByokConfigInput,
  ByokTestResponse,
  ChatMessage,
  ChatStreamEvent,
  ChatTurnResponse,
  ClientAction,
  DirectorCommand,
  DirectorResponse,
  EngineStatus,
  EvolutionSummary,
  FrameAnalysisRequest,
  FrameAnalysisResponse,
  LiveServerEvent,
  MatchDetail,
  MatchSummary,
  PivotPoint,
  RuleAuditMark,
  StorageClearResponse,
  StorageStats,
  SummonerScoutResponse,
  SyncMatchesResponse,
  TacticalRule,
  TacticalVector,
} from '../types/contracts';
import { formatClock, interpolateSample } from '../utils/interp';
import {
  browserAnalyzeFrame,
  browserDistillRules,
  browserRunChatTurnStream,
  browserRunSemanticAudit,
  browserTestByok,
  buildClientEvolutionSummary,
  isBrowserByokReady,
} from './browserByokClient';
import {
  DEFAULT_PREFERENCES,
  buildStaticDemoChat,
  clearStaticAudits,
  clearStaticByokKey,
  createDefaultStaticConfig,
  createStaticDemoStatus,
  isStaticDemo,
  loadStaticAudits,
  loadStaticByokRaw,
  loadStaticDemoMatches,
  loadStaticPreferences,
  loadStaticRules,
  saveStaticByokRaw,
  saveStaticMatchAudits,
  saveStaticPreferences,
  saveStaticRules,
  simulateStaticDirector,
} from './staticDemoAdapter';

export type PlaybackSpeed = 0.5 | 1 | 2 | 4;
export type PivotRank = 1 | 2 | 3;
export type CmdTab = 'ask' | 'rules';
export type TerrainMode = 'terrain' | 'wireframe';
export type StudioView = 'stage' | 'evolution';

export interface CustomVectorOverlay {
  vectors: TacticalVector[];
  captionCn: string;
}

export interface DirectorToast {
  messageCn: string;
  mode: string;
}

export interface StudioChatMessage extends ChatMessage {
  reasoningText?: string;
  toolCallsExecuted?: string[];
  toolTrace?: string[];
  streaming?: boolean;
}

export interface StudioStore {
  // Core state
  status: EngineStatus | null;
  matches: MatchSummary[];
  selectedMatchId: string | null;
  detail: MatchDetail | null;
  loading: boolean;
  error: string | null;
  isStaticDemo: boolean;

  // Timeline & stage state
  currentSec: number;
  isPlaying: boolean;
  playbackSpeed: PlaybackSpeed;
  selectedPivotRank: PivotRank | null;
  selectedPivot: PivotPoint | null;
  focusParticipantId: number | null;
  customVectors: CustomVectorOverlay | null;
  terrainMode: TerrainMode;
  fogOfWar: boolean;
  matchupPartnerId: number | null;
  directorFollow: boolean;

  // Shell overlays & modals
  studioView: StudioView;
  railOpen: boolean;
  tabHudOpen: boolean;
  cmdOpen: boolean;
  cmdTab: CmdTab;
  settingsOpen: boolean;
  shortcutsOpen: boolean;
  scoutOpen: boolean;
  scoutInitialQuery: string;
  directorToast: DirectorToast | null;

  // Preferences, Storage & Evolution
  preferences: AppPreferences;
  storageStats: StorageStats | null;
  evolution: EvolutionSummary | null;
  evolutionLoading: boolean;
  batchAuditing: boolean;
  batchAuditProgress: string | null;

  // Semantic audit
  auditing: boolean;
  auditError: string | null;

  // On-stage AI Frame Analysis (F)
  frameAnalysis: FrameAnalysisResponse | null;
  frameAnalyzing: boolean;
  frameError: string | null;

  // Brain & BYOK
  rules: TacticalRule[];
  config: ByokConfig | null;
  chatMessages: StudioChatMessage[];
  chatBusy: boolean;
  lastToolCalls: string[];

  // Actions
  refreshAll: () => Promise<void>;
  refreshMatches: () => Promise<void>;
  selectMatch: (matchId: string) => Promise<void>;
  seekTo: (sec: number) => void;
  togglePlay: () => void;
  setIsPlaying: (playing: boolean) => void;
  setPlaybackSpeed: (speed: PlaybackSpeed) => void;
  jumpToPivot: (rank: PivotRank) => void;
  setFocusParticipantId: (participantId: number | null) => void;
  clearVectors: () => void;
  setTerrainMode: (mode: TerrainMode) => void;
  toggleTerrainMode: () => void;
  toggleFogOfWar: () => void;
  setMatchupPartnerId: (id: number | null) => void;
  toggleDirectorFollow: () => Promise<void>;
  setStudioView: (view: StudioView) => void;
  toggleStudioView: () => void;
  setRailOpen: (open: boolean) => void;
  toggleRail: () => void;
  setTabHudOpen: (open: boolean) => void;
  toggleTabHud: () => void;
  setCmdOpen: (open: boolean) => void;
  setCmdTab: (tab: CmdTab) => void;
  openCmd: (tab?: CmdTab) => void;
  setSettingsOpen: (open: boolean) => void;
  setShortcutsOpen: (open: boolean) => void;
  toggleShortcuts: () => void;
  openScout: (initialQuery?: string) => void;
  setScoutOpen: (open: boolean) => void;
  searchSummoner: (riotId: string) => Promise<SummonerScoutResponse>;
  loadScoutMatch: (match: MatchSummary, puuid: string) => Promise<void>;
  seekDirector: (overrideSec?: number, overrideSpeed?: number) => Promise<DirectorResponse | null>;
  runSemanticAudit: () => Promise<RuleAuditMark[] | null>;
  runBatchAudit: (matchIds: string[]) => Promise<void>;
  inspectCurrentFrameWithAI: () => Promise<FrameAnalysisResponse | null>;
  clearFrameAnalysis: () => void;
  saveRule: (
    rule: Partial<TacticalRule> & { title: string; content: string; scope: string },
  ) => Promise<TacticalRule | null>;
  deleteRule: (id: string) => Promise<boolean>;
  importRulesJson: (incoming: TacticalRule[], replace?: boolean) => Promise<TacticalRule[] | null>;
  distillRules: (rawText: string, scope?: string) => Promise<TacticalRule[] | null>;
  saveConfig: (input: ByokConfigInput) => Promise<ByokConfig | null>;
  clearApiKey: () => Promise<ByokConfig | null>;
  testByok: (input?: ByokConfigInput) => Promise<ByokTestResponse>;
  savePreferences: (next: AppPreferences) => Promise<AppPreferences | null>;
  refreshStorageStats: () => Promise<StorageStats | null>;
  clearStorage: (target: 'assets_cache' | 'audits' | 'archived_matches') => Promise<boolean>;
  refreshEvolution: () => Promise<EvolutionSummary | null>;
  enableReplayCfg: (enabled?: boolean) => Promise<boolean>;
  sendChat: (text: string) => Promise<ChatTurnResponse | null>;
  importMatchJson: (rawJson: string) => Promise<MatchDetail | null>;
  importMatchFile: (file: File) => Promise<MatchDetail | null>;
  jumpToMatchMoment: (matchId: string, timestampSec: number) => Promise<void>;
  shutdownEngine: () => Promise<boolean>;
  dismissAuditError: () => void;
}

const TERRAIN_STORAGE_KEY = 'riftsensei.terrainMode';

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

async function fetchJson<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(url, { ...init, headers });
  const text = await res.text();
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    if (text) {
      try {
        const parsed = JSON.parse(text) as { error?: string; message?: string; messageCn?: string };
        msg = parsed.error || parsed.messageCn || parsed.message || text;
      } catch {
        msg = text.slice(0, 180);
      }
    }
    throw new ApiError(res.status, msg);
  }
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

function readInitialTerrainMode(): TerrainMode {
  try {
    const saved = window.localStorage.getItem(TERRAIN_STORAGE_KEY);
    if (saved === 'wireframe' || saved === 'terrain') {
      return saved;
    }
  } catch {
    // Ignore storage errors
  }
  return 'terrain';
}

function isValidSpeed(value: number): value is PlaybackSpeed {
  return value === 0.5 || value === 1 || value === 2 || value === 4;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') {
    return true;
  }
  return target.isContentEditable;
}

function extractErrorMessage(err: unknown): string {
  if (err instanceof Error && err.message) {
    return err.message;
  }
  return '请求失败';
}

function formatToolLabel(toolName: string, fallbackText?: string): string {
  if (fallbackText && fallbackText.trim()) {
    return fallbackText.trim();
  }
  switch (toolName) {
    case 'inspect_timeline_window':
      return '正在调取时间轴快照…';
    case 'seek_replay_director':
      return '正在同步 3D 导播镜头…';
    case 'list_tactical_rules':
      return '正在读取私人信条…';
    case 'save_tactical_rule':
      return '正在保存新信条…';
    case 'get_pool_summary':
      return '正在汇总英雄池数据…';
    case 'draw_tactical_vectors':
      return '正在绘制战术走位箭头…';
    default:
      return toolName ? `正在调用 ${toolName}…` : '正在执行工具…';
  }
}

export function useStudioStore(): StudioStore {
  const [status, setStatus] = useState<EngineStatus | null>(null);
  const [matches, setMatches] = useState<MatchSummary[]>([]);
  const [selectedMatchId, setSelectedMatchId] = useState<string | null>(null);
  const [detail, setDetail] = useState<MatchDetail | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);

  const [currentSec, setCurrentSec] = useState<number>(0);
  const [isPlaying, setIsPlaying] = useState<boolean>(false);
  const [playbackSpeed, setPlaybackSpeed] = useState<PlaybackSpeed>(1);
  const [selectedPivotRank, setSelectedPivotRank] = useState<PivotRank | null>(null);
  const [focusParticipantId, setFocusParticipantId] = useState<number | null>(null);
  const [customVectors, setCustomVectors] = useState<CustomVectorOverlay | null>(null);
  const [terrainMode, setTerrainModeState] = useState<TerrainMode>(readInitialTerrainMode);
  const [fogOfWar, setFogOfWar] = useState<boolean>(false);
  const [matchupPartnerId, setMatchupPartnerId] = useState<number | null>(null);
  const [directorFollow, setDirectorFollow] = useState<boolean>(false);

  const [studioView, setStudioViewState] = useState<StudioView>('stage');
  const [railOpen, setRailOpen] = useState<boolean>(true);
  const [tabHudOpen, setTabHudOpen] = useState<boolean>(false);
  const [cmdOpen, setCmdOpen] = useState<boolean>(false);
  const [cmdTab, setCmdTab] = useState<CmdTab>('ask');
  const [settingsOpen, setSettingsOpen] = useState<boolean>(false);
  const [shortcutsOpen, setShortcutsOpen] = useState<boolean>(false);
  const [scoutOpen, setScoutOpen] = useState<boolean>(false);
  const [scoutInitialQuery, setScoutInitialQuery] = useState<string>('');
  const [directorToast, setDirectorToast] = useState<DirectorToast | null>(null);

  const [preferences, setPreferences] = useState<AppPreferences>(() =>
    isStaticDemo ? loadStaticPreferences() : DEFAULT_PREFERENCES,
  );
  const [storageStats, setStorageStats] = useState<StorageStats | null>(null);
  const [evolution, setEvolution] = useState<EvolutionSummary | null>(null);
  const [evolutionLoading, setEvolutionLoading] = useState<boolean>(false);
  const [batchAuditing, setBatchAuditing] = useState<boolean>(false);
  const [batchAuditProgress, setBatchAuditProgress] = useState<string | null>(null);

  const [auditing, setAuditing] = useState<boolean>(false);
  const [auditError, setAuditError] = useState<string | null>(null);

  const [frameAnalysis, setFrameAnalysis] = useState<FrameAnalysisResponse | null>(null);
  const [frameAnalyzing, setFrameAnalyzing] = useState<boolean>(false);
  const [frameError, setFrameError] = useState<string | null>(null);

  const [rules, setRules] = useState<TacticalRule[]>([]);
  const [config, setConfig] = useState<ByokConfig | null>(null);
  const [chatMessages, setChatMessages] = useState<StudioChatMessage[]>([]);
  const [chatBusy, setChatBusy] = useState<boolean>(false);
  const [lastToolCalls, setLastToolCalls] = useState<string[]>([]);

  // Live refs for 60fps loop, SSE callbacks, and keyboard handler stability
  const statusRef = useRef<EngineStatus | null>(null);
  const currentSecRef = useRef<number>(0);
  const speedRef = useRef<PlaybackSpeed>(1);
  const detailRef = useRef<MatchDetail | null>(null);
  const matchesRef = useRef<MatchSummary[]>([]);
  const selectedMatchIdRef = useRef<string | null>(null);
  const selectedPivotRankRef = useRef<PivotRank | null>(null);
  const customVectorsRef = useRef<CustomVectorOverlay | null>(null);
  const directorFollowRef = useRef<boolean>(false);
  const frameAnalysisRef = useRef<FrameAnalysisResponse | null>(null);
  const frameErrorRef = useRef<string | null>(null);
  const cmdOpenRef = useRef<boolean>(false);
  const settingsOpenRef = useRef<boolean>(false);
  const shortcutsOpenRef = useRef<boolean>(false);
  const scoutOpenRef = useRef<boolean>(false);
  const studioViewRef = useRef<StudioView>('stage');
  const preferencesRef = useRef<AppPreferences>(preferences);
  const tabHudOpenRef = useRef<boolean>(false);
  const tabHeldRef = useRef<boolean>(false);
  const toastTimerRef = useRef<number | null>(null);
  const staticMatchesRef = useRef<MatchDetail[]>([]);
  const staticRulesRef = useRef<TacticalRule[]>([]);
  const staticAuditsRef = useRef<Record<string, RuleAuditMark[]>>({});
  const chatAbortRef = useRef<AbortController | null>(null);

  statusRef.current = status;
  currentSecRef.current = currentSec;
  speedRef.current = playbackSpeed;
  detailRef.current = detail;
  matchesRef.current = matches;
  selectedMatchIdRef.current = selectedMatchId;
  selectedPivotRankRef.current = selectedPivotRank;
  customVectorsRef.current = customVectors;
  directorFollowRef.current = directorFollow;
  frameAnalysisRef.current = frameAnalysis;
  frameErrorRef.current = frameError;
  cmdOpenRef.current = cmdOpen;
  settingsOpenRef.current = settingsOpen;
  shortcutsOpenRef.current = shortcutsOpen;
  scoutOpenRef.current = scoutOpen;
  studioViewRef.current = studioView;
  preferencesRef.current = preferences;
  tabHudOpenRef.current = tabHudOpen;

  const selectedPivot = useMemo<PivotPoint | null>(() => {
    if (!detail || selectedPivotRank === null) {
      return null;
    }
    return detail.pivots.find((p) => p.rank === selectedPivotRank) ?? null;
  }, [detail, selectedPivotRank]);

  const showToast = useCallback((messageCn: string, mode: string, durationMs = 3200) => {
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
      toastTimerRef.current = null;
    }
    setDirectorToast({ messageCn, mode });
    if (durationMs > 0) {
      toastTimerRef.current = window.setTimeout(() => {
        setDirectorToast(null);
        toastTimerRef.current = null;
      }, durationMs);
    }
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
      if (chatAbortRef.current) {
        chatAbortRef.current.abort();
      }
    };
  }, []);

  const setTerrainMode = useCallback((mode: TerrainMode) => {
    setTerrainModeState(mode);
    try {
      window.localStorage.setItem(TERRAIN_STORAGE_KEY, mode);
    } catch {
      // Ignore storage errors
    }
  }, []);

  const toggleTerrainMode = useCallback(() => {
    setTerrainModeState((prev) => {
      const next: TerrainMode = prev === 'terrain' ? 'wireframe' : 'terrain';
      try {
        window.localStorage.setItem(TERRAIN_STORAGE_KEY, next);
      } catch {
        // Ignore storage errors
      }
      return next;
    });
  }, []);

  const seekTo = useCallback((sec: number) => {
    const maxDur = detailRef.current?.summary.durationSec ?? Number.MAX_SAFE_INTEGER;
    const clamped = Math.max(0, Math.min(maxDur, Number.isFinite(sec) ? sec : 0));
    currentSecRef.current = clamped;
    setCurrentSec(clamped);
  }, []);

  const togglePlay = useCallback(() => {
    const d = detailRef.current;
    if (!d) {
      return;
    }
    setIsPlaying((prev) => {
      if (!prev && currentSecRef.current >= d.summary.durationSec - 0.05) {
        currentSecRef.current = 0;
        setCurrentSec(0);
      }
      return !prev;
    });
  }, []);

  // 60fps requestAnimationFrame playback loop
  useEffect(() => {
    if (!isPlaying || !detail) {
      return;
    }
    let rafId = 0;
    let lastTs = performance.now();
    const duration = detail.summary.durationSec;

    const tick = (now: number) => {
      const dt = Math.min(0.1, Math.max(0, (now - lastTs) / 1000));
      lastTs = now;
      const next = currentSecRef.current + dt * speedRef.current;
      if (next >= duration) {
        currentSecRef.current = duration;
        setCurrentSec(duration);
        setIsPlaying(false);
        return;
      }
      currentSecRef.current = next;
      setCurrentSec(next);
      rafId = window.requestAnimationFrame(tick);
    };

    rafId = window.requestAnimationFrame(tick);
    return () => {
      window.cancelAnimationFrame(rafId);
    };
  }, [isPlaying, detail]);

  const applySelectedDetail = useCallback((data: MatchDetail) => {
    setDetail(data);
    setFocusParticipantId(data.summary.focalParticipantId || null);

    const firstPivot = data.pivots.find((p) => p.rank === 1) ?? data.pivots[0] ?? null;
    if (firstPivot && (firstPivot.rank === 1 || firstPivot.rank === 2 || firstPivot.rank === 3)) {
      setSelectedPivotRank(firstPivot.rank);
      currentSecRef.current = firstPivot.timestampSec;
      setCurrentSec(firstPivot.timestampSec);
    } else {
      setSelectedPivotRank(null);
      currentSecRef.current = 0;
      setCurrentSec(0);
    }
  }, []);

  const selectMatch = useCallback(
    async (matchId: string) => {
      if (!matchId) {
        return;
      }
      setIsPlaying(false);
      setLoading(true);
      setError(null);
      setAuditError(null);
      setCustomVectors(null);
      setFrameAnalysis(null);
      setFrameError(null);
      setMatchupPartnerId(null);
      setSelectedMatchId(matchId);
      selectedMatchIdRef.current = matchId;

      if (isStaticDemo) {
        const found = staticMatchesRef.current.find((m) => m.summary.matchId === matchId) ?? null;
        if (selectedMatchIdRef.current === matchId) {
          if (found) {
            const savedMarks = staticAuditsRef.current[matchId];
            applySelectedDetail(savedMarks ? { ...found, auditMarks: savedMarks } : found);
          } else {
            setError('未找到该演示对局');
          }
          setLoading(false);
        }
        return;
      }

      try {
        const data = await fetchJson<MatchDetail>(`/api/matches/${encodeURIComponent(matchId)}`);
        if (selectedMatchIdRef.current !== matchId) {
          return;
        }
        applySelectedDetail(data);
      } catch (err) {
        if (selectedMatchIdRef.current === matchId) {
          setError(extractErrorMessage(err));
        }
      } finally {
        if (selectedMatchIdRef.current === matchId) {
          setLoading(false);
        }
      }
    },
    [applySelectedDetail],
  );

  const refreshRules = useCallback(async () => {
    if (isStaticDemo) {
      setRules([...staticRulesRef.current]);
      return;
    }
    const ruleData = await fetchJson<TacticalRule[]>('/api/rules');
    setRules(Array.isArray(ruleData) ? ruleData : []);
  }, []);

  const refreshStatusAndConfig = useCallback(async () => {
    if (isStaticDemo) {
      setStatus(createStaticDemoStatus(staticMatchesRef.current.length, config));
      return;
    }
    const [statusData, configData] = await Promise.all([
      fetchJson<EngineStatus>('/api/status'),
      fetchJson<ByokConfig>('/api/config'),
    ]);
    setStatus(statusData);
    setConfig(configData);
    if (typeof statusData.directorFollow === 'boolean') {
      setDirectorFollow(statusData.directorFollow);
    }
  }, [config]);

  const refreshEvolution = useCallback(async (): Promise<EvolutionSummary | null> => {
    if (isStaticDemo) {
      const summary = buildClientEvolutionSummary(
        staticMatchesRef.current,
        staticRulesRef.current,
        staticAuditsRef.current,
        preferencesRef.current,
      );
      setEvolution(summary);
      return summary;
    }
    setEvolutionLoading(true);
    try {
      const data = await fetchJson<EvolutionSummary>('/api/evolution');
      setEvolution(data);
      return data;
    } catch (err) {
      showToast(`加载进化画像失败：${extractErrorMessage(err)}`, 'error');
      return null;
    } finally {
      setEvolutionLoading(false);
    }
  }, [showToast]);

  const setStudioView = useCallback(
    (view: StudioView) => {
      setStudioViewState(view);
      studioViewRef.current = view;
      if (view === 'evolution') {
        setIsPlaying(false);
        setTabHudOpen(false);
        void refreshEvolution();
      }
    },
    [refreshEvolution],
  );

  const toggleStudioView = useCallback(() => {
    setStudioView(studioViewRef.current === 'evolution' ? 'stage' : 'evolution');
  }, [setStudioView]);

  const toggleShortcuts = useCallback(() => {
    setCmdOpen(false);
    setSettingsOpen(false);
    setScoutOpen(false);
    setShortcutsOpen((prev) => !prev);
  }, []);

  const toggleFogOfWar = useCallback(() => {
    setFogOfWar((prev) => !prev);
  }, []);

  const openScout = useCallback((initialQuery = '') => {
    setCmdOpen(false);
    setSettingsOpen(false);
    setShortcutsOpen(false);
    setTabHudOpen(false);
    setScoutInitialQuery(initialQuery.trim());
    setScoutOpen(true);
  }, []);

  const searchSummoner = useCallback(async (riotId: string): Promise<SummonerScoutResponse> => {
    const q = riotId.trim();
    if (!q) {
      throw new Error('请输入 GameName#Tag');
    }
    return fetchJson<SummonerScoutResponse>(
      `/api/scout/summoner?name=${encodeURIComponent(q)}&limit=20`,
    );
  }, []);

  const loadScoutMatch = useCallback(
    async (match: MatchSummary, puuid: string): Promise<void> => {
      setIsPlaying(false);
      setLoading(true);
      setError(null);
      setAuditError(null);
      setCustomVectors(null);
      setFrameAnalysis(null);
      setFrameError(null);
      setMatchupPartnerId(null);
      setStudioViewState('stage');
      studioViewRef.current = 'stage';

      try {
        const params = new URLSearchParams();
        if (puuid) params.set('puuid', puuid);
        if (match.gameId > 0) params.set('gameId', String(match.gameId));
        const data = await fetchJson<MatchDetail>(
          `/api/scout/matches/${encodeURIComponent(match.matchId)}?${params.toString()}`,
        );
        // Keep selectedMatchId strictly separate from personal rail matches;
        // apply detail directly onto stage so personal list & G Evolution stay 100% pure!
        setSelectedMatchId(data.summary.matchId);
        selectedMatchIdRef.current = data.summary.matchId;
        applySelectedDetail(data);
        showToast(`已载入侦察对局 · ${data.summary.focalChampionCn}`, 'scout');
      } catch (err) {
        setError(extractErrorMessage(err));
        throw err;
      } finally {
        setLoading(false);
      }
    },
    [applySelectedDetail, showToast],
  );

  const refreshStorageStats = useCallback(async (): Promise<StorageStats | null> => {
    if (isStaticDemo) {
      const auditsCount = Object.keys(staticAuditsRef.current).length;
      const stats: StorageStats = {
        dataDir: '浏览器 localStorage',
        archivedMatchCount: staticMatchesRef.current.length,
        maxArchivedMatches: preferencesRef.current.maxArchivedMatches,
        archivedMatchesBytes: 0,
        assetsCacheBytes: 0,
        assetsCacheFiles: 0,
        auditMatchCount: auditsCount,
        rulesCount: staticRulesRef.current.length,
        listenAddr: '纯浏览器静态运行',
        appVersion: 'v1.2.0',
        osArch: 'Web / Static Demo',
        launchAtLoginSupported: false,
        launchAtLoginEnabled: false,
      };
      setStorageStats(stats);
      return stats;
    }
    try {
      const data = await fetchJson<StorageStats>('/api/storage/stats');
      setStorageStats(data);
      return data;
    } catch {
      return null;
    }
  }, []);

  const refreshMatches = useCallback(async () => {
    if (isStaticDemo) {
      const demoDetails = await loadStaticDemoMatches();
      staticMatchesRef.current = demoDetails;
      setMatches(demoDetails.map((m) => m.summary));
      setStatus(createStaticDemoStatus(demoDetails.length, config));
      showToast('在线演示列表已刷新', 'sync');
      return;
    }
    try {
      const syncRes = await fetchJson<SyncMatchesResponse>('/api/matches/sync', {
        method: 'POST',
      });
      const matchList = Array.isArray(syncRes?.matches) ? syncRes.matches : [];
      setMatches(matchList);
      const statusData = await fetchJson<EngineStatus>('/api/status');
      setStatus(statusData);
      if (typeof statusData.directorFollow === 'boolean') {
        setDirectorFollow(statusData.directorFollow);
      }
      if (matchList.length > 0 && (!selectedMatchIdRef.current || !matchList.some((m) => m.matchId === selectedMatchIdRef.current))) {
        await selectMatch(matchList[0].matchId);
      }
      if (studioViewRef.current === 'evolution') {
        void refreshEvolution();
      }
      if (syncRes?.messageCn) {
        showToast(syncRes.messageCn, 'sync');
      }
    } catch (err) {
      showToast(`同步失败：${extractErrorMessage(err)}`, 'error');
    }
  }, [config, refreshEvolution, selectMatch, showToast]);

  const refreshAll = useCallback(async () => {
    setLoading(true);
    setError(null);

    if (isStaticDemo) {
      try {
        const demoDetails = await loadStaticDemoMatches();
        const demoRules = loadStaticRules();
        const demoPrefs = loadStaticPreferences();
        const demoAudits = loadStaticAudits();
        const defaultCfg = createDefaultStaticConfig();
        staticMatchesRef.current = demoDetails;
        staticRulesRef.current = demoRules;
        staticAuditsRef.current = demoAudits;
        const summaries = demoDetails.map((m) => m.summary);
        setMatches(summaries);
        setRules(demoRules);
        setPreferences(demoPrefs);
        preferencesRef.current = demoPrefs;
        setTerrainModeState(demoPrefs.defaultTerrainMode);
        setConfig(defaultCfg);
        setStatus(createStaticDemoStatus(demoDetails.length, defaultCfg));
        setEvolution(buildClientEvolutionSummary(demoDetails, demoRules, demoAudits, demoPrefs));

        const currentId = selectedMatchIdRef.current;
        const targetId =
          currentId && summaries.some((m) => m.matchId === currentId)
            ? currentId
            : summaries[0]?.matchId ?? null;

        if (targetId) {
          await selectMatch(targetId);
        } else {
          setSelectedMatchId(null);
          setDetail(null);
          setLoading(false);
        }
      } catch (err) {
        setError(extractErrorMessage(err));
        setLoading(false);
      }
      return;
    }

    try {
      const [statusData, matchData, ruleData, configData, prefData] = await Promise.all([
        fetchJson<EngineStatus>('/api/status'),
        fetchJson<MatchSummary[]>('/api/matches'),
        fetchJson<TacticalRule[]>('/api/rules'),
        fetchJson<ByokConfig>('/api/config'),
        fetchJson<AppPreferences>('/api/preferences').catch(() => DEFAULT_PREFERENCES),
      ]);

      const matchList = Array.isArray(matchData) ? matchData : [];
      setStatus(statusData);
      if (typeof statusData.directorFollow === 'boolean') {
        setDirectorFollow(statusData.directorFollow);
      }
      setMatches(matchList);
      setRules(Array.isArray(ruleData) ? ruleData : []);
      setConfig(configData);
      setPreferences(prefData);
      preferencesRef.current = prefData;
      if (prefData.defaultTerrainMode === 'terrain' || prefData.defaultTerrainMode === 'wireframe') {
        setTerrainModeState(prefData.defaultTerrainMode);
      }

      const currentId = selectedMatchIdRef.current;
      const targetId =
        currentId && matchList.some((m) => m.matchId === currentId)
          ? currentId
          : matchList[0]?.matchId ?? null;

      if (targetId) {
        await selectMatch(targetId);
      } else {
        setSelectedMatchId(null);
        setDetail(null);
        setLoading(false);
      }
    } catch (err) {
      setError(extractErrorMessage(err));
      setLoading(false);
    }
  }, [selectMatch]);

  // Initial hydration on mount
  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  // Live SSE EventSource subscription for LCU hot-watch, match archival, and 3D director follow
  useEffect(() => {
    if (isStaticDemo || typeof EventSource === 'undefined') {
      return;
    }
    const source = new EventSource('/api/events');

    source.onmessage = (event) => {
      if (!event.data) {
        return;
      }
      let payload: LiveServerEvent;
      try {
        payload = JSON.parse(event.data) as LiveServerEvent;
      } catch {
        return;
      }

      if (payload.type === 'status' && payload.status) {
        setStatus(payload.status);
        if (typeof payload.status.directorFollow === 'boolean') {
          setDirectorFollow(payload.status.directorFollow);
        }
      } else if (payload.type === 'match_added' && payload.match) {
        const added = payload.match;
        setMatches((prev) => {
          if (prev.some((m) => m.matchId === added.matchId)) {
            return prev.map((m) => (m.matchId === added.matchId ? added : m));
          }
          return [added, ...prev];
        });
        showToast(`新对局已归档 · ${added.focalChampionCn}`, 'match_added');
        if (preferencesRef.current.autoFocusNewMatch) {
          void selectMatch(added.matchId);
        }
        if (studioViewRef.current === 'evolution') {
          void refreshEvolution();
        }
      } else if (payload.type === 'matches_synced') {
        if (payload.status) {
          setStatus(payload.status);
        }
        if (Array.isArray(payload.matches)) {
          const synced = payload.matches;
          setMatches(synced);
          if (
            synced.length > 0 &&
            (!selectedMatchIdRef.current ||
              !synced.some((m) => m.matchId === selectedMatchIdRef.current))
          ) {
            void selectMatch(synced[0].matchId);
          }
        }
        if (studioViewRef.current === 'evolution') {
          void refreshEvolution();
        }
      } else if (payload.type === 'director_progress') {
        const baseMsg = payload.messageCn || '正在同步 3D 回放';
        const pct =
          typeof payload.progressPct === 'number' && Number.isFinite(payload.progressPct)
            ? Math.max(0, Math.min(100, Math.round(payload.progressPct)))
            : undefined;
        const text = pct !== undefined && pct < 100 ? `${baseMsg} (${pct}%)` : baseMsg;
        showToast(text, 'director_progress', pct !== undefined && pct < 100 ? 0 : 3200);
      } else if (payload.type === 'director_playhead') {
        if (directorFollowRef.current && typeof payload.playheadSec === 'number') {
          setIsPlaying(false);
          seekTo(payload.playheadSec);
          if (typeof payload.speed === 'number' && isValidSpeed(payload.speed)) {
            setPlaybackSpeed(payload.speed);
          }
        }
      } else if (payload.type === 'audit_done') {
        const activeId = selectedMatchIdRef.current;
        if (activeId) {
          void fetchJson<MatchDetail>(`/api/matches/${encodeURIComponent(activeId)}`)
            .then((fresh) => {
              if (selectedMatchIdRef.current === activeId) {
                setDetail((prev) =>
                  prev && prev.summary.matchId === activeId
                    ? { ...prev, auditMarks: fresh.auditMarks }
                    : prev,
                );
              }
            })
            .catch(() => {});
        }
        void refreshRules().catch(() => {});
      }
    };

    return () => {
      source.close();
    };
  }, [refreshRules, seekTo, showToast]);

  const jumpToPivot = useCallback((rank: PivotRank) => {
    const d = detailRef.current;
    if (!d) {
      return;
    }
    const pivot = d.pivots.find((p) => p.rank === rank);
    if (!pivot) {
      return;
    }
    setIsPlaying(false);
    setCustomVectors(null);
    setFrameAnalysis(null);
    setFrameError(null);
    setSelectedPivotRank(rank);
    if (pivot.focusParticipantId) {
      setFocusParticipantId(pivot.focusParticipantId);
    }
    currentSecRef.current = pivot.timestampSec;
    setCurrentSec(pivot.timestampSec);
  }, []);

  const clearVectors = useCallback(() => {
    setSelectedPivotRank(null);
    setCustomVectors(null);
  }, []);

  const clearFrameAnalysis = useCallback(() => {
    setFrameAnalysis(null);
    setFrameError(null);
  }, []);

  const toggleRail = useCallback(() => {
    setRailOpen((prev) => !prev);
  }, []);

  const toggleTabHud = useCallback(() => {
    tabHeldRef.current = false;
    setTabHudOpen((prev) => !prev);
  }, []);

  const openCmd = useCallback((tab?: CmdTab) => {
    if (tab) {
      setCmdTab(tab);
    }
    setSettingsOpen(false);
    setCmdOpen(true);
  }, []);

  const dismissAuditError = useCallback(() => {
    setAuditError(null);
  }, []);

  const toggleDirectorFollow = useCallback(async () => {
    const next = !directorFollowRef.current;
    if (isStaticDemo) {
      showToast('在线演示无 3D 客户端连接', 'sandbox_sim');
      return;
    }
    setDirectorFollow(next);
    directorFollowRef.current = next;
    try {
      const res = await fetchJson<{ directorFollow?: boolean; ok?: boolean }>(
        '/api/director/follow',
        {
          method: 'POST',
          body: JSON.stringify({ enabled: next }),
        },
      );
      const confirmed = typeof res?.directorFollow === 'boolean' ? res.directorFollow : next;
      setDirectorFollow(confirmed);
      directorFollowRef.current = confirmed;
      setStatus((prev) => (prev ? { ...prev, directorFollow: confirmed } : prev));
      showToast(confirmed ? '已开启 3D 播放跟随' : '已关闭 3D 播放跟随', 'follow');
    } catch (err) {
      setDirectorFollow(!next);
      directorFollowRef.current = !next;
      showToast(extractErrorMessage(err), 'error');
    }
  }, [showToast]);

  const seekDirector = useCallback(
    async (overrideSec?: number, overrideSpeed?: number): Promise<DirectorResponse | null> => {
      const d = detailRef.current;
      if (!d) {
        return null;
      }

      const targetSec = overrideSec !== undefined ? overrideSec : currentSecRef.current;
      const defaultSpd = preferencesRef.current.defaultReplaySpeed || 0.5;
      const speed = overrideSpeed !== undefined ? overrideSpeed : defaultSpd;

      const activePivot =
        selectedPivotRankRef.current !== null
          ? d.pivots.find((p) => p.rank === selectedPivotRankRef.current) ?? null
          : null;

      const usePivotCoords =
        overrideSec === undefined &&
        activePivot !== null &&
        Math.abs(targetSec - activePivot.timestampSec) <= 2;

      let cameraX = 0;
      let cameraY = 0;
      let focusId = d.summary.focalParticipantId;
      let preRollSec = overrideSec !== undefined ? 0 : (preferencesRef.current.defaultPreRollSec || 5);

      if (usePivotCoords && activePivot) {
        cameraX = activePivot.cameraX;
        cameraY = activePivot.cameraY;
        focusId = activePivot.focusParticipantId || focusId;
        preRollSec = activePivot.preRollSec;
      } else {
        const interp = interpolateSample(d, targetSec);
        const focalSample = interp.participants.find((p) => p.participantId === focusId);
        if (focalSample) {
          cameraX = focalSample.x;
          cameraY = focalSample.y;
        }
      }

      if (overrideSec !== undefined) {
        setIsPlaying(false);
        seekTo(overrideSec);
      }

      const payload: DirectorCommand = {
        matchId: d.summary.matchId,
        gameId: d.summary.gameId,
        timestampSec: targetSec,
        preRollSec,
        speed,
        cameraX,
        cameraY,
        focusParticipantId: focusId,
      };

      if (isStaticDemo) {
        const sim = simulateStaticDirector(payload);
        showToast(sim.messageCn, sim.mode);
        return sim;
      }

      try {
        const res = await fetchJson<DirectorResponse>('/api/director/seek', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        if (res.messageCn) {
          showToast(res.messageCn, res.mode);
        }
        return res;
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
        return null;
      }
    },
    [seekTo, showToast],
  );

  const runSemanticAudit = useCallback(async (): Promise<RuleAuditMark[] | null> => {
    const d = detailRef.current;
    if (!d) {
      return null;
    }
    if (isStaticDemo) {
      const raw = loadStaticByokRaw();
      if (!isBrowserByokReady(raw)) {
        setAuditError('尚未配置浏览器直连 BYOK 密钥，按 ⌘, 配置后可用');
        return null;
      }
      setAuditing(true);
      setAuditError(null);
      try {
        const marks = await browserRunSemanticAudit(
          raw,
          d,
          staticRulesRef.current,
          preferencesRef.current,
        );
        saveStaticMatchAudits(d.summary.matchId, marks);
        staticAuditsRef.current = { ...staticAuditsRef.current, [d.summary.matchId]: marks };
        setDetail((prev) =>
          prev && prev.summary.matchId === d.summary.matchId
            ? { ...prev, auditMarks: marks }
            : prev,
        );
        if (studioViewRef.current === 'evolution') {
          void refreshEvolution();
        }
        showToast(`语义审片完成 · ${marks.length} 处标记`, 'audit_ok');
        return marks;
      } catch (err) {
        setAuditError(extractErrorMessage(err));
        return null;
      } finally {
        setAuditing(false);
      }
    }
    if (statusRef.current && !statusRef.current.byokConfigured) {
      setAuditError('尚未配置 BYOK 模型密钥，请先配置');
      return null;
    }
    setAuditing(true);
    setAuditError(null);
    try {
      const marks = await fetchJson<RuleAuditMark[]>(
        `/api/matches/${encodeURIComponent(d.summary.matchId)}/semantic-audit`,
        { method: 'POST' },
      );
      const safeMarks = Array.isArray(marks) ? marks : [];
      setDetail((prev) =>
        prev && prev.summary.matchId === d.summary.matchId
          ? { ...prev, auditMarks: safeMarks }
          : prev,
      );
      void refreshRules().catch(() => {});
      if (studioViewRef.current === 'evolution') {
        void refreshEvolution();
      }
      showToast(`语义审片完成 · ${safeMarks.length} 处标记`, 'audit_ok');
      return safeMarks;
    } catch (err) {
      const msg = extractErrorMessage(err);
      setAuditError(msg);
      return null;
    } finally {
      setAuditing(false);
    }
  }, [refreshEvolution, refreshRules, showToast]);

  const runBatchAudit = useCallback(
    async (matchIds: string[]): Promise<void> => {
      const ids = matchIds.filter(Boolean).slice(0, 5);
      if (ids.length === 0 || batchAuditing) {
        return;
      }
      if (isStaticDemo) {
        const raw = loadStaticByokRaw();
        if (!isBrowserByokReady(raw)) {
          showToast('请先按 ⌘, 配置浏览器直连 BYOK 密钥', 'error');
          return;
        }
        setBatchAuditing(true);
        try {
          for (let i = 0; i < ids.length; i += 1) {
            const id = ids[i];
            setBatchAuditProgress(`正在审片 ${i + 1}/${ids.length}…`);
            const target = staticMatchesRef.current.find((m) => m.summary.matchId === id);
            if (!target) continue;
            const marks = await browserRunSemanticAudit(
              raw,
              target,
              staticRulesRef.current,
              preferencesRef.current,
            );
            saveStaticMatchAudits(id, marks);
            staticAuditsRef.current = { ...staticAuditsRef.current, [id]: marks };
          }
          await refreshEvolution();
          showToast(`已完成 ${ids.length} 场批量语义审片`, 'audit_ok');
        } catch (err) {
          showToast(`批量审片中断：${extractErrorMessage(err)}`, 'error');
        } finally {
          setBatchAuditing(false);
          setBatchAuditProgress(null);
        }
        return;
      }

      if (statusRef.current && !statusRef.current.byokConfigured) {
        showToast('请先按 ⌘, 配置 BYOK 模型密钥', 'error');
        return;
      }
      setBatchAuditing(true);
      try {
        for (let i = 0; i < ids.length; i += 1) {
          setBatchAuditProgress(`正在审片 ${i + 1}/${ids.length}…`);
          await fetchJson<RuleAuditMark[]>(
            `/api/matches/${encodeURIComponent(ids[i])}/semantic-audit`,
            { method: 'POST' },
          );
        }
        await refreshRules().catch(() => {});
        await refreshEvolution();
        showToast(`已完成 ${ids.length} 场批量语义审片`, 'audit_ok');
      } catch (err) {
        showToast(`批量审片中断：${extractErrorMessage(err)}`, 'error');
      } finally {
        setBatchAuditing(false);
        setBatchAuditProgress(null);
      }
    },
    [batchAuditing, refreshEvolution, refreshRules, showToast],
  );

  const inspectCurrentFrameWithAI = useCallback(async (): Promise<FrameAnalysisResponse | null> => {
    const d = detailRef.current;
    if (!d) {
      return null;
    }
    if (isStaticDemo) {
      const raw = loadStaticByokRaw();
      if (!isBrowserByokReady(raw)) {
        setFrameError('尚未配置浏览器直连 BYOK 密钥，按 ⌘, 配置后可用');
        return null;
      }
      setIsPlaying(false);
      setFrameAnalyzing(true);
      setFrameError(null);
      const payload: FrameAnalysisRequest = {
        matchId: d.summary.matchId,
        timestampSec: currentSecRef.current,
        pivotRank: selectedPivotRankRef.current ?? undefined,
      };
      try {
        const res = await browserAnalyzeFrame(raw, d, payload, preferencesRef.current);
        setFrameAnalysis(res);
        if (Array.isArray(res.vectors) && res.vectors.length > 0) {
          setSelectedPivotRank(null);
          setCustomVectors({
            vectors: res.vectors,
            captionCn: res.headlineCn || `${formatClock(res.timestampSec)} AI 解帧`,
          });
        }
        return res;
      } catch (err) {
        setFrameError(extractErrorMessage(err));
        return null;
      } finally {
        setFrameAnalyzing(false);
      }
    }
    if (statusRef.current && !statusRef.current.byokConfigured) {
      setFrameError('尚未配置 BYOK 模型密钥，按 ⌘, 配置后可用');
      return null;
    }
    setIsPlaying(false);
    setFrameAnalyzing(true);
    setFrameError(null);

    const payload: FrameAnalysisRequest = {
      matchId: d.summary.matchId,
      timestampSec: currentSecRef.current,
      pivotRank: selectedPivotRankRef.current ?? undefined,
    };

    try {
      const res = await fetchJson<FrameAnalysisResponse>(
        `/api/matches/${encodeURIComponent(d.summary.matchId)}/ai-frame`,
        {
          method: 'POST',
          body: JSON.stringify(payload),
        },
      );
      setFrameAnalysis(res);
      if (Array.isArray(res.vectors) && res.vectors.length > 0) {
        setSelectedPivotRank(null);
        setCustomVectors({
          vectors: res.vectors,
          captionCn: res.headlineCn || `${formatClock(res.timestampSec)} AI 解帧`,
        });
      }
      return res;
    } catch (err) {
      setFrameError(extractErrorMessage(err));
      return null;
    } finally {
      setFrameAnalyzing(false);
    }
  }, []);

  const saveRule = useCallback(
    async (
      rule: Partial<TacticalRule> & { title: string; content: string; scope: string },
    ): Promise<TacticalRule | null> => {
      if (isStaticDemo) {
        const list = [...staticRulesRef.current];
        const saved: TacticalRule = {
          id: rule.id || `demo-rule-${Date.now()}`,
          title: rule.title,
          content: rule.content,
          scope: rule.scope,
          enabled: rule.enabled ?? true,
          createdAt: rule.createdAt || new Date().toISOString(),
        };
        const idx = list.findIndex((item) => item.id === saved.id);
        if (idx >= 0) {
          list[idx] = { ...list[idx], ...saved };
        } else {
          list.unshift(saved);
        }
        staticRulesRef.current = list;
        saveStaticRules(list);
        setRules(list);
        return saved;
      }

      try {
        const saved = await fetchJson<TacticalRule>('/api/rules', {
          method: 'POST',
          body: JSON.stringify({
            ...rule,
            enabled: rule.enabled ?? true,
          }),
        });
        await refreshRules();
        return saved;
      } catch (err) {
        setError(extractErrorMessage(err));
        return null;
      }
    },
    [refreshRules],
  );

  const deleteRule = useCallback(
    async (id: string): Promise<boolean> => {
      if (isStaticDemo) {
        const next = staticRulesRef.current.filter((item) => item.id !== id);
        staticRulesRef.current = next;
        saveStaticRules(next);
        setRules(next);
        return true;
      }
      try {
        await fetchJson<void>(`/api/rules/${encodeURIComponent(id)}`, {
          method: 'DELETE',
        });
        await refreshRules();
        return true;
      } catch (err) {
        setError(extractErrorMessage(err));
        return false;
      }
    },
    [refreshRules],
  );

  const distillRules = useCallback(
    async (rawText: string, scope = '全局'): Promise<TacticalRule[] | null> => {
      if (isStaticDemo) {
        const raw = loadStaticByokRaw();
        if (!isBrowserByokReady(raw)) {
          throw new Error('请先按 ⌘, 配置浏览器直连 BYOK 密钥');
        }
        const distilled = await browserDistillRules(raw, rawText, scope);
        const nextList = [...distilled, ...staticRulesRef.current];
        staticRulesRef.current = nextList;
        saveStaticRules(nextList);
        setRules(nextList);
        return distilled;
      }
      const created = await fetchJson<TacticalRule[]>('/api/rules/distill', {
        method: 'POST',
        body: JSON.stringify({ rawText, scope }),
      });
      await refreshRules();
      return Array.isArray(created) ? created : [];
    },
    [refreshRules],
  );

  const importRulesJson = useCallback(
    async (incoming: TacticalRule[], replace = false): Promise<TacticalRule[] | null> => {
      if (!Array.isArray(incoming) || incoming.length === 0) {
        showToast('未检测到有效信条数据', 'error');
        return null;
      }
      if (isStaticDemo) {
        const base = replace ? [] : [...staticRulesRef.current];
        const titles = new Set(base.map((r) => r.title.trim().toLowerCase()));
        for (const item of incoming) {
          const t = (item.title || '').trim();
          if (!t && !(item.content || '').trim()) continue;
          if (titles.has(t.toLowerCase())) continue;
          base.push({
            ...item,
            id: item.id || `demo-imp-${Date.now()}-${base.length}`,
            enabled: item.enabled ?? true,
            createdAt: item.createdAt || new Date().toISOString(),
          });
          titles.add(t.toLowerCase());
        }
        staticRulesRef.current = base;
        saveStaticRules(base);
        setRules(base);
        showToast(`已导入信条 · 当前共 ${base.length} 条`, 'import_ok');
        return base;
      }
      try {
        const merged = await fetchJson<TacticalRule[]>('/api/rules/import', {
          method: 'POST',
          body: JSON.stringify({ rules: incoming, replace }),
        });
        const list = Array.isArray(merged) ? merged : [];
        setRules(list);
        showToast(`已导入信条 · 当前共 ${list.length} 条`, 'import_ok');
        return list;
      } catch (err) {
        showToast(`导入信条失败：${extractErrorMessage(err)}`, 'error');
        return null;
      }
    },
    [showToast],
  );

  const saveConfig = useCallback(async (input: ByokConfigInput): Promise<ByokConfig | null> => {
    if (isStaticDemo) {
      const updated = saveStaticByokRaw(input);
      setConfig(updated);
      setStatus(createStaticDemoStatus(staticMatchesRef.current.length, updated));
      setAuditError(null);
      setFrameError(null);
      return updated;
    }
    try {
      const updated = await fetchJson<ByokConfig>('/api/config', {
        method: 'POST',
        body: JSON.stringify(input),
      });
      setConfig(updated);
      const st = await fetchJson<EngineStatus>('/api/status');
      setStatus(st);
      setAuditError(null);
      setFrameError(null);
      return updated;
    } catch (err) {
      setError(extractErrorMessage(err));
      return null;
    }
  }, []);

  const clearApiKey = useCallback(async (): Promise<ByokConfig | null> => {
    if (isStaticDemo) {
      const updated = clearStaticByokKey();
      setConfig(updated);
      setStatus(createStaticDemoStatus(staticMatchesRef.current.length, updated));
      return updated;
    }
    const cur = config ?? {
      provider: 'gemini',
      model: '',
      baseUrl: '',
      apiKeyMasked: '',
      hasApiKey: false,
    };
    return saveConfig({
      provider: cur.provider,
      model: cur.model,
      baseUrl: cur.baseUrl,
      apiKey: '__CLEAR__',
    });
  }, [config, saveConfig]);

  const testByok = useCallback(async (input?: ByokConfigInput): Promise<ByokTestResponse> => {
    if (isStaticDemo) {
      const saved = loadStaticByokRaw();
      const candidate = input
        ? {
            provider: input.provider || saved.provider,
            model: input.model || saved.model,
            baseUrl: input.baseUrl || saved.baseUrl,
            apiKey:
              input.apiKey === '__CLEAR__'
                ? ''
                : input.apiKey.trim() ||
                  ((input.provider || saved.provider) === saved.provider ? saved.apiKey : ''),
          }
        : saved;
      return browserTestByok(candidate);
    }
    try {
      return await fetchJson<ByokTestResponse>('/api/byok/test', {
        method: 'POST',
        body: input ? JSON.stringify(input) : undefined,
      });
    } catch (err) {
      return {
        ok: false,
        latencyMs: 0,
        model: input?.model ?? '',
        error: extractErrorMessage(err),
      };
    }
  }, []);

  const savePreferences = useCallback(
    async (next: AppPreferences): Promise<AppPreferences | null> => {
      if (isStaticDemo) {
        const saved = saveStaticPreferences(next);
        setPreferences(saved);
        preferencesRef.current = saved;
        setTerrainModeState(saved.defaultTerrainMode);
        if (studioViewRef.current === 'evolution') {
          void refreshEvolution();
        }
        return saved;
      }
      try {
        const saved = await fetchJson<AppPreferences>('/api/preferences', {
          method: 'POST',
          body: JSON.stringify(next),
        });
        setPreferences(saved);
        preferencesRef.current = saved;
        if (saved.defaultTerrainMode === 'terrain' || saved.defaultTerrainMode === 'wireframe') {
          setTerrainModeState(saved.defaultTerrainMode);
        }
        await refreshStorageStats();
        return saved;
      } catch (err) {
        showToast(`保存偏好失败：${extractErrorMessage(err)}`, 'error');
        return null;
      }
    },
    [refreshEvolution, refreshStorageStats, showToast],
  );

  const clearStorage = useCallback(
    async (target: 'assets_cache' | 'audits' | 'archived_matches'): Promise<boolean> => {
      if (isStaticDemo) {
        if (target === 'audits') {
          clearStaticAudits();
          staticAuditsRef.current = {};
          setDetail((prev) => (prev ? { ...prev, auditMarks: [] } : prev));
          await refreshEvolution();
          await refreshStorageStats();
          showToast('已清空浏览器审片记录', 'clear_ok');
          return true;
        }
        showToast('静态网页版无需清理该项', 'sandbox_sim');
        return false;
      }
      try {
        const res = await fetchJson<StorageClearResponse>('/api/storage/clear', {
          method: 'POST',
          body: JSON.stringify({ target }),
        });
        if (res?.stats) {
          setStorageStats(res.stats);
        }
        if (target === 'audits') {
          setDetail((prev) => (prev ? { ...prev, auditMarks: [] } : prev));
          void refreshRules().catch(() => {});
        }
        if (studioViewRef.current === 'evolution') {
          void refreshEvolution();
        }
        showToast(res?.messageCn || '清理完成', 'clear_ok');
        return true;
      } catch (err) {
        showToast(`清理失败：${extractErrorMessage(err)}`, 'error');
        return false;
      }
    },
    [refreshEvolution, refreshRules, refreshStorageStats, showToast],
  );

  const enableReplayCfg = useCallback(
    async (enabled = true): Promise<boolean> => {
      if (isStaticDemo) {
        showToast('在线演示模式无需启用本地回放接口', 'sandbox_sim');
        return false;
      }
      try {
        const res = await fetchJson<{ ok?: boolean; messageCn?: string }>(
          '/api/director/enable-cfg',
          {
            method: 'POST',
            body: JSON.stringify({ enabled }),
          },
        );
        await refreshStatusAndConfig();
        showToast(
          res?.messageCn || (enabled ? '已启用 EnableReplayApi=1' : '已关闭 EnableReplayApi=0'),
          'cfg_ok',
        );
        return res?.ok ?? true;
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
        return false;
      }
    },
    [refreshStatusAndConfig, showToast],
  );

  const applyClientActions = useCallback(
    async (actions: ClientAction[]) => {
      let needRulesRefresh = false;
      for (const action of actions) {
        if (action.type === 'SEEK_TIMELINE' && typeof action.timestampSec === 'number') {
          setIsPlaying(false);
          seekTo(action.timestampSec);
          if (typeof action.speed === 'number' && isValidSpeed(action.speed)) {
            setPlaybackSpeed(action.speed);
          }
        } else if (action.type === 'DRAW_VECTORS' && action.vectors && action.vectors.length > 0) {
          setSelectedPivotRank(null);
          setCustomVectors({
            vectors: action.vectors,
            captionCn: action.captionCn ?? '',
          });
        } else if (action.type === 'RULE_SAVED') {
          needRulesRefresh = true;
        }
      }
      if (needRulesRefresh) {
        await refreshRules();
      }
    },
    [refreshRules, seekTo],
  );

  const sendChat = useCallback(
    async (text: string): Promise<ChatTurnResponse | null> => {
      const trimmed = text.trim();
      if (!trimmed) {
        return null;
      }

      const historyPayload: ChatMessage[] = [
        ...chatMessages.map((m) => ({ role: m.role, content: m.content })),
        { role: 'user', content: trimmed },
      ];

      if (isStaticDemo) {
        const raw = loadStaticByokRaw();
        if (!isBrowserByokReady(raw)) {
          const out = buildStaticDemoChat(trimmed, detailRef.current);
          setLastToolCalls(out.toolCallsExecuted);
          setChatMessages((prev) => [
            ...prev,
            { role: 'user', content: trimmed },
            {
              role: 'assistant',
              content: out.replyMarkdown,
              reasoningText: out.reasoningText,
              toolCallsExecuted: out.toolCallsExecuted,
              streaming: false,
            },
          ]);
          if (out.clientActions.length > 0) {
            await applyClientActions(out.clientActions);
          }
          return {
            replyMarkdown: out.replyMarkdown,
            toolCallsExecuted: out.toolCallsExecuted,
            clientActions: out.clientActions,
          };
        }

        if (chatAbortRef.current) {
          chatAbortRef.current.abort();
        }
        const abortCtrl = new AbortController();
        chatAbortRef.current = abortCtrl;
        setChatBusy(true);
        setChatMessages((prev) => [
          ...prev,
          { role: 'user', content: trimmed },
          {
            role: 'assistant',
            content: '',
            reasoningText: '',
            toolCallsExecuted: [],
            toolTrace: [],
            streaming: true,
          },
        ]);
        const patchBrowserLast = (updater: (msg: StudioChatMessage) => StudioChatMessage) => {
          setChatMessages((prev) => {
            if (prev.length === 0) return prev;
            const idx = prev.length - 1;
            const cur = prev[idx];
            if (cur.role !== 'assistant') return prev;
            const next = [...prev];
            next[idx] = updater(cur);
            return next;
          });
        };
        let browserContent = '';
        const browserTools: string[] = [];
        try {
          await browserRunChatTurnStream(
            raw,
            {
              matchId: selectedMatchIdRef.current ?? '',
              currentSec: currentSecRef.current,
              messages: historyPayload,
            },
            {
              matches: staticMatchesRef.current,
              rules: staticRulesRef.current,
              prefs: preferencesRef.current,
              onSaveRule: (r) =>
                saveRule({ title: r.title, content: r.content, scope: r.scope, enabled: true }),
              onDirectorSeek: simulateStaticDirector,
            },
            async (ev) => {
              if (ev.type === 'thinking' && ev.text) {
                patchBrowserLast((m) => ({
                  ...m,
                  reasoningText: (m.reasoningText || '') + ev.text,
                }));
              } else if (ev.type === 'tool_call') {
                const toolName = ev.toolName || '';
                const label = formatToolLabel(toolName, ev.text);
                if (toolName && !browserTools.includes(toolName)) browserTools.push(toolName);
                patchBrowserLast((m) => ({
                  ...m,
                  toolCallsExecuted: [...browserTools],
                  toolTrace: [...(m.toolTrace || []), label],
                }));
              } else if (ev.type === 'tool_result') {
                const label = ev.text || (ev.toolName ? `已完成 ${ev.toolName}` : '工具执行完成');
                patchBrowserLast((m) => {
                  const trace = [...(m.toolTrace || [])];
                  if (trace.length > 0 && trace[trace.length - 1].endsWith('…')) {
                    trace[trace.length - 1] = label;
                  } else {
                    trace.push(label);
                  }
                  return { ...m, toolTrace: trace };
                });
              } else if (ev.type === 'client_action' && ev.clientAction) {
                await applyClientActions([ev.clientAction]);
              } else if (ev.type === 'delta' && ev.text) {
                browserContent += ev.text;
                patchBrowserLast((m) => ({ ...m, content: m.content + ev.text }));
              } else if (ev.type === 'done') {
                const finalReply = browserContent || ev.replyMarkdown || '';
                setLastToolCalls(ev.toolCallsExecuted ?? [...browserTools]);
                patchBrowserLast((m) => ({
                  ...m,
                  content: finalReply,
                  toolCallsExecuted: ev.toolCallsExecuted ?? [...browserTools],
                  streaming: false,
                }));
                if (ev.directorResult?.messageCn) {
                  showToast(ev.directorResult.messageCn, ev.directorResult.mode);
                }
              } else if (ev.type === 'error') {
                patchBrowserLast((m) => ({
                  ...m,
                  content: m.content || `请求失败：${ev.text || '浏览器直连失败'}`,
                  streaming: false,
                }));
              }
            },
            abortCtrl.signal,
          );
          patchBrowserLast((m) => (m.streaming ? { ...m, streaming: false } : m));
          return {
            replyMarkdown: browserContent,
            toolCallsExecuted: browserTools,
            clientActions: [],
          };
        } finally {
          if (chatAbortRef.current === abortCtrl) chatAbortRef.current = null;
          setChatBusy(false);
        }
      }

      if (chatAbortRef.current) {
        chatAbortRef.current.abort();
      }
      const abortCtrl = new AbortController();
      chatAbortRef.current = abortCtrl;

      setChatBusy(true);
      setChatMessages((prev) => [
        ...prev,
        { role: 'user', content: trimmed },
        {
          role: 'assistant',
          content: '',
          reasoningText: '',
          toolCallsExecuted: [],
          toolTrace: [],
          streaming: true,
        },
      ]);

      const patchLastAssistant = (updater: (msg: StudioChatMessage) => StudioChatMessage) => {
        setChatMessages((prev) => {
          if (prev.length === 0) return prev;
          const idx = prev.length - 1;
          const cur = prev[idx];
          if (cur.role !== 'assistant') return prev;
          const next = [...prev];
          next[idx] = updater(cur);
          return next;
        });
      };

      const reqBody = JSON.stringify({
        matchId: selectedMatchIdRef.current ?? '',
        currentSec: currentSecRef.current,
        messages: historyPayload,
      });

      let receivedAnyStreamEvent = false;
      let streamedContent = '';
      let finalTurn: ChatTurnResponse | null = null;
      const seenTools: string[] = [];

      try {
        const res = await fetch('/api/chat/stream', {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'text/event-stream',
          },
          body: reqBody,
          signal: abortCtrl.signal,
        });

        const contentType = res.headers.get('content-type') || '';
        if (!res.ok || !res.body || !contentType.includes('text/event-stream')) {
          throw new Error(`SSE unavailable (${res.status})`);
        }

        const reader = res.body.getReader();
        const decoder = new TextDecoder('utf-8');
        let buffer = '';

        const handleEvent = async (ev: ChatStreamEvent) => {
          receivedAnyStreamEvent = true;
          if (ev.type === 'thinking' && ev.text) {
            const chunk = ev.text;
            patchLastAssistant((msg) => ({
              ...msg,
              reasoningText: (msg.reasoningText || '') + chunk,
            }));
          } else if (ev.type === 'tool_call') {
            const toolName = ev.toolName || '';
            const label = formatToolLabel(toolName, ev.text);
            if (toolName && !seenTools.includes(toolName)) {
              seenTools.push(toolName);
            }
            patchLastAssistant((msg) => ({
              ...msg,
              toolCallsExecuted: [...seenTools],
              toolTrace: [...(msg.toolTrace || []), label],
            }));
          } else if (ev.type === 'tool_result') {
            const label = ev.text || (ev.toolName ? `已完成 ${ev.toolName}` : '工具执行完成');
            patchLastAssistant((msg) => {
              const trace = [...(msg.toolTrace || [])];
              if (trace.length > 0 && trace[trace.length - 1].endsWith('…')) {
                trace[trace.length - 1] = label;
              } else {
                trace.push(label);
              }
              return { ...msg, toolTrace: trace };
            });
          } else if (ev.type === 'client_action' && ev.clientAction) {
            await applyClientActions([ev.clientAction]);
          } else if (ev.type === 'delta' && ev.text) {
            streamedContent += ev.text;
            const deltaText = ev.text;
            patchLastAssistant((msg) => ({
              ...msg,
              content: msg.content + deltaText,
            }));
          } else if (ev.type === 'done') {
            const finalTools =
              Array.isArray(ev.toolCallsExecuted) && ev.toolCallsExecuted.length > 0
                ? ev.toolCallsExecuted
                : [...seenTools];
            const finalReply = streamedContent || ev.replyMarkdown || '';
            setLastToolCalls(finalTools);
            patchLastAssistant((msg) => ({
              ...msg,
              content: finalReply,
              toolCallsExecuted: finalTools,
              streaming: false,
            }));
            if (ev.directorResult?.messageCn) {
              showToast(ev.directorResult.messageCn, ev.directorResult.mode);
            }
            finalTurn = {
              replyMarkdown: finalReply,
              toolCallsExecuted: finalTools,
              clientActions: [],
              directorResult: ev.directorResult,
            };
          } else if (ev.type === 'error') {
            const errMsg = ev.text || '流式响应中断';
            patchLastAssistant((msg) => ({
              ...msg,
              content: msg.content || `请求失败：${errMsg}`,
              streaming: false,
            }));
          }
        };

        while (true) {
          const { done, value } = await reader.read();
          if (done) {
            break;
          }
          buffer += decoder.decode(value, { stream: true });
          let sepIdx = buffer.search(/\r?\n\r?\n/);
          while (sepIdx !== -1) {
            const rawBlock = buffer.slice(0, sepIdx);
            const matchSep = buffer.slice(sepIdx).match(/^\r?\n\r?\n/);
            buffer = buffer.slice(sepIdx + (matchSep ? matchSep[0].length : 2));

            const dataLines = rawBlock
              .split(/\r?\n/)
              .filter((line) => line.startsWith('data:'))
              .map((line) => line.slice(5).trimStart());

            if (dataLines.length > 0) {
              const joined = dataLines.join('\n').trim();
              if (joined && joined !== '[DONE]') {
                try {
                  const parsed = JSON.parse(joined) as ChatStreamEvent;
                  await handleEvent(parsed);
                } catch {
                  // Skip malformed keep-alive or partial comment chunks
                }
              }
            }
            sepIdx = buffer.search(/\r?\n\r?\n/);
          }
        }

        // Flush any trailing chunk without trailing blank line
        const tailLines = buffer
          .split(/\r?\n/)
          .filter((line) => line.startsWith('data:'))
          .map((line) => line.slice(5).trimStart());
        if (tailLines.length > 0) {
          const joined = tailLines.join('\n').trim();
          if (joined && joined !== '[DONE]') {
            try {
              const parsed = JSON.parse(joined) as ChatStreamEvent;
              await handleEvent(parsed);
            } catch {
              // Ignore trailing incomplete chunk
            }
          }
        }

        // Ensure streaming flag clears even if server closed without explicit `done`
        patchLastAssistant((msg) => (msg.streaming ? { ...msg, streaming: false } : msg));
        return finalTurn;
      } catch (err) {
        if (abortCtrl.signal.aborted) {
          patchLastAssistant((msg) => ({ ...msg, streaming: false }));
          return null;
        }
        // Gracefully fall back to non-streaming /api/chat when SSE fails before any event arrives
        if (!receivedAnyStreamEvent) {
          try {
            const fallback = await fetchJson<ChatTurnResponse>('/api/chat', {
              method: 'POST',
              body: reqBody,
            });
            const tools = Array.isArray(fallback.toolCallsExecuted)
              ? fallback.toolCallsExecuted
              : [];
            setLastToolCalls(tools);
            patchLastAssistant((msg) => ({
              ...msg,
              content: fallback.replyMarkdown || '',
              toolCallsExecuted: tools,
              streaming: false,
            }));
            if (Array.isArray(fallback.clientActions) && fallback.clientActions.length > 0) {
              await applyClientActions(fallback.clientActions);
            }
            if (fallback.directorResult?.messageCn) {
              showToast(fallback.directorResult.messageCn, fallback.directorResult.mode);
            }
            return fallback;
          } catch (fbErr) {
            const msg = extractErrorMessage(fbErr);
            patchLastAssistant((prevMsg) => ({
              ...prevMsg,
              content: `请求失败：${msg}`,
              streaming: false,
            }));
            return null;
          }
        }

        const msg = extractErrorMessage(err);
        patchLastAssistant((prevMsg) => ({
          ...prevMsg,
          content: prevMsg.content || `请求失败：${msg}`,
          streaming: false,
        }));
        return null;
      } finally {
        if (chatAbortRef.current === abortCtrl) {
          chatAbortRef.current = null;
        }
        setChatBusy(false);
      }
    },
    [applyClientActions, chatMessages, showToast],
  );

  const importMatchJson = useCallback(
    async (rawJson: string): Promise<MatchDetail | null> => {
      if (isStaticDemo) {
        try {
          const parsed = JSON.parse(rawJson) as MatchDetail;
          if (!parsed?.summary?.matchId || !Array.isArray(parsed.samples)) {
            throw new Error('需要包含 summary 与 samples 的 MatchDetail JSON');
          }
          staticMatchesRef.current = [
            parsed,
            ...staticMatchesRef.current.filter((m) => m.summary.matchId !== parsed.summary.matchId),
          ];
          setMatches(staticMatchesRef.current.map((m) => m.summary));
          setSelectedMatchId(parsed.summary.matchId);
          selectedMatchIdRef.current = parsed.summary.matchId;
          applySelectedDetail(parsed);
          showToast(`已导入对局 · ${parsed.summary.focalChampionCn}`, 'import_ok');
          return parsed;
        } catch (err) {
          showToast(`导入失败：${extractErrorMessage(err)}`, 'error');
          return null;
        }
      }

      try {
        const imported = await fetchJson<MatchDetail>('/api/matches/import', {
          method: 'POST',
          body: rawJson,
        });
        const matchList = await fetchJson<MatchSummary[]>('/api/matches');
        if (Array.isArray(matchList)) {
          setMatches(matchList);
        }
        if (imported?.summary?.matchId) {
          setSelectedMatchId(imported.summary.matchId);
          selectedMatchIdRef.current = imported.summary.matchId;
          applySelectedDetail(imported);
          showToast(`已导入对局 · ${imported.summary.focalChampionCn}`, 'import_ok');
        }
        return imported;
      } catch (err) {
        showToast(`导入失败：${extractErrorMessage(err)}`, 'error');
        return null;
      }
    },
    [applySelectedDetail, showToast],
  );

  const importMatchFile = useCallback(
    async (file: File): Promise<MatchDetail | null> => {
      const lowerName = file.name.toLowerCase();
      if (lowerName.endsWith('.rofl')) {
        if (isStaticDemo) {
          showToast('在线演示暂不支持 .rofl 解析，请下载桌面单文件引擎', 'error');
          return null;
        }
        try {
          const isAscii = /^[\x20-\x7E]+$/.test(file.name);
          let imported: MatchDetail;
          if (isAscii) {
            const buf = await file.arrayBuffer();
            const res = await fetch('/api/matches/import-rofl', {
              method: 'POST',
              headers: { 'X-Rofl-Filename': file.name },
              body: buf,
            });
            const text = await res.text();
            if (!res.ok) {
              throw new Error(text || `HTTP ${res.status}`);
            }
            imported = JSON.parse(text) as MatchDetail;
          } else {
            const buf = new Uint8Array(await file.arrayBuffer());
            let bin = '';
            for (let i = 0; i < buf.length; i += 0x8000) {
              bin += String.fromCharCode(...buf.subarray(i, i + 0x8000));
            }
            const dataBase64 = window.btoa(bin);
            imported = await fetchJson<MatchDetail>('/api/matches/import-rofl', {
              method: 'POST',
              body: JSON.stringify({ fileName: file.name, dataBase64 }),
            });
          }
          const matchList = await fetchJson<MatchSummary[]>('/api/matches');
          if (Array.isArray(matchList)) {
            setMatches(matchList);
          }
          if (imported?.summary?.matchId) {
            setStudioViewState('stage');
            studioViewRef.current = 'stage';
            setSelectedMatchId(imported.summary.matchId);
            selectedMatchIdRef.current = imported.summary.matchId;
            applySelectedDetail(imported);
            showToast(`已导入 .rofl · ${imported.summary.focalChampionCn}`, 'import_ok');
          }
          return imported;
        } catch (err) {
          showToast(`导入 .rofl 失败：${extractErrorMessage(err)}`, 'error');
          return null;
        }
      }
      const text = await file.text();
      return importMatchJson(text);
    },
    [applySelectedDetail, importMatchJson, showToast],
  );

  const jumpToMatchMoment = useCallback(
    async (matchId: string, timestampSec: number): Promise<void> => {
      setStudioViewState('stage');
      studioViewRef.current = 'stage';
      if (selectedMatchIdRef.current !== matchId) {
        await selectMatch(matchId);
      }
      setIsPlaying(false);
      setCustomVectors(null);
      setSelectedPivotRank(null);
      seekTo(timestampSec);
    },
    [seekTo, selectMatch],
  );

  const shutdownEngine = useCallback(async (): Promise<boolean> => {
    if (isStaticDemo) {
      return false;
    }
    try {
      await fetch('/api/admin/shutdown', { method: 'POST' });
      showToast('后台引擎正在安全退出', 'shutdown');
      return true;
    } catch {
      // Server may terminate socket immediately after initiating shutdown
      showToast('后台引擎已退出', 'shutdown');
      return true;
    }
  }, [showToast]);

  // Global keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const hasModifier = e.metaKey || e.ctrlKey;
      const lowerKey = e.key.toLowerCase();

      // Always-available modal shortcuts (even when typing in inputs)
      if (hasModifier && lowerKey === 'k') {
        e.preventDefault();
        setSettingsOpen(false);
        setCmdOpen((prev) => !prev);
        return;
      }
      if (hasModifier && e.key === ',') {
        e.preventDefault();
        setCmdOpen(false);
        setSettingsOpen((prev) => !prev);
        return;
      }
      if (e.key === 'Escape') {
        if (scoutOpenRef.current) {
          e.preventDefault();
          setScoutOpen(false);
          return;
        }
        if (shortcutsOpenRef.current) {
          e.preventDefault();
          setShortcutsOpen(false);
          return;
        }
        if (cmdOpenRef.current) {
          e.preventDefault();
          setCmdOpen(false);
          return;
        }
        if (settingsOpenRef.current) {
          e.preventDefault();
          setSettingsOpen(false);
          return;
        }
        if (tabHudOpenRef.current) {
          e.preventDefault();
          tabHeldRef.current = false;
          setTabHudOpen(false);
          return;
        }
        if (frameAnalysisRef.current !== null || frameErrorRef.current !== null) {
          e.preventDefault();
          clearFrameAnalysis();
          return;
        }
        if (selectedPivotRankRef.current !== null || customVectorsRef.current !== null) {
          e.preventDefault();
          clearVectors();
        }
        return;
      }

      if (isEditableTarget(e.target) || hasModifier || e.altKey) {
        return;
      }

      if (e.key === '?') {
        e.preventDefault();
        setCmdOpen(false);
        setSettingsOpen(false);
        setShortcutsOpen((prev) => !prev);
        return;
      }

      if (e.key === 'Tab') {
        e.preventDefault();
        if (!e.repeat) {
          tabHeldRef.current = true;
          setTabHudOpen(true);
        }
        return;
      }

      // Skip stage shortcuts while command palette, settings, scout, or shortcut modal is open
      if (
        cmdOpenRef.current ||
        settingsOpenRef.current ||
        shortcutsOpenRef.current ||
        scoutOpenRef.current
      ) {
        return;
      }

      if (lowerKey === 'v') {
        e.preventDefault();
        toggleFogOfWar();
        return;
      }

      if (lowerKey === 's') {
        e.preventDefault();
        openScout('');
        return;
      }

      if (lowerKey === 'g') {
        e.preventDefault();
        toggleStudioView();
        return;
      }

      if (e.code === 'Space') {
        e.preventDefault();
        togglePlay();
        return;
      }

      if (lowerKey === 'j' || lowerKey === 'k') {
        const list = matchesRef.current;
        if (list.length === 0) {
          return;
        }
        const curIdx = list.findIndex((m) => m.matchId === selectedMatchIdRef.current);
        const delta = lowerKey === 'j' ? 1 : -1;
        const nextIdx =
          curIdx === -1 ? 0 : Math.max(0, Math.min(list.length - 1, curIdx + delta));
        if (nextIdx !== curIdx) {
          e.preventDefault();
          void selectMatch(list[nextIdx].matchId);
        }
        return;
      }

      if (e.key === '1' || e.key === '2' || e.key === '3') {
        e.preventDefault();
        jumpToPivot(Number(e.key) as PivotRank);
        return;
      }

      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
        e.preventDefault();
        const step = e.shiftKey ? 15 : 5;
        const dir = e.key === 'ArrowLeft' ? -1 : 1;
        seekTo(currentSecRef.current + dir * step);
        return;
      }

      if (e.key === 'Enter') {
        if (e.target instanceof HTMLButtonElement || e.target instanceof HTMLAnchorElement) {
          return;
        }
        e.preventDefault();
        void seekDirector();
        return;
      }

      if (e.key === '[') {
        e.preventDefault();
        setRailOpen((prev) => !prev);
        return;
      }

      if (lowerKey === 'r') {
        e.preventDefault();
        void runSemanticAudit();
        return;
      }

      if (lowerKey === 'f') {
        e.preventDefault();
        void inspectCurrentFrameWithAI();
        return;
      }

      if (lowerKey === 'm') {
        e.preventDefault();
        toggleTerrainMode();
      }
    };

    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === 'Tab' && tabHeldRef.current) {
        tabHeldRef.current = false;
        setTabHudOpen(false);
      }
    };

    const onBlur = () => {
      if (tabHeldRef.current) {
        tabHeldRef.current = false;
        setTabHudOpen(false);
      }
    };

    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    window.addEventListener('blur', onBlur);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
      window.removeEventListener('blur', onBlur);
    };
  }, [
    clearFrameAnalysis,
    clearVectors,
    inspectCurrentFrameWithAI,
    jumpToPivot,
    openScout,
    runSemanticAudit,
    seekDirector,
    seekTo,
    selectMatch,
    toggleFogOfWar,
    togglePlay,
    toggleStudioView,
    toggleTerrainMode,
  ]);

  return {
    status,
    matches,
    selectedMatchId,
    detail,
    loading,
    error,
    isStaticDemo,

    currentSec,
    isPlaying,
    playbackSpeed,
    selectedPivotRank,
    selectedPivot,
    focusParticipantId,
    customVectors,
    terrainMode,
    fogOfWar,
    matchupPartnerId,
    directorFollow,

    studioView,
    railOpen,
    tabHudOpen,
    cmdOpen,
    cmdTab,
    settingsOpen,
    shortcutsOpen,
    scoutOpen,
    scoutInitialQuery,
    directorToast,

    preferences,
    storageStats,
    evolution,
    evolutionLoading,
    batchAuditing,
    batchAuditProgress,

    auditing,
    auditError,

    frameAnalysis,
    frameAnalyzing,
    frameError,

    rules,
    config,
    chatMessages,
    chatBusy,
    lastToolCalls,

    refreshAll,
    refreshMatches,
    selectMatch,
    seekTo,
    togglePlay,
    setIsPlaying,
    setPlaybackSpeed,
    jumpToPivot,
    setFocusParticipantId,
    clearVectors,
    setTerrainMode,
    toggleTerrainMode,
    toggleFogOfWar,
    setMatchupPartnerId,
    toggleDirectorFollow,
    setStudioView,
    toggleStudioView,
    setRailOpen,
    toggleRail,
    setTabHudOpen,
    toggleTabHud,
    setCmdOpen,
    setCmdTab,
    openCmd,
    setSettingsOpen,
    setShortcutsOpen,
    toggleShortcuts,
    openScout,
    setScoutOpen,
    searchSummoner,
    loadScoutMatch,
    seekDirector,
    runSemanticAudit,
    runBatchAudit,
    inspectCurrentFrameWithAI,
    clearFrameAnalysis,
    saveRule,
    deleteRule,
    importRulesJson,
    distillRules,
    saveConfig,
    clearApiKey,
    testByok,
    savePreferences,
    refreshStorageStats,
    clearStorage,
    refreshEvolution,
    enableReplayCfg,
    sendChat,
    importMatchJson,
    importMatchFile,
    jumpToMatchMoment,
    shutdownEngine,
    dismissAuditError,
  };
}
