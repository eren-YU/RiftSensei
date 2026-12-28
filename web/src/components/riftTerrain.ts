export const RIFT_MAX = 15000;

export type TerrainPoint = readonly [number, number];

export interface TerrainLayerOptions {
  mode: 'terrain' | 'wireframe';
  mapImage?: HTMLImageElement | null;
}

export const BARON_PIT: { x: number; y: number } = { x: 4950, y: 10350 };
export const DRAGON_PIT: { x: number; y: number } = { x: 9866, y: 4414 };
export const BLUE_FOUNTAIN: { x: number; y: number } = { x: 420, y: 420 };
export const RED_FOUNTAIN: { x: number; y: number } = { x: 14580, y: 14580 };

export const JUNGLE_BUFFS: ReadonlyArray<{
  x: number;
  y: number;
  side: 'blue' | 'red';
  kind: 'b' | 'r';
}> = [
  { x: 3820, y: 7890, side: 'blue', kind: 'b' },
  { x: 7860, y: 4050, side: 'blue', kind: 'r' },
  { x: 11000, y: 6950, side: 'red', kind: 'b' },
  { x: 7070, y: 10820, side: 'red', kind: 'r' },
];

// Mirrors a Blue-side coordinate diagonally across Summoner's Rift center to Red side.
function mirrorPt([x, y]: TerrainPoint): TerrainPoint {
  return [RIFT_MAX - x, RIFT_MAX - y];
}

function mirrorPoly(pts: ReadonlyArray<TerrainPoint>): ReadonlyArray<TerrainPoint> {
  return pts.map(mirrorPt);
}

// Authentic base enclosure arcs with 3 distinct lane gate openings (Top / Mid / Bot).
// Angles are standard canvas screen radians (0 = right, +PI/2 = down).
const BLUE_BASE_WALL_ARCS: ReadonlyArray<readonly [number, number]> = [
  [-Math.PI * 0.44, -Math.PI * 0.30], // Between Top gate and Mid gate
  [-Math.PI * 0.20, -Math.PI * 0.06], // Between Mid gate and Bot gate
];

const RED_BASE_WALL_ARCS: ReadonlyArray<readonly [number, number]> = [
  [Math.PI * 0.56, Math.PI * 0.70], // Between Bot gate and Mid gate
  [Math.PI * 0.80, Math.PI * 0.94], // Between Mid gate and Top gate
];

// Blue-side sculpted jungle quadrant rock wall polygons (0..15000 world coords).
const BLUE_JUNGLE_WALLS: ReadonlyArray<ReadonlyArray<TerrainPoint>> = [
  // Top-side outer river wall flanking Blue buff & Gromp
  [
    [2250, 9750],
    [2700, 10850],
    [3450, 10550],
    [3350, 9450],
    [2550, 9050],
  ],
  // Blue buff back crescent ridge (separating Blue buff from mid/river)
  [
    [3250, 8450],
    [4350, 8750],
    [4650, 7750],
    [4350, 6950],
    [3650, 7100],
    [3150, 7750],
  ],
  // Wolves camp rocky peninsula
  [
    [2650, 6450],
    [3450, 6650],
    [4650, 6050],
    [4500, 5250],
    [3400, 5450],
    [2750, 5850],
  ],
  // Blue-side mid-lane north wall pocket
  [
    [5100, 7150],
    [6050, 7650],
    [6250, 7050],
    [5550, 6450],
  ],
  // Raptors L-shaped mid wall
  [
    [6450, 5650],
    [7300, 6150],
    [7550, 5600],
    [7250, 4850],
    [6650, 4950],
  ],
  // Red Brambleback curved crescent ridge
  [
    [7450, 4550],
    [8550, 4650],
    [8850, 3850],
    [8350, 3250],
    [7650, 3450],
    [7350, 4050],
  ],
  // Krugs / Bot-side outer rock ridge
  [
    [5500, 2950],
    [6400, 3750],
    [7250, 3050],
    [6950, 2350],
    [5750, 2250],
  ],
  // Bot-lane tri-brush rock island separating river entrance
  [
    [9300, 2550],
    [10450, 2850],
    [10750, 2200],
    [9650, 1950],
  ],
];

const JUNGLE_WALL_POLYGONS: ReadonlyArray<ReadonlyArray<TerrainPoint>> = [
  ...BLUE_JUNGLE_WALLS,
  ...BLUE_JUNGLE_WALLS.map(mirrorPoly),
];

// Authentic brush patches rendered with subtle diagonal micro-hatching.
const BLUE_BRUSHES: ReadonlyArray<ReadonlyArray<TerrainPoint>> = [
  // Top tri-brush
  [
    [1750, 11450],
    [2250, 11850],
    [2450, 11350],
    [1950, 10950],
  ],
  // River top-side pixel brush
  [
    [4100, 8950],
    [4550, 9250],
    [4800, 8900],
    [4350, 8600],
  ],
  // Blue-side banana brush behind Baron/river
  [
    [4650, 8250],
    [5250, 8500],
    [5400, 8000],
    [4800, 7750],
  ],
  // Mid north river brush
  [
    [6150, 8150],
    [6650, 8650],
    [6950, 8350],
    [6450, 7850],
  ],
  // Mid south river brush
  [
    [8050, 6650],
    [8550, 7150],
    [8850, 6850],
    [8350, 6350],
  ],
  // Bot-side tri-brush
  [
    [10550, 3150],
    [11050, 3550],
    [11350, 3150],
    [10850, 2750],
  ],
  // Red buff flanking brush
  [
    [8550, 4150],
    [9050, 4450],
    [9250, 4050],
    [8750, 3750],
  ],
  // Blue-side dragon-wall pixel brush
  [
    [9100, 5650],
    [9650, 5950],
    [9850, 5550],
    [9300, 5250],
  ],
  // Bot lane edge brush
  [
    [13150, 2350],
    [13650, 2750],
    [13800, 2250],
    [13300, 1950],
  ],
  // Blue buff corner brush
  [
    [3350, 8250],
    [3750, 8650],
    [4050, 8350],
    [3650, 7950],
  ],
];

const RIFT_BRUSH_POLYGONS: ReadonlyArray<ReadonlyArray<TerrainPoint>> = [
  ...BLUE_BRUSHES,
  ...BLUE_BRUSHES.map(mirrorPoly),
];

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

function buildBrushHatchPattern(
  ctx: CanvasRenderingContext2D,
  isTerrain: boolean,
): CanvasPattern | null {
  const tile = document.createElement('canvas');
  tile.width = 8;
  tile.height = 8;
  const tctx = tile.getContext('2d');
  if (!tctx) return null;
  tctx.strokeStyle = isTerrain
    ? 'rgba(16, 185, 129, 0.24)'
    : 'rgba(161, 161, 170, 0.16)';
  tctx.lineWidth = 1;
  tctx.beginPath();
  tctx.moveTo(-1, 9);
  tctx.lineTo(9, -1);
  tctx.stroke();
  tctx.beginPath();
  tctx.moveTo(-1, 1);
  tctx.lineTo(1, -1);
  tctx.stroke();
  tctx.beginPath();
  tctx.moveTo(7, 9);
  tctx.lineTo(9, 7);
  tctx.stroke();
  return ctx.createPattern(tile, 'repeat');
}

function traceSmoothPolygon(
  ctx: CanvasRenderingContext2D,
  pts: ReadonlyArray<TerrainPoint>,
  wx: (x: number) => number,
  wy: (y: number) => number,
): void {
  const n = pts.length;
  if (n < 3) return;
  const startMidX = (wx(pts[n - 1][0]) + wx(pts[0][0])) / 2;
  const startMidY = (wy(pts[n - 1][1]) + wy(pts[0][1])) / 2;
  ctx.beginPath();
  ctx.moveTo(startMidX, startMidY);
  for (let i = 0; i < n; i += 1) {
    const cur = pts[i];
    const next = pts[(i + 1) % n];
    const midX = (wx(cur[0]) + wx(next[0])) / 2;
    const midY = (wy(cur[1]) + wy(next[1])) / 2;
    ctx.quadraticCurveTo(wx(cur[0]), wy(cur[1]), midX, midY);
  }
  ctx.closePath();
}

/**
 * Renders the static graphite-dark Summoner's Rift architectural terrain canvas.
 * In `'terrain'` mode, blends an optional dark-luminance map texture underneath
 * sculpted rock walls, open-gate bases, pit crescents, and micro-hatched brushes.
 */
export function buildRiftTerrainCanvas(
  boardSize: number,
  dpr: number,
  options: TerrainLayerOptions,
): HTMLCanvasElement {
  const off = document.createElement('canvas');
  off.width = Math.max(1, Math.round(boardSize * dpr));
  off.height = Math.max(1, Math.round(boardSize * dpr));
  const ctx = off.getContext('2d');
  if (!ctx) return off;

  ctx.scale(dpr, dpr);
  const s = boardSize;
  const wx = (x: number): number => (x / RIFT_MAX) * s;
  const wy = (y: number): number => (1 - y / RIFT_MAX) * s;
  const radius = s * 0.024;
  const isTerrain = options.mode === 'terrain';
  const hasMapTexture =
    isTerrain &&
    options.mapImage !== undefined &&
    options.mapImage !== null &&
    options.mapImage.complete &&
    options.mapImage.naturalWidth > 0;

  // Base obsidian slab clip
  traceRoundedRect(ctx, 0, 0, s, s, radius);
  ctx.fillStyle = '#0B0B0F';
  ctx.fill();
  ctx.save();
  ctx.clip();

  // Optional dark-luminance official Summoner's Rift minimap backdrop in terrain mode
  if (hasMapTexture && options.mapImage) {
    ctx.save();
    ctx.filter = 'grayscale(0.78) brightness(0.46) contrast(1.18)';
    ctx.globalAlpha = 0.56;
    ctx.drawImage(options.mapImage, 0, 0, s, s);
    ctx.restore();

    // Subtle monochrome obsidian wash to maintain Apple / Linear tonal discipline
    ctx.fillStyle = 'rgba(9, 9, 13, 0.42)';
    ctx.fillRect(0, 0, s, s);
  }

  // Subtle Blue-SW to Red-NE ambient polarity gradient
  const baseGrad = ctx.createLinearGradient(0, s, s, 0);
  baseGrad.addColorStop(0, 'rgba(59, 130, 246, 0.065)');
  baseGrad.addColorStop(0.28, 'rgba(11, 11, 15, 0)');
  baseGrad.addColorStop(0.72, 'rgba(11, 11, 15, 0)');
  baseGrad.addColorStop(1, 'rgba(239, 68, 68, 0.065)');
  ctx.fillStyle = baseGrad;
  ctx.fillRect(0, 0, s, s);

  // Fine CAD coordinate grid
  ctx.strokeStyle = hasMapTexture
    ? 'rgba(255, 255, 255, 0.02)'
    : 'rgba(255, 255, 255, 0.024)';
  ctx.lineWidth = 1;
  for (let g = 2500; g < RIFT_MAX; g += 2500) {
    const gx = Math.round(wx(g)) + 0.5;
    const gy = Math.round(wy(g)) + 0.5;
    ctx.beginPath();
    ctx.moveTo(gx, 0);
    ctx.lineTo(gx, s);
    ctx.stroke();
    ctx.beginPath();
    ctx.moveTo(0, gy);
    ctx.lineTo(s, gy);
    ctx.stroke();
  }

  // Diagonal recessed River band
  ctx.save();
  ctx.beginPath();
  ctx.moveTo(wx(1400), wy(13600));
  ctx.lineTo(wx(13600), wy(1400));
  ctx.strokeStyle = hasMapTexture ? 'rgba(11, 18, 28, 0.5)' : '#0D121A';
  ctx.lineWidth = s * 0.098;
  ctx.lineCap = 'round';
  ctx.stroke();

  // Soft river center sheen
  ctx.beginPath();
  ctx.moveTo(wx(1650), wy(13350));
  ctx.lineTo(wx(13350), wy(1650));
  ctx.strokeStyle = 'rgba(56, 189, 248, 0.04)';
  ctx.lineWidth = s * 0.056;
  ctx.stroke();

  // Dashed river bank hairlines
  const offset = s * 0.049;
  const diagN = Math.SQRT1_2 * offset;
  ctx.strokeStyle = 'rgba(148, 163, 184, 0.09)';
  ctx.lineWidth = 1;
  ctx.setLineDash([3, 5]);
  ctx.beginPath();
  ctx.moveTo(wx(1650) - diagN, wy(13350) - diagN);
  ctx.lineTo(wx(13350) - diagN, wy(1650) - diagN);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(wx(1650) + diagN, wy(13350) + diagN);
  ctx.lineTo(wx(13350) + diagN, wy(1650) + diagN);
  ctx.stroke();
  ctx.setLineDash([]);
  ctx.restore();

  // Lane corridors
  const drawLane = (
    pts: ReadonlyArray<TerrainPoint>,
    widthRatio: number,
  ): void => {
    ctx.beginPath();
    pts.forEach(([px, py], i) => {
      if (i === 0) ctx.moveTo(wx(px), wy(py));
      else ctx.lineTo(wx(px), wy(py));
    });
    ctx.strokeStyle = hasMapTexture
      ? 'rgba(255, 255, 255, 0.022)'
      : 'rgba(255, 255, 255, 0.032)';
    ctx.lineWidth = s * widthRatio;
    ctx.lineJoin = 'round';
    ctx.lineCap = 'round';
    ctx.stroke();

    ctx.strokeStyle = 'rgba(255, 255, 255, 0.062)';
    ctx.lineWidth = 1;
    ctx.stroke();
  };

  drawLane(
    [
      [1250, 3200],
      [1250, 13450],
      [11800, 13450],
    ],
    0.054,
  );
  drawLane(
    [
      [2700, 2700],
      [12300, 12300],
    ],
    0.054,
  );
  drawLane(
    [
      [3200, 1250],
      [13450, 1250],
      [13450, 11800],
    ],
    0.054,
  );

  // Subtle recessed brush zones with diagonal micro-hatch
  const hatch = buildBrushHatchPattern(ctx, isTerrain);
  ctx.save();
  for (const brush of RIFT_BRUSH_POLYGONS) {
    traceSmoothPolygon(ctx, brush, wx, wy);
    ctx.fillStyle = isTerrain
      ? 'rgba(16, 185, 129, 0.065)'
      : 'rgba(255, 255, 255, 0.02)';
    ctx.fill();
    if (hatch) {
      ctx.fillStyle = hatch;
      ctx.fill();
    }
    ctx.strokeStyle = isTerrain
      ? 'rgba(16, 185, 129, 0.17)'
      : 'rgba(255, 255, 255, 0.06)';
    ctx.lineWidth = 0.8;
    ctx.stroke();
  }
  ctx.restore();

  // Authentic sculpted jungle rock wall polygons (subtle graphite elevation + bevel)
  ctx.save();
  for (const wall of JUNGLE_WALL_POLYGONS) {
    // Contact shadow slightly down-right
    ctx.save();
    ctx.translate(1.2, 1.8);
    traceSmoothPolygon(ctx, wall, wx, wy);
    ctx.fillStyle = 'rgba(0, 0, 0, 0.36)';
    ctx.fill();
    ctx.restore();

    traceSmoothPolygon(ctx, wall, wx, wy);
    ctx.fillStyle = isTerrain
      ? 'rgba(20, 20, 26, 0.86)'
      : 'rgba(16, 16, 22, 0.92)';
    ctx.fill();
    ctx.strokeStyle = isTerrain
      ? 'rgba(255, 255, 255, 0.088)'
      : 'rgba(255, 255, 255, 0.065)';
    ctx.lineWidth = 1;
    ctx.stroke();
  }
  ctx.restore();

  // Alcoves (top-left & bottom-right corners)
  const drawAlcove = (ax: number, ay: number): void => {
    ctx.beginPath();
    ctx.arc(wx(ax), wy(ay), s * 0.044, 0, Math.PI * 2);
    ctx.fillStyle = 'rgba(255, 255, 255, 0.02)';
    ctx.fill();
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.065)';
    ctx.lineWidth = 1;
    ctx.stroke();
  };
  drawAlcove(750, 14250);
  drawAlcove(14250, 750);

  // Base enclosures with authentic 3-lane gates
  const drawBase = (
    cx: number,
    cy: number,
    nx: number,
    ny: number,
    fx: number,
    fy: number,
    accent: string,
    accentSoft: string,
    wallArcs: ReadonlyArray<readonly [number, number]>,
    innerStart: number,
    innerEnd: number,
  ): void => {
    // Sculpted thick gate walls between top/mid/bot entrances
    for (const [startA, endA] of wallArcs) {
      ctx.beginPath();
      ctx.arc(wx(cx), wy(cy), s * 0.258, startA, endA);
      ctx.strokeStyle = 'rgba(22, 22, 28, 0.92)';
      ctx.lineWidth = Math.max(4, s * 0.014);
      ctx.lineCap = 'round';
      ctx.stroke();

      ctx.beginPath();
      ctx.arc(wx(cx), wy(cy), s * 0.258, startA, endA);
      ctx.strokeStyle = accentSoft;
      ctx.lineWidth = 1.25;
      ctx.stroke();
    }

    // Inner base terrace ring
    ctx.beginPath();
    ctx.arc(wx(cx), wy(cy), s * 0.194, innerStart, innerEnd);
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.062)';
    ctx.lineWidth = 1;
    ctx.stroke();

    // Nexus crystal ring
    ctx.beginPath();
    ctx.arc(wx(nx), wy(ny), s * 0.022, 0, Math.PI * 2);
    ctx.fillStyle = accentSoft;
    ctx.fill();
    ctx.strokeStyle = accent;
    ctx.lineWidth = 1.25;
    ctx.stroke();

    // Fountain platform dot
    ctx.beginPath();
    ctx.arc(wx(fx), wy(fy), s * 0.011, 0, Math.PI * 2);
    ctx.fillStyle = accent;
    ctx.globalAlpha = 0.6;
    ctx.fill();
    ctx.globalAlpha = 1;
  };

  drawBase(
    0,
    0,
    1580,
    1580,
    BLUE_FOUNTAIN.x,
    BLUE_FOUNTAIN.y,
    'rgba(59, 130, 246, 0.72)',
    'rgba(59, 130, 246, 0.19)',
    BLUE_BASE_WALL_ARCS,
    -Math.PI / 2,
    0,
  );
  drawBase(
    RIFT_MAX,
    RIFT_MAX,
    13420,
    13420,
    RED_FOUNTAIN.x,
    RED_FOUNTAIN.y,
    'rgba(239, 68, 68, 0.72)',
    'rgba(239, 68, 68, 0.19)',
    RED_BASE_WALL_ARCS,
    Math.PI / 2,
    Math.PI,
  );

  // Subtle Jungle buff architectural markers
  for (const b of JUNGLE_BUFFS) {
    ctx.beginPath();
    ctx.arc(wx(b.x), wy(b.y), Math.max(2.5, s * 0.0052), 0, Math.PI * 2);
    ctx.fillStyle =
      b.kind === 'b' ? 'rgba(59, 130, 246, 0.28)' : 'rgba(239, 68, 68, 0.26)';
    ctx.fill();
    ctx.beginPath();
    ctx.arc(wx(b.x), wy(b.y), Math.max(5.5, s * 0.011), 0, Math.PI * 2);
    ctx.strokeStyle =
      b.kind === 'b' ? 'rgba(59, 130, 246, 0.18)' : 'rgba(239, 68, 68, 0.16)';
    ctx.lineWidth = 1;
    ctx.stroke();
  }

  // Objective pit crescents (Baron opens SE toward river; Dragon opens NW toward river)
  const drawPit = (pt: { x: number; y: number }, openAngle: number): void => {
    const px = wx(pt.x);
    const py = wy(pt.y);
    const pr = s * 0.045;
    const wallStart = openAngle + 0.78;
    const wallEnd = openAngle + Math.PI * 2 - 0.78;

    ctx.beginPath();
    ctx.arc(px, py, pr, 0, Math.PI * 2);
    ctx.fillStyle = hasMapTexture ? 'rgba(7, 8, 12, 0.74)' : '#07080B';
    ctx.fill();

    // Sculpted thick horseshoe pit rock wall
    ctx.beginPath();
    ctx.arc(px, py, pr, wallStart, wallEnd);
    ctx.strokeStyle = 'rgba(26, 26, 33, 0.94)';
    ctx.lineWidth = Math.max(4, s * 0.012);
    ctx.lineCap = 'round';
    ctx.stroke();

    ctx.beginPath();
    ctx.arc(px, py, pr, wallStart, wallEnd);
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.19)';
    ctx.lineWidth = 1.4;
    ctx.lineCap = 'round';
    ctx.stroke();

    // Subtle inner dashed amber objective circle
    ctx.beginPath();
    ctx.arc(px, py, pr * 0.62, 0, Math.PI * 2);
    ctx.strokeStyle = 'rgba(245, 158, 11, 0.2)';
    ctx.lineWidth = 1;
    ctx.setLineDash([2, 4]);
    ctx.stroke();
    ctx.setLineDash([]);

    ctx.beginPath();
    ctx.arc(px, py, 2.1, 0, Math.PI * 2);
    ctx.fillStyle = 'rgba(245, 158, 11, 0.5)';
    ctx.fill();
  };

  drawPit(BARON_PIT, Math.PI * 0.25); // SE river mouth
  drawPit(DRAGON_PIT, -Math.PI * 0.75); // NW river mouth

  // Subtle corner drafting hairlines inside border
  const tickLen = Math.max(8, s * 0.022);
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.2)';
  ctx.lineWidth = 1;
  const inset = 10;
  ctx.beginPath();
  ctx.moveTo(inset, inset + tickLen);
  ctx.lineTo(inset, inset);
  ctx.lineTo(inset + tickLen, inset);
  ctx.moveTo(s - inset - tickLen, inset);
  ctx.lineTo(s - inset, inset);
  ctx.lineTo(s - inset, inset + tickLen);
  ctx.moveTo(inset, s - inset - tickLen);
  ctx.lineTo(inset, s - inset);
  ctx.lineTo(inset + tickLen, s - inset);
  ctx.moveTo(s - inset - tickLen, s - inset);
  ctx.lineTo(s - inset, s - inset);
  ctx.lineTo(s - inset, s - inset - tickLen);
  ctx.stroke();

  ctx.restore();

  // Outer crisp hairline frame
  traceRoundedRect(ctx, 0.5, 0.5, s - 1, s - 1, radius);
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.09)';
  ctx.lineWidth = 1;
  ctx.stroke();

  return off;
}
