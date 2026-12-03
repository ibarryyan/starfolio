// Canvas renderer for the yearly report card.
//
// The card is drawn at 1080 × 1920: the exact 9:16 of a phone screen, so it
// fills a story or a full-screen chat preview edge to edge with no letterboxing.
// Every measurement is in the card's own pixel space, so the result is identical
// on every device.
//
// Layout uses fixed bands instead of a running y offset. A cursor-based layout
// silently overflows when one block grows (the interest labels wrap to two
// rows, for instance); bands pin the footer to the bottom and let the middle
// absorb the slack, so no data shape can push text off the card.

import { drawQRCode } from './qrcode.js';

const W = 1080;
const H = 1920;

// Card palette, hard-coded rather than read from CSS variables: a PNG taken
// from the site must keep its own colours even when the browser theme differs,
// and canvas cannot resolve a live theme anyway.
//
// The card is light on purpose, against the site's near-black UI. A share image
// spends its life inside other people's chat windows, most of them white; a
// pale blue card keeps its edges there instead of turning into a black
// rectangle in a preview strip, and a light ground is what lets ink text stay
// crisp after the platform re-compresses the screenshot.
const C = {
  ink: '#08182d',
  text: '#0d2442',
  muted: '#44648c',
  faint: '#5e7ea3',
  accent: '#0a55c8',
  accentBright: '#0c92e6',
  amber: '#a4620a',
  track: 'rgba(8,24,45,0.08)',
};

// The fixed AI category set, mirrored from internal/ai.Categories. Names and
// colours live here so the card does not depend on the site's CATEGORY_META
// drifting out from under a cached PNG.
const CATS = {
  ai: { name: 'AI / 机器学习', color: '#6d4ae8' },
  frontend: { name: '前端 / 界面', color: '#0b83d4' },
  backend: { name: '后端 / 服务', color: '#0e9a63' },
  mobile: { name: '移动端', color: '#db4a91' },
  data: { name: '数据 / 数据库', color: '#cf8a08' },
  devops: { name: 'DevOps / 基础设施', color: '#0b96ac' },
  tools: { name: '开发工具 / 效率', color: '#2f68b8' },
  systems: { name: '系统 / 底层', color: '#d84a66' },
  security: { name: '安全 / 隐私', color: '#bd4a63' },
  learning: { name: '学习 / 资源', color: '#b07be0' },
  other: { name: '其他', color: '#93a7bd' },
};

const FONT_DISPLAY = '"Chakra Petch", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
const FONT_BODY = '"Inter Tight", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
const FONT_MONO = '"IBM Plex Mono", ui-monospace, "SF Mono", Menlo, Consolas, monospace';

const PAD = 88;
const INNER = W - PAD * 2;

// --- bands -------------------------------------------------------------------
// Fixed anchors, not a running cursor: a cursor silently overflows whenever one
// block grows (the interest legend wraps to two rows on some data sets), and the
// overflow lands on the footer. The vertical budget, top to bottom. The extra
// 480px over the old 3:4 card is not padding — it buys the QR block at the
// bottom, which is the whole reason a 9:16 card exists: a story-sized image has
// to be actionable, not just pretty.
//
//   masthead      120   rule 152
//   title         212
//   hero label    300   hero baseline 440 (150px numerals)
//   facts         556   numbers 604, labels 642
//   langs head    690   label 722, rows from 738, four rows of 55 end at 958
//   cats head    1004   label 1036, bar 1068→1096, legend 1134 / 1184
//   rhythm head  1234   label 1266, peak tag ~1302, chart 1316→1396, axis 1428
//   footer head  1472   label 1504, rows 1542/1588 and 1638/1678
//   qr rule      1712   tile 1742→1872 (130px), captions 1786/1824/1856
//                       (H = 1920, so 48px of bottom air)
const BAND = {
  masthead: 120,
  title: 212,
  heroLabel: 300,
  hero: 440,
  facts: 556,
  langs: 690,
  cats: 1004,
  rhythm: 1234,
  footer: 1472,
  qr: 1712,
};

// Rows stay tight: a 9:16 card is read at arm's length on a phone, so 64px
// between labels is already generous on a taller canvas. The floor is set by
// the 4-row case, which still has to clear the next section rule.
const LANG_STEP = 64;
const CHART_H = 80;

// Language bar ramp: rank one is the deepest accent, later rows cool towards
// the track colour. Each entry is a start/end pair so the bar itself carries a
// gradient — the rank is already encoded in the width, so the colour should
// recede, not repeat.
//
// The darkest stop of every row stays deep: fading only the *light* end keeps
// the fourth bar visible, while fading the whole bar (the earlier approach)
// turned it into a slightly tinted track that read as a missing row.
const LANG_RAMP = [
  ['#052e78', '#1a8ad8'],
  ['#0a4590', '#2a95dc'],
  ['#0f5299', '#3a9fdf'],
  ['#1560a2', '#49a9e2'],
];

// Gradient shorthand: every coloured element on the card is a gradient, so the
// stop lists are easier to read as data than as a chain of addColorStop calls.
function linear(ctx, x0, y0, x1, y1, stops) {
  const g = ctx.createLinearGradient(x0, y0, x1, y1);
  for (const [pos, color] of stops) g.addColorStop(pos, color);
  return g;
}

function group(n) {
  return String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

// Share cards favour a compact magnitude over six digits: 39.5 万 says more at
// a glance than 395,172, and 1.3 亿 says more than 12,894 万 — without the top
// range a repo with a hundred million stars printed as five digits plus a unit
// the reader has to re-parse.
function bigNumber(n) {
  if (n >= 100000000) {
    return `${(n / 100000000).toFixed(1).replace(/\.0$/, '')} 亿`;
  }
  if (n >= 10000) {
    const wan = n / 10000;
    return `${wan >= 100 ? Math.round(wan) : wan.toFixed(1).replace(/\.0$/, '')} 万`;
  }
  return group(n);
}

function pct(part, whole) {
  if (!whole) return '0%';
  return `${Math.round((part / whole) * 100)}%`;
}

function roundRect(ctx, x, y, w, h, r) {
  const rr = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + rr, y);
  ctx.arcTo(x + w, y, x + w, y + h, rr);
  ctx.arcTo(x + w, y + h, x, y + h, rr);
  ctx.arcTo(x, y + h, x, y, rr);
  ctx.arcTo(x, y, x + w, y, rr);
  ctx.closePath();
}

// Letter-spaced small caps: the card's only "instrument" texture.
function tracked(ctx, value, x, y, size, color, spacing = 0, align = 'left', weight = 600) {
  ctx.save();
  ctx.font = `${weight} ${size}px ${FONT_MONO}`;
  ctx.fillStyle = color;
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';
  const chars = [...value];
  const total = chars.reduce((sum, ch) => sum + ctx.measureText(ch).width + spacing, -spacing);
  let cx = align === 'center' ? x - total / 2 : align === 'right' ? x - total : x;
  for (const ch of chars) {
    ctx.fillText(ch, cx, y);
    cx += ctx.measureText(ch).width + spacing;
  }
  ctx.restore();
}

function text(ctx, value, x, y, opts = {}) {
  const {
    size = 28, weight = 400, color = C.text, font = FONT_BODY,
    align = 'left', gradient = null,
  } = opts;
  ctx.save();
  ctx.font = `${weight} ${size}px ${font}`;
  ctx.fillStyle = gradient || color;
  ctx.textAlign = align;
  ctx.textBaseline = 'alphabetic';
  ctx.fillText(value, x, y);
  ctx.restore();
}

function measure(ctx, value, size, weight = 400, font = FONT_BODY) {
  ctx.save();
  ctx.font = `${weight} ${size}px ${font}`;
  const w = ctx.measureText(value).width;
  ctx.restore();
  return w;
}

// One-line clipper for repo names and category labels that can overrun.
function clip(ctx, value, maxWidth, size = 28, weight = 400, font = FONT_BODY) {
  ctx.save();
  ctx.font = `${weight} ${size}px ${font}`;
  if (ctx.measureText(value).width <= maxWidth) {
    ctx.restore();
    return value;
  }
  let out = value;
  while (out.length > 1 && ctx.measureText(`${out}…`).width > maxWidth) out = out.slice(0, -1);
  ctx.restore();
  return `${out}…`;
}

// Rules fade towards the right edge: a uniform hairline across 900px reads as a
// table border, a tapering one reads as a drawn line.
function rule(ctx, y) {
  const g = linear(ctx, PAD, 0, W - PAD, 0, [
    [0, 'rgba(10,27,51,0.24)'],
    [0.62, 'rgba(10,27,51,0.10)'],
    [1, 'rgba(10,27,51,0)'],
  ]);
  ctx.fillStyle = g;
  ctx.fillRect(PAD, y, INNER, 1);
}

// Section rule plus a tracked label, sitting on the rule itself so the label
// never competes with the content beneath it.
//
// The label gets a small gradient chip before it: a lone tracked line on a pale
// ground is almost invisible at thumbnail size, while a 14px accent dash anchors
// the section without adding a box.
function sectionHead(ctx, label, y) {
  rule(ctx, y);
  const chip = linear(ctx, PAD, 0, PAD + 14, 0, [[0, C.accent], [1, C.accentBright]]);
  ctx.fillStyle = chip;
  roundRect(ctx, PAD, y + 18, 3.5, 16, 2);
  ctx.fill();
  tracked(ctx, label, PAD + 13, y + 32, 17, C.muted, 3.2);
}

// The backdrop: a pale blue gradient lit from several directions, crossed by
// soft light streaks, with dust and a couple of star glints. All of it is
// low-contrast on purpose — the card is read at arm's length on a phone, so the
// texture has to be felt before it is noticed, and nothing may compete with the
// numbers.
//
// No hard stops anywhere: every shape is a radial or a rotated linear gradient
// with a transparent end, because a gradient that simply *ends* leaves a seam
// that reads as a printing defect at 1080px.
function drawBackdrop(ctx, seed) {
  const base = linear(ctx, 0, 0, W * 0.7, H, [
    [0, '#ffffff'],
    [0.18, '#f4f9ff'],
    [0.44, '#dcecff'],
    [0.70, '#bed9f7'],
    [1, '#9cc4ef'],
  ]);
  ctx.fillStyle = base;
  ctx.fillRect(0, 0, W, H);

  // White bloom at the top keeps the masthead airy and stops the pale blue from
  // going grey in the upper third.
  const bloom = ctx.createRadialGradient(W * 0.28, -H * 0.06, 0, W * 0.28, -H * 0.06, W * 0.95);
  bloom.addColorStop(0, 'rgba(255,255,255,0.95)');
  bloom.addColorStop(0.55, 'rgba(255,255,255,0.45)');
  bloom.addColorStop(1, 'rgba(255,255,255,0)');
  ctx.fillStyle = bloom;
  ctx.fillRect(0, 0, W, H);

  // Azure light from the right edge, and a deeper blue rising from the footer:
  // the top-white / bottom-cool arrangement is what makes the ramp read as a
  // light source rather than as a fill. Each blob has explicit stops instead of
  // a computed mid-alpha — a regexp-built colour string silently produced a
  // muddy grey when the alpha did not parse.
  const blobs = [
    { x: W * 1.04, y: H * 0.26, r: W * 0.74, stops: [
      [0, 'rgba(120,196,255,0.46)'], [0.55, 'rgba(120,196,255,0.10)'], [1, 'rgba(120,196,255,0)'],
    ] },
    { x: W * -0.04, y: H * 0.52, r: W * 0.62, stops: [
      [0, 'rgba(150,205,255,0.32)'], [0.6, 'rgba(150,205,255,0.06)'], [1, 'rgba(150,205,255,0)'],
    ] },
    { x: W * 0.10, y: H * 0.92, r: W * 0.88, stops: [
      [0, 'rgba(58,128,222,0.30)'], [0.55, 'rgba(58,128,222,0.07)'], [1, 'rgba(58,128,222,0)'],
    ] },
    { x: W * 0.94, y: H * 0.98, r: W * 0.66, stops: [
      [0, 'rgba(30,96,190,0.34)'], [0.5, 'rgba(30,96,190,0.08)'], [1, 'rgba(30,96,190,0)'],
    ] },
  ];
  for (const b of blobs) {
    const g = ctx.createRadialGradient(b.x, b.y, 0, b.x, b.y, b.r);
    for (const [pos, color] of b.stops) g.addColorStop(pos, color);
    ctx.fillStyle = g;
    ctx.fillRect(0, 0, W, H);
  }

  // Diagonal light streaks: the "炫酷" of the card, but quiet. Three wide bands
  // at 5–10% opacity crossing the canvas at a shallow angle suggest a sheen
  // sliding across glass — visible in motion, invisible as clutter.
  ctx.save();
  const bands = [
    { y: H * 0.10, h: 210, a: 0.30 },
    { y: H * 0.46, h: 300, a: 0.16 },
    { y: H * 0.72, h: 160, a: 0.22 },
  ];
  ctx.translate(W / 2, H / 2);
  ctx.rotate(-0.36);
  ctx.translate(-W / 2, -H / 2);
  for (const b of bands) {
    const g = ctx.createLinearGradient(0, b.y, W, b.y + b.h);
    g.addColorStop(0, 'rgba(255,255,255,0)');
    g.addColorStop(0.45, `rgba(255,255,255,${b.a})`);
    g.addColorStop(0.7, `rgba(255,255,255,${b.a * 0.55})`);
    g.addColorStop(1, 'rgba(255,255,255,0)');
    ctx.fillStyle = g;
    ctx.fillRect(-W * 0.4, b.y, W * 1.8, b.h);
  }
  ctx.restore();

  // Orbit: one arc of a very large circle, low alpha. A single curve through
  // an otherwise empty quadrant is the cheapest way to imply "star chart" —
  // the card is an annual constellation, not a dashboard.
  ctx.save();
  ctx.strokeStyle = 'rgba(24,88,178,0.16)';
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  ctx.arc(W * 0.98, H * 0.62, W * 0.92, Math.PI * 0.62, Math.PI * 1.18);
  ctx.stroke();
  ctx.restore();

  // Dust instead of stars: on a pale ground a bright dot is invisible, a faint
  // ink dot reads as grain and keeps the surface from looking like a flat ramp.
  // Seeded so one user always gets the same card.
  let s = (seed >>> 0) || 1;
  const rand = () => {
    s ^= s << 13; s >>>= 0;
    s ^= s >> 17;
    s ^= s << 5; s >>>= 0;
    return s / 4294967296;
  };
  for (let i = 0; i < 220; i++) {
    const x = rand() * W;
    const y = rand() * H;
    // Keep clear of the content column: a dot inside a line of text reads as a
    // stray glyph or a rendering artefact, which is worse than the texture is
    // good. The mask keeps them in the gutters and margins.
    if (x > PAD - 30 && x < W - PAD + 30 && y > 140 && y < BAND.qr - 10) continue;
    const r = rand() < 0.86 ? rand() * 1.0 + 0.35 : rand() * 1.5 + 0.9;
    const a = (rand() * 0.16 + 0.04).toFixed(2);
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fillStyle = `rgba(16,48,92,${a})`;
    ctx.fill();
  }

  // Four-point glints in the margins only. Placed deterministically at
  // hand-picked spots: random ones land one pixel from a bar and look like dirt.
  for (const g of [
    { x: 44, y: 622, r: 15, a: 0.5 },
    { x: W - 40, y: 1088, r: 20, a: 0.42 },
    { x: 52, y: 1404, r: 12, a: 0.4 },
    { x: W - 56, y: 1452, r: 9, a: 0.34 },
  ]) {
    ctx.save();
    ctx.translate(g.x, g.y);
    const rg = ctx.createRadialGradient(0, 0, 0, 0, 0, g.r * 2.4);
    rg.addColorStop(0, `rgba(255,255,255,${g.a})`);
    rg.addColorStop(1, 'rgba(255,255,255,0)');
    ctx.fillStyle = rg;
    ctx.fillRect(-g.r * 2.4, -g.r * 2.4, g.r * 4.8, g.r * 4.8);
    ctx.fillStyle = `rgba(255,255,255,${g.a + 0.35})`;
    ctx.beginPath();
    ctx.moveTo(0, -g.r);
    ctx.quadraticCurveTo(g.r * 0.16, -g.r * 0.16, g.r, 0);
    ctx.quadraticCurveTo(g.r * 0.16, g.r * 0.16, 0, g.r);
    ctx.quadraticCurveTo(-g.r * 0.16, g.r * 0.16, -g.r, 0);
    ctx.quadraticCurveTo(-g.r * 0.16, -g.r * 0.16, 0, -g.r);
    ctx.fill();
    ctx.restore();
  }
}

// --- empty year --------------------------------------------------------------

// A year with nothing saved still gets a card, but it explains the gap instead
// of rendering a template full of zeros — which reads like a broken export.
//
// The layout reuses the main card's skeleton (masthead, hero, body, QR) rather
// than centring a lonely two-line block: an empty card is still a poster, and a
// poster whose content floats in the middle of a thousand empty pixels reads as
// a render that stopped halfway.
function drawEmpty(ctx, stats, user, site) {
  drawBackdrop(ctx, 7);
  tracked(ctx, 'STARFOLIO', PAD, BAND.masthead, 20, C.muted, 3.8);
  tracked(ctx, String(stats.year), W - PAD, BAND.masthead, 20, C.muted, 3.8, 'right');
  rule(ctx, 152);

  // A ghost numeral takes the hero's place: it gives the empty card a focal
  // point and keeps both cards on one composition, instead of the empty one
  // inventing a layout of its own.
  const ghostSize = 210;
  ctx.save();
  ctx.font = `700 ${ghostSize}px ${FONT_DISPLAY}`;
  ctx.textBaseline = 'alphabetic';
  ctx.textAlign = 'left';
  const grad = linear(ctx, PAD, BAND.hero - ghostSize * 0.74, PAD, BAND.hero, [
    [0, 'rgba(74,132,214,0.52)'],
    [1, 'rgba(74,132,214,0.10)'],
  ]);
  ctx.fillStyle = grad;
  ctx.fillText('0', PAD, BAND.hero);
  const zeroW = ctx.measureText('0').width;
  ctx.restore();

  text(ctx, `${user}的年度星图`, PAD, BAND.title, { size: 34, weight: 500, color: C.muted });
  text(ctx, '这一年，你收藏了', PAD, BAND.heroLabel, { size: 34, color: C.muted });
  text(ctx, '个仓库', PAD + zeroW + 26, BAND.hero - 8, { size: 34, color: C.muted });

  // Where the breakdown blocks would be, a glass panel states the situation and
  // the fix. Its height is derived from its contents and then centred in the
  // band: stretching the panel to fill the whole middle left 300px of empty
  // glass, which reads as a card waiting for data rather than explaining why
  // there is none.
  const innerX = PAD + 56;
  const innerW = INNER - 112;
  const lines = [
    { head: '还没有这一年的记录', body: 'GitHub 上的 Star 同步之后才会出现在这里。' },
    { head: '同步只需要几秒', body: '在 Starfolio 里点一次同步，整年的记录就齐了。' },
    { head: '星图只属于你', body: '每个账号只能看到自己的数据，卡片由你决定发给谁。' },
  ];
  const itemH = 112;
  const padTop = 66;
  const padBottom = 56;
  const panelH = padTop + itemH * lines.length + padBottom;
  const bandTop = BAND.facts + 40;
  const bandBottom = BAND.qr - 50;
  const panelY = bandTop + (bandBottom - bandTop - panelH) / 2;

  ctx.save();
  const panelGrad = linear(ctx, 0, panelY, 0, panelY + panelH, [
    [0, 'rgba(255,255,255,0.80)'],
    [1, 'rgba(255,255,255,0.46)'],
  ]);
  ctx.fillStyle = panelGrad;
  ctx.shadowColor = 'rgba(12,42,88,0.10)';
  ctx.shadowBlur = 32;
  ctx.shadowOffsetY = 10;
  roundRect(ctx, PAD, panelY, INNER, panelH, 28);
  ctx.fill();
  ctx.restore();
  ctx.save();
  ctx.strokeStyle = 'rgba(255,255,255,0.9)';
  ctx.lineWidth = 1.5;
  roundRect(ctx, PAD, panelY, INNER, panelH, 28);
  ctx.stroke();
  ctx.restore();

  // Three short lines, each a sentence rather than a paragraph: the panel is
  // read on a phone, and a wall of copy inside a share image never gets read.
  lines.forEach((l, i) => {
    const ly = panelY + padTop + i * itemH;

    // A gradient bullet, not a number: numbering three unrelated facts implies
    // an order they do not have.
    const bullet = linear(ctx, innerX, 0, innerX + 10, 0, [[0, C.accent], [1, C.accentBright]]);
    ctx.fillStyle = bullet;
    ctx.beginPath();
    ctx.arc(innerX + 5, ly - 9, 5, 0, Math.PI * 2);
    ctx.fill();

    text(ctx, l.head, innerX + 26, ly, { size: 28, weight: 600 });
    text(ctx, clip(ctx, l.body, innerW - 26, 22), innerX + 26, ly + 38, {
      size: 22, color: C.muted,
    });

    // Hairline between entries: it holds the three parts together as one
    // block, which is what keeps the panel from reading as empty air with
    // three floating captions.
    if (i < lines.length - 1) {
      const ry = panelY + padTop + i * itemH + itemH - 22;
      ctx.fillStyle = 'rgba(10,55,120,0.10)';
      ctx.fillRect(innerX + 26, ry, innerW - 26, 1);
    }
  });

  // The empty card still carries the QR block: someone who receives it should
  // be able to reach the site even though there is nothing to show yet.
  drawQRBlock(ctx, site, stats);
}

// --- main card ---------------------------------------------------------------

export function drawYearCard(canvas, stats, user, siteUrl) {
  canvas.width = W;
  canvas.height = H;
  const ctx = canvas.getContext('2d');
  const site = String(siteUrl || '').trim();

  if (!stats || !stats.total) {
    drawEmpty(ctx, stats || { year: new Date().getFullYear() }, user || '我', site);
    return;
  }

  drawBackdrop(ctx, stats.year * 37 + stats.total);
  const name = user || '我';

  // Masthead: the two facts that must survive any crop.
  tracked(ctx, 'STARFOLIO', PAD, BAND.masthead, 20, C.muted, 3.8);
  tracked(ctx, String(stats.year), W - PAD, BAND.masthead, 20, C.muted, 3.8, 'right');
  rule(ctx, 152);

  // Identity: the year appears in the masthead, so the body only greets the
  // user once. Repeating it as a third headline wasted a whole band on a
  // number the reader already knows.
  //
  // No space around 的: Chinese does not space a name from its possessive, and
  // the gap the old version added read as a typo rather than as tracking.
  // Clipped: a GitHub display name can be 39 characters, which at 34px would
  // run off the canvas and behind the year in the masthead.
  text(ctx, clip(ctx, `${name}的年度星图`, INNER, 34, 500), PAD, BAND.title, {
    size: 34, weight: 500, color: C.muted,
  });

  // Hero: the one number a thumbnail still has to communicate. Filled with a
  // deep-to-bright blue gradient rather than a flat colour: at 150px a single
  // flat fill reads as a placeholder, and the gradient is the entire "poster"
  // of this card.
  text(ctx, '这一年，你收藏了', PAD, BAND.heroLabel, { size: 34, color: C.muted });
  const hero = String(stats.total);
  const heroW = measure(ctx, hero, 150, 700, FONT_DISPLAY);
  // A four-digit total at 150px already runs 400px wide; six digits would push
  // past the margin on a narrow name. Scale the numerals down to fit rather
  // than letting a big number break the poster.
  const heroRoom = INNER - 190; // leave room for the "个仓库" tail
  const heroSize = heroW > heroRoom ? Math.max(96, Math.floor(150 * (heroRoom / heroW))) : 150;
  const heroW2 = measure(ctx, hero, heroSize, 700, FONT_DISPLAY);
  const heroGrad = linear(ctx, PAD, 0, PAD + heroW2, 0, [
    [0, '#04255c'],
    [0.40, '#0a56c4'],
    [0.76, '#0f8fe8'],
    [1, '#2ab8ee'],
  ]);
  // A soft blue halo behind the numerals: the light bloom is what gives the
  // card its "glowing" poster feel.
  //
  // Two passes, not one shadowed fill. A shadow offset on the same fill leaves
  // a hard-edged duplicate under the glyphs that reads as a printing misregistration;
  // a zero-offset blurred pass underneath gives a halo with no ghost.
  ctx.save();
  ctx.shadowColor = 'rgba(26,116,222,0.34)';
  ctx.shadowBlur = Math.round(heroSize * 0.31);
  ctx.fillStyle = 'rgba(26,116,222,0.55)';
  ctx.font = `700 ${heroSize}px ${FONT_DISPLAY}`;
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';
  ctx.fillText(hero, PAD, BAND.hero);
  ctx.restore();
  text(ctx, hero, PAD, BAND.hero, { size: heroSize, weight: 700, font: FONT_DISPLAY, gradient: heroGrad });
  text(ctx, '个仓库', PAD + heroW2 + 26, BAND.hero - 8, { size: 34, color: C.muted });

  // Secondary readout: three facts, evenly spaced, no boxes. Numbers sit on a
  // shared baseline so the row reads as one instrument line.
  const facts = [
    { value: String(stats.active_days), label: '天有 Star 动作' },
    { value: String(stats.longest_streak), label: '最长连续天数' },
    { value: bigNumber(stats.sum_stars), label: '这些项目的总 Star' },
  ];
  const colW = INNER / facts.length;
  facts.forEach((f, i) => {
    const x = PAD + i * colW;
    text(ctx, f.value, x, BAND.facts + 50, {
      size: 46, weight: 700, color: C.accent, font: FONT_DISPLAY,
    });
    text(ctx, f.label, x, BAND.facts + 88, { size: 20, color: C.muted });
  });

  // --- languages -------------------------------------------------------------
  sectionHead(ctx, '语言倾向', BAND.langs);
  const langs = stats.languages.slice(0, 4);
  const langMax = langs.length ? langs[0].count : 1;
  // A row is exactly LANG_STEP tall, with the label on a fixed baseline and the
  // bar a fixed 11px under it. Two earlier versions pinned the label to the row's
  // top and the bar to the row's bottom, which left ~2px between one row's bar
  // and the next row's label — a visible collision on any two-language list.
  //
  // The slot spans from just under the heading's descenders to just above the
  // next section rule. The row pitch is capped by LANG_STEP and, when there are
  // four rows, by the slot itself; the group is then centred in whatever is
  // left. Bottom-aligning it (an earlier attempt) dropped a one-language card's
  // single row onto the next section rule.
  const slotTop = BAND.langs + 56;
  const slotBottom = BAND.cats - 44;
  const slotH = slotBottom - slotTop;
  const rowH = Math.min(LANG_STEP, Math.floor(slotH / Math.max(1, langs.length)));
  const groupH = rowH * langs.length;
  let y = slotTop + Math.floor((slotH - groupH) / 2);
  langs.forEach((l, i) => {
    const share = pct(l.count, stats.total);
    text(ctx, l.label, PAD, y + 17, { size: 26, weight: 600 });
    text(ctx, share, W - PAD, y + 17, {
      size: 22, weight: 600, color: C.muted, font: FONT_MONO, align: 'right',
    });
    // Bars are normalised to the leader, not to the total: with one dominant
    // language a share-of-total bar leaves the runners-up as invisible slivers.
    const fill = Math.max(8, (l.count / langMax) * INNER);
    ctx.fillStyle = C.track;
    roundRect(ctx, PAD, y + 28, INNER, 8, 4);
    ctx.fill();
    const [from, to] = LANG_RAMP[i] || LANG_RAMP[3];
    ctx.fillStyle = linear(ctx, PAD, 0, PAD + fill, 0, [[0, from], [1, to]]);
    roundRect(ctx, PAD, y + 28, fill, 8, 4);
    ctx.fill();
    y += rowH;
  });

  // --- interests -------------------------------------------------------------
  sectionHead(ctx, '兴趣分布', BAND.cats);
  y = BAND.cats + 64;
  const cats = stats.categories.slice(0, 5);
  const catTotal = cats.reduce((n, c) => n + c.count, 0) + stats.uncategorized;
  const segments = cats.map((c) => ({ ...c, color: CATS[c.label]?.color || C.accent }));
  if (stats.uncategorized > 0) segments.push({ label: '', count: stats.uncategorized, color: '#b3c4d8' });

  let sx = PAD;
  segments.forEach((seg, i) => {
    const w = catTotal ? (seg.count / catTotal) * INNER : 0;
    if (w <= 0) return;
    // A 3px gap keeps adjacent hues legible; the first segment starts flush.
    const x0 = sx + (i === 0 ? 0 : 3);
    const w0 = Math.max(3, w - (i === 0 ? 0 : 3));
    ctx.fillStyle = seg.color;
    roundRect(ctx, x0, y, w0, 28, 7);
    ctx.fill();
    sx += w;
  });
  y += 62;

  // Legend wraps to at most two rows: five category names plus their shares
  // rarely fit on one line at 1080px.
  let lx = PAD;
  let ly = y;
  segments.forEach((seg) => {
    // The tail bucket mixes two things: repos never classified, and the
    // low-ranked categories the top-5 cut dropped. "其他" is the honest label
    // for both; calling it "未分类" would claim a gap the data does not have.
    const label = seg.label ? CATS[seg.label]?.name || seg.label : '其他';
    const share = catTotal ? pct(seg.count, catTotal) : '0%';
    const nameW = measure(ctx, label, 26, 500);
    const shareW = measure(ctx, share, 24, 600, FONT_MONO);
    const need = 16 + 9 + nameW + 11 + shareW + 34;
    if (lx > PAD && lx + need > W - PAD) {
      lx = PAD;
      ly += 52;
    }
    ctx.fillStyle = seg.color;
    roundRect(ctx, lx, ly - 15, 13, 13, 3.5);
    ctx.fill();
    text(ctx, label, lx + 22, ly, { size: 26, weight: 500 });
    text(ctx, share, lx + 22 + nameW + 11, ly, {
      size: 24, weight: 600, color: C.muted, font: FONT_MONO,
    });
    lx += need;
  });

  // --- rhythm ----------------------------------------------------------------
  // Anchor to the band rather than to the legend's last row: the legend wraps
  // differently per data set, and letting the chart follow it is how the footer
  // used to get pushed off the card.
  sectionHead(ctx, '全年节奏', BAND.rhythm);
  // The head label sits at +34 and the peak tag floats 14px above the tallest
  // bar, so the chart is pushed far enough down that the tag cannot collide
  // with the section title when a month hits the maximum.
  y = BAND.rhythm + 82;
  const months = stats.months;
  const mMax = Math.max(...months, 1);
  const gap = 10;
  const slot = (INNER - gap * 11) / 12;
  const chartH = CHART_H;

  // Guide lines behind the bars: two hairlines turn a row of blocks into a
  // chart with a scale, without adding numbers that would clutter the row.
  for (const f of [0.34, 0.68]) {
    ctx.fillStyle = 'rgba(10,27,51,0.06)';
    ctx.fillRect(PAD, y + chartH * f, INNER, 1);
  }

  months.forEach((n, i) => {
    const bx = PAD + i * (slot + gap);
    // Zero months keep a floor bar: the row should read "no activity", not
    // "missing data".
    const h = n ? Math.max(10, (n / mMax) * chartH) : 6;
    if (n) {
      ctx.fillStyle = linear(ctx, 0, y + chartH - h, 0, y + chartH, [
        [0, '#49bdf7'],
        [1, '#0b5fd8'],
      ]);
    } else {
      ctx.fillStyle = C.track;
    }
    roundRect(ctx, bx, y + chartH - h, slot, h, 5);
    ctx.fill();
    // Only the peak carries a value tag; the rest of the row is read by shape.
    // Twelve numbers above twelve bars turned the chart into a spreadsheet.
    if (n === mMax && months.indexOf(mMax) === i) {
      text(ctx, String(n), bx + slot / 2, y + chartH - h - 14, {
        size: 24, weight: 600, color: C.accent, font: FONT_MONO, align: 'center',
      });
    }
  });
  // Baseline under the bars, so the chart has a floor.
  rule(ctx, y + chartH);
  y += chartH + 30;
  ['1', '3', '5', '7', '9', '11'].forEach((m) => {
    const i = Number(m) - 1;
    text(ctx, `${m}月`, PAD + i * (slot + gap) + slot / 2, y, {
      size: 19, weight: 500, color: C.faint, font: FONT_MONO, align: 'center',
    });
  });

  // --- footer ----------------------------------------------------------------
  sectionHead(ctx, '年度之最', BAND.footer);
  // sectionHead puts the label on footer+34, so content cannot start there:
  // +70 clears the label's descenders before the first sub-label is drawn.
  let fy = BAND.footer + 70;
  if (stats.top_repo) {
    text(ctx, 'Star 最多的项目', PAD, fy, { size: 21, color: C.faint });
    const badge = `${bigNumber(stats.top_repo.stargazers)} Star`;
    const badgeW = measure(ctx, badge, 32, 700, FONT_DISPLAY);
    const room = INNER - badgeW - 26;
    text(ctx, clip(ctx, stats.top_repo.full_name, room, 33, 600), PAD, fy + 46, { size: 33, weight: 600 });
    text(ctx, badge, W - PAD, fy + 46, {
      size: 32, weight: 700, color: C.amber, font: FONT_DISPLAY, align: 'right',
    });
    fy += 98;
  }
  if (stats.first_repo) {
    text(ctx, '这一年最早的一次收藏', PAD, fy, { size: 21, color: C.faint });
    const day = String(stats.first_repo.starred_at);
    const dayW = measure(ctx, day, 23, 500, FONT_MONO);
    const right = stats.busiest_day ? `单日最多 ${stats.busiest_count} 个` : '';
    const rightW = right ? measure(ctx, right, 23, 500, FONT_MONO) : 0;
    // The date is fixed-width, so the repo name gets whatever the right-hand
    // stat leaves. Clipped rather than overrun: a wedged card looks broken.
    const room = INNER - dayW - rightW - 40;
    text(ctx, day, PAD, fy + 40, { size: 23, weight: 500, color: C.muted, font: FONT_MONO });
    text(ctx, clip(ctx, stats.first_repo.full_name, room, 25), PAD + dayW + 20, fy + 40, {
      size: 25, color: C.text,
    });
    if (right) {
      text(ctx, right, W - PAD, fy + 40, {
        size: 23, weight: 500, color: C.muted, font: FONT_MONO, align: 'right',
      });
    }
  }

  // --- QR block --------------------------------------------------------------
  // The reason this card is 9:16 at all. A card that only shows numbers is a
  // dead end once it leaves the app; a QR code turns it back into a link.
  drawQRBlock(ctx, site, stats);
}

// drawQRBlock paints the call to action: a scannable tile with a short
// instruction. The tile stays white on purpose — a QR code inverted onto any
// background does not scan on most phone cameras — so on the pale card it needs
// a drop shadow and a hairline to read as a raised tile rather than a hole.
//
// The tile is 130px and the copy sits on four baselines beside it: the block
// lives in the last 210px of the canvas, so every element has to be measured
// against the bottom edge rather than allowed to grow past it.
function drawQRBlock(ctx, site, stats) {
  const top = BAND.qr;
  const tile = 130;
  const tileY = top + 24;

  rule(ctx, top);
  drawQRCode(ctx, site, {
    x: PAD, y: tileY, size: tile, padding: 10, radius: 14,
    tile: '#ffffff', tileBorder: 'rgba(10,27,51,0.12)', shadow: true, moduleColor: C.ink,
  });

  const cx = PAD + tile + 34;
  const room = W - PAD - cx;
  text(ctx, '扫码生成你的年度星图', cx, tileY + 44, { size: 31, weight: 600 });
  text(ctx, clip(ctx, '把这一年的 Star 变成一张可分享的卡片', room, 22), cx, tileY + 82, {
    size: 22, color: C.muted,
  });
  // A long deployment host must not run off the card: the printed URL is
  // decoration for the QR, not the primary way to reach the site, so clipping
  // it costs nothing while overrunning the margin looks broken. The clip
  // measures against `room` minus a pixel of safety — a monospace string can
  // measure a hair wider than the metric predicts once the ellipsis is added.
  const host = clip(ctx, site.replace(/^https?:\/\//, ''), room - 2, 20, 500, FONT_MONO);
  text(ctx, host, cx, tileY + 114, { size: 20, weight: 500, color: C.accent, font: FONT_MONO });

  // The kept/unstarred note rides the QR block rather than a colophon: it is a
  // caveat about the numbers, so it belongs next to the call to action.
  if (stats.kept < stats.total) {
    text(ctx, `其中 ${stats.total - stats.kept} 个已取消 Star`, cx, tileY + 142, {
      size: 19, color: C.faint, font: FONT_MONO,
    });
  }
}

// toBlob keeps export identical to preview: both go through this canvas, so a
// shared PNG cannot differ from the card the user approved on screen.
export function cardBlob(canvas) {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error('导出图片失败'));
    }, 'image/png');
  });
}

export const CARD_SIZE = { width: W, height: H };
