import type {
  AppPreferences,
  ByokTestResponse,
  ChatRequest,
  ChatStreamEvent,
  ClientAction,
  DeliberatePracticeBrief,
  DirectorCommand,
  DirectorResponse,
  EvolutionDeathPoint,
  EvolutionMatchTrend,
  EvolutionRuleStat,
  EvolutionSummary,
  EvolutionViolationRef,
  FrameAnalysisRequest,
  FrameAnalysisResponse,
  MatchDetail,
  ParticipantSample,
  RuleAuditMark,
  TacticalRule,
  TacticalVector,
  TimelineSample,
} from '../types/contracts';
import { formatClock } from '../utils/interp';
import type { StaticRawByokConfig } from './staticDemoAdapter';

const ANTHROPIC_VERSION = '2023-06-01';
const MAX_TOOL_ROUNDS = 4;
const MAX_ERROR_BYTES = 240;
const TIMESTAMP_RE = /(?:\[|\b)(\d{1,2}):([0-5]\d)(?:\]|\b)/;

const ERR_BYOK_NOT_CONFIGURED =
  '未配置 BYOK 模型密钥，请按 ⌘, 配置 Gemini / Claude / OpenAI / DeepSeek / Ollama';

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
    model: 'deepseek-chat',
  },
  ollama: {
    baseUrl: 'http://127.0.0.1:11434',
    model: 'qwen2.5:14b',
  },
};

interface ToolDef {
  name: string;
  description: string;
  parameters: Record<string, unknown>;
}

interface ToolCall {
  id: string;
  name: string;
  args: Record<string, unknown>;
  thoughtSignature?: string;
}

interface ToolResult {
  callId: string;
  name: string;
  content: string;
}

interface LLMMessage {
  role: 'user' | 'assistant' | 'tool';
  text?: string;
  toolCalls?: ToolCall[];
  toolResults?: ToolResult[];
}

interface LLMRequest {
  systemPrompt?: string;
  messages: LLMMessage[];
  tools?: ToolDef[];
  temperature?: number;
  maxTokens?: number;
  jsonMode?: boolean;
}

interface LLMResponse {
  text: string;
  reasoning: string;
  toolCalls: ToolCall[];
  model: string;
}

const CHAT_TOOLS: ToolDef[] = [
  {
    name: 'inspect_timeline_window',
    description: '检查指定对局时间窗口内的压缩站位、未花金币、经济差、关键事件与拐点。',
    parameters: {
      type: 'object',
      properties: {
        matchId: {
          type: 'string',
          description: '对局 ID，留空则使用当前打开的对局',
        },
        startSec: {
          type: 'number',
          description: '窗口起始秒数',
        },
        endSec: {
          type: 'number',
          description: '窗口结束秒数',
        },
      },
      required: ['startSec', 'endSec'],
    },
  },
  {
    name: 'seek_replay_director',
    description: '驱动画布与官方 3D 回放导播跳转到指定时间戳与倍速。',
    parameters: {
      type: 'object',
      properties: {
        matchId: {
          type: 'string',
          description: '对局 ID，留空则使用当前打开的对局',
        },
        timestampSec: {
          type: 'number',
          description: '目标时间戳（秒）',
        },
        speed: {
          type: 'number',
          description: '回放倍速，推荐 0.5 或 1.0',
        },
        labelCn: {
          type: 'string',
          description: '简短中文跳转说明（<= 16 字）',
        },
      },
      required: ['timestampSec'],
    },
  },
  {
    name: 'list_tactical_rules',
    description: '读取用户当前保存的全部私人自然语言战术信条。',
    parameters: {
      type: 'object',
      properties: {},
    },
  },
  {
    name: 'save_tactical_rule',
    description: '将提炼出的战术结论持久化保存为用户的新私人信条。',
    parameters: {
      type: 'object',
      properties: {
        title: {
          type: 'string',
          description: '简短标题（<= 12 字）',
        },
        content: {
          type: 'string',
          description: '一句可直接执行的自然语言信条',
        },
        scope: {
          type: 'string',
          description: '适用范围，如 全局 / 打野 / 科加斯',
        },
      },
      required: ['title', 'content'],
    },
  },
  {
    name: 'get_pool_summary',
    description: '统计当前已加载对局的胜负场次、胜率与常用英雄表现。',
    parameters: {
      type: 'object',
      properties: {},
    },
  },
  {
    name: 'draw_tactical_vectors',
    description:
      '在 2D 召唤师峡谷舞台上直接绘制 1 到 3 条战术走位矢量箭头（0..15000 坐标，optimal 为翠绿建议线，actual 为绯红实际错误线）。',
    parameters: {
      type: 'object',
      properties: {
        captionCn: {
          type: 'string',
          description: '舞台顶部简短战术标题（<= 20 字）',
        },
        vectors: {
          type: 'array',
          description: '1 到 3 条矢量箭头',
          items: {
            type: 'object',
            properties: {
              fromX: { type: 'number' },
              fromY: { type: 'number' },
              toX: { type: 'number' },
              toY: { type: 'number' },
              kind: { type: 'string', description: 'optimal 或 actual' },
              labelCn: { type: 'string', description: '<= 10 字标签' },
            },
            required: ['fromX', 'fromY', 'toX', 'toY', 'kind'],
          },
        },
      },
      required: ['vectors'],
    },
  },
];

let toolCallSeq = 0;

function nextCallId(prefix: string): string {
  toolCallSeq += 1;
  return `${prefix}-${toolCallSeq}`;
}

function normalizeProvider(provider: string): string {
  const p = provider.trim().toLowerCase();
  return p === 'claude' ? 'anthropic' : p;
}

function normalizeModelAlias(_provider: string, model: string): string {
  const m = model.trim();
  const compact = m.toLowerCase().replace(/\s+/g, '');
  if (compact === 'deepseek-v4.1flash-1214' || compact === 'deepseek-v4.1-flash-1214') {
    return 'deepseek-v4.1-flash-1214';
  }
  return m;
}

function normalizeConfig(cfg: StaticRawByokConfig): StaticRawByokConfig {
  const provider = normalizeProvider(cfg.provider);
  const defaults = PROVIDER_DEFAULTS[provider];
  const rawModel = cfg.model.trim();
  const rawBaseUrl = cfg.baseUrl.trim();
  const apiKey = cfg.apiKey.trim();
  if (!defaults) {
    return { provider, model: rawModel, baseUrl: rawBaseUrl, apiKey };
  }
  const model = normalizeModelAlias(provider, rawModel || defaults.model);
  const baseUrl = rawBaseUrl || defaults.baseUrl;
  return { provider, model, baseUrl, apiKey };
}

export function isBrowserByokReady(raw: { provider: string; apiKey: string }): boolean {
  return normalizeProvider(raw.provider) === 'ollama' || raw.apiKey.trim().length > 0;
}

function truncateRunes(s: string, max: number): string {
  const chars = Array.from(s);
  if (chars.length <= max) return s;
  return chars.slice(0, max).join('');
}

function truncateTextBytes(s: string, maxBytes: number): string {
  const encoder = new TextEncoder();
  if (encoder.encode(s).length <= maxBytes) return s;
  let total = 0;
  let out = '';
  for (const ch of s) {
    const n = encoder.encode(ch).length;
    if (total + n > maxBytes) break;
    out += ch;
    total += n;
  }
  return `${out}...`;
}

function redactSecret(msg: string, secret: string): string {
  const s = secret.trim();
  if (s.length >= 6) {
    return msg.split(s).join('***');
  }
  return msg;
}

function clampCoord(v: number): number {
  if (!Number.isFinite(v) || v < 0) return 0;
  if (v > 15000) return 15000;
  return Math.round(v);
}

function sanitizeVectors(input: unknown, maxCount: number): TacticalVector[] {
  if (!Array.isArray(input) || input.length === 0) return [];
  const limit = maxCount > 0 ? Math.min(input.length, maxCount) : input.length;
  const out: TacticalVector[] = [];
  for (let i = 0; i < limit; i += 1) {
    const item = input[i];
    if (!item || typeof item !== 'object') continue;
    const v = item as Record<string, unknown>;
    const rawKind = String(v.kind ?? '').trim().toLowerCase();
    const kind: 'actual' | 'optimal' = rawKind === 'actual' ? 'actual' : 'optimal';
    out.push({
      fromX: clampCoord(Number(v.fromX)),
      fromY: clampCoord(Number(v.fromY)),
      toX: clampCoord(Number(v.toX)),
      toY: clampCoord(Number(v.toY)),
      kind,
      labelCn: truncateRunes(String(v.labelCn ?? '').trim(), 12),
    });
  }
  return out;
}

function formatCorsOrError(err: unknown, apiKey: string): string {
  if (err instanceof DOMException && err.name === 'AbortError') {
    return '对话已取消';
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return '对话已取消';
  }
  if (err instanceof TypeError) {
    return '浏览器直连被目标端点拦截（可能未开启 CORS 或网络不可达）。建议改用支持 CORS 的 Gemini / OpenAI / DeepSeek、为本地 Ollama 配置 OLLAMA_ORIGINS，或使用 RiftSensei 桌面单文件引擎。';
  }
  const message = err instanceof Error ? err.message : String(err);
  return redactSecret(message, apiKey);
}

function extractApiError(rawBody: string): string {
  try {
    const parsed = JSON.parse(rawBody) as { error?: unknown };
    if (parsed && parsed.error !== undefined && parsed.error !== null) {
      if (typeof parsed.error === 'string' && parsed.error.trim()) {
        return truncateTextBytes(parsed.error.trim(), MAX_ERROR_BYTES);
      }
      if (typeof parsed.error === 'object') {
        const errObj = parsed.error as Record<string, unknown>;
        if (typeof errObj.message === 'string' && errObj.message.trim()) {
          return truncateTextBytes(errObj.message.trim(), MAX_ERROR_BYTES);
        }
      }
    }
  } catch {
    // Fall through to raw text
  }
  return truncateTextBytes(rawBody.trim(), MAX_ERROR_BYTES);
}

function extractJsonPayload(raw: string): string {
  let s = raw.trim();
  const fenceStart = s.indexOf('```');
  if (fenceStart !== -1) {
    let rest = s.slice(fenceStart + 3);
    const nl = rest.indexOf('\n');
    if (nl !== -1) {
      rest = rest.slice(nl + 1);
    }
    const fenceEnd = rest.indexOf('```');
    if (fenceEnd !== -1) {
      s = rest.slice(0, fenceEnd).trim();
    }
  }
  const objStart = s.indexOf('{');
  const arrStart = s.indexOf('[');
  if (objStart === -1 && arrStart === -1) return '';
  if (objStart !== -1 && (arrStart === -1 || objStart < arrStart)) {
    const end = s.lastIndexOf('}');
    if (end > objStart) return s.slice(objStart, end + 1);
    return '';
  }
  const end = s.lastIndexOf(']');
  if (end > arrStart) return s.slice(arrStart, end + 1);
  return '';
}

function formatCoachPrefPrompt(prefs: AppPreferences): string {
  const role = String(prefs.mainRole ?? '').trim();
  const note = String(prefs.coachNote ?? '').trim();
  if (!role && !note) return '';
  const parts: string[] = [];
  if (role) parts.push(`主玩位置=${role}`);
  if (note) parts.push(`个人关注重点=${note}`);
  return `\n玩家个人档案参考：${parts.join('；')}`;
}

function nearestSample(samples: TimelineSample[], ts: number): TimelineSample | null {
  if (!samples || samples.length === 0) return null;
  let best = samples[0];
  let bestDiff = Math.abs(best.timestampSec - ts);
  for (let i = 1; i < samples.length; i += 1) {
    const d = Math.abs(samples[i].timestampSec - ts);
    if (d < bestDiff) {
      best = samples[i];
      bestDiff = d;
    }
  }
  return best;
}

function findParticipantSample(
  list: ParticipantSample[],
  pid: number,
): ParticipantSample | null {
  for (let i = 0; i < list.length; i += 1) {
    if (list[i].participantId === pid) return list[i];
  }
  return null;
}

function downsampleTimeline(samples: TimelineSample[], maxCount: number): TimelineSample[] {
  if (samples.length <= maxCount || maxCount <= 1) return samples;
  const out: TimelineSample[] = [];
  const lastIdx = samples.length - 1;
  for (let i = 0; i < maxCount; i += 1) {
    const idx = Math.floor((i * lastIdx) / (maxCount - 1));
    out.push(samples[idx]);
  }
  return out;
}

function formatSigned(n: number, decimals = 0): string {
  const rounded = decimals > 0 ? Number(n.toFixed(decimals)) : Math.round(n);
  const sign = rounded >= 0 ? '+' : '';
  return decimals > 0 ? `${sign}${rounded.toFixed(decimals)}` : `${sign}${rounded}`;
}

function geminiEndpoint(baseUrl: string, model: string): string {
  const b = baseUrl.trim().replace(/\/+$/, '').replace(/\/v1beta$/, '');
  const m = model.trim().replace(/^models\//, '');
  return `${b}/v1beta/models/${encodeURIComponent(m)}:generateContent`;
}

function anthropicEndpoint(baseUrl: string): string {
  const b = baseUrl.trim().replace(/\/+$/, '').replace(/\/v1$/, '');
  return `${b}/v1/messages`;
}

function openaiEndpoint(baseUrl: string): string {
  const b = baseUrl.trim().replace(/\/+$/, '');
  if (b.endsWith('/chat/completions')) return b;
  if (b.endsWith('/v1')) return `${b}/chat/completions`;
  return `${b}/v1/chat/completions`;
}

function toGeminiSchema(input: Record<string, unknown> | undefined): Record<string, unknown> {
  if (!input || Object.keys(input).length === 0) {
    return { type: 'OBJECT', properties: {} };
  }
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(input)) {
    if (k === 'type' && typeof v === 'string') {
      out[k] = v.toUpperCase();
    } else if (k === 'properties' && v && typeof v === 'object' && !Array.isArray(v)) {
      const converted: Record<string, unknown> = {};
      for (const [pk, pv] of Object.entries(v as Record<string, unknown>)) {
        if (pv && typeof pv === 'object' && !Array.isArray(pv)) {
          converted[pk] = toGeminiSchema(pv as Record<string, unknown>);
        } else {
          converted[pk] = pv;
        }
      }
      out[k] = converted;
    } else if (k === 'items' && v && typeof v === 'object' && !Array.isArray(v)) {
      out[k] = toGeminiSchema(v as Record<string, unknown>);
    } else {
      out[k] = v;
    }
  }
  return out;
}

function parseJsonObjectOrWrap(s: string): Record<string, unknown> {
  try {
    const parsed = JSON.parse(s) as unknown;
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
    return { result: parsed };
  } catch {
    return { result: s };
  }
}

function flattenContent(v: unknown): string {
  if (typeof v === 'string') return v;
  if (Array.isArray(v)) {
    let out = '';
    for (const item of v) {
      if (item && typeof item === 'object') {
        const text = (item as Record<string, unknown>).text;
        if (typeof text === 'string') out += text;
      }
    }
    return out;
  }
  return '';
}

function buildAbortSignal(parent?: AbortSignal, timeoutMs = 45000): {
  signal: AbortSignal;
  cleanup: () => void;
} {
  const controller = new AbortController();
  const timer = timeoutMs > 0 ? window.setTimeout(() => controller.abort(), timeoutMs) : undefined;
  const onParentAbort = () => controller.abort();
  if (parent) {
    if (parent.aborted) {
      controller.abort();
    } else {
      parent.addEventListener('abort', onParentAbort, { once: true });
    }
  }
  return {
    signal: controller.signal,
    cleanup: () => {
      if (timer !== undefined) window.clearTimeout(timer);
      if (parent) parent.removeEventListener('abort', onParentAbort);
    },
  };
}

async function postJson(
  url: string,
  headers: Record<string, string>,
  body: unknown,
  parentSignal?: AbortSignal,
  timeoutMs = 45000,
): Promise<string> {
  const { signal, cleanup } = buildAbortSignal(parentSignal, timeoutMs);
  try {
    const resp = await fetch(url, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...headers,
      },
      body: JSON.stringify(body),
      signal,
    });
    const text = await resp.text();
    if (!resp.ok) {
      const msg = extractApiError(text) || resp.statusText || `HTTP ${resp.status}`;
      throw new Error(`HTTP ${resp.status}: ${msg}`);
    }
    return text;
  } finally {
    cleanup();
  }
}

async function callGemini(
  cfg: StaticRawByokConfig,
  req: LLMRequest,
  signal?: AbortSignal,
  timeoutMs = 45000,
): Promise<LLMResponse> {
  const endpoint = geminiEndpoint(cfg.baseUrl, cfg.model);
  const contents: Array<Record<string, unknown>> = [];

  for (const m of req.messages) {
    if (m.role === 'assistant') {
      const parts: Array<Record<string, unknown>> = [];
      if (m.text) {
        parts.push({ text: m.text });
      }
      for (const tc of m.toolCalls ?? []) {
        const part: Record<string, unknown> = {
          functionCall: {
            name: tc.name,
            args: tc.args ?? {},
          },
        };
        if (tc.thoughtSignature) {
          part.thoughtSignature = tc.thoughtSignature;
        }
        parts.push(part);
      }
      if (parts.length > 0) {
        contents.push({ role: 'model', parts });
      }
    } else if (m.role === 'tool') {
      const parts: Array<Record<string, unknown>> = [];
      for (const tr of m.toolResults ?? []) {
        parts.push({
          functionResponse: {
            name: tr.name,
            response: parseJsonObjectOrWrap(tr.content),
          },
        });
      }
      if (parts.length > 0) {
        contents.push({ role: 'user', parts });
      }
    } else {
      contents.push({ role: 'user', parts: [{ text: m.text ?? '' }] });
    }
  }

  const body: Record<string, unknown> = { contents };
  if (req.systemPrompt?.trim()) {
    body.systemInstruction = { parts: [{ text: req.systemPrompt }] };
  }
  if (req.tools && req.tools.length > 0) {
    body.tools = [
      {
        functionDeclarations: req.tools.map((t) => ({
          name: t.name,
          description: t.description,
          parameters: toGeminiSchema(t.parameters),
        })),
      },
    ];
  }
  const genCfg: Record<string, unknown> = {
    maxOutputTokens: req.maxTokens ?? 2048,
  };
  if (req.temperature !== undefined) {
    genCfg.temperature = req.temperature;
  }
  if (req.jsonMode && (!req.tools || req.tools.length === 0)) {
    genCfg.responseMimeType = 'application/json';
  }
  body.generationConfig = genCfg;

  const rawText = await postJson(
    endpoint,
    { 'x-goog-api-key': cfg.apiKey },
    body,
    signal,
    timeoutMs,
  );
  let parsed: {
    candidates?: Array<{
      content?: {
        parts?: Array<{
          text?: string;
          thought?: boolean;
          thoughtSignature?: string;
          functionCall?: { name?: string; args?: Record<string, unknown> };
        }>;
      };
    }>;
    modelVersion?: string;
  };
  try {
    parsed = JSON.parse(rawText) as typeof parsed;
  } catch (err) {
    throw new Error(`解析 Gemini 响应失败: ${err instanceof Error ? err.message : String(err)}`);
  }

  const textParts: string[] = [];
  const reasonParts: string[] = [];
  const toolCalls: ToolCall[] = [];
  const parts = parsed.candidates?.[0]?.content?.parts ?? [];
  for (const p of parts) {
    if (p.text) {
      if (p.thought) {
        reasonParts.push(p.text);
      } else {
        textParts.push(p.text);
      }
    }
    if (p.functionCall?.name) {
      toolCalls.push({
        id: nextCallId('gem'),
        name: p.functionCall.name,
        args: p.functionCall.args ?? {},
        thoughtSignature: p.thoughtSignature,
      });
    }
  }

  return {
    text: textParts.join(''),
    reasoning: reasonParts.join(''),
    toolCalls,
    model: parsed.modelVersion || cfg.model,
  };
}

async function callAnthropic(
  cfg: StaticRawByokConfig,
  req: LLMRequest,
  signal?: AbortSignal,
  timeoutMs = 45000,
): Promise<LLMResponse> {
  const endpoint = anthropicEndpoint(cfg.baseUrl);
  const messages: Array<Record<string, unknown>> = [];

  for (const m of req.messages) {
    if (m.role === 'assistant') {
      const blocks: Array<Record<string, unknown>> = [];
      if (m.text) {
        blocks.push({ type: 'text', text: m.text });
      }
      for (const tc of m.toolCalls ?? []) {
        blocks.push({
          type: 'tool_use',
          id: tc.id,
          name: tc.name,
          input: tc.args ?? {},
        });
      }
      if (blocks.length > 0) {
        messages.push({ role: 'assistant', content: blocks });
      }
    } else if (m.role === 'tool') {
      const blocks: Array<Record<string, unknown>> = [];
      for (const tr of m.toolResults ?? []) {
        blocks.push({
          type: 'tool_result',
          tool_use_id: tr.callId,
          content: tr.content,
        });
      }
      if (blocks.length > 0) {
        messages.push({ role: 'user', content: blocks });
      }
    } else {
      messages.push({ role: 'user', content: m.text ?? '' });
    }
  }

  const body: Record<string, unknown> = {
    model: cfg.model,
    max_tokens: req.maxTokens ?? 2048,
    messages,
  };
  if (req.systemPrompt?.trim()) {
    body.system = req.systemPrompt;
  }
  if (req.temperature !== undefined) {
    body.temperature = req.temperature;
  }
  if (req.tools && req.tools.length > 0) {
    body.tools = req.tools.map((t) => ({
      name: t.name,
      description: t.description,
      input_schema: t.parameters ?? { type: 'object', properties: {} },
    }));
  }

  const rawText = await postJson(
    endpoint,
    {
      'x-api-key': cfg.apiKey,
      'anthropic-version': ANTHROPIC_VERSION,
      'anthropic-dangerous-direct-browser-access': 'true',
    },
    body,
    signal,
    timeoutMs,
  );
  let parsed: {
    model?: string;
    content?: Array<{
      type?: string;
      text?: string;
      thinking?: string;
      id?: string;
      name?: string;
      input?: Record<string, unknown>;
    }>;
  };
  try {
    parsed = JSON.parse(rawText) as typeof parsed;
  } catch (err) {
    throw new Error(`解析 Claude 响应失败: ${err instanceof Error ? err.message : String(err)}`);
  }

  const textParts: string[] = [];
  const reasonParts: string[] = [];
  const toolCalls: ToolCall[] = [];
  for (const block of parsed.content ?? []) {
    if (block.type === 'text' && block.text) {
      textParts.push(block.text);
    } else if (block.type === 'thinking' && block.thinking) {
      reasonParts.push(block.thinking);
    } else if (block.type === 'tool_use' && block.name) {
      toolCalls.push({
        id: block.id || nextCallId('ant'),
        name: block.name,
        args: block.input ?? {},
      });
    }
  }

  return {
    text: textParts.join(''),
    reasoning: reasonParts.join(''),
    toolCalls,
    model: parsed.model || cfg.model,
  };
}

function buildOpenAICompatBody(
  cfg: StaticRawByokConfig,
  req: LLMRequest,
  stream: boolean,
): Record<string, unknown> {
  const messages: Array<Record<string, unknown>> = [];
  if (req.systemPrompt?.trim()) {
    messages.push({ role: 'system', content: req.systemPrompt });
  }
  for (const m of req.messages) {
    if (m.role === 'assistant') {
      const msg: Record<string, unknown> = {
        role: 'assistant',
        content: m.text ? m.text : (m.toolCalls?.length ?? 0) > 0 ? null : '',
      };
      if (m.toolCalls && m.toolCalls.length > 0) {
        msg.tool_calls = m.toolCalls.map((tc) => ({
          id: tc.id,
          type: 'function',
          function: {
            name: tc.name,
            arguments: JSON.stringify(tc.args ?? {}),
          },
        }));
      }
      messages.push(msg);
    } else if (m.role === 'tool') {
      for (const tr of m.toolResults ?? []) {
        messages.push({
          role: 'tool',
          tool_call_id: tr.callId,
          content: tr.content,
        });
      }
    } else {
      messages.push({ role: 'user', content: m.text ?? '' });
    }
  }

  const body: Record<string, unknown> = {
    model: cfg.model,
    messages,
    max_tokens: req.maxTokens ?? 2048,
  };
  if (stream) {
    body.stream = true;
  }
  if (req.temperature !== undefined) {
    body.temperature = req.temperature;
  }
  if (req.tools && req.tools.length > 0) {
    body.tools = req.tools.map((t) => ({
      type: 'function',
      function: {
        name: t.name,
        description: t.description,
        parameters: t.parameters ?? { type: 'object', properties: {} },
      },
    }));
  } else if (req.jsonMode && (cfg.provider === 'openai' || cfg.provider === 'deepseek')) {
    body.response_format = { type: 'json_object' };
  }
  return body;
}

function parseOpenAIJsonResponse(rawText: string, fallbackModel: string): LLMResponse {
  let parsed: {
    model?: string;
    choices?: Array<{
      message?: {
        content?: unknown;
        reasoning_content?: string;
        reasoning?: string;
        tool_calls?: Array<{
          id?: string;
          function?: { name?: string; arguments?: string };
        }>;
      };
    }>;
  };
  try {
    parsed = JSON.parse(rawText) as typeof parsed;
  } catch (err) {
    throw new Error(`解析模型响应失败: ${err instanceof Error ? err.message : String(err)}`);
  }

  const msg = parsed.choices?.[0]?.message;
  const text = flattenContent(msg?.content);
  const reasoning = msg?.reasoning_content || msg?.reasoning || '';
  const toolCalls: ToolCall[] = [];
  for (const tc of msg?.tool_calls ?? []) {
    const fnName = tc.function?.name;
    if (!fnName) continue;
    let args: Record<string, unknown> = {};
    const rawArgs = tc.function?.arguments?.trim();
    if (rawArgs) {
      try {
        const parsedArgs = JSON.parse(rawArgs) as unknown;
        if (parsedArgs && typeof parsedArgs === 'object' && !Array.isArray(parsedArgs)) {
          args = parsedArgs as Record<string, unknown>;
        }
      } catch {
        args = {};
      }
    }
    toolCalls.push({
      id: tc.id || nextCallId('oai'),
      name: fnName,
      args,
    });
  }

  return {
    text,
    reasoning,
    toolCalls,
    model: parsed.model || fallbackModel,
  };
}

async function callOpenAICompat(
  cfg: StaticRawByokConfig,
  req: LLMRequest,
  signal?: AbortSignal,
  timeoutMs = 45000,
): Promise<LLMResponse> {
  const endpoint = openaiEndpoint(cfg.baseUrl);
  const body = buildOpenAICompatBody(cfg, req, false);
  const headers: Record<string, string> = {};
  if (cfg.apiKey) {
    headers.Authorization = `Bearer ${cfg.apiKey}`;
  }
  const rawText = await postJson(endpoint, headers, body, signal, timeoutMs);
  return parseOpenAIJsonResponse(rawText, cfg.model);
}

interface PartialToolCall {
  id: string;
  name: string;
  args: string;
}

async function callOpenAICompatStream(
  cfg: StaticRawByokConfig,
  req: LLMRequest,
  onChunk: (kind: 'thinking' | 'delta', text: string) => Promise<void> | void,
  parentSignal?: AbortSignal,
): Promise<LLMResponse> {
  const endpoint = openaiEndpoint(cfg.baseUrl);
  const body = buildOpenAICompatBody(cfg, req, true);
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  };
  if (cfg.apiKey) {
    headers.Authorization = `Bearer ${cfg.apiKey}`;
  }

  const resp = await fetch(endpoint, {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
    signal: parentSignal,
  });

  if (!resp.ok) {
    const errBody = await resp.text();
    const msg = extractApiError(errBody) || resp.statusText || `HTTP ${resp.status}`;
    throw new Error(`HTTP ${resp.status}: ${msg}`);
  }

  const contentType = (resp.headers.get('content-type') || '').toLowerCase();
  if (contentType.includes('application/json') || !resp.body) {
    const jsonText = await resp.text();
    const parsed = parseOpenAIJsonResponse(jsonText, cfg.model);
    if (parsed.reasoning) {
      await onChunk('thinking', parsed.reasoning);
    }
    if (parsed.text) {
      await onChunk('delta', parsed.text);
    }
    return parsed;
  }

  const reader = resp.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let textOut = '';
  let reasoningOut = '';
  let model = cfg.model;
  let sawSseData = false;
  let fullRaw = '';
  const partials = new Map<number, PartialToolCall>();

  const processLine = async (line: string): Promise<boolean> => {
    const trimmed = line.trim();
    if (!trimmed.startsWith('data:')) {
      return false;
    }
    sawSseData = true;
    const data = trimmed.slice(5).trim();
    if (!data) return false;
    if (data === '[DONE]') return true;

    let chunk: {
      model?: string;
      error?: unknown;
      choices?: Array<{
        delta?: {
          content?: string;
          reasoning_content?: string;
          reasoning?: string;
          tool_calls?: Array<{
            index?: number;
            id?: string;
            function?: { name?: string; arguments?: string };
          }>;
        };
      }>;
    };
    try {
      chunk = JSON.parse(data) as typeof chunk;
    } catch {
      return false;
    }
    if (chunk.error !== undefined && chunk.error !== null) {
      throw new Error(extractApiError(data));
    }
    if (chunk.model) {
      model = chunk.model;
    }
    const delta = chunk.choices?.[0]?.delta;
    if (!delta) return false;
    const reasoning = delta.reasoning_content || delta.reasoning || '';
    if (reasoning) {
      reasoningOut += reasoning;
      await onChunk('thinking', reasoning);
    }
    if (delta.content) {
      textOut += delta.content;
      await onChunk('delta', delta.content);
    }
    for (const tc of delta.tool_calls ?? []) {
      const idx = typeof tc.index === 'number' ? tc.index : 0;
      const existing = partials.get(idx) ?? { id: '', name: '', args: '' };
      if (tc.id) existing.id = tc.id;
      if (tc.function?.name) existing.name += tc.function.name;
      if (tc.function?.arguments) existing.args += tc.function.arguments;
      partials.set(idx, existing);
    }
    return false;
  };

  let done = false;
  while (!done) {
    const { value, done: streamDone } = await reader.read();
    if (streamDone) break;
    const piece = decoder.decode(value, { stream: true });
    if (!sawSseData) {
      fullRaw += piece;
    }
    buffer += piece;
    const lines = buffer.split('\n');
    buffer = lines.pop() ?? '';
    for (const line of lines) {
      if (await processLine(line)) {
        done = true;
        break;
      }
    }
  }
  if (!done && buffer.trim()) {
    await processLine(buffer);
  }

  // Fallback for proxies/servers that return plain JSON even when stream=true was requested.
  if (!sawSseData && fullRaw.trim().startsWith('{')) {
    const parsed = parseOpenAIJsonResponse(fullRaw, cfg.model);
    if (parsed.reasoning) {
      await onChunk('thinking', parsed.reasoning);
    }
    if (parsed.text) {
      await onChunk('delta', parsed.text);
    }
    return parsed;
  }

  const sortedIndices = Array.from(partials.keys()).sort((a, b) => a - b);
  const toolCalls: ToolCall[] = [];
  for (const idx of sortedIndices) {
    const pt = partials.get(idx);
    if (!pt || !pt.name) continue;
    let args: Record<string, unknown> = {};
    const rawArgs = pt.args.trim();
    if (rawArgs) {
      try {
        const parsedArgs = JSON.parse(rawArgs) as unknown;
        if (parsedArgs && typeof parsedArgs === 'object' && !Array.isArray(parsedArgs)) {
          args = parsedArgs as Record<string, unknown>;
        }
      } catch {
        args = {};
      }
    }
    toolCalls.push({
      id: pt.id || nextCallId('oai'),
      name: pt.name,
      args,
    });
  }

  return {
    text: textOut,
    reasoning: reasoningOut,
    toolCalls,
    model,
  };
}

async function generateLLM(
  rawCfg: StaticRawByokConfig,
  req: LLMRequest,
  signal?: AbortSignal,
  timeoutMs = 45000,
): Promise<LLMResponse> {
  const norm = normalizeConfig(rawCfg);
  if (!isBrowserByokReady(norm)) {
    throw new Error(ERR_BYOK_NOT_CONFIGURED);
  }
  try {
    let resp: LLMResponse;
    switch (norm.provider) {
      case 'gemini':
        resp = await callGemini(norm, req, signal, timeoutMs);
        break;
      case 'anthropic':
        resp = await callAnthropic(norm, req, signal, timeoutMs);
        break;
      case 'openai':
      case 'deepseek':
      case 'ollama':
        resp = await callOpenAICompat(norm, req, signal, timeoutMs);
        break;
      default:
        throw new Error(`不支持的 BYOK 提供商: ${norm.provider}`);
    }
    return {
      ...resp,
      model: resp.model || norm.model,
    };
  } catch (err) {
    throw new Error(formatCorsOrError(err, norm.apiKey));
  }
}

export async function browserTestByok(raw: StaticRawByokConfig): Promise<ByokTestResponse> {
  const norm = normalizeConfig(raw);
  if (!isBrowserByokReady(norm)) {
    return {
      ok: false,
      latencyMs: 0,
      model: norm.model,
      error: ERR_BYOK_NOT_CONFIGURED,
    };
  }
  const start = Date.now();
  try {
    const resp = await generateLLM(
      norm,
      {
        messages: [{ role: 'user', text: 'Reply with OK only.' }],
        maxTokens: 256,
      },
      undefined,
      25000,
    );
    const latencyMs = Date.now() - start;
    if (!resp.text.trim() && !resp.reasoning.trim()) {
      return {
        ok: false,
        latencyMs,
        model: norm.model,
        error: '模型返回空响应',
      };
    }
    return {
      ok: true,
      latencyMs,
      model: resp.model || norm.model,
    };
  } catch (err) {
    return {
      ok: false,
      latencyMs: Date.now() - start,
      model: norm.model,
      error: formatCorsOrError(err, norm.apiKey),
    };
  }
}

function buildFrameDigest(match: MatchDetail, ts: number, pivotRank?: number): string {
  const s = match.summary;
  const startSec = Math.max(0, ts - 20);
  const endSec = s.durationSec > 0 ? Math.min(s.durationSec, ts + 20) : ts + 20;
  const result = s.win ? 'WIN' : 'LOSS';
  const lines: string[] = [];

  lines.push(
    `MATCH: id=${s.matchId} version=${s.gameVersion} result=${result} side=${s.side} focal=${s.focalChampionCn}(pid=${s.focalParticipantId}) vs=${s.opponentChampionCn}`,
  );
  lines.push(
    `TARGET_FRAME: ${Math.round(ts)}s (${formatClock(ts)}), WINDOW: ${Math.round(startSec)}s..${Math.round(endSec)}s`,
  );

  if (pivotRank && pivotRank > 0) {
    const pv = match.pivots.find((p) => p.rank === pivotRank);
    if (pv) {
      lines.push(
        `PIVOT #${pv.rank}: t=${pv.timestampSec}s deltaWp=${formatSigned(pv.deltaWp, 1)} ${pv.headlineCn} | ${pv.detailCn}`,
      );
    }
  }

  const pMeta = new Map(match.participants.map((p) => [p.participantId, p]));
  const fr = nearestSample(match.samples, ts);
  if (fr) {
    lines.push(
      `SNAPSHOT t=${fr.timestampSec}s(${formatClock(fr.timestampSec)}) blueGold=${fr.blueGold} redGold=${fr.redGold} gdBlue=${formatSigned(fr.blueGold - fr.redGold)} wp=${fr.wpPct.toFixed(1)} towers=${fr.blueTowers}/${fr.redTowers} dragons=${fr.blueDragons}/${fr.redDragons} grubs=${fr.blueGrubs}/${fr.redGrubs} baron=${fr.baronSide}`,
    );
    lines.push('PLAYERS:');
    for (const ps of fr.participants) {
      const info = pMeta.get(ps.participantId);
      lines.push(
        `- pid=${ps.participantId} ${info?.championCn ?? ''}(${info?.side ?? ''}/${info?.role ?? ''}) pos=(${Math.round(ps.x)},${Math.round(ps.y)}) lv=${ps.level} gold=${ps.totalGold} unspent=${ps.unspentGold}g cs=${ps.cs} hp=${Math.round(ps.hpPct)}% alive=${ps.alive}`,
      );
    }
  }

  const focalInfo = match.participants.find((p) => p.participantId === s.focalParticipantId);
  if (focalInfo && focalInfo.itemEvents.length > 0) {
    const bought = focalInfo.itemEvents
      .filter((it) => it.timestampSec <= ts)
      .map((it) => `${it.timestampSec}s:${it.itemNameCn}`);
    if (bought.length > 0) {
      lines.push(`FOCAL_ITEMS_UP_TO_T: ${bought.join(', ')}`);
    }
  }

  const evLines: string[] = [];
  for (const e of match.events) {
    if (e.timestampSec >= startSec && e.timestampSec <= endSec) {
      evLines.push(
        `- ${e.timestampSec}s(${formatClock(e.timestampSec)}) ${e.type} ${e.side} pos=(${Math.round(e.x)},${Math.round(e.y)}) ${e.labelCn}`,
      );
    }
  }
  if (evLines.length > 0) {
    lines.push('WINDOW_EVENTS:');
    lines.push(...evLines);
  }
  return `${lines.join('\n')}\n`;
}

function parseFrameAnalysis(raw: string): {
  headlineCn: string;
  analysisCn: string;
  vectors: TacticalVector[];
} {
  const payload = extractJsonPayload(raw);
  if (!payload) {
    throw new Error('AI 解帧未返回有效 JSON 结果');
  }
  let parsed: {
    headlineCn?: unknown;
    analysisCn?: unknown;
    vectors?: unknown;
  };
  try {
    parsed = JSON.parse(payload) as typeof parsed;
  } catch (err) {
    throw new Error(`解析 AI 解帧 JSON 失败: ${err instanceof Error ? err.message : String(err)}`);
  }
  const headlineCn = truncateRunes(String(parsed.headlineCn ?? '').trim(), 26);
  const analysisCn = truncateRunes(String(parsed.analysisCn ?? '').trim(), 220);
  const vectors = sanitizeVectors(parsed.vectors, 2);
  if (!headlineCn && !analysisCn) {
    throw new Error('AI 解帧返回内容为空');
  }
  return { headlineCn, analysisCn, vectors };
}

export async function browserAnalyzeFrame(
  raw: StaticRawByokConfig,
  match: MatchDetail,
  req: FrameAnalysisRequest,
  prefs: AppPreferences,
): Promise<FrameAnalysisResponse> {
  const norm = normalizeConfig(raw);
  if (!isBrowserByokReady(norm)) {
    throw new Error(ERR_BYOK_NOT_CONFIGURED);
  }

  let ts = Number.isFinite(req.timestampSec) ? req.timestampSec : 0;
  if (ts < 0) ts = 0;
  if (match.summary.durationSec > 0 && ts > match.summary.durationSec) {
    ts = match.summary.durationSec;
  }

  const digest = buildFrameDigest(match, ts, req.pivotRank);
  const sysPrompt =
    '你是英雄联盟 S16 单帧战术解帧师。根据 ±20 秒的 10 人站位、经济、未花金币、装备与事件，输出最直击要害的一帧复盘结论。\n' +
    '严格只返回 JSON 对象：\n' +
    '{"headlineCn":"<=26字中文标题","analysisCn":"<=2句精准判断","vectors":[{"fromX":4950,"fromY":10350,"toX":400,"toY":400,"kind":"optimal","labelCn":"<=10字"}]}\n' +
    '要求：零废话、零 emoji；vectors 返回 1 到 2 条（坐标 0..15000，kind 只能是 "actual" 或 "optimal"）。禁止输出 JSON 以外的文字。' +
    formatCoachPrefPrompt(prefs);

  const start = Date.now();
  const resp = await generateLLM(norm, {
    systemPrompt: sysPrompt,
    messages: [{ role: 'user', text: digest }],
    temperature: 0.2,
    maxTokens: 6144,
    jsonMode: true,
  });
  const latencyMs = Date.now() - start;
  const parsed = parseFrameAnalysis(resp.text);
  return {
    timestampSec: ts,
    headlineCn: parsed.headlineCn,
    analysisCn: parsed.analysisCn,
    reasoningCn: truncateRunes(resp.reasoning.trim(), 600),
    vectors: parsed.vectors,
    model: resp.model || norm.model,
    latencyMs,
  };
}

function buildAuditDigest(match: MatchDetail, enabled: TacticalRule[]): string {
  const s = match.summary;
  const lines: string[] = [];
  lines.push(
    `MATCH: id=${s.matchId} version=${s.gameVersion} result=${s.win ? 'WIN' : 'LOSS'} durationSec=${s.durationSec} side=${s.side} focal=${s.focalChampionCn}(pid=${s.focalParticipantId}) vs=${s.opponentChampionCn} KDA=${s.kills}/${s.deaths}/${s.assists} goldDiff14=${formatSigned(s.goldDiff14)}`,
  );

  const focalInfo = match.participants.find((p) => p.participantId === s.focalParticipantId);
  if (focalInfo && focalInfo.itemEvents.length > 0) {
    const items = focalInfo.itemEvents
      .map((it) => `${it.timestampSec}s:${it.itemNameCn}(${it.cost}g)`)
      .join(', ');
    lines.push(`FOCAL_ITEMS: ${items}`);
  }

  if (match.pivots.length > 0) {
    lines.push('PIVOTS:');
    for (const pv of match.pivots) {
      lines.push(
        `- rank=${pv.rank} t=${pv.timestampSec}s(${formatClock(pv.timestampSec)}) deltaWp=${formatSigned(pv.deltaWp, 1)} headline=${pv.headlineCn} detail=${pv.detailCn}`,
      );
    }
  }

  if (match.events.length > 0) {
    lines.push('KEY_EVENTS:');
    const evs = match.events.slice(0, 40);
    for (const e of evs) {
      lines.push(
        `- t=${e.timestampSec}s(${formatClock(e.timestampSec)}) type=${e.type} side=${e.side} pos=(${Math.round(e.x)},${Math.round(e.y)}) ${e.labelCn}`,
      );
    }
  }

  lines.push(
    'TIMELINE_FRAMES (t,goldDiffBlue,wpPct,dragons,grubs,baron,focalPos,lv,unspentGold,alive):',
  );
  let lastAdded = -999;
  for (const fr of match.samples) {
    const focal = findParticipantSample(fr.participants, s.focalParticipantId);
    const nearGrub =
      focal !== null && fr.timestampSec >= 430 && fr.timestampSec <= 490 && focal.unspentGold >= 900;
    const deadSnap = focal !== null && !focal.alive && fr.timestampSec - lastAdded >= 20;
    if (
      fr.timestampSec - lastAdded < 60 &&
      !nearGrub &&
      !deadSnap &&
      fr.timestampSec !== s.durationSec
    ) {
      continue;
    }
    lastAdded = fr.timestampSec;
    if (focal) {
      lines.push(
        `- ${fr.timestampSec}s gd=${formatSigned(fr.blueGold - fr.redGold)} wp=${fr.wpPct.toFixed(1)} d=${fr.blueDragons}/${fr.redDragons} g=${fr.blueGrubs}/${fr.redGrubs} baron=${fr.baronSide} pos=(${Math.round(focal.x)},${Math.round(focal.y)}) lv=${focal.level} unspent=${focal.unspentGold}g alive=${focal.alive}`,
      );
    } else {
      lines.push(
        `- ${fr.timestampSec}s gd=${formatSigned(fr.blueGold - fr.redGold)} wp=${fr.wpPct.toFixed(1)} d=${fr.blueDragons}/${fr.redDragons} g=${fr.blueGrubs}/${fr.redGrubs} baron=${fr.baronSide}`,
      );
    }
  }

  lines.push('');
  lines.push('ENABLED_RULES:');
  for (const r of enabled) {
    lines.push(
      `- ruleId=${JSON.stringify(r.id)} title=${JSON.stringify(r.title)} scope=${JSON.stringify(r.scope)} content=${JSON.stringify(r.content)}`,
    );
  }
  return `${lines.join('\n')}\n`;
}

function parseAuditMarks(
  raw: string,
  reasoning: string,
  durationSec: number,
  titleById: Map<string, string>,
): RuleAuditMark[] {
  const payload = extractJsonPayload(raw);
  if (!payload) {
    throw new Error('语义审片未返回有效 JSON 结果');
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(payload);
  } catch (err) {
    throw new Error(`解析语义审片 JSON 失败: ${err instanceof Error ? err.message : String(err)}`);
  }

  let rawMarks: unknown[] | null = null;
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    const obj = parsed as Record<string, unknown>;
    if (Array.isArray(obj.marks)) {
      rawMarks = obj.marks;
    }
  } else if (Array.isArray(parsed)) {
    rawMarks = parsed;
  }
  if (!rawMarks) {
    throw new Error('解析语义审片 JSON 失败: 缺少 marks 数组');
  }

  const trimmedReasoning = truncateRunes(reasoning.trim(), 400);
  const out: RuleAuditMark[] = [];
  for (const item of rawMarks) {
    if (!item || typeof item !== 'object') continue;
    const m = item as Record<string, unknown>;
    const ruleId = String(m.ruleId ?? '').trim();
    const ruleTitle = String(m.ruleTitle ?? '').trim() || titleById.get(ruleId) || '';
    const verdictCn = truncateRunes(String(m.verdictCn ?? '').trim(), 26);
    const reasoningCn = String(m.reasoningCn ?? '').trim() || trimmedReasoning;
    let timestampSec = Math.round(Number(m.timestampSec));
    if (!Number.isFinite(timestampSec) || timestampSec < 0) timestampSec = 0;
    if (durationSec > 0 && timestampSec > durationSec) timestampSec = durationSec;
    const vectors = Array.isArray(m.vectors) && m.vectors.length > 0 ? sanitizeVectors(m.vectors, 0) : undefined;
    const mark: RuleAuditMark = {
      ruleId,
      ruleTitle,
      passed: Boolean(m.passed),
      timestampSec,
      verdictCn,
    };
    if (reasoningCn) mark.reasoningCn = reasoningCn;
    if (vectors && vectors.length > 0) mark.vectors = vectors;
    out.push(mark);
  }
  return out;
}

export async function browserRunSemanticAudit(
  raw: StaticRawByokConfig,
  match: MatchDetail,
  rules: TacticalRule[],
  prefs: AppPreferences,
): Promise<RuleAuditMark[]> {
  const norm = normalizeConfig(raw);
  if (!isBrowserByokReady(norm)) {
    throw new Error(ERR_BYOK_NOT_CONFIGURED);
  }

  const titleById = new Map<string, string>();
  const enabled: TacticalRule[] = [];
  for (const r of rules) {
    titleById.set(r.id, r.title);
    if (r.enabled) enabled.push(r);
  }
  if (enabled.length === 0) {
    return [];
  }

  const digest = buildAuditDigest(match, enabled);
  const sysPrompt =
    '你是英雄联盟 S16 私人战术审片官。你必须严格依据给定的压缩时间轴证据、未花金币、回城出装、事件与拐点，逐条对启用的私人信条做语义判断。\n' +
    '严格要求：\n' +
    '1. 只返回 JSON 对象：{"marks":[{"ruleId":"...","ruleTitle":"...","passed":true,"timestampSec":470,"verdictCn":"<=26字中文裁决","vectors":[{"fromX":4950,"fromY":10350,"toX":400,"toY":400,"kind":"optimal","labelCn":"<=10字"}]}]}\n' +
    '2. 每个 verdictCn 必须 <= 26 个汉字/字符，直接点出事实（如时间、未花金币、动作），零套话、零 emoji。\n' +
    `3. timestampSec 必须是本局内真实最相关的秒数（0..${match.summary.durationSec}）。\n` +
    '4. vectors 可选，坐标范围 0..15000，kind 只能是 "actual" 或 "optimal"。\n' +
    '5. 禁止输出 JSON 以外的任何解释文字。' +
    formatCoachPrefPrompt(prefs);

  let lastError: unknown;
  for (let attempt = 0; attempt < 2; attempt += 1) {
    const prompt =
      attempt === 1
        ? `${sysPrompt}\n6. 请尽量简短思考并直接输出完整闭合的 JSON 对象，切勿截断。`
        : sysPrompt;
    const resp = await generateLLM(norm, {
      systemPrompt: prompt,
      messages: [{ role: 'user', text: digest }],
      temperature: 0.1,
      maxTokens: 8192,
      jsonMode: true,
    });
    try {
      return parseAuditMarks(resp.text, resp.reasoning, match.summary.durationSec, titleById);
    } catch (err) {
      lastError = err;
    }
  }
  throw lastError instanceof Error ? lastError : new Error('语义审片解析失败');
}

function parseDistilledRules(raw: string, defaultScope: string): TacticalRule[] {
  const payload = extractJsonPayload(raw);
  if (!payload) {
    throw new Error('模型未返回有效 JSON 信条列表');
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(payload);
  } catch (err) {
    throw new Error(`解析提纯信条 JSON 失败: ${err instanceof Error ? err.message : String(err)}`);
  }

  let items: unknown[] | null = null;
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    const obj = parsed as Record<string, unknown>;
    if (Array.isArray(obj.rules) && obj.rules.length > 0) {
      items = obj.rules;
    }
  }
  if (!items && Array.isArray(parsed)) {
    items = parsed;
  }
  if (!items || items.length === 0) {
    throw new Error('未从文本中提炼出可用信条');
  }

  const capped = items.slice(0, 5);
  const ts = new Date().toISOString();
  const stamp = Date.now().toString(36);
  const out: TacticalRule[] = [];

  for (let i = 0; i < capped.length; i += 1) {
    const rawItem = capped[i];
    if (!rawItem || typeof rawItem !== 'object') continue;
    const it = rawItem as Record<string, unknown>;
    let title = String(it.title ?? '').trim();
    let content = String(it.content ?? '').trim();
    if (!title && !content) continue;
    if (!title) title = truncateRunes(content, 12);
    if (!content) content = title;
    const scope = String(it.scope ?? '').trim() || defaultScope;
    out.push({
      id: `rule-distill-${stamp}-${i + 1}`,
      title: truncateRunes(title, 18),
      content: truncateRunes(content, 60),
      scope,
      enabled: true,
      createdAt: ts,
    });
  }
  if (out.length === 0) {
    throw new Error('未从文本中提炼出可用信条');
  }
  return out;
}

export async function browserDistillRules(
  raw: StaticRawByokConfig,
  rawText: string,
  scope: string,
): Promise<TacticalRule[]> {
  const norm = normalizeConfig(raw);
  if (!isBrowserByokReady(norm)) {
    throw new Error(ERR_BYOK_NOT_CONFIGURED);
  }
  let text = rawText.trim();
  if (!text) {
    throw new Error('请先粘贴字幕或复盘笔记');
  }
  if (text.length > 12000) {
    text = truncateTextBytes(text, 12000);
  }
  const defaultScope = scope.trim() || '全局';
  const sysPrompt =
    '你是英雄联盟 S16 战术规则提纯器。从用户粘贴的 B 站字幕或笔记中提炼 1 到 5 条可直接用于复盘审计的简短中文信条。\n' +
    '要求：\n' +
    '1. 严格只返回 JSON 对象：{"rules":[{"title":"<=12字标题","content":"<=32字可执行信条","scope":"全局|打野|具体英雄名"}]}\n' +
    '2. 禁止空话套话、禁止 emoji、禁止输出 JSON 以外的文字。\n' +
    `3. 默认 scope 为 "${defaultScope}"。`;

  const resp = await generateLLM(norm, {
    systemPrompt: sysPrompt,
    messages: [{ role: 'user', text: `请提纯以下文本中的核心战术信条：\n\n${text}` }],
    temperature: 0.2,
    maxTokens: 4096,
    jsonMode: true,
  });
  return parseDistilledRules(resp.text, defaultScope);
}

interface ChatToolContext {
  matches: MatchDetail[];
  rules: TacticalRule[];
  prefs: AppPreferences;
  onSaveRule: (r: { title: string; content: string; scope: string }) => Promise<TacticalRule | null>;
  onDirectorSeek: (cmd: DirectorCommand) => DirectorResponse;
}

function argString(args: Record<string, unknown>, key: string, def: string): string {
  const v = args[key];
  if (typeof v === 'string' && v.trim()) return v.trim();
  return def;
}

function argNumber(args: Record<string, unknown>, key: string, def: number): number {
  const v = args[key];
  if (typeof v === 'number' && Number.isFinite(v)) return v;
  if (typeof v === 'string') {
    const n = Number(v.trim());
    if (Number.isFinite(n)) return n;
  }
  return def;
}

function parseDirectTimestamp(text: string): number | null {
  const m = TIMESTAMP_RE.exec(text.trim());
  if (!m) return null;
  const min = Number(m[1]);
  const sec = Number(m[2]);
  if (!Number.isFinite(min) || !Number.isFinite(sec) || min > 90 || sec >= 60) {
    return null;
  }
  return min * 60 + sec;
}

function invokeDirector(
  ctx: ChatToolContext,
  matchId: string,
  ts: number,
  speed: number,
): DirectorResponse {
  const safeSpeed = speed > 0 ? speed : 0.5;
  const safeTs = ts >= 0 ? ts : 0;
  const cmd: DirectorCommand = {
    matchId,
    gameId: 0,
    timestampSec: safeTs,
    preRollSec: 0,
    speed: safeSpeed,
  };
  const match = ctx.matches.find((m) => m.summary.matchId === matchId);
  if (match) {
    cmd.gameId = match.summary.gameId;
    cmd.focusParticipantId = match.summary.focalParticipantId;
    const sample = nearestSample(match.samples, safeTs);
    const focal = sample ? findParticipantSample(sample.participants, match.summary.focalParticipantId) : null;
    if (focal) {
      cmd.cameraX = focal.x;
      cmd.cameraY = focal.y;
    }
  }
  return ctx.onDirectorSeek(cmd);
}

function runInspectWindow(
  matches: MatchDetail[],
  matchId: string,
  startSecRaw: number,
  endSecRaw: number,
): string {
  const match = matches.find((m) => m.summary.matchId === matchId);
  if (!match) {
    return JSON.stringify({ error: `未找到对局: ${matchId}` });
  }
  let startSec = startSecRaw;
  let endSec = endSecRaw;
  if (endSec < startSec) {
    [startSec, endSec] = [endSec, startSec];
  }
  if (endSec - startSec > 240) {
    endSec = startSec + 240;
  }

  const pMeta = new Map(match.participants.map((p) => [p.participantId, p]));
  let windowSamples = match.samples.filter(
    (s) => s.timestampSec >= startSec && s.timestampSec <= endSec,
  );
  if (windowSamples.length === 0) {
    const nearest = nearestSample(match.samples, startSec);
    if (nearest) windowSamples = [nearest];
  }
  const selected = downsampleTimeline(windowSamples, 4);
  const snapshots = selected.map((s) => ({
    timeSec: s.timestampSec,
    clock: formatClock(s.timestampSec),
    blueGold: s.blueGold,
    redGold: s.redGold,
    goldDiffBlue: s.blueGold - s.redGold,
    wpPct: Math.round(s.wpPct * 10) / 10,
    blueDragons: s.blueDragons,
    redDragons: s.redDragons,
    blueGrubs: s.blueGrubs,
    redGrubs: s.redGrubs,
    baronSide: s.baronSide,
    participants: s.participants.map((p) => {
      const info = pMeta.get(p.participantId);
      return {
        id: p.participantId,
        champ: info?.championCn ?? '',
        side: info?.side ?? '',
        role: info?.role ?? '',
        x: Math.round(p.x),
        y: Math.round(p.y),
        lv: p.level,
        gold: p.totalGold,
        unspentGold: p.unspentGold,
        cs: p.cs,
        hpPct: Math.round(p.hpPct * 10) / 10,
        alive: p.alive,
      };
    }),
  }));

  const events = match.events
    .filter((e) => e.timestampSec >= startSec && e.timestampSec <= endSec)
    .map((e) => ({
      clock: formatClock(e.timestampSec),
      timeSec: e.timestampSec,
      type: e.type,
      side: e.side,
      labelCn: e.labelCn,
      x: Math.round(e.x),
      y: Math.round(e.y),
    }));

  const pivots = match.pivots
    .filter((p) => p.timestampSec >= startSec - 15 && p.timestampSec <= endSec + 15)
    .map((p) => ({
      rank: p.rank,
      clock: formatClock(p.timestampSec),
      deltaWp: p.deltaWp,
      headlineCn: p.headlineCn,
      detailCn: p.detailCn,
    }));

  return JSON.stringify({
    matchId: match.summary.matchId,
    focalChampion: match.summary.focalChampionCn,
    focalSide: match.summary.side,
    window: `${formatClock(startSec)}-${formatClock(endSec)}`,
    goldDiff14: match.summary.goldDiff14,
    snapshots,
    events,
    pivots,
  });
}

function runPoolSummary(matches: MatchDetail[]): string {
  const byChamp = new Map<
    string,
    {
      championKey: string;
      championCn: string;
      games: number;
      wins: number;
      kills: number;
      deaths: number;
      assists: number;
      goldDiffSum: number;
    }
  >();
  let wins = 0;
  for (const m of matches) {
    const ms = m.summary;
    if (ms.win) wins += 1;
    const agg = byChamp.get(ms.focalChampionKey) ?? {
      championKey: ms.focalChampionKey,
      championCn: ms.focalChampionCn,
      games: 0,
      wins: 0,
      kills: 0,
      deaths: 0,
      assists: 0,
      goldDiffSum: 0,
    };
    agg.games += 1;
    if (ms.win) agg.wins += 1;
    agg.kills += ms.kills;
    agg.deaths += ms.deaths;
    agg.assists += ms.assists;
    agg.goldDiffSum += ms.goldDiff14;
    byChamp.set(ms.focalChampionKey, agg);
  }
  const champions = Array.from(byChamp.values())
    .map((agg) => ({
      championKey: agg.championKey,
      championCn: agg.championCn,
      games: agg.games,
      wins: agg.wins,
      kills: agg.kills,
      deaths: agg.deaths,
      assists: agg.assists,
      avgGoldDiff14: Math.trunc(agg.goldDiffSum / agg.games),
      winRatePct: Math.round((agg.wins * 100) / agg.games),
    }))
    .sort((a, b) => {
      if (a.games !== b.games) return b.games - a.games;
      return a.championKey.localeCompare(b.championKey);
    });

  return JSON.stringify({
    totalMatches: matches.length,
    wins,
    losses: matches.length - wins,
    winRatePct: matches.length > 0 ? Math.round((wins * 100) / matches.length) : 0,
    champions,
  });
}

function buildChatSystemPrompt(ctx: ChatToolContext, req: ChatRequest): string {
  const lines: string[] = [
    '你是 RiftSensei 的私人英雄联盟 S16 战术复盘大脑。回答必须克制、精准、直接、中文优先，零客套废话、零 emoji。',
    '引用关键时间点时一律使用 `[mm:ss]` 格式（前端会自动转为可点击导播按钮）。',
    '如需核查站位、未花金币、经济差或事件，必须先调用 `inspect_timeline_window`；需要带用户看某波团战时调用 `seek_replay_director`；需要在峡谷地图上标绘走位路线时调用 `draw_tactical_vectors`；用户要求记住结论时调用 `save_tactical_rule`；对比英雄池时调用 `get_pool_summary`。',
  ];

  const mainRole = String(ctx.prefs.mainRole ?? '').trim();
  const coachNote = String(ctx.prefs.coachNote ?? '').trim();
  if (mainRole || coachNote) {
    let profileLine = `玩家个人档案: 主玩位置=${mainRole}`;
    if (coachNote) profileLine += ` | 补充偏好=${coachNote}`;
    lines.push(profileLine);
  }

  if (req.matchId) {
    lines.push(
      `\n当前打开对局: \`${req.matchId}\`，当前播放头: \`${formatClock(req.currentSec)}\` (${Math.round(req.currentSec)}s)。`,
    );
    const match = ctx.matches.find((m) => m.summary.matchId === req.matchId);
    if (match) {
      const s = match.summary;
      lines.push(
        `对局摘要: ${s.focalChampionCn} vs ${s.opponentChampionCn} | ${s.win ? '胜' : '负'} | KDA ${s.kills}/${s.deaths}/${s.assists} | 14m经济差 ${formatSigned(s.goldDiff14)}g | 时长 ${formatClock(s.durationSec)} | 版本 ${s.gameVersion}`,
      );
      if (match.pivots.length > 0) {
        lines.push('Top-3 拐点:');
        for (const p of match.pivots) {
          lines.push(
            `- #${p.rank} [${formatClock(p.timestampSec)}] (${formatSigned(p.deltaWp, 1)}% WP) ${p.headlineCn}`,
          );
        }
      }
    }
  }
  return `${lines.join('\n')}\n`;
}

function summarizeToolResult(toolName: string, rawJson: string): string {
  switch (toolName) {
    case 'inspect_timeline_window':
      return '已提取窗口站位、未花金币与事件';
    case 'seek_replay_director':
      try {
        const res = JSON.parse(rawJson) as Partial<DirectorResponse>;
        if (res.messageCn) return res.messageCn;
      } catch {
        // Ignore parse failure
      }
      return '已触发导播跳转';
    case 'list_tactical_rules':
      return '已读取私人信条列表';
    case 'save_tactical_rule':
      return '已保存新战术信条';
    case 'get_pool_summary':
      return '已汇总英雄池胜率与场次';
    case 'draw_tactical_vectors':
      return '已在峡谷舞台标绘战术走位矢量';
    default:
      return truncateRunes(rawJson.trim(), 48);
  }
}

async function emitChunkedDeltas(
  text: string,
  emit: (ev: ChatStreamEvent) => Promise<void> | void,
): Promise<void> {
  const chars = Array.from(text);
  const step = 18;
  for (let i = 0; i < chars.length; i += step) {
    await emit({
      type: 'delta',
      text: chars.slice(i, i + step).join(''),
    });
  }
}

async function executeChatTool(
  ctx: ChatToolContext,
  req: ChatRequest,
  call: ToolCall,
): Promise<{
  resultJson: string;
  actions: ClientAction[];
  directorResult?: DirectorResponse;
}> {
  const actions: ClientAction[] = [];

  switch (call.name) {
    case 'inspect_timeline_window': {
      const matchId = argString(call.args, 'matchId', req.matchId);
      const startSec = argNumber(call.args, 'startSec', Math.max(0, req.currentSec - 30));
      const endSec = argNumber(call.args, 'endSec', req.currentSec + 30);
      return {
        resultJson: runInspectWindow(ctx.matches, matchId, startSec, endSec),
        actions,
      };
    }

    case 'seek_replay_director': {
      const matchId = argString(call.args, 'matchId', req.matchId);
      const ts = argNumber(call.args, 'timestampSec', req.currentSec);
      const speed = argNumber(call.args, 'speed', 0.5);
      const label = argString(call.args, 'labelCn', `跳转 ${formatClock(ts)}`);
      const res = invokeDirector(ctx, matchId, ts, speed);
      actions.push({
        type: 'SEEK_TIMELINE',
        timestampSec: res.seekedToSec,
        speed: res.speed,
        captionCn: label,
      });
      return {
        resultJson: JSON.stringify(res),
        actions,
        directorResult: res,
      };
    }

    case 'list_tactical_rules': {
      return {
        resultJson: JSON.stringify({ rules: ctx.rules }),
        actions,
      };
    }

    case 'save_tactical_rule': {
      const title = argString(call.args, 'title', '');
      const content = argString(call.args, 'content', '');
      const scope = argString(call.args, 'scope', '全局');
      const saved = await ctx.onSaveRule({ title, content, scope });
      if (!saved) {
        return {
          resultJson: JSON.stringify({ error: '保存信条失败' }),
          actions,
        };
      }
      ctx.rules = [...ctx.rules.filter((r) => r.id !== saved.id), saved];
      actions.push({
        type: 'RULE_SAVED',
        captionCn: saved.title,
      });
      return {
        resultJson: JSON.stringify({ saved: true, rule: saved }),
        actions,
      };
    }

    case 'get_pool_summary': {
      return {
        resultJson: runPoolSummary(ctx.matches),
        actions,
      };
    }

    case 'draw_tactical_vectors': {
      const caption = argString(call.args, 'captionCn', 'AI 战术路线标绘');
      const clean = sanitizeVectors(call.args.vectors, 3);
      if (clean.length === 0) {
        return {
          resultJson: JSON.stringify({ error: 'vectors 不能为空' }),
          actions,
        };
      }
      actions.push({
        type: 'DRAW_VECTORS',
        vectors: clean,
        captionCn: truncateRunes(caption, 24),
      });
      return {
        resultJson: JSON.stringify({ drawn: clean.length, captionCn: caption }),
        actions,
      };
    }

    default:
      return {
        resultJson: JSON.stringify({ error: `未知工具: ${call.name}` }),
        actions,
      };
  }
}

export async function browserRunChatTurnStream(
  raw: StaticRawByokConfig,
  req: ChatRequest,
  ctx: ChatToolContext,
  emit: (ev: ChatStreamEvent) => Promise<void> | void,
  signal?: AbortSignal,
): Promise<void> {
  const norm = normalizeConfig(raw);
  const toolCallsExecuted: string[] = [];
  let directorResult: DirectorResponse | undefined;

  if (!isBrowserByokReady(norm)) {
    let lastUserText = '';
    for (let i = req.messages.length - 1; i >= 0; i -= 1) {
      if (req.messages[i].role === 'user') {
        lastUserText = req.messages[i].content.trim();
        break;
      }
    }
    const sec = parseDirectTimestamp(lastUserText);
    if (sec !== null) {
      const res = invokeDirector(ctx, req.matchId, sec, 0.5);
      directorResult = res;
      toolCallsExecuted.push('seek_replay_director');
      const action: ClientAction = {
        type: 'SEEK_TIMELINE',
        timestampSec: res.seekedToSec,
        speed: res.speed,
        captionCn: `跳转 ${formatClock(res.seekedToSec)}`,
      };
      await emit({ type: 'client_action', clientAction: action });
      const reply = `已为你直接跳转至 **[${formatClock(res.seekedToSec)}]**（${res.messageCn}）。\n\n如需完整 AI 战术拷问、规则保存与语义审片，请按 \`⌘,\` 配置你的 BYOK 模型密钥（支持 **Gemini / Claude / OpenAI / DeepSeek / Ollama**）。`;
      await emitChunkedDeltas(reply, emit);
      await emit({
        type: 'done',
        replyMarkdown: reply,
        toolCallsExecuted,
        directorResult,
      });
      return;
    }

    const msg =
      '尚未配置 BYOK 模型密钥。请按 `⌘,` 添加你的 API Key（支持 **Gemini / Claude / OpenAI / DeepSeek**，或本机 **Ollama** 免密钥直连）。\n\n未配置前仍可直接输入时间戳跳转回放，例如：`[28:40]`。';
    await emitChunkedDeltas(msg, emit);
    await emit({ type: 'done', replyMarkdown: msg, toolCallsExecuted: [] });
    return;
  }

  const msgs: LLMMessage[] = req.messages.map((m) => ({
    role: m.role === 'assistant' ? 'assistant' : 'user',
    text: m.content,
  }));
  if (msgs.length === 0) {
    const msg = '请输入要分析的战术问题，例如：`分析本局最大败因` 或 `07:50 我该不该接巢虫`。';
    await emit({ type: 'delta', text: msg });
    await emit({ type: 'done', replyMarkdown: msg, toolCallsExecuted: [] });
    return;
  }

  const mutableCtx: ChatToolContext = {
    ...ctx,
    rules: [...ctx.rules],
  };
  const sysPrompt = buildChatSystemPrompt(mutableCtx, req);
  const isOpenAICompat =
    norm.provider === 'openai' || norm.provider === 'deepseek' || norm.provider === 'ollama';

  const runOneRound = async (
    llmReq: LLMRequest,
  ): Promise<{ resp: LLMResponse; streamedText: boolean }> => {
    let streamedText = false;
    if (isOpenAICompat) {
      try {
        const resp = await callOpenAICompatStream(
          norm,
          llmReq,
          async (kind, text) => {
            if (kind === 'thinking') {
              await emit({ type: 'thinking', text });
            } else {
              streamedText = true;
              await emit({ type: 'delta', text });
            }
          },
          signal,
        );
        return { resp: { ...resp, model: resp.model || norm.model }, streamedText };
      } catch (err) {
        throw new Error(formatCorsOrError(err, norm.apiKey));
      }
    }
    const resp = await generateLLM(norm, llmReq, signal, 60000);
    if (resp.reasoning) {
      await emit({ type: 'thinking', text: resp.reasoning });
    }
    return { resp, streamedText: false };
  };

  for (let round = 0; round < MAX_TOOL_ROUNDS; round += 1) {
    if (signal?.aborted) {
      await emit({ type: 'error', text: '对话已取消' });
      return;
    }

    let roundResult: { resp: LLMResponse; streamedText: boolean };
    try {
      roundResult = await runOneRound({
        systemPrompt: sysPrompt,
        messages: msgs,
        tools: CHAT_TOOLS,
        temperature: 0.25,
        maxTokens: 4096,
      });
    } catch (err) {
      const errText = formatCorsOrError(err, norm.apiKey);
      const errMsg = `模型调用失败：${errText}。请按 \`⌘,\` 检查模型密钥、Base URL 或网络连通性。`;
      await emit({ type: 'error', text: errMsg, replyMarkdown: errMsg });
      return;
    }

    const { resp, streamedText } = roundResult;
    if (resp.toolCalls.length === 0) {
      const text = resp.text.trim() || '已完成处理。';
      if (!resp.text.trim()) {
        await emit({ type: 'delta', text });
      } else if (!streamedText) {
        await emitChunkedDeltas(text, emit);
      }
      await emit({
        type: 'done',
        replyMarkdown: text,
        toolCallsExecuted,
        directorResult,
      });
      return;
    }

    msgs.push({
      role: 'assistant',
      text: resp.text,
      toolCalls: resp.toolCalls,
    });

    const toolResults: ToolResult[] = [];
    for (const call of resp.toolCalls) {
      await emit({ type: 'tool_call', toolName: call.name });
      const exec = await executeChatTool(mutableCtx, req, call);
      toolCallsExecuted.push(call.name);
      if (exec.directorResult) {
        directorResult = exec.directorResult;
      }
      await emit({
        type: 'tool_result',
        toolName: call.name,
        text: summarizeToolResult(call.name, exec.resultJson),
      });
      for (const act of exec.actions) {
        await emit({ type: 'client_action', clientAction: act });
      }
      toolResults.push({
        callId: call.id,
        name: call.name,
        content: exec.resultJson,
      });
    }

    msgs.push({
      role: 'tool',
      toolResults,
    });
  }

  // Final synthesis round without tools after hitting MAX_TOOL_ROUNDS.
  let finalReply = '';
  let streamedFinal = false;
  try {
    const finalRes = await runOneRound({
      systemPrompt: `${sysPrompt}\n\n已达到工具调用上限，请直接基于已有工具结果给出简洁结论，引用时间戳用 [mm:ss]。`,
      messages: msgs,
      temperature: 0.25,
      maxTokens: 4096,
    });
    finalReply = finalRes.resp.text.trim();
    streamedFinal = finalRes.streamedText;
  } catch {
    finalReply = '';
  }

  if (!finalReply) {
    finalReply = `已执行工具：${toolCallsExecuted.join('、')}。`;
    await emit({ type: 'delta', text: finalReply });
  } else if (!streamedFinal) {
    await emitChunkedDeltas(finalReply, emit);
  }
  await emit({
    type: 'done',
    replyMarkdown: finalReply,
    toolCallsExecuted,
    directorResult,
  });
}

function lookupUnspentBeforeDeath(
  samples: TimelineSample[],
  pid: number,
  deathSec: number,
): number {
  let maxUnspent = 0;
  for (const s of samples) {
    if (s.timestampSec < deathSec - 20 || s.timestampSec > deathSec + 2) {
      continue;
    }
    for (const p of s.participants) {
      if (p.participantId === pid && p.unspentGold > maxUnspent) {
        maxUnspent = p.unspentGold;
      }
    }
  }
  return maxUnspent;
}

function buildDeliberatePracticeBrief(
  summary: Omit<EvolutionSummary, 'practiceBrief'>,
): DeliberatePracticeBrief {
  const threshold = summary.unspentGoldThreshold > 0 ? summary.unspentGoldThreshold : 1200;
  const totalDeaths = summary.deaths.length;

  // 1) High-unspent-gold death ratio >= 30%
  if (totalDeaths > 0) {
    let highGoldDeaths = 0;
    for (const d of summary.deaths) {
      if (d.unspentGold >= threshold) {
        highGoldDeaths += 1;
      }
    }
    const ratioPct = Math.round((highGoldDeaths * 100) / totalDeaths);
    if (highGoldDeaths * 100 >= totalDeaths * 30) {
      return {
        headlineCn: '巢虫/团战前带金暴毙频发',
        actionCn: `未花金币 ≥ ${threshold}g 时，先回城消费再进河道接团`,
        evidenceCn: `近 ${summary.totalMatches} 场共 ${totalDeaths} 次阵亡，其中 ${highGoldDeaths} 次带金阵亡（${ratioPct}%）`,
        focusScope: '全局',
        severity: 'high',
      };
    }
  }

  // 2) Top violated tactical rule
  const topViolated = summary.ruleStats.find((r) => r.failCount >= 1);
  if (topViolated) {
    return {
      headlineCn: `重点纠偏：${truncateRunes(topViolated.title, 14)}`,
      actionCn: `下局严格执行信条「${topViolated.title}」，关键节点前自检一次`,
      evidenceCn: `近 ${topViolated.evaluatedCount} 次审片违纪 ${topViolated.failCount} 次（违纪率 ${topViolated.violationRatePct}%）`,
      focusScope: topViolated.scope || '全局',
      severity: topViolated.violationRatePct >= 50 ? 'high' : 'medium',
    };
  }

  // 3) Peak death phase (0-14m vs 14m+)
  if (totalDeaths > 0) {
    let earlyDeaths = 0;
    for (const d of summary.deaths) {
      if (d.timestampSec <= 840) {
        earlyDeaths += 1;
      }
    }
    const lateDeaths = totalDeaths - earlyDeaths;
    if (earlyDeaths >= lateDeaths) {
      const earlyPct = Math.round((earlyDeaths * 100) / totalDeaths);
      return {
        headlineCn: '对线期 0-14m 阵亡偏集中',
        actionCn: '无己方打野或河道视野时压线不过河道中线，稳保 14m 经济',
        evidenceCn: `近 ${totalDeaths} 次阵亡中有 ${earlyDeaths} 次发生在 0-14m（${earlyPct}%）`,
        focusScope: '对线期',
        severity: 'medium',
      };
    }
    const latePct = Math.round((lateDeaths * 100) / totalDeaths);
    return {
      headlineCn: '中后期 14m+ 掉点占比偏高',
      actionCn: '资源刷新前 45s 提前与队友抱团落位，杜绝单人脸探草丛',
      evidenceCn: `近 ${totalDeaths} 次阵亡中有 ${lateDeaths} 次发生在 14m+（${latePct}%）`,
      focusScope: '中后期',
      severity: 'medium',
    };
  }

  // 4) Calm mastery reinforcement
  return {
    headlineCn: '整体纪律稳健，保持当前节奏',
    actionCn: '继续保持回城消费与视野先行的习惯，冲击更高胜率',
    evidenceCn: `已分析 ${summary.totalMatches} 场对局，暂未出现集中失误信号`,
    focusScope: '全局',
    severity: 'calm',
  };
}

export function buildClientEvolutionSummary(
  matches: MatchDetail[],
  rules: TacticalRule[],
  auditsByMatch: Record<string, RuleAuditMark[]>,
  prefs: AppPreferences,
): EvolutionSummary {
  const goldThreshold = prefs.unspentGoldAlert > 0 ? prefs.unspentGoldAlert : 1200;

  const sortedNewestFirst = [...matches].sort((a, b) => {
    if (a.summary.timestampMs !== b.summary.timestampMs) {
      return b.summary.timestampMs - a.summary.timestampMs;
    }
    return b.summary.matchId.localeCompare(a.summary.matchId);
  });
  const chronological = [...sortedNewestFirst].reverse();

  const deaths: EvolutionDeathPoint[] = [];
  const trends: EvolutionMatchTrend[] = [];
  const unauditedChronological: string[] = [];
  let hydratedMatches = 0;

  interface RuleAcc {
    rule: TacticalRule;
    evalCount: number;
    passCount: number;
    failCount: number;
    outcomes: boolean[];
    violations: EvolutionViolationRef[];
  }
  const ruleMap = new Map<string, RuleAcc>();
  const ruleOrder: string[] = [];
  for (const r of rules) {
    ruleMap.set(r.id, {
      rule: r,
      evalCount: 0,
      passCount: 0,
      failCount: 0,
      outcomes: [],
      violations: [],
    });
    ruleOrder.push(r.id);
  }

  for (const detail of chronological) {
    const sum = detail.summary;
    const isFullTimeline = !sum.roflMetadataOnly && (detail.samples?.length ?? 0) > 0;
    if (isFullTimeline) {
      hydratedMatches += 1;
    }

    const storedMarks = auditsByMatch[sum.matchId];
    const marks =
      storedMarks && storedMarks.length > 0
        ? storedMarks
        : detail.auditMarks && detail.auditMarks.length > 0
          ? detail.auditMarks
          : [];
    const audited = marks.length > 0;
    if (!audited && isFullTimeline) {
      unauditedChronological.push(sum.matchId);
    }

    let passCnt = 0;
    let failCnt = 0;
    for (const mk of marks) {
      if (mk.passed) passCnt += 1;
      else failCnt += 1;

      let acc = ruleMap.get(mk.ruleId);
      if (!acc && mk.ruleId) {
        acc = {
          rule: {
            id: mk.ruleId,
            title: mk.ruleTitle?.trim() || mk.ruleId,
            content: '',
            scope: '全局',
            enabled: true,
            createdAt: '',
          },
          evalCount: 0,
          passCount: 0,
          failCount: 0,
          outcomes: [],
          violations: [],
        };
        ruleMap.set(mk.ruleId, acc);
        ruleOrder.push(mk.ruleId);
      }
      if (acc) {
        acc.evalCount += 1;
        if (mk.passed) {
          acc.passCount += 1;
        } else {
          acc.failCount += 1;
          acc.violations.push({
            matchId: sum.matchId,
            championCn: sum.focalChampionCn,
            timestampSec: mk.timestampSec,
            verdictCn: mk.verdictCn,
          });
        }
        acc.outcomes.push(mk.passed);
      }
    }

    const champByPid = new Map<number, string>();
    let focalRole = '';
    let focalPid = sum.focalParticipantId;
    for (const p of detail.participants ?? []) {
      champByPid.set(p.participantId, p.championCn);
      if (p.participantId === sum.focalParticipantId || p.isFocal) {
        focalRole = p.role;
      }
      if (focalPid <= 0 && p.isFocal) {
        focalPid = p.participantId;
      }
    }

    let highGoldDeaths = 0;
    if (isFullTimeline && focalPid > 0) {
      for (const ev of detail.events ?? []) {
        if (ev.type.toUpperCase() !== 'KILL' || ev.targetId !== focalPid) {
          continue;
        }
        if (ev.x <= 0 && ev.y <= 0) {
          continue;
        }
        const unspentGold = lookupUnspentBeforeDeath(detail.samples, focalPid, ev.timestampSec);
        if (unspentGold >= goldThreshold) {
          highGoldDeaths += 1;
        }
        deaths.push({
          matchId: sum.matchId,
          timestampMs: sum.timestampMs,
          timestampSec: ev.timestampSec,
          side: sum.side,
          role: focalRole,
          championKey: sum.focalChampionKey,
          championCn: sum.focalChampionCn,
          opponentChampionCn: sum.opponentChampionCn,
          killerChampionCn: champByPid.get(ev.actorId),
          x: ev.x,
          y: ev.y,
          unspentGold,
          win: sum.win,
        });
      }
    }

    trends.push({
      matchId: sum.matchId,
      timestampMs: sum.timestampMs,
      championKey: sum.focalChampionKey,
      championCn: sum.focalChampionCn,
      opponentCn: sum.opponentChampionCn,
      side: sum.side,
      role: focalRole,
      win: sum.win,
      kills: sum.kills,
      deaths: sum.deaths,
      assists: sum.assists,
      goldDiff14: sum.goldDiff14,
      durationSec: sum.durationSec,
      highGoldDeaths,
      audited,
      auditPassCount: passCnt,
      auditFailCount: failCnt,
    });
  }

  const unauditedMatchIds = unauditedChronological.reverse();

  const ruleStats: EvolutionRuleStat[] = [];
  for (const id of ruleOrder) {
    const acc = ruleMap.get(id);
    if (!acc) continue;
    const recentOutcomes =
      acc.outcomes.length > 10 ? acc.outcomes.slice(acc.outcomes.length - 10) : [...acc.outcomes];
    const recentViolations = [...acc.violations].reverse().slice(0, 8);
    const violationRatePct =
      acc.evalCount > 0 ? Math.round((acc.failCount * 100) / acc.evalCount) : 0;
    ruleStats.push({
      ruleId: acc.rule.id,
      title: acc.rule.title,
      scope: acc.rule.scope,
      enabled: acc.rule.enabled,
      evaluatedCount: acc.evalCount,
      passCount: acc.passCount,
      failCount: acc.failCount,
      violationRatePct,
      recentOutcomes,
      recentViolations,
    });
  }

  ruleStats.sort((a, b) => {
    if (a.failCount !== b.failCount) return b.failCount - a.failCount;
    if (a.violationRatePct !== b.violationRatePct) return b.violationRatePct - a.violationRatePct;
    return b.evaluatedCount - a.evaluatedCount;
  });

  const summary: Omit<EvolutionSummary, 'practiceBrief'> = {
    sourceMode: 'sandbox',
    totalMatches: sortedNewestFirst.length,
    hydratedMatches,
    pendingHydrationCount: 0,
    unauditedMatchIds,
    unspentGoldThreshold: goldThreshold,
    deaths,
    trends,
    ruleStats,
  };

  return {
    ...summary,
    practiceBrief: buildDeliberatePracticeBrief(summary),
  };
}
