import type {
  ItemEvent,
  MatchDetail,
  MatchEvent,
  ParticipantSample,
  TimelineSample,
} from '../types/contracts';

export interface InterpolatedParticipant extends ParticipantSample {
  participantId: number;
  x: number;
  y: number;
  level: number;
  totalGold: number;
  unspentGold: number;
  cs: number;
  hpPct: number;
  alive: boolean;
}

export interface InterpolatedState {
  timestampSec: number;
  blueGold: number;
  redGold: number;
  wpPct: number;
  blueTowers: number;
  redTowers: number;
  blueDragons: number;
  redDragons: number;
  blueGrubs: number;
  redGrubs: number;
  baronSide: string;
  participants: InterpolatedParticipant[];
}

export interface LiveParticipantStats {
  participantId: number;
  kills: number;
  deaths: number;
  assists: number;
  items: ItemEvent[];
}

export interface TrailPoint {
  x: number;
  y: number;
  timestampSec: number;
  alive: boolean;
}

const BLUE_FOUNTAIN = { x: 400, y: 400 };
const RED_FOUNTAIN = { x: 14600, y: 14600 };
const MAX_INVENTORY_SLOTS = 6;
const UPGRADED_BOOT_IDS = new Set([3006, 3009, 3020, 3047, 3111, 3117, 3158]);
const BOOT_NAME_RE = /靴|鞋|胫甲|boots|greaves|treads|steelcaps|shoes/i;

function isUpgradedBoot(item: ItemEvent): boolean {
  if (item.cost < 900 || item.cost > 1200) {
    return false;
  }
  return UPGRADED_BOOT_IDS.has(item.itemId) || BOOT_NAME_RE.test(item.itemNameCn);
}

function itemPriorityTier(item: ItemEvent): number {
  if (item.cost >= 2000) return 4;
  if (isUpgradedBoot(item)) return 3;
  if (item.cost >= 1200) return 2;
  if (item.cost >= 900) return 1;
  return 0;
}

function selectDisplayedItems(sortedItems: ItemEvent[], maxSlots = MAX_INVENTORY_SLOTS): ItemEvent[] {
  if (sortedItems.length <= maxSlots) {
    return sortedItems;
  }

  const ranked = sortedItems.map((item, idx) => ({
    item,
    idx,
    tier: itemPriorityTier(item),
  }));

  ranked.sort((a, b) => {
    if (b.tier !== a.tier) return b.tier - a.tier;
    if (b.item.cost !== a.item.cost) return b.item.cost - a.item.cost;
    if (b.item.timestampSec !== a.item.timestampSec) return b.item.timestampSec - a.item.timestampSec;
    return b.idx - a.idx;
  });

  const chosen = ranked.slice(0, maxSlots);
  chosen.sort((a, b) => {
    if (b.tier !== a.tier) return b.tier - a.tier;
    if (b.item.cost !== a.item.cost) return b.item.cost - a.item.cost;
    if (a.item.timestampSec !== b.item.timestampSec) return a.item.timestampSec - b.item.timestampSec;
    return a.idx - b.idx;
  });

  return chosen.map((entry) => entry.item);
}

/**
 * Formats seconds as mm:ss (e.g. 0 -> "00:00", 1720 -> "28:40", 3725 -> "62:05").
 */
export function formatClock(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) {
    return '00:00';
  }
  const total = Math.floor(sec);
  const mins = Math.floor(total / 60);
  const rem = total % 60;
  return `${String(mins).padStart(2, '0')}:${String(rem).padStart(2, '0')}`;
}

function lerp(a: number, b: number, t: number): number {
  return a + (b - a) * t;
}

function isKillEvent(event: MatchEvent): boolean {
  const kind = event.type.toUpperCase();
  return kind === 'KILL' || kind === 'CHAMPION_KILL';
}

function findBracketingSamples(
  samples: TimelineSample[],
  tSec: number,
): [TimelineSample, TimelineSample, number] {
  const n = samples.length;
  if (tSec <= samples[0].timestampSec) {
    return [samples[0], samples[0], 0];
  }
  if (tSec >= samples[n - 1].timestampSec) {
    return [samples[n - 1], samples[n - 1], 0];
  }

  let lo = 0;
  let hi = n - 1;
  while (lo + 1 < hi) {
    const mid = (lo + hi) >> 1;
    if (samples[mid].timestampSec <= tSec) {
      lo = mid;
    } else {
      hi = mid;
    }
  }

  const s0 = samples[lo];
  const s1 = samples[hi];
  const span = s1.timestampSec - s0.timestampSec;
  const alpha = span > 0 ? Math.max(0, Math.min(1, (tSec - s0.timestampSec) / span)) : 0;
  return [s0, s1, alpha];
}

function findDeathEventInWindow(
  events: MatchEvent[],
  participantId: number,
  startSec: number,
  endSec: number,
): MatchEvent | undefined {
  for (let i = 0; i < events.length; i += 1) {
    const ev = events[i];
    if (
      ev.timestampSec > startSec &&
      ev.timestampSec <= endSec &&
      ev.targetId === participantId &&
      isKillEvent(ev)
    ) {
      return ev;
    }
  }
  return undefined;
}

/**
 * Smooth 60fps linear interpolation of team metrics and all 10 champions
 * between adjacent TimelineSample frames. Cleanly snaps deaths/respawns and
 * long-range recall/TP jumps instead of sliding dead bodies to fountain.
 */
export function interpolateSample(detail: MatchDetail, tSec: number): InterpolatedState {
  const samples = detail.samples;
  if (!samples || samples.length === 0) {
    const fallbackParticipants: InterpolatedParticipant[] = (detail.participants ?? []).map((p) => {
      const base = p.side === 'red' ? RED_FOUNTAIN : BLUE_FOUNTAIN;
      return {
        participantId: p.participantId,
        x: base.x,
        y: base.y,
        level: 1,
        totalGold: 500,
        unspentGold: 500,
        cs: 0,
        hpPct: 1,
        alive: true,
      };
    });
    return {
      timestampSec: Math.max(0, tSec),
      blueGold: 2500,
      redGold: 2500,
      wpPct: 50,
      blueTowers: 0,
      redTowers: 0,
      blueDragons: 0,
      redDragons: 0,
      blueGrubs: 0,
      redGrubs: 0,
      baronSide: '',
      participants: fallbackParticipants,
    };
  }

  const clampedT = Math.max(
    samples[0].timestampSec,
    Math.min(samples[samples.length - 1].timestampSec, Number.isFinite(tSec) ? tSec : 0),
  );
  const [s0, s1, alpha] = findBracketingSamples(samples, clampedT);
  const span = s1.timestampSec - s0.timestampSec;

  const p1Map = new Map<number, ParticipantSample>();
  for (let i = 0; i < s1.participants.length; i += 1) {
    const p = s1.participants[i];
    p1Map.set(p.participantId, p);
  }

  const events = detail.events ?? [];
  const discreteFromEnd = alpha >= 0.999;

  const participants: InterpolatedParticipant[] = s0.participants.map((p0) => {
    const p1 = p1Map.get(p0.participantId) ?? p0;

    // Discrete integer progression & shop buy snap
    const totalGold = Math.round(lerp(p0.totalGold, p1.totalGold, alpha));
    const cs = Math.round(lerp(p0.cs, p1.cs, alpha));
    const level = discreteFromEnd ? p1.level : p0.level;
    const unspentGold =
      p1.unspentGold < p0.unspentGold
        ? alpha >= 0.5
          ? p1.unspentGold
          : p0.unspentGold
        : Math.round(lerp(p0.unspentGold, p1.unspentGold, alpha));

    // Case 1: Dead across entire interval -> keep pinned cleanly at death spot
    if (!p0.alive && !p1.alive) {
      return {
        participantId: p0.participantId,
        x: p0.x,
        y: p0.y,
        level,
        totalGold,
        unspentGold,
        cs,
        hpPct: 0,
        alive: false,
      };
    }

    // Case 2: Dies during interval -> stay alive until death event, then snap to death spot
    if (p0.alive && !p1.alive) {
      const deathEvent = findDeathEventInWindow(
        events,
        p0.participantId,
        s0.timestampSec,
        s1.timestampSec,
      );
      const deathTime = deathEvent ? deathEvent.timestampSec : s0.timestampSec + span * 0.5;
      const deathX =
        deathEvent && Number.isFinite(deathEvent.x) && deathEvent.x > 0 ? deathEvent.x : p1.x;
      const deathY =
        deathEvent && Number.isFinite(deathEvent.y) && deathEvent.y > 0 ? deathEvent.y : p1.y;

      if (clampedT >= deathTime) {
        return {
          participantId: p0.participantId,
          x: deathX,
          y: deathY,
          level,
          totalGold,
          unspentGold,
          cs,
          hpPct: 0,
          alive: false,
        };
      }

      const preSpan = deathTime - s0.timestampSec;
      const preAlpha = preSpan > 0 ? Math.max(0, Math.min(1, (clampedT - s0.timestampSec) / preSpan)) : 0;
      return {
        participantId: p0.participantId,
        x: lerp(p0.x, deathX, preAlpha),
        y: lerp(p0.y, deathY, preAlpha),
        level,
        totalGold,
        unspentGold,
        cs,
        hpPct: Math.max(0, lerp(p0.hpPct, 0, preAlpha)),
        alive: true,
      };
    }

    // Case 3: Respawns during interval -> hold dead body in place, never lerp body to fountain
    if (!p0.alive && p1.alive) {
      if (alpha >= 0.85) {
        return {
          participantId: p0.participantId,
          x: p1.x,
          y: p1.y,
          level: p1.level,
          totalGold,
          unspentGold,
          cs,
          hpPct: Math.max(0, p1.hpPct),
          alive: true,
        };
      }
      return {
        participantId: p0.participantId,
        x: p0.x,
        y: p0.y,
        level,
        totalGold,
        unspentGold,
        cs,
        hpPct: 0,
        alive: false,
      };
    }

    // Case 4: Both alive -> detect recall/teleport jump so hero never streaks across walls
    const jumpDist = Math.hypot(p1.x - p0.x, p1.y - p0.y);
    const maxWalkDist = Math.max(5200, span * 550);
    if (jumpDist > maxWalkDist) {
      const target = alpha >= 0.85 ? p1 : p0;
      return {
        participantId: p0.participantId,
        x: target.x,
        y: target.y,
        level,
        totalGold,
        unspentGold,
        cs,
        hpPct: Math.max(0, target.hpPct),
        alive: true,
      };
    }

    return {
      participantId: p0.participantId,
      x: lerp(p0.x, p1.x, alpha),
      y: lerp(p0.y, p1.y, alpha),
      level,
      totalGold,
      unspentGold,
      cs,
      hpPct: Math.max(0, lerp(p0.hpPct, p1.hpPct, alpha)),
      alive: true,
    };
  });

  const stepSource = discreteFromEnd ? s1 : s0;

  return {
    timestampSec: clampedT,
    blueGold: Math.round(lerp(s0.blueGold, s1.blueGold, alpha)),
    redGold: Math.round(lerp(s0.redGold, s1.redGold, alpha)),
    wpPct: lerp(s0.wpPct, s1.wpPct, alpha),
    blueTowers: stepSource.blueTowers,
    redTowers: stepSource.redTowers,
    blueDragons: stepSource.blueDragons,
    redDragons: stepSource.redDragons,
    blueGrubs: stepSource.blueGrubs,
    redGrubs: stepSource.redGrubs,
    baronSide: stepSource.baronSide,
    participants,
  };
}

/**
 * Computes exact time-sliced kills, deaths, assists, and owned item purchases
 * for every participant at timestamp tSec.
 */
export function computeLiveStatsAtTime(
  detail: MatchDetail,
  tSec: number,
): Record<number, LiveParticipantStats> {
  const result: Record<number, LiveParticipantStats> = {};
  const t = Number.isFinite(tSec) ? tSec : 0;

  for (const p of detail.participants ?? []) {
    const ownedItems = (p.itemEvents ?? [])
      .filter((item) => item.timestampSec <= t)
      .sort((a, b) => a.timestampSec - b.timestampSec);

    result[p.participantId] = {
      participantId: p.participantId,
      kills: 0,
      deaths: 0,
      assists: 0,
      items: selectDisplayedItems(ownedItems),
    };
  }

  for (const ev of detail.events ?? []) {
    if (ev.timestampSec > t || !isKillEvent(ev)) {
      continue;
    }
    if (ev.actorId && result[ev.actorId]) {
      result[ev.actorId].kills += 1;
    }
    if (ev.targetId && result[ev.targetId]) {
      result[ev.targetId].deaths += 1;
    }
    if (ev.assisters) {
      for (const aId of ev.assisters) {
        if (result[aId]) {
          result[aId].assists += 1;
        }
      }
    }
  }

  return result;
}

/**
 * Samples trailing spatial coordinates for a participant over the past windowSec seconds
 * (ending smoothly at current timestamp tSec) for clean ±15s hero path rendering.
 */
export function sampleTrail(
  detail: MatchDetail,
  participantId: number,
  tSec: number,
  windowSec = 15,
): TrailPoint[] {
  const samples = detail.samples;
  if (!samples || samples.length === 0 || windowSec <= 0) {
    return [];
  }

  const end = Math.max(0, Math.min(samples[samples.length - 1].timestampSec, tSec));
  const start = Math.max(samples[0].timestampSec, end - windowSec);
  if (end <= start) {
    const state = interpolateSample(detail, end);
    const p = state.participants.find((item) => item.participantId === participantId);
    return p ? [{ x: p.x, y: p.y, timestampSec: end, alive: p.alive }] : [];
  }

  const steps = Math.max(8, Math.min(30, Math.ceil((end - start) / 1.25)));
  const points: TrailPoint[] = [];

  for (let i = 0; i <= steps; i += 1) {
    const sampleT = i === steps ? end : start + ((end - start) * i) / steps;
    const state = interpolateSample(detail, sampleT);
    const p = state.participants.find((item) => item.participantId === participantId);
    if (!p) {
      continue;
    }
    points.push({
      x: p.x,
      y: p.y,
      timestampSec: sampleT,
      alive: p.alive,
    });
  }

  return points;
}
