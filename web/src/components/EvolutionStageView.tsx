import { useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import {
  ArrowLeft,
  BookmarkPlus,
  Check,
  ChevronRight,
  Loader2,
  PanelLeftOpen,
  ShieldAlert,
  Sparkles,
} from 'lucide-react';
import type {
  EvolutionDeathPoint,
  EvolutionMatchTrend,
  EvolutionRuleStat,
  EvolutionSummary,
} from '../types/contracts';
import { buildRiftTerrainCanvas, RIFT_MAX } from './riftTerrain';
import { resolveAssetUrl } from '../state/staticDemoAdapter';
import { formatClock } from '../utils/interp';

export interface EvolutionStageViewProps {
  evolution: EvolutionSummary | null;
  loading?: boolean;
  terrainMode: 'terrain' | 'wireframe';
  railOpen: boolean;
  byokConfigured: boolean;
  batchAuditing: boolean;
  batchAuditProgress?: string | null;
  onToggleRail: () => void;
  onBackToStage: () => void;
  onJumpToMoment: (matchId: string, timestampSec: number) => void;
  onSelectMatch: (matchId: string) => void;
  onBatchAudit: (matchIds: string[]) => void;
  onOpenSettings: () => void;
  onSavePracticeRule?: (rule: {
    title: string;
    content: string;
    scope: string;
  }) => Promise<unknown> | void;
}

type PhaseFilter = 'all' | 'early' | 'late';
type SideFilter = 'all' | 'blue' | 'red';

interface HoveredDeathState {
  death: EvolutionDeathPoint;
  px: number;
  py: number;
}

interface HoveredTrendState {
  trend: EvolutionMatchTrend;
  xPct: number;
  yPct: number;
}

interface TerrainCache {
  key: string;
  canvas: HTMLCanvasElement;
}

const EARLY_CUTOFF_SEC = 840;
const HIT_RADIUS_PX = 14;
const BATCH_AUDIT_CAP = 5;

function formatSignedGold(value: number): string {
  const rounded = Math.round(value);
  if (rounded > 0) return `+${rounded}g`;
  if (rounded < 0) return `${rounded}g`;
  return '0g';
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v));
}

function normalizeSide(side: string): 'blue' | 'red' | 'other' {
  const lower = side.toLowerCase();
  if (lower === 'blue') return 'blue';
  if (lower === 'red') return 'red';
  return 'other';
}

interface HeatmapCanvasPaneProps {
  deaths: EvolutionDeathPoint[];
  threshold: number;
  terrainMode: 'terrain' | 'wireframe';
  onJumpToMoment: (matchId: string, timestampSec: number) => void;
}

function HeatmapCanvasPane({
  deaths,
  threshold,
  terrainMode,
  onJumpToMoment,
}: HeatmapCanvasPaneProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const terrainCacheRef = useRef<TerrainCache | null>(null);
  const mapImgRef = useRef<HTMLImageElement | null>(null);

  const [size, setSize] = useState<{ w: number; h: number }>({ w: 0, h: 0 });
  const [mapLoaded, setMapLoaded] = useState(false);
  const [hovered, setHovered] = useState<HoveredDeathState | null>(null);

  useEffect(() => {
    const img = new Image();
    let cancelled = false;
    img.onload = () => {
      if (cancelled) return;
      mapImgRef.current = img;
      setMapLoaded(true);
    };
    img.onerror = () => {
      if (cancelled) return;
      mapImgRef.current = null;
      setMapLoaded(false);
    };
    img.src = resolveAssetUrl('/api/assets/map/rift.png');
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const rect = el.getBoundingClientRect();
      setSize({ w: rect.width, h: rect.height });
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const boardSize = useMemo(() => {
    if (size.w <= 0 || size.h <= 0) return 0;
    return Math.max(180, Math.floor(Math.min(size.w - 32, size.h - 60)));
  }, [size.w, size.h]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || boardSize <= 0) return;

    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const targetW = Math.round(boardSize * dpr);
    const targetH = Math.round(boardSize * dpr);
    if (canvas.width !== targetW || canvas.height !== targetH) {
      canvas.width = targetW;
      canvas.height = targetH;
    }

    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const cacheKey = `${boardSize}|${dpr}|${terrainMode}|${mapLoaded ? 1 : 0}`;
    if (!terrainCacheRef.current || terrainCacheRef.current.key !== cacheKey) {
      terrainCacheRef.current = {
        key: cacheKey,
        canvas: buildRiftTerrainCanvas(boardSize, dpr, {
          mode: terrainMode,
          mapImage: mapImgRef.current,
        }),
      };
    }

    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, targetW, targetH);
    ctx.drawImage(terrainCacheRef.current.canvas, 0, 0);

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const wx = (x: number) => (clamp(x, 0, RIFT_MAX) / RIFT_MAX) * boardSize;
    const wy = (y: number) => (1 - clamp(y, 0, RIFT_MAX) / RIFT_MAX) * boardSize;

    // Pass 1: soft radial heat density blobs beneath markers
    const blobRadius = Math.max(20, boardSize * 0.068);
    ctx.save();
    for (let i = 0; i < deaths.length; i += 1) {
      const d = deaths[i];
      const cx = wx(d.x);
      const cy = wy(d.y);
      const isHighGold = d.unspentGold >= threshold;
      const grad = ctx.createRadialGradient(cx, cy, 0, cx, cy, blobRadius);
      if (isHighGold) {
        grad.addColorStop(0, 'rgba(245, 158, 11, 0.30)');
        grad.addColorStop(0.45, 'rgba(239, 68, 68, 0.16)');
        grad.addColorStop(1, 'rgba(239, 68, 68, 0)');
      } else {
        grad.addColorStop(0, 'rgba(239, 68, 68, 0.24)');
        grad.addColorStop(0.5, 'rgba(239, 68, 68, 0.09)');
        grad.addColorStop(1, 'rgba(239, 68, 68, 0)');
      }
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(cx, cy, blobRadius, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.restore();

    // Pass 2: crisp interactive markers
    const hoveredDeath = hovered?.death ?? null;
    for (let i = 0; i < deaths.length; i += 1) {
      const d = deaths[i];
      const cx = wx(d.x);
      const cy = wy(d.y);
      const isHighGold = d.unspentGold >= threshold;
      const isHovered = hoveredDeath === d;
      const coreR = isHovered ? 5.6 : isHighGold ? 4.3 : 3.9;

      if (isHighGold) {
        const haloR = isHovered ? 13 : 10.5;
        ctx.beginPath();
        ctx.arc(cx, cy, haloR, 0, Math.PI * 2);
        ctx.fillStyle = isHovered
          ? 'rgba(245, 158, 11, 0.24)'
          : 'rgba(245, 158, 11, 0.14)';
        ctx.fill();

        ctx.beginPath();
        ctx.arc(cx, cy, isHovered ? 9 : 7.5, 0, Math.PI * 2);
        ctx.strokeStyle = '#F59E0B';
        ctx.lineWidth = isHovered ? 1.8 : 1.35;
        ctx.stroke();
      }

      ctx.beginPath();
      ctx.arc(cx, cy, coreR, 0, Math.PI * 2);
      ctx.fillStyle = '#EF4444';
      ctx.fill();
      ctx.strokeStyle = '#09090B';
      ctx.lineWidth = 1.5;
      ctx.stroke();

      if (isHovered) {
        ctx.beginPath();
        ctx.arc(cx, cy, isHighGold ? 12.2 : 8.5, 0, Math.PI * 2);
        ctx.strokeStyle = 'rgba(250, 250, 250, 0.88)';
        ctx.lineWidth = 1.25;
        ctx.stroke();
      }
    }
  }, [boardSize, deaths, hovered, mapLoaded, terrainMode, threshold]);

  useEffect(() => {
    setHovered(null);
  }, [deaths]);

  const findHit = (clientX: number, clientY: number): HoveredDeathState | null => {
    const canvas = canvasRef.current;
    if (!canvas || boardSize <= 0 || deaths.length === 0) return null;
    const rect = canvas.getBoundingClientRect();
    const mx = clientX - rect.left;
    const my = clientY - rect.top;

    let best: EvolutionDeathPoint | null = null;
    let bestDist = HIT_RADIUS_PX;
    let bestPx = 0;
    let bestPy = 0;

    for (let i = 0; i < deaths.length; i += 1) {
      const d = deaths[i];
      const px = (clamp(d.x, 0, RIFT_MAX) / RIFT_MAX) * boardSize;
      const py = (1 - clamp(d.y, 0, RIFT_MAX) / RIFT_MAX) * boardSize;
      const dist = Math.hypot(mx - px, my - py);
      const isBetter =
        dist <= bestDist &&
        (best === null ||
          dist < bestDist - 1.5 ||
          (Math.abs(dist - bestDist) <= 1.5 && d.unspentGold > best.unspentGold));
      if (isBetter) {
        best = d;
        bestDist = dist;
        bestPx = px;
        bestPy = py;
      }
    }

    return best ? { death: best, px: bestPx, py: bestPy } : null;
  };

  const handleMouseMove = (e: MouseEvent<HTMLCanvasElement>) => {
    const hit = findHit(e.clientX, e.clientY);
    setHovered(hit);
  };

  const handleClick = (e: MouseEvent<HTMLCanvasElement>) => {
    const hit = findHit(e.clientX, e.clientY);
    if (hit) {
      onJumpToMoment(hit.death.matchId, hit.death.timestampSec);
    }
  };

  const tooltipLeft = hovered
    ? clamp(hovered.px + 12, 8, Math.max(8, boardSize - 238))
    : 0;
  const tooltipTop = hovered
    ? hovered.py > 74
      ? hovered.py - 56
      : hovered.py + 14
    : 0;

  return (
    <div
      ref={containerRef}
      style={{
        position: 'relative',
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        minWidth: 0,
        minHeight: 0,
        height: '100%',
        padding: '14px 16px 40px',
        overflow: 'hidden',
        background: 'var(--bg-canvas)',
      }}
    >
      <div
        style={{
          position: 'relative',
          width: boardSize,
          height: boardSize,
          flexShrink: 0,
        }}
      >
        {boardSize > 0 && (
          <canvas
            ref={canvasRef}
            onMouseMove={handleMouseMove}
            onMouseLeave={() => setHovered(null)}
            onClick={handleClick}
            style={{
              display: 'block',
              width: boardSize,
              height: boardSize,
              cursor: hovered ? 'pointer' : 'crosshair',
              borderRadius: Math.round(boardSize * 0.024),
            }}
          />
        )}

        {deaths.length === 0 && (
          <div
            style={{
              position: 'absolute',
              inset: 0,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              pointerEvents: 'none',
            }}
          >
            <div
              style={{
                padding: '7px 12px',
                borderRadius: 'var(--radius-full)',
                background: 'var(--bg-glass)',
                border: '1px solid var(--hairline)',
                fontSize: 12,
                color: 'var(--text-secondary)',
                backdropFilter: 'blur(14px)',
                WebkitBackdropFilter: 'blur(14px)',
              }}
            >
              当前筛选条件下暂无阵亡坐标
            </div>
          </div>
        )}

        {hovered && (
          <div
            style={{
              position: 'absolute',
              left: tooltipLeft,
              top: tooltipTop,
              zIndex: 6,
              minWidth: 196,
              maxWidth: 236,
              padding: '7px 10px',
              borderRadius: 'var(--radius-md)',
              background: 'var(--bg-glass-strong)',
              backdropFilter: 'blur(18px)',
              WebkitBackdropFilter: 'blur(18px)',
              border: '1px solid var(--hairline-strong)',
              boxShadow: 'var(--shadow-float)',
              pointerEvents: 'none',
            }}
          >
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 6,
                fontSize: 11.5,
                color: 'var(--text-primary)',
                fontWeight: 500,
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              <span className="mono" style={{ color: 'var(--text-secondary)' }}>
                [{formatClock(hovered.death.timestampSec)}]
              </span>
              <span>
                {hovered.death.championCn} vs {hovered.death.opponentChampionCn}
              </span>
            </div>
            <div
              className="tabular-nums"
              style={{
                marginTop: 2,
                fontSize: 11,
                color:
                  hovered.death.unspentGold >= threshold
                    ? 'var(--accent-amber)'
                    : 'var(--text-secondary)',
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              未花 {hovered.death.unspentGold}g
              {hovered.death.killerChampionCn
                ? ` · 击杀者 ${hovered.death.killerChampionCn}`
                : ''}
            </div>
          </div>
        )}
      </div>

      {/* Bottom micro-legend strip */}
      <div
        style={{
          position: 'absolute',
          left: 16,
          right: 16,
          bottom: 10,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
          height: 22,
          fontSize: 11,
          color: 'var(--text-muted)',
          pointerEvents: 'none',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 14, minWidth: 0 }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <span
              style={{
                width: 7,
                height: 7,
                borderRadius: 'var(--radius-full)',
                background: 'var(--accent-red)',
                flexShrink: 0,
              }}
            />
            <span>阵亡坐标</span>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <span
              style={{
                width: 9,
                height: 9,
                borderRadius: 'var(--radius-full)',
                background: 'var(--accent-red)',
                boxShadow: '0 0 0 2px var(--accent-amber)',
                flexShrink: 0,
              }}
            />
            <span style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
              怀璧阵亡 (≥ {threshold}g) · 点击穿回现场
            </span>
          </span>
        </div>
        <span className="tabular-nums" style={{ flexShrink: 0 }}>
          共 {deaths.length} 次阵亡
        </span>
      </div>
    </div>
  );
}

interface GoldDiffSparklineProps {
  trends: EvolutionMatchTrend[];
  onSelectMatch: (matchId: string) => void;
}

function GoldDiffSparkline({ trends, onSelectMatch }: GoldDiffSparklineProps) {
  const [hovered, setHovered] = useState<HoveredTrendState | null>(null);

  const chart = useMemo(() => {
    const ordered = [...trends].sort((a, b) => a.timestampMs - b.timestampMs);
    const width = 320;
    const height = 84;
    const padX = 12;
    const padY = 12;
    const innerW = width - padX * 2;
    const innerH = height - padY * 2;

    const maxAbs = Math.max(
      1000,
      ...ordered.map((t) => Math.abs(t.goldDiff14 || 0)),
    );
    const yFor = (val: number) =>
      padY + ((maxAbs - clamp(val, -maxAbs, maxAbs)) / (maxAbs * 2)) * innerH;
    const zeroY = yFor(0);

    const pts = ordered.map((t, idx) => {
      const x =
        ordered.length === 1
          ? width / 2
          : padX + (idx / (ordered.length - 1)) * innerW;
      const y = yFor(t.goldDiff14 || 0);
      return {
        trend: t,
        x,
        y,
        xPct: (x / width) * 100,
        yPct: (y / height) * 100,
      };
    });

    const polyline = pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ');
    return { width, height, padX, zeroY, maxAbs, pts, polyline };
  }, [trends]);

  if (chart.pts.length === 0) {
    return (
      <div
        style={{
          height: 84,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          borderRadius: 'var(--radius-sm)',
          border: '1px dashed var(--hairline)',
          fontSize: 11,
          color: 'var(--text-muted)',
        }}
      >
        暂无符合筛选的对局趋势
      </div>
    );
  }

  return (
    <div style={{ position: 'relative', width: '100%' }}>
      <svg
        viewBox={`0 0 ${chart.width} ${chart.height}`}
        style={{
          display: 'block',
          width: '100%',
          height: 84,
          overflow: 'visible',
        }}
        onMouseLeave={() => setHovered(null)}
      >
        {/* Zero baseline */}
        <line
          x1={chart.padX}
          y1={chart.zeroY}
          x2={chart.width - chart.padX}
          y2={chart.zeroY}
          stroke="rgba(255, 255, 255, 0.16)"
          strokeWidth={1}
          strokeDasharray="3 3"
        />
        <text
          x={chart.width - chart.padX}
          y={chart.zeroY - 4}
          textAnchor="end"
          fontSize={9}
          fill="rgba(161, 161, 170, 0.55)"
          fontFamily="var(--font-mono)"
        >
          0g
        </text>
        <text
          x={chart.padX}
          y={10}
          textAnchor="start"
          fontSize={8.5}
          fill="rgba(161, 161, 170, 0.45)"
          fontFamily="var(--font-mono)"
        >
          +{chart.maxAbs}g
        </text>
        <text
          x={chart.padX}
          y={chart.height - 2}
          textAnchor="start"
          fontSize={8.5}
          fill="rgba(161, 161, 170, 0.45)"
          fontFamily="var(--font-mono)"
        >
          -{chart.maxAbs}g
        </text>

        {/* Trend polyline */}
        {chart.pts.length > 1 && (
          <polyline
            fill="none"
            stroke="rgba(255, 255, 255, 0.28)"
            strokeWidth={1.35}
            strokeLinejoin="round"
            strokeLinecap="round"
            points={chart.polyline}
          />
        )}

        {/* Clickable match nodes */}
        {chart.pts.map((p) => {
          const isHovered = hovered?.trend.matchId === p.trend.matchId;
          const color = p.trend.goldDiff14 >= 0 ? '#10B981' : '#EF4444';
          return (
            <g
              key={p.trend.matchId}
              style={{ cursor: 'pointer' }}
              onMouseEnter={() =>
                setHovered({ trend: p.trend, xPct: p.xPct, yPct: p.yPct })
              }
              onClick={() => onSelectMatch(p.trend.matchId)}
            >
              <circle cx={p.x} cy={p.y} r={9} fill="transparent" />
              <circle
                cx={p.x}
                cy={p.y}
                r={isHovered ? 4.4 : 3.2}
                fill={color}
                stroke={isHovered ? '#FAFAFA' : '#101013'}
                strokeWidth={1.4}
              />
            </g>
          );
        })}
      </svg>

      {hovered && (
        <div
          style={{
            position: 'absolute',
            left: `${clamp(hovered.xPct, 18, 82)}%`,
            top: hovered.yPct > 55 ? 2 : 52,
            transform: 'translateX(-50%)',
            zIndex: 5,
            padding: '4px 8px',
            borderRadius: 'var(--radius-sm)',
            background: 'var(--bg-glass-strong)',
            border: '1px solid var(--hairline-strong)',
            boxShadow: 'var(--shadow-float)',
            fontSize: 10.5,
            color: 'var(--text-primary)',
            whiteSpace: 'nowrap',
            pointerEvents: 'none',
          }}
        >
          <span style={{ fontWeight: 560 }}>{hovered.trend.championCn}</span>{' '}
          <span className="mono" style={{ color: 'var(--text-secondary)' }}>
            {hovered.trend.kills}/{hovered.trend.deaths}/{hovered.trend.assists}
          </span>{' '}
          <span
            style={{
              color: hovered.trend.win ? 'var(--accent-emerald)' : 'var(--accent-red)',
            }}
          >
            {hovered.trend.win ? '胜' : '负'}
          </span>{' '}
          <span
            className="mono"
            style={{
              color:
                hovered.trend.goldDiff14 >= 0
                  ? 'var(--accent-emerald)'
                  : 'var(--accent-red)',
            }}
          >
            GD@14 {formatSignedGold(hovered.trend.goldDiff14)}
          </span>
        </div>
      )}
    </div>
  );
}

interface RuleStatItemProps {
  rule: EvolutionRuleStat;
  onJumpToMoment: (matchId: string, timestampSec: number) => void;
}

function RuleStatItem({ rule, onJumpToMoment }: RuleStatItemProps) {
  const hasEval = rule.evaluatedCount > 0;
  const recent = rule.recentOutcomes.slice(-10);
  const violations = rule.recentViolations.slice(0, 3);
  const rate = clamp(Math.round(rule.violationRatePct), 0, 100);

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 6,
        padding: '9px 10px',
        borderRadius: 'var(--radius-md)',
        background: 'rgba(255, 255, 255, 0.02)',
        border: '1px solid var(--hairline-subtle)',
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
        }}
      >
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            minWidth: 0,
            flex: 1,
          }}
        >
          <span
            style={{
              fontSize: 12,
              fontWeight: 540,
              color: rule.enabled ? 'var(--text-primary)' : 'var(--text-muted)',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            {rule.title}
          </span>
          <span
            style={{
              fontSize: 10,
              color: 'var(--text-secondary)',
              padding: '1px 5px',
              borderRadius: 'var(--radius-xs)',
              border: '1px solid var(--hairline)',
              background: 'rgba(255, 255, 255, 0.03)',
              flexShrink: 0,
            }}
          >
            {rule.scope || '全局'}
          </span>
        </div>

        <span
          className="mono"
          style={{
            fontSize: 10.5,
            color:
              !hasEval
                ? 'var(--text-muted)'
                : rule.failCount > 0
                  ? 'var(--accent-red)'
                  : 'var(--accent-emerald)',
            flexShrink: 0,
          }}
        >
          {hasEval ? `违纪 ${rule.failCount}/${rule.evaluatedCount}` : '未评估'}
        </span>
      </div>

      {/* Violation rate bar + 10-dot compliance sequence */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 7, flex: 1, minWidth: 0 }}>
          <div
            style={{
              flex: 1,
              height: 4,
              borderRadius: 'var(--radius-full)',
              background: 'rgba(255, 255, 255, 0.07)',
              overflow: 'hidden',
            }}
          >
            <div
              style={{
                width: `${hasEval ? rate : 0}%`,
                height: '100%',
                borderRadius: 'var(--radius-full)',
                background:
                  rate >= 50
                    ? 'var(--accent-red)'
                    : rate > 0
                      ? 'rgba(239, 68, 68, 0.72)'
                      : 'var(--accent-emerald)',
                transition: 'width 200ms var(--ease-out)',
              }}
            />
          </div>
          <span
            className="mono"
            style={{
              fontSize: 10,
              color: 'var(--text-muted)',
              minWidth: 28,
              textAlign: 'right',
            }}
          >
            {hasEval ? `${rate}%` : '—'}
          </span>
        </div>

        {recent.length > 0 && (
          <div className="spark-dots" aria-label="近期执行结果">
            {recent.map((passed, idx) => (
              <span
                key={`${rule.ruleId}-dot-${idx}`}
                className={`spark-dot ${passed ? 'pass' : 'fail'}`}
                title={passed ? '合规' : '违纪'}
              />
            ))}
          </div>
        )}
      </div>

      {/* Clickable recent violation timestamps */}
      {violations.length > 0 && (
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
            marginTop: 2,
            paddingTop: 5,
            borderTop: '1px solid var(--hairline-subtle)',
          }}
        >
          {violations.map((v, idx) => (
            <button
              key={`${rule.ruleId}-${v.matchId}-${v.timestampSec}-${idx}`}
              type="button"
              onClick={() => onJumpToMoment(v.matchId, v.timestampSec)}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 6,
                width: '100%',
                padding: '3px 5px',
                borderRadius: 'var(--radius-xs)',
                textAlign: 'left',
                fontSize: 11,
                color: 'var(--text-secondary)',
                transition: 'background-color var(--t-fast) var(--ease-out), color var(--t-fast) var(--ease-out)',
              }}
              onMouseEnter={(e) => {
                e.currentTarget.style.backgroundColor = 'var(--bg-hover)';
                e.currentTarget.style.color = 'var(--text-primary)';
              }}
              onMouseLeave={(e) => {
                e.currentTarget.style.backgroundColor = 'transparent';
                e.currentTarget.style.color = 'var(--text-secondary)';
              }}
            >
              <span className="mono" style={{ color: 'var(--accent-red)', flexShrink: 0 }}>
                [{formatClock(v.timestampSec)}]
              </span>
              <span
                style={{
                  minWidth: 0,
                  flex: 1,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {v.championCn} · {v.verdictCn}
              </span>
              <ChevronRight
                size={12}
                strokeWidth={1.5}
                style={{ color: 'var(--text-muted)', flexShrink: 0 }}
              />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export function EvolutionStageView({
  evolution,
  loading = false,
  terrainMode,
  railOpen,
  byokConfigured,
  batchAuditing,
  batchAuditProgress,
  onToggleRail,
  onBackToStage,
  onJumpToMoment,
  onSelectMatch,
  onBatchAudit,
  onOpenSettings,
  onSavePracticeRule,
}: EvolutionStageViewProps) {
  const [phaseFilter, setPhaseFilter] = useState<PhaseFilter>('all');
  const [sideFilter, setSideFilter] = useState<SideFilter>('all');
  const [champFilter, setChampFilter] = useState<string>('all');
  const [confirmBatch, setConfirmBatch] = useState(false);
  const [showByokHint, setShowByokHint] = useState(false);
  const [savingPracticeRule, setSavingPracticeRule] = useState(false);
  const [savedBriefKey, setSavedBriefKey] = useState<string | null>(null);

  const unauditedMatchIds = evolution?.unauditedMatchIds ?? [];
  const batchTargets = unauditedMatchIds.slice(0, BATCH_AUDIT_CAP);

  useEffect(() => {
    if (batchAuditing || unauditedMatchIds.length === 0) {
      setConfirmBatch(false);
      setShowByokHint(false);
    }
  }, [batchAuditing, unauditedMatchIds.length]);

  const championOptions = useMemo(() => {
    const counts = new Map<string, { key: string; cn: string; count: number }>();
    for (const t of evolution?.trends ?? []) {
      const existing = counts.get(t.championKey);
      if (existing) {
        existing.count += 1;
      } else {
        counts.set(t.championKey, { key: t.championKey, cn: t.championCn, count: 1 });
      }
    }
    return [...counts.values()].sort((a, b) => b.count - a.count || a.cn.localeCompare(b.cn));
  }, [evolution?.trends]);

  useEffect(() => {
    if (champFilter !== 'all' && !championOptions.some((c) => c.key === champFilter)) {
      setChampFilter('all');
    }
  }, [champFilter, championOptions]);

  const filteredDeaths = useMemo(() => {
    const list = evolution?.deaths ?? [];
    return list.filter((d) => {
      if (phaseFilter === 'early' && d.timestampSec > EARLY_CUTOFF_SEC) return false;
      if (phaseFilter === 'late' && d.timestampSec <= EARLY_CUTOFF_SEC) return false;
      if (sideFilter !== 'all' && normalizeSide(d.side) !== sideFilter) return false;
      if (champFilter !== 'all' && d.championKey !== champFilter) return false;
      return true;
    });
  }, [evolution?.deaths, phaseFilter, sideFilter, champFilter]);

  const filteredTrends = useMemo(() => {
    const list = evolution?.trends ?? [];
    return list.filter((t) => {
      if (sideFilter !== 'all' && normalizeSide(t.side) !== sideFilter) return false;
      if (champFilter !== 'all' && t.championKey !== champFilter) return false;
      return true;
    });
  }, [evolution?.trends, sideFilter, champFilter]);

  const threshold = evolution?.unspentGoldThreshold ?? 1200;

  const metrics = useMemo(() => {
    const total = filteredTrends.length;
    const wins = filteredTrends.filter((t) => t.win).length;
    const losses = total - wins;
    const winRatePct = total > 0 ? Math.round((wins / total) * 100) : 0;
    const avgGd14 =
      total > 0
        ? Math.round(filteredTrends.reduce((acc, t) => acc + (t.goldDiff14 || 0), 0) / total)
        : 0;
    const highGoldDeaths = filteredDeaths.filter((d) => d.unspentGold >= threshold).length;
    const highGoldRatio =
      filteredDeaths.length > 0
        ? Math.round((highGoldDeaths / filteredDeaths.length) * 100)
        : 0;
    return { wins, losses, winRatePct, avgGd14, highGoldDeaths, highGoldRatio };
  }, [filteredDeaths, filteredTrends, threshold]);

  const ruleStats = evolution?.ruleStats ?? [];
  const totalRuleEvaluations = useMemo(
    () => ruleStats.reduce((sum, r) => sum + r.evaluatedCount, 0),
    [ruleStats],
  );

  const handleBatchClick = () => {
    if (!byokConfigured) {
      setConfirmBatch(false);
      setShowByokHint(true);
      return;
    }
    setShowByokHint(false);
    setConfirmBatch((prev) => !prev);
  };

  const handleConfirmBatch = () => {
    setConfirmBatch(false);
    if (batchTargets.length > 0) {
      onBatchAudit(batchTargets);
    }
  };

  const practiceBrief = evolution?.practiceBrief ?? null;
  const practiceBriefKey = practiceBrief
    ? `${practiceBrief.headlineCn}|${practiceBrief.actionCn}|${practiceBrief.focusScope}`
    : '';
  const isPracticeRuleSaved = Boolean(practiceBriefKey) && savedBriefKey === practiceBriefKey;
  const practiceAccentColor =
    practiceBrief?.severity === 'high'
      ? '#F59E0B'
      : practiceBrief?.severity === 'medium'
        ? '#A1A1AA'
        : '#10B981';

  const handleSavePracticeRule = async () => {
    if (!practiceBrief || !onSavePracticeRule || savingPracticeRule || isPracticeRuleSaved) {
      return;
    }
    setSavingPracticeRule(true);
    try {
      const res = await onSavePracticeRule({
        title: practiceBrief.headlineCn,
        content: practiceBrief.actionCn,
        scope: practiceBrief.focusScope,
      });
      if (res !== false && res !== null) {
        setSavedBriefKey(practiceBriefKey);
      }
    } catch {
      // Keep button actionable without popup interruption
    } finally {
      setSavingPracticeRule(false);
    }
  };

  const sourceLabel = evolution?.sourceMode === 'sandbox' ? '沙盒演示' : '实机归档';

  return (
    <section
      aria-label="跨对局个人进化画像"
      style={{
        gridArea: '1 / 2 / -1 / 3',
        position: 'relative',
        display: 'flex',
        flexDirection: 'column',
        minWidth: 0,
        minHeight: 0,
        height: '100%',
        overflow: 'hidden',
        background: 'var(--bg-canvas)',
      }}
    >
      {/* Top bar (44px, hairline bottom) */}
      <header
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          height: 44,
          padding: '0 12px',
          borderBottom: '1px solid var(--hairline)',
          background: 'var(--bg-surface)',
          flexShrink: 0,
          overflow: 'hidden',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flexShrink: 1 }}>
          {!railOpen && (
            <button
              type="button"
              className="btn-icon"
              onClick={onToggleRail}
              title="展开对局栏 ([)"
              aria-label="展开对局栏"
              style={{ flexShrink: 0 }}
            >
              <PanelLeftOpen size={14} strokeWidth={1.5} />
            </button>
          )}
          <span
            style={{
              fontSize: 12.5,
              fontWeight: 560,
              color: 'var(--text-primary)',
              letterSpacing: '-0.01em',
              whiteSpace: 'nowrap',
              flexShrink: 0,
            }}
          >
            跨对局个人进化画像
          </span>
          {evolution && (
            <span
              className="tabular-nums"
              style={{
                fontSize: 10.5,
                color: 'var(--text-secondary)',
                padding: '2px 7px',
                borderRadius: 'var(--radius-full)',
                border: '1px solid var(--hairline)',
                background: 'rgba(255, 255, 255, 0.03)',
                whiteSpace: 'nowrap',
                flexShrink: 0,
              }}
            >
              近 {evolution.totalMatches} 场 · {sourceLabel}
            </span>
          )}
          {evolution && evolution.pendingHydrationCount > 0 && (
            <span
              className="tabular-nums"
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                fontSize: 10.5,
                color: 'var(--accent-amber)',
                padding: '2px 7px',
                borderRadius: 'var(--radius-full)',
                border: '1px solid rgba(245, 158, 11, 0.28)',
                background: 'var(--accent-amber-soft)',
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                minWidth: 0,
              }}
            >
              <Loader2 size={10} strokeWidth={1.5} className="rs-spin" style={{ flexShrink: 0 }} />
              <span>后台预热时间轴中 · 剩 {evolution.pendingHydrationCount} 场</span>
            </span>
          )}
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
          {/* Phase segmented control */}
          <div className="segmented" role="group" aria-label="对局阶段筛选">
            {(
              [
                { id: 'all', label: '全场' },
                { id: 'early', label: '对线期 0-14m' },
                { id: 'late', label: '中后期 14m+' },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                className={`segmented-item ${phaseFilter === opt.id ? 'active' : ''}`}
                style={{ height: 22, padding: '0 7px', fontSize: 11, whiteSpace: 'nowrap' }}
                onClick={() => setPhaseFilter(opt.id)}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {/* Side segmented control */}
          <div className="segmented" role="group" aria-label="阵营筛选">
            {(
              [
                { id: 'all', label: '全部' },
                { id: 'blue', label: '蓝方' },
                { id: 'red', label: '红方' },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                className={`segmented-item ${sideFilter === opt.id ? 'active' : ''}`}
                style={{ height: 22, padding: '0 7px', fontSize: 11, whiteSpace: 'nowrap' }}
                onClick={() => setSideFilter(opt.id)}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {/* Champion select pill */}
          <select
            aria-label="英雄筛选"
            className="rs-select"
            value={champFilter}
            onChange={(e) => setChampFilter(e.target.value)}
            style={{
              width: 'auto',
              maxWidth: 112,
              height: 26,
              padding: '0 8px',
              fontSize: 11,
              borderRadius: 'var(--radius-sm)',
              background: 'rgba(255, 255, 255, 0.04)',
              borderColor: 'var(--hairline)',
              flexShrink: 0,
            }}
          >
            <option value="all">全部英雄</option>
            {championOptions.map((c) => (
              <option key={c.key} value={c.key}>
                {c.cn} ({c.count})
              </option>
            ))}
          </select>

          <button
            type="button"
            className="btn-hairline"
            onClick={onBackToStage}
            style={{ height: 26, padding: '0 8px', gap: 5, flexShrink: 0 }}
          >
            <ArrowLeft size={12} strokeWidth={1.5} />
            <span>返回单局沙盘</span>
            <kbd className="kbd" style={{ height: 15, minWidth: 15, fontSize: 9.5 }}>
              G
            </kbd>
          </button>
        </div>
      </header>

      {/* Main split body */}
      {loading && !evolution ? (
        <div
          style={{
            flex: 1,
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 10,
            color: 'var(--text-secondary)',
          }}
        >
          <Loader2 size={18} strokeWidth={1.5} className="rs-spin" />
          <span style={{ fontSize: 12 }}>正在聚合跨对局进化画像…</span>
        </div>
      ) : (
        <div
          style={{
            flex: 1,
            minHeight: 0,
            display: 'grid',
            gridTemplateColumns: 'minmax(0, 1fr) minmax(330px, 388px)',
            overflow: 'hidden',
          }}
        >
          {/* Left column: Spatial Death & Gold-Leak Heatmap Canvas */}
          <HeatmapCanvasPane
            deaths={filteredDeaths}
            threshold={threshold}
            terrainMode={terrainMode}
            onJumpToMoment={onJumpToMoment}
          />

          {/* Right column: Practice Brief, Metrics, GD@14 Sparkline & Rule Violations */}
          <aside
            className="rs-scroll"
            style={{
              borderLeft: '1px solid var(--hairline)',
              background: 'var(--bg-surface)',
              padding: 14,
              display: 'flex',
              flexDirection: 'column',
              gap: 12,
              minHeight: 0,
            }}
          >
            {/* Static Deliberate Practice Brief Card */}
            {practiceBrief && (
              <div
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 6,
                  padding: '11px 12px',
                  borderRadius: 'var(--radius-lg)',
                  border: '1px solid var(--hairline)',
                  borderLeft: `2.5px solid ${practiceAccentColor}`,
                  background: '#121216',
                  flexShrink: 0,
                }}
              >
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 8,
                  }}
                >
                  <span
                    style={{
                      fontSize: 10.5,
                      fontWeight: 560,
                      letterSpacing: '0.02em',
                      color:
                        practiceBrief.severity === 'high'
                          ? '#F59E0B'
                          : practiceBrief.severity === 'calm'
                            ? '#10B981'
                            : 'var(--text-secondary)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    下局唯一课题 · {practiceBrief.focusScope || '全局'}
                  </span>

                  <button
                    type="button"
                    className="btn-hairline"
                    disabled={!onSavePracticeRule || savingPracticeRule || isPracticeRuleSaved}
                    onClick={() => void handleSavePracticeRule()}
                    style={{
                      height: 22,
                      padding: '0 7px',
                      gap: 4,
                      fontSize: 10.5,
                      flexShrink: 0,
                      color: isPracticeRuleSaved ? 'var(--accent-emerald)' : 'var(--text-primary)',
                      borderColor: isPracticeRuleSaved
                        ? 'rgba(16, 185, 129, 0.34)'
                        : 'var(--hairline-strong)',
                      background: isPracticeRuleSaved
                        ? 'rgba(16, 185, 129, 0.1)'
                        : 'rgba(255, 255, 255, 0.04)',
                    }}
                  >
                    {savingPracticeRule ? (
                      <Loader2 size={11} strokeWidth={1.5} className="rs-spin" />
                    ) : isPracticeRuleSaved ? (
                      <Check size={11} strokeWidth={1.75} />
                    ) : (
                      <BookmarkPlus size={11} strokeWidth={1.5} />
                    )}
                    <span>{isPracticeRuleSaved ? '已存入' : '存入信条'}</span>
                  </button>
                </div>

                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 620,
                    color: 'var(--text-primary)',
                    lineHeight: 1.35,
                    letterSpacing: '-0.01em',
                  }}
                >
                  {practiceBrief.headlineCn}
                </div>

                <div
                  style={{
                    fontSize: 11.5,
                    color: 'var(--text-secondary)',
                    lineHeight: 1.45,
                  }}
                >
                  {practiceBrief.actionCn}
                </div>

                <div
                  className="tabular-nums"
                  style={{
                    fontSize: 10.5,
                    color: 'var(--text-muted)',
                    lineHeight: 1.35,
                  }}
                >
                  {practiceBrief.evidenceCn}
                </div>
              </div>
            )}

            {/* Card 1: 核心体征与 14m 经济差 */}
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
                padding: 12,
                borderRadius: 'var(--radius-lg)',
                border: '1px solid var(--hairline)',
                background: 'var(--bg-canvas)',
                flexShrink: 0,
              }}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                }}
              >
                <span style={{ fontSize: 12, fontWeight: 560, color: 'var(--text-primary)' }}>
                  核心体征与 14m 经济差
                </span>
                <span className="tabular-nums" style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                  {filteredTrends.length} 场
                </span>
              </div>

              {/* 3 metric tiles */}
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                  gap: 8,
                }}
              >
                <div
                  style={{
                    padding: '8px 9px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--hairline-subtle)',
                    background: 'rgba(255, 255, 255, 0.02)',
                    minWidth: 0,
                  }}
                >
                  <div style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>样本胜率</div>
                  <div
                    className="mono"
                    style={{
                      marginTop: 2,
                      fontSize: 15,
                      fontWeight: 600,
                      color: 'var(--text-primary)',
                    }}
                  >
                    {metrics.winRatePct}%
                  </div>
                  <div className="tabular-nums" style={{ fontSize: 10, color: 'var(--text-secondary)' }}>
                    {metrics.wins}胜 {metrics.losses}负
                  </div>
                </div>

                <div
                  style={{
                    padding: '8px 9px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--hairline-subtle)',
                    background: 'rgba(255, 255, 255, 0.02)',
                    minWidth: 0,
                  }}
                >
                  <div style={{ fontSize: 10.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                    平均 14m 经济差
                  </div>
                  <div
                    className="mono"
                    style={{
                      marginTop: 2,
                      fontSize: 15,
                      fontWeight: 600,
                      color:
                        filteredTrends.length === 0
                          ? 'var(--text-secondary)'
                          : metrics.avgGd14 >= 0
                            ? 'var(--accent-emerald)'
                            : 'var(--accent-red)',
                    }}
                  >
                    {filteredTrends.length > 0 ? formatSignedGold(metrics.avgGd14) : '—'}
                  </div>
                  <div style={{ fontSize: 10, color: 'var(--text-secondary)' }}>
                    {filteredTrends.length === 0
                      ? '无匹配样本'
                      : metrics.avgGd14 >= 0
                        ? '对线期领先'
                        : '对线期承压'}
                  </div>
                </div>

                <div
                  style={{
                    padding: '8px 9px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--hairline-subtle)',
                    background: 'rgba(255, 255, 255, 0.02)',
                    minWidth: 0,
                  }}
                >
                  <div style={{ fontSize: 10.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                    怀璧阵亡占比
                  </div>
                  <div
                    className="mono"
                    style={{
                      marginTop: 2,
                      fontSize: 15,
                      fontWeight: 600,
                      color:
                        metrics.highGoldDeaths > 0
                          ? 'var(--accent-amber)'
                          : 'var(--text-primary)',
                    }}
                  >
                    {metrics.highGoldRatio}%
                  </div>
                  <div className="tabular-nums" style={{ fontSize: 10, color: 'var(--text-secondary)' }}>
                    {metrics.highGoldDeaths}/{filteredDeaths.length}
                  </div>
                </div>
              </div>

              <GoldDiffSparkline trends={filteredTrends} onSelectMatch={onSelectMatch} />
            </div>

            {/* Card 2: 私人信条违纪排行 */}
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
                padding: 12,
                borderRadius: 'var(--radius-lg)',
                border: '1px solid var(--hairline)',
                background: 'var(--bg-canvas)',
              }}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 8,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <ShieldAlert
                    size={13}
                    strokeWidth={1.5}
                    style={{ color: 'var(--text-secondary)' }}
                  />
                  <span style={{ fontSize: 12, fontWeight: 560, color: 'var(--text-primary)' }}>
                    信条违纪排行
                  </span>
                </div>

                {batchAuditing ? (
                  <span
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 5,
                      fontSize: 10.5,
                      color: 'var(--text-secondary)',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    <Loader2 size={11} strokeWidth={1.5} className="rs-spin" />
                    <span>{batchAuditProgress || '正在批量审片…'}</span>
                  </span>
                ) : unauditedMatchIds.length > 0 ? (
                  <button
                    type="button"
                    className="btn-hairline"
                    onClick={handleBatchClick}
                    style={{ height: 24, padding: '0 8px', fontSize: 11 }}
                  >
                    <Sparkles size={11} strokeWidth={1.5} />
                    <span>批量补审 ({unauditedMatchIds.length})</span>
                  </button>
                ) : null}
              </div>

              {/* Inline BYOK missing prompt */}
              {showByokHint && !byokConfigured && !batchAuditing && (
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 8,
                    padding: '7px 9px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid rgba(245, 158, 11, 0.28)',
                    background: 'var(--accent-amber-soft)',
                    fontSize: 11,
                    color: 'var(--text-primary)',
                  }}
                >
                  <span>需先配置 BYOK · 打开 ⌘,</span>
                  <button
                    type="button"
                    className="btn-hairline"
                    onClick={onOpenSettings}
                    style={{ height: 22, padding: '0 7px', fontSize: 10.5 }}
                  >
                    去配置
                  </button>
                </div>
              )}

              {/* Inline batch audit confirmation */}
              {confirmBatch && byokConfigured && !batchAuditing && batchTargets.length > 0 && (
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 8,
                    padding: '7px 9px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--hairline-strong)',
                    background: 'var(--bg-elevated)',
                    fontSize: 11,
                    color: 'var(--text-primary)',
                  }}
                >
                  <span>确认调用 BYOK 补审最近 {batchTargets.length} 场？</span>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexShrink: 0 }}>
                    <button
                      type="button"
                      className="btn-hairline"
                      onClick={handleConfirmBatch}
                      style={{
                        height: 22,
                        padding: '0 7px',
                        fontSize: 10.5,
                        color: 'var(--text-primary)',
                        borderColor: 'var(--hairline-strong)',
                        background: 'rgba(255, 255, 255, 0.08)',
                      }}
                    >
                      确认
                    </button>
                    <button
                      type="button"
                      className="btn-ghost"
                      onClick={() => setConfirmBatch(false)}
                      style={{ height: 22, padding: '0 6px', fontSize: 10.5 }}
                    >
                      取消
                    </button>
                  </div>
                </div>
              )}

              {ruleStats.length === 0 || totalRuleEvaluations === 0 ? (
                <div
                  style={{
                    padding: '14px 10px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px dashed var(--hairline)',
                    fontSize: 11.5,
                    color: 'var(--text-muted)',
                    textAlign: 'center',
                    lineHeight: 1.55,
                  }}
                >
                  暂无审片记录，点击上方「批量补审」或在单局按{' '}
                  <kbd className="kbd" style={{ height: 15, minWidth: 15, fontSize: 9.5 }}>
                    R
                  </kbd>{' '}
                  执行审片
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  {ruleStats.map((rule) => (
                    <RuleStatItem
                      key={rule.ruleId}
                      rule={rule}
                      onJumpToMoment={onJumpToMoment}
                    />
                  ))}
                </div>
              )}
            </div>
          </aside>
        </div>
      )}
    </section>
  );
}
