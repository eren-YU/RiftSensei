import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  ArrowUp,
  Check,
  ChevronDown,
  ChevronRight,
  FileText,
  Loader2,
  Mic,
  MicOff,
  Pencil,
  Play,
  Plus,
  Settings,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import type { ChatMessage, EngineStatus, TacticalRule } from '../types/contracts';

export interface CommandChatMessage extends ChatMessage {
  toolCallsExecuted?: string[];
  reasoningText?: string;
  toolTrace?: string[];
  streaming?: boolean;
}

export interface CommandBrainRuleInput {
  id?: string;
  title: string;
  content: string;
  scope: string;
  enabled?: boolean;
}

export interface CommandBrainModalProps {
  open: boolean;
  tab: 'ask' | 'rules';
  onTabChange: (tab: 'ask' | 'rules') => void;
  onClose: () => void;
  onOpenSettings: () => void;
  status: EngineStatus | null;
  rules: TacticalRule[];
  chatMessages: CommandChatMessage[];
  lastToolCalls?: string[];
  toolTrace?: string[];
  reasoningText?: string;
  chatBusy: boolean;
  onSendChat: (text: string) => Promise<void> | void;
  onSeekTimestamp: (timestampSec: number) => void;
  onSaveRule: (rule: CommandBrainRuleInput) => Promise<unknown> | void;
  onDeleteRule: (id: string) => Promise<unknown> | void;
  onDistillRules: (
    rawText: string,
    scope: string,
  ) => Promise<TacticalRule[] | number | null | void>;
}

interface SpeechRecognitionResultItem {
  transcript: string;
}

interface SpeechRecognitionResultLike {
  readonly isFinal: boolean;
  readonly length: number;
  [index: number]: SpeechRecognitionResultItem;
}

interface SpeechRecognitionResultListLike {
  readonly length: number;
  [index: number]: SpeechRecognitionResultLike;
}

interface SpeechRecognitionEventLike extends Event {
  readonly resultIndex: number;
  readonly results: SpeechRecognitionResultListLike;
}

interface SpeechRecognitionErrorEventLike extends Event {
  readonly error: string;
}

interface SpeechRecognitionLike extends EventTarget {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((ev: SpeechRecognitionEventLike) => void) | null;
  onerror: ((ev: SpeechRecognitionErrorEventLike) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  stop: () => void;
  abort: () => void;
}

type SpeechRecognitionCtor = new () => SpeechRecognitionLike;

interface SpeechWindow extends Window {
  SpeechRecognition?: SpeechRecognitionCtor;
  webkitSpeechRecognition?: SpeechRecognitionCtor;
}

const STARTER_CHIPS: readonly string[] = [
  '分析本局最大败因',
  '07:50 我该不该接巢虫',
  '把刚才结论存成新信条',
  '对比当前英雄池',
];

const SCOPE_PRESETS: readonly string[] = ['全局', '打野', '上单', '中单', '下路', '辅助'];

const TIMESTAMP_REGEX = /\[(\d{1,2}):([0-5]\d)\]/g;
const INLINE_TOKEN_REGEX = /(\*\*[^*]+\*\*|`[^`]+`|\[\d{1,2}:[0-5]\d\])/g;

function getSpeechCtor(): SpeechRecognitionCtor | null {
  if (typeof window === 'undefined') {
    return null;
  }
  const win = window as SpeechWindow;
  return win.SpeechRecognition ?? win.webkitSpeechRecognition ?? null;
}

function parseTimestampSec(label: string): number | null {
  const match = /^\[(\d{1,2}):([0-5]\d)\]$/.exec(label.trim());
  if (!match) {
    return null;
  }
  const mins = Number(match[1]);
  const secs = Number(match[2]);
  if (!Number.isFinite(mins) || !Number.isFinite(secs)) {
    return null;
  }
  return mins * 60 + secs;
}

function formatClockLabel(totalSec: number): string {
  const clamped = Math.max(0, Math.round(totalSec));
  const mins = Math.floor(clamped / 60);
  const secs = clamped % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

function renderTextWithTimestamps(
  text: string,
  keyPrefix: string,
  onSeek: (sec: number, label: string) => void,
  lastSeekedLabel: string | null,
): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  let cursor = 0;
  TIMESTAMP_REGEX.lastIndex = 0;
  let match: RegExpExecArray | null = TIMESTAMP_REGEX.exec(text);
  let idx = 0;

  while (match !== null) {
    if (match.index > cursor) {
      nodes.push(text.slice(cursor, match.index));
    }
    const token = match[0];
    const sec = Number(match[1]) * 60 + Number(match[2]);
    const label = `${String(Number(match[1])).padStart(2, '0')}:${match[2]}`;
    const active = lastSeekedLabel === label;
    nodes.push(
      <button
        key={`${keyPrefix}-ts-${idx}`}
        type="button"
        className={`rs-cmd-ts-btn${active ? ' is-active' : ''}`}
        title={`跳转画布至 ${label} 并联动 3D 回放`}
        onClick={() => onSeek(sec, label)}
      >
        <Play size={10} strokeWidth={1.5} />
        <span>{label}</span>
      </button>,
    );
    cursor = match.index + token.length;
    idx += 1;
    match = TIMESTAMP_REGEX.exec(text);
  }

  if (cursor < text.length) {
    nodes.push(text.slice(cursor));
  }
  return nodes;
}

function renderInlineMarkdown(
  line: string,
  keyPrefix: string,
  onSeek: (sec: number, label: string) => void,
  lastSeekedLabel: string | null,
): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  let cursor = 0;
  INLINE_TOKEN_REGEX.lastIndex = 0;
  let match: RegExpExecArray | null = INLINE_TOKEN_REGEX.exec(line);
  let idx = 0;

  while (match !== null) {
    if (match.index > cursor) {
      nodes.push(line.slice(cursor, match.index));
    }
    const token = match[0];
    if (token.startsWith('**') && token.endsWith('**') && token.length > 4) {
      const inner = token.slice(2, -2);
      nodes.push(
        <strong key={`${keyPrefix}-b-${idx}`} className="rs-cmd-strong">
          {renderTextWithTimestamps(inner, `${keyPrefix}-bi-${idx}`, onSeek, lastSeekedLabel)}
        </strong>,
      );
    } else if (token.startsWith('`') && token.endsWith('`') && token.length > 2) {
      const inner = token.slice(1, -1);
      const sec = parseTimestampSec(inner);
      if (sec !== null) {
        const label = formatClockLabel(sec);
        const active = lastSeekedLabel === label;
        nodes.push(
          <button
            key={`${keyPrefix}-cts-${idx}`}
            type="button"
            className={`rs-cmd-ts-btn${active ? ' is-active' : ''}`}
            title={`跳转画布至 ${label} 并联动 3D 回放`}
            onClick={() => onSeek(sec, label)}
          >
            <Play size={10} strokeWidth={1.5} />
            <span>{label}</span>
          </button>,
        );
      } else {
        nodes.push(
          <code key={`${keyPrefix}-c-${idx}`} className="rs-cmd-code">
            {inner}
          </code>,
        );
      }
    } else {
      const sec = parseTimestampSec(token);
      if (sec !== null) {
        const label = formatClockLabel(sec);
        const active = lastSeekedLabel === label;
        nodes.push(
          <button
            key={`${keyPrefix}-ts-${idx}`}
            type="button"
            className={`rs-cmd-ts-btn${active ? ' is-active' : ''}`}
            title={`跳转画布至 ${label} 并联动 3D 回放`}
            onClick={() => onSeek(sec, label)}
          >
            <Play size={10} strokeWidth={1.5} />
            <span>{label}</span>
          </button>,
        );
      } else {
        nodes.push(token);
      }
    }
    cursor = match.index + token.length;
    idx += 1;
    match = INLINE_TOKEN_REGEX.exec(line);
  }

  if (cursor < line.length) {
    nodes.push(line.slice(cursor));
  }
  return nodes;
}

interface MarkdownMessageProps {
  content: string;
  onSeek: (sec: number, label: string) => void;
  lastSeekedLabel: string | null;
}

function SafeMarkdownContent({
  content,
  onSeek,
  lastSeekedLabel,
}: MarkdownMessageProps): React.ReactElement {
  const blocks = useMemo(() => {
    const lines = content.replace(/\r\n/g, '\n').split('\n');
    const elements: React.ReactNode[] = [];
    let i = 0;

    while (i < lines.length) {
      const line = lines[i];
      const trimmed = line.trim();

      if (trimmed.startsWith('```')) {
        const codeLines: string[] = [];
        i += 1;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          codeLines.push(lines[i]);
          i += 1;
        }
        i += 1;
        elements.push(
          <pre key={`pre-${i}`} className="rs-cmd-pre">
            <code>{codeLines.join('\n')}</code>
          </pre>,
        );
        continue;
      }

      if (trimmed.length === 0) {
        i += 1;
        continue;
      }

      const headingMatch = /^(#{1,3})\s+(.+)$/.exec(trimmed);
      if (headingMatch) {
        elements.push(
          <div key={`h-${i}`} className="rs-cmd-heading">
            {renderInlineMarkdown(headingMatch[2], `h-${i}`, onSeek, lastSeekedLabel)}
          </div>,
        );
        i += 1;
        continue;
      }

      if (/^[-*•]\s+/.test(trimmed)) {
        const items: string[] = [];
        const startIdx = i;
        while (i < lines.length && /^[-*•]\s+/.test(lines[i].trim())) {
          items.push(lines[i].trim().replace(/^[-*•]\s+/, ''));
          i += 1;
        }
        elements.push(
          <ul key={`ul-${startIdx}`} className="rs-cmd-list">
            {items.map((item, idx) => (
              <li key={`li-${startIdx}-${idx}`} className="rs-cmd-list-item">
                {renderInlineMarkdown(item, `li-${startIdx}-${idx}`, onSeek, lastSeekedLabel)}
              </li>
            ))}
          </ul>,
        );
        continue;
      }

      if (/^\d+\.\s+/.test(trimmed)) {
        const items: { num: string; text: string }[] = [];
        const startIdx = i;
        while (i < lines.length) {
          const ordered = /^(\d+)\.\s+(.+)$/.exec(lines[i].trim());
          if (!ordered) {
            break;
          }
          items.push({ num: ordered[1], text: ordered[2] });
          i += 1;
        }
        elements.push(
          <ol key={`ol-${startIdx}`} className="rs-cmd-ol">
            {items.map((item, idx) => (
              <li key={`oli-${startIdx}-${idx}`} className="rs-cmd-ol-item">
                <span className="rs-cmd-ol-num">{item.num}.</span>
                <span>
                  {renderInlineMarkdown(
                    item.text,
                    `oli-${startIdx}-${idx}`,
                    onSeek,
                    lastSeekedLabel,
                  )}
                </span>
              </li>
            ))}
          </ol>,
        );
        continue;
      }

      elements.push(
        <p key={`p-${i}`} className="rs-cmd-para">
          {renderInlineMarkdown(trimmed, `p-${i}`, onSeek, lastSeekedLabel)}
        </p>,
      );
      i += 1;
    }

    return elements;
  }, [content, lastSeekedLabel, onSeek]);

  return <div className="rs-cmd-md">{blocks}</div>;
}

const MODAL_CSS = `
@keyframes rsCmdSpin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
@keyframes rsCmdPulse {
  0%, 100% { box-shadow: 0 0 0 0 rgba(239, 68, 68, 0.42); }
  50% { box-shadow: 0 0 0 5px rgba(239, 68, 68, 0); }
}
.rs-cmd-spin {
  animation: rsCmdSpin 0.85s linear infinite;
}
.rs-cmd-backdrop {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding: 9vh 16px 24px;
  background: rgba(0, 0, 0, 0.56);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
}
.rs-cmd-shell {
  width: 100%;
  max-width: 680px;
  max-height: 78vh;
  display: flex;
  flex-direction: column;
  background: rgba(18, 18, 22, 0.92);
  backdrop-filter: blur(28px);
  -webkit-backdrop-filter: blur(28px);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 14px;
  box-shadow: 0 28px 80px rgba(0, 0, 0, 0.65), inset 0 1px 0 rgba(255, 255, 255, 0.05);
  color: var(--text-primary, #FAFAFA);
  overflow: hidden;
}
.rs-cmd-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  border-bottom: 1px solid var(--border-hairline, rgba(255, 255, 255, 0.07));
  gap: 12px;
  flex-shrink: 0;
}
.rs-cmd-seg {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.06);
  gap: 2px;
}
.rs-cmd-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 26px;
  padding: 0 11px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary, #A1A1AA);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}
.rs-cmd-seg-btn:hover {
  color: var(--text-primary, #FAFAFA);
}
.rs-cmd-seg-btn.is-active {
  background: rgba(255, 255, 255, 0.1);
  color: #FAFAFA;
}
.rs-cmd-seg-count {
  font-size: 10px;
  color: var(--text-muted, #71717A);
  font-variant-numeric: tabular-nums;
}
.rs-cmd-header-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rs-cmd-kbd {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: 5px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.03);
  color: var(--text-muted, #71717A);
  font-size: 10px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-variant-numeric: tabular-nums;
}
.rs-cmd-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-secondary, #A1A1AA);
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}
.rs-cmd-icon-btn:hover {
  background: rgba(255, 255, 255, 0.07);
  color: #FAFAFA;
}
.rs-cmd-icon-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}
.rs-cmd-body {
  flex: 1;
  min-height: 220px;
  overflow-y: auto;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.rs-cmd-body::-webkit-scrollbar {
  width: 6px;
}
.rs-cmd-body::-webkit-scrollbar-track {
  background: transparent;
}
.rs-cmd-body::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.12);
  border-radius: 999px;
}
.rs-cmd-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 14px;
  padding: 20px 4px;
}
.rs-cmd-empty-title {
  font-size: 13px;
  color: var(--text-secondary, #A1A1AA);
  font-weight: 450;
}
.rs-cmd-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
}
.rs-cmd-chip {
  height: 30px;
  padding: 0 11px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.03);
  color: #E4E4E7;
  font-size: 12px;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-cmd-chip:hover {
  background: rgba(255, 255, 255, 0.08);
  border-color: rgba(255, 255, 255, 0.16);
  color: #FAFAFA;
}
.rs-cmd-chip:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.rs-cmd-msg {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rs-cmd-msg.is-user {
  align-items: flex-end;
}
.rs-cmd-msg-bubble {
  max-width: 90%;
  padding: 8px 12px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.07);
  border: 1px solid rgba(255, 255, 255, 0.08);
  font-size: 13px;
  line-height: 1.5;
  color: #FAFAFA;
  white-space: pre-wrap;
  word-break: break-word;
}
.rs-cmd-msg-assistant {
  padding: 2px 0;
  font-size: 13px;
  line-height: 1.62;
  color: #E4E4E7;
  word-break: break-word;
}
.rs-cmd-md {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rs-cmd-para {
  margin: 0;
}
.rs-cmd-heading {
  font-size: 13px;
  font-weight: 600;
  color: #FAFAFA;
  margin-top: 2px;
}
.rs-cmd-strong {
  color: #FAFAFA;
  font-weight: 600;
}
.rs-cmd-code {
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.07);
  border: 1px solid rgba(255, 255, 255, 0.06);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  color: #F4F4F5;
}
.rs-cmd-pre {
  margin: 2px 0;
  padding: 9px 11px;
  border-radius: 8px;
  background: rgba(9, 9, 11, 0.85);
  border: 1px solid rgba(255, 255, 255, 0.07);
  overflow-x: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
  line-height: 1.5;
  color: #D4D4D8;
}
.rs-cmd-list,
.rs-cmd-ol {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.rs-cmd-list-item {
  position: relative;
  padding-left: 14px;
}
.rs-cmd-list-item::before {
  content: '';
  position: absolute;
  left: 3px;
  top: 9px;
  width: 4px;
  height: 4px;
  border-radius: 999px;
  background: #52525B;
}
.rs-cmd-ol-item {
  display: flex;
  gap: 6px;
}
.rs-cmd-ol-num {
  color: #71717A;
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}
.rs-cmd-ts-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  vertical-align: baseline;
  height: 20px;
  padding: 0 6px;
  margin: 0 2px;
  border-radius: 5px;
  border: 1px solid rgba(59, 130, 246, 0.35);
  background: rgba(59, 130, 246, 0.12);
  color: #93C5FD;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-cmd-ts-btn:hover {
  background: rgba(59, 130, 246, 0.24);
  border-color: rgba(59, 130, 246, 0.6);
  color: #FAFAFA;
}
.rs-cmd-ts-btn.is-active {
  background: rgba(16, 185, 129, 0.18);
  border-color: rgba(16, 185, 129, 0.5);
  color: #6EE7B7;
}
.rs-cmd-tool-row {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--text-muted, #71717A);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.rs-cmd-reasoning {
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.07);
  background: rgba(9, 9, 11, 0.58);
  overflow: hidden;
}
.rs-cmd-reasoning-btn {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 9px;
  border: none;
  background: transparent;
  color: #A1A1AA;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  text-align: left;
  transition: color 0.14s ease, background 0.14s ease;
}
.rs-cmd-reasoning-btn:hover {
  color: #E4E4E7;
  background: rgba(255, 255, 255, 0.03);
}
.rs-cmd-reasoning-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: #3B82F6;
  animation: rsCmdLiveDot 1.2s ease-in-out infinite;
  flex-shrink: 0;
}
@keyframes rsCmdLiveDot {
  0%, 100% { opacity: 0.35; transform: scale(0.9); }
  50% { opacity: 1; transform: scale(1.1); }
}
.rs-cmd-reasoning-collapse {
  display: grid;
  grid-template-rows: 0fr;
  opacity: 0;
  transition: grid-template-rows 0.2s ease, opacity 0.18s ease;
}
.rs-cmd-reasoning-collapse.is-open {
  grid-template-rows: 1fr;
  opacity: 1;
}
.rs-cmd-reasoning-inner {
  overflow: hidden;
}
.rs-cmd-reasoning-body {
  max-height: 168px;
  overflow-y: auto;
  margin: 0 9px 8px 11px;
  padding: 2px 0 2px 9px;
  border-left: 1.5px solid rgba(255, 255, 255, 0.14);
  font-size: 11.5px;
  line-height: 1.55;
  color: #A1A1AA;
  white-space: pre-wrap;
  word-break: break-word;
}
.rs-cmd-reasoning-body::-webkit-scrollbar {
  width: 4px;
}
.rs-cmd-reasoning-body::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.12);
  border-radius: 999px;
}
.rs-cmd-trace-row {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  align-items: center;
}
.rs-cmd-trace-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 21px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.03);
  color: #A1A1AA;
  font-size: 10.5px;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.rs-cmd-trace-chip.is-active {
  border-color: rgba(59, 130, 246, 0.35);
  background: rgba(59, 130, 246, 0.09);
  color: #BFDBFE;
}
.rs-cmd-trace-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: #52525B;
  flex-shrink: 0;
}
.rs-cmd-trace-chip.is-active .rs-cmd-trace-dot {
  background: #60A5FA;
  animation: rsCmdLiveDot 1.1s ease-in-out infinite;
}
.rs-cmd-trace-chip.is-done .rs-cmd-trace-dot {
  background: #10B981;
}
.rs-cmd-thinking {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-secondary, #A1A1AA);
  padding: 4px 0;
}
.rs-cmd-composer {
  border-top: 1px solid var(--border-hairline, rgba(255, 255, 255, 0.07));
  padding: 10px 12px 9px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  background: rgba(12, 12, 16, 0.65);
  flex-shrink: 0;
}
.rs-cmd-input-row {
  display: flex;
  align-items: flex-end;
  gap: 8px;
}
.rs-cmd-textarea {
  flex: 1;
  min-height: 36px;
  max-height: 112px;
  padding: 8px 10px;
  resize: none;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(9, 9, 11, 0.72);
  color: #FAFAFA;
  font-size: 13px;
  line-height: 1.45;
  font-family: inherit;
  outline: none;
  transition: border-color 0.14s ease;
}
.rs-cmd-textarea:focus {
  border-color: rgba(255, 255, 255, 0.24);
}
.rs-cmd-textarea::placeholder {
  color: #52525B;
}
.rs-cmd-mic-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(255, 255, 255, 0.04);
  color: #A1A1AA;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-cmd-mic-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.09);
  color: #FAFAFA;
}
.rs-cmd-mic-btn.is-listening {
  border-color: rgba(239, 68, 68, 0.65);
  background: rgba(239, 68, 68, 0.16);
  color: #FCA5A5;
  animation: rsCmdPulse 1.4s ease-in-out infinite;
}
.rs-cmd-mic-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}
.rs-cmd-send-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: #FAFAFA;
  color: #09090B;
  cursor: pointer;
  transition: opacity 0.14s ease, transform 0.1s ease;
}
.rs-cmd-send-btn:hover:not(:disabled) {
  opacity: 0.9;
}
.rs-cmd-send-btn:active:not(:disabled) {
  transform: scale(0.96);
}
.rs-cmd-send-btn:disabled {
  background: rgba(255, 255, 255, 0.08);
  border-color: rgba(255, 255, 255, 0.06);
  color: #52525B;
  cursor: not-allowed;
}
.rs-cmd-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 11px;
  color: #71717A;
}
.rs-cmd-footer-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rs-cmd-status-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex-shrink: 0;
}
.rs-cmd-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  padding: 0;
  font-size: 11px;
  color: #A1A1AA;
  cursor: pointer;
  transition: color 0.14s ease;
  white-space: nowrap;
}
.rs-cmd-link-btn:hover {
  color: #FAFAFA;
}
.rs-cmd-link-btn.is-warn {
  color: #FBBF24;
}
.rs-cmd-link-btn.is-warn:hover {
  color: #FDE68A;
}
.rs-cmd-inline-error {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: #FCA5A5;
}
.rs-cmd-rules-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.rs-cmd-rules-hint {
  font-size: 12px;
  color: #71717A;
}
.rs-cmd-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.04);
  color: #E4E4E7;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}
.rs-cmd-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.09);
  border-color: rgba(255, 255, 255, 0.18);
  color: #FAFAFA;
}
.rs-cmd-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.rs-cmd-btn.is-primary {
  background: #FAFAFA;
  border-color: #FAFAFA;
  color: #09090B;
}
.rs-cmd-btn.is-primary:hover:not(:disabled) {
  background: #E4E4E7;
  border-color: #E4E4E7;
  color: #09090B;
}
.rs-cmd-rule-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rs-cmd-rule-row {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.06);
  background: rgba(255, 255, 255, 0.02);
  transition: border-color 0.14s ease, background 0.14s ease;
}
.rs-cmd-rule-row:hover {
  border-color: rgba(255, 255, 255, 0.11);
  background: rgba(255, 255, 255, 0.035);
}
.rs-cmd-rule-row.is-disabled {
  opacity: 0.55;
}
.rs-cmd-check {
  margin-top: 2px;
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  border-radius: 4px;
  border: 1px solid rgba(255, 255, 255, 0.22);
  background: transparent;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #09090B;
  cursor: pointer;
  padding: 0;
  transition: background 0.14s ease, border-color 0.14s ease;
}
.rs-cmd-check.is-checked {
  background: #FAFAFA;
  border-color: #FAFAFA;
}
.rs-cmd-rule-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.rs-cmd-rule-top {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.rs-cmd-rule-title {
  font-size: 13px;
  font-weight: 500;
  color: #FAFAFA;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rs-cmd-scope-tag {
  flex-shrink: 0;
  height: 18px;
  padding: 0 6px;
  border-radius: 4px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(255, 255, 255, 0.04);
  color: #A1A1AA;
  font-size: 10.5px;
  line-height: 16px;
  display: inline-flex;
  align-items: center;
}
.rs-cmd-spark-wrap {
  margin-left: auto;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.rs-cmd-spark-dots {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}
.rs-cmd-spark-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: #52525B;
}
.rs-cmd-spark-dot.is-pass {
  background: #10B981;
}
.rs-cmd-spark-dot.is-fail {
  background: #EF4444;
}
.rs-cmd-spark-ratio {
  font-size: 10.5px;
  color: #71717A;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-variant-numeric: tabular-nums;
}
.rs-cmd-rule-content {
  font-size: 12px;
  color: #A1A1AA;
  line-height: 1.45;
}
.rs-cmd-rule-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}
.rs-cmd-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 11px 12px;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(9, 9, 11, 0.6);
}
.rs-cmd-form-row {
  display: grid;
  grid-template-columns: 1fr 120px;
  gap: 8px;
}
.rs-cmd-field {
  height: 32px;
  padding: 0 9px;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(22, 22, 26, 0.85);
  color: #FAFAFA;
  font-size: 12px;
  font-family: inherit;
  outline: none;
  width: 100%;
  box-sizing: border-box;
}
.rs-cmd-field:focus {
  border-color: rgba(255, 255, 255, 0.25);
}
.rs-cmd-field::placeholder {
  color: #52525B;
}
.rs-cmd-field-area {
  min-height: 76px;
  padding: 8px 9px;
  border-radius: 7px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(22, 22, 26, 0.85);
  color: #FAFAFA;
  font-size: 12px;
  line-height: 1.5;
  font-family: inherit;
  resize: vertical;
  outline: none;
  width: 100%;
  box-sizing: border-box;
}
.rs-cmd-field-area:focus {
  border-color: rgba(255, 255, 255, 0.25);
}
.rs-cmd-field-area::placeholder {
  color: #52525B;
}
.rs-cmd-form-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 7px;
}
.rs-cmd-drawer {
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(255, 255, 255, 0.02);
  overflow: hidden;
}
.rs-cmd-drawer-toggle {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 9px 12px;
  border: none;
  background: transparent;
  color: #D4D4D8;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}
.rs-cmd-drawer-toggle:hover {
  background: rgba(255, 255, 255, 0.04);
  color: #FAFAFA;
}
.rs-cmd-drawer-toggle-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
.rs-cmd-drawer-body {
  padding: 0 12px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  border-top: 1px solid rgba(255, 255, 255, 0.06);
  padding-top: 10px;
}
.rs-cmd-distill-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.rs-cmd-status-msg {
  font-size: 11.5px;
  color: #6EE7B7;
}
.rs-cmd-status-msg.is-error {
  color: #FCA5A5;
}
.rs-cmd-rules-empty {
  padding: 18px 12px;
  text-align: center;
  font-size: 12px;
  color: #71717A;
  border: 1px dashed rgba(255, 255, 255, 0.08);
  border-radius: 9px;
}
`;

interface ReasoningAccordionProps {
  text: string;
  streaming: boolean;
  hasContent: boolean;
}

function ReasoningAccordion({
  text,
  streaming,
  hasContent,
}: ReasoningAccordionProps): React.ReactElement {
  const [userExpanded, setUserExpanded] = useState<boolean | null>(null);
  const autoOpen = streaming && !hasContent;
  const isOpen = userExpanded !== null ? userExpanded : autoOpen;

  return (
    <div className="rs-cmd-reasoning">
      <button
        type="button"
        className="rs-cmd-reasoning-btn"
        aria-expanded={isOpen}
        onClick={() => setUserExpanded((prev) => !(prev !== null ? prev : autoOpen))}
      >
        {isOpen ? (
          <ChevronDown size={12} strokeWidth={1.5} />
        ) : (
          <ChevronRight size={12} strokeWidth={1.5} />
        )}
        <span>{autoOpen ? '思考过程中…' : '思考过程'}</span>
        {autoOpen && <span className="rs-cmd-reasoning-dot" />}
      </button>
      <div className={`rs-cmd-reasoning-collapse${isOpen ? ' is-open' : ''}`}>
        <div className="rs-cmd-reasoning-inner">
          <div className="rs-cmd-reasoning-body">{text}</div>
        </div>
      </div>
    </div>
  );
}

interface ToolTraceRowProps {
  steps: readonly string[];
  streaming: boolean;
}

function ToolTraceRow({ steps, streaming }: ToolTraceRowProps): React.ReactElement {
  return (
    <div className="rs-cmd-trace-row">
      {steps.map((step, idx) => {
        const isActive = streaming && (idx === steps.length - 1 || step.startsWith('正在'));
        const isDone = !isActive && !step.startsWith('正在');
        return (
          <span
            key={`trace-${idx}-${step}`}
            className={`rs-cmd-trace-chip${isActive ? ' is-active' : isDone ? ' is-done' : ''}`}
          >
            <span className="rs-cmd-trace-dot" />
            <span>{step}</span>
          </span>
        );
      })}
    </div>
  );
}

export function CommandBrainModal({
  open,
  tab,
  onTabChange,
  onClose,
  onOpenSettings,
  status,
  rules,
  chatMessages,
  lastToolCalls,
  toolTrace,
  reasoningText,
  chatBusy,
  onSendChat,
  onSeekTimestamp,
  onSaveRule,
  onDeleteRule,
  onDistillRules,
}: CommandBrainModalProps): React.ReactElement | null {
  const [input, setInput] = useState<string>('');
  const [lastSeekedLabel, setLastSeekedLabel] = useState<string | null>(null);
  const [speechSupported, setSpeechSupported] = useState<boolean>(false);
  const [listening, setListening] = useState<boolean>(false);
  const [speechError, setSpeechError] = useState<string | null>(null);

  const [showAddForm, setShowAddForm] = useState<boolean>(false);
  const [newTitle, setNewTitle] = useState<string>('');
  const [newScope, setNewScope] = useState<string>('全局');
  const [newContent, setNewContent] = useState<string>('');
  const [savingRule, setSavingRule] = useState<boolean>(false);

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editTitle, setEditTitle] = useState<string>('');
  const [editScope, setEditScope] = useState<string>('全局');
  const [editContent, setEditContent] = useState<string>('');
  const [busyRuleId, setBusyRuleId] = useState<string | null>(null);

  const [distillOpen, setDistillOpen] = useState<boolean>(false);
  const [distillText, setDistillText] = useState<string>('');
  const [distillScope, setDistillScope] = useState<string>('全局');
  const [distilling, setDistilling] = useState<boolean>(false);
  const [distillStatus, setDistillStatus] = useState<{
    kind: 'ok' | 'error';
    message: string;
  } | null>(null);

  const threadEndRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const recognitionRef = useRef<SpeechRecognitionLike | null>(null);
  const speechPrefixRef = useRef<string>('');

  useEffect(() => {
    setSpeechSupported(getSpeechCtor() !== null);
  }, []);

  const stopSpeech = useCallback(() => {
    const rec = recognitionRef.current;
    if (rec) {
      rec.onresult = null;
      rec.onerror = null;
      rec.onend = null;
      try {
        rec.stop();
      } catch {
        // Ignore stop errors if recognition already ended.
      }
      recognitionRef.current = null;
    }
    setListening(false);
  }, []);

  useEffect(() => {
    if (!open) {
      stopSpeech();
      setSpeechError(null);
      return;
    }
    if (tab === 'ask') {
      const id = window.setTimeout(() => {
        inputRef.current?.focus();
      }, 20);
      return () => window.clearTimeout(id);
    }
    return undefined;
  }, [open, tab, stopSpeech]);

  useEffect(() => {
    return () => {
      stopSpeech();
    };
  }, [stopSpeech]);

  useEffect(() => {
    if (open && tab === 'ask') {
      threadEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
    }
  }, [open, tab, chatMessages.length, chatBusy]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handleKeyDown = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape') {
        return;
      }
      if (editingId !== null) {
        e.preventDefault();
        e.stopPropagation();
        setEditingId(null);
        return;
      }
      if (showAddForm) {
        e.preventDefault();
        e.stopPropagation();
        setShowAddForm(false);
        return;
      }
      e.preventDefault();
      e.stopPropagation();
      onClose();
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [open, editingId, showAddForm, onClose]);

  const handleSeek = useCallback(
    (sec: number, label: string) => {
      setLastSeekedLabel(label);
      onSeekTimestamp(sec);
    },
    [onSeekTimestamp],
  );

  const handleSubmit = useCallback(
    async (text?: string) => {
      const trimmed = (text ?? input).trim();
      if (!trimmed || chatBusy) {
        return;
      }
      if (listening) {
        stopSpeech();
      }
      setSpeechError(null);
      if (text === undefined) {
        setInput('');
      }
      await onSendChat(trimmed);
    },
    [input, chatBusy, listening, stopSpeech, onSendChat],
  );

  const handleToggleSpeech = useCallback(() => {
    if (listening) {
      stopSpeech();
      return;
    }
    const Ctor = getSpeechCtor();
    if (!Ctor) {
      setSpeechError('当前环境不支持语音输入');
      return;
    }
    setSpeechError(null);
    speechPrefixRef.current = input.trim().length > 0 ? `${input.trim()} ` : '';
    try {
      const rec = new Ctor();
      rec.lang = 'zh-CN';
      rec.continuous = false;
      rec.interimResults = true;
      rec.onresult = (ev: SpeechRecognitionEventLike) => {
        let finalPart = '';
        let interimPart = '';
        for (let i = 0; i < ev.results.length; i += 1) {
          const item = ev.results[i];
          const transcript = item[0]?.transcript ?? '';
          if (item.isFinal) {
            finalPart += transcript;
          } else {
            interimPart += transcript;
          }
        }
        setInput(`${speechPrefixRef.current}${finalPart}${interimPart}`.trimStart());
      };
      rec.onerror = (ev: SpeechRecognitionErrorEventLike) => {
        if (ev.error === 'not-allowed' || ev.error === 'service-not-allowed') {
          setSpeechError('麦克风权限未开启');
        } else if (ev.error === 'no-speech') {
          setSpeechError('未检测到语音');
        } else if (ev.error !== 'aborted') {
          setSpeechError('语音识别失败');
        }
        recognitionRef.current = null;
        setListening(false);
      };
      rec.onend = () => {
        recognitionRef.current = null;
        setListening(false);
      };
      recognitionRef.current = rec;
      setListening(true);
      rec.start();
    } catch {
      recognitionRef.current = null;
      setListening(false);
      setSpeechError('无法启动语音输入');
    }
  }, [input, listening, stopSpeech]);

  const handleAddRule = useCallback(
    async (e: React.FormEvent<HTMLFormElement>) => {
      e.preventDefault();
      const title = newTitle.trim();
      const content = newContent.trim();
      const scope = newScope.trim() || '全局';
      if (!title || !content || savingRule) {
        return;
      }
      setSavingRule(true);
      try {
        const res = await onSaveRule({ title, content, scope, enabled: true });
        if (res === null || res === false) {
          return;
        }
        setNewTitle('');
        setNewContent('');
        setNewScope('全局');
        setShowAddForm(false);
      } finally {
        setSavingRule(false);
      }
    },
    [newTitle, newContent, newScope, savingRule, onSaveRule],
  );

  const handleToggleRule = useCallback(
    async (rule: TacticalRule) => {
      if (busyRuleId) {
        return;
      }
      setBusyRuleId(rule.id);
      try {
        await onSaveRule({
          id: rule.id,
          title: rule.title,
          content: rule.content,
          scope: rule.scope,
          enabled: !rule.enabled,
        });
      } finally {
        setBusyRuleId(null);
      }
    },
    [busyRuleId, onSaveRule],
  );

  const handleStartEdit = useCallback((rule: TacticalRule) => {
    setShowAddForm(false);
    setEditingId(rule.id);
    setEditTitle(rule.title);
    setEditScope(rule.scope);
    setEditContent(rule.content);
  }, []);

  const handleSaveEdit = useCallback(
    async (rule: TacticalRule) => {
      const title = editTitle.trim();
      const content = editContent.trim();
      const scope = editScope.trim() || '全局';
      if (!title || !content || busyRuleId) {
        return;
      }
      setBusyRuleId(rule.id);
      try {
        const res = await onSaveRule({
          id: rule.id,
          title,
          content,
          scope,
          enabled: rule.enabled,
        });
        if (res === null || res === false) {
          return;
        }
        setEditingId(null);
      } finally {
        setBusyRuleId(null);
      }
    },
    [editTitle, editContent, editScope, busyRuleId, onSaveRule],
  );

  const handleDeleteRule = useCallback(
    async (id: string) => {
      if (busyRuleId) {
        return;
      }
      setBusyRuleId(id);
      try {
        await onDeleteRule(id);
        if (editingId === id) {
          setEditingId(null);
        }
      } finally {
        setBusyRuleId(null);
      }
    },
    [busyRuleId, editingId, onDeleteRule],
  );

  const handleDistill = useCallback(async () => {
    const text = distillText.trim();
    if (!text || distilling) {
      return;
    }
    setDistilling(true);
    setDistillStatus(null);
    try {
      const result = await onDistillRules(text, distillScope.trim() || '全局');
      if (result === null) {
        setDistillStatus({ kind: 'error', message: '提纯失败，请检查模型配置' });
        return;
      }
      const count = Array.isArray(result)
        ? result.length
        : typeof result === 'number'
          ? result
          : null;
      setDistillText('');
      setDistillStatus({
        kind: 'ok',
        message: count !== null ? `已提纯并保存 ${count} 条信条` : '已提纯并刷新信条列表',
      });
    } catch (err: unknown) {
      const msg =
        err instanceof Error && err.message.trim().length > 0
          ? err.message
          : '提纯失败，请检查模型配置';
      setDistillStatus({ kind: 'error', message: msg });
    } finally {
      setDistilling(false);
    }
  }, [distillText, distillScope, distilling, onDistillRules]);

  if (!open) {
    return null;
  }

  const byokReady = Boolean(status?.byokConfigured || status?.activeProvider === 'ollama');
  const providerLabel = status?.activeProvider
    ? `${status.activeProvider}${status.activeModel ? ` · ${status.activeModel}` : ''}`
    : '未配置模型';

  return (
    <>
      <style>{MODAL_CSS}</style>
      <div
        className="rs-cmd-backdrop"
        role="presentation"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) {
            onClose();
          }
        }}
      >
        <div
          className="rs-cmd-shell"
          role="dialog"
          aria-modal="true"
          aria-label="战术大脑"
        >
          <div className="rs-cmd-header">
            <div className="rs-cmd-seg" role="tablist" aria-label="大脑模式">
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'ask'}
                className={`rs-cmd-seg-btn${tab === 'ask' ? ' is-active' : ''}`}
                onClick={() => onTabChange('ask')}
              >
                <span>战术拷问</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'rules'}
                className={`rs-cmd-seg-btn${tab === 'rules' ? ' is-active' : ''}`}
                onClick={() => onTabChange('rules')}
              >
                <span>私人信条</span>
                <span className="rs-cmd-seg-count">{rules.length}</span>
              </button>
            </div>

            <div className="rs-cmd-header-right">
              <span className="rs-cmd-kbd">Esc</span>
              <button
                type="button"
                className="rs-cmd-icon-btn"
                aria-label="关闭"
                onClick={onClose}
              >
                <X size={15} strokeWidth={1.5} />
              </button>
            </div>
          </div>

          {tab === 'ask' ? (
            <>
              <div className="rs-cmd-body">
                {chatMessages.length === 0 ? (
                  <div className="rs-cmd-empty">
                    <div className="rs-cmd-empty-title">
                      基于当前对局时间轴与私人信条提问，点击回复中的时间码可直接联动回放。
                    </div>
                    <div className="rs-cmd-chips">
                      {STARTER_CHIPS.map((chip) => (
                        <button
                          key={chip}
                          type="button"
                          className="rs-cmd-chip"
                          disabled={chatBusy}
                          onClick={() => {
                            void handleSubmit(chip);
                          }}
                        >
                          {chip}
                        </button>
                      ))}
                    </div>
                  </div>
                ) : (
                  chatMessages.map((msg, idx) => {
                    const isUser = msg.role === 'user';
                    const lastAssistantIdx = chatMessages.reduce(
                      (last, item, i) => (item.role === 'assistant' ? i : last),
                      -1,
                    );
                    const isLastAssistant = !isUser && idx === lastAssistantIdx;
                    const msgStreaming =
                      Boolean(msg.streaming) || (isLastAssistant && chatBusy);
                    const msgReasoning =
                      msg.reasoningText && msg.reasoningText.trim().length > 0
                        ? msg.reasoningText
                        : isLastAssistant &&
                            reasoningText &&
                            reasoningText.trim().length > 0
                          ? reasoningText
                          : null;
                    const msgTrace =
                      msg.toolTrace && msg.toolTrace.length > 0
                        ? msg.toolTrace
                        : isLastAssistant && toolTrace && toolTrace.length > 0
                          ? toolTrace
                          : null;
                    const tools =
                      msg.toolCallsExecuted && msg.toolCallsExecuted.length > 0
                        ? msg.toolCallsExecuted
                        : isLastAssistant && lastToolCalls && lastToolCalls.length > 0
                          ? lastToolCalls
                          : null;
                    const hasContent = msg.content.trim().length > 0;
                    return (
                      <div
                        key={`msg-${idx}-${msg.role}`}
                        className={`rs-cmd-msg${isUser ? ' is-user' : ''}`}
                      >
                        {isUser ? (
                          <div className="rs-cmd-msg-bubble">{msg.content}</div>
                        ) : (
                          <>
                            {msgReasoning && (
                              <ReasoningAccordion
                                text={msgReasoning}
                                streaming={msgStreaming}
                                hasContent={hasContent}
                              />
                            )}
                            {msgTrace && (
                              <ToolTraceRow steps={msgTrace} streaming={msgStreaming} />
                            )}
                            {hasContent && (
                              <div className="rs-cmd-msg-assistant">
                                <SafeMarkdownContent
                                  content={msg.content}
                                  onSeek={handleSeek}
                                  lastSeekedLabel={lastSeekedLabel}
                                />
                              </div>
                            )}
                          </>
                        )}
                        {!isUser && tools && !msgStreaming && (
                          <div className="rs-cmd-tool-row">
                            <span>已调用: {tools.join(' · ')}</span>
                          </div>
                        )}
                      </div>
                    );
                  })
                )}

                {chatBusy &&
                  chatMessages[chatMessages.length - 1]?.role !== 'assistant' && (
                    <div className="rs-cmd-msg">
                      {reasoningText && reasoningText.trim().length > 0 && (
                        <ReasoningAccordion
                          text={reasoningText}
                          streaming={true}
                          hasContent={false}
                        />
                      )}
                      {toolTrace && toolTrace.length > 0 && (
                        <ToolTraceRow steps={toolTrace} streaming={true} />
                      )}
                      <div className="rs-cmd-thinking">
                        <Loader2 size={13} strokeWidth={1.5} className="rs-cmd-spin" />
                        <span>
                          {toolTrace && toolTrace.length > 0
                            ? '正在执行战术工具…'
                            : '正在分析时间轴并调用工具…'}
                        </span>
                      </div>
                    </div>
                  )}
                <div ref={threadEndRef} />
              </div>

              <div className="rs-cmd-composer">
                {speechError && (
                  <div className="rs-cmd-inline-error">
                    <AlertCircle size={12} strokeWidth={1.5} />
                    <span>{speechError}</span>
                  </div>
                )}
                <div className="rs-cmd-input-row">
                  <textarea
                    ref={inputRef}
                    rows={1}
                    className="rs-cmd-textarea"
                    placeholder="追问任意时间点、开团选择，或直接存成新信条…"
                    value={input}
                    onChange={(e) => setInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (
                        e.key === 'Enter' &&
                        !e.shiftKey &&
                        !e.nativeEvent.isComposing
                      ) {
                        e.preventDefault();
                        void handleSubmit();
                      }
                    }}
                  />
                  <button
                    type="button"
                    className={`rs-cmd-mic-btn${listening ? ' is-listening' : ''}`}
                    disabled={!speechSupported}
                    title={
                      !speechSupported
                        ? '当前浏览器不支持语音输入'
                        : listening
                          ? '点击停止录音'
                          : '语音提问 (zh-CN)'
                    }
                    aria-label={listening ? '停止语音输入' : '开始语音输入'}
                    onClick={handleToggleSpeech}
                  >
                    {speechSupported ? (
                      <Mic size={15} strokeWidth={1.5} />
                    ) : (
                      <MicOff size={15} strokeWidth={1.5} />
                    )}
                  </button>
                  <button
                    type="button"
                    className="rs-cmd-send-btn"
                    disabled={chatBusy || input.trim().length === 0}
                    aria-label="发送"
                    onClick={() => {
                      void handleSubmit();
                    }}
                  >
                    {chatBusy ? (
                      <Loader2 size={14} strokeWidth={1.5} className="rs-cmd-spin" />
                    ) : (
                      <ArrowUp size={15} strokeWidth={1.5} />
                    )}
                  </button>
                </div>

                <div className="rs-cmd-footer">
                  <div className="rs-cmd-footer-left">
                    <span
                      className="rs-cmd-status-dot"
                      style={{
                        background: byokReady ? '#10B981' : '#F59E0B',
                      }}
                    />
                    <span>{providerLabel}</span>
                    {listening && (
                      <span style={{ color: '#FCA5A5' }}>正在听取语音…</span>
                    )}
                  </div>
                  <button
                    type="button"
                    className={`rs-cmd-link-btn${byokReady ? '' : ' is-warn'}`}
                    onClick={onOpenSettings}
                  >
                    <Settings size={11} strokeWidth={1.5} />
                    <span>{byokReady ? '⌘, 设置' : '前往 ⌘, 配置模型'}</span>
                  </button>
                </div>
              </div>
            </>
          ) : (
            <div className="rs-cmd-body">
              <div className="rs-cmd-rules-toolbar">
                <span className="rs-cmd-rules-hint">
                  已启用 {rules.filter((r) => r.enabled).length} / {rules.length} 条信条
                </span>
                <button
                  type="button"
                  className="rs-cmd-btn"
                  onClick={() => {
                    setEditingId(null);
                    setShowAddForm((prev) => !prev);
                  }}
                >
                  <Plus size={13} strokeWidth={1.5} />
                  <span>新增信条</span>
                </button>
              </div>

              {showAddForm && (
                <form className="rs-cmd-form" onSubmit={(e) => void handleAddRule(e)}>
                  <div className="rs-cmd-form-row">
                    <input
                      type="text"
                      className="rs-cmd-field"
                      placeholder="标题（例：巢虫前必回城）"
                      value={newTitle}
                      onChange={(e) => setNewTitle(e.target.value)}
                      autoFocus
                    />
                    <input
                      type="text"
                      list="rs-cmd-scope-list"
                      className="rs-cmd-field"
                      placeholder="作用域（全局/打野）"
                      value={newScope}
                      onChange={(e) => setNewScope(e.target.value)}
                    />
                  </div>
                  <input
                    type="text"
                    className="rs-cmd-field"
                    placeholder="一句话描述执行标准…"
                    value={newContent}
                    onChange={(e) => setNewContent(e.target.value)}
                  />
                  <div className="rs-cmd-form-actions">
                    <button
                      type="button"
                      className="rs-cmd-btn"
                      onClick={() => setShowAddForm(false)}
                    >
                      取消
                    </button>
                    <button
                      type="submit"
                      className="rs-cmd-btn is-primary"
                      disabled={
                        savingRule || !newTitle.trim() || !newContent.trim()
                      }
                    >
                      {savingRule && (
                        <Loader2 size={12} strokeWidth={1.5} className="rs-cmd-spin" />
                      )}
                      <span>保存信条</span>
                    </button>
                  </div>
                </form>
              )}

              <datalist id="rs-cmd-scope-list">
                {SCOPE_PRESETS.map((preset) => (
                  <option key={preset} value={preset} />
                ))}
              </datalist>

              {rules.length === 0 ? (
                <div className="rs-cmd-rules-empty">
                  暂无信条，点击右上角新增或从下方字幕笔记中提纯。
                </div>
              ) : (
                <div className="rs-cmd-rule-list">
                  {rules.map((rule) => {
                    const isEditing = editingId === rule.id;
                    const isBusy = busyRuleId === rule.id;

                    if (isEditing) {
                      return (
                        <div key={rule.id} className="rs-cmd-form">
                          <div className="rs-cmd-form-row">
                            <input
                              type="text"
                              className="rs-cmd-field"
                              value={editTitle}
                              onChange={(e) => setEditTitle(e.target.value)}
                              autoFocus
                            />
                            <input
                              type="text"
                              list="rs-cmd-scope-list"
                              className="rs-cmd-field"
                              value={editScope}
                              onChange={(e) => setEditScope(e.target.value)}
                            />
                          </div>
                          <input
                            type="text"
                            className="rs-cmd-field"
                            value={editContent}
                            onChange={(e) => setEditContent(e.target.value)}
                          />
                          <div className="rs-cmd-form-actions">
                            <button
                              type="button"
                              className="rs-cmd-btn"
                              onClick={() => setEditingId(null)}
                            >
                              取消
                            </button>
                            <button
                              type="button"
                              className="rs-cmd-btn is-primary"
                              disabled={
                                isBusy || !editTitle.trim() || !editContent.trim()
                              }
                              onClick={() => void handleSaveEdit(rule)}
                            >
                              {isBusy && (
                                <Loader2
                                  size={12}
                                  strokeWidth={1.5}
                                  className="rs-cmd-spin"
                                />
                              )}
                              <span>保存</span>
                            </button>
                          </div>
                        </div>
                      );
                    }

                    return (
                      <div
                        key={rule.id}
                        className={`rs-cmd-rule-row${rule.enabled ? '' : ' is-disabled'}`}
                      >
                        <button
                          type="button"
                          role="checkbox"
                          aria-checked={rule.enabled}
                          aria-label={`启用信条 ${rule.title}`}
                          className={`rs-cmd-check${rule.enabled ? ' is-checked' : ''}`}
                          disabled={isBusy}
                          onClick={() => void handleToggleRule(rule)}
                        >
                          {rule.enabled && <Check size={11} strokeWidth={2.2} />}
                        </button>
                        <div className="rs-cmd-rule-main">
                          <div className="rs-cmd-rule-top">
                            <span className="rs-cmd-rule-title">{rule.title}</span>
                            <span className="rs-cmd-scope-tag">
                              {rule.scope || '全局'}
                            </span>
                            {(() => {
                              const outcomes = (rule.recentOutcomes ?? []).slice(-10);
                              const total =
                                rule.recentTotalCount !== undefined &&
                                rule.recentTotalCount > 0
                                  ? rule.recentTotalCount
                                  : outcomes.length;
                              if (total <= 0 && outcomes.length === 0) {
                                return null;
                              }
                              const pass =
                                rule.recentPassCount !== undefined
                                  ? rule.recentPassCount
                                  : outcomes.filter(Boolean).length;
                              return (
                                <span
                                  className="rs-cmd-spark-wrap"
                                  title={`近 ${total} 次审片通过 ${pass} 次`}
                                >
                                  {outcomes.length > 0 && (
                                    <span className="rs-cmd-spark-dots">
                                      {outcomes.map((ok, dotIdx) => (
                                        <span
                                          key={`${rule.id}-dot-${dotIdx}`}
                                          className={`rs-cmd-spark-dot${ok ? ' is-pass' : ' is-fail'}`}
                                        />
                                      ))}
                                    </span>
                                  )}
                                  <span className="rs-cmd-spark-ratio">
                                    {pass}/{total}
                                  </span>
                                </span>
                              );
                            })()}
                          </div>
                          <div className="rs-cmd-rule-content">{rule.content}</div>
                        </div>
                        <div className="rs-cmd-rule-actions">
                          <button
                            type="button"
                            className="rs-cmd-icon-btn"
                            aria-label={`编辑 ${rule.title}`}
                            disabled={isBusy}
                            onClick={() => handleStartEdit(rule)}
                          >
                            <Pencil size={13} strokeWidth={1.5} />
                          </button>
                          <button
                            type="button"
                            className="rs-cmd-icon-btn"
                            aria-label={`删除 ${rule.title}`}
                            disabled={isBusy}
                            onClick={() => void handleDeleteRule(rule.id)}
                          >
                            <Trash2 size={13} strokeWidth={1.5} />
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              <div className="rs-cmd-drawer">
                <button
                  type="button"
                  className="rs-cmd-drawer-toggle"
                  onClick={() => setDistillOpen((prev) => !prev)}
                >
                  <span className="rs-cmd-drawer-toggle-left">
                    <FileText size={13} strokeWidth={1.5} />
                    <span>从 B 站字幕 / 笔记提纯信条</span>
                  </span>
                  {distillOpen ? (
                    <ChevronDown size={14} strokeWidth={1.5} />
                  ) : (
                    <ChevronRight size={14} strokeWidth={1.5} />
                  )}
                </button>

                {distillOpen && (
                  <div className="rs-cmd-drawer-body">
                    <textarea
                      className="rs-cmd-field-area"
                      placeholder="粘贴 B 站字幕、复盘笔记或高分段攻略文本，将使用当前 BYOK 模型提纯为可执行信条…"
                      value={distillText}
                      onChange={(e) => setDistillText(e.target.value)}
                    />
                    <div className="rs-cmd-distill-foot">
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <input
                          type="text"
                          list="rs-cmd-scope-list"
                          className="rs-cmd-field"
                          style={{ width: 108, height: 28 }}
                          placeholder="作用域"
                          value={distillScope}
                          onChange={(e) => setDistillScope(e.target.value)}
                        />
                        {distillStatus ? (
                          <span
                            className={`rs-cmd-status-msg${distillStatus.kind === 'error' ? ' is-error' : ''}`}
                          >
                            {distillStatus.message}
                          </span>
                        ) : !byokReady ? (
                          <button
                            type="button"
                            className="rs-cmd-link-btn is-warn"
                            onClick={onOpenSettings}
                          >
                            <Settings size={11} strokeWidth={1.5} />
                            <span>先按 ⌘, 配置模型</span>
                          </button>
                        ) : null}
                      </div>

                      <button
                        type="button"
                        className="rs-cmd-btn is-primary"
                        disabled={distilling || distillText.trim().length === 0}
                        onClick={() => void handleDistill()}
                      >
                        {distilling ? (
                          <Loader2 size={12} strokeWidth={1.5} className="rs-cmd-spin" />
                        ) : (
                          <Sparkles size={12} strokeWidth={1.5} />
                        )}
                        <span>{distilling ? '提纯中…' : '提纯信条'}</span>
                      </button>
                    </div>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    </>
  );
}

export default CommandBrainModal;
