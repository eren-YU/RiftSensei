import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  Cpu,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  FolderOpen,
  HardDrive,
  Info,
  KeyRound,
  Keyboard,
  Loader2,
  MonitorPlay,
  Plug,
  Power,
  RefreshCw,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import type {
  AppPreferences,
  ByokConfig,
  ByokConfigInput,
  ByokTestResponse,
  EngineStatus,
  StorageStats,
  TacticalRule,
} from '../types/contracts';

export type SettingsSectionId = 'studio' | 'league' | 'ai' | 'storage' | 'system';

export type ProviderId = 'gemini' | 'anthropic' | 'openai' | 'deepseek' | 'ollama';

export interface ByokSettingsModalProps {
  open: boolean;
  initialTab?: SettingsSectionId;
  onClose: () => void;
  config: ByokConfig | null;
  status: EngineStatus | null;
  preferences?: AppPreferences;
  storageStats?: StorageStats | null;
  rules?: TacticalRule[];
  isStaticDemo?: boolean;
  onSaveConfig: (input: ByokConfigInput) => Promise<unknown> | void;
  onClearApiKey?: () => Promise<unknown> | void;
  onTestByok: (input?: ByokConfigInput) => Promise<ByokTestResponse>;
  onSavePreferences?: (prefs: AppPreferences) => Promise<unknown> | void;
  onEnableReplayCfg: (enabled?: boolean) => Promise<unknown> | void;
  onSyncMatches?: () => Promise<unknown> | void;
  onRefreshStorageStats?: () => Promise<unknown> | void;
  onClearStorage?: (target: 'assets_cache' | 'audits' | 'archived_matches') => Promise<unknown> | void;
  onImportRules?: (rules: TacticalRule[], replace: boolean) => Promise<unknown> | void;
  onOpenShortcuts?: () => void;
  onShutdownEngine?: () => Promise<unknown> | void;
}

interface ProviderPreset {
  id: ProviderId;
  label: string;
  baseUrl: string;
  model: string;
  needsKey: boolean;
  keyPlaceholder: string;
}

function compareSemver(latest: string, current: string): number {
  const parse = (v: string): number[] => {
    const cleaned = v.trim().replace(/^v/i, '').split('-')[0].split('+')[0];
    return cleaned
      .split('.')
      .map((part) => Number.parseInt(part, 10))
      .map((n) => (Number.isFinite(n) && n >= 0 ? n : 0));
  };
  const a = parse(latest);
  const b = parse(current);
  const len = Math.max(a.length, b.length, 3);
  for (let i = 0; i < len; i += 1) {
    const av = a[i] ?? 0;
    const bv = b[i] ?? 0;
    if (av !== bv) return av > bv ? 1 : -1;
  }
  return 0;
}

type UpdateCheckState =
  | { status: 'idle' }
  | { status: 'checking' }
  | { status: 'latest'; current: string }
  | { status: 'available'; latestTag: string; url: string }
  | { status: 'error' };

interface FeedbackState {
  kind: 'ok' | 'err';
  text: string;
}

interface NavItem {
  id: SettingsSectionId;
  label: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}

const NAV_ITEMS: readonly NavItem[] = [
  { id: 'studio', label: '舞台与导播', Icon: SlidersHorizontal },
  { id: 'league', label: '客户端与回放源', Icon: MonitorPlay },
  { id: 'ai', label: 'AI 网关与自动化', Icon: Cpu },
  { id: 'storage', label: '存储与数据备份', Icon: HardDrive },
  { id: 'system', label: '系统与关于', Icon: Info },
];

const PROVIDER_PRESETS: readonly ProviderPreset[] = [
  {
    id: 'gemini',
    label: 'Gemini',
    baseUrl: 'https://generativelanguage.googleapis.com',
    model: 'gemini-helium',
    needsKey: true,
    keyPlaceholder: 'AIza...',
  },
  {
    id: 'anthropic',
    label: 'Claude',
    baseUrl: 'https://api.anthropic.com',
    model: 'claude-sonnet-4-20250514',
    needsKey: true,
    keyPlaceholder: 'sk-ant-...',
  },
  {
    id: 'openai',
    label: 'OpenAI',
    baseUrl: 'https://api.openai.com',
    model: 'gpt-4o',
    needsKey: true,
    keyPlaceholder: 'sk-...',
  },
  {
    id: 'deepseek',
    label: 'DeepSeek',
    baseUrl: 'https://api.deepseek.com',
    model: 'deepseek-v4.1-flash-1214',
    needsKey: true,
    keyPlaceholder: 'sk-...',
  },
  {
    id: 'ollama',
    label: 'Ollama',
    baseUrl: 'http://127.0.0.1:11434',
    model: 'qwen2.5:14b',
    needsKey: false,
    keyPlaceholder: '本地无需 API Key',
  },
];

const DEEPSEEK_QUICK_MODELS: readonly string[] = [
  'deepseek-v4.1-flash-1214',
  'deepseek-chat',
];

const DEFAULT_PREFS: AppPreferences = {
  defaultTerrainMode: 'terrain',
  defaultPreRollSec: 5,
  defaultReplaySpeed: 0.5,
  unspentGoldAlert: 1200,
  autoFocusNewMatch: true,
  showSandboxMatches: true,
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

const ROLE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: '', label: '不限' },
  { value: 'TOP', label: '上单' },
  { value: 'JUNGLE', label: '打野' },
  { value: 'MIDDLE', label: '中单' },
  { value: 'BOTTOM', label: '下路' },
  { value: 'UTILITY', label: '辅助' },
];

function isProviderId(value: string): value is ProviderId {
  return PROVIDER_PRESETS.some((p) => p.id === value);
}

function getPreset(id: ProviderId): ProviderPreset {
  return PROVIDER_PRESETS.find((p) => p.id === id) ?? PROVIDER_PRESETS[0];
}

function normalizeModelAlias(provider: ProviderId, rawModel: string): string {
  const trimmed = rawModel.trim();
  if (provider === 'deepseek') {
    const compact = trimmed.toLowerCase().replace(/\s+/g, '');
    if (compact === 'deepseek-v4.1flash-1214' || compact === 'deepseek-v4.1-flash-1214') {
      return 'deepseek-v4.1-flash-1214';
    }
  }
  return trimmed;
}

function formatBytes(bytes: number | undefined): string {
  if (!bytes || bytes <= 0) {
    return '0 KB';
  }
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

function isRuleLike(value: unknown): value is TacticalRule {
  if (!value || typeof value !== 'object') {
    return false;
  }
  const obj = value as Record<string, unknown>;
  return typeof obj.title === 'string' && typeof obj.content === 'string';
}

function parseImportedRules(raw: unknown): TacticalRule[] | null {
  const list = Array.isArray(raw)
    ? raw
    : raw && typeof raw === 'object' && Array.isArray((raw as { rules?: unknown }).rules)
      ? (raw as { rules: unknown[] }).rules
      : null;
  if (!list) {
    return null;
  }
  const valid = list.filter(isRuleLike);
  if (list.length > 0 && valid.length === 0) {
    return null;
  }
  const nowIso = new Date().toISOString();
  return valid.map((rule, idx) => ({
    id: typeof rule.id === 'string' && rule.id.trim() ? rule.id.trim() : `import-${Date.now()}-${idx}`,
    title: rule.title.trim(),
    content: rule.content.trim(),
    scope: typeof rule.scope === 'string' && rule.scope.trim() ? rule.scope.trim() : 'general',
    enabled: typeof rule.enabled === 'boolean' ? rule.enabled : true,
    createdAt: typeof rule.createdAt === 'string' && rule.createdAt ? rule.createdAt : nowIso,
  }));
}

const SETTINGS_CSS = `
@keyframes rsSetSpin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
.rs-set-spin {
  animation: rsSetSpin 0.85s linear infinite;
}
.rs-set-backdrop {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px 16px;
  background: rgba(0, 0, 0, 0.64);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
}
.rs-set-shell {
  width: 100%;
  max-width: 740px;
  height: min(560px, 86vh);
  display: flex;
  flex-direction: column;
  background: rgba(18, 18, 22, 0.97);
  backdrop-filter: blur(28px);
  -webkit-backdrop-filter: blur(28px);
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  box-shadow: 0 28px 80px rgba(0, 0, 0, 0.72), inset 0 1px 0 rgba(255, 255, 255, 0.05);
  color: var(--text-primary, #FAFAFA);
  overflow: hidden;
}
.rs-set-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 44px;
  padding: 0 14px 0 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  flex-shrink: 0;
}
.rs-set-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rs-set-title {
  font-size: 13px;
  font-weight: 600;
  color: #FAFAFA;
  letter-spacing: -0.01em;
}
.rs-set-header-right {
  display: flex;
  align-items: center;
  gap: 7px;
}
.rs-set-kbd {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: 5px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.03);
  color: #71717A;
  font-size: 10px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.rs-set-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: none;
  background: transparent;
  color: #A1A1AA;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}
.rs-set-close:hover {
  background: rgba(255, 255, 255, 0.07);
  color: #FAFAFA;
}
.rs-set-grid {
  display: grid;
  grid-template-columns: 176px minmax(0, 1fr);
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.rs-set-nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 8px;
  border-right: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(9, 9, 11, 0.42);
  overflow-y: auto;
}
.rs-set-nav-item {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid transparent;
  background: transparent;
  color: #A1A1AA;
  font-size: 12px;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
  transition: background 0.13s ease, color 0.13s ease, border-color 0.13s ease;
}
.rs-set-nav-item:hover {
  background: rgba(255, 255, 255, 0.045);
  color: #E4E4E7;
}
.rs-set-nav-item.is-active {
  background: rgba(255, 255, 255, 0.09);
  border-color: rgba(255, 255, 255, 0.08);
  color: #FAFAFA;
}
.rs-set-nav-spacer {
  flex: 1;
}
.rs-set-nav-meta {
  padding: 8px 10px 4px;
  font-size: 10.5px;
  color: #52525B;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.rs-set-pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}
.rs-set-body {
  flex: 1;
  min-height: 0;
  padding: 18px 22px 22px;
  overflow-y: auto;
  overflow-x: hidden;
  display: flex;
  flex-direction: column;
  gap: 16px;
  scrollbar-width: thin;
  scrollbar-color: rgba(255, 255, 255, 0.14) transparent;
}
.rs-set-body::-webkit-scrollbar {
  width: 5px;
}
.rs-set-body::-webkit-scrollbar-track {
  background: transparent;
}
.rs-set-body::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.12);
  border-radius: 999px;
}
.rs-set-pane-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 10px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.07);
}
.rs-set-pane-title-wrap {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.rs-set-pane-title {
  font-size: 13.5px;
  font-weight: 600;
  color: #FAFAFA;
  letter-spacing: -0.01em;
}
.rs-set-pane-desc {
  font-size: 11.5px;
  color: #71717A;
}
.rs-set-section {
  display: flex;
  flex-direction: column;
  gap: 11px;
}
.rs-set-section-head {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  font-weight: 600;
  color: #E4E4E7;
  letter-spacing: 0.01em;
}
.rs-set-section-sub {
  margin-left: auto;
  font-size: 10.5px;
  font-weight: 400;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  color: #71717A;
}
.rs-set-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 38px;
}
.rs-set-row-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.rs-set-row-title {
  font-size: 12.5px;
  font-weight: 500;
  color: #E4E4E7;
}
.rs-set-row-hint {
  font-size: 11px;
  color: #71717A;
  line-height: 1.35;
}
.rs-set-seg {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 7px;
  background: rgba(255, 255, 255, 0.035);
  border: 1px solid rgba(255, 255, 255, 0.08);
  gap: 2px;
  flex-shrink: 0;
}
.rs-set-seg-btn {
  height: 24px;
  padding: 0 9px;
  border-radius: 5px;
  border: none;
  background: transparent;
  color: #A1A1AA;
  font-size: 11.5px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  cursor: pointer;
  transition: background 0.13s ease, color 0.13s ease;
}
.rs-set-seg-btn:hover:not(:disabled) {
  color: #FAFAFA;
}
.rs-set-seg-btn.is-active {
  background: rgba(255, 255, 255, 0.12);
  color: #FAFAFA;
}
.rs-set-seg-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.rs-set-toggle {
  position: relative;
  display: inline-flex;
  align-items: center;
  width: 34px;
  height: 20px;
  padding: 2px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.12);
  background: rgba(255, 255, 255, 0.06);
  cursor: pointer;
  flex-shrink: 0;
  transition: background 0.16s ease, border-color 0.16s ease;
}
.rs-set-toggle.is-on {
  background: #FAFAFA;
  border-color: #FAFAFA;
}
.rs-set-toggle:disabled {
  opacity: 0.36;
  cursor: not-allowed;
}
.rs-set-toggle-thumb {
  width: 14px;
  height: 14px;
  border-radius: 999px;
  background: #A1A1AA;
  transform: translateX(0);
  transition: transform 0.16s cubic-bezier(0.16, 1, 0.3, 1), background 0.16s ease;
}
.rs-set-toggle.is-on .rs-set-toggle-thumb {
  background: #09090B;
  transform: translateX(14px);
}
.rs-set-provider-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 6px;
}
.rs-set-provider-tile {
  height: 34px;
  padding: 0 6px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.025);
  color: #A1A1AA;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rs-set-provider-tile:hover {
  background: rgba(255, 255, 255, 0.06);
  color: #FAFAFA;
}
.rs-set-provider-tile.is-active {
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(255, 255, 255, 0.34);
  color: #FAFAFA;
}
.rs-set-fields {
  display: flex;
  flex-direction: column;
  gap: 9px;
}
.rs-set-fields-2col {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 9px;
}
.rs-set-label {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.rs-set-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: #A1A1AA;
}
.rs-set-label-meta {
  font-size: 10.5px;
  color: #71717A;
  font-variant-numeric: tabular-nums;
}
.rs-set-input-wrap {
  position: relative;
  display: flex;
  align-items: center;
}
.rs-set-input,
.rs-set-select,
.rs-set-textarea {
  width: 100%;
  box-sizing: border-box;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(9, 9, 11, 0.78);
  color: #FAFAFA;
  font-size: 12px;
  outline: none;
  transition: border-color 0.14s ease;
}
.rs-set-input,
.rs-set-select {
  height: 32px;
  padding: 0 10px;
}
.rs-set-input {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.rs-set-select {
  width: auto;
  min-width: 104px;
  cursor: pointer;
}
.rs-set-textarea {
  min-height: 62px;
  padding: 8px 10px;
  resize: vertical;
  line-height: 1.45;
  font-family: inherit;
}
.rs-set-input:focus,
.rs-set-select:focus,
.rs-set-textarea:focus {
  border-color: rgba(255, 255, 255, 0.28);
}
.rs-set-input::placeholder,
.rs-set-textarea::placeholder {
  color: #52525B;
}
.rs-set-input.has-suffix {
  padding-right: 32px;
}
.rs-set-path-hint {
  font-size: 10.5px;
  color: #52525B;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rs-set-eye-btn {
  position: absolute;
  right: 4px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 5px;
  border: none;
  background: transparent;
  color: #71717A;
  cursor: pointer;
}
.rs-set-eye-btn:hover {
  color: #FAFAFA;
}
.rs-set-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.rs-set-btn-group {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.rs-set-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.11);
  background: rgba(255, 255, 255, 0.04);
  color: #E4E4E7;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-set-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.09);
  border-color: rgba(255, 255, 255, 0.2);
  color: #FAFAFA;
}
.rs-set-btn:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}
.rs-set-btn.is-primary {
  background: #FAFAFA;
  border-color: #FAFAFA;
  color: #09090B;
}
.rs-set-btn.is-primary:hover:not(:disabled) {
  background: #E4E4E7;
  border-color: #E4E4E7;
  color: #09090B;
}
.rs-set-danger-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.02);
  color: #A1A1AA;
  font-size: 11.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-set-danger-btn.is-compact {
  height: 26px;
}
.rs-set-danger-btn:hover:not(:disabled) {
  border-color: rgba(239, 68, 68, 0.45);
  background: rgba(239, 68, 68, 0.12);
  color: #FCA5A5;
}
.rs-set-danger-btn.is-confirm {
  border-color: rgba(239, 68, 68, 0.62);
  background: rgba(239, 68, 68, 0.2);
  color: #FECACA;
}
.rs-set-danger-btn:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}
.rs-set-feedback {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-variant-numeric: tabular-nums;
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rs-set-feedback.is-ok {
  color: #6EE7B7;
}
.rs-set-feedback.is-err {
  color: #FCA5A5;
}
.rs-set-divider {
  height: 1px;
  background: rgba(255, 255, 255, 0.07);
  flex-shrink: 0;
}
.rs-set-status-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 11px 13px;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(9, 9, 11, 0.55);
}
.rs-set-status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
}
.rs-set-status-key {
  color: #71717A;
  flex-shrink: 0;
}
.rs-set-status-val {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: #E4E4E7;
  font-variant-numeric: tabular-nums;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rs-set-status-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
}
.rs-set-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex-shrink: 0;
}
.rs-set-banner {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 10px;
  border-radius: 8px;
  font-size: 11.5px;
  line-height: 1.4;
}
.rs-set-banner.is-env {
  border: 1px solid rgba(16, 185, 129, 0.24);
  background: rgba(16, 185, 129, 0.08);
  color: #A7F3D0;
}
.rs-set-banner.is-demo {
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.035);
  color: #D4D4D8;
}
.rs-set-preset-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 2px;
}
.rs-set-preset-chip {
  height: 22px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(255, 255, 255, 0.03);
  color: #A1A1AA;
  font-size: 10.5px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-set-preset-chip:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #FAFAFA;
}
.rs-set-preset-chip.is-active {
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(255, 255, 255, 0.3);
  color: #FAFAFA;
}
.rs-set-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 22px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(9, 9, 11, 0.45);
  flex-shrink: 0;
}
.rs-set-footer-note {
  font-size: 11px;
  color: #71717A;
}
.rs-set-hidden-input {
  display: none;
}
`;

interface ToggleSwitchProps {
  checked: boolean;
  disabled?: boolean;
  label: string;
  onChange: (next: boolean) => void;
}

function ToggleSwitch({
  checked,
  disabled = false,
  label,
  onChange,
}: ToggleSwitchProps): React.ReactElement {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      className={`rs-set-toggle${checked ? ' is-on' : ''}`}
      onClick={() => onChange(!checked)}
    >
      <span className="rs-set-toggle-thumb" />
    </button>
  );
}

interface SegmentedOption<T extends string | number> {
  value: T;
  label: string;
}

interface SegmentedControlProps<T extends string | number> {
  value: T;
  options: readonly SegmentedOption<T>[];
  ariaLabel: string;
  disabled?: boolean;
  onChange: (next: T) => void;
}

function SegmentedControl<T extends string | number>({
  value,
  options,
  ariaLabel,
  disabled = false,
  onChange,
}: SegmentedControlProps<T>): React.ReactElement {
  return (
    <div className="rs-set-seg" role="radiogroup" aria-label={ariaLabel}>
      {options.map((opt) => (
        <button
          key={String(opt.value)}
          type="button"
          role="radio"
          aria-checked={value === opt.value}
          disabled={disabled}
          className={`rs-set-seg-btn${value === opt.value ? ' is-active' : ''}`}
          onClick={() => onChange(opt.value)}
        >
          {opt.label}
        </button>
      ))}
    </div>
  );
}

function FeedbackPill({ feedback }: { feedback: FeedbackState | null }): React.ReactElement | null {
  if (!feedback) {
    return null;
  }
  return (
    <span
      className={`rs-set-feedback${feedback.kind === 'ok' ? ' is-ok' : ' is-err'}`}
      title={feedback.text}
    >
      {feedback.kind === 'ok' ? (
        <CheckCircle2 size={12} strokeWidth={1.5} />
      ) : (
        <AlertCircle size={12} strokeWidth={1.5} />
      )}
      <span>{feedback.text}</span>
    </span>
  );
}

export function ByokSettingsModal({
  open,
  initialTab = 'ai',
  onClose,
  config,
  status,
  preferences,
  storageStats = null,
  rules,
  isStaticDemo = false,
  onSaveConfig,
  onClearApiKey,
  onTestByok,
  onSavePreferences,
  onEnableReplayCfg,
  onSyncMatches,
  onRefreshStorageStats,
  onClearStorage,
  onImportRules,
  onOpenShortcuts,
  onShutdownEngine,
}: ByokSettingsModalProps): React.ReactElement | null {
  const [activeTab, setActiveTab] = useState<SettingsSectionId>(initialTab);
  const [prefsDraft, setPrefsDraft] = useState<AppPreferences>(preferences ?? DEFAULT_PREFS);

  const [provider, setProvider] = useState<ProviderId>('gemini');
  const [apiKey, setApiKey] = useState<string>('');
  const [baseUrl, setBaseUrl] = useState<string>(getPreset('gemini').baseUrl);
  const [model, setModel] = useState<string>(getPreset('gemini').model);
  const [showKey, setShowKey] = useState<boolean>(false);

  const [savingConfig, setSavingConfig] = useState<boolean>(false);
  const [clearingKey, setClearingKey] = useState<boolean>(false);
  const [confirmClearKey, setConfirmClearKey] = useState<boolean>(false);
  const [testing, setTesting] = useState<boolean>(false);
  const [enablingCfg, setEnablingCfg] = useState<boolean>(false);
  const [syncing, setSyncing] = useState<boolean>(false);
  const [savingPrefs, setSavingPrefs] = useState<boolean>(false);
  const [clearingTarget, setClearingTarget] = useState<
    'assets_cache' | 'audits' | 'archived_matches' | null
  >(null);
  const [confirmClearTarget, setConfirmClearTarget] = useState<
    'assets_cache' | 'audits' | 'archived_matches' | null
  >(null);
  const [confirmShutdown, setConfirmShutdown] = useState<boolean>(false);
  const [shuttingDown, setShuttingDown] = useState<boolean>(false);

  const [studioFeedback, setStudioFeedback] = useState<FeedbackState | null>(null);
  const [leagueFeedback, setLeagueFeedback] = useState<FeedbackState | null>(null);
  const [cfgFeedback, setCfgFeedback] = useState<FeedbackState | null>(null);
  const [aiFeedback, setAiFeedback] = useState<FeedbackState | null>(null);
  const [coachFeedback, setCoachFeedback] = useState<FeedbackState | null>(null);
  const [storageFeedback, setStorageFeedback] = useState<FeedbackState | null>(null);
  const [backupFeedback, setBackupFeedback] = useState<FeedbackState | null>(null);
  const [systemFeedback, setSystemFeedback] = useState<FeedbackState | null>(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);
  const [updateCheck, setUpdateCheck] = useState<UpdateCheckState>({ status: 'idle' });

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const refreshStatsRef = useRef(onRefreshStorageStats);
  refreshStatsRef.current = onRefreshStorageStats;
  const wasOpenRef = useRef(false);
  const refreshedTabsRef = useRef<Set<SettingsSectionId>>(new Set());

  const showTimedFeedback = useCallback(
    (
      setter: React.Dispatch<React.SetStateAction<FeedbackState | null>>,
      state: FeedbackState,
      ms = 2400,
    ) => {
      setter(state);
      if (state.kind === 'ok' && ms > 0) {
        window.setTimeout(() => {
          setter((prev) => (prev === state ? null : prev));
        }, ms);
      }
    },
    [],
  );

  // Sync draft state when modal opens
  useEffect(() => {
    if (!open) {
      wasOpenRef.current = false;
      refreshedTabsRef.current.clear();
      return;
    }
    const justOpened = !wasOpenRef.current;
    wasOpenRef.current = true;

    if (justOpened) {
      setActiveTab(initialTab);
      setStudioFeedback(null);
      setLeagueFeedback(null);
      setCfgFeedback(null);
      setAiFeedback(null);
      setCoachFeedback(null);
      setStorageFeedback(null);
      setBackupFeedback(null);
      setSystemFeedback(null);
      setConfirmClearKey(false);
      setConfirmClearTarget(null);
      setConfirmShutdown(false);
      setShuttingDown(false);
      setShutdownMsg(null);
      setUpdateCheck({ status: 'idle' });
      setShowKey(false);
      setApiKey('');

      if (refreshStatsRef.current) {
        refreshedTabsRef.current.add(initialTab);
        void refreshStatsRef.current();
      }

      const rawProvider = config?.provider ?? status?.activeProvider ?? 'gemini';
      const nextProvider: ProviderId = isProviderId(rawProvider) ? rawProvider : 'gemini';
      const preset = getPreset(nextProvider);
      setProvider(nextProvider);
      setBaseUrl(config?.baseUrl || preset.baseUrl);
      setModel(config?.model || preset.model);
    }
  }, [open, initialTab, config, status?.activeProvider]);

  // Sync provider fields when upstream config changes (e.g. after save/clear)
  useEffect(() => {
    if (!open || !config) {
      return;
    }
    const nextProvider: ProviderId = isProviderId(config.provider) ? config.provider : 'gemini';
    const preset = getPreset(nextProvider);
    setProvider(nextProvider);
    setBaseUrl(config.baseUrl || preset.baseUrl);
    setModel(config.model || preset.model);
  }, [open, config]);

  // Keep prefs draft synced with upstream preferences when opening or updated externally
  useEffect(() => {
    if (!open) {
      return;
    }
    setPrefsDraft({ ...DEFAULT_PREFS, ...(preferences ?? {}) });
  }, [open, preferences]);

  // Refresh storage diagnostics when visiting relevant tabs
  useEffect(() => {
    if (!open || !refreshStatsRef.current) {
      return;
    }
    if (
      (activeTab === 'storage' || activeTab === 'league' || activeTab === 'system') &&
      !refreshedTabsRef.current.has(activeTab)
    ) {
      refreshedTabsRef.current.add(activeTab);
      void refreshStatsRef.current();
    }
  }, [open, activeTab]);

  // Escape closes modal safely
  useEffect(() => {
    if (!open) {
      return;
    }
    const onKeyDown = (e: KeyboardEvent): void => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [open, onClose]);

  const handleSelectTab = useCallback((next: SettingsSectionId) => {
    setActiveTab(next);
    setConfirmClearKey(false);
    setConfirmClearTarget(null);
    setConfirmShutdown(false);
  }, []);

  const persistPreferences = useCallback(
    async (
      nextPrefs: AppPreferences,
      feedbackSetter: React.Dispatch<React.SetStateAction<FeedbackState | null>>,
      successText = '已保存',
    ) => {
      setPrefsDraft(nextPrefs);
      if (!onSavePreferences) {
        showTimedFeedback(feedbackSetter, { kind: 'ok', text: successText });
        return;
      }
      setSavingPrefs(true);
      try {
        const res = await onSavePreferences(nextPrefs);
        if (res === false || res === null) {
          feedbackSetter({ kind: 'err', text: '保存失败' });
          return;
        }
        showTimedFeedback(feedbackSetter, { kind: 'ok', text: successText });
      } catch (err: unknown) {
        const text = err instanceof Error && err.message ? err.message : '保存失败';
        feedbackSetter({ kind: 'err', text });
      } finally {
        setSavingPrefs(false);
      }
    },
    [onSavePreferences, showTimedFeedback],
  );

  const patchPreference = useCallback(
    <K extends keyof AppPreferences>(
      key: K,
      value: AppPreferences[K],
      feedbackSetter: React.Dispatch<React.SetStateAction<FeedbackState | null>>,
    ) => {
      const next: AppPreferences = { ...prefsDraft, [key]: value };
      void persistPreferences(next, feedbackSetter);
    },
    [prefsDraft, persistPreferences],
  );

  const handleSelectProvider = useCallback((next: ProviderId) => {
    const preset = getPreset(next);
    setProvider(next);
    setBaseUrl(preset.baseUrl);
    setModel(preset.model);
    setApiKey('');
    setConfirmClearKey(false);
    setAiFeedback(null);
  }, []);

  const buildPayload = useCallback(
    (overrideKey?: string): ByokConfigInput => {
      const preset = getPreset(provider);
      const normalizedModel = normalizeModelAlias(provider, model);
      return {
        provider,
        model: normalizedModel || preset.model,
        baseUrl: baseUrl.trim() || preset.baseUrl,
        apiKey: overrideKey !== undefined ? overrideKey : apiKey.trim(),
      };
    },
    [provider, model, baseUrl, apiKey],
  );

  const handleSaveConfig = useCallback(async () => {
    if (savingConfig) {
      return;
    }
    setSavingConfig(true);
    setConfirmClearKey(false);
    setAiFeedback(null);
    try {
      const result = await onSaveConfig(buildPayload());
      if (result === null || result === false) {
        setAiFeedback({ kind: 'err', text: '保存失败' });
        return;
      }
      setApiKey('');
      showTimedFeedback(setAiFeedback, { kind: 'ok', text: '已保存配置' });
    } catch (err: unknown) {
      const text = err instanceof Error && err.message ? err.message : '保存失败';
      setAiFeedback({ kind: 'err', text });
    } finally {
      setSavingConfig(false);
    }
  }, [savingConfig, onSaveConfig, buildPayload, showTimedFeedback]);

  const handleClearKey = useCallback(async () => {
    if (clearingKey) {
      return;
    }
    if (!confirmClearKey) {
      setConfirmClearKey(true);
      return;
    }
    setClearingKey(true);
    setAiFeedback(null);
    try {
      const result = onClearApiKey
        ? await onClearApiKey()
        : await onSaveConfig(buildPayload('__CLEAR__'));
      if (result === null || result === false) {
        setAiFeedback({ kind: 'err', text: '清除失败' });
        return;
      }
      setApiKey('');
      setConfirmClearKey(false);
      showTimedFeedback(setAiFeedback, { kind: 'ok', text: '已清除密钥' });
    } catch (err: unknown) {
      const text = err instanceof Error && err.message ? err.message : '清除失败';
      setAiFeedback({ kind: 'err', text });
    } finally {
      setClearingKey(false);
    }
  }, [clearingKey, confirmClearKey, onClearApiKey, onSaveConfig, buildPayload, showTimedFeedback]);

  const handleTest = useCallback(async () => {
    if (testing) {
      return;
    }
    setTesting(true);
    setConfirmClearKey(false);
    setAiFeedback(null);
    try {
      const res = await onTestByok(buildPayload());
      if (res.ok) {
        showTimedFeedback(
          setAiFeedback,
          { kind: 'ok', text: `ok · ${Math.max(0, Math.round(res.latencyMs))}ms` },
          3600,
        );
      } else {
        setAiFeedback({
          kind: 'err',
          text: res.error?.trim() || '连接失败',
        });
      }
    } catch (err: unknown) {
      const text = err instanceof Error && err.message ? err.message : '连接测试失败';
      setAiFeedback({ kind: 'err', text });
    } finally {
      setTesting(false);
    }
  }, [testing, onTestByok, buildPayload, showTimedFeedback]);

  const handleToggleReplayCfg = useCallback(
    async (enabled: boolean) => {
      if (enablingCfg) {
        return;
      }
      setEnablingCfg(true);
      setCfgFeedback(null);
      try {
        const result = await onEnableReplayCfg(enabled);
        if (result === null || result === false) {
          setCfgFeedback({ kind: 'err', text: '写入失败' });
          return;
        }
        showTimedFeedback(setCfgFeedback, {
          kind: 'ok',
          text: enabled ? '已写入 EnableReplayApi=1' : '已恢复 EnableReplayApi=0',
        });
      } catch (err: unknown) {
        const text = err instanceof Error && err.message ? err.message : '写入失败';
        setCfgFeedback({ kind: 'err', text });
      } finally {
        setEnablingCfg(false);
      }
    },
    [enablingCfg, onEnableReplayCfg, showTimedFeedback],
  );

  const handleSync = useCallback(async () => {
    if (!onSyncMatches || syncing) {
      return;
    }
    setSyncing(true);
    setLeagueFeedback(null);
    try {
      await onSyncMatches();
      showTimedFeedback(setLeagueFeedback, { kind: 'ok', text: '已完成扫描同步' });
    } catch (err: unknown) {
      const text = err instanceof Error && err.message ? err.message : '同步失败';
      setLeagueFeedback({ kind: 'err', text });
    } finally {
      setSyncing(false);
    }
  }, [onSyncMatches, syncing, showTimedFeedback]);

  const handleClearStorageClick = useCallback(
    async (target: 'assets_cache' | 'audits' | 'archived_matches', doneText: string) => {
      if (!onClearStorage || clearingTarget) {
        return;
      }
      if (confirmClearTarget !== target) {
        setConfirmClearTarget(target);
        return;
      }
      setClearingTarget(target);
      setStorageFeedback(null);
      try {
        const res = await onClearStorage(target);
        if (res === false || res === null) {
          setStorageFeedback({ kind: 'err', text: '清理失败' });
          return;
        }
        setConfirmClearTarget(null);
        showTimedFeedback(setStorageFeedback, { kind: 'ok', text: doneText });
      } catch (err: unknown) {
        const text = err instanceof Error && err.message ? err.message : '清理失败';
        setStorageFeedback({ kind: 'err', text });
      } finally {
        setClearingTarget(null);
      }
    },
    [onClearStorage, clearingTarget, confirmClearTarget, showTimedFeedback],
  );

  const handleExportRules = useCallback(() => {
    try {
      const payload = JSON.stringify(rules ?? [], null, 2);
      const blob = new Blob([payload], { type: 'application/json;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = 'riftsensei-rules.json';
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
      URL.revokeObjectURL(url);
      showTimedFeedback(setBackupFeedback, {
        kind: 'ok',
        text: `已导出 ${(rules ?? []).length} 条信条`,
      });
    } catch {
      setBackupFeedback({ kind: 'err', text: '导出失败' });
    }
  }, [rules, showTimedFeedback]);

  const handleImportFile = useCallback(
    async (e: React.ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0];
      e.target.value = '';
      if (!file || !onImportRules) {
        return;
      }
      setBackupFeedback(null);
      try {
        const rawText = await file.text();
        const parsed: unknown = JSON.parse(rawText);
        const imported = parseImportedRules(parsed);
        if (!imported) {
          setBackupFeedback({ kind: 'err', text: 'JSON 格式无效' });
          return;
        }
        await onImportRules(imported, false);
        showTimedFeedback(setBackupFeedback, {
          kind: 'ok',
          text: `已导入 ${imported.length} 条信条`,
        });
      } catch (err: unknown) {
        const text = err instanceof Error && err.message ? err.message : '导入失败';
        setBackupFeedback({ kind: 'err', text });
      }
    },
    [onImportRules, showTimedFeedback],
  );

  const handleCheckUpdate = useCallback(async () => {
    if (updateCheck.status === 'checking') {
      return;
    }
    const currentVer = storageStats?.appVersion || status?.appVersion || 'v1.3.0';
    setUpdateCheck({ status: 'checking' });
    try {
      const resp = await fetch(
        'https://api.github.com/repos/eren-YU/RiftSensei/releases/latest',
        { headers: { Accept: 'application/vnd.github+json' } },
      );
      if (!resp.ok) {
        throw new Error(`HTTP ${resp.status}`);
      }
      const data = (await resp.json()) as { tag_name?: string; html_url?: string };
      const latestTag = typeof data.tag_name === 'string' ? data.tag_name.trim() : '';
      if (!latestTag) {
        throw new Error('empty tag');
      }
      const rawUrl = typeof data.html_url === 'string' ? data.html_url.trim() : '';
      const safeUrl = rawUrl.startsWith('https://')
        ? rawUrl
        : 'https://github.com/eren-YU/RiftSensei/releases/latest';
      if (compareSemver(latestTag, currentVer) > 0) {
        setUpdateCheck({ status: 'available', latestTag, url: safeUrl });
      } else {
        setUpdateCheck({ status: 'latest', current: currentVer });
      }
    } catch {
      setUpdateCheck({ status: 'error' });
    }
  }, [updateCheck.status, storageStats?.appVersion, status?.appVersion]);

  const handleShutdown = useCallback(async () => {
    if (!onShutdownEngine || shuttingDown) {
      return;
    }
    if (!confirmShutdown) {
      setConfirmShutdown(true);
      return;
    }
    setShuttingDown(true);
    setShutdownMsg(null);
    try {
      await onShutdownEngine();
      setShutdownMsg('后台服务正在退出…');
    } catch (err: unknown) {
      const text = err instanceof Error && err.message ? err.message : '关闭失败';
      setShutdownMsg(text);
      setConfirmShutdown(false);
    } finally {
      setShuttingDown(false);
    }
  }, [onShutdownEngine, shuttingDown, confirmShutdown]);

  if (!open) {
    return null;
  }

  const preset = getPreset(provider);
  const envLoaded = status?.credentialSource === 'env';
  const envModelLabel = config?.model || status?.activeModel || 'deepseek-v4.1-flash-1214';
  const sameSavedProvider = config?.provider === provider && Boolean(config?.hasApiKey);
  const hasKeyToClear = Boolean(config?.hasApiKey) || apiKey.trim() !== '';
  const keyPlaceholder = sameSavedProvider
    ? `已保存 (${config?.apiKeyMasked || '••••••••'})，留空保持不变`
    : preset.keyPlaceholder;

  const lcuConnected = Boolean(status?.lcuConnected);
  const replayApiReady = Boolean(status?.replayApiReady);
  const replayCfgEnabled = Boolean(status?.replayCfgEnabled);
  const archivedCount = storageStats?.archivedMatchCount ?? status?.archivedMatchCount ?? 0;
  const maxArchived = storageStats?.maxArchivedMatches ?? prefsDraft.maxArchivedMatches;
  const ruleCount = rules?.length ?? storageStats?.rulesCount ?? 0;
  const versionLabel = storageStats?.appVersion || status?.appVersion || 'v1.3.0';
  const launchAtLoginSupported = Boolean(storageStats?.launchAtLoginSupported);
  const detectedCfgHint = storageStats?.detectedGameCfgPath;
  const detectedReplayHint = storageStats?.detectedReplayDirs?.[0];

  return (
    <>
      <style>{SETTINGS_CSS}</style>
      <div
        className="rs-set-backdrop"
        role="presentation"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) {
            onClose();
          }
        }}
      >
        <div
          className="rs-set-shell"
          role="dialog"
          aria-modal="true"
          aria-label="设置中心"
        >
          <div className="rs-set-header">
            <div className="rs-set-header-left">
              <span className="rs-set-title">设置</span>
              <span className="rs-set-kbd">⌘,</span>
            </div>
            <div className="rs-set-header-right">
              <span className="rs-set-kbd">Esc</span>
              <button
                type="button"
                className="rs-set-close"
                aria-label="关闭设置"
                onClick={onClose}
              >
                <X size={15} strokeWidth={1.5} />
              </button>
            </div>
          </div>

          <div className="rs-set-grid">
            <nav className="rs-set-nav" aria-label="设置分类">
              {NAV_ITEMS.map(({ id, label, Icon }) => (
                <button
                  key={id}
                  type="button"
                  className={`rs-set-nav-item${activeTab === id ? ' is-active' : ''}`}
                  aria-current={activeTab === id ? 'page' : undefined}
                  onClick={() => handleSelectTab(id)}
                >
                  <Icon size={14} strokeWidth={1.5} />
                  <span>{label}</span>
                </button>
              ))}
              <div className="rs-set-nav-spacer" />
              <div className="rs-set-nav-meta">
                {versionLabel}
                {isStaticDemo ? ' · Demo' : ''}
              </div>
            </nav>

            <div className="rs-set-pane">
              <div className="rs-set-body">
                {activeTab === 'studio' && (
                  <>
                    <div className="rs-set-pane-head">
                      <div className="rs-set-pane-title-wrap">
                        <span className="rs-set-pane-title">舞台与导播</span>
                        <span className="rs-set-pane-desc">画布底图、3D 导播参数与对局展示偏好</span>
                      </div>
                      <FeedbackPill feedback={studioFeedback} />
                    </div>

                    <section className="rs-set-section">
                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">默认峡谷底图</span>
                          <span className="rs-set-row-hint">切换 2D 战术舞台默认渲染风格</span>
                        </div>
                        <SegmentedControl<'terrain' | 'wireframe'>
                          ariaLabel="默认峡谷底图"
                          value={prefsDraft.defaultTerrainMode}
                          options={[
                            { value: 'terrain', label: '石墨地形' },
                            { value: 'wireframe', label: '极简线稿' },
                          ]}
                          onChange={(next) =>
                            patchPreference('defaultTerrainMode', next, setStudioFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">3D 导播默认预滚</span>
                          <span className="rs-set-row-hint">跳转关键转折点时提前回退的秒数</span>
                        </div>
                        <SegmentedControl<number>
                          ariaLabel="3D 导播默认预滚"
                          value={prefsDraft.defaultPreRollSec}
                          options={[
                            { value: 3, label: '3s' },
                            { value: 5, label: '5s' },
                            { value: 8, label: '8s' },
                          ]}
                          onChange={(next) =>
                            patchPreference('defaultPreRollSec', next, setStudioFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">默认回放慢放倍速</span>
                          <span className="rs-set-row-hint">拉起官方 3D 回放时的默认播放速度</span>
                        </div>
                        <SegmentedControl<number>
                          ariaLabel="默认回放慢放倍速"
                          value={prefsDraft.defaultReplaySpeed}
                          options={[
                            { value: 0.25, label: '0.25×' },
                            { value: 0.5, label: '0.5×' },
                            { value: 1, label: '1.0×' },
                          ]}
                          onChange={(next) =>
                            patchPreference('defaultReplaySpeed', next, setStudioFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">未花金币告警阈值</span>
                          <span className="rs-set-row-hint">时间轴与复盘热力图中标注高风险阵亡的门槛</span>
                        </div>
                        <SegmentedControl<number>
                          ariaLabel="未花金币告警阈值"
                          value={prefsDraft.unspentGoldAlert}
                          options={[
                            { value: 1000, label: '1000g' },
                            { value: 1200, label: '1200g' },
                            { value: 1500, label: '1500g' },
                          ]}
                          onChange={(next) =>
                            patchPreference('unspentGoldAlert', next, setStudioFeedback)
                          }
                        />
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">新对局结束自动切入舞台</span>
                          <span className="rs-set-row-hint">监听到刚完成的对局后自动选中并载入</span>
                        </div>
                        <ToggleSwitch
                          label="新对局结束自动切入舞台"
                          checked={prefsDraft.autoFocusNewMatch}
                          onChange={(next) =>
                            patchPreference('autoFocusNewMatch', next, setStudioFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">显示内置 5 场沙盒演示对局</span>
                          <span className="rs-set-row-hint">无真实战绩或体验功能时在列表保留演示局</span>
                        </div>
                        <ToggleSwitch
                          label="显示内置 5 场沙盒演示对局"
                          checked={prefsDraft.showSandboxMatches}
                          onChange={(next) =>
                            patchPreference('showSandboxMatches', next, setStudioFeedback)
                          }
                        />
                      </div>
                    </section>
                  </>
                )}

                {activeTab === 'league' && (
                  <>
                    <div className="rs-set-pane-head">
                      <div className="rs-set-pane-title-wrap">
                        <span className="rs-set-pane-title">客户端与回放源</span>
                        <span className="rs-set-pane-desc">LCU 监听、Replay API 开关与本地目录覆写</span>
                      </div>
                      <FeedbackPill feedback={cfgFeedback ?? leagueFeedback} />
                    </div>

                    <section className="rs-set-section">
                      <div className="rs-set-status-card">
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">客户端连接</span>
                          <span className="rs-set-status-val">
                            <span
                              className="rs-set-dot"
                              style={{ background: lcuConnected ? '#10B981' : '#F59E0B' }}
                            />
                            <span>
                              {lcuConnected ? 'LCU 已连接' : '沙盒演示'}
                              {lcuConnected && status?.sgpServerId
                                ? ` · ${status.sgpServerId}`
                                : ''}
                            </span>
                          </span>
                        </div>

                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">回放接口</span>
                          <span className="rs-set-status-val">
                            <span
                              className="rs-set-dot"
                              style={{ background: replayApiReady ? '#10B981' : '#52525B' }}
                            />
                            <span>{replayApiReady ? 'Replay API 就绪' : '待开启'}</span>
                          </span>
                        </div>

                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">game.cfg 参数</span>
                          <span className="rs-set-status-val">
                            <span
                              className="rs-set-dot"
                              style={{ background: replayCfgEnabled ? '#10B981' : '#52525B' }}
                            />
                            <span>
                              {replayCfgEnabled
                                ? 'EnableReplayApi=1 已启用'
                                : 'EnableReplayApi 未开启'}
                            </span>
                          </span>
                        </div>
                      </div>

                      <div className="rs-set-btn-group">
                        <button
                          type="button"
                          className="rs-set-btn"
                          disabled={enablingCfg}
                          onClick={() => void handleToggleReplayCfg(true)}
                        >
                          {enablingCfg ? (
                            <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <ShieldCheck size={13} strokeWidth={1.5} />
                          )}
                          <span>启用 EnableReplayApi=1</span>
                        </button>
                        <button
                          type="button"
                          className="rs-set-btn"
                          disabled={enablingCfg}
                          onClick={() => void handleToggleReplayCfg(false)}
                        >
                          <span>关闭并恢复 EnableReplayApi=0</span>
                        </button>
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">历史战绩自动拉取场次</span>
                          <span className="rs-set-row-hint">同步最近战绩时拉取的最大对局数量</span>
                        </div>
                        <SegmentedControl<number>
                          ariaLabel="历史战绩自动拉取场次"
                          value={prefsDraft.historySyncLimit}
                          options={[
                            { value: 10, label: '10 场' },
                            { value: 20, label: '20 场' },
                            { value: 50, label: '50 场' },
                          ]}
                          onChange={(next) =>
                            patchPreference('historySyncLimit', next, setLeagueFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-actions">
                        <button
                          type="button"
                          className="rs-set-btn"
                          disabled={syncing || !onSyncMatches}
                          onClick={() => void handleSync()}
                        >
                          {syncing ? (
                            <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <RefreshCw size={13} strokeWidth={1.5} />
                          )}
                          <span>立即扫描同步</span>
                        </button>
                        <span className="rs-set-section-sub">127.0.0.1:2999</span>
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-section-head">
                        <FolderOpen size={13} strokeWidth={1.5} />
                        <span>路径覆写（可选）</span>
                      </div>
                      <div className="rs-set-fields">
                        <label className="rs-set-label">
                          <span className="rs-set-label-row">
                            <span>客户端安装目录</span>
                            <span className="rs-set-label-meta">leagueInstallDir</span>
                          </span>
                          <input
                            type="text"
                            className="rs-set-input"
                            placeholder="留空自动检测客户端目录"
                            value={prefsDraft.leagueInstallDir}
                            spellCheck={false}
                            onChange={(e) =>
                              setPrefsDraft((prev) => ({
                                ...prev,
                                leagueInstallDir: e.target.value,
                              }))
                            }
                          />
                        </label>

                        <label className="rs-set-label">
                          <span className="rs-set-label-row">
                            <span>game.cfg 路径</span>
                            <span className="rs-set-label-meta">gameCfgPath</span>
                          </span>
                          <input
                            type="text"
                            className="rs-set-input"
                            placeholder={detectedCfgHint || '留空自动查找 Game/Config/game.cfg'}
                            value={prefsDraft.gameCfgPath}
                            spellCheck={false}
                            onChange={(e) =>
                              setPrefsDraft((prev) => ({
                                ...prev,
                                gameCfgPath: e.target.value,
                              }))
                            }
                          />
                          {detectedCfgHint && (
                            <span className="rs-set-path-hint" title={detectedCfgHint}>
                              {`自动检测到: ${detectedCfgHint}`}
                            </span>
                          )}
                        </label>

                        <label className="rs-set-label">
                          <span className="rs-set-label-row">
                            <span>ROFL 回放目录</span>
                            <span className="rs-set-label-meta">replayFolderDir</span>
                          </span>
                          <input
                            type="text"
                            className="rs-set-input"
                            placeholder={detectedReplayHint || '留空自动扫描默认 Replays 目录'}
                            value={prefsDraft.replayFolderDir}
                            spellCheck={false}
                            onChange={(e) =>
                              setPrefsDraft((prev) => ({
                                ...prev,
                                replayFolderDir: e.target.value,
                              }))
                            }
                          />
                          {detectedReplayHint && (
                            <span className="rs-set-path-hint" title={detectedReplayHint}>
                              {`自动检测到: ${detectedReplayHint}`}
                            </span>
                          )}
                        </label>
                      </div>

                      <div className="rs-set-actions">
                        <button
                          type="button"
                          className="rs-set-btn is-primary"
                          disabled={savingPrefs}
                          onClick={() =>
                            void persistPreferences(
                              prefsDraft,
                              setLeagueFeedback,
                              '已保存路径与偏好',
                            )
                          }
                        >
                          {savingPrefs ? (
                            <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <Save size={13} strokeWidth={1.5} />
                          )}
                          <span>保存路径与偏好</span>
                        </button>
                      </div>
                    </section>
                  </>
                )}

                {activeTab === 'ai' && (
                  <>
                    <div className="rs-set-pane-head">
                      <div className="rs-set-pane-title-wrap">
                        <span className="rs-set-pane-title">AI 网关与自动化</span>
                        <span className="rs-set-pane-desc">BYOK 多模型直连凭证、赛后审片与教练偏好</span>
                      </div>
                      <FeedbackPill feedback={aiFeedback ?? coachFeedback} />
                    </div>

                    {isStaticDemo && (
                      <div className="rs-set-banner is-demo">
                        <ShieldCheck size={13} strokeWidth={1.5} style={{ flexShrink: 0 }} />
                        <span>浏览器直连模式 · 密钥保存在当前浏览器 localStorage，可随时一键清除</span>
                      </div>
                    )}

                    {envLoaded && (
                      <div className="rs-set-banner is-env">
                        <KeyRound size={13} strokeWidth={1.5} style={{ flexShrink: 0 }} />
                        <span>{`已自动加载本地凭证 (.env · ${envModelLabel})`}</span>
                      </div>
                    )}

                    <section className="rs-set-section">
                      <div className="rs-set-provider-grid" role="radiogroup" aria-label="模型提供商">
                        {PROVIDER_PRESETS.map((item) => (
                          <button
                            key={item.id}
                            type="button"
                            role="radio"
                            aria-checked={provider === item.id}
                            className={`rs-set-provider-tile${provider === item.id ? ' is-active' : ''}`}
                            onClick={() => handleSelectProvider(item.id)}
                          >
                            {item.label}
                          </button>
                        ))}
                      </div>

                      <div className="rs-set-fields">
                        <label className="rs-set-label">
                          <span className="rs-set-label-row">
                            <span>API Key</span>
                            <span className="rs-set-label-meta">
                              {preset.needsKey
                                ? sameSavedProvider
                                  ? isStaticDemo
                                    ? '浏览器 localStorage 存储'
                                    : '本机加密掩码存储'
                                  : '必填'
                                : '本地可选'}
                            </span>
                          </span>
                          <div className="rs-set-input-wrap">
                            <input
                              type={showKey ? 'text' : 'password'}
                              className="rs-set-input has-suffix"
                              placeholder={keyPlaceholder}
                              value={apiKey}
                              autoComplete="off"
                              spellCheck={false}
                              onChange={(e) => {
                                setApiKey(e.target.value);
                                setConfirmClearKey(false);
                              }}
                            />
                            <button
                              type="button"
                              className="rs-set-eye-btn"
                              aria-label={showKey ? '隐藏密钥' : '显示密钥'}
                              onClick={() => setShowKey((prev) => !prev)}
                            >
                              {showKey ? (
                                <EyeOff size={13} strokeWidth={1.5} />
                              ) : (
                                <Eye size={13} strokeWidth={1.5} />
                              )}
                            </button>
                          </div>
                        </label>

                        <div className="rs-set-fields-2col">
                          <label className="rs-set-label">
                            <span className="rs-set-label-row">
                              <span>Base URL</span>
                            </span>
                            <input
                              type="text"
                              className="rs-set-input"
                              value={baseUrl}
                              spellCheck={false}
                              onChange={(e) => setBaseUrl(e.target.value)}
                            />
                          </label>

                          <label className="rs-set-label">
                            <span className="rs-set-label-row">
                              <span>Model ID</span>
                            </span>
                            <input
                              type="text"
                              className="rs-set-input"
                              value={model}
                              spellCheck={false}
                              onChange={(e) => setModel(e.target.value)}
                            />
                          </label>
                        </div>

                        {provider === 'deepseek' && (
                          <div className="rs-set-preset-row">
                            {DEEPSEEK_QUICK_MODELS.map((presetId) => {
                              const active = normalizeModelAlias('deepseek', model) === presetId;
                              return (
                                <button
                                  key={presetId}
                                  type="button"
                                  className={`rs-set-preset-chip${active ? ' is-active' : ''}`}
                                  onClick={() => setModel(presetId)}
                                >
                                  {presetId}
                                </button>
                              );
                            })}
                          </div>
                        )}
                      </div>

                      <div className="rs-set-actions">
                        <div className="rs-set-btn-group">
                          <button
                            type="button"
                            className="rs-set-btn is-primary"
                            disabled={savingConfig}
                            onClick={() => void handleSaveConfig()}
                          >
                            {savingConfig ? (
                              <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                            ) : (
                              <Save size={13} strokeWidth={1.5} />
                            )}
                            <span>保存配置</span>
                          </button>
                          <button
                            type="button"
                            className="rs-set-btn"
                            disabled={testing}
                            onClick={() => void handleTest()}
                          >
                            {testing ? (
                              <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                            ) : (
                              <Plug size={13} strokeWidth={1.5} />
                            )}
                            <span>测试连通</span>
                          </button>
                        </div>

                        {hasKeyToClear && (
                          <div className="rs-set-btn-group">
                            {confirmClearKey && !clearingKey && (
                              <button
                                type="button"
                                className="rs-set-danger-btn"
                                onClick={() => setConfirmClearKey(false)}
                              >
                                取消
                              </button>
                            )}
                            <button
                              type="button"
                              className={`rs-set-danger-btn${confirmClearKey ? ' is-confirm' : ''}`}
                              disabled={clearingKey}
                              onClick={() => void handleClearKey()}
                            >
                              {clearingKey ? (
                                <Loader2 size={12} strokeWidth={1.5} className="rs-set-spin" />
                              ) : (
                                <Trash2 size={12} strokeWidth={1.5} />
                              )}
                              <span>
                                {confirmClearKey
                                  ? '确认清除？'
                                  : isStaticDemo
                                    ? '一键清除浏览器密钥'
                                    : '清除已存密钥'}
                              </span>
                            </button>
                          </div>
                        )}
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-section-head">
                        <span>自动化与教练偏好</span>
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">赛后自动 AI 信条审片</span>
                          <span className="rs-set-row-hint">
                            新对局结束时自动调用已配置模型审片，默认关闭
                          </span>
                        </div>
                        <ToggleSwitch
                          label="赛后自动 AI 信条审片"
                          checked={prefsDraft.autoPostGameAudit}
                          onChange={(next) =>
                            patchPreference('autoPostGameAudit', next, setCoachFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">主玩位置</span>
                          <span className="rs-set-row-hint">帮助教练按分路视角评估对线与转线</span>
                        </div>
                        <select
                          className="rs-set-select"
                          aria-label="主玩位置"
                          value={prefsDraft.mainRole}
                          onChange={(e) =>
                            patchPreference('mainRole', e.target.value, setCoachFeedback)
                          }
                        >
                          {ROLE_OPTIONS.map((opt) => (
                            <option key={opt.value || 'ALL'} value={opt.value}>
                              {opt.label}
                            </option>
                          ))}
                        </select>
                      </div>

                      <label className="rs-set-label">
                        <span className="rs-set-label-row">
                          <span>个人关注重点</span>
                          <span className="rs-set-label-meta">
                            {`${prefsDraft.coachNote.length}/200`}
                          </span>
                        </span>
                        <textarea
                          className="rs-set-textarea"
                          maxLength={200}
                          placeholder="例如：重点盯控巢虫前未花金币与无视野脸探草丛"
                          value={prefsDraft.coachNote}
                          onChange={(e) =>
                            setPrefsDraft((prev) => ({
                              ...prev,
                              coachNote: e.target.value,
                            }))
                          }
                        />
                      </label>

                      <div className="rs-set-actions">
                        <button
                          type="button"
                          className="rs-set-btn"
                          disabled={savingPrefs}
                          onClick={() =>
                            void persistPreferences(prefsDraft, setCoachFeedback, '已保存偏好')
                          }
                        >
                          {savingPrefs ? (
                            <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <Save size={13} strokeWidth={1.5} />
                          )}
                          <span>保存教练偏好</span>
                        </button>
                      </div>
                    </section>
                  </>
                )}

                {activeTab === 'storage' && (
                  <>
                    <div className="rs-set-pane-head">
                      <div className="rs-set-pane-title-wrap">
                        <span className="rs-set-pane-title">存储与数据备份</span>
                        <span className="rs-set-pane-desc">本地缓存占用、归档上限与战术信条导入导出</span>
                      </div>
                      <FeedbackPill feedback={storageFeedback ?? backupFeedback} />
                    </div>

                    <section className="rs-set-section">
                      <div className="rs-set-status-card">
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">数据目录</span>
                          <span
                            className="rs-set-status-val rs-set-status-mono"
                            title={
                              storageStats?.dataDir ||
                              (isStaticDemo ? '浏览器 localStorage' : '~/.riftsensei')
                            }
                          >
                            {storageStats?.dataDir ||
                              (isStaticDemo ? '浏览器 localStorage' : '~/.riftsensei')}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">归档对局占用</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {`${archivedCount} / ${maxArchived} · ${formatBytes(storageStats?.archivedMatchesBytes)}`}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">图标与地图缓存</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {`${storageStats?.assetsCacheFiles ?? 0} 个文件 · ${formatBytes(storageStats?.assetsCacheBytes)}`}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">历史审片记录</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {`${storageStats?.auditMatchCount ?? 0} 场`}
                          </span>
                        </div>
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">归档对局保留上限</span>
                          <span className="rs-set-row-hint">超过上限后自动淘汰最早的历史归档</span>
                        </div>
                        <SegmentedControl<number>
                          ariaLabel="归档对局保留上限"
                          value={prefsDraft.maxArchivedMatches}
                          options={[
                            { value: 50, label: '50 场' },
                            { value: 200, label: '200 场' },
                            { value: 500, label: '500 场' },
                          ]}
                          onChange={(next) =>
                            patchPreference('maxArchivedMatches', next, setStorageFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-btn-group">
                        <button
                          type="button"
                          className={`rs-set-danger-btn${confirmClearTarget === 'assets_cache' ? ' is-confirm' : ''}`}
                          disabled={!onClearStorage || clearingTarget !== null}
                          onClick={() =>
                            void handleClearStorageClick('assets_cache', '已清理图标缓存')
                          }
                        >
                          {clearingTarget === 'assets_cache' ? (
                            <Loader2 size={12} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <Trash2 size={12} strokeWidth={1.5} />
                          )}
                          <span>
                            {confirmClearTarget === 'assets_cache' ? '确认？' : '清理图标缓存'}
                          </span>
                        </button>

                        <button
                          type="button"
                          className={`rs-set-danger-btn${confirmClearTarget === 'audits' ? ' is-confirm' : ''}`}
                          disabled={!onClearStorage || clearingTarget !== null}
                          onClick={() =>
                            void handleClearStorageClick('audits', '已清空审片记录')
                          }
                        >
                          {clearingTarget === 'audits' ? (
                            <Loader2 size={12} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <Trash2 size={12} strokeWidth={1.5} />
                          )}
                          <span>
                            {confirmClearTarget === 'audits' ? '确认？' : '清空审片记录'}
                          </span>
                        </button>

                        <button
                          type="button"
                          className={`rs-set-danger-btn${confirmClearTarget === 'archived_matches' ? ' is-confirm' : ''}`}
                          disabled={!onClearStorage || clearingTarget !== null}
                          onClick={() =>
                            void handleClearStorageClick('archived_matches', '已清空归档对局')
                          }
                        >
                          {clearingTarget === 'archived_matches' ? (
                            <Loader2 size={12} strokeWidth={1.5} className="rs-set-spin" />
                          ) : (
                            <Trash2 size={12} strokeWidth={1.5} />
                          )}
                          <span>
                            {confirmClearTarget === 'archived_matches' ? '确认？' : '清空归档对局'}
                          </span>
                        </button>
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-section-head">
                        <span>私人战术信条库备份</span>
                        <span className="rs-set-section-sub">{`${ruleCount} 条`}</span>
                      </div>
                      <div className="rs-set-btn-group">
                        <button
                          type="button"
                          className="rs-set-btn"
                          onClick={handleExportRules}
                        >
                          <Download size={13} strokeWidth={1.5} />
                          <span>导出信条 JSON</span>
                        </button>
                        <button
                          type="button"
                          className="rs-set-btn"
                          disabled={!onImportRules}
                          onClick={() => fileInputRef.current?.click()}
                        >
                          <Upload size={13} strokeWidth={1.5} />
                          <span>导入信条 JSON</span>
                        </button>
                        <input
                          ref={fileInputRef}
                          type="file"
                          accept=".json,application/json"
                          className="rs-set-hidden-input"
                          onChange={(e) => void handleImportFile(e)}
                        />
                      </div>
                    </section>
                  </>
                )}

                {activeTab === 'system' && (
                  <>
                    <div className="rs-set-pane-head">
                      <div className="rs-set-pane-title-wrap">
                        <span className="rs-set-pane-title">系统与关于</span>
                        <span className="rs-set-pane-desc">启动行为、运行诊断与双重零封边界声明</span>
                      </div>
                      <FeedbackPill feedback={systemFeedback} />
                    </div>

                    <section className="rs-set-section">
                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">启动时自动打开浏览器</span>
                          <span className="rs-set-row-hint">桌面服务启动后自动拉起复盘工作台页面</span>
                        </div>
                        <ToggleSwitch
                          label="启动时自动打开浏览器"
                          checked={prefsDraft.openBrowserOnLaunch}
                          onChange={(next) =>
                            patchPreference('openBrowserOnLaunch', next, setSystemFeedback)
                          }
                        />
                      </div>

                      <div className="rs-set-row">
                        <div className="rs-set-row-info">
                          <span className="rs-set-row-title">Windows 开机静默驻留托盘</span>
                          <span className="rs-set-row-hint">
                            {launchAtLoginSupported
                              ? '随系统登录在托盘静默运行本地回环引擎'
                              : '仅 Windows 桌面托盘版支持'}
                          </span>
                        </div>
                        <ToggleSwitch
                          label="Windows 开机静默驻留托盘"
                          checked={prefsDraft.launchAtLogin}
                          disabled={!launchAtLoginSupported}
                          onChange={(next) =>
                            patchPreference('launchAtLogin', next, setSystemFeedback)
                          }
                        />
                      </div>
                    </section>

                    <div className="rs-set-divider" />

                    <section className="rs-set-section">
                      <div className="rs-set-status-card">
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">版本</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {versionLabel}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">平台架构</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {storageStats?.osArch ||
                              (isStaticDemo ? 'Web / Static Demo' : '-')}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">本地监听地址</span>
                          <span className="rs-set-status-val rs-set-status-mono">
                            {storageStats?.listenAddr ||
                              (isStaticDemo ? '纯浏览器静态运行' : '127.0.0.1:18765')}
                          </span>
                        </div>
                        <div className="rs-set-status-row">
                          <span className="rs-set-status-key">双重零封边界</span>
                          <span className="rs-set-status-val">
                            <span
                              className="rs-set-dot"
                              style={{ background: '#10B981' }}
                            />
                            <span>仅回环绑定 · 对局休眠 · 零内存注入</span>
                          </span>
                        </div>
                      </div>

                      <div className="rs-set-actions">
                        <div className="rs-set-btn-group">
                          <button
                            type="button"
                            className="rs-set-btn"
                            onClick={() => {
                              onClose();
                              onOpenShortcuts?.();
                            }}
                          >
                            <Keyboard size={13} strokeWidth={1.5} />
                            <span>查看快捷键速查 (?)</span>
                          </button>

                          <button
                            type="button"
                            className="rs-set-btn"
                            disabled={updateCheck.status === 'checking'}
                            onClick={() => void handleCheckUpdate()}
                          >
                            {updateCheck.status === 'checking' ? (
                              <Loader2 size={13} strokeWidth={1.5} className="rs-set-spin" />
                            ) : (
                              <RefreshCw size={13} strokeWidth={1.5} />
                            )}
                            <span>检查新版本</span>
                          </button>
                        </div>

                        {updateCheck.status === 'latest' && (
                          <span
                            className="rs-set-feedback is-ok"
                            style={{
                              padding: '3px 8px',
                              borderRadius: 999,
                              border: '1px solid rgba(16, 185, 129, 0.28)',
                              background: 'rgba(16, 185, 129, 0.08)',
                              maxWidth: 'none',
                            }}
                          >
                            <CheckCircle2 size={12} strokeWidth={1.5} />
                            <span>{`已是最新版本 (${updateCheck.current})`}</span>
                          </span>
                        )}

                        {updateCheck.status === 'available' && (
                          <a
                            href={updateCheck.url}
                            target="_blank"
                            rel="noreferrer"
                            style={{
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: 5,
                              padding: '3px 9px',
                              borderRadius: 999,
                              border: '1px solid rgba(245, 158, 11, 0.36)',
                              background: 'rgba(245, 158, 11, 0.1)',
                              color: '#FBBF24',
                              fontSize: 11,
                              fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
                              textDecoration: 'none',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            <span>{`发现新版本 ${updateCheck.latestTag} · 前往下载`}</span>
                            <ExternalLink size={11} strokeWidth={1.5} />
                          </a>
                        )}

                        {updateCheck.status === 'error' && (
                          <span
                            className="rs-set-feedback is-err"
                            style={{
                              padding: '3px 8px',
                              borderRadius: 999,
                              border: '1px solid rgba(239, 68, 68, 0.28)',
                              background: 'rgba(239, 68, 68, 0.08)',
                              maxWidth: 'none',
                            }}
                          >
                            <AlertCircle size={12} strokeWidth={1.5} />
                            <span>检查失败，请稍后重试</span>
                          </span>
                        )}
                      </div>
                    </section>
                  </>
                )}
              </div>

              {activeTab === 'system' && !isStaticDemo && onShutdownEngine && (
                <div className="rs-set-footer">
                  <span className="rs-set-footer-note">
                    {shutdownMsg ??
                      (confirmShutdown ? '确认停止本地引擎进程？' : '本地桌面引擎')}
                  </span>
                  <div className="rs-set-btn-group">
                    {confirmShutdown && !shuttingDown && (
                      <button
                        type="button"
                        className="rs-set-danger-btn is-compact"
                        onClick={() => setConfirmShutdown(false)}
                      >
                        取消
                      </button>
                    )}
                    <button
                      type="button"
                      className={`rs-set-danger-btn is-compact${confirmShutdown ? ' is-confirm' : ''}`}
                      disabled={shuttingDown}
                      onClick={() => void handleShutdown()}
                    >
                      {shuttingDown ? (
                        <Loader2 size={12} strokeWidth={1.5} className="rs-set-spin" />
                      ) : (
                        <Power size={12} strokeWidth={1.5} />
                      )}
                      <span>{confirmShutdown ? '确认关闭' : '关闭后台服务'}</span>
                    </button>
                  </div>
                </div>
              )}
            </div>
          </div>
        </div>
      </div>
    </>
  );
}

export default ByokSettingsModal;
