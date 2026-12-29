import type {
  CounterfactualBranch,
  CounterfactualPoint,
  ItemEvent,
  MatchDetail,
  MatchEvent,
  ParticipantSample,
  PivotPoint,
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

function clampNum(v: number, min: number, max: number): number {
  if (v < min) return min;
  if (v > max) return max;
  return v;
}

function round1(v: number): number {
  return Math.round(v * 10) / 10;
}

/**
 * Returns pivot.counterfactual when already populated with samples, or synthesizes
 * a deterministic dual-branch WP curve over [max(0, ts-10) .. min(dur, ts+90)]
 * matching the Go counterfactual engine semantics.
 */
export function ensurePivotCounterfactual(
  detail: MatchDetail,
  pivot: PivotPoint,
): CounterfactualBranch {
  if (pivot.counterfactual && Array.isArray(pivot.counterfactual.samples) && pivot.counterfactual.samples.length > 0) {
    return pivot.counterfactual;
  }

  const dur = Math.max(1, detail.summary.durationSec || 1);
  const ts = clampNum(pivot.timestampSec, 0, dur);
  const startSec = Math.max(0, Math.floor((ts - 10) / 10) * 10);
  const endSec = Math.min(dur, Math.ceil((ts + 90) / 10) * 10);
  const evalAfterSec = Math.min(dur, ts + 60);

  const actualWpStart = clampNum(interpolateSample(detail, startSec).wpPct, 3, 97);
  const actualWpAtTs = clampNum(interpolateSample(detail, ts).wpPct, 3, 97);
  const actualWpAfter = round1(clampNum(interpolateSample(detail, evalAfterSec).wpPct, 3, 97));

  const isNegative = pivot.deltaWp < 0;
  const absDelta = Math.max(4, Math.abs(pivot.deltaWp));
  const actualDrop = actualWpAtTs - actualWpAfter;

  const recoveryRatio = clampNum(0.58 + Math.min(0.14, absDelta * 0.004), 0.55, 0.75);
  const passiveRatio = clampNum(0.48 + Math.min(0.14, absDelta * 0.004), 0.45, 0.65);

  const branchMagnitude = isNegative
    ? Math.max(absDelta * recoveryRatio, Math.max(0, actualDrop) * recoveryRatio, 2.8)
    : Math.max(absDelta * passiveRatio, Math.max(0, -actualDrop) * passiveRatio, 2.4);

  const signedBranchShift = isNegative ? branchMagnitude : -branchMagnitude;

  const timestamps: number[] = [];
  for (let t = startSec; t <= endSec; t += 10) {
    timestamps.push(t);
  }
  if (timestamps.length === 0 || timestamps[timestamps.length - 1] < endSec) {
    timestamps.push(endSec);
  }

  const samples: CounterfactualPoint[] = timestamps.map((t) => {
    const actualWp = clampNum(interpolateSample(detail, t).wpPct, 3, 97);
    if (t <= startSec) {
      return { timestampSec: t, wpPct: round1(actualWpStart) };
    }
    if (t <= ts) {
      return { timestampSec: t, wpPct: round1(actualWp) };
    }
    const progress = clampNum((t - ts) / 60, 0, 1);
    const eased = 1 - Math.pow(1 - progress, 2);
    const decay = t > ts + 60 ? 1 - 0.14 * clampNum((t - (ts + 60)) / 30, 0, 1) : 1;
    const altWp = clampNum(actualWp + signedBranchShift * eased * decay, 3, 97);
    return {
      timestampSec: t,
      wpPct: round1(altWp),
    };
  });

  const optimalWpAfter = round1(clampNum(actualWpAfter + signedBranchShift, 3, 97));
  const recoveredWp = round1(optimalWpAfter - actualWpAfter);

  if (isNegative) {
    const goldSwing60s = Math.round(clampNum(950 + absDelta * 55, 950, 2400) / 50) * 50;
    return {
      titleCn: '最优止损：放资源保发育',
      summaryCn: `避开劣势接团并止损回城，60秒可追回约 +${recoveredWp.toFixed(1)}% 胜率与 +${goldSwing60s}g`,
      actualWpAfter,
      optimalWpAfter,
      recoveredWp,
      goldSwing60s,
      samples,
    };
  }

  const goldSwing60s = Math.round(clampNum(600 + absDelta * 50, 600, 1900) / 50) * 50;
  return {
    titleCn: '基线对照：错过抓机会窗口',
    summaryCn: `若保守退让未抓此窗口，60秒将少拿约 ${Math.abs(recoveredWp).toFixed(1)}% 胜率与 ${goldSwing60s}g`,
    actualWpAfter,
    optimalWpAfter,
    recoveredWp,
    goldSwing60s,
    samples,
  };
}

export interface VisionCircle {
  x: number;
  y: number;
  radius: number;
  kind: 'champion' | 'turret' | 'nexus' | 'ward';
  wardType?: string;
  side: 'blue' | 'red';
}

export interface LastSeenMarker {
  participantId: number;
  championKey: string;
  championCn: string;
  x: number;
  y: number;
  ageSec: number;
}

export interface PureBlindVisionState {
  focalSide: 'blue' | 'red';
  circles: VisionCircle[];
  visibleEnemyIds: Set<number>;
  lastSeen: LastSeenMarker[];
  activeWards: MatchEvent[];
}

function isInsideAnyCircle(x: number, y: number, circles: VisionCircle[]): boolean {
  for (let i = 0; i < circles.length; i += 1) {
    const c = circles[i];
    const dx = x - c.x;
    const dy = y - c.y;
    if (dx * dx + dy * dy <= c.radius * c.radius) {
      return true;
    }
  }
  return false;
}

function lookupParticipantPosAt(
  samples: TimelineSample[],
  participantId: number,
  tSec: number,
): { x: number; y: number; alive: boolean } | null {
  if (samples.length === 0) return null;
  const clampedT = clampNum(
    tSec,
    samples[0].timestampSec,
    samples[samples.length - 1].timestampSec,
  );
  const [s0, s1, alpha] = findBracketingSamples(samples, clampedT);
  const p0 = s0.participants.find((p) => p.participantId === participantId);
  if (!p0) return null;
  const p1 = s1.participants.find((p) => p.participantId === participantId) ?? p0;
  if (!p0.alive && !p1.alive) {
    return { x: p0.x, y: p0.y, alive: false };
  }
  if (p0.alive !== p1.alive) {
    return p0.alive ? { x: p0.x, y: p0.y, alive: alpha < 0.5 } : { x: p1.x, y: p1.y, alive: alpha >= 0.85 };
  }
  const dist = Math.hypot(p1.x - p0.x, p1.y - p0.y);
  if (dist > 5200) {
    return alpha >= 0.85 ? { x: p1.x, y: p1.y, alive: true } : { x: p0.x, y: p0.y, alive: true };
  }
  return { x: lerp(p0.x, p1.x, alpha), y: lerp(p0.y, p1.y, alpha), alive: true };
}

/**
 * Computes pure-blind first-person Fog of War state for the focal team at currentSec:
 * allied vision circles (alive champions, standing turrets, nexus/fountain, active wards),
 * visible enemy IDs, and last-seen markers scanned backward up to 45 seconds.
 */
export function computePureBlindVision(
  detail: MatchDetail,
  currentSec: number,
  standingTurrets: Array<{ side: 'blue' | 'red'; x: number; y: number }>,
): PureBlindVisionState {
  const focalParticipant =
    detail.participants.find((p) => p.isFocal) ??
    detail.participants.find((p) => p.participantId === detail.summary.focalParticipantId) ??
    detail.participants[0];

  const focalSide: 'blue' | 'red' =
    detail.summary.side === 'red' || detail.summary.side === 'blue'
      ? detail.summary.side
      : focalParticipant?.side === 'red'
        ? 'red'
        : 'blue';

  const sideByParticipantId = new Map<number, 'blue' | 'red'>();
  for (const p of detail.participants) {
    sideByParticipantId.set(p.participantId, p.side === 'red' ? 'red' : 'blue');
  }

  const circles: VisionCircle[] = [];
  const state = interpolateSample(detail, currentSec);

  // Allied nexus & fountain anchor
  const nexusCenter = focalSide === 'red' ? { x: 13450, y: 13450 } : { x: 1550, y: 1550 };
  circles.push({
    x: nexusCenter.x,
    y: nexusCenter.y,
    radius: 2100,
    kind: 'nexus',
    side: focalSide,
  });

  // Standing allied turrets
  for (let i = 0; i < standingTurrets.length; i += 1) {
    const t = standingTurrets[i];
    if (t.side !== focalSide) continue;
    circles.push({
      x: t.x,
      y: t.y,
      radius: 1100,
      kind: 'turret',
      side: focalSide,
    });
  }

  // Alive allied champions
  for (let i = 0; i < state.participants.length; i += 1) {
    const ps = state.participants[i];
    if (!ps.alive) continue;
    if (sideByParticipantId.get(ps.participantId) !== focalSide) continue;
    circles.push({
      x: ps.x,
      y: ps.y,
      radius: 1350,
      kind: 'champion',
      side: focalSide,
    });
  }

  // Active allied wards
  const activeWards: MatchEvent[] = [];
  for (const ev of detail.events ?? []) {
    if (!ev.type.toUpperCase().includes('WARD')) continue;
    const evSide: 'blue' | 'red' =
      ev.side === 'red' || ev.side === 'blue'
        ? ev.side
        : sideByParticipantId.get(ev.actorId) ?? 'blue';
    if (evSide !== focalSide) continue;
    if (ev.timestampSec > currentSec) continue;
    const isAlive = ev.expiresAtSec
      ? currentSec < ev.expiresAtSec
      : currentSec - ev.timestampSec <= 90;
    if (!isAlive) continue;
    if (ev.x === 0 && ev.y === 0) continue;

    activeWards.push(ev);
    circles.push({
      x: ev.x,
      y: ev.y,
      radius: ev.visionRadius && ev.visionRadius > 0 ? ev.visionRadius : 900,
      kind: 'ward',
      wardType: ev.wardType,
      side: focalSide,
    });
  }

  // Determine enemy visibility & last-seen markers
  const visibleEnemyIds = new Set<number>();
  const lastSeen: LastSeenMarker[] = [];
  const samples = detail.samples ?? [];
  const minScanSec = Math.max(0, currentSec - 45);
  const scanStep = 1.5;

  for (const info of detail.participants) {
    if (info.side === focalSide) continue;
    const ps = state.participants.find((p) => p.participantId === info.participantId);
    if (ps && ps.alive && isInsideAnyCircle(ps.x, ps.y, circles)) {
      visibleEnemyIds.add(info.participantId);
      continue;
    }

    // Hidden enemy -> scan backward up to 45s in 1.5s steps for most recent position inside allied vision.
    for (let t = currentSec - scanStep; t >= minScanSec; t -= scanStep) {
      const past = lookupParticipantPosAt(samples, info.participantId, t);
      if (!past || !past.alive) continue;
      if (isInsideAnyCircle(past.x, past.y, circles)) {
        lastSeen.push({
          participantId: info.participantId,
          championKey: info.championKey,
          championCn: info.championCn,
          x: past.x,
          y: past.y,
          ageSec: Math.max(1, Math.round(currentSec - t)),
        });
        break;
      }
    }
  }

  return {
    focalSide,
    circles,
    visibleEnemyIds,
    lastSeen,
    activeWards,
  };
}
