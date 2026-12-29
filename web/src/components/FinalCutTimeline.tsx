import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  ChevronDown,
  ChevronUp,
  Loader2,
  Pause,
  Play,
  Radio,
  ScanSearch,
  Table2,
  X,
} from 'lucide-react';
import type {
  MatchDetail,
  MatchEvent,
  PivotPoint,
  RuleAuditMark,
} from '../types/contracts';
import type { PivotRank, PlaybackSpeed } from '../state/useStudioStore';
import { ensurePivotCounterfactual, formatClock, interpolateSample } from '../utils/interp';

export interface FinalCutTimelineProps {
  detail: MatchDetail | null;
  currentSec: number;
  isPlaying: boolean;
  playbackSpeed: PlaybackSpeed;
  selectedPivotRank: PivotRank | null;
  tabHudOpen: boolean;
  directorFollow?: boolean;
  auditing: boolean;
  auditError: string | null;
  onTogglePlay: () => void;
  onSeek: (sec: number) => void;
  onSpeedChange: (speed: PlaybackSpeed) => void;
  onJumpToPivot: (rank: PivotRank) => void;
  onToggleTabHud: () => void;
  onToggleDirectorFollow?: () => void;
  onRunAudit: () => void;
  onDismissAuditError: () => void;
  onOpenSettings: () => void;
}

type TooltipState =
  | { kind: 'pivot'; x: number; pivot: PivotPoint }
  | { kind: 'audit'; x: number; mark: RuleAuditMark }
  | { kind: 'objective'; x: number; event: MatchEvent };

const SPEED_OPTIONS: readonly PlaybackSpeed[] = [0.5, 1, 2, 4];

// Vertical geometry inside the 78px interactive lane (112px total dock - 34px transport bar)
const LANE_HEIGHT = 78;
const PAD_X = 18;
const AUDIT_TRACK_Y = 9;
const PIVOT_TOP_Y = 22;
const WP_TOP_Y = 24;
const WP_MID_Y = 41;
const WP_BOT_Y = 58;
const BASELINE_Y = 59;
const TICK_LABEL_Y = 73;

function clamp(value: number, min: number, max: number): number {
  if (value < min) return min;
  if (value > max) return max;
  return value;
}

function isPivotRank(rank: number): rank is PivotRank {
  return rank === 1 || rank === 2 || rank === 3;
}

function formatDeltaWp(deltaWp: number): string {
  const sign = deltaWp > 0 ? '+' : '';
  return `${sign}${deltaWp.toFixed(1)}%`;
}

function clampRunes(text: string, maxRunes: number): string {
  const chars = Array.from(text);
  if (chars.length <= maxRunes) {
    return text;
  }
  return `${chars.slice(0, maxRunes).join('')}`;
}

function classifyObjective(ev: MatchEvent): 'baron' | 'dragon' | 'herald' | 'grub' | null {
  const kind = ev.type.toUpperCase();
  if (kind === 'BARON' || kind === 'BARON_NASHOR') return 'baron';
  if (kind === 'DRAGON' || kind === 'ELDER_DRAGON') return 'dragon';
  if (kind === 'HERALD' || kind === 'RIFT_HERALD') return 'herald';
  if (kind === 'VOIDGRUB' || kind === 'GRUB' || kind === 'HORDE') return 'grub';
  return null;
}

function objectiveSideColor(side: string): string {
  const norm = side.toLowerCase();
  if (norm === 'blue') return '#3b82f6';
  if (norm === 'red') return '#ef4444';
  return '#a1a1aa';
}

function clampTooltipLeft(x: number, halfWidth = 200): number {
  if (typeof window === 'undefined') return x;
  const halfSafe = Math.min(halfWidth, Math.max(120, window.innerWidth / 2 - 12));
  return clamp(x, halfSafe, Math.max(halfSafe, window.innerWidth - halfSafe));
}

function isPivotButtonTarget(target: EventTarget | null): boolean {
  return target instanceof Element && target.closest('button') !== null;
}

export function FinalCutTimeline({
  detail,
  currentSec,
  isPlaying,
  playbackSpeed,
  selectedPivotRank,
  tabHudOpen,
  directorFollow = false,
  auditing,
  auditError,
  onTogglePlay,
  onSeek,
  onSpeedChange,
  onJumpToPivot,
  onToggleTabHud,
  onToggleDirectorFollow,
  onRunAudit,
  onDismissAuditError,
  onOpenSettings,
}: FinalCutTimelineProps) {
  const uid = useId().replace(/:/g, '');
  const laneRef = useRef<HTMLDivElement | null>(null);
  const draggingRef = useRef<boolean>(false);

  const [laneWidth, setLaneWidth] = useState<number>(960);
  const [isDragging, setIsDragging] = useState<boolean>(false);
  const [hoverX, setHoverX] = useState<number | null>(null);
  const [hoverTip, setHoverTip] = useState<TooltipState | null>(null);
  const [pinnedAuditIdx, setPinnedAuditIdx] = useState<number | null>(null);
  const [reasoningExpanded, setReasoningExpanded] = useState<boolean>(false);

  const durationSec = Math.max(1, detail?.summary.durationSec ?? 0);
  const hasMatch = detail !== null && detail.summary.durationSec > 0;
  const usableWidth = Math.max(1, laneWidth - PAD_X * 2);

  // Track exact pixel width for distortion-free SVG waveform and needle placement
  useEffect(() => {
    const el = laneRef.current;
    if (!el) return;
    const measure = () => {
      const rect = el.getBoundingClientRect();
      if (rect.width > 0) {
        setLaneWidth(rect.width);
      }
    };
    measure();
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', measure);
      return () => window.removeEventListener('resize', measure);
    }
    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.contentRect.width > 0) {
          setLaneWidth(entry.contentRect.width);
        }
      }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Reset pinned audit verdict & hover ghosts when switching matches, re-running audit, or opening Tab HUD
  useEffect(() => {
    setPinnedAuditIdx(null);
    setReasoningExpanded(false);
    setHoverTip(null);
    setHoverX(null);
  }, [detail?.summary.matchId, detail?.auditMarks?.length, tabHudOpen]);

  // Collapse reasoning accordion whenever the pinned audit mark changes
  useEffect(() => {
    setReasoningExpanded(false);
  }, [pinnedAuditIdx]);

  const secToPx = useCallback(
    (sec: number): number => {
      if (!hasMatch) return PAD_X;
      const ratio = clamp(sec / durationSec, 0, 1);
      return PAD_X + ratio * usableWidth;
    },
    [durationSec, hasMatch, usableWidth],
  );

  const clientXToSec = useCallback(
    (clientX: number): number => {
      const el = laneRef.current;
      if (!el || !hasMatch) return 0;
      const rect = el.getBoundingClientRect();
      const localX = clamp(clientX - rect.left - PAD_X, 0, Math.max(1, rect.width - PAD_X * 2));
      return (localX / Math.max(1, rect.width - PAD_X * 2)) * durationSec;
    },
    [durationSec, hasMatch],
  );

  const clientXToLaneLocal = useCallback((clientX: number): number => {
    const el = laneRef.current;
    if (!el) return PAD_X;
    const rect = el.getBoundingClientRect();
    return clamp(clientX - rect.left, PAD_X, Math.max(PAD_X, rect.width - PAD_X));
  }, []);

  const toViewportX = useCallback((localX: number): number => {
    const el = laneRef.current;
    if (!el) return localX;
    return el.getBoundingClientRect().left + localX;
  }, []);

  // Smooth WP(t) waveform geometry
  const waveform = useMemo(() => {
    const samples = detail?.samples ?? [];
    if (!hasMatch || samples.length === 0) {
      return { linePath: '', areaPath: '' };
    }
    const points: Array<{ x: number; y: number }> = [];
    for (let i = 0; i < samples.length; i += 1) {
      const s = samples[i];
      const wp = clamp(s.wpPct, 0, 100);
      const x = secToPx(s.timestampSec);
      const y = WP_BOT_Y - (wp / 100) * (WP_BOT_Y - WP_TOP_Y);
      points.push({ x, y });
    }
    const lineParts: string[] = [];
    for (let i = 0; i < points.length; i += 1) {
      const pt = points[i];
      lineParts.push(`${i === 0 ? 'M' : 'L'}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`);
    }
    const linePath = lineParts.join(' ');
    const first = points[0];
    const last = points[points.length - 1];
    const areaPath = `${linePath} L${last.x.toFixed(1)},${WP_MID_Y} L${first.x.toFixed(1)},${WP_MID_Y} Z`;
    return { linePath, areaPath };
  }, [detail?.samples, hasMatch, secToPx]);

  // 5-minute timeline tick marks (05:00, 10:00, ...)
  const fiveMinTicks = useMemo(() => {
    if (!hasMatch) return [] as Array<{ sec: number; x: number; label: string }>;
    const ticks: Array<{ sec: number; x: number; label: string }> = [];
    for (let sec = 300; sec < durationSec - 20; sec += 300) {
      ticks.push({
        sec,
        x: secToPx(sec),
        label: formatClock(sec),
      });
    }
    return ticks;
  }, [durationSec, hasMatch, secToPx]);

  // Objective micro-dots along baseline
  const objectives = useMemo(() => {
    if (!detail || !hasMatch) return [];
    const list: Array<{
      event: MatchEvent;
      kind: 'baron' | 'dragon' | 'herald' | 'grub';
      x: number;
      color: string;
      isSoul: boolean;
    }> = [];
    for (const ev of detail.events ?? []) {
      const kind = classifyObjective(ev);
      if (!kind) continue;
      list.push({
        event: ev,
        kind,
        x: secToPx(ev.timestampSec),
        color: objectiveSideColor(ev.side),
        isSoul: kind === 'dragon' && ev.labelCn.includes('龙魂'),
      });
    }
    return list;
  }, [detail, hasMatch, secToPx]);

  // Sorted top 3 pivots
  const sortedPivots = useMemo(() => {
    if (!detail?.pivots) return [] as PivotPoint[];
    return [...detail.pivots]
      .filter((p) => isPivotRank(p.rank))
      .sort((a, b) => a.rank - b.rank)
      .slice(0, 3);
  }, [detail?.pivots]);

  const activePivot = useMemo<PivotPoint | null>(() => {
    if (!detail || selectedPivotRank === null) return null;
    return sortedPivots.find((p) => p.rank === selectedPivotRank) ?? null;
  }, [detail, selectedPivotRank, sortedPivots]);

  const counterfactualData = useMemo(() => {
    if (!detail || !hasMatch || !activePivot) return null;
    const branch = ensurePivotCounterfactual(detail, activePivot);
    if (!branch.samples || branch.samples.length === 0) return null;

    const lineParts: string[] = [];
    for (let i = 0; i < branch.samples.length; i += 1) {
      const s = branch.samples[i];
      const wp = clamp(s.wpPct, 0, 100);
      const x = secToPx(s.timestampSec);
      const y = WP_BOT_Y - (wp / 100) * (WP_BOT_Y - WP_TOP_Y);
      lineParts.push(`${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`);
    }
    const linePath = lineParts.join(' ');
    const actualRevParts = [...branch.samples]
      .reverse()
      .map((s) => {
        const st = interpolateSample(detail, s.timestampSec);
        const wp = clamp(st.wpPct, 0, 100);
        const x = secToPx(s.timestampSec);
        const y = WP_BOT_Y - (wp / 100) * (WP_BOT_Y - WP_TOP_Y);
        return `L${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
    const bandPath = actualRevParts ? `${linePath} ${actualRevParts} Z` : '';

    return {
      branch,
      linePath,
      bandPath,
      signedGold: `${branch.goldSwing60s >= 0 ? '+' : ''}${Math.round(branch.goldSwing60s)}`,
      signedWp: `${branch.recoveredWp >= 0 ? '+' : ''}${branch.recoveredWp.toFixed(1)}`,
    };
  }, [detail, hasMatch, activePivot, secToPx]);

  const auditMarks = useMemo(() => {
    if (!detail?.auditMarks) return [] as RuleAuditMark[];
    return [...detail.auditMarks].sort((a, b) => a.timestampSec - b.timestampSec);
  }, [detail?.auditMarks]);

  const auditSummary = useMemo(() => {
    let passCount = 0;
    let failCount = 0;
    for (const mark of auditMarks) {
      if (mark.passed) passCount += 1;
      else failCount += 1;
    }
    return { passCount, failCount };
  }, [auditMarks]);

  const isAuditPinned = !hoverTip && pinnedAuditIdx !== null && auditMarks[pinnedAuditIdx] !== undefined;

  const activeTooltip = useMemo<TooltipState | null>(() => {
    if (hoverTip) return hoverTip;
    if (pinnedAuditIdx !== null && auditMarks[pinnedAuditIdx]) {
      const mark = auditMarks[pinnedAuditIdx];
      return {
        kind: 'audit',
        x: toViewportX(secToPx(mark.timestampSec)),
        mark,
      };
    }
    return null;
  }, [auditMarks, hoverTip, pinnedAuditIdx, secToPx, toViewportX]);

  const handleCycleAuditMark = useCallback(() => {
    if (auditMarks.length === 0) return;
    const nextIdx = pinnedAuditIdx === null ? 0 : (pinnedAuditIdx + 1) % auditMarks.length;
    const target = auditMarks[nextIdx];
    setHoverTip(null);
    setHoverX(null);
    setPinnedAuditIdx(nextIdx);
    onSeek(target.timestampSec);
  }, [auditMarks, onSeek, pinnedAuditIdx]);

  // Pointer-capture smooth scrubbing
  const handleLanePointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!hasMatch || e.button !== 0 || isPivotButtonTarget(e.target)) {
        return;
      }
      e.preventDefault();
      e.currentTarget.setPointerCapture(e.pointerId);
      draggingRef.current = true;
      setIsDragging(true);
      setPinnedAuditIdx(null);
      setHoverTip(null);
      setHoverX(clientXToLaneLocal(e.clientX));
      onSeek(clientXToSec(e.clientX));
    },
    [clientXToLaneLocal, clientXToSec, hasMatch, onSeek],
  );

  const handleLanePointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!hasMatch) return;
      const localX = clientXToLaneLocal(e.clientX);
      setHoverX(localX);
      if (draggingRef.current) {
        onSeek(clientXToSec(e.clientX));
      }
    },
    [clientXToLaneLocal, clientXToSec, hasMatch, onSeek],
  );

  const handleLanePointerEnd = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!draggingRef.current) return;
      draggingRef.current = false;
      setIsDragging(false);
      setHoverX(null);
      if (e.currentTarget.hasPointerCapture(e.pointerId)) {
        e.currentTarget.releasePointerCapture(e.pointerId);
      }
    },
    [],
  );

  const handleLanePointerLeave = useCallback(() => {
    if (!draggingRef.current) {
      setHoverX(null);
    }
  }, []);

  const playheadPx = secToPx(currentSec);
  const clampedTimecapPx = clamp(playheadPx, 24, Math.max(24, laneWidth - 24));
  const hoverSec = hoverX !== null ? clamp(((hoverX - PAD_X) / usableWidth) * durationSec, 0, durationSec) : null;
  const clampedHoverCapPx = hoverX !== null ? clamp(hoverX, 24, Math.max(24, laneWidth - 24)) : 0;

  const clipAboveId = `rs-wp-above-${uid}`;
  const clipBelowId = `rs-wp-below-${uid}`;
  const gradBlueId = `rs-wp-blue-${uid}`;
  const gradRedId = `rs-wp-red-${uid}`;

  return (
    <footer
      className="timeline-dock"
      aria-label="对局时间轴控制台"
      style={{ position: 'relative' }}
    >
      {/* Inline non-blocking audit error prompt anchored above the dock */}
      {auditError && (
        <div
          role="alert"
          style={{
            position: 'fixed',
            right: 14,
            bottom: 118,
            zIndex: 66,
            display: 'inline-flex',
            alignItems: 'center',
            gap: 8,
            maxWidth: 'min(460px, calc(100vw - 28px))',
            height: 30,
            padding: '0 10px',
            borderRadius: 7,
            background: 'rgba(20, 16, 18, 0.94)',
            backdropFilter: 'blur(18px)',
            WebkitBackdropFilter: 'blur(18px)',
            border: '1px solid rgba(239, 68, 68, 0.28)',
            boxShadow: '0 10px 30px rgba(0, 0, 0, 0.48)',
            fontSize: 11.5,
            color: '#fafafa',
          }}
        >
          <AlertCircle
            size={13}
            strokeWidth={1.5}
            style={{ color: '#ef4444', flexShrink: 0 }}
          />
          <span
            style={{
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
              color: '#d4d4d8',
            }}
            title={auditError}
          >
            {clampRunes(auditError, 30)}
          </span>
          <button
            type="button"
            onClick={() => {
              onDismissAuditError();
              onOpenSettings();
            }}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 4,
              height: 20,
              padding: '0 7px',
              borderRadius: 4,
              border: '1px solid rgba(255, 255, 255, 0.14)',
              background: 'rgba(255, 255, 255, 0.06)',
              color: '#fafafa',
              fontSize: 11,
              fontWeight: 500,
              whiteSpace: 'nowrap',
              flexShrink: 0,
            }}
          >
            打开 ⌘,
          </button>
          <button
            type="button"
            className="btn-icon"
            onClick={onDismissAuditError}
            aria-label="关闭提示"
            style={{ width: 18, height: 18, flexShrink: 0 }}
          >
            <X size={11} strokeWidth={1.6} />
          </button>
        </div>
      )}

      {/* Fixed-positioned hover/pinned tooltip so dock overflow:hidden never clips */}
      {activeTooltip && (
        <div
          style={{
            position: 'fixed',
            bottom: 118,
            left: clampTooltipLeft(
              activeTooltip.x,
              activeTooltip.kind === 'audit' && isAuditPinned && reasoningExpanded ? 220 : 200,
            ),
            transform: 'translateX(-50%)',
            zIndex: 65,
            display: 'inline-flex',
            flexDirection: 'column',
            maxWidth:
              activeTooltip.kind === 'audit' && isAuditPinned && reasoningExpanded
                ? 'min(430px, calc(100vw - 24px))'
                : 'calc(100vw - 24px)',
            overflow: 'hidden',
            borderRadius: 6,
            background: 'rgba(18, 18, 22, 0.95)',
            backdropFilter: 'blur(18px)',
            WebkitBackdropFilter: 'blur(18px)',
            border: '1px solid rgba(255, 255, 255, 0.11)',
            boxShadow: '0 8px 24px rgba(0, 0, 0, 0.48)',
            fontSize: 11.5,
            color: '#fafafa',
            pointerEvents: activeTooltip.kind === 'audit' && isAuditPinned ? 'auto' : 'none',
          }}
        >
          <div
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 7,
              height: 26,
              padding: '0 9px',
              whiteSpace: 'nowrap',
            }}
          >
            {activeTooltip.kind === 'pivot' && (
              <>
                <span
                  className="mono"
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    width: 15,
                    height: 15,
                    borderRadius: 9999,
                    fontSize: 9.5,
                    fontWeight: 700,
                    background:
                      activeTooltip.pivot.deltaWp < 0
                        ? 'rgba(239, 68, 68, 0.22)'
                        : 'rgba(16, 185, 129, 0.22)',
                    color: activeTooltip.pivot.deltaWp < 0 ? '#f87171' : '#34d399',
                    border: `1px solid ${
                      activeTooltip.pivot.deltaWp < 0
                        ? 'rgba(239, 68, 68, 0.5)'
                        : 'rgba(16, 185, 129, 0.5)'
                    }`,
                  }}
                >
                  {activeTooltip.pivot.rank}
                </span>
                <span className="mono" style={{ color: '#a1a1aa', fontSize: 10.5 }}>
                  {formatClock(activeTooltip.pivot.timestampSec)}
                </span>
                <span style={{ color: '#fafafa', fontWeight: 500 }}>
                  {clampRunes(activeTooltip.pivot.headlineCn, 26)}
                </span>
                <span
                  className="mono"
                  style={{
                    fontSize: 10.5,
                    fontWeight: 600,
                    color: activeTooltip.pivot.deltaWp < 0 ? '#ef4444' : '#10b981',
                  }}
                >
                  {formatDeltaWp(activeTooltip.pivot.deltaWp)}
                </span>
              </>
            )}

            {activeTooltip.kind === 'audit' && (
              <>
                <span
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    width: 14,
                    height: 14,
                    borderRadius: 9999,
                    background: activeTooltip.mark.passed
                      ? 'rgba(16, 185, 129, 0.2)'
                      : 'rgba(239, 68, 68, 0.2)',
                    color: activeTooltip.mark.passed ? '#10b981' : '#ef4444',
                    flexShrink: 0,
                  }}
                >
                  {activeTooltip.mark.passed ? (
                    <Check size={9} strokeWidth={2.2} />
                  ) : (
                    <X size={9} strokeWidth={2.2} />
                  )}
                </span>
                <span className="mono" style={{ color: '#a1a1aa', fontSize: 10.5 }}>
                  {formatClock(activeTooltip.mark.timestampSec)}
                </span>
                <span style={{ color: '#fafafa', fontWeight: 500 }}>
                  {clampRunes(activeTooltip.mark.verdictCn, 26)}
                </span>
                {isAuditPinned && activeTooltip.mark.reasoningCn && (
                  <button
                    type="button"
                    onClick={() => setReasoningExpanded((prev) => !prev)}
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 2,
                      height: 18,
                      padding: '0 5px',
                      borderRadius: 4,
                      border: '1px solid rgba(255, 255, 255, 0.1)',
                      background: 'rgba(255, 255, 255, 0.05)',
                      color: '#a1a1aa',
                      fontSize: 10,
                      marginLeft: 2,
                    }}
                  >
                    <span>{reasoningExpanded ? '收起' : '推理'}</span>
                    {reasoningExpanded ? (
                      <ChevronDown size={10} strokeWidth={1.6} />
                    ) : (
                      <ChevronUp size={10} strokeWidth={1.6} />
                    )}
                  </button>
                )}
                {isAuditPinned && (
                  <button
                    type="button"
                    className="btn-icon"
                    aria-label="关闭审片标记"
                    onClick={() => {
                      setPinnedAuditIdx(null);
                      setReasoningExpanded(false);
                    }}
                    style={{ width: 16, height: 16, marginLeft: 1 }}
                  >
                    <X size={10} strokeWidth={1.7} />
                  </button>
                )}
              </>
            )}

            {activeTooltip.kind === 'objective' && (
              <>
                <span
                  style={{
                    width: 6,
                    height: 6,
                    borderRadius: activeTooltip.event.type.toUpperCase() === 'BARON' ? 1 : 9999,
                    transform:
                      activeTooltip.event.type.toUpperCase() === 'BARON' ? 'rotate(45deg)' : undefined,
                    background: objectiveSideColor(activeTooltip.event.side),
                  }}
                />
                <span className="mono" style={{ color: '#a1a1aa', fontSize: 10.5 }}>
                  {formatClock(activeTooltip.event.timestampSec)}
                </span>
                <span style={{ color: '#e4e4e7' }}>
                  {clampRunes(activeTooltip.event.labelCn, 22)}
                </span>
              </>
            )}
          </div>

          {activeTooltip.kind === 'audit' &&
            isAuditPinned &&
            reasoningExpanded &&
            activeTooltip.mark.reasoningCn && (
              <div
                className="rs-scroll selectable"
                style={{
                  borderTop: '1px solid rgba(255, 255, 255, 0.075)',
                  padding: '6px 10px 7px',
                  maxHeight: 96,
                  fontSize: 11,
                  lineHeight: 1.5,
                  color: '#a1a1aa',
                  whiteSpace: 'normal',
                  wordBreak: 'break-word',
                }}
              >
                {activeTooltip.mark.reasoningCn}
              </div>
            )}
        </div>
      )}

      {/* Top slim transport bar (34px) */}
      <div className="timeline-transport">
        {/* Left: play/pause, clock, speed selector */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
          <button
            type="button"
            className="btn-icon"
            onClick={onTogglePlay}
            disabled={!hasMatch}
            aria-label={isPlaying ? '暂停' : '播放'}
            title="播放 / 暂停 (Space)"
            style={{ width: 24, height: 24, color: hasMatch ? '#fafafa' : undefined }}
          >
            {isPlaying ? (
              <Pause size={13} strokeWidth={1.6} />
            ) : (
              <Play size={13} strokeWidth={1.6} style={{ marginLeft: 1 }} />
            )}
          </button>

          <div
            className="mono"
            style={{
              display: 'inline-flex',
              alignItems: 'baseline',
              gap: 4,
              fontSize: 11.5,
              whiteSpace: 'nowrap',
            }}
          >
            <span style={{ color: '#fafafa', fontWeight: 500 }}>
              {formatClock(currentSec)}
            </span>
            <span style={{ color: '#52525b' }}>/</span>
            <span style={{ color: '#71717a' }}>
              {formatClock(hasMatch ? durationSec : 0)}
            </span>
          </div>

          <div
            role="group"
            aria-label="播放倍速"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              padding: 2,
              gap: 1,
              borderRadius: 5,
              border: '1px solid rgba(255, 255, 255, 0.065)',
              background: 'rgba(255, 255, 255, 0.025)',
            }}
          >
            {SPEED_OPTIONS.map((sp) => {
              const active = playbackSpeed === sp;
              return (
                <button
                  key={sp}
                  type="button"
                  onClick={() => onSpeedChange(sp)}
                  className="tabular-nums"
                  style={{
                    height: 18,
                    padding: '0 6px',
                    borderRadius: 3.5,
                    fontSize: 10.5,
                    fontWeight: active ? 600 : 400,
                    color: active ? '#fafafa' : '#71717a',
                    background: active ? 'rgba(255, 255, 255, 0.11)' : 'transparent',
                    transition: 'background-color 120ms ease, color 120ms ease',
                  }}
                >
                  {sp}×
                </button>
              );
            })}
          </div>
        </div>

        {/* Right: counterfactual pill, 1/2/3 pivot jumpers, Tab HUD toggle, R semantic audit */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
          {counterfactualData && (
            <span
              className="mono"
              title={`${counterfactualData.branch.titleCn} · ${counterfactualData.branch.summaryCn}`}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                height: 21,
                padding: '0 7px',
                borderRadius: 9999,
                fontSize: 10.5,
                fontWeight: 500,
                background: 'rgba(16, 185, 129, 0.08)',
                border: '1px solid rgba(16, 185, 129, 0.24)',
                color: '#d4d4d8',
                whiteSpace: 'nowrap',
                fontVariantNumeric: 'tabular-nums',
              }}
            >
              <span style={{ color: '#a1a1aa' }}>推演 60s:</span>
              <span
                style={{
                  color: counterfactualData.branch.recoveredWp >= 0 ? '#10B981' : '#a1a1aa',
                  fontWeight: 600,
                }}
              >
                {counterfactualData.signedGold}g · {counterfactualData.signedWp}%
              </span>
            </span>
          )}

          {sortedPivots.length > 0 && (
            <div
              role="group"
              aria-label="关键转折点跳转"
              style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}
            >
              {sortedPivots.map((pivot) => {
                if (!isPivotRank(pivot.rank)) return null;
                const active = selectedPivotRank === pivot.rank;
                const neg = pivot.deltaWp < 0;
                const dotColor = neg ? '#ef4444' : '#10b981';
                return (
                  <button
                    key={pivot.rank}
                    type="button"
                    onClick={() => onJumpToPivot(pivot.rank as PivotRank)}
                    title={`#${pivot.rank} ${formatClock(pivot.timestampSec)} · ${pivot.headlineCn} (${formatDeltaWp(pivot.deltaWp)})`}
                    className="mono"
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 4,
                      height: 22,
                      padding: '0 6px',
                      borderRadius: 4.5,
                      border: `1px solid ${
                        active ? 'rgba(255, 255, 255, 0.22)' : 'rgba(255, 255, 255, 0.065)'
                      }`,
                      background: active ? 'rgba(255, 255, 255, 0.09)' : 'rgba(255, 255, 255, 0.02)',
                      color: active ? '#fafafa' : '#a1a1aa',
                      fontSize: 10.5,
                      fontWeight: 500,
                    }}
                  >
                    <span
                      style={{
                        width: 5,
                        height: 5,
                        borderRadius: 9999,
                        background: dotColor,
                        flexShrink: 0,
                      }}
                    />
                    {pivot.rank}
                  </button>
                );
              })}
            </div>
          )}

          <div
            aria-hidden="true"
            style={{
              width: 1,
              height: 14,
              background: 'rgba(255, 255, 255, 0.08)',
              margin: '0 2px',
            }}
          />

          {onToggleDirectorFollow && (
            <button
              type="button"
              className="btn-hairline"
              onClick={onToggleDirectorFollow}
              disabled={!hasMatch}
              title="开启后实时同步官方 3D 回放客户端当前播放进度"
              aria-pressed={directorFollow}
              style={{
                height: 22,
                padding: '0 8px',
                fontSize: 11,
                borderColor: directorFollow ? 'rgba(16, 185, 129, 0.36)' : undefined,
                background: directorFollow ? 'rgba(16, 185, 129, 0.14)' : undefined,
                color: directorFollow ? '#34d399' : undefined,
              }}
            >
              <Radio
                size={12}
                strokeWidth={1.5}
                className={directorFollow ? 'rs-pulse' : undefined}
              />
              <span>3D 跟随</span>
            </button>
          )}

          <button
            type="button"
            className={`btn-hairline${tabHudOpen ? ' active' : ''}`}
            onClick={onToggleTabHud}
            disabled={!hasMatch}
            title="按住或点击查看实时装备面板 (Tab)"
            style={{ height: 22, padding: '0 8px', fontSize: 11 }}
          >
            <Table2 size={12} strokeWidth={1.5} />
            <span>Tab 面板</span>
          </button>

          <button
            type="button"
            className="btn-hairline"
            onClick={onRunAudit}
            disabled={!hasMatch || auditing}
            title="使用你的 BYOK 模型运行语义审片 (R)"
            style={{
              height: 22,
              padding: '0 8px',
              fontSize: 11,
              color: auditing ? '#fafafa' : undefined,
              borderColor: auditing ? 'rgba(255, 255, 255, 0.16)' : undefined,
            }}
          >
            {auditing ? (
              <Loader2 size={12} strokeWidth={1.5} className="rs-spin" />
            ) : (
              <ScanSearch size={12} strokeWidth={1.5} />
            )}
            <span>{auditing ? '审片中' : 'R 语义审片'}</span>
          </button>

          {auditMarks.length > 0 && (
            <button
              type="button"
              className="btn-hairline mono"
              onClick={handleCycleAuditMark}
              title="点击逐条跳转并查看语义审片标记"
              style={{
                height: 22,
                padding: '0 7px',
                gap: 4,
                fontSize: 10.5,
                borderColor:
                  pinnedAuditIdx !== null ? 'rgba(255, 255, 255, 0.2)' : 'rgba(255, 255, 255, 0.08)',
                background:
                  pinnedAuditIdx !== null ? 'rgba(255, 255, 255, 0.08)' : 'rgba(255, 255, 255, 0.025)',
              }}
            >
              <span
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 2,
                  color: '#34d399',
                }}
              >
                <Check size={10} strokeWidth={2.2} />
                {auditSummary.passCount}
              </span>
              <span style={{ color: '#52525b' }}>·</span>
              <span
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 2,
                  color: '#f87171',
                }}
              >
                <X size={10} strokeWidth={2.2} />
                {auditSummary.failCount}
              </span>
            </button>
          )}
        </div>
      </div>

      {/* Interactive full-width SVG + DOM scrubber lane (78px) */}
      <div
        ref={laneRef}
        className="timeline-lane"
        role="slider"
        aria-label="对局时间轴进度"
        aria-valuemin={0}
        aria-valuemax={hasMatch ? durationSec : 0}
        aria-valuenow={Math.round(currentSec)}
        aria-valuetext={formatClock(currentSec)}
        tabIndex={hasMatch ? 0 : -1}
        onPointerDown={handleLanePointerDown}
        onPointerMove={handleLanePointerMove}
        onPointerUp={handleLanePointerEnd}
        onPointerCancel={handleLanePointerEnd}
        onPointerLeave={handleLanePointerLeave}
        style={{
          height: LANE_HEIGHT,
          cursor: hasMatch ? (isDragging ? 'grabbing' : 'col-resize') : 'default',
        }}
      >
        {/* Whisper-thin WP(t) horizon waveform + 5m ticks SVG */}
        <svg
          width={laneWidth}
          height={LANE_HEIGHT}
          viewBox={`0 0 ${laneWidth} ${LANE_HEIGHT}`}
          aria-hidden="true"
          style={{ display: 'block', pointerEvents: 'none' }}
        >
          <defs>
            <clipPath id={clipAboveId}>
              <rect x={0} y={0} width={laneWidth} height={WP_MID_Y} />
            </clipPath>
            <clipPath id={clipBelowId}>
              <rect x={0} y={WP_MID_Y} width={laneWidth} height={LANE_HEIGHT - WP_MID_Y} />
            </clipPath>
            <linearGradient id={gradBlueId} x1="0" y1={WP_TOP_Y} x2="0" y2={WP_MID_Y} gradientUnits="userSpaceOnUse">
              <stop offset="0%" stopColor="#3b82f6" stopOpacity={0.28} />
              <stop offset="100%" stopColor="#3b82f6" stopOpacity={0.03} />
            </linearGradient>
            <linearGradient id={gradRedId} x1="0" y1={WP_MID_Y} x2="0" y2={WP_BOT_Y} gradientUnits="userSpaceOnUse">
              <stop offset="0%" stopColor="#ef4444" stopOpacity={0.03} />
              <stop offset="100%" stopColor="#ef4444" stopOpacity={0.28} />
            </linearGradient>
          </defs>

          {/* Dedicated slim upper track guide for BYOK semantic audit pins */}
          <line
            x1={PAD_X}
            y1={AUDIT_TRACK_Y}
            x2={Math.max(PAD_X, laneWidth - PAD_X)}
            y2={AUDIT_TRACK_Y}
            stroke="rgba(255, 255, 255, 0.045)"
            strokeWidth={1}
          />
          <line
            x1={PAD_X}
            y1={17.5}
            x2={Math.max(PAD_X, laneWidth - PAD_X)}
            y2={17.5}
            stroke="rgba(255, 255, 255, 0.04)"
            strokeWidth={1}
          />

          {/* 50% WP center horizon axis */}
          <line
            x1={PAD_X}
            y1={WP_MID_Y}
            x2={Math.max(PAD_X, laneWidth - PAD_X)}
            y2={WP_MID_Y}
            stroke="rgba(255, 255, 255, 0.09)"
            strokeDasharray="2 3"
            strokeWidth={1}
          />

          {/* Baseline */}
          <line
            x1={PAD_X}
            y1={BASELINE_Y}
            x2={Math.max(PAD_X, laneWidth - PAD_X)}
            y2={BASELINE_Y}
            stroke="rgba(255, 255, 255, 0.1)"
            strokeWidth={1}
          />

          {/* WP(t) translucent fills & whisper-thin horizon curve */}
          {waveform.areaPath && (
            <>
              <path
                d={waveform.areaPath}
                fill={`url(#${gradBlueId})`}
                clipPath={`url(#${clipAboveId})`}
              />
              <path
                d={waveform.areaPath}
                fill={`url(#${gradRedId})`}
                clipPath={`url(#${clipBelowId})`}
              />
              <path
                d={waveform.linePath}
                fill="none"
                stroke="#3b82f6"
                strokeOpacity={0.78}
                strokeWidth={1.2}
                clipPath={`url(#${clipAboveId})`}
              />
              <path
                d={waveform.linePath}
                fill="none"
                stroke="#ef4444"
                strokeOpacity={0.78}
                strokeWidth={1.2}
                clipPath={`url(#${clipBelowId})`}
              />
            </>
          )}

          {/* Counterfactual emerald dashed WP curve over [t-10s..t+90s] */}
          {counterfactualData && (
            <g>
              {counterfactualData.bandPath && (
                <path
                  d={counterfactualData.bandPath}
                  fill="rgba(16, 185, 129, 0.14)"
                />
              )}
              <path
                d={counterfactualData.linePath}
                fill="none"
                stroke="#10B981"
                strokeWidth={1.6}
                strokeDasharray="4 3"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </g>
          )}

          {/* Subtle elapsed highlight along baseline */}
          {hasMatch && (
            <line
              x1={PAD_X}
              y1={BASELINE_Y}
              x2={clamp(playheadPx, PAD_X, Math.max(PAD_X, laneWidth - PAD_X))}
              y2={BASELINE_Y}
              stroke="rgba(250, 250, 250, 0.36)"
              strokeWidth={1}
            />
          )}

          {/* 5-minute ticks */}
          {fiveMinTicks.map((tick) => (
            <g key={tick.sec}>
              <line
                x1={tick.x}
                y1={BASELINE_Y}
                x2={tick.x}
                y2={BASELINE_Y + 4}
                stroke="rgba(255, 255, 255, 0.16)"
                strokeWidth={1}
              />
              <text
                x={tick.x}
                y={TICK_LABEL_Y}
                textAnchor="middle"
                fill="#52525b"
                fontSize={9.5}
                fontFamily="JetBrains Mono, SF Mono, ui-monospace, monospace"
                style={{ fontVariantNumeric: 'tabular-nums' }}
              >
                {tick.label}
              </text>
            </g>
          ))}
        </svg>

        {/* Objective micro-dots cleanly positioned along baseline */}
        {objectives.map((obj) => {
          const size = obj.kind === 'baron' ? 6 : obj.kind === 'grub' ? 3.5 : 4.5;
          const isDiamond = obj.kind === 'baron';
          const isSquare = obj.kind === 'herald';
          return (
            <button
              key={obj.event.id}
              type="button"
              aria-label={`${formatClock(obj.event.timestampSec)} ${obj.event.labelCn}`}
              onClick={(e) => {
                e.stopPropagation();
                onSeek(obj.event.timestampSec);
              }}
              onMouseEnter={(e) => {
                const rect = e.currentTarget.getBoundingClientRect();
                setHoverTip({
                  kind: 'objective',
                  x: rect.left + rect.width / 2,
                  event: obj.event,
                });
              }}
              onMouseLeave={() => setHoverTip(null)}
              style={{
                position: 'absolute',
                left: obj.x,
                top: BASELINE_Y,
                width: 10,
                height: 10,
                transform: 'translate(-50%, -50%)',
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                zIndex: 4,
              }}
            >
              <span
                style={{
                  display: 'block',
                  width: size,
                  height: size,
                  borderRadius: isDiamond || isSquare ? 1 : 9999,
                  transform: isDiamond ? 'rotate(45deg)' : undefined,
                  background: isSquare ? '#101013' : obj.color,
                  border: isSquare
                    ? `1.2px solid ${obj.color}`
                    : obj.isSoul
                      ? '1px solid #10b981'
                      : isDiamond
                        ? '0.75px solid rgba(250, 250, 250, 0.7)'
                        : '0.5px solid #101013',
                  opacity: obj.kind === 'grub' ? 0.8 : 0.92,
                }}
              />
            </button>
          );
        })}

        {/* Dedicated slim upper track: BYOK Semantic Audit pins */}
        {auditMarks.map((mark, idx) => {
          const x = secToPx(mark.timestampSec);
          const color = mark.passed ? '#10b981' : '#ef4444';
          const bg = mark.passed ? 'rgba(16, 185, 129, 0.2)' : 'rgba(239, 68, 68, 0.2)';
          const active = pinnedAuditIdx === idx;
          return (
            <button
              key={`${mark.ruleId}-${mark.timestampSec}-${idx}`}
              type="button"
              aria-label={`审片标记 ${formatClock(mark.timestampSec)} ${mark.verdictCn}`}
              onClick={(e) => {
                e.stopPropagation();
                onSeek(mark.timestampSec);
                setHoverX(null);
                setPinnedAuditIdx((prev) => (prev === idx ? null : idx));
              }}
              onMouseEnter={(e) => {
                const rect = e.currentTarget.getBoundingClientRect();
                setHoverTip({
                  kind: 'audit',
                  x: rect.left + rect.width / 2,
                  mark,
                });
              }}
              onMouseLeave={() => setHoverTip(null)}
              style={{
                position: 'absolute',
                left: x,
                top: AUDIT_TRACK_Y,
                width: 12,
                height: 12,
                transform: 'translate(-50%, -50%)',
                borderRadius: 9999,
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                background: bg,
                border: `1px solid ${color}`,
                color,
                boxShadow: active ? `0 0 0 2px rgba(250, 250, 250, 0.24)` : undefined,
                zIndex: 9,
              }}
            >
              {mark.passed ? (
                <Check size={8} strokeWidth={2.2} />
              ) : (
                <X size={8} strokeWidth={2.2} />
              )}
            </button>
          );
        })}

        {/* 3 numbered Pivot needles rising sharply above baseline */}
        {sortedPivots.map((pivot) => {
          if (!isPivotRank(pivot.rank)) return null;
          const x = secToPx(pivot.timestampSec);
          const neg = pivot.deltaWp < 0;
          const accent = neg ? '#ef4444' : '#10b981';
          const active = selectedPivotRank === pivot.rank;
          return (
            <button
              key={pivot.rank}
              type="button"
              aria-label={`转折点 ${pivot.rank} ${formatClock(pivot.timestampSec)} ${pivot.headlineCn}`}
              onClick={(e) => {
                e.stopPropagation();
                setPinnedAuditIdx(null);
                setHoverX(null);
                onJumpToPivot(pivot.rank as PivotRank);
              }}
              onMouseEnter={(e) => {
                const rect = e.currentTarget.getBoundingClientRect();
                setHoverTip({
                  kind: 'pivot',
                  x: rect.left + rect.width / 2,
                  pivot,
                });
              }}
              onMouseLeave={() => setHoverTip(null)}
              style={{
                position: 'absolute',
                left: x,
                top: PIVOT_TOP_Y,
                height: BASELINE_Y - PIVOT_TOP_Y,
                width: 18,
                transform: 'translateX(-50%)',
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                zIndex: active ? 11 : 7,
              }}
            >
              <span
                className="mono"
                style={{
                  position: 'relative',
                  zIndex: 2,
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  width: 14,
                  height: 14,
                  borderRadius: 9999,
                  fontSize: 9,
                  fontWeight: 700,
                  lineHeight: 1,
                  background: active ? accent : '#121216',
                  color: active ? '#09090b' : accent,
                  border: `1.25px solid ${accent}`,
                  boxShadow: active ? `0 0 10px ${neg ? 'rgba(239,68,68,0.45)' : 'rgba(16,185,129,0.45)'}` : '0 2px 6px rgba(0,0,0,0.45)',
                  flexShrink: 0,
                  transition: 'transform 120ms ease, background-color 120ms ease',
                }}
              >
                {pivot.rank}
              </span>
              <span
                style={{
                  width: 1.5,
                  flex: 1,
                  background: accent,
                  opacity: active ? 0.96 : 0.68,
                }}
              />
            </button>
          );
        })}

        {/* Whisper-thin hover ghost scrub cursor */}
        {hasMatch && hoverX !== null && !isDragging && hoverSec !== null && (
          <>
            <div
              aria-hidden="true"
              style={{
                position: 'absolute',
                left: hoverX,
                top: 0,
                bottom: 0,
                width: 1,
                background: 'rgba(255, 255, 255, 0.16)',
                pointerEvents: 'none',
                zIndex: 3,
              }}
            />
            {!activeTooltip && Math.abs(hoverX - playheadPx) > 36 && (
              <div
                aria-hidden="true"
                className="mono"
                style={{
                  position: 'absolute',
                  left: clampedHoverCapPx,
                  top: 2,
                  transform: 'translateX(-50%)',
                  padding: '0 4px',
                  height: 14,
                  lineHeight: '14px',
                  borderRadius: 3,
                  fontSize: 9.5,
                  color: '#a1a1aa',
                  background: 'rgba(16, 16, 19, 0.85)',
                  border: '1px solid rgba(255, 255, 255, 0.08)',
                  pointerEvents: 'none',
                  zIndex: 8,
                }}
              >
                {formatClock(hoverSec)}
              </div>
            )}
          </>
        )}

        {/* Crisp vertical white 1.5px playhead needle with live timecap (sits behind pivot circle badges) */}
        {hasMatch && (
          <>
            <div
              aria-hidden="true"
              style={{
                position: 'absolute',
                left: playheadPx,
                top: 15,
                bottom: 0,
                width: 1.5,
                transform: 'translateX(-50%)',
                background: '#fafafa',
                boxShadow: '0 0 8px rgba(255, 255, 255, 0.28)',
                pointerEvents: 'none',
                zIndex: 5,
              }}
            />
            <div
              aria-hidden="true"
              className="mono"
              style={{
                position: 'absolute',
                left: clampedTimecapPx,
                top: 1,
                transform: 'translateX(-50%)',
                height: 14,
                padding: '0 5px',
                lineHeight: '14px',
                borderRadius: 3.5,
                fontSize: 9.5,
                fontWeight: 600,
                background: isDragging ? '#fafafa' : 'rgba(22, 22, 26, 0.94)',
                color: isDragging ? '#09090b' : '#fafafa',
                border: isDragging
                  ? '1px solid #fafafa'
                  : '1px solid rgba(255, 255, 255, 0.22)',
                boxShadow: '0 2px 8px rgba(0, 0, 0, 0.5)',
                pointerEvents: 'none',
                zIndex: 13,
              }}
            >
              {formatClock(currentSec)}
            </div>
          </>
        )}

        {/* Quiet empty hint when no match is loaded */}
        {!hasMatch && (
          <div
            style={{
              position: 'absolute',
              inset: 0,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              fontSize: 11.5,
              color: '#52525b',
              pointerEvents: 'none',
            }}
          >
            选择对局以加载时间轴
          </div>
        )}
      </div>
    </footer>
  );
}
