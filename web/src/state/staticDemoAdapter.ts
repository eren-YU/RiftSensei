/// <reference types="vite/client" />

import type {
  AppPreferences,
  ByokConfig,
  ByokConfigInput,
  ClientAction,
  DirectorCommand,
  DirectorResponse,
  EngineStatus,
  MatchDetail,
  RuleAuditMark,
  TacticalRule,
} from '../types/contracts';
import { formatClock } from '../utils/interp';

export const isStaticDemo: boolean = import.meta.env.VITE_STATIC_DEMO === 'true';

const DDRAGON_VERSION = '15.24.1';
const CDRAGON_MINIMAP_URL =
  'https://raw.communitydragon.org/latest/game/levels/map11/info/2dlevelminimap.png';
const STATIC_RULES_STORAGE_KEY = 'riftsensei.staticDemo.rules.v1';
const STATIC_BYOK_STORAGE_KEY = 'riftsensei.staticDemo.byok.v1';
const STATIC_PREFS_STORAGE_KEY = 'riftsensei.staticDemo.prefs.v1';
const STATIC_AUDITS_STORAGE_KEY = 'riftsensei.staticDemo.audits.v1';

export interface StaticRawByokConfig {
  provider: string;
  model: string;
  baseUrl: string;
  apiKey: string;
}

export const DEFAULT_PREFERENCES: AppPreferences = {
  defaultTerrainMode: 'terrain',
  defaultPreRollSec: 5,
  defaultReplaySpeed: 0.5,
  unspentGoldAlert: 1200,
  autoFocusNewMatch: true,
  showSandboxMatches: false,
  leagueInstallDir: '',
  gameCfgPath: '',
  replayFolderDir: '',
  historySyncLimit: 20,
  autoPostGameAudit: false,
  mainRole: '',
  coachNote: '',
  maxArchivedMatches: 200,
  openBrowserOnLaunch: true,
  launchAtLogin: false,
};

const PROVIDER_DEFAULTS: Record<string, { baseUrl: string; model: string }> = {
  gemini: {
    baseUrl: 'https://generativelanguage.googleapis.com',
    model: 'gemini-helium',
  },
  anthropic: {
    baseUrl: 'https://api.anthropic.com',
    model: 'claude-sonnet-4-20250514',
  },
  openai: {
    baseUrl: 'https://api.openai.com',
    model: 'gpt-4o',
  },
  deepseek: {
    baseUrl: 'https://api.deepseek.com',
    model: 'deepseek-v4.1-flash-1214',
  },
  ollama: {
    baseUrl: 'http://127.0.0.1:11434',
    model: 'qwen2.5:14b',
  },
};

function normalizeProviderName(provider: string): string {
  const p = provider.trim().toLowerCase();
  if (p === 'claude') return 'anthropic';
  return p;
}

function normalizeModelName(model: string): string {
  const m = model.trim();
  const compact = m.toLowerCase().replace(/\s+/g, '');
  if (compact === 'deepseek-v4.1flash-1214' || compact === 'deepseek-v4.1-flash-1214') {
    return 'deepseek-v4.1-flash-1214';
  }
  return m;
}

function maskStaticApiKey(key: string): string {
  const k = key.trim();
  if (!k) return '';
  if (k.length <= 4) return '****';
  if (k.length <= 8) return `****${k.slice(-2)}`;
  const last4 = k.slice(-4);
  if (k.startsWith('sk-')) return `sk-...${last4}`;
  return `***...${last4}`;
}

function toMaskedByokConfig(raw: StaticRawByokConfig): ByokConfig {
  const provider = normalizeProviderName(raw.provider) || 'deepseek';
  const trimmedKey = raw.apiKey.trim();
  return {
    provider,
    model: raw.model,
    baseUrl: raw.baseUrl,
    apiKeyMasked: maskStaticApiKey(trimmedKey),
    hasApiKey: provider === 'ollama' || Boolean(trimmedKey),
  };
}

function normalizePreferences(input: Partial<AppPreferences> | null | undefined): AppPreferences {
  const out: AppPreferences = {
    ...DEFAULT_PREFERENCES,
    ...(input ?? {}),
  };

  const mode = String(out.defaultTerrainMode ?? '').trim().toLowerCase();
  out.defaultTerrainMode = mode === 'wireframe' ? 'wireframe' : 'terrain';

  const preRoll = Number(out.defaultPreRollSec);
  if (
    !Number.isFinite(preRoll) ||
    preRoll < 0 ||
    preRoll > 15
  ) {
    out.defaultPreRollSec = DEFAULT_PREFERENCES.defaultPreRollSec;
  } else if (preRoll === 0) {
    out.defaultPreRollSec = DEFAULT_PREFERENCES.defaultPreRollSec;
  } else {
    out.defaultPreRollSec = preRoll;
  }

  const speed = Number(out.defaultReplaySpeed);
  out.defaultReplaySpeed = [0.25, 0.5, 1.0, 1.5, 2.0].includes(speed)
    ? speed
    : DEFAULT_PREFERENCES.defaultReplaySpeed;

  const goldAlert = Number(out.unspentGoldAlert);
  out.unspentGoldAlert =
    Number.isFinite(goldAlert) && goldAlert >= 600 && goldAlert <= 4000
      ? Math.round(goldAlert)
      : DEFAULT_PREFERENCES.unspentGoldAlert;

  const limit = Number(out.historySyncLimit);
  if (limit === 10 || limit === 20 || limit === 50) {
    out.historySyncLimit = limit;
  } else if (!Number.isFinite(limit) || limit <= 0) {
    out.historySyncLimit = DEFAULT_PREFERENCES.historySyncLimit;
  } else if (limit < 10) {
    out.historySyncLimit = 10;
  } else if (limit > 50) {
    out.historySyncLimit = 50;
  } else {
    out.historySyncLimit = Math.round(limit);
  }

  const rawRole = String(out.mainRole ?? '').trim().toUpperCase();
  if (rawRole === 'JG') {
    out.mainRole = 'JUNGLE';
  } else if (rawRole === 'MID') {
    out.mainRole = 'MIDDLE';
  } else if (rawRole === 'ADC' || rawRole === 'BOT') {
    out.mainRole = 'BOTTOM';
  } else if (rawRole === 'SUP' || rawRole === 'SUPPORT') {
    out.mainRole = 'UTILITY';
  } else if (['', 'TOP', 'JUNGLE', 'MIDDLE', 'BOTTOM', 'UTILITY'].includes(rawRole)) {
    out.mainRole = rawRole;
  } else {
    out.mainRole = '';
  }

  out.leagueInstallDir = String(out.leagueInstallDir ?? '').trim();
  out.gameCfgPath = String(out.gameCfgPath ?? '').trim();
  out.replayFolderDir = String(out.replayFolderDir ?? '').trim();
  out.coachNote = Array.from(String(out.coachNote ?? '').trim()).slice(0, 200).join('');

  const maxMatches = Number(out.maxArchivedMatches);
  if (!Number.isFinite(maxMatches) || maxMatches <= 0) {
    out.maxArchivedMatches = DEFAULT_PREFERENCES.maxArchivedMatches;
  } else if (maxMatches < 20) {
    out.maxArchivedMatches = 20;
  } else if (maxMatches > 1000) {
    out.maxArchivedMatches = 1000;
  } else {
    out.maxArchivedMatches = Math.round(maxMatches);
  }

  out.autoFocusNewMatch = Boolean(out.autoFocusNewMatch);
  out.showSandboxMatches = Boolean(out.showSandboxMatches);
  out.autoPostGameAudit = Boolean(out.autoPostGameAudit);
  out.openBrowserOnLaunch = Boolean(out.openBrowserOnLaunch);
  out.launchAtLogin = Boolean(out.launchAtLogin);

  return out;
}

const CHAMP_ASSET_RE = /^\/api\/assets\/champion\/([^/?#]+)\.png$/;
const ITEM_ASSET_RE = /^\/api\/assets\/item\/([^/?#]+)\.png$/;

/**
 * Resolves local Go engine `/api/assets/*` URLs to CDN URLs when built for
 * GitHub Pages static demo mode (`VITE_STATIC_DEMO=true`), and keeps paths
 * unchanged for the embedded single-binary engine.
 */
export function resolveAssetUrl(path: string): string {
  if (!isStaticDemo || !path) {
    return path;
  }
  const champMatch = CHAMP_ASSET_RE.exec(path);
  if (champMatch) {
    const key = encodeURIComponent(decodeURIComponent(champMatch[1]));
    return `https://ddragon.leagueoflegends.com/cdn/${DDRAGON_VERSION}/img/champion/${key}.png`;
  }
  const itemMatch = ITEM_ASSET_RE.exec(path);
  if (itemMatch) {
    const id = encodeURIComponent(decodeURIComponent(itemMatch[1]));
    return `https://ddragon.leagueoflegends.com/cdn/${DDRAGON_VERSION}/img/item/${id}.png`;
  }
  if (path === '/api/assets/map/rift.png') {
    return CDRAGON_MINIMAP_URL;
  }
  return path;
}

export const SEEDED_DEMO_RULES: TacticalRule[] = [
  {
    id: 'demo-rule-1',
    title: '巢虫前 45 秒必回城消费',
    content: '巢虫刷新前 45 秒内未花金币 >= 1200g 时，优先回城补装备再接团。',
    scope: '打野',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
  {
    id: 'demo-rule-2',
    title: '无线权禁接河蟹与入侵',
    content: '相邻双线被压塔时放弃河蟹争抢，转向反向半区安全刷野或反蹲。',
    scope: '全局',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
  {
    id: 'demo-rule-3',
    title: '敌方动上必换下半区资源',
    content: '敌方打野与上单露头抓上或动先锋时，立即控小龙或拔下路镀层止损。',
    scope: '全局',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
  {
    id: 'demo-rule-4',
    title: '先破法盾再交关键 R',
    content: '面对夜之锋刃或法术护盾技能时，先用小技能破盾再交锁定大招。',
    scope: '全局',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
  {
    id: 'demo-rule-5',
    title: '听牌龙前拒绝单人追残血',
    content: '听牌龙刷新前 60 秒优先抢河道视野，不脱离阵型追击残血辅助。',
    scope: '全局',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
  {
    id: 'demo-rule-6',
    title: '科加斯中期补双抗与移速',
    content: '26.23 科加斯层数收益调整后，先补铁板靴/水银靴与抗性装保证进场。',
    scope: 'Chogath',
    enabled: true,
    createdAt: '2026-12-01T00:00:00Z',
  },
];

type DemoModulePayload = MatchDetail[] | { matches?: MatchDetail[] };

const demoFixtureModules = import.meta.glob<DemoModulePayload>('../data/demoMatches.json', {
  import: 'default',
});

/**
 * Lazily loads `web/src/data/demoMatches.json` when present (bundled into
 * `dist-pages/` during `pnpm build:pages` without blocking `tsc` when absent).
 */
export async function loadStaticDemoMatches(): Promise<MatchDetail[]> {
  const keys = Object.keys(demoFixtureModules);
  if (keys.length === 0) {
    return [];
  }
  const mod = await demoFixtureModules[keys[0]]();
  if (Array.isArray(mod)) {
    return mod;
  }
  if (mod && Array.isArray(mod.matches)) {
    return mod.matches;
  }
  return [];
}

export function createStaticDemoStatus(
  archivedMatchCount: number,
  config: ByokConfig | null,
): EngineStatus {
  const effectiveConfig = config ?? createDefaultStaticConfig();
  return {
    mode: 'static_demo',
    lcuConnected: false,
    sgpServerId: 'STATIC_DEMO',
    summonerName: 'Demo',
    replayApiReady: false,
    replayCfgEnabled: false,
    byokConfigured: config ? config.provider === 'ollama' || Boolean(config.hasApiKey) : false,
    activeProvider: effectiveConfig.provider || 'deepseek',
    activeModel: effectiveConfig.model || 'deepseek-v4.1-flash-1214',
    lcuWatcherActive: false,
    archivedMatchCount,
    directorFollow: false,
    credentialSource: 'none',
    appSignature: 'riftsensei',
  };
}

export function loadStaticByokRaw(): StaticRawByokConfig {
  const fallback: StaticRawByokConfig = {
    provider: 'deepseek',
    model: 'deepseek-v4.1-flash-1214',
    baseUrl: 'https://api.deepseek.com',
    apiKey: '',
  };
  try {
    const raw = window.localStorage.getItem(STATIC_BYOK_STORAGE_KEY);
    if (!raw) {
      return fallback;
    }
    const parsed = JSON.parse(raw) as Partial<StaticRawByokConfig> | null;
    if (!parsed || typeof parsed !== 'object') {
      return fallback;
    }
    const normalizedProvider = normalizeProviderName(String(parsed.provider ?? ''));
    const provider = PROVIDER_DEFAULTS[normalizedProvider] ? normalizedProvider : fallback.provider;
    const defaults = PROVIDER_DEFAULTS[provider];
    const model = normalizeModelName(String(parsed.model ?? '')) || defaults.model;
    const baseUrl = String(parsed.baseUrl ?? '').trim() || defaults.baseUrl;
    const apiKey = typeof parsed.apiKey === 'string' ? parsed.apiKey.trim() : '';
    return { provider, model, baseUrl, apiKey };
  } catch {
    return fallback;
  }
}

export function saveStaticByokRaw(input: ByokConfigInput): ByokConfig {
  const current = loadStaticByokRaw();
  const requestedProvider = normalizeProviderName(input.provider || current.provider);
  const provider = PROVIDER_DEFAULTS[requestedProvider] ? requestedProvider : current.provider;
  const defaults = PROVIDER_DEFAULTS[provider] ?? PROVIDER_DEFAULTS.deepseek;
  const model = normalizeModelName(input.model || '') || defaults.model;
  const baseUrl = String(input.baseUrl ?? '').trim() || defaults.baseUrl;

  const rawKey = typeof input.apiKey === 'string' ? input.apiKey.trim() : '';
  let finalKey = '';
  if (rawKey === '__CLEAR__') {
    finalKey = '';
  } else if (rawKey !== '') {
    if (provider === current.provider && rawKey === maskStaticApiKey(current.apiKey)) {
      finalKey = current.apiKey;
    } else {
      finalKey = rawKey;
    }
  } else if (provider === current.provider) {
    finalKey = current.apiKey;
  } else {
    finalKey = '';
  }

  const next: StaticRawByokConfig = {
    provider,
    model,
    baseUrl,
    apiKey: finalKey,
  };
  try {
    window.localStorage.setItem(STATIC_BYOK_STORAGE_KEY, JSON.stringify(next));
  } catch {
    // Ignore storage quota or privacy-mode errors
  }
  return toMaskedByokConfig(next);
}

export function clearStaticByokKey(): ByokConfig {
  const current = loadStaticByokRaw();
  const next: StaticRawByokConfig = {
    ...current,
    apiKey: '',
  };
  try {
    window.localStorage.setItem(STATIC_BYOK_STORAGE_KEY, JSON.stringify(next));
  } catch {
    // Ignore storage quota or privacy-mode errors
  }
  return toMaskedByokConfig(next);
}

export function createDefaultStaticConfig(): ByokConfig {
  return toMaskedByokConfig(loadStaticByokRaw());
}

export function loadStaticPreferences(): AppPreferences {
  try {
    const raw = window.localStorage.getItem(STATIC_PREFS_STORAGE_KEY);
    if (!raw) {
      return { ...DEFAULT_PREFERENCES };
    }
    const parsed = JSON.parse(raw) as Partial<AppPreferences> | null;
    if (!parsed || typeof parsed !== 'object') {
      return { ...DEFAULT_PREFERENCES };
    }
    return normalizePreferences(parsed);
  } catch {
    return { ...DEFAULT_PREFERENCES };
  }
}

export function saveStaticPreferences(prefs: AppPreferences): AppPreferences {
  const normalized = normalizePreferences(prefs);
  try {
    window.localStorage.setItem(STATIC_PREFS_STORAGE_KEY, JSON.stringify(normalized));
  } catch {
    // Ignore storage quota or privacy-mode errors
  }
  return normalized;
}

export function loadStaticAudits(): Record<string, RuleAuditMark[]> {
  try {
    const raw = window.localStorage.getItem(STATIC_AUDITS_STORAGE_KEY);
    if (!raw) {
      return {};
    }
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {};
    }
    const out: Record<string, RuleAuditMark[]> = {};
    for (const [matchId, marks] of Object.entries(parsed as Record<string, unknown>)) {
      if (Array.isArray(marks)) {
        out[matchId] = marks as RuleAuditMark[];
      }
    }
    return out;
  } catch {
    return {};
  }
}

export function saveStaticMatchAudits(matchId: string, marks: RuleAuditMark[]): void {
  const id = matchId.trim();
  if (!id) return;
  const all = loadStaticAudits();
  all[id] = Array.isArray(marks) ? marks : [];
  try {
    window.localStorage.setItem(STATIC_AUDITS_STORAGE_KEY, JSON.stringify(all));
  } catch {
    // Ignore storage quota or privacy-mode errors
  }
}

export function clearStaticAudits(): void {
  try {
    window.localStorage.removeItem(STATIC_AUDITS_STORAGE_KEY);
  } catch {
    // Ignore storage errors
  }
}

export function loadStaticRules(): TacticalRule[] {
  try {
    const raw = window.localStorage.getItem(STATIC_RULES_STORAGE_KEY);
    if (!raw) {
      return SEEDED_DEMO_RULES;
    }
    const parsed = JSON.parse(raw) as unknown;
    if (Array.isArray(parsed)) {
      return parsed as TacticalRule[];
    }
  } catch {
    // Ignore storage quota or parse errors
  }
  return SEEDED_DEMO_RULES;
}

export function saveStaticRules(rules: TacticalRule[]): void {
  try {
    window.localStorage.setItem(STATIC_RULES_STORAGE_KEY, JSON.stringify(rules));
  } catch {
    // Ignore storage quota errors
  }
}

export function simulateStaticDirector(cmd: DirectorCommand): DirectorResponse {
  const seekedToSec = Math.max(0, cmd.timestampSec - (cmd.preRollSec || 0));
  const speed = Math.max(0.25, Math.min(2, cmd.speed || 0.5));
  return {
    ok: true,
    mode: 'sandbox_sim',
    seekedToSec,
    speed,
    cameraX: cmd.cameraX ?? 0,
    cameraY: cmd.cameraY ?? 0,
    messageCn: `在线演示 · 已跳转 ${formatClock(seekedToSec)} (${speed}×)`,
  };
}

export interface StaticDemoChatOutput {
  replyMarkdown: string;
  clientActions: ClientAction[];
  toolCallsExecuted: string[];
  reasoningText: string;
}

export function buildStaticDemoChat(
  userText: string,
  match: MatchDetail | null,
): StaticDemoChatOutput {
  const timeMatch = /(\d{1,2}):(\d{2})/.exec(userText);
  if (timeMatch) {
    const targetSec = Number(timeMatch[1]) * 60 + Number(timeMatch[2]);
    const clamped = match
      ? Math.max(0, Math.min(match.summary.durationSec, targetSec))
      : Math.max(0, targetSec);
    return {
      reasoningText: '检测到时间戳指令，直接同步本地演示画布时间轴。',
      toolCallsExecuted: ['seek_replay_director'],
      clientActions: [{ type: 'SEEK_TIMELINE', timestampSec: clamped, speed: 0.5 }],
      replyMarkdown: `已将演示画布跳转至 **[${formatClock(clamped)}]**（\`0.5×\`）。\n\n当前为 GitHub Pages 零后端演示模式；下载单文件引擎并连接本地客户端或配置 BYOK 密钥后，可启用完整 **流式 AI 解帧、工具调用与 127.0.0.1:2999 真实 3D 导播**。`,
    };
  }

  if (match && match.pivots.length > 0) {
    const lines = match.pivots.map((p) => {
      const sign = p.deltaWp >= 0 ? '+' : '';
      return `- **[${formatClock(p.timestampSec)}]** ${p.headlineCn}（\`${sign}${p.deltaWp.toFixed(1)}%\`）`;
    });
    return {
      reasoningText: '静态演示模式下不伪造大模型推理，直接汇总本局已计算的三大转折点。',
      toolCallsExecuted: [],
      clientActions: [],
      replyMarkdown: `当前为 **在线静态演示模式**（无后端 LLM）。本局预设关键转折点可直接点击跳转：\n\n${lines.join('\n')}\n\n如需真实流式战术拷问、\`F\` 键实时解帧或 \`R\` 键纯语义审片，请下载桌面单文件二进制并在 \`⌘,\` 配置 BYOK 密钥。`,
    };
  }

  return {
    reasoningText: '',
    toolCallsExecuted: [],
    clientActions: [],
    replyMarkdown:
      '当前为 **在线静态演示模式**（零后端）。点击任意 `[mm:ss]` 或按 `1`/`2`/`3` 可浏览预设战局；下载桌面单文件引擎并配置 BYOK 密钥即可解锁真实流式 AI 教练。',
  };
}
