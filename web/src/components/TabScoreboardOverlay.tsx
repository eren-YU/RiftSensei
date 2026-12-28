import { useEffect, useMemo } from 'react';
import { Bug, Castle, Coins, Crown, Flame } from 'lucide-react';
import type { MatchDetail, ParticipantInfo } from '../types/contracts';
import { resolveAssetUrl } from '../state/staticDemoAdapter';
import {
  computeLiveStatsAtTime,
  formatClock,
  interpolateSample,
  type InterpolatedParticipant,
  type LiveParticipantStats,
} from '../utils/interp';

export interface TabScoreboardOverlayProps {
  open: boolean;
  detail: MatchDetail | null;
  currentSec: number;
  focusParticipantId: number | null;
  unspentGoldThreshold?: number;
  onSelectParticipant?: (participantId: number) => void;
}

const UNSPENT_LEAK_THRESHOLD = 1200;
const ITEM_SLOT_COUNT = 6;
const preloadedAssetCache = new Map<string, HTMLImageElement>();

function preloadAssetUrl(url: string): void {
  if (typeof Image === 'undefined' || preloadedAssetCache.has(url)) {
    return;
  }
  const img = new Image();
  img.decoding = 'async';
  img.src = url;
  preloadedAssetCache.set(url, img);
}
const ROLE_ORDER: Record<string, number> = {
  TOP: 0,
  JUNGLE: 1,
  JG: 1,
  MID: 2,
  MIDDLE: 2,
  BOT: 3,
  BOTTOM: 3,
  ADC: 3,
  SUP: 4,
  SUPPORT: 4,
  UTILITY: 4,
};

function formatRoleCn(role: string): string {
  const key = role.trim().toUpperCase();
  if (key === 'TOP') return '上单';
  if (key === 'JUNGLE' || key === 'JG') return '打野';
  if (key === 'MID' || key === 'MIDDLE') return '中单';
  if (key === 'BOT' || key === 'BOTTOM' || key === 'ADC') return '下路';
  if (key === 'SUP' || key === 'SUPPORT' || key === 'UTILITY') return '辅助';
  return role || '-';
}

function roleSortIndex(role: string): number {
  const idx = ROLE_ORDER[role.trim().toUpperCase()];
  return idx !== undefined ? idx : 99;
}

function formatGoldK(gold: number): string {
  if (gold >= 1000) {
    return `${(gold / 1000).toFixed(1)}k`;
  }
  return String(Math.round(gold));
}

function formatGoldDiff(diff: number): string {
  const sign = diff > 0 ? '+' : diff < 0 ? '-' : '';
  const abs = Math.abs(diff);
  if (abs >= 1000) {
    return `${sign}${(abs / 1000).toFixed(1)}k`;
  }
  return `${sign}${Math.round(abs)}`;
}

interface TeamRowProps {
  participant: ParticipantInfo;
  sample: InterpolatedParticipant | undefined;
  stats: LiveParticipantStats | undefined;
  isHighlighted: boolean;
  unspentThreshold: number;
  onSelect?: (participantId: number) => void;
}

function TeamRow({
  participant,
  sample,
  stats,
  isHighlighted,
  unspentThreshold,
  onSelect,
}: TeamRowProps) {
  const isBlue = participant.side === 'blue';
  const sideAccent = isBlue ? '#3b82f6' : '#ef4444';
  const alive = sample ? sample.alive : true;
  const level = sample ? sample.level : 1;
  const cs = sample ? sample.cs : 0;
  const totalGold = sample ? sample.totalGold : 500;
  const unspentGold = sample ? sample.unspentGold : 500;
  const isUnspentLeak = unspentGold >= unspentThreshold;
  const kills = stats ? stats.kills : 0;
  const deaths = stats ? stats.deaths : 0;
  const assists = stats ? stats.assists : 0;
  const ownedItems = stats ? stats.items.slice(-ITEM_SLOT_COUNT) : [];
  const slots = Array.from({ length: ITEM_SLOT_COUNT }, (_, idx) => ownedItems[idx] ?? null);

  return (
    <div
      role={onSelect ? 'button' : undefined}
      tabIndex={onSelect ? 0 : undefined}
      onClick={onSelect ? () => onSelect(participant.participantId) : undefined}
      onKeyDown={
        onSelect
          ? (e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                onSelect(participant.participantId);
              }
            }
          : undefined
      }
      style={{
        position: 'relative',
        display: 'grid',
        gridTemplateColumns: '32px minmax(0, 1fr) 48px 26px 40px 46px 171px',
        alignItems: 'center',
        gap: 5,
        height: 46,
        padding: '0 6px 0 8px',
        borderRadius: 6,
        background: isHighlighted ? 'rgba(255, 255, 255, 0.055)' : 'transparent',
        border: isHighlighted
          ? '1px solid rgba(255, 255, 255, 0.08)'
          : '1px solid transparent',
        opacity: alive ? 1 : 0.56,
        cursor: onSelect ? 'pointer' : 'default',
        minWidth: 0,
      }}
    >
      {/* Clean left accent line for focal player */}
      {isHighlighted && (
        <span
          aria-hidden="true"
          style={{
            position: 'absolute',
            left: 0,
            top: 8,
            bottom: 8,
            width: 2,
            borderRadius: 1,
            background: participant.isFocal ? '#f59e0b' : '#fafafa',
          }}
        />
      )}

      {/* Circular champion avatar + Lv badge */}
      <div style={{ position: 'relative', width: 30, height: 30, flexShrink: 0 }}>
        <img
          src={resolveAssetUrl(`/api/assets/champion/${encodeURIComponent(participant.championKey)}.png`)}
          alt={participant.championCn}
          width={30}
          height={30}
          loading="eager"
          decoding="sync"
          draggable={false}
          style={{
            display: 'block',
            width: 30,
            height: 30,
            borderRadius: 9999,
            objectFit: 'cover',
            border: `1.25px solid ${
              isHighlighted
                ? participant.isFocal
                  ? 'rgba(245, 158, 11, 0.78)'
                  : 'rgba(250, 250, 250, 0.65)'
                : isBlue
                  ? 'rgba(59, 130, 246, 0.45)'
                  : 'rgba(239, 68, 68, 0.45)'
            }`,
            background: '#16161a',
            filter: alive ? undefined : 'grayscale(0.75)',
          }}
        />
        <span
          className="mono"
          style={{
            position: 'absolute',
            right: -3,
            bottom: -2,
            minWidth: 14,
            height: 14,
            padding: '0 2px',
            borderRadius: 9999,
            display: 'inline-flex',
            alignItems: 'center',
            justifyContent: 'center',
            background: '#09090b',
            border: '1px solid rgba(255, 255, 255, 0.18)',
            color: '#fafafa',
            fontSize: 8.5,
            fontWeight: 600,
            lineHeight: 1,
          }}
        >
          {level}
        </span>
      </div>

      {/* Champion name & role */}
      <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 1 }}>
        <span
          style={{
            fontSize: 12,
            fontWeight: isHighlighted ? 600 : 500,
            color: isHighlighted ? '#fafafa' : '#e4e4e7',
            whiteSpace: 'nowrap',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
          }}
          title={participant.championCn}
        >
          {participant.championCn}
        </span>
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 4,
            fontSize: 10,
            color: '#71717a',
            whiteSpace: 'nowrap',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
          }}
        >
          <span style={{ color: sideAccent, opacity: 0.9 }}>
            {formatRoleCn(participant.role)}
          </span>
          {!alive && <span style={{ color: '#ef4444' }}>阵亡</span>}
        </span>
      </div>

      {/* K/D/A */}
      <span
        className="mono"
        style={{
          fontSize: 11,
          color: '#e4e4e7',
          textAlign: 'right',
          whiteSpace: 'nowrap',
        }}
      >
        {kills}/{deaths}/{assists}
      </span>

      {/* CS */}
      <span
        className="mono"
        style={{
          fontSize: 11,
          color: '#a1a1aa',
          textAlign: 'right',
          whiteSpace: 'nowrap',
        }}
      >
        {cs}
      </span>

      {/* Total gold */}
      <span
        className="mono"
        style={{
          fontSize: 11,
          color: '#d4d4d8',
          textAlign: 'right',
          whiteSpace: 'nowrap',
        }}
      >
        {formatGoldK(totalGold)}
      </span>

      {/* Unspent gold — softly highlighted amber at >= 1200g */}
      <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
        <span
          className="mono"
          title={isUnspentLeak ? `未花金币 >= ${unspentThreshold}g，注意回城时机` : '当前未花金币'}
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            justifyContent: 'center',
            minWidth: 44,
            height: 20,
            padding: '0 4px',
            borderRadius: 4,
            fontSize: 10.5,
            fontWeight: isUnspentLeak ? 600 : 400,
            color: isUnspentLeak ? '#fbbf24' : unspentGold >= 600 ? '#a1a1aa' : '#52525b',
            background: isUnspentLeak ? 'rgba(245, 158, 11, 0.14)' : 'transparent',
            border: isUnspentLeak
              ? '1px solid rgba(245, 158, 11, 0.3)'
              : '1px solid transparent',
            whiteSpace: 'nowrap',
          }}
        >
          {Math.round(unspentGold)}
        </span>
      </div>

      {/* 6 crisp 26x26 owned item slots */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(6, 26px)',
          gap: 3,
          alignItems: 'center',
          flexShrink: 0,
        }}
      >
        {slots.map((item, idx) =>
          item ? (
            <img
              key={`${participant.participantId}-${item.itemId}-${item.timestampSec}-${idx}`}
              src={resolveAssetUrl(`/api/assets/item/${item.itemId}.png`)}
              alt={item.itemNameCn}
              title={`${item.itemNameCn} (${formatClock(item.timestampSec)})`}
              width={26}
              height={26}
              loading="eager"
              decoding="sync"
              draggable={false}
              style={{
                display: 'block',
                width: 26,
                height: 26,
                borderRadius: 4,
                objectFit: 'cover',
                border: '1px solid rgba(255, 255, 255, 0.12)',
                background: '#16161a',
              }}
            />
          ) : (
            <span
              key={`empty-${participant.participantId}-${idx}`}
              aria-hidden="true"
              style={{
                display: 'block',
                width: 26,
                height: 26,
                borderRadius: 4,
                background: 'rgba(255, 255, 255, 0.025)',
                border: '1px solid rgba(255, 255, 255, 0.055)',
              }}
            />
          ),
        )}
      </div>
    </div>
  );
}

function ColumnHeaderRow() {
  const cellStyle = {
    fontSize: 10,
    fontWeight: 500,
    color: '#52525b',
    letterSpacing: '0.02em',
    whiteSpace: 'nowrap' as const,
  };
  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: '32px minmax(0, 1fr) 48px 26px 40px 46px 171px',
        alignItems: 'center',
        gap: 5,
        height: 22,
        padding: '0 6px 0 8px',
        marginBottom: 4,
        borderBottom: '1px solid rgba(255, 255, 255, 0.055)',
      }}
    >
      <span style={cellStyle} />
      <span style={cellStyle}>英雄</span>
      <span style={{ ...cellStyle, textAlign: 'right' }}>K/D/A</span>
      <span style={{ ...cellStyle, textAlign: 'right' }}>CS</span>
      <span style={{ ...cellStyle, textAlign: 'right' }}>经济</span>
      <span style={{ ...cellStyle, textAlign: 'right' }}>未花</span>
      <span style={{ ...cellStyle, paddingLeft: 2 }}>装备</span>
    </div>
  );
}

export function TabScoreboardOverlay({
  open,
  detail,
  currentSec,
  focusParticipantId,
  unspentGoldThreshold = UNSPENT_LEAK_THRESHOLD,
  onSelectParticipant,
}: TabScoreboardOverlayProps) {
  // Warm all participant item & portrait icons in background as soon as detail loads
  useEffect(() => {
    if (!detail) return;
    for (const participant of detail.participants ?? []) {
      if (participant.championKey) {
        preloadAssetUrl(
          resolveAssetUrl(`/api/assets/champion/${encodeURIComponent(participant.championKey)}.png`),
        );
      }
      for (const item of participant.itemEvents ?? []) {
        if (item.itemId > 0) {
          preloadAssetUrl(resolveAssetUrl(`/api/assets/item/${item.itemId}.png`));
        }
      }
    }
  }, [detail]);

  const snapshot = useMemo(() => {
    if (!open || !detail) {
      return null;
    }
    const state = interpolateSample(detail, currentSec);
    const liveStats = computeLiveStatsAtTime(detail, currentSec);

    const sampleById = new Map<number, InterpolatedParticipant>();
    for (const p of state.participants) {
      sampleById.set(p.participantId, p);
    }

    const bluePlayers = detail.participants
      .filter((p) => p.side === 'blue')
      .sort((a, b) => roleSortIndex(a.role) - roleSortIndex(b.role) || a.participantId - b.participantId)
      .slice(0, 5);

    const redPlayers = detail.participants
      .filter((p) => p.side === 'red')
      .sort((a, b) => roleSortIndex(a.role) - roleSortIndex(b.role) || a.participantId - b.participantId)
      .slice(0, 5);

    // Handle both remaining-tower convention (starts at 11 in sandbox) and destroyed-tower convention (starts at 0)
    const startsWithRemaining = (detail.samples[0]?.blueTowers ?? 0) >= 6;
    const blueTowersTaken = startsWithRemaining
      ? Math.max(0, 11 - state.redTowers)
      : state.blueTowers;
    const redTowersTaken = startsWithRemaining
      ? Math.max(0, 11 - state.blueTowers)
      : state.redTowers;

    const blueKills = bluePlayers.reduce((sum, p) => sum + (liveStats[p.participantId]?.kills ?? 0), 0);
    const redKills = redPlayers.reduce((sum, p) => sum + (liveStats[p.participantId]?.kills ?? 0), 0);

    return {
      state,
      liveStats,
      sampleById,
      bluePlayers,
      redPlayers,
      blueTowersTaken,
      redTowersTaken,
      blueKills,
      redKills,
      goldDiff: state.blueGold - state.redGold,
    };
  }, [currentSec, detail, open]);

  // 100% hidden unless open === true
  if (!open || !detail || !snapshot) {
    return null;
  }

  const {
    state,
    liveStats,
    sampleById,
    bluePlayers,
    redPlayers,
    blueTowersTaken,
    redTowersTaken,
    blueKills,
    redKills,
    goldDiff,
  } = snapshot;

  const baronSide = state.baronSide.toLowerCase();

  return (
    <>
      <div
        className="tab-hud-backdrop"
        aria-hidden="true"
        style={{ pointerEvents: 'none' }}
      />
      <div
        className="tab-hud"
        role="dialog"
        aria-label="实时装备面板"
        style={{
          width: 'min(1080px, calc(100vw - 28px))',
          overflow: 'hidden',
          background: 'rgba(14, 14, 18, 0.86)',
          backdropFilter: 'blur(22px)',
          WebkitBackdropFilter: 'blur(22px)',
          border: '1px solid rgba(255, 255, 255, 0.1)',
        }}
      >
      {/* Header: mm:ss 实时面板 + Blue vs Red objective/gold comparison + 松开 Tab 收起 */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'minmax(0, 1fr) auto minmax(0, 1fr)',
          alignItems: 'center',
          gap: 12,
          height: 48,
          padding: '0 16px',
          borderBottom: '1px solid rgba(255, 255, 255, 0.08)',
        }}
      >
        {/* Left: live timestamp */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
          <span
            className="mono"
            style={{ fontSize: 13, fontWeight: 600, color: '#fafafa' }}
          >
            {formatClock(currentSec)}
          </span>
          <span style={{ fontSize: 12, color: '#a1a1aa', whiteSpace: 'nowrap' }}>
            实时面板
          </span>
        </div>

        {/* Center: Blue vs Red tower / dragon / grub / gold comparison */}
        <div
          className="mono"
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 14,
            fontSize: 11.5,
            whiteSpace: 'nowrap',
          }}
        >
          {/* Blue side summary */}
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10, color: '#e4e4e7' }}>
            {baronSide === 'blue' && (
              <span
                title="男爵增益生效中"
                style={{ display: 'inline-flex', alignItems: 'center', color: '#3b82f6' }}
              >
                <Crown size={13} strokeWidth={1.6} />
              </span>
            )}
            <span title="蓝方推塔" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              <Castle size={12} strokeWidth={1.5} style={{ color: '#3b82f6' }} />
              {blueTowersTaken}
            </span>
            <span title="蓝方小龙" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              <Flame size={12} strokeWidth={1.5} style={{ color: '#3b82f6' }} />
              {state.blueDragons}
            </span>
            <span title="蓝方巢虫" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              <Bug size={12} strokeWidth={1.5} style={{ color: '#3b82f6' }} />
              {state.blueGrubs}
            </span>
            <span title="蓝方总经济" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              <Coins size={12} strokeWidth={1.5} style={{ color: '#3b82f6' }} />
              {formatGoldK(state.blueGold)}
            </span>
            <span style={{ fontSize: 14, fontWeight: 700, color: '#3b82f6', marginLeft: 2 }}>
              {blueKills}
            </span>
          </div>

          {/* Gold diff badge */}
          <span
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              justifyContent: 'center',
              minWidth: 48,
              height: 20,
              padding: '0 6px',
              borderRadius: 4,
              fontSize: 10.5,
              fontWeight: 600,
              background:
                goldDiff > 0
                  ? 'rgba(59, 130, 246, 0.14)'
                  : goldDiff < 0
                    ? 'rgba(239, 68, 68, 0.14)'
                    : 'rgba(255, 255, 255, 0.05)',
              color: goldDiff > 0 ? '#60a5fa' : goldDiff < 0 ? '#f87171' : '#a1a1aa',
              border: '1px solid rgba(255, 255, 255, 0.07)',
            }}
          >
            {formatGoldDiff(goldDiff)}
          </span>

          {/* Red side summary */}
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 10, color: '#e4e4e7' }}>
            <span style={{ fontSize: 14, fontWeight: 700, color: '#ef4444', marginRight: 2 }}>
              {redKills}
            </span>
            <span title="红方总经济" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              {formatGoldK(state.redGold)}
              <Coins size={12} strokeWidth={1.5} style={{ color: '#ef4444' }} />
            </span>
            <span title="红方巢虫" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              {state.redGrubs}
              <Bug size={12} strokeWidth={1.5} style={{ color: '#ef4444' }} />
            </span>
            <span title="红方小龙" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              {state.redDragons}
              <Flame size={12} strokeWidth={1.5} style={{ color: '#ef4444' }} />
            </span>
            <span title="红方推塔" style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
              {redTowersTaken}
              <Castle size={12} strokeWidth={1.5} style={{ color: '#ef4444' }} />
            </span>
            {baronSide === 'red' && (
              <span
                title="男爵增益生效中"
                style={{ display: 'inline-flex', alignItems: 'center', color: '#ef4444' }}
              >
                <Crown size={13} strokeWidth={1.6} />
              </span>
            )}
          </div>
        </div>

        {/* Right: release hint */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'flex-end',
            gap: 6,
            fontSize: 11,
            color: '#71717a',
            whiteSpace: 'nowrap',
          }}
        >
          <span>松开</span>
          <kbd className="kbd">Tab</kbd>
          <span>收起</span>
        </div>
      </div>

      {/* 5v5 side-by-side table with zero horizontal overflow */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'minmax(0, 1fr) 1px minmax(0, 1fr)',
          gap: 10,
          padding: '10px 14px 12px',
          overflow: 'hidden',
        }}
      >
        {/* Blue Team (left) */}
        <section aria-label="蓝方阵容" style={{ minWidth: 0 }}>
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '0 8px 4px 10px',
              fontSize: 10.5,
              fontWeight: 600,
              color: '#60a5fa',
            }}
          >
            <span>蓝方</span>
            <span className="mono" style={{ color: '#52525b', fontWeight: 400 }}>
              {`${blueTowersTaken} 塔`}
            </span>
          </div>
          <ColumnHeaderRow />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            {bluePlayers.map((player) => (
              <TeamRow
                key={player.participantId}
                participant={player}
                sample={sampleById.get(player.participantId)}
                stats={liveStats[player.participantId]}
                isHighlighted={
                  player.isFocal ||
                  (focusParticipantId !== null && player.participantId === focusParticipantId)
                }
                unspentThreshold={unspentGoldThreshold}
                onSelect={onSelectParticipant}
              />
            ))}
          </div>
        </section>

        {/* Center hairline divider */}
        <div
          aria-hidden="true"
          style={{
            width: 1,
            background: 'rgba(255, 255, 255, 0.065)',
            margin: '4px 0',
          }}
        />

        {/* Red Team (right) */}
        <section aria-label="红方阵容" style={{ minWidth: 0 }}>
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '0 8px 4px 10px',
              fontSize: 10.5,
              fontWeight: 600,
              color: '#f87171',
            }}
          >
            <span>红方</span>
            <span className="mono" style={{ color: '#52525b', fontWeight: 400 }}>
              {`${redTowersTaken} 塔`}
            </span>
          </div>
          <ColumnHeaderRow />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            {redPlayers.map((player) => (
              <TeamRow
                key={player.participantId}
                participant={player}
                sample={sampleById.get(player.participantId)}
                stats={liveStats[player.participantId]}
                isHighlighted={
                  player.isFocal ||
                  (focusParticipantId !== null && player.participantId === focusParticipantId)
                }
                unspentThreshold={unspentGoldThreshold}
                onSelect={onSelectParticipant}
              />
            ))}
          </div>
        </section>
      </div>

      {/* Subtle footer legend for unspent gold amber highlight */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          height: 28,
          padding: '0 16px',
          borderTop: '1px solid rgba(255, 255, 255, 0.055)',
          fontSize: 10.5,
          color: '#52525b',
        }}
      >
        <span>装备与击杀严格按 {formatClock(currentSec)} 实时切片计算</span>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <span
            aria-hidden="true"
            style={{
              width: 6,
              height: 6,
              borderRadius: 2,
              background: 'rgba(245, 158, 11, 0.55)',
              border: '1px solid rgba(245, 158, 11, 0.8)',
            }}
          />
          <span>琥珀高亮：未花金币 ≥ {unspentGoldThreshold}g</span>
        </span>
      </div>
    </div>
    </>
  );
}
