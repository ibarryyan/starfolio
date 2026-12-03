// Canvas renderer for the yearly report card.
//
// The card is drawn at 1080 × 1440 and handed out as a PNG: a portrait ratio
// that fills a phone screen without letterboxing, and an exact 3:4 that most
// chat apps preview without cropping. Every measurement is in the card's own
// pixel space, so the result is identical on every device.
//
// Layout uses fixed bands instead of a running y offset. A cursor-based layout
// silently overflows when one block grows (the interest labels wrap to two
// rows, for instance); bands pin the footer to the bottom and let the middle
// absorb the slack, so no data shape can push text off the card.

const W = 1080;
const H = 1440;

// Card palette, hard-coded rather than read from CSS variables: a PNG taken
// from the site must keep the site's colours even when the browser theme
// differs, and canvas cannot resolve a live theme anyway.
const C = {
  bg: '#04060d',
  text: '#e7f1ff',
  muted: '#8ba1c4',
  faint: '#6b82a8',
  cyan: '#46e3ff',
  cyanSoft: '#a5f1ff',
  amber: '#ffb457',
  line: 'rgba(112,180,235,0.16)',
  track: 'rgba(112,180,235,0.10)',
};

// The fixed AI category set, mirrored from internal/ai.Categories. Names and
// colours live here so the card does not depend on the site's CATEGORY_META
// drifting out from under a cached PNG.
const CATS = {
  ai: { name: 'AI / 机器学习', color: '#a78bfa' },
  frontend: { name: '前端 / 界面', color: '#38bdf8' },
  backend: { name: '后端 / 服务', color: '#4ade80' },
  mobile: { name: '移动端', color: '#f472b6' },
  data: { name: '数据 / 数据库', color: '#fbbf24' },
  devops: { name: 'DevOps / 基础设施', color: '#22d3ee' },
  tools: { name: '开发工具 / 效率', color: '#93c5fd' },
  systems: { name: '系统 / 底层', color: '#fb7185' },
  security: { name: '安全 / 隐私', color: '#fca5a5' },
  learning: { name: '学习 / 资源', color: '#c4b5fd' },
  other: { name: '其他', color: '#7c8db5' },
};

const FONT_DISPLAY = '"Chakra Petch", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
const FONT_BODY = '"Inter Tight", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
const FONT_MONO = '"IBM Plex Mono", ui-monospace, "SF Mono", Menlo, Consolas, monospace';

const PAD = 88;
const INNER = W - PAD * 2;

// --- bands -------------------------------------------------------------------
// Fixed anchors, not a running cursor: a cursor silently overflows whenever one
// block grows (the interest legend wraps to two rows on some data sets), and the
// overflow lands on the footer. The vertical budget, top to bottom:
//
//   masthead      96
//   title        164
//   hero label   236   hero baseline 358 (120px numerals)
//   facts        450   numbers 490, labels 524
//   langs head   552   label 584, row baselines 612/660/708/756, bars end 775
//   cats head    802   label 834, bar 854→874, legend 900 / 942
//   rhythm head  962   label 994, peak tag ~1028, chart 1040→1100, axis 1126
//   footer head 1152   label 1184, rows 1216/1260 and 1300/1334
//   colophon    1390   (H = 1440, so 50px of bottom air)
const BAND = {
  masthead: 96,
  title: 164,
  heroLabel: 236,
  hero: 358,
  facts: 450,
  langs: 552,
  cats: 802,
  rhythm: 962,
  footer: 1152,
  colophon: 1390,
};

// Rows are pitched tighter than the desktop list: a share card is read at arm's
// length on a phone, so 48px between bars stays readable without the airy
// rhythm the site's UI can afford.
const LANG_STEP = 48;
const CHART_H = 60;

// --- helpers -----------------------------------------------------------------

function group(n) {
  return String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

// Share cards favour a compact magnitude over six digits: 39.5 万 says more at
// a glance than 395,172, but below 10k the exact number is still short.
function bigNumber(n) {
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
function tracked(ctx, value, x, y, size, color, spacing = 0, align = 'left') {
  ctx.save();
  ctx.font = `500 ${size}px ${FONT_MONO}`;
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
  const { size = 28, weight = 400, color = C.text, font = FONT_BODY, align = 'left' } = opts;
  ctx.save();
  ctx.font = `${weight} ${size}px ${font}`;
  ctx.fillStyle = color;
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

function rule(ctx, y) {
  ctx.beginPath();
  ctx.moveTo(PAD, y);
  ctx.lineTo(W - PAD, y);
  ctx.strokeStyle = C.line;
  ctx.lineWidth = 1;
  ctx.stroke();
}

// Section rule plus a tracked label, sitting on the rule itself so the label
// never competes with the content beneath it.
function sectionHead(ctx, label, y) {
  rule(ctx, y);
  tracked(ctx, label, PAD, y + 32, 17, C.faint, 3.2);
}

// A starfield that stays in the background. Seeded so one user always gets the
// same sky: regenerating the card should not produce a different image.
function drawSky(ctx, seed) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);

  const glow = ctx.createRadialGradient(W * 0.8, H * 0.06, 0, W * 0.8, H * 0.06, W * 0.95);
  glow.addColorStop(0, 'rgba(70,227,255,0.10)');
  glow.addColorStop(0.5, 'rgba(70,227,255,0.028)');
  glow.addColorStop(1, 'rgba(4,6,13,0)');
  ctx.fillStyle = glow;
  ctx.fillRect(0, 0, W, H);

  let s = (seed >>> 0) || 1;
  const rand = () => {
    s ^= s << 13; s >>>= 0;
    s ^= s >> 17;
    s ^= s << 5; s >>>= 0;
    return s / 4294967296;
  };
  for (let i = 0; i < 240; i++) {
    const x = rand() * W;
    const y = rand() * H;
    const r = rand() < 0.86 ? rand() * 1.1 + 0.4 : rand() * 1.6 + 1.1;
    const a = (rand() * 0.45 + 0.1).toFixed(2);
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fillStyle = `rgba(198,224,255,${a})`;
    ctx.fill();
  }
}

// --- empty year --------------------------------------------------------------

// A year with nothing saved still gets a card, but it explains the gap instead
// of rendering a template full of zeros — which reads like a broken export.
// The block is centred on the canvas: an empty card with content pinned to the
// top and 900px of dead space below reads as a truncated image, not a verdict.
function drawEmpty(ctx, stats, user) {
  drawSky(ctx, 7);
  tracked(ctx, 'STARFOLIO', PAD, BAND.masthead, 19, C.faint, 3.6);
  tracked(ctx, String(stats.year), W - PAD, BAND.masthead, 19, C.faint, 3.6, 'right');

  const mid = H / 2;
  text(ctx, `${user} 的年度星图`, PAD, mid - 96, { size: 30, color: C.muted });
  text(ctx, '这一年还没有收藏任何仓库', PAD, mid - 18, { size: 46 });

  rule(ctx, mid + 42);
  text(ctx, '去 Starfolio 里同步一次 GitHub，', PAD, mid + 96, { size: 26, color: C.muted });
  text(ctx, '下一年的卡片就会有内容了。', PAD, mid + 136, { size: 26, color: C.muted });

  tracked(ctx, 'STARFOLIO.YANTONGXUE.WORK', PAD, BAND.colophon, 17, C.faint, 2.2);
}

// --- main card ---------------------------------------------------------------

export function drawYearCard(canvas, stats, user) {
  canvas.width = W;
  canvas.height = H;
  const ctx = canvas.getContext('2d');

  if (!stats || !stats.total) {
    drawEmpty(ctx, stats || { year: new Date().getFullYear() }, user || '我');
    return;
  }

  drawSky(ctx, stats.year * 37 + stats.total);
  const name = user || '我';

  // Masthead: the two facts that must survive any crop.
  tracked(ctx, 'STARFOLIO', PAD, BAND.masthead, 19, C.faint, 3.6);
  tracked(ctx, String(stats.year), W - PAD, BAND.masthead, 19, C.faint, 3.6, 'right');

  // Identity: the year appears in the masthead, so the body only greets the
  // user once. Repeating it as a third headline wasted 150px of the card on a
  // number the reader already knows.
  text(ctx, `${name} 的年度星图`, PAD, BAND.title, { size: 30, color: C.muted });

  // Hero: the one number a thumbnail still has to communicate.
  text(ctx, '这一年，你收藏了', PAD, BAND.heroLabel, { size: 30, color: C.muted });
  const hero = String(stats.total);
  text(ctx, hero, PAD, BAND.hero, { size: 120, weight: 600, font: FONT_DISPLAY });
  const heroW = measure(ctx, hero, 120, 600, FONT_DISPLAY);
  text(ctx, '个仓库', PAD + heroW + 20, BAND.hero - 6, { size: 30, color: C.muted });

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
    text(ctx, f.value, x, BAND.facts + 40, { size: 40, weight: 500, color: C.cyan, font: FONT_DISPLAY });
    text(ctx, f.label, x, BAND.facts + 74, { size: 18, color: C.faint });
  });

  // --- languages -------------------------------------------------------------
  sectionHead(ctx, '语言倾向', BAND.langs);
  const langs = stats.languages.slice(0, 4);
  const langMax = langs.length ? langs[0].count : 1;
  // The band reserves room for four rows, but a user with one language would
  // otherwise leave that air all in one place at the bottom. Centre the group
  // inside the same slot so short lists stay balanced against the block below.
  const langTop = BAND.langs + 52;
  const langSpan = LANG_STEP * 3;
  let y = langTop + (langSpan - LANG_STEP * (langs.length - 1)) / 2;
  langs.forEach((l) => {
    const share = pct(l.count, stats.total);
    text(ctx, l.label, PAD, y + 8, { size: 24 });
    text(ctx, share, W - PAD, y + 8, { size: 20, color: C.muted, font: FONT_MONO, align: 'right' });
    // Bars are normalised to the leader, not to the total: with one dominant
    // language a share-of-total bar leaves the runners-up as invisible slivers.
    const fill = Math.max(8, (l.count / langMax) * INNER);
    ctx.fillStyle = C.track;
    roundRect(ctx, PAD, y + 20, INNER, 7, 3.5);
    ctx.fill();
    ctx.fillStyle = C.cyan;
    roundRect(ctx, PAD, y + 20, fill, 7, 3.5);
    ctx.fill();
    y += LANG_STEP;
  });

  // --- interests -------------------------------------------------------------
  sectionHead(ctx, '兴趣分布', BAND.cats);
  y = BAND.cats + 52;
  const cats = stats.categories.slice(0, 5);
  const catTotal = cats.reduce((n, c) => n + c.count, 0) + stats.uncategorized;
  const segments = cats.map((c) => ({ ...c, color: CATS[c.label]?.color || C.cyan }));
  if (stats.uncategorized > 0) segments.push({ label: '', count: stats.uncategorized, color: C.track });

  let sx = PAD;
  segments.forEach((seg, i) => {
    const w = catTotal ? (seg.count / catTotal) * INNER : 0;
    if (w <= 0) return;
    // A 2px gap keeps adjacent hues legible; the first segment starts flush.
    const x0 = sx + (i === 0 ? 0 : 2);
    const w0 = Math.max(3, w - (i === 0 ? 0 : 2));
    ctx.fillStyle = seg.color;
    roundRect(ctx, x0, y, w0, 20, 5);
    ctx.fill();
    sx += w;
  });
  y += 46;

  // Legend wraps to at most two rows: five category names plus their shares
  // rarely fit on one line at 1080px.
  let lx = PAD;
  let ly = y;
  segments.forEach((seg) => {
    const label = seg.label ? CATS[seg.label]?.name || seg.label : '未分类';
    const share = catTotal ? pct(seg.count, catTotal) : '0%';
    const nameW = measure(ctx, label, 22);
    const shareW = measure(ctx, share, 20, 400, FONT_MONO);
    const need = 14 + 8 + nameW + 10 + shareW + 28;
    if (lx > PAD && lx + need > W - PAD) {
      lx = PAD;
      ly += 42;
    }
    ctx.fillStyle = seg.color;
    roundRect(ctx, lx, ly - 14, 11, 11, 3);
    ctx.fill();
    text(ctx, label, lx + 19, ly, { size: 22 });
    text(ctx, share, lx + 19 + nameW + 10, ly, { size: 20, color: C.muted, font: FONT_MONO });
    lx += need;
  });

  // --- rhythm ----------------------------------------------------------------
  // Anchor to the band rather than to the legend's last row: the legend wraps
  // differently per data set, and letting the chart follow it is how the footer
  // used to get pushed off the card.
  sectionHead(ctx, '全年节奏', BAND.rhythm);
  // The head label sits at +32 and the peak tag floats 12px above the tallest
  // bar, so the chart is pushed far enough down that the tag cannot collide
  // with the section title when a month hits the maximum.
  y = BAND.rhythm + 78;
  const months = stats.months;
  const mMax = Math.max(...months, 1);
  const gap = 9;
  const slot = (INNER - gap * 11) / 12;
  const chartH = CHART_H;
  months.forEach((n, i) => {
    const bx = PAD + i * (slot + gap);
    // Zero months keep a floor bar: the row should read "no activity", not
    // "missing data".
    const h = n ? Math.max(9, (n / mMax) * chartH) : 5;
    ctx.fillStyle = n ? C.cyan : C.track;
    roundRect(ctx, bx, y + chartH - h, slot, h, 3.5);
    ctx.fill();
    // Tag only the first month that hits the peak. When several months tie
    // (a steady year, or twelve equal buckets), labelling every one of them
    // turns the chart into a row of repeated numbers.
    if (n === mMax && months.indexOf(mMax) === i) {
      text(ctx, String(n), bx + slot / 2, y + chartH - h - 12, {
        size: 21, weight: 500, color: C.cyanSoft, font: FONT_MONO, align: 'center',
      });
    }
  });
  y += chartH + 26;
  ['1', '3', '5', '7', '9', '11'].forEach((m) => {
    const i = Number(m) - 1;
    text(ctx, `${m}月`, PAD + i * (slot + gap) + slot / 2, y, {
      size: 17, color: C.faint, font: FONT_MONO, align: 'center',
    });
  });

  // --- footer ----------------------------------------------------------------
  sectionHead(ctx, '年度之最', BAND.footer);
  // sectionHead puts the label on footer+32, so content cannot start there:
  // +64 clears the label's descenders before the first sub-label is drawn.
  let fy = BAND.footer + 64;
  if (stats.top_repo) {
    text(ctx, 'Star 最多的项目', PAD, fy, { size: 19, color: C.faint });
    const badge = `${bigNumber(stats.top_repo.stargazers)} Star`;
    const badgeW = measure(ctx, badge, 28, 500, FONT_DISPLAY);
    const room = INNER - badgeW - 24;
    text(ctx, clip(ctx, stats.top_repo.full_name, room, 29), PAD, fy + 44, { size: 29 });
    text(ctx, badge, W - PAD, fy + 44, {
      size: 28, weight: 500, color: C.amber, font: FONT_DISPLAY, align: 'right',
    });
    fy += 84;
  }
  if (stats.first_repo) {
    text(ctx, '这一年最早的一次收藏', PAD, fy, { size: 19, color: C.faint });
    const day = String(stats.first_repo.starred_at);
    const dayW = measure(ctx, day, 20, 400, FONT_MONO);
    const right = stats.busiest_day ? `单日最多 ${stats.busiest_count} 个` : '';
    const rightW = right ? measure(ctx, right, 20, 400, FONT_MONO) : 0;
    // The date is fixed-width, so the repo name gets whatever the right-hand
    // stat leaves. Clipped rather than overrun: a wedged card looks broken.
    const room = INNER - dayW - rightW - 36;
    text(ctx, day, PAD, fy + 34, { size: 20, color: C.muted, font: FONT_MONO });
    text(ctx, clip(ctx, stats.first_repo.full_name, room, 22), PAD + dayW + 18, fy + 34, {
      size: 22, color: C.muted,
    });
    if (right) {
      text(ctx, right, W - PAD, fy + 34, { size: 20, color: C.muted, font: FONT_MONO, align: 'right' });
    }
  }

  // Colophon: the card has to be traceable back to the site when it spreads.
  tracked(ctx, 'STARFOLIO.YANTONGXUE.WORK', PAD, BAND.colophon, 17, C.faint, 2.2);
  if (stats.kept < stats.total) {
    text(ctx, `仍在库里 ${stats.kept}`, W - PAD, BAND.colophon, {
      size: 17, color: C.faint, font: FONT_MONO, align: 'right',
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
