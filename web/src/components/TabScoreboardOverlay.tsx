import { useEffect, useMemo, useState } from 'react';
import { Bug, Castle, Coins, Crown, Flame, Search } from 'lucide-react';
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
  onScoutSummoner?: (summonerName: string) => void;
}

type ScoreboardViewMode = 'items' | 'combat';

const UNSPENT_LEAK_THRESHOLD = 1200;
const DAMAGE_PER_GOLD_HIGH_PCT = 130;
const ITEM_SLOT_COUNT = 6;
const ITEMS_GRID_COLUMNS = '30px minmax(0, 1fr) 44px 24px 36px 40px 184px';
const COMBAT_GRID_COLUMNS = '30px minmax(0, 1fr) 138px 62px 54px 40px';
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

function formatDamageK(value: number): string {
  if (value >= 1000) {
    return `${(value / 1000).toFixed(1)}k`;
  }
  return String(Math.round(value));
}

function formatSpellKeystoneTags(participant: ParticipantInfo): string {
  const spells = [participant.spell1NameCn, participant.spell2NameCn]
    .map((s) => (s ?? '').trim())
    .filter(Boolean)
    .join('·');
  const keystone = (participant.keystoneNameCn ?? '').trim();
  if (spells && keystone) {
    return `${spells} · ${keystone}`;
  }
  return spells || keystone;
}

interface TeamRowProps {
  mode: ScoreboardViewMode;
  participant: ParticipantInfo;
  sample: InterpolatedParticipant | undefined;
  stats: LiveParticipantStats | undefined;
  isHighlighted: boolean;
  unspentThreshold: number;
  hasDamageData: boolean;
  maxTeamDamage: number;
  teamDamageSum: number;
  onSelect?: (participantId: number) => void;
  onScoutSummoner?: (summonerName: string) => void;
}

function TeamRow({
  mode,
  participant,
  sample,
  stats,
  isHighlighted,
  unspentThreshold,
  hasDamageData,
  maxTeamDamage,
  teamDamageSum,
  onSelect,
  onScoutSummoner,
}: TeamRowProps) {
  const [hovered, setHovered] = useState(false);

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

  const trinketItemId = participant.trinketItemId ?? 0;
  const microTags = formatSpellKeystoneTags(participant);
  const scoutName = (participant.summonerName ?? '').trim();
  const canScout = Boolean(onScoutSummoner && scoutName);

  // Combat metrics with safe fallback for legacy archives
  const damageDealt = participant.damageDealt ?? 0;
  const damageSharePct =
    participant.damageSharePct !== undefined && participant.damageSharePct > 0
      ? participant.damageSharePct
      : teamDamageSum > 0
        ? (damageDealt / teamDamageSum) * 100
        : 0;
  const finalGold = participant.finalGold ?? 0;
  const damagePerGoldPct =
    participant.damagePerGoldPct !== undefined && participant.damagePerGoldPct > 0
      ? participant.damagePerGoldPct
      : finalGold > 0
        ? (damageDealt / finalGold) * 100
        : 0;
  const isHighEfficiency = hasDamageData && damagePerGoldPct >= DAMAGE_PER_GOLD_HIGH_PCT;
  const damageTaken = participant.damageTaken ?? 0;
  const visionScore = participant.visionScore ?? 0;
  const barWidthPct =
    hasDamageData && maxTeamDamage > 0
      ? Math.max(2, Math.min(100, (damageDealt / maxTeamDamage) * 100))
      : 0;

  return (
    <div
      role={onSelect ? 'button' : undefined}
      tabIndex={onSelect ? 0 : undefined}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onFocus={() => setHovered(true)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
          setHovered(false);
        }
      }}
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
        gridTemplateColumns: mode === 'items' ? ITEMS_GRID_COLUMNS : COMBAT_GRID_COLUMNS,
        alignItems: 'center',
        gap: mode === 'items' ? 4 : 6,
        height: 48,
        padding: '0 6px 0 8px',
        borderRadius: 6,
        background: isHighlighted
          ? 'rgba(255, 255, 255, 0.055)'
          : hovered
            ? 'rgba(255, 255, 255, 0.03)'
            : 'transparent',
        border: isHighlighted
          ? '1px solid rgba(255, 255, 255, 0.08)'
          : '1px solid transparent',
        opacity: alive ? 1 : 0.56,
        cursor: onSelect ? 'pointer' : 'default',
        minWidth: 0,
        transition: 'background-color 120ms ease',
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
      <div style={{ position: 'relative', width: 29, height: 29, flexShrink: 0 }}>
        <img
          src={resolveAssetUrl(`/api/assets/champion/${encodeURIComponent(participant.championKey)}.png`)}
          alt={participant.championCn}
          width={29}
          height={29}
          loading="eager"
          decoding="sync"
          draggable={false}
          style={{
            display: 'block',
            width: 29,
            height: 29,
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

      {/* Champion name, optional hover scout trigger, role & spell/keystone micro-tags */}
      <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 1 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 3, minWidth: 0 }}>
          <span
            style={{
              fontSize: 12,
              fontWeight: isHighlighted ? 600 : 500,
              color: isHighlighted ? '#fafafa' : '#e4e4e7',
              whiteSpace: 'nowrap',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              minWidth: 0,
            }}
            title={
              scoutName
                ? `${participant.championCn} · ${scoutName}`
                : participant.championCn
            }
          >
            {participant.championCn}
          </span>
          {canScout && hovered && (
            <button
              type="button"
              aria-label={`侦察召唤师 ${scoutName}`}
              title={`侦察 ${scoutName}`}
              onClick={(e) => {
                e.stopPropagation();
                onScoutSummoner?.(scoutName);
              }}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                width: 16,
                height: 16,
                borderRadius: 4,
                color: '#a1a1aa',
                background: 'rgba(255, 255, 255, 0.06)',
                border: '1px solid rgba(255, 255, 255, 0.1)',
                flexShrink: 0,
                padding: 0,
                cursor: 'pointer',
                transition: 'color 120ms ease, background-color 120ms ease',
              }}
              onMouseEnter={(e) => {
                e.currentTarget.style.color = '#fafafa';
                e.currentTarget.style.backgroundColor = 'rgba(255, 255, 255, 0.14)';
              }}
              onMouseLeave={(e) => {
                e.currentTarget.style.color = '#a1a1aa';
                e.currentTarget.style.backgroundColor = 'rgba(255, 255, 255, 0.06)';
              }}
            >
              <Search size={10} strokeWidth={1.6} />
            </button>
          )}
        </div>
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 3,
            fontSize: 9.5,
            color: '#71717a',
            whiteSpace: 'nowrap',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            minWidth: 0,
          }}
          title={microTags ? `${formatRoleCn(participant.role)} · ${microTags}` : formatRoleCn(participant.role)}
        >
          <span style={{ color: sideAccent, opacity: 0.9, flexShrink: 0 }}>
            {formatRoleCn(participant.role)}
          </span>
          {!alive && <span style={{ color: '#ef4444', flexShrink: 0 }}>阵亡</span>}
          {mode === 'items' && microTags && (
            <span
              style={{
                color: '#71717a',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
                minWidth: 0,
              }}
            >
              · {microTags}
            </span>
          )}
        </span>
      </div>

      {mode === 'items' ? (
        <>
          {/* K/D/A */}
          <span
            className="mono"
            style={{
              fontSize: 10.5,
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
              fontSize: 10.5,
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
              fontSize: 10.5,
              color: '#d4d4d8',
              textAlign: 'right',
              whiteSpace: 'nowrap',
            }}
          >
            {formatGoldK(totalGold)}
          </span>

          {/* Unspent gold — softly highlighted amber at >= threshold */}
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <span
              className="mono"
              title={isUnspentLeak ? `未花金币 >= ${unspentThreshold}g，注意回城时机` : '当前未花金币'}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                minWidth: 38,
                height: 19,
                padding: '0 4px',
                borderRadius: 4,
                fontSize: 10,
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

          {/* 6 core 24x24 item slots + compact 7th 20x20 trinket slot */}
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              flexShrink: 0,
            }}
          >
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(6, 24px)',
                gap: 2,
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
                    width={24}
                    height={24}
                    loading="eager"
                    decoding="sync"
                    draggable={false}
                    style={{
                      display: 'block',
                      width: 24,
                      height: 24,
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
                      width: 24,
                      height: 24,
                      borderRadius: 4,
                      background: 'rgba(255, 255, 255, 0.025)',
                      border: '1px solid rgba(255, 255, 255, 0.055)',
                    }}
                  />
                ),
              )}
            </div>

            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                marginLeft: 4,
                paddingLeft: 5,
                borderLeft: '1px solid rgba(255, 255, 255, 0.08)',
                height: 22,
                flexShrink: 0,
              }}
            >
              {trinketItemId > 0 ? (
                <img
                  src={resolveAssetUrl(`/api/assets/item/${trinketItemId}.png`)}
                  alt={participant.trinketNameCn || '饰品'}
                  title={participant.trinketNameCn || '饰品'}
                  width={20}
                  height={20}
                  loading="eager"
                  decoding="sync"
                  draggable={false}
                  style={{
                    display: 'block',
                    width: 20,
                    height: 20,
                    borderRadius: 4,
                    objectFit: 'cover',
                    border: '1px solid rgba(255, 255, 255, 0.14)',
                    background: '#16161a',
                  }}
                />
              ) : (
                <span
                  aria-hidden="true"
                  title="未配备饰品"
                  style={{
                    display: 'block',
                    width: 20,
                    height: 20,
                    borderRadius: 4,
                    background: 'rgba(255, 255, 255, 0.02)',
                    border: '1px solid rgba(255, 255, 255, 0.05)',
                  }}
                />
              )}
            </div>
          </div>
        </>
      ) : (
        <>
          {/* 输出 / 占比 */}
          {hasDamageData ? (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 3,
                minWidth: 0,
              }}
              title={`对英雄输出 ${Math.round(damageDealt).toLocaleString()} · 队伍占比 ${damageSharePct.toFixed(1)}%`}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 6,
                }}
              >
                <span
                  className="mono"
                  style={{
                    fontSize: 10.5,
                    color: '#e4e4e7',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {formatDamageK(damageDealt)} · {Math.round(damageSharePct)}%
                </span>
              </div>
              <div
                aria-hidden="true"
                style={{
                  width: '100%',
                  height: 4,
                  borderRadius: 9999,
                  background: 'rgba(255, 255, 255, 0.06)',
                  overflow: 'hidden',
                }}
              >
                <div
                  style={{
                    width: `${barWidthPct}%`,
                    height: '100%',
                    borderRadius: 9999,
                    background: isBlue ? '#3b82f6' : '#ef4444',
                    opacity: 0.88,
                  }}
                />
              </div>
            </div>
          ) : (
            <span
              className="mono"
              style={{ fontSize: 11, color: '#52525b', textAlign: 'right' }}
            >
              —
            </span>
          )}

          {/* 伤转率 (emerald highlight when >= 130%) */}
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            {hasDamageData && damagePerGoldPct > 0 ? (
              <span
                className="mono"
                title={
                  isHighEfficiency
                    ? `伤转率 ${damagePerGoldPct.toFixed(1)}%（高于 130% 基准）`
                    : `伤转率 ${damagePerGoldPct.toFixed(1)}%`
                }
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  minWidth: 46,
                  height: 20,
                  padding: '0 5px',
                  borderRadius: 4,
                  fontSize: 10.5,
                  fontWeight: isHighEfficiency ? 600 : 400,
                  color: isHighEfficiency ? '#34d399' : '#d4d4d8',
                  background: isHighEfficiency ? 'rgba(16, 185, 129, 0.14)' : 'transparent',
                  border: isHighEfficiency
                    ? '1px solid rgba(16, 185, 129, 0.3)'
                    : '1px solid transparent',
                  whiteSpace: 'nowrap',
                }}
              >
                {Math.round(damagePerGoldPct)}%
              </span>
            ) : (
              <span
                className="mono"
                style={{ fontSize: 11, color: '#52525b', paddingRight: 4 }}
              >
                —
              </span>
            )}
          </div>

          {/* 承伤 */}
          <span
            className="mono"
            style={{
              fontSize: 10.5,
              color: hasDamageData ? '#a1a1aa' : '#52525b',
              textAlign: 'right',
              whiteSpace: 'nowrap',
            }}
          >
            {hasDamageData ? formatDamageK(damageTaken) : '—'}
          </span>

          {/* 视野 */}
          <span
            className="mono"
            style={{
              fontSize: 10.5,
              color: hasDamageData || visionScore > 0 ? '#d4d4d8' : '#52525b',
              textAlign: 'right',
              whiteSpace: 'nowrap',
            }}
          >
            {hasDamageData || visionScore > 0 ? visionScore : '—'}
          </span>
        </>
      )}
    </div>
  );
}

function ColumnHeaderRow({ mode }: { mode: ScoreboardViewMode }) {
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
        gridTemplateColumns: mode === 'items' ? ITEMS_GRID_COLUMNS : COMBAT_GRID_COLUMNS,
        alignItems: 'center',
        gap: mode === 'items' ? 4 : 6,
        height: 22,
        padding: '0 6px 0 8px',
        marginBottom: 4,
        borderBottom: '1px solid rgba(255, 255, 255, 0.055)',
      }}
    >
      <span style={cellStyle} />
      <span style={cellStyle}>英雄</span>
      {mode === 'items' ? (
        <>
          <span style={{ ...cellStyle, textAlign: 'right' }}>K/D/A</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>CS</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>经济</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>未花</span>
          <span style={{ ...cellStyle, paddingLeft: 2 }}>装备 / 饰品</span>
        </>
      ) : (
        <>
          <span style={cellStyle}>输出 / 占比</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>伤转率</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>承伤</span>
          <span style={{ ...cellStyle, textAlign: 'right' }}>视野</span>
        </>
      )}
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
  onScoutSummoner,
}: TabScoreboardOverlayProps) {
  const [viewMode, setViewMode] = useState<ScoreboardViewMode>('items');

  // Warm all participant item, trinket & portrait icons in background as soon as detail loads
  useEffect(() => {
    if (!detail) return;
    for (const participant of detail.participants ?? []) {
      if (participant.championKey) {
        preloadAssetUrl(
          resolveAssetUrl(`/api/assets/champion/${encodeURIComponent(participant.championKey)}.png`),
        );
      }
      if ((participant.trinketItemId ?? 0) > 0) {
        preloadAssetUrl(resolveAssetUrl(`/api/assets/item/${participant.trinketItemId}.png`));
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

    const hasDamageData = detail.participants.some((p) => (p.damageDealt ?? 0) > 0);
    const blueDamageSum = bluePlayers.reduce((sum, p) => sum + (p.damageDealt ?? 0), 0);
    const redDamageSum = redPlayers.reduce((sum, p) => sum + (p.damageDealt ?? 0), 0);
    const maxBlueDamage = bluePlayers.reduce((m, p) => Math.max(m, p.damageDealt ?? 0), 0);
    const maxRedDamage = redPlayers.reduce((m, p) => Math.max(m, p.damageDealt ?? 0), 0);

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
      hasDamageData,
      blueDamageSum,
      redDamageSum,
      maxBlueDamage,
      maxRedDamage,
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
    hasDamageData,
    blueDamageSum,
    redDamageSum,
    maxBlueDamage,
    maxRedDamage,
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
        {/* Header: mm:ss 实时面板 + Segmented toggle + Blue vs Red objective/gold comparison + 松开 Tab 收起 */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
            height: 48,
            padding: '0 14px',
            borderBottom: '1px solid rgba(255, 255, 255, 0.08)',
            overflow: 'hidden',
          }}
        >
          {/* Left: live timestamp + view mode segmented toggle */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flexShrink: 0 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
              <span
                className="mono"
                style={{ fontSize: 13, fontWeight: 600, color: '#fafafa' }}
              >
                {formatClock(currentSec)}
              </span>
              <span style={{ fontSize: 11.5, color: '#a1a1aa', whiteSpace: 'nowrap' }}>
                实时面板
              </span>
            </div>

            <div
              className="segmented"
              role="tablist"
              aria-label="面板视图切换"
              style={{ height: 26, padding: 2, flexShrink: 0 }}
            >
              <button
                type="button"
                role="tab"
                aria-selected={viewMode === 'items'}
                className={`segmented-item${viewMode === 'items' ? ' active' : ''}`}
                onClick={() => setViewMode('items')}
                style={{ height: 20, padding: '0 8px', fontSize: 10.5, whiteSpace: 'nowrap' }}
              >
                实时快照
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={viewMode === 'combat'}
                className={`segmented-item${viewMode === 'combat' ? ' active' : ''}`}
                onClick={() => setViewMode('combat')}
                style={{ height: 20, padding: '0 8px', fontSize: 10.5, whiteSpace: 'nowrap' }}
              >
                伤转与视野
              </button>
            </div>
          </div>

          {/* Center: Blue vs Red tower / dragon / grub / gold comparison */}
          <div
            className="mono"
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              gap: 12,
              fontSize: 11.5,
              whiteSpace: 'nowrap',
              minWidth: 0,
            }}
          >
            {/* Blue side summary */}
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 9, color: '#e4e4e7' }}>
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
              <span style={{ fontSize: 14, fontWeight: 700, color: '#3b82f6', marginLeft: 1 }}>
                {blueKills}
              </span>
            </div>

            {/* Gold diff badge */}
            <span
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                minWidth: 46,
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
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 9, color: '#e4e4e7' }}>
              <span style={{ fontSize: 14, fontWeight: 700, color: '#ef4444', marginRight: 1 }}>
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
              gap: 5,
              fontSize: 11,
              color: '#71717a',
              whiteSpace: 'nowrap',
              flexShrink: 0,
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
            <ColumnHeaderRow mode={viewMode} />
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              {bluePlayers.map((player) => (
                <TeamRow
                  key={player.participantId}
                  mode={viewMode}
                  participant={player}
                  sample={sampleById.get(player.participantId)}
                  stats={liveStats[player.participantId]}
                  isHighlighted={
                    player.isFocal ||
                    (focusParticipantId !== null && player.participantId === focusParticipantId)
                  }
                  unspentThreshold={unspentGoldThreshold}
                  hasDamageData={hasDamageData}
                  maxTeamDamage={maxBlueDamage}
                  teamDamageSum={blueDamageSum}
                  onSelect={onSelectParticipant}
                  onScoutSummoner={onScoutSummoner}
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
            <ColumnHeaderRow mode={viewMode} />
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              {redPlayers.map((player) => (
                <TeamRow
                  key={player.participantId}
                  mode={viewMode}
                  participant={player}
                  sample={sampleById.get(player.participantId)}
                  stats={liveStats[player.participantId]}
                  isHighlighted={
                    player.isFocal ||
                    (focusParticipantId !== null && player.participantId === focusParticipantId)
                  }
                  unspentThreshold={unspentGoldThreshold}
                  hasDamageData={hasDamageData}
                  maxTeamDamage={maxRedDamage}
                  teamDamageSum={redDamageSum}
                  onSelect={onSelectParticipant}
                  onScoutSummoner={onScoutSummoner}
                />
              ))}
            </div>
          </section>
        </div>

        {/* Subtle footer legend tailored to current mode */}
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
          {viewMode === 'items' ? (
            <>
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
            </>
          ) : (
            <>
              <span>
                {hasDamageData
                  ? '输出、伤转率与视野按整局结算统计（占比以同队总输出计）'
                  : '旧版归档未含伤害统计，暂以 — 占位'}
              </span>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <span
                  aria-hidden="true"
                  style={{
                    width: 6,
                    height: 6,
                    borderRadius: 2,
                    background: 'rgba(16, 185, 129, 0.55)',
                    border: '1px solid rgba(16, 185, 129, 0.8)',
                  }}
                />
                <span>翠绿高亮：伤转率 ≥ {DAMAGE_PER_GOLD_HIGH_PCT}%</span>
              </span>
            </>
          )}
        </div>
      </div>
    </>
  );
}
