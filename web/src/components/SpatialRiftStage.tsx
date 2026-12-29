import {
  type MouseEvent as ReactMouseEvent,
  type ReactElement,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  ChevronDown,
  ChevronRight,
  CornerDownLeft,
  Eye,
  EyeOff,
  Layers,
  Loader2,
  PanelLeftOpen,
  Sparkles,
  Swords,
  X,
} from 'lucide-react';
import type {
  EngineStatus,
  FrameAnalysisResponse,
  MatchDetail,
  MatchEvent,
  ParticipantInfo,
  ParticipantSample,
  PivotPoint,
  TacticalVector,
} from '../types/contracts';
import { isStaticDemo, resolveAssetUrl } from '../state/staticDemoAdapter';
import {
  computePureBlindVision,
  formatClock,
  interpolateSample,
  sampleTrail,
} from '../utils/interp';
import {
  BARON_PIT,
  DRAGON_PIT,
  RIFT_MAX,
  buildRiftTerrainCanvas,
} from './riftTerrain';

export interface CustomVectorsState {
  vectors: TacticalVector[];
  captionCn?: string;
}

export interface DirectorToastState {
  messageCn: string;
  mode?: string;
}

export interface SpatialRiftStageProps {
  status: EngineStatus | null;
  detail: MatchDetail | null;
  currentSec: number;
  selectedPivot: PivotPoint | null;
  customVectors: CustomVectorsState | null;
  focusParticipantId: number | null;
  onFocusParticipant: (participantId: number | null) => void;
  onSeekDirector: (overrideSec?: number, overrideSpeed?: number) => void;
  directorToast: DirectorToastState | null;
  onClearVectors: () => void;
  onToggleRail: () => void;
  railOpen: boolean;
  terrainMode?: 'terrain' | 'wireframe';
  onToggleTerrainMode?: () => void;
  frameAnalysis?: FrameAnalysisResponse | null;
  frameAnalyzing?: boolean;
  frameError?: string | null;
  onInspectFrame?: () => void;
  onClearFrameAnalysis?: () => void;
  fogOfWar?: boolean;
  onToggleFogOfWar?: () => void;
  matchupPartnerId?: number | null;
  onSelectMatchupPartner?: (id: number | null) => void;
}

interface WorldPoint {
  x: number;
  y: number;
}

interface TurretSpec {
  id: string;
  side: 'blue' | 'red';
  lane: 'top' | 'mid' | 'bot' | 'nexus';
  tier: number; // 1=outer, 2=inner, 3=inhib, 4=nexus
  x: number;
  y: number;
}

interface BoardMetrics {
  width: number;
  height: number;
  boardSize: number;
  originX: number;
  originY: number;
}

interface RenderedHeroPos {
  participant: ParticipantInfo;
  sample: ParticipantSample;
  trueSx: number;
  trueSy: number;
  sx: number;
  sy: number;
  radius: number;
}

interface ScreenRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

function rectsOverlapArea(a: ScreenRect, b: ScreenRect): number {
  const ox = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  if (ox <= 0) return 0;
  const oy = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
  if (oy <= 0) return 0;
  return ox * oy;
}

function separateStackedHeroes(
  list: RenderedHeroPos[],
  m: BoardMetrics,
): void {
  const n = list.length;
  if (n < 2) return;
  const iterations = 14;
  const minMargin = 4;
  const maxDrift = (list[0]?.radius ?? 14) * 2.25;
  const pad = 12;

  for (let iter = 0; iter < iterations; iter += 1) {
    let moved = false;
    for (let i = 0; i < n; i += 1) {
      for (let j = i + 1; j < n; j += 1) {
        const a = list[i];
        const b = list[j];
        if (!a || !b) continue;
        // Skip strongly separating dead corpses from far-away live units, keep mild spacing if nearly identical.
        const minDist =
          a.sample.alive || b.sample.alive
            ? (a.radius + b.radius) * 1.12 + minMargin
            : (a.radius + b.radius) * 0.9;
        let dx = b.sx - a.sx;
        let dy = b.sy - a.sy;
        let dist = Math.hypot(dx, dy);
        if (dist >= minDist) continue;

        if (dist < 0.01) {
          // Deterministic golden-angle fan-out when two coordinates are identical.
          const angle = ((a.participant.participantId * 7 + b.participant.participantId * 13) % 360) * (Math.PI / 180);
          dx = Math.cos(angle);
          dy = Math.sin(angle);
          dist = 1;
        }
        const push = (minDist - dist) * 0.52;
        const ux = dx / dist;
        const uy = dy / dist;
        a.sx -= ux * push;
        a.sy -= uy * push;
        b.sx += ux * push;
        b.sy += uy * push;
        moved = true;
      }
    }
    // Soft anchor pull + drift clamp + board bounds clamp
    for (const h of list) {
      h.sx += (h.trueSx - h.sx) * 0.08;
      h.sy += (h.trueSy - h.sy) * 0.08;
      const ddx = h.sx - h.trueSx;
      const ddy = h.sy - h.trueSy;
      const drift = Math.hypot(ddx, ddy);
      if (drift > maxDrift) {
        h.sx = h.trueSx + (ddx / drift) * maxDrift;
        h.sy = h.trueSy + (ddy / drift) * maxDrift;
      }
      h.sx = clamp(h.sx, m.originX + h.radius + pad, m.originX + m.boardSize - h.radius - pad);
      h.sy = clamp(h.sy, m.originY + h.radius + pad, m.originY + m.boardSize - h.radius - pad);
    }
    if (!moved) break;
  }
}

// Canonical Summoner's Rift turret coordinates (outer -> inner -> inhib -> nexus fall priority).
const CANONICAL_TURRETS: ReadonlyArray<TurretSpec> = [
  // Blue turrets (11)
  { id: 'b-bot-1', side: 'blue', lane: 'bot', tier: 1, x: 10504, y: 1029 },
  { id: 'b-top-1', side: 'blue', lane: 'top', tier: 1, x: 981, y: 10441 },
  { id: 'b-mid-1', side: 'blue', lane: 'mid', tier: 1, x: 5846, y: 6396 },
  { id: 'b-top-2', side: 'blue', lane: 'top', tier: 2, x: 1512, y: 6699 },
  { id: 'b-mid-2', side: 'blue', lane: 'mid', tier: 2, x: 5048, y: 4812 },
  { id: 'b-bot-2', side: 'blue', lane: 'bot', tier: 2, x: 6919, y: 1483 },
  { id: 'b-top-3', side: 'blue', lane: 'top', tier: 3, x: 1169, y: 4287 },
  { id: 'b-mid-3', side: 'blue', lane: 'mid', tier: 3, x: 3651, y: 3696 },
  { id: 'b-bot-3', side: 'blue', lane: 'bot', tier: 3, x: 4281, y: 1253 },
  { id: 'b-nex-1', side: 'blue', lane: 'nexus', tier: 4, x: 1748, y: 2270 },
  { id: 'b-nex-2', side: 'blue', lane: 'nexus', tier: 4, x: 2177, y: 1807 },
  // Red turrets (11)
  { id: 'r-bot-1', side: 'red', lane: 'bot', tier: 1, x: 13866, y: 4505 },
  { id: 'r-top-1', side: 'red', lane: 'top', tier: 1, x: 4318, y: 13875 },
  { id: 'r-mid-1', side: 'red', lane: 'mid', tier: 1, x: 8955, y: 8510 },
  { id: 'r-top-2', side: 'red', lane: 'top', tier: 2, x: 7943, y: 13411 },
  { id: 'r-mid-2', side: 'red', lane: 'mid', tier: 2, x: 9767, y: 10113 },
  { id: 'r-bot-2', side: 'red', lane: 'bot', tier: 2, x: 13327, y: 8226 },
  { id: 'r-top-3', side: 'red', lane: 'top', tier: 3, x: 10481, y: 13650 },
  { id: 'r-mid-3', side: 'red', lane: 'mid', tier: 3, x: 11134, y: 11207 },
  { id: 'r-bot-3', side: 'red', lane: 'bot', tier: 3, x: 13624, y: 10572 },
  { id: 'r-nex-1', side: 'red', lane: 'nexus', tier: 4, x: 13052, y: 12612 },
  { id: 'r-nex-2', side: 'red', lane: 'nexus', tier: 4, x: 12611, y: 13084 },
];

const UI_FONT =
  '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
const MONO_FONT =
  'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Monaco, Consolas, monospace';

// Module-level image caches so champion portraits & map texture survive match switches cleanly.
const portraitCache = new Map<string, HTMLImageElement>();
const portraitFailed = new Set<string>();
let riftMapImg: HTMLImageElement | null = null;
let riftMapFailed = false;

function loadRiftMapTexture(onLoad: () => void): HTMLImageElement | null {
  if (riftMapFailed) return null;
  if (riftMapImg) {
    return riftMapImg.complete && riftMapImg.naturalWidth > 0 ? riftMapImg : null;
  }
  const url = resolveAssetUrl('/api/assets/map/rift.png');
  if (!url || (isStaticDemo && url.startsWith('/api/'))) {
    riftMapFailed = true;
    return null;
  }
  const img = new Image();
  img.onload = () => {
    onLoad();
  };
  img.onerror = () => {
    riftMapFailed = true;
  };
  img.src = url;
  riftMapImg = img;
  return null;
}

function getChampionPortrait(
  key: string,
  onLoad: () => void,
): HTMLImageElement | null {
  if (!key || portraitFailed.has(key)) return null;
  const cached = portraitCache.get(key);
  if (cached) {
    return cached.complete && cached.naturalWidth > 0 ? cached : null;
  }
  const img = new Image();
  img.onload = () => {
    onLoad();
  };
  img.onerror = () => {
    portraitFailed.add(key);
  };
  img.src = resolveAssetUrl(
    `/api/assets/champion/${encodeURIComponent(key)}.png`,
  );
  portraitCache.set(key, img);
  return null;
}

function clamp(v: number, min: number, max: number): number {
  if (v < min) return min;
  if (v > max) return max;
  return v;
}

function truncateRunes(text: string, maxRunes: number): string {
  const chars = Array.from(text.trim());
  if (chars.length <= maxRunes) return chars.join('');
  return `${chars.slice(0, maxRunes - 1).join('')}…`;
}

function formatGoldDelta(diff: number): string {
  const absK = Math.abs(diff) / 1000;
  if (absK < 0.05) return '0.0k';
  const sign = diff > 0 ? '+' : '-';
  return `${sign}${absK.toFixed(1)}k`;
}

function formatShortGold(gold: number): string {
  if (gold >= 1000) return `${(gold / 1000).toFixed(1)}k`;
  return `${Math.round(gold)}`;
}

function toScreenX(worldX: number, m: BoardMetrics): number {
  return m.originX + (clamp(worldX, 0, RIFT_MAX) / RIFT_MAX) * m.boardSize;
}

function toScreenY(worldY: number, m: BoardMetrics): number {
  return m.originY + (1 - clamp(worldY, 0, RIFT_MAX) / RIFT_MAX) * m.boardSize;
}

function traceRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
): void {
  const rad = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + rad, y);
  ctx.lineTo(x + w - rad, y);
  ctx.quadraticCurveTo(x + w, y, x + w, y + rad);
  ctx.lineTo(x + w, y + h - rad);
  ctx.quadraticCurveTo(x + w, y + h, x + w - rad, y + h);
  ctx.lineTo(x + rad, y + h);
  ctx.quadraticCurveTo(x, y + h, x, y + h - rad);
  ctx.lineTo(x, y + rad);
  ctx.quadraticCurveTo(x, y, x + rad, y);
  ctx.closePath();
}

function computeBoardMetrics(width: number, height: number): BoardMetrics {
  const padTop = 44;
  const padBottom = 42;
  const padX = 28;
  const availW = Math.max(120, width - padX * 2);
  const availH = Math.max(120, height - padTop - padBottom);
  const boardSize = Math.floor(Math.min(availW, availH));
  const originX = Math.round((width - boardSize) / 2);
  const originY = Math.round(padTop + (availH - boardSize) / 2);
  return { width, height, boardSize, originX, originY };
}

function getStandingTurrets(
  events: MatchEvent[],
  currentSec: number,
  blueStandingCount: number,
  redStandingCount: number,
): { standing: Set<string>; recentlyDestroyed: Array<{ spec: TurretSpec; ageSec: number }> } {
  const deadIds = new Set<string>();
  const recentlyDestroyed: Array<{ spec: TurretSpec; ageSec: number }> = [];

  for (const ev of events) {
    if (ev.timestampSec > currentSec) continue;
    const upper = ev.type.toUpperCase();
    if (!upper.includes('TOWER') && !upper.includes('TURRET')) continue;
    if (ev.x === 0 && ev.y === 0) continue;

    // Destroyed turret belongs to the side opposite ev.side (if ev.side is killer), or nearest overall.
    let best: TurretSpec | null = null;
    let bestDist = Infinity;
    for (const t of CANONICAL_TURRETS) {
      if (deadIds.has(t.id)) continue;
      const d = Math.hypot(t.x - ev.x, t.y - ev.y);
      if (d < bestDist) {
        bestDist = d;
        best = t;
      }
    }
    if (best && bestDist < 1900) {
      deadIds.add(best.id);
      const ageSec = currentSec - ev.timestampSec;
      if (ageSec >= 0 && ageSec <= 4) {
        recentlyDestroyed.push({ spec: best, ageSec });
      }
    }
  }

  const syncSide = (side: 'blue' | 'red', targetStanding: number): void => {
    const sideSpecs = CANONICAL_TURRETS.filter((t) => t.side === side);
    const clampedTarget = clamp(Math.round(targetStanding), 0, sideSpecs.length);
    const targetDead = sideSpecs.length - clampedTarget;
    let curDead = sideSpecs.filter((t) => deadIds.has(t.id)).length;
    if (curDead < targetDead) {
      for (const t of sideSpecs) {
        if (curDead >= targetDead) break;
        if (!deadIds.has(t.id)) {
          deadIds.add(t.id);
          curDead += 1;
        }
      }
    }
  };

  syncSide('blue', blueStandingCount);
  syncSide('red', redStandingCount);

  const standing = new Set<string>();
  for (const t of CANONICAL_TURRETS) {
    if (!deadIds.has(t.id)) standing.add(t.id);
  }
  return { standing, recentlyDestroyed };
}

/**
 * Samples a smooth window [tSec - halfWindow, tSec + halfWindow] of world positions
 * directly from detail.samples without distorting across death-to-fountain snaps.
 */
function sampleHeroWindowTrail(
  detail: MatchDetail,
  participantId: number,
  tSec: number,
  halfWindowSec = 15,
): { past: WorldPoint[]; future: WorldPoint[] } {
  const past: WorldPoint[] = [];
  const future: WorldPoint[] = [];
  const samples = detail.samples;
  if (samples.length === 0) return { past, future };

  // Reuse interp.ts sampleTrail for past -15s segment, breaking across death/respawn or recall jumps.
  const rawPast = sampleTrail(detail, participantId, tSec, halfWindowSec);
  for (let i = 0; i < rawPast.length; i += 1) {
    const cur = rawPast[i];
    const prev = i > 0 ? rawPast[i - 1] : null;
    if (prev) {
      const dist = Math.hypot(cur.x - prev.x, cur.y - prev.y);
      if (prev.alive !== cur.alive || dist > 4800) {
        past.length = 0;
      }
    }
    if (cur.alive || i === rawPast.length - 1) {
      past.push({ x: cur.x, y: cur.y });
    }
  }

  const maxT = Math.min(detail.summary.durationSec, tSec + halfWindowSec);
  const step = 2.5;
  let prevSample =
    interpolateSample(detail, tSec).participants.find(
      (p) => p.participantId === participantId,
    ) ?? null;

  for (let ts = tSec + step; ts <= maxT; ts += step) {
    const cur = interpolateSample(detail, ts).participants.find(
      (p) => p.participantId === participantId,
    );
    if (!cur) continue;
    if (prevSample) {
      const dist = Math.hypot(cur.x - prevSample.x, cur.y - prevSample.y);
      if (prevSample.alive && !cur.alive) {
        future.push({ x: cur.x, y: cur.y });
        break;
      }
      if (!prevSample.alive && cur.alive) {
        break;
      }
      if (dist > 4800) {
        break;
      }
    }
    future.push({ x: cur.x, y: cur.y });
    prevSample = cur;
  }
  return { past, future };
}

function drawArrowhead(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  angle: number,
  size: number,
  color: string,
  halo = true,
): void {
  ctx.save();
  ctx.translate(x, y);
  ctx.rotate(angle);
  ctx.beginPath();
  ctx.moveTo(0, 0);
  ctx.lineTo(-size, -size * 0.56);
  ctx.lineTo(-size * 0.72, 0);
  ctx.lineTo(-size, size * 0.56);
  ctx.closePath();
  if (halo) {
    ctx.shadowColor = 'transparent';
    ctx.shadowBlur = 0;
    ctx.strokeStyle = 'rgba(9, 9, 11, 0.88)';
    ctx.lineWidth = 3;
    ctx.lineJoin = 'round';
    ctx.stroke();
  }
  ctx.fillStyle = color;
  ctx.fill();
  ctx.restore();
}

function vectorScreenCurve(
  vec: TacticalVector,
  vectorCount: number,
  m: BoardMetrics,
): { x1: number; y1: number; cx: number; cy: number; x2: number; y2: number; nx: number; ny: number; bowFactor: number } | null {
  const isOptimal = vec.kind === 'optimal';
  const x1 = toScreenX(vec.fromX, m);
  const y1 = toScreenY(vec.fromY, m);
  const x2 = toScreenX(vec.toX, m);
  const y2 = toScreenY(vec.toY, m);
  const dx = x2 - x1;
  const dy = y2 - y1;
  const dist = Math.hypot(dx, dy);
  if (dist < 4) return null;
  const nx = -dy / dist;
  const ny = dx / dist;
  const bowFactor =
    vectorCount > 1
      ? (isOptimal ? -1 : 1) * Math.min(26, dist * 0.14)
      : 0;
  const cx = (x1 + x2) / 2 + nx * bowFactor;
  const cy = (y1 + y2) / 2 + ny * bowFactor;
  return { x1, y1, cx, cy, x2, y2, nx, ny, bowFactor };
}

function computePitLabelAlpha(
  lx: number,
  ly: number,
  heroes: RenderedHeroPos[],
  vectors: TacticalVector[],
  m: BoardMetrics,
): number {
  let minDist = Infinity;
  for (const h of heroes) {
    const d = Math.hypot(h.sx - lx, h.sy - ly);
    if (d < minDist) minDist = d;
  }
  for (const vec of vectors) {
    const c = vectorScreenCurve(vec, vectors.length, m);
    if (!c) continue;
    for (let i = 0; i <= 16; i += 1) {
      const t = i / 16;
      const omt = 1 - t;
      const px = omt * omt * c.x1 + 2 * omt * t * c.cx + t * t * c.x2;
      const py = omt * omt * c.y1 + 2 * omt * t * c.cy + t * t * c.y2;
      const d = Math.hypot(px - lx, py - ly);
      if (d < minDist) minDist = d;
    }
  }
  if (minDist <= 42) return 0;
  if (minDist >= 58) return 0.52;
  return ((minDist - 42) / 16) * 0.52;
}

function drawTelestrationVectors(
  ctx: CanvasRenderingContext2D,
  vectors: TacticalVector[],
  m: BoardMetrics,
  dashOffset: number,
  heroes: RenderedHeroPos[],
): void {
  if (vectors.length === 0) return;

  interface PreparedVector {
    isOptimal: boolean;
    strokeColor: string;
    x1: number;
    y1: number;
    cx: number;
    cy: number;
    x2: number;
    y2: number;
    mx: number;
    my: number;
    nx: number;
    ny: number;
    label: string;
  }

  const prepared: PreparedVector[] = [];

  // Pass 1: Render ALL vector lines (with dark 3px under-stroke halo for portrait contrast),
  // origin anchors, and crisp arrowheads strictly ON TOP of champion portraits.
  vectors.forEach((vec) => {
    const isOptimal = vec.kind === 'optimal';
    const strokeColor = isOptimal ? '#10B981' : '#EF4444';
    const glowColor = isOptimal
      ? 'rgba(16, 185, 129, 0.48)'
      : 'rgba(239, 68, 68, 0.48)';

    const curve = vectorScreenCurve(vec, vectors.length, m);
    if (!curve) return;
    const { x1, y1, cx, cy, x2, y2, nx, ny, bowFactor } = curve;
    const endAngle = Math.atan2(y2 - cy, x2 - cx);
    const coreWidth = isOptimal ? 2 : 2.15;

    ctx.save();
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';

    const tracePath = (): void => {
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      if (Math.abs(bowFactor) > 0.5) {
        ctx.quadraticCurveTo(cx, cy, x2, y2);
      } else {
        ctx.lineTo(x2, y2);
      }
    };

    // Subtle dark under-stroke halo (+3px wider) so shafts stay 100% legible over portraits.
    ctx.shadowColor = 'transparent';
    ctx.shadowBlur = 0;
    ctx.strokeStyle = 'rgba(9, 9, 11, 0.88)';
    ctx.lineWidth = coreWidth + 3;
    if (isOptimal) {
      ctx.setLineDash([6, 5]);
      ctx.lineDashOffset = -dashOffset;
    }
    tracePath();
    ctx.stroke();

    // Main glowing tactical stroke
    ctx.shadowColor = glowColor;
    ctx.shadowBlur = 8;
    ctx.strokeStyle = strokeColor;
    ctx.lineWidth = coreWidth;
    tracePath();
    ctx.stroke();
    ctx.setLineDash([]);

    // Origin anchor with dark halo ring
    ctx.shadowBlur = 0;
    ctx.beginPath();
    ctx.arc(x1, y1, 5.2, 0, Math.PI * 2);
    ctx.fillStyle = 'rgba(9, 9, 11, 0.88)';
    ctx.fill();

    ctx.shadowColor = glowColor;
    ctx.shadowBlur = 6;
    ctx.beginPath();
    ctx.arc(x1, y1, 3.6, 0, Math.PI * 2);
    ctx.fillStyle = isOptimal ? '#0B0B0F' : strokeColor;
    ctx.fill();
    if (isOptimal) {
      ctx.strokeStyle = strokeColor;
      ctx.lineWidth = 1.6;
      ctx.stroke();
    }

    drawArrowhead(ctx, x2, y2, endAngle, 10, strokeColor, true);
    ctx.restore();

    const label = vec.labelCn ? truncateRunes(vec.labelCn, 10) : '';
    const mx = 0.25 * x1 + 0.5 * cx + 0.25 * x2;
    const my = 0.25 * y1 + 0.5 * cy + 0.25 * y2;
    prepared.push({
      isOptimal,
      strokeColor,
      x1,
      y1,
      cx,
      cy,
      x2,
      y2,
      mx,
      my,
      nx,
      ny,
      label,
    });
  });

  // Pass 2: Collision-avoidant screen-space placement for vector label pills.
  const heroObstacles: ScreenRect[] = heroes.map((h) => {
    const pad = h.radius + 7;
    return { x: h.sx - pad, y: h.sy - pad, w: pad * 2, h: pad * 2 };
  });
  const tipObstacles: ScreenRect[] = [];
  for (const pv of prepared) {
    tipObstacles.push({ x: pv.x2 - 12, y: pv.y2 - 12, w: 24, h: 24 });
    tipObstacles.push({ x: pv.x1 - 7, y: pv.y1 - 7, w: 14, h: 14 });
  }
  const placedLabels: ScreenRect[] = [];

  const boardMinX = m.originX + 8;
  const boardMinY = m.originY + 8;
  const boardMaxX = m.originX + m.boardSize - 8;
  const boardMaxY = m.originY + m.boardSize - 8;

  ctx.save();
  ctx.font = `500 10.5px ${UI_FONT}`;

  for (const pv of prepared) {
    if (!pv.label) continue;
    const textW = ctx.measureText(pv.label).width;
    const pillW = textW + 14;
    const pillH = 20;
    const prefSide = pv.isOptimal ? -1 : 1;

    // Sample candidate points along the curve and radiating outward perpendicularly & cardinally.
    const candidates: Array<{ x: number; y: number; distBias: number }> = [];
    const ts: ReadonlyArray<number> = [0.5, 0.36, 0.64];
    const offsets: ReadonlyArray<number> = [22, 36, 52, 70, 90];
    for (const t of ts) {
      const omt = 1 - t;
      const ax = omt * omt * pv.x1 + 2 * omt * t * pv.cx + t * t * pv.x2;
      const ay = omt * omt * pv.y1 + 2 * omt * t * pv.cy + t * t * pv.y2;
      for (const off of offsets) {
        for (const side of [prefSide, -prefSide]) {
          candidates.push({
            x: ax + pv.nx * side * off,
            y: ay + pv.ny * side * off,
            distBias: Math.abs(t - 0.5) * 40 + (side === prefSide ? 0 : 12),
          });
        }
      }
    }
    // Cardinal escape ring around vector midpoint for tightly packed objective fights.
    for (const rad of [58, 82, 108]) {
      for (let k = 0; k < 8; k += 1) {
        const ang = (k * Math.PI) / 4;
        candidates.push({
          x: pv.mx + Math.cos(ang) * rad,
          y: pv.my + Math.sin(ang) * rad,
          distBias: 18,
        });
      }
    }

    let bestX = clamp(pv.mx, boardMinX + pillW / 2, boardMaxX - pillW / 2);
    let bestY = clamp(pv.my - 26, boardMinY + pillH / 2, boardMaxY - pillH / 2);
    let bestScore = Infinity;

    for (const cand of candidates) {
      const cx = clamp(cand.x, boardMinX + pillW / 2, boardMaxX - pillW / 2);
      const cy = clamp(cand.y, boardMinY + pillH / 2, boardMaxY - pillH / 2);
      const rect: ScreenRect = {
        x: cx - pillW / 2,
        y: cy - pillH / 2,
        w: pillW,
        h: pillH,
      };
      const paddedRect: ScreenRect = {
        x: rect.x - 5,
        y: rect.y - 4,
        w: rect.w + 10,
        h: rect.h + 8,
      };

      let score = Math.hypot(cx - pv.mx, cy - pv.my) + cand.distBias;
      for (const pl of placedLabels) {
        score += rectsOverlapArea(paddedRect, pl) * 140;
      }
      for (const hr of heroObstacles) {
        score += rectsOverlapArea(rect, hr) * 28;
      }
      for (const tip of tipObstacles) {
        score += rectsOverlapArea(rect, tip) * 35;
      }
      // Subtle preference to avoid crossing clamp edges unnecessarily.
      score += Math.hypot(cx - cand.x, cy - cand.y) * 1.6;

      if (score < bestScore) {
        bestScore = score;
        bestX = cx;
        bestY = cy;
      }
    }

    const finalRect: ScreenRect = {
      x: bestX - pillW / 2,
      y: bestY - pillH / 2,
      w: pillW,
      h: pillH,
    };
    placedLabels.push(finalRect);

    // Subtle leader hairline when de-overlapping shifted the pill clear of the curve.
    const distFromMid = Math.hypot(bestX - pv.mx, bestY - pv.my);
    if (distFromMid > 24) {
      const edgeX = clamp(pv.mx, finalRect.x + 4, finalRect.x + finalRect.w - 4);
      const edgeY = clamp(pv.my, finalRect.y + 4, finalRect.y + finalRect.h - 4);
      ctx.save();
      ctx.strokeStyle = pv.isOptimal
        ? 'rgba(16, 185, 129, 0.42)'
        : 'rgba(239, 68, 68, 0.42)';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(edgeX, edgeY);
      ctx.lineTo(pv.mx, pv.my);
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(pv.mx, pv.my, 2, 0, Math.PI * 2);
      ctx.fillStyle = pv.strokeColor;
      ctx.fill();
      ctx.restore();
    }

    traceRoundedRect(ctx, finalRect.x, finalRect.y, pillW, pillH, 5);
    ctx.fillStyle = 'rgba(13, 13, 17, 0.92)';
    ctx.fill();
    ctx.strokeStyle = pv.isOptimal
      ? 'rgba(16, 185, 129, 0.54)'
      : 'rgba(239, 68, 68, 0.54)';
    ctx.lineWidth = 1;
    ctx.stroke();

    ctx.fillStyle = '#FAFAFA';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(pv.label, bestX, bestY + 0.5);
  }
  ctx.restore();
}

function drawCameraBracket(
  ctx: CanvasRenderingContext2D,
  pivot: PivotPoint,
  m: BoardMetrics,
): void {
  const cx = toScreenX(pivot.cameraX, m);
  const cy = toScreenY(pivot.cameraY, m);
  const halfW = m.boardSize * 0.088;
  const halfH = m.boardSize * 0.062;
  const arm = Math.max(7, m.boardSize * 0.017);

  ctx.save();
  ctx.strokeStyle = 'rgba(250, 250, 250, 0.24)';
  ctx.lineWidth = 1.1;

  // 4 viewfinder corners
  const corners: ReadonlyArray<[number, number, number, number]> = [
    [cx - halfW, cy - halfH, 1, 1],
    [cx + halfW, cy - halfH, -1, 1],
    [cx - halfW, cy + halfH, 1, -1],
    [cx + halfW, cy + halfH, -1, -1],
  ];
  for (const [x, y, sx, sy] of corners) {
    ctx.beginPath();
    ctx.moveTo(x, y + arm * sy);
    ctx.lineTo(x, y);
    ctx.lineTo(x + arm * sx, y);
    ctx.stroke();
  }
  ctx.restore();
}

export function SpatialRiftStage({
  status,
  detail,
  currentSec,
  selectedPivot,
  customVectors,
  focusParticipantId,
  onFocusParticipant,
  onSeekDirector,
  directorToast,
  onClearVectors,
  onToggleRail,
  railOpen,
  terrainMode = 'terrain',
  onToggleTerrainMode,
  frameAnalysis = null,
  frameAnalyzing = false,
  frameError = null,
  onInspectFrame,
  onClearFrameAnalysis,
  fogOfWar = false,
  onToggleFogOfWar,
  matchupPartnerId = null,
  onSelectMatchupPartner,
}: SpatialRiftStageProps): ReactElement {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const fogCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const staticLayerRef = useRef<{
    boardSize: number;
    dpr: number;
    mode: 'terrain' | 'wireframe';
    mapReady: boolean;
    canvas: HTMLCanvasElement;
  } | null>(null);
  const heroPositionsRef = useRef<RenderedHeroPos[]>([]);
  const metricsRef = useRef<BoardMetrics>({
    width: 600,
    height: 600,
    boardSize: 500,
    originX: 50,
    originY: 50,
  });

  const [size, setSize] = useState<{ width: number; height: number }>({
    width: 0,
    height: 0,
  });
  const [hoveredParticipantId, setHoveredParticipantId] = useState<number | null>(
    null,
  );
  const [imageTick, setImageTick] = useState<number>(0);
  const [mapTick, setMapTick] = useState<number>(0);
  const [dashOffset, setDashOffset] = useState<number>(0);
  const [directorHover, setDirectorHover] = useState<boolean>(false);
  const [frameHover, setFrameHover] = useState<boolean>(false);
  const [terrainHover, setTerrainHover] = useState<boolean>(false);
  const [fogHover, setFogHover] = useState<boolean>(false);
  const [clearHover, setClearHover] = useState<boolean>(false);
  const [reasoningOpen, setReasoningOpen] = useState<boolean>(false);
  const [matchupCollapsed, setMatchupCollapsed] = useState<boolean>(false);

  const triggerImageRedraw = useCallback((): void => {
    setImageTick((n) => n + 1);
  }, []);

  const triggerMapRedraw = useCallback((): void => {
    setMapTick((n) => n + 1);
  }, []);

  // Reset reasoning accordion collapsed state when a fresh AI frame analysis arrives
  useEffect(() => {
    setReasoningOpen(false);
  }, [frameAnalysis?.timestampSec, frameAnalysis?.headlineCn]);

  // Warm official dark-luminance map texture lazily in terrain mode
  useEffect(() => {
    if (terrainMode !== 'terrain') return;
    loadRiftMapTexture(triggerMapRedraw);
  }, [terrainMode, triggerMapRedraw]);

  // Eagerly preload all 10 participant portraits as soon as a match loads so
  // match switches never flash Chinese initials on the canvas.
  useEffect(() => {
    if (!detail) return;
    for (const p of detail.participants) {
      getChampionPortrait(p.championKey, triggerImageRedraw);
    }
  }, [detail, triggerImageRedraw]);

  // Active telestration vectors: ⌘K customVectors > F frameAnalysis > 1/2/3 selectedPivot
  const activeVectors = useMemo<TacticalVector[]>(() => {
    if (customVectors && customVectors.vectors.length > 0) {
      return customVectors.vectors;
    }
    if (frameAnalysis && frameAnalysis.vectors.length > 0) {
      return frameAnalysis.vectors;
    }
    return selectedPivot?.vectors ?? [];
  }, [customVectors, frameAnalysis, selectedPivot]);

  // Ambient single-line headline strictly <= 28 chars
  const ambientHeadline = useMemo<{
    text: string;
    dotColor: string;
  } | null>(() => {
    if (customVectors?.captionCn && customVectors.captionCn.trim().length > 0) {
      return {
        text: truncateRunes(customVectors.captionCn, 28),
        dotColor: '#F59E0B',
      };
    }
    if (frameAnalysis?.headlineCn && frameAnalysis.headlineCn.trim().length > 0) {
      return {
        text: truncateRunes(frameAnalysis.headlineCn, 28),
        dotColor: '#10B981',
      };
    }
    if (selectedPivot?.headlineCn && selectedPivot.headlineCn.trim().length > 0) {
      return {
        text: truncateRunes(selectedPivot.headlineCn, 28),
        dotColor: selectedPivot.deltaWp >= 0 ? '#10B981' : '#EF4444',
      };
    }
    return null;
  }, [customVectors, frameAnalysis, selectedPivot]);

  // Check if any pulsing event needs continuous rAF motion
  const hasOptimalAnimatedVector = useMemo(
    () => activeVectors.some((v) => v.kind === 'optimal'),
    [activeVectors],
  );

  // ResizeObserver keeps Retina canvas matched to stage dimensions
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const ro = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (!entry) return;
      const w = Math.floor(entry.contentRect.width);
      const h = Math.floor(entry.contentRect.height);
      if (w > 0 && h > 0) {
        setSize((prev) =>
          prev.width === w && prev.height === h ? prev : { width: w, height: h },
        );
      }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Animate dashed counterfactual optimal vector smoothly while active (zero idle CPU otherwise)
  useEffect(() => {
    if (!hasOptimalAnimatedVector) return;
    let rafId = 0;
    let last = performance.now();
    const tick = (now: number): void => {
      const dt = (now - last) / 1000;
      last = now;
      setDashOffset((prev) => (prev + dt * 26) % 22);
      rafId = window.requestAnimationFrame(tick);
    };
    rafId = window.requestAnimationFrame(tick);
    return () => window.cancelAnimationFrame(rafId);
  }, [hasOptimalAnimatedVector]);

  // Current interpolated state for top HUD & canvas
  const interpolated = useMemo(
    () => (detail ? interpolateSample(detail, currentSec) : null),
    [detail, currentSec],
  );

  const focalParticipant = useMemo<ParticipantInfo | null>(() => {
    if (!detail) return null;
    return (
      detail.participants.find((p) => p.isFocal) ??
      detail.participants.find(
        (p) => p.participantId === detail.summary.focalParticipantId,
      ) ??
      detail.participants[0] ??
      null
    );
  }, [detail]);

  const matchupOpponent = useMemo<ParticipantInfo | null>(() => {
    if (!detail || !focalParticipant) return null;
    if (matchupPartnerId !== null && matchupPartnerId !== focalParticipant.participantId) {
      const explicit = detail.participants.find((p) => p.participantId === matchupPartnerId);
      if (explicit) return explicit;
    }
    if (
      focusParticipantId !== null &&
      focusParticipantId !== focalParticipant.participantId
    ) {
      const focused = detail.participants.find((p) => p.participantId === focusParticipantId);
      if (focused) return focused;
    }
    const sameRoleEnemy = detail.participants.find(
      (p) =>
        p.side !== focalParticipant.side &&
        Boolean(focalParticipant.role) &&
        p.role.toLowerCase() === focalParticipant.role.toLowerCase(),
    );
    return (
      sameRoleEnemy ??
      detail.participants.find((p) => p.side !== focalParticipant.side) ??
      null
    );
  }, [detail, focalParticipant, matchupPartnerId, focusParticipantId]);

  const matchupChartData = useMemo(() => {
    if (!detail || !focalParticipant || !matchupOpponent || !interpolated) {
      return null;
    }
    const heroNow = interpolated.participants.find(
      (p) => p.participantId === focalParticipant.participantId,
    );
    const oppNow = interpolated.participants.find(
      (p) => p.participantId === matchupOpponent.participantId,
    );
    if (!heroNow || !oppNow) return null;

    const samples = detail.samples ?? [];
    const dur = Math.max(1, detail.summary.durationSec || 1);
    const rawDiffs: Array<{ t: number; diff: number }> = [];
    let maxAbs = 500;
    for (let i = 0; i < samples.length; i += 1) {
      const s = samples[i];
      const hp = s.participants.find(
        (p) => p.participantId === focalParticipant.participantId,
      );
      const op = s.participants.find(
        (p) => p.participantId === matchupOpponent.participantId,
      );
      if (!hp || !op) continue;
      const d = hp.totalGold - op.totalGold;
      rawDiffs.push({ t: s.timestampSec, diff: d });
      const absD = Math.abs(d);
      if (absD > maxAbs) maxAbs = absD;
    }

    const svgW = 132;
    const svgH = 28;
    const midY = svgH / 2;
    const padY = 2.5;
    const usableH = svgH - padY * 2;
    const pts = rawDiffs.map((pt) => {
      const x = clamp(pt.t / dur, 0, 1) * svgW;
      const y = midY - (pt.diff / maxAbs) * (usableH / 2);
      return { x, y };
    });

    const linePath = pts
      .map((p, idx) => `${idx === 0 ? 'M' : 'L'}${p.x.toFixed(1)},${p.y.toFixed(1)}`)
      .join(' ');
    const areaPath =
      pts.length > 0
        ? `${linePath} L${pts[pts.length - 1].x.toFixed(1)},${midY} L${pts[0].x.toFixed(1)},${midY} Z`
        : '';
    const playheadX = clamp(currentSec / dur, 0, 1) * svgW;

    return {
      hero: focalParticipant,
      opp: matchupOpponent,
      goldDiff: Math.round(heroNow.totalGold - oppNow.totalGold),
      levelDiff: Math.round(heroNow.level - oppNow.level),
      csDiff: Math.round(heroNow.cs - oppNow.cs),
      linePath,
      areaPath,
      svgW,
      svgH,
      midY,
      playheadX,
    };
  }, [detail, focalParticipant, matchupOpponent, interpolated, currentSec]);

  const activeFocusId =
    focusParticipantId ?? focalParticipant?.participantId ?? null;
  const focusedInfo = useMemo<ParticipantInfo | null>(() => {
    if (!detail || activeFocusId === null) return null;
    return (
      detail.participants.find((p) => p.participantId === activeFocusId) ?? null
    );
  }, [detail, activeFocusId]);

  const goldDiff = useMemo<number>(() => {
    if (!interpolated || !detail) return 0;
    const raw = interpolated.blueGold - interpolated.redGold;
    return detail.summary.side === 'red' ? -raw : raw;
  }, [interpolated, detail]);

  const goldDeltaColor = useMemo<string>(() => {
    if (Math.abs(goldDiff) < 50) return '#71717A';
    return goldDiff > 0 ? '#10B981' : '#EF4444';
  }, [goldDiff]);

  // Primary High-DPI Canvas Render Pass
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || size.width === 0 || size.height === 0) return;

    const dpr = Math.min(window.devicePixelRatio || 1, 3);
    const targetW = Math.round(size.width * dpr);
    const targetH = Math.round(size.height * dpr);
    if (canvas.width !== targetW || canvas.height !== targetH) {
      canvas.width = targetW;
      canvas.height = targetH;
    }

    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, size.width, size.height);

    const m = computeBoardMetrics(size.width, size.height);
    metricsRef.current = m;

    // Build/reuse cached architectural Rift terrain layer
    const mapTex =
      terrainMode === 'terrain' ? loadRiftMapTexture(triggerMapRedraw) : null;
    const mapReady = mapTex !== null;
    if (
      !staticLayerRef.current ||
      staticLayerRef.current.boardSize !== m.boardSize ||
      staticLayerRef.current.dpr !== dpr ||
      staticLayerRef.current.mode !== terrainMode ||
      staticLayerRef.current.mapReady !== mapReady
    ) {
      staticLayerRef.current = {
        boardSize: m.boardSize,
        dpr,
        mode: terrainMode,
        mapReady,
        canvas: buildRiftTerrainCanvas(m.boardSize, dpr, {
          mode: terrainMode,
          mapImage: mapTex,
        }),
      };
    }

    // Subtle elevation halo beneath Rift slab
    ctx.save();
    ctx.shadowColor = 'rgba(0, 0, 0, 0.55)';
    ctx.shadowBlur = 32;
    ctx.shadowOffsetY = 8;
    traceRoundedRect(
      ctx,
      m.originX,
      m.originY,
      m.boardSize,
      m.boardSize,
      m.boardSize * 0.024,
    );
    ctx.fillStyle = '#0B0B0F';
    ctx.fill();
    ctx.restore();

    // Blit architectural Summoner's Rift base
    ctx.drawImage(
      staticLayerRef.current.canvas,
      m.originX,
      m.originY,
      m.boardSize,
      m.boardSize,
    );

    const northLabel =
      currentSec < 840 ? '巢虫' : currentSec < 1200 ? '先锋' : '男爵';
    const northLabelX = toScreenX(BARON_PIT.x, m);
    const northLabelY = toScreenY(BARON_PIT.y, m) + m.boardSize * 0.064;
    const dragonLabelX = toScreenX(DRAGON_PIT.x, m);
    const dragonLabelY = toScreenY(DRAGON_PIT.y, m) - m.boardSize * 0.064;

    if (!detail || !interpolated) {
      ctx.save();
      ctx.font = `500 ${Math.max(9.5, Math.min(11, m.boardSize * 0.017))}px ${UI_FONT}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillStyle = 'rgba(212, 212, 216, 0.52)';
      ctx.fillText(northLabel, northLabelX, northLabelY);
      ctx.fillText('小龙', dragonLabelX, dragonLabelY);
      ctx.restore();
      heroPositionsRef.current = [];
      return;
    }

    // 1. Dynamic turret markers
    const { standing, recentlyDestroyed } = getStandingTurrets(
      detail.events,
      currentSec,
      interpolated.blueTowers,
      interpolated.redTowers,
    );
    const standingTurretSpecs = CANONICAL_TURRETS.filter((t) => standing.has(t.id));
    const blindVision = fogOfWar
      ? computePureBlindVision(detail, currentSec, standingTurretSpecs)
      : null;

    const turretR = Math.max(3, Math.min(4.8, m.boardSize * 0.0072));
    for (const t of standingTurretSpecs) {
      const tx = toScreenX(t.x, m);
      const ty = toScreenY(t.y, m);
      ctx.save();
      ctx.translate(tx, ty);
      ctx.rotate(Math.PI / 4);
      ctx.fillStyle = t.side === 'blue' ? '#3B82F6' : '#EF4444';
      ctx.globalAlpha = 0.72;
      ctx.fillRect(-turretR * 0.75, -turretR * 0.75, turretR * 1.5, turretR * 1.5);
      ctx.strokeStyle = 'rgba(250, 250, 250, 0.48)';
      ctx.lineWidth = 0.8;
      ctx.strokeRect(-turretR * 0.75, -turretR * 0.75, turretR * 1.5, turretR * 1.5);
      ctx.restore();
    }
    for (const { spec, ageSec } of recentlyDestroyed) {
      const progress = clamp(ageSec / 4, 0, 1);
      const tx = toScreenX(spec.x, m);
      const ty = toScreenY(spec.y, m);
      ctx.save();
      ctx.beginPath();
      ctx.arc(tx, ty, turretR + progress * m.boardSize * 0.042, 0, Math.PI * 2);
      ctx.strokeStyle = spec.side === 'blue' ? '#3B82F6' : '#EF4444';
      ctx.globalAlpha = (1 - progress) * 0.5;
      ctx.lineWidth = 1.2;
      ctx.stroke();
      ctx.restore();
    }

    // 1.5 Pure-blind first-person Fog of War mask composited cleanly over terrain & turrets
    if (blindVision) {
      const maskW = Math.max(1, Math.round(m.boardSize * dpr));
      const maskH = Math.max(1, Math.round(m.boardSize * dpr));
      if (!fogCanvasRef.current) {
        fogCanvasRef.current = document.createElement('canvas');
      }
      const fCanvas = fogCanvasRef.current;
      if (fCanvas.width !== maskW || fCanvas.height !== maskH) {
        fCanvas.width = maskW;
        fCanvas.height = maskH;
      }
      const fCtx = fCanvas.getContext('2d');
      if (fCtx) {
        fCtx.setTransform(dpr, 0, 0, dpr, 0, 0);
        fCtx.globalCompositeOperation = 'source-over';
        fCtx.clearRect(0, 0, m.boardSize, m.boardSize);
        fCtx.fillStyle = 'rgba(6, 6, 9, 0.72)';
        fCtx.fillRect(0, 0, m.boardSize, m.boardSize);

        fCtx.globalCompositeOperation = 'destination-out';
        for (const vc of blindVision.circles) {
          const cx = (clamp(vc.x, 0, RIFT_MAX) / RIFT_MAX) * m.boardSize;
          const cy = (1 - clamp(vc.y, 0, RIFT_MAX) / RIFT_MAX) * m.boardSize;
          const r = (vc.radius / RIFT_MAX) * m.boardSize;
          const grad = fCtx.createRadialGradient(cx, cy, r * 0.56, cx, cy, r);
          grad.addColorStop(0, 'rgba(0, 0, 0, 1)');
          grad.addColorStop(0.72, 'rgba(0, 0, 0, 0.92)');
          grad.addColorStop(1, 'rgba(0, 0, 0, 0)');
          fCtx.fillStyle = grad;
          fCtx.beginPath();
          fCtx.arc(cx, cy, r, 0, Math.PI * 2);
          fCtx.fill();
        }
        fCtx.globalCompositeOperation = 'source-over';

        ctx.save();
        traceRoundedRect(
          ctx,
          m.originX,
          m.originY,
          m.boardSize,
          m.boardSize,
          m.boardSize * 0.024,
        );
        ctx.clip();
        ctx.drawImage(fCanvas, m.originX, m.originY, m.boardSize, m.boardSize);
        ctx.restore();
      }
    }

    // 2. Subtle ward pulse rings from recent WARD events (allied only in fog mode)
    const wardSourceEvents = blindVision
      ? blindVision.activeWards
      : detail.events.filter((ev) => {
          if (!ev.type.toUpperCase().includes('WARD')) return false;
          const age = currentSec - ev.timestampSec;
          if (age < 0) return false;
          return ev.expiresAtSec ? currentSec < ev.expiresAtSec : age <= 90;
        });

    for (const ev of wardSourceEvents) {
      if (ev.x === 0 && ev.y === 0) continue;
      const age = currentSec - ev.timestampSec;
      const wx = toScreenX(ev.x, m);
      const wy = toScreenY(ev.y, m);
      const wardTypeUpper = (ev.wardType ?? '').toUpperCase();
      const isControlWard = wardTypeUpper === 'CONTROL_WARD';
      const isBlueTrinket = wardTypeUpper === 'BLUE_TRINKET';
      const baseColor = isControlWard
        ? '245, 158, 11'
        : isBlueTrinket
          ? '56, 189, 248'
          : ev.side === 'red'
            ? '239, 68, 68'
            : blindVision
              ? '16, 185, 129'
              : '59, 130, 246';
      const visionRadiusWorld = ev.visionRadius && ev.visionRadius > 0 ? ev.visionRadius : 900;
      const visionR = blindVision
        ? (visionRadiusWorld / RIFT_MAX) * m.boardSize
        : m.boardSize * 0.056;
      const maxLife = ev.expiresAtSec ? Math.max(10, ev.expiresAtSec - ev.timestampSec) : 90;
      const fade = isControlWard ? 0.72 : clamp(1 - age / maxLife, 0.2, 1);

      ctx.save();
      ctx.beginPath();
      ctx.arc(wx, wy, visionR, 0, Math.PI * 2);
      if (!blindVision) {
        ctx.fillStyle = `rgba(${baseColor}, ${(fade * 0.045).toFixed(3)})`;
        ctx.fill();
      }
      ctx.strokeStyle = `rgba(${baseColor}, ${(fade * (blindVision ? 0.26 : 0.22)).toFixed(3)})`;
      ctx.lineWidth = 0.85;
      ctx.setLineDash([2, 4]);
      ctx.stroke();
      ctx.setLineDash([]);

      // Crisp ward marker glyph (amber diamond for control ward, blue/emerald dot for trinkets)
      if (blindVision || isControlWard || isBlueTrinket) {
        if (isControlWard) {
          const ds = 3.8;
          ctx.save();
          ctx.translate(wx, wy);
          ctx.rotate(Math.PI / 4);
          ctx.fillStyle = '#F59E0B';
          ctx.strokeStyle = 'rgba(9, 9, 11, 0.92)';
          ctx.lineWidth = 1.4;
          ctx.fillRect(-ds, -ds, ds * 2, ds * 2);
          ctx.strokeRect(-ds, -ds, ds * 2, ds * 2);
          ctx.restore();
        } else {
          ctx.beginPath();
          ctx.arc(wx, wy, 3.2, 0, Math.PI * 2);
          ctx.fillStyle = isBlueTrinket ? '#38BDF8' : '#10B981';
          ctx.fill();
          ctx.strokeStyle = 'rgba(9, 9, 11, 0.92)';
          ctx.lineWidth = 1.3;
          ctx.stroke();
        }
      }

      if (age >= 0 && age <= 3) {
        const pulse = age / 3;
        ctx.beginPath();
        ctx.arc(wx, wy, visionR * (0.2 + pulse * 0.9), 0, Math.PI * 2);
        ctx.strokeStyle = `rgba(${baseColor}, ${((1 - pulse) * 0.55).toFixed(3)})`;
        ctx.lineWidth = 1.2;
        ctx.stroke();
      }
      ctx.restore();
    }

    // 3. Brief kill / objective pulse rings when |timestamp - currentSec| <= 3
    for (const ev of detail.events) {
      const absDt = Math.abs(ev.timestampSec - currentSec);
      if (absDt > 3) continue;
      const upper = ev.type.toUpperCase();
      if (upper.includes('WARD') || upper.includes('ITEM')) continue;
      if (ev.x === 0 && ev.y === 0) continue;

      const isObj =
        upper.includes('BARON') ||
        upper.includes('DRAGON') ||
        upper.includes('GRUB') ||
        upper.includes('HERALD') ||
        upper.includes('ELDER');
      const isKill = upper.includes('KILL');
      const isTower = upper.includes('TOWER') || upper.includes('TURRET');
      if (!isObj && !isKill && !isTower) continue;

      if (blindVision && isKill && ev.side !== blindVision.focalSide) {
        const seen = blindVision.circles.some((c) => {
          const dx = ev.x - c.x;
          const dy = ev.y - c.y;
          return dx * dx + dy * dy <= c.radius * c.radius;
        });
        if (!seen) continue;
      }

      const ex = toScreenX(ev.x, m);
      const ey = toScreenY(ev.y, m);
      const tNorm = 1 - absDt / 3;
      const ringColor = isObj
        ? '245, 158, 11'
        : isKill
          ? ev.side === 'blue'
            ? '59, 130, 246'
            : '239, 68, 68'
          : '250, 250, 250';
      const maxR = m.boardSize * (isObj ? 0.088 : 0.062);

      ctx.save();
      ctx.beginPath();
      ctx.arc(ex, ey, maxR * (0.28 + (1 - tNorm) * 0.72), 0, Math.PI * 2);
      ctx.strokeStyle = `rgba(${ringColor}, ${(tNorm * 0.62).toFixed(3)})`;
      ctx.lineWidth = isObj ? 1.8 : 1.4;
      ctx.stroke();

      ctx.beginPath();
      ctx.arc(ex, ey, maxR * (0.14 + (1 - tNorm) * 0.42), 0, Math.PI * 2);
      ctx.fillStyle = `rgba(${ringColor}, ${(tNorm * 0.09).toFixed(3)})`;
      ctx.fill();
      ctx.restore();
    }

    // 4. Pivot 3D camera viewfinder bracket
    if (selectedPivot && !customVectors) {
      drawCameraBracket(ctx, selectedPivot, m);
    }

    // 5. Smooth ±15s trail for hovered or focused champion (never leak hidden enemy trail in fog mode)
    const trailTargetId = hoveredParticipantId ?? activeFocusId;
    if (trailTargetId !== null) {
      const targetInfo = detail.participants.find(
        (p) => p.participantId === trailTargetId,
      );
      const isHiddenEnemy =
        blindVision !== null &&
        targetInfo !== undefined &&
        targetInfo.side !== blindVision.focalSide &&
        !blindVision.visibleEnemyIds.has(targetInfo.participantId);
      if (targetInfo && !isHiddenEnemy) {
        const { past, future } = sampleHeroWindowTrail(
          detail,
          trailTargetId,
          currentSec,
          15,
        );
        const rgb =
          targetInfo.side === 'blue' ? '59, 130, 246' : '239, 68, 68';

        // Past -15s solid fading trail
        if (past.length >= 2) {
          ctx.save();
          ctx.lineCap = 'round';
          ctx.lineJoin = 'round';
          for (let i = 1; i < past.length; i += 1) {
            const p0 = past[i - 1];
            const p1 = past[i];
            if (!p0 || !p1) continue;
            const alpha = (i / (past.length - 1)) * 0.68;
            ctx.beginPath();
            ctx.moveTo(toScreenX(p0.x, m), toScreenY(p0.y, m));
            ctx.lineTo(toScreenX(p1.x, m), toScreenY(p1.y, m));
            ctx.strokeStyle = `rgba(${rgb}, ${alpha.toFixed(3)})`;
            ctx.lineWidth = 1.6 + (i / (past.length - 1)) * 1.4;
            ctx.stroke();
          }
          ctx.restore();
        }

        // Future +15s subtle dotted preview trail
        if (future.length >= 1 && past.length >= 1) {
          const head = past[past.length - 1];
          if (head) {
            ctx.save();
            ctx.setLineDash([3, 4]);
            ctx.strokeStyle = `rgba(${rgb}, 0.28)`;
            ctx.lineWidth = 1.25;
            ctx.beginPath();
            ctx.moveTo(toScreenX(head.x, m), toScreenY(head.y, m));
            for (const pt of future) {
              ctx.lineTo(toScreenX(pt.x, m), toScreenY(pt.y, m));
            }
            ctx.stroke();
            ctx.setLineDash([]);
            ctx.restore();
          }
        }
      }
    }

    // 6. Compute and sort champion circles (focused/hovered render on top)
    const baseHeroR = Math.max(11.5, Math.min(17, m.boardSize * 0.025));
    const infoById = new Map<number, ParticipantInfo>();
    for (const p of detail.participants) infoById.set(p.participantId, p);

    const heroList: RenderedHeroPos[] = [];
    for (const ps of interpolated.participants) {
      const info = infoById.get(ps.participantId);
      if (!info) continue;
      // 100% HIDE every enemy champion outside allied vision in pure-blind fog mode
      if (
        blindVision &&
        info.side !== blindVision.focalSide &&
        !blindVision.visibleEnemyIds.has(info.participantId)
      ) {
        continue;
      }
      const isFocused = ps.participantId === activeFocusId;
      const isHovered = ps.participantId === hoveredParticipantId;
      const r = isFocused || isHovered ? baseHeroR * 1.13 : baseHeroR;
      const trueSx = toScreenX(ps.x, m);
      const trueSy = toScreenY(ps.y, m);
      heroList.push({
        participant: info,
        sample: ps,
        trueSx,
        trueSy,
        sx: trueSx,
        sy: trueSy,
        radius: r,
      });
    }

    // Last-seen markers for hidden enemy champions in pure-blind fog mode
    if (blindVision && blindVision.lastSeen.length > 0) {
      const markerR = Math.max(9.5, baseHeroR * 0.84);
      ctx.save();
      for (const ls of blindVision.lastSeen) {
        const lx = toScreenX(ls.x, m);
        const ly = toScreenY(ls.y, m);

        ctx.beginPath();
        ctx.arc(lx, ly, markerR, 0, Math.PI * 2);
        ctx.fillStyle = 'rgba(9, 9, 11, 0.52)';
        ctx.fill();
        ctx.strokeStyle = 'rgba(212, 212, 216, 0.38)';
        ctx.lineWidth = 1.25;
        ctx.setLineDash([3, 3]);
        ctx.stroke();
        ctx.setLineDash([]);

        ctx.beginPath();
        ctx.arc(lx, ly, 2.2, 0, Math.PI * 2);
        ctx.fillStyle = 'rgba(245, 158, 11, 0.72)';
        ctx.fill();

        const label = `${ls.championCn} · ${ls.ageSec}s前`;
        ctx.font = `500 9.5px ${UI_FONT}`;
        const tw = ctx.measureText(label).width;
        const pw = tw + 8;
        const ph = 15;
        const px = clamp(lx, m.originX + pw / 2 + 4, m.originX + m.boardSize - pw / 2 - 4);
        const py = clamp(
          ly + markerR + 10,
          m.originY + ph / 2 + 4,
          m.originY + m.boardSize - ph / 2 - 4,
        );
        traceRoundedRect(ctx, px - pw / 2, py - ph / 2, pw, ph, 4);
        ctx.fillStyle = 'rgba(13, 13, 17, 0.84)';
        ctx.fill();
        ctx.strokeStyle = 'rgba(212, 212, 216, 0.22)';
        ctx.lineWidth = 0.8;
        ctx.stroke();
        ctx.fillStyle = 'rgba(228, 228, 231, 0.86)';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(label, px, py + 0.5);
      }
      ctx.restore();
    }

    // Light screen-space de-overlapping when champions stack tightly in pit fights.
    separateStackedHeroes(heroList, m);

    heroList.sort((a, b) => {
      const rank = (h: RenderedHeroPos): number => {
        if (h.participant.participantId === hoveredParticipantId) return 4;
        if (h.participant.participantId === activeFocusId) return 3;
        if (h.sample.alive) return 2;
        return 1;
      };
      return rank(a) - rank(b);
    });
    heroPositionsRef.current = heroList;

    // Micro-tether lines for heroes shifted visually out of a tight dogpile.
    for (const h of heroList) {
      const drift = Math.hypot(h.sx - h.trueSx, h.sy - h.trueSy);
      if (drift < 6) continue;
      ctx.save();
      ctx.strokeStyle =
        h.participant.side === 'blue'
          ? 'rgba(59, 130, 246, 0.3)'
          : 'rgba(239, 68, 68, 0.3)';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(h.trueSx, h.trueSy);
      ctx.lineTo(h.sx, h.sy);
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(h.trueSx, h.trueSy, 1.8, 0, Math.PI * 2);
      ctx.fillStyle =
        h.participant.side === 'blue'
          ? 'rgba(59, 130, 246, 0.45)'
          : 'rgba(239, 68, 68, 0.45)';
      ctx.fill();
      ctx.restore();
    }

    for (const h of heroList) {
      const { participant: info, sample: ps, sx, sy, radius: r } = h;
      const isBlue = info.side === 'blue';
      const teamColor = isBlue ? '#3B82F6' : '#EF4444';
      const isFocused = info.participantId === activeFocusId;
      const isHovered = info.participantId === hoveredParticipantId;
      const isAlive = ps.alive;

      ctx.save();
      if (!isAlive) {
        ctx.globalAlpha = 0.34;
      }

      // Outer focal / hover halo ring
      if (isFocused || isHovered) {
        ctx.beginPath();
        ctx.arc(sx, sy, r + 6.5, 0, Math.PI * 2);
        ctx.strokeStyle = isFocused
          ? info.isFocal
            ? 'rgba(250, 250, 250, 0.85)'
            : 'rgba(245, 158, 11, 0.88)'
          : 'rgba(250, 250, 250, 0.42)';
        ctx.lineWidth = isFocused ? 1.5 : 1;
        ctx.stroke();
      }

      // Arc HP indicator track + progress arc
      const hpR = r + 3.2;
      ctx.beginPath();
      ctx.arc(sx, sy, hpR, 0, Math.PI * 2);
      ctx.strokeStyle = 'rgba(255, 255, 255, 0.08)';
      ctx.lineWidth = 2;
      ctx.stroke();

      if (isAlive) {
        const hpNorm = clamp(ps.hpPct > 1 ? ps.hpPct / 100 : ps.hpPct, 0, 1);
        const hpColor =
          hpNorm > 0.5 ? '#10B981' : hpNorm > 0.25 ? '#F59E0B' : '#EF4444';
        if (hpNorm > 0.01) {
          ctx.beginPath();
          ctx.arc(
            sx,
            sy,
            hpR,
            -Math.PI / 2,
            -Math.PI / 2 + Math.PI * 2 * hpNorm,
          );
          ctx.strokeStyle = hpColor;
          ctx.lineWidth = 2;
          ctx.lineCap = 'round';
          ctx.stroke();
        }
      }

      // Circular avatar clip
      ctx.save();
      ctx.beginPath();
      ctx.arc(sx, sy, r, 0, Math.PI * 2);
      ctx.fillStyle = '#16161A';
      ctx.fill();
      ctx.clip();

      const img = getChampionPortrait(info.championKey, triggerImageRedraw);
      if (img) {
        ctx.drawImage(img, sx - r, sy - r, r * 2, r * 2);
      } else {
        ctx.fillStyle = '#D4D4D8';
        ctx.font = `600 ${Math.round(r * 0.85)}px ${UI_FONT}`;
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        const glyph = Array.from(info.championCn || info.championKey)[0] ?? '?';
        ctx.fillText(glyph, sx, sy + 0.5);
      }

      if (!isAlive) {
        ctx.fillStyle = 'rgba(9, 9, 11, 0.62)';
        ctx.fillRect(sx - r, sy - r, r * 2, r * 2);
      }
      ctx.restore();

      // Team border ring
      ctx.beginPath();
      ctx.arc(sx, sy, r, 0, Math.PI * 2);
      ctx.strokeStyle = isAlive ? teamColor : 'rgba(161, 161, 170, 0.5)';
      ctx.lineWidth = isFocused ? 2 : 1.5;
      ctx.stroke();

      // Minimal dead cross mark at death spot
      if (!isAlive) {
        const d = r * 0.34;
        ctx.strokeStyle = '#FAFAFA';
        ctx.lineWidth = 1.4;
        ctx.lineCap = 'round';
        ctx.beginPath();
        ctx.moveTo(sx - d, sy - d);
        ctx.lineTo(sx + d, sy + d);
        ctx.moveTo(sx + d, sy - d);
        ctx.lineTo(sx - d, sy + d);
        ctx.stroke();
      }

      ctx.restore();
    }

    // Auto-fade/hide static pit labels when any live champion or active vector sits within 42px.
    const northAlpha = computePitLabelAlpha(
      northLabelX,
      northLabelY,
      heroList,
      activeVectors,
      m,
    );
    const dragonAlpha = computePitLabelAlpha(
      dragonLabelX,
      dragonLabelY,
      heroList,
      activeVectors,
      m,
    );
    if (northAlpha > 0.01 || dragonAlpha > 0.01) {
      ctx.save();
      ctx.font = `500 ${Math.max(9.5, Math.min(11, m.boardSize * 0.017))}px ${UI_FONT}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      if (northAlpha > 0.01) {
        ctx.fillStyle = `rgba(212, 212, 216, ${northAlpha.toFixed(3)})`;
        ctx.fillText(northLabel, northLabelX, northLabelY);
      }
      if (dragonAlpha > 0.01) {
        ctx.fillStyle = `rgba(212, 212, 216, ${dragonAlpha.toFixed(3)})`;
        ctx.fillText('小龙', dragonLabelX, dragonLabelY);
      }
      ctx.restore();
    }

    // 7. Laser-clean geometric telestration vectors rendered above units
    if (activeVectors.length > 0) {
      drawTelestrationVectors(ctx, activeVectors, m, dashOffset, heroList);
    }

    // 8. Minimal hover hero tag
    if (hoveredParticipantId !== null) {
      const target = heroList.find(
        (h) => h.participant.participantId === hoveredParticipantId,
      );
      if (target) {
        const unspent = Math.round(target.sample.unspentGold);
        const text = `${target.participant.championCn} · Lv${target.sample.level} · ${formatShortGold(unspent)}g`;
        ctx.save();
        ctx.font = `500 11px ${UI_FONT}`;
        const tw = ctx.measureText(text).width;
        const pw = tw + 14;
        const ph = 22;
        const px = clamp(
          target.sx,
          m.originX + pw / 2 + 4,
          m.originX + m.boardSize - pw / 2 - 4,
        );
        const py = clamp(
          target.sy - target.radius - 20,
          m.originY + ph / 2 + 4,
          m.originY + m.boardSize - ph / 2 - 4,
        );

        traceRoundedRect(ctx, px - pw / 2, py - ph / 2, pw, ph, 6);
        ctx.fillStyle = 'rgba(20, 20, 24, 0.92)';
        ctx.fill();
        ctx.strokeStyle =
          unspent >= 1200
            ? 'rgba(245, 158, 11, 0.45)'
            : 'rgba(255, 255, 255, 0.14)';
        ctx.lineWidth = 1;
        ctx.stroke();

        ctx.fillStyle = unspent >= 1200 ? '#FDE68A' : '#FAFAFA';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(text, px, py + 0.5);
        ctx.restore();
      }
    }
  }, [
    size,
    detail,
    interpolated,
    currentSec,
    activeFocusId,
    hoveredParticipantId,
    activeVectors,
    selectedPivot,
    customVectors,
    dashOffset,
    imageTick,
    mapTick,
    terrainMode,
    fogOfWar,
    triggerImageRedraw,
    triggerMapRedraw,
  ]);

  const hitTestHero = useCallback((clientX: number, clientY: number): number | null => {
    const canvas = canvasRef.current;
    if (!canvas) return null;
    const rect = canvas.getBoundingClientRect();
    const x = clientX - rect.left;
    const y = clientY - rect.top;

    // Reverse z-order so topmost drawn champion wins overlap
    const list = heroPositionsRef.current;
    for (let i = list.length - 1; i >= 0; i -= 1) {
      const h = list[i];
      if (!h) continue;
      const dist = Math.hypot(x - h.sx, y - h.sy);
      if (dist <= h.radius + 7) {
        return h.participant.participantId;
      }
    }
    return null;
  }, []);

  const handleMouseMove = useCallback(
    (e: ReactMouseEvent<HTMLCanvasElement>): void => {
      const id = hitTestHero(e.clientX, e.clientY);
      setHoveredParticipantId((prev) => (prev === id ? prev : id));
    },
    [hitTestHero],
  );

  const handleMouseLeave = useCallback((): void => {
    setHoveredParticipantId(null);
  }, []);

  const handleClick = useCallback(
    (e: ReactMouseEvent<HTMLCanvasElement>): void => {
      const id = hitTestHero(e.clientX, e.clientY);
      if (id !== null) {
        onFocusParticipant(id === focusParticipantId ? null : id);
        if (onSelectMatchupPartner && focalParticipant && id !== focalParticipant.participantId) {
          onSelectMatchupPartner(id === matchupPartnerId ? null : id);
        }
      }
    },
    [hitTestHero, focusParticipantId, onFocusParticipant, onSelectMatchupPartner, focalParticipant, matchupPartnerId],
  );

  const directorToastDot =
    directorToast?.mode === 'live_3d'
      ? '#10B981'
      : directorToast?.mode === 'lcu_launching'
        ? '#F59E0B'
        : '#A1A1AA';

  const isCustomFocused =
    focusParticipantId !== null &&
    focalParticipant !== null &&
    focusParticipantId !== focalParticipant.participantId;

  return (
    <section
      ref={containerRef}
      className="stage-pane"
      aria-label="召唤师峡谷空间舞台"
      style={{
        gridArea: 'stage',
        position: 'relative',
        flex: 1,
        minWidth: 0,
        minHeight: 0,
        height: '100%',
        background:
          'radial-gradient(circle at 50% 48%, rgba(255,255,255,0.018) 0%, var(--bg-canvas, #09090B) 66%)',
        overflow: 'hidden',
        userSelect: 'none',
      }}
    >
      {/* Retina High-DPI Spatial Canvas */}
      <canvas
        ref={canvasRef}
        onMouseMove={handleMouseMove}
        onMouseLeave={handleMouseLeave}
        onClick={handleClick}
        style={{
          position: 'absolute',
          inset: 0,
          width: '100%',
          height: '100%',
          display: 'block',
          cursor: hoveredParticipantId !== null ? 'pointer' : 'default',
        }}
      />

      {/* Whisper-thin floating top bar */}
      <div
        style={{
          position: 'absolute',
          top: 10,
          left: 14,
          right: 14,
          height: 28,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          pointerEvents: 'none',
          zIndex: 4,
          gap: 12,
        }}
      >
        {/* Left: optional rail expand + mm:ss + gold delta */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            pointerEvents: 'auto',
            minWidth: 0,
          }}
        >
          {!railOpen ? (
            <button
              type="button"
              onClick={onToggleRail}
              title="展开侧栏 ([)"
              aria-label="展开侧栏"
              style={{
                width: 26,
                height: 26,
                borderRadius: 6,
                border: '1px solid rgba(255, 255, 255, 0.08)',
                background: 'rgba(16, 16, 19, 0.72)',
                backdropFilter: 'blur(12px)',
                color: '#A1A1AA',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                cursor: 'pointer',
                padding: 0,
              }}
            >
              <PanelLeftOpen size={14} strokeWidth={1.5} />
            </button>
          ) : null}

          <span
            style={{
              fontFamily: MONO_FONT,
              fontSize: 13,
              fontWeight: 500,
              color: '#FAFAFA',
              fontVariantNumeric: 'tabular-nums',
              letterSpacing: '0.02em',
            }}
          >
            {formatClock(currentSec)}
          </span>

          {interpolated ? (
            <>
              <span
                aria-hidden="true"
                style={{
                  width: 1,
                  height: 11,
                  background: 'rgba(255, 255, 255, 0.13)',
                }}
              />
              <span
                title={`蓝方 ${formatShortGold(interpolated.blueGold)} · 红方 ${formatShortGold(interpolated.redGold)}`}
                style={{
                  fontFamily: MONO_FONT,
                  fontSize: 12,
                  fontWeight: 500,
                  color: goldDeltaColor,
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {formatGoldDelta(goldDiff)}
              </span>
            </>
          ) : null}

          {onToggleTerrainMode ? (
            <>
              <span
                aria-hidden="true"
                style={{
                  width: 1,
                  height: 11,
                  background: 'rgba(255, 255, 255, 0.13)',
                }}
              />
              <button
                type="button"
                onClick={onToggleTerrainMode}
                onMouseEnter={() => setTerrainHover(true)}
                onMouseLeave={() => setTerrainHover(false)}
                title="切换地形 / 线稿 (M)"
                aria-label="切换地形或线稿模式"
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 4,
                  height: 22,
                  padding: '0 7px',
                  borderRadius: 5,
                  border:
                    terrainMode === 'terrain'
                      ? '1px solid rgba(255, 255, 255, 0.14)'
                      : '1px solid rgba(255, 255, 255, 0.07)',
                  background: terrainHover
                    ? 'rgba(255, 255, 255, 0.08)'
                    : terrainMode === 'terrain'
                      ? 'rgba(255, 255, 255, 0.045)'
                      : 'transparent',
                  color: terrainMode === 'terrain' ? '#E4E4E7' : '#71717A',
                  fontSize: 11,
                  fontWeight: 500,
                  cursor: 'pointer',
                  transition: 'background 120ms ease, color 120ms ease, border-color 120ms ease',
                  whiteSpace: 'nowrap',
                }}
              >
                <Layers size={11.5} strokeWidth={1.5} />
                <span>{terrainMode === 'terrain' ? '地形' : '线稿'}</span>
              </button>
            </>
          ) : null}

          {onToggleFogOfWar ? (
            <button
              type="button"
              onClick={onToggleFogOfWar}
              onMouseEnter={() => setFogHover(true)}
              onMouseLeave={() => setFogHover(false)}
              title="纯盲第一视角战争迷雾 (V)"
              aria-label="切换纯盲第一视角战争迷雾"
              aria-pressed={fogOfWar}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                height: 22,
                padding: '0 7px',
                borderRadius: 5,
                border: fogOfWar
                  ? '1px solid rgba(245, 158, 11, 0.42)'
                  : '1px solid rgba(255, 255, 255, 0.07)',
                background: fogHover
                  ? fogOfWar
                    ? 'rgba(245, 158, 11, 0.2)'
                    : 'rgba(255, 255, 255, 0.08)'
                  : fogOfWar
                    ? 'rgba(245, 158, 11, 0.13)'
                    : 'transparent',
                color: fogOfWar ? '#FDE68A' : '#71717A',
                fontSize: 11,
                fontWeight: 500,
                cursor: 'pointer',
                transition: 'background 120ms ease, color 120ms ease, border-color 120ms ease',
                whiteSpace: 'nowrap',
              }}
            >
              {fogOfWar ? (
                <EyeOff size={11.5} strokeWidth={1.5} />
              ) : (
                <Eye size={11.5} strokeWidth={1.5} />
              )}
              <span>迷雾</span>
            </button>
          ) : null}
        </div>

        {/* Center: ONE single-line ambient headline strictly <= 28 chars */}
        <div
          style={{
            flex: 1,
            display: 'flex',
            justifyContent: 'center',
            minWidth: 0,
            pointerEvents: 'none',
          }}
        >
          {ambientHeadline ? (
            <div
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
                maxWidth: '100%',
                lineHeight: 1,
                pointerEvents: 'auto',
              }}
            >
              <span
                aria-hidden="true"
                style={{
                  width: 6,
                  height: 6,
                  borderRadius: '9999px',
                  background: ambientHeadline.dotColor,
                  flexShrink: 0,
                }}
              />
              <span
                style={{
                  fontSize: 13,
                  fontWeight: 500,
                  lineHeight: 1,
                  color: '#FAFAFA',
                  letterSpacing: '-0.01em',
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                }}
              >
                {ambientHeadline.text}
              </span>
              {detail?.summary.source === 'scout' ? (
                <span
                  style={{
                    fontSize: 9.5,
                    fontWeight: 600,
                    lineHeight: 1,
                    padding: '2px 5px',
                    borderRadius: 4,
                    color: '#38BDF8',
                    background: 'rgba(56, 189, 248, 0.12)',
                    border: '1px solid rgba(56, 189, 248, 0.28)',
                    flexShrink: 0,
                  }}
                >
                  侦察
                </span>
              ) : null}
              <button
                type="button"
                onClick={() => {
                  onClearVectors();
                  if (onClearFrameAnalysis) onClearFrameAnalysis();
                }}
                onMouseEnter={() => setClearHover(true)}
                onMouseLeave={() => setClearHover(false)}
                title="清除战术标注 (Esc)"
                aria-label="清除战术标注"
                style={{
                  width: 20,
                  height: 20,
                  borderRadius: 4,
                  border: 'none',
                  background: clearHover
                    ? 'rgba(255, 255, 255, 0.08)'
                    : 'transparent',
                  color: clearHover ? '#FAFAFA' : '#A1A1AA',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  cursor: 'pointer',
                  padding: 0,
                  flexShrink: 0,
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <X size={12} strokeWidth={1.5} />
              </button>
            </div>
          ) : detail?.summary.source === 'scout' ? (
            <div
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
                lineHeight: 1,
                pointerEvents: 'auto',
              }}
            >
              <span
                style={{
                  fontSize: 12.5,
                  fontWeight: 500,
                  color: '#D4D4D8',
                  whiteSpace: 'nowrap',
                }}
              >
                {detail.summary.focalChampionCn}
              </span>
              <span
                style={{
                  fontSize: 9.5,
                  fontWeight: 600,
                  lineHeight: 1,
                  padding: '2px 5px',
                  borderRadius: 4,
                  color: '#38BDF8',
                  background: 'rgba(56, 189, 248, 0.12)',
                  border: '1px solid rgba(56, 189, 248, 0.28)',
                  flexShrink: 0,
                }}
              >
                侦察
              </span>
            </div>
          ) : null}
        </div>

        {/* Right: subtle focused hero dismiss when clicking another champion */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'flex-end',
            gap: 8,
            minWidth: 72,
            pointerEvents: 'auto',
          }}
        >
          {isCustomFocused && focusedInfo ? (
            <button
              type="button"
              onClick={() => onFocusParticipant(null)}
              title="恢复默认聚焦"
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 5,
                border: 'none',
                background: 'transparent',
                color: '#A1A1AA',
                fontSize: 11.5,
                cursor: 'pointer',
                padding: '2px 4px',
                whiteSpace: 'nowrap',
              }}
            >
              <span>{focusedInfo.championCn}</span>
              <X size={11.5} strokeWidth={1.5} />
            </button>
          ) : status && !railOpen ? (
            <span
              title={status.replayApiReady ? '3D 回放已就绪' : '沙盒模式'}
              style={{
                width: 6,
                height: 6,
                borderRadius: '9999px',
                background:
                  status.lcuConnected || status.replayApiReady
                    ? '#10B981'
                    : '#F59E0B',
                opacity: 0.78,
              }}
            />
          ) : null}
        </div>
      </div>

      {/* Empty canvas state */}
      {!detail ? (
        <div
          style={{
            position: 'absolute',
            inset: 0,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            pointerEvents: 'none',
            color: '#52525B',
            fontSize: 13,
          }}
        >
          选择左侧对局开始复盘
        </div>
      ) : null}

      {/* Director toast notification fade */}
      <div
        role="status"
        aria-live="polite"
        style={{
          position: 'absolute',
          left: '50%',
          bottom: 16,
          transform: directorToast
            ? 'translateX(-50%) translateY(0)'
            : 'translateX(-50%) translateY(6px)',
          opacity: directorToast ? 1 : 0,
          pointerEvents: 'none',
          transition: 'opacity 180ms ease, transform 200ms cubic-bezier(0.22, 1, 0.36, 1)',
          zIndex: 6,
          display: 'inline-flex',
          alignItems: 'center',
          gap: 7,
          padding: '6px 12px',
          borderRadius: 9999,
          background: 'rgba(20, 20, 24, 0.88)',
          backdropFilter: 'blur(18px)',
          border: '1px solid rgba(255, 255, 255, 0.1)',
          color: '#FAFAFA',
          fontSize: 12,
          whiteSpace: 'nowrap',
        }}
      >
        <span
          aria-hidden="true"
          style={{
            width: 6,
            height: 6,
            borderRadius: '9999px',
            background: directorToastDot,
          }}
        />
        <span>{directorToast?.messageCn ?? ''}</span>
      </div>

      {detail?.summary.roflMetadataOnly ? (
        <div
          role="status"
          style={{
            position: 'absolute',
            top: 46,
            left: '50%',
            transform: 'translateX(-50%)',
            zIndex: 6,
            display: 'inline-flex',
            alignItems: 'center',
            gap: 7,
            maxWidth: 'calc(100% - 36px)',
            padding: '5px 11px',
            borderRadius: 9999,
            border: '1px solid rgba(255, 255, 255, 0.1)',
            background: 'rgba(18, 18, 22, 0.86)',
            backdropFilter: 'blur(16px)',
            WebkitBackdropFilter: 'blur(16px)',
            color: '#D4D4D8',
            fontSize: 11.5,
            whiteSpace: 'nowrap',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            pointerEvents: 'none',
          }}
        >
          <span
            aria-hidden="true"
            style={{
              width: 5,
              height: 5,
              borderRadius: '9999px',
              background: '#F59E0B',
              flexShrink: 0,
            }}
          />
          <span>
            本地 .rofl 结算元数据 · 连接同区客户端可补全 10s 空间走位（Tab 看装备，Enter 拉起 3D 回放）
          </span>
        </div>
      ) : null}

      {/* Top-right compact Obsidian frosted AI 解帧 floating card */}
      {frameAnalyzing || frameAnalysis || frameError ? (
        <div
          role="region"
          aria-label="AI 解帧诊断"
          style={{
            position: 'absolute',
            top: 46,
            right: 16,
            width: 'min(310px, calc(100% - 32px))',
            maxHeight: 'calc(100% - 104px)',
            overflow: 'hidden',
            display: 'flex',
            flexDirection: 'column',
            borderRadius: 11,
            background: 'rgba(14, 14, 18, 0.88)',
            backdropFilter: 'blur(20px)',
            WebkitBackdropFilter: 'blur(20px)',
            border: '1px solid rgba(255, 255, 255, 0.1)',
            boxShadow: '0 16px 40px rgba(0, 0, 0, 0.48)',
            padding: '10px 12px',
            gap: 8,
            zIndex: 7,
          }}
        >
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
              minWidth: 0,
            }}
          >
            <div
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 6,
                minWidth: 0,
              }}
            >
              {frameAnalyzing ? (
                <Loader2
                  size={13}
                  strokeWidth={1.5}
                  className="rs-spin"
                  style={{ color: '#10B981', flexShrink: 0 }}
                />
              ) : (
                <Sparkles
                  size={13}
                  strokeWidth={1.5}
                  style={{
                    color: frameError ? '#EF4444' : '#10B981',
                    flexShrink: 0,
                  }}
                />
              )}
              <span
                style={{
                  fontSize: 12.5,
                  fontWeight: 560,
                  color: '#FAFAFA',
                  letterSpacing: '-0.01em',
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                }}
              >
                {frameAnalyzing
                  ? `AI 解帧 · ${formatClock(currentSec)}`
                  : frameError
                    ? 'AI 解帧未完成'
                    : truncateRunes(frameAnalysis?.headlineCn ?? '', 26)}
              </span>
            </div>

            {onClearFrameAnalysis ? (
              <button
                type="button"
                onClick={onClearFrameAnalysis}
                title="关闭解帧卡片"
                aria-label="关闭解帧卡片"
                style={{
                  width: 20,
                  height: 20,
                  borderRadius: 4,
                  border: 'none',
                  background: 'transparent',
                  color: '#71717A',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  cursor: 'pointer',
                  padding: 0,
                  flexShrink: 0,
                }}
              >
                <X size={12.5} strokeWidth={1.5} />
              </button>
            ) : null}
          </div>

          {frameAnalyzing ? (
            <div
              style={{
                fontSize: 11.5,
                color: '#A1A1AA',
                lineHeight: 1.45,
              }}
            >
              正在调取 ±20 秒十人站位、经济与事件快照…
            </div>
          ) : frameError ? (
            <div
              style={{
                fontSize: 11.5,
                color: '#FCA5A5',
                lineHeight: 1.45,
                wordBreak: 'break-word',
              }}
            >
              {frameError}
            </div>
          ) : frameAnalysis ? (
            <>
              <div
                style={{
                  fontSize: 12,
                  color: '#D4D4D8',
                  lineHeight: 1.55,
                  userSelect: 'text',
                }}
              >
                {frameAnalysis.analysisCn}
              </div>

              {frameAnalysis.reasoningCn &&
              frameAnalysis.reasoningCn.trim().length > 0 ? (
                <div
                  style={{
                    borderTop: '1px solid rgba(255, 255, 255, 0.06)',
                    paddingTop: 6,
                  }}
                >
                  <button
                    type="button"
                    onClick={() => setReasoningOpen((prev) => !prev)}
                    style={{
                      width: '100%',
                      display: 'flex',
                      alignItems: 'center',
                      gap: 4,
                      border: 'none',
                      background: 'transparent',
                      color: '#A1A1AA',
                      fontSize: 11,
                      fontWeight: 500,
                      padding: '1px 0',
                      cursor: 'pointer',
                      textAlign: 'left',
                    }}
                  >
                    {reasoningOpen ? (
                      <ChevronDown size={12} strokeWidth={1.5} />
                    ) : (
                      <ChevronRight size={12} strokeWidth={1.5} />
                    )}
                    <span>思考链</span>
                  </button>
                  {reasoningOpen ? (
                    <div
                      className="rs-scroll"
                      style={{
                        marginTop: 4,
                        maxHeight: 140,
                        overflowY: 'auto',
                        fontSize: 11,
                        color: '#71717A',
                        lineHeight: 1.5,
                        whiteSpace: 'pre-wrap',
                        userSelect: 'text',
                        paddingRight: 4,
                      }}
                    >
                      {frameAnalysis.reasoningCn}
                    </div>
                  ) : null}
                </div>
              ) : null}

              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 8,
                  paddingTop: 4,
                  borderTop: '1px solid rgba(255, 255, 255, 0.06)',
                  fontFamily: MONO_FONT,
                  fontSize: 10,
                  color: '#71717A',
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                <span
                  style={{
                    whiteSpace: 'nowrap',
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                  }}
                >
                  {frameAnalysis.model}
                </span>
                <span style={{ flexShrink: 0 }}>
                  {frameAnalysis.latencyMs >= 1000
                    ? `${(frameAnalysis.latencyMs / 1000).toFixed(1)}s`
                    : `${Math.round(frameAnalysis.latencyMs)}ms`}
                </span>
              </div>
            </>
          ) : null}
        </div>
      ) : null}

      {/* Compact bottom-right Matchup Micro-Chart sitting cleanly above the CTA pills */}
      {matchupChartData ? (
        matchupCollapsed ? (
          <button
            type="button"
            onClick={() => setMatchupCollapsed(false)}
            title="展开对位曲线"
            style={{
              position: 'absolute',
              right: 16,
              bottom: 50,
              zIndex: 5,
              display: 'inline-flex',
              alignItems: 'center',
              gap: 5,
              height: 24,
              padding: '0 9px',
              borderRadius: 9999,
              border: '1px solid rgba(255, 255, 255, 0.08)',
              background: 'rgba(14, 14, 18, 0.78)',
              backdropFilter: 'blur(16px)',
              WebkitBackdropFilter: 'blur(16px)',
              color: '#A1A1AA',
              fontSize: 10.5,
              fontWeight: 500,
              cursor: 'pointer',
              whiteSpace: 'nowrap',
            }}
          >
            <Swords size={11} strokeWidth={1.5} />
            <span>对位差</span>
            <span
              style={{
                fontFamily: MONO_FONT,
                color:
                  matchupChartData.goldDiff > 0
                    ? '#10B981'
                    : matchupChartData.goldDiff < 0
                      ? '#EF4444'
                      : '#71717A',
              }}
            >
              {matchupChartData.goldDiff > 0 ? '+' : ''}
              {matchupChartData.goldDiff}g
            </span>
          </button>
        ) : (
          <div
            aria-label="对位经济曲线"
            style={{
              position: 'absolute',
              right: 16,
              bottom: 50,
              zIndex: 5,
              width: 218,
              borderRadius: 10,
              border: '1px solid rgba(255, 255, 255, 0.085)',
              background: 'rgba(14, 14, 18, 0.8)',
              backdropFilter: 'blur(18px)',
              WebkitBackdropFilter: 'blur(18px)',
              boxShadow: '0 10px 26px rgba(0, 0, 0, 0.36)',
              padding: '7px 9px 7px',
              display: 'flex',
              flexDirection: 'column',
              gap: 5,
            }}
          >
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 6,
                minWidth: 0,
              }}
            >
              <div
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 4,
                  fontSize: 10.5,
                  fontWeight: 500,
                  color: '#E4E4E7',
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  minWidth: 0,
                }}
              >
                <span
                  style={{
                    width: 5,
                    height: 5,
                    borderRadius: 9999,
                    background: matchupChartData.hero.side === 'red' ? '#EF4444' : '#3B82F6',
                    flexShrink: 0,
                  }}
                />
                <span>{truncateRunes(matchupChartData.hero.championCn, 4)}</span>
                <span style={{ color: '#52525B', fontSize: 9.5 }}>vs</span>
                <span
                  style={{
                    width: 5,
                    height: 5,
                    borderRadius: 9999,
                    background: matchupChartData.opp.side === 'red' ? '#EF4444' : '#3B82F6',
                    flexShrink: 0,
                  }}
                />
                <span>{truncateRunes(matchupChartData.opp.championCn, 4)}</span>
              </div>
              <button
                type="button"
                onClick={() => setMatchupCollapsed(true)}
                aria-label="收起对位曲线"
                style={{
                  width: 16,
                  height: 16,
                  borderRadius: 4,
                  border: 'none',
                  background: 'transparent',
                  color: '#71717A',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  cursor: 'pointer',
                  padding: 0,
                  flexShrink: 0,
                }}
              >
                <X size={10.5} strokeWidth={1.6} />
              </button>
            </div>

            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 6,
              }}
            >
              <svg
                width={matchupChartData.svgW}
                height={matchupChartData.svgH}
                viewBox={`0 0 ${matchupChartData.svgW} ${matchupChartData.svgH}`}
                style={{ display: 'block', flexShrink: 0, overflow: 'visible' }}
              >
                <defs>
                  <clipPath id="rs-mu-pos">
                    <rect x={0} y={0} width={matchupChartData.svgW} height={matchupChartData.midY} />
                  </clipPath>
                  <clipPath id="rs-mu-neg">
                    <rect
                      x={0}
                      y={matchupChartData.midY}
                      width={matchupChartData.svgW}
                      height={matchupChartData.midY}
                    />
                  </clipPath>
                </defs>
                <line
                  x1={0}
                  y1={matchupChartData.midY}
                  x2={matchupChartData.svgW}
                  y2={matchupChartData.midY}
                  stroke="rgba(255, 255, 255, 0.14)"
                  strokeDasharray="2 2"
                  strokeWidth={0.8}
                />
                {matchupChartData.areaPath ? (
                  <>
                    <path
                      d={matchupChartData.areaPath}
                      fill="rgba(16, 185, 129, 0.18)"
                      clipPath="url(#rs-mu-pos)"
                    />
                    <path
                      d={matchupChartData.areaPath}
                      fill="rgba(239, 68, 68, 0.18)"
                      clipPath="url(#rs-mu-neg)"
                    />
                    <path
                      d={matchupChartData.linePath}
                      fill="none"
                      stroke="#10B981"
                      strokeWidth={1.2}
                      clipPath="url(#rs-mu-pos)"
                    />
                    <path
                      d={matchupChartData.linePath}
                      fill="none"
                      stroke="#EF4444"
                      strokeWidth={1.2}
                      clipPath="url(#rs-mu-neg)"
                    />
                  </>
                ) : null}
                <line
                  x1={matchupChartData.playheadX}
                  y1={0}
                  x2={matchupChartData.playheadX}
                  y2={matchupChartData.svgH}
                  stroke="rgba(250, 250, 250, 0.8)"
                  strokeWidth={1}
                />
              </svg>

              <div
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 2,
                  fontFamily: MONO_FONT,
                  fontSize: 9.5,
                  fontVariantNumeric: 'tabular-nums',
                  lineHeight: 1.15,
                  flex: 1,
                  minWidth: 0,
                  textAlign: 'right',
                }}
              >
                <span
                  title="经济差"
                  style={{
                    color:
                      matchupChartData.goldDiff > 0
                        ? '#10B981'
                        : matchupChartData.goldDiff < 0
                          ? '#EF4444'
                          : '#A1A1AA',
                  fontWeight: 600,
                    whiteSpace: 'nowrap',
                  }}
                >
                  {matchupChartData.goldDiff > 0 ? '+' : ''}
                  {matchupChartData.goldDiff}g
                </span>
                <span
                  title="等级差 / 补刀差"
                  style={{ color: '#A1A1AA', fontSize: 9, whiteSpace: 'nowrap' }}
                >
                  Lv{matchupChartData.levelDiff >= 0 ? `+${matchupChartData.levelDiff}` : matchupChartData.levelDiff}{' '}
                  {matchupChartData.csDiff >= 0 ? `+${matchupChartData.csDiff}` : matchupChartData.csDiff}刀
                </span>
              </div>
            </div>
          </div>
        )
      ) : null}

      {/* Bottom-right crisp frosted action pills */}
      <div
        style={{
          position: 'absolute',
          right: 16,
          bottom: 12,
          zIndex: 5,
          display: 'flex',
          alignItems: 'center',
          gap: 8,
        }}
      >
        {onInspectFrame ? (
          <button
            type="button"
            disabled={!detail || frameAnalyzing}
            onClick={onInspectFrame}
            onMouseEnter={() => setFrameHover(true)}
            onMouseLeave={() => setFrameHover(false)}
            title="AI 解帧诊断当前画面 (F)"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              height: 30,
              padding: '0 11px',
              borderRadius: 9999,
              border:
                frameHover && detail && !frameAnalyzing
                  ? '1px solid rgba(255, 255, 255, 0.22)'
                  : frameAnalysis
                    ? '1px solid rgba(16, 185, 129, 0.36)'
                    : '1px solid rgba(255, 255, 255, 0.11)',
              background:
                frameHover && detail && !frameAnalyzing
                  ? 'rgba(30, 30, 36, 0.86)'
                  : 'rgba(20, 20, 24, 0.78)',
              backdropFilter: 'blur(18px)',
              color: detail ? '#FAFAFA' : '#52525B',
              fontSize: 12,
              fontWeight: 500,
              letterSpacing: '-0.01em',
              cursor: detail && !frameAnalyzing ? 'pointer' : 'not-allowed',
              transition: 'background 140ms ease, border-color 140ms ease, color 140ms ease',
              boxShadow: '0 6px 20px rgba(0, 0, 0, 0.32)',
              whiteSpace: 'nowrap',
            }}
          >
            {frameAnalyzing ? (
              <Loader2
                size={12.5}
                strokeWidth={1.6}
                className="rs-spin"
                style={{ color: '#10B981' }}
              />
            ) : (
              <Sparkles
                size={12.5}
                strokeWidth={1.5}
                style={{ color: frameAnalysis ? '#10B981' : '#A1A1AA' }}
              />
            )}
            <span>AI 解帧</span>
            <kbd
              style={{
                fontFamily: MONO_FONT,
                fontSize: 10,
                color: '#71717A',
              }}
            >
              F
            </kbd>
          </button>
        ) : null}

        <button
          type="button"
          disabled={!detail}
          onClick={() => onSeekDirector()}
          onMouseEnter={() => setDirectorHover(true)}
          onMouseLeave={() => setDirectorHover(false)}
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 6,
            height: 30,
            padding: '0 12px',
            borderRadius: 9999,
            border: directorHover && detail
              ? '1px solid rgba(255, 255, 255, 0.22)'
              : '1px solid rgba(255, 255, 255, 0.11)',
            background: directorHover && detail
              ? 'rgba(30, 30, 36, 0.86)'
              : 'rgba(20, 20, 24, 0.78)',
            backdropFilter: 'blur(18px)',
            color: detail ? '#FAFAFA' : '#52525B',
            fontSize: 12,
            fontWeight: 500,
            letterSpacing: '-0.01em',
            cursor: detail ? 'pointer' : 'not-allowed',
            transition: 'background 140ms ease, border-color 140ms ease, color 140ms ease',
            boxShadow: '0 6px 20px rgba(0, 0, 0, 0.32)',
            whiteSpace: 'nowrap',
          }}
        >
          <CornerDownLeft size={12.5} strokeWidth={1.6} style={{ color: '#A1A1AA' }} />
          <span>3D 慢放 0.5×</span>
        </button>
      </div>
    </section>
  );
}

export default SpatialRiftStage;
