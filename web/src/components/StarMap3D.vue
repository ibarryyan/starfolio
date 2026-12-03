<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CATEGORY_META } from '../utils.js'

/**
 * 3D star map — every repository is a node whose radius follows its star count
 * and whose colour follows its category (language as the fallback label).
 *
 * The scene is hand-projected onto a 2D canvas rather than pulling in a WebGL
 * runtime: a few hundred glowing points and constellation lines need nothing
 * heavier, and it keeps the bundle dependency-free. Depth is real — points
 * live in a flattened ellipsoid, the camera orbits them, and nodes are drawn
 * far → near with additive glow so the dense centre reads as a bright core.
 */
const props = defineProps({
  nodes: { type: Array, default: () => [] },
  loading: { type: Boolean, default: false },
  activeCategory: { type: String, default: '' },
})
const emit = defineEmits(['pick'])

const wrap = ref(null)
const cv = ref(null)
const hover = ref(null)
const size = ref({ w: 0, h: 0 })
const meta = ref({ totalStars: 0, count: 0, groups: 0, legend: [], topName: '' })

const ariaLabel = computed(() => {
  const m = meta.value
  return `3D 星图：${m.count} 个仓库，累计 ${m.totalStars} 个 Star，按分类着色、按 Star 数决定大小。`
})

const tipStyle = computed(() => {
  const h = hover.value
  const s = size.value
  if (!h) return {}
  // Keep the card inside the panel: it is 190px wide and ~86px tall at most.
  const x = Math.max(8, Math.min(h.x + 16, s.w - 198))
  const y = Math.max(8, Math.min(h.y + 16, s.h - 96))
  return { transform: `translate(${x}px, ${y}px)` }
})

// ── camera & scene state (kept out of Vue reactivity on purpose) ──────
let ctx = null
let W = 0
let H = 0
let dpr = 1
let raf = 0
let last = 0
let t = 0
let alive = true
let reduced = false
let ro = null

const CAM = { yaw: 0.36, pitch: -0.16, spin: 0.055, dist: 3.0, focal: 2.15 }
let yaw = CAM.yaw
let pitch = CAM.pitch
let spin = CAM.spin
let dist = CAM.dist

let pts = [] // {x,y,z,r,hero,ci,phase,speed}
let edges = [] // {a,b,ci}
let colors = [] // hex per colour bucket
let sprites = []
let strokes = [] // [band][ci] = rgba(...)
let segs = [] // [band][ci] = [x1,y1,x2,y2,...]
let dust = []

// per-frame screen cache, reused between frames
let px = new Float32Array(0)
let py = new Float32Array(0)
let pz = new Float32Array(0)
let pr = new Float32Array(0)
let pa = new Float32Array(0)
let order = []

const BANDS = 3

// ── small helpers ───────────────────────────────────────────────────
function hash32(str) {
  let h = 2166136261
  for (let i = 0; i < str.length; i++) {
    h ^= str.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

function mulberry32(a) {
  return function () {
    a = (a + 0x6d2b79f5) | 0
    let x = Math.imul(a ^ (a >>> 15), 1 | a)
    x = (x + Math.imul(x ^ (x >>> 7), 61 | x)) ^ x
    return ((x ^ (x >>> 14)) >>> 0) / 4294967296
  }
}

function hexRgb(hex) {
  const h = hex.replace('#', '')
  const v = parseInt(h.length === 3 ? h.split('').map((c) => c + c).join('') : h, 16)
  return { r: (v >> 16) & 255, g: (v >> 8) & 255, b: v & 255 }
}

function rgbaOf(hex, a) {
  const c = hexRgb(hex)
  return `rgba(${c.r},${c.g},${c.b},${a})`
}

// Lightened rgb components, used for the hot centre of a node. Returned as
// components (not a colour string) so callers can pair them with any alpha.
function mixWhite(hex, k) {
  const c = hexRgb(hex)
  const f = (v) => Math.round(v + (255 - v) * k)
  return { r: f(c.r), g: f(c.g), b: f(c.b) }
}

function rgba(c, a) {
  return `rgba(${c.r},${c.g},${c.b},${a})`
}

const num = (n) => (Number(n) || 0).toLocaleString('en-US')

const UNCLASSIFIED = {
  key: 'c:', kind: 'none', value: '',
  color: '#7c8db5', label: '未分类',
}

// Colour is the category, full stop — that is what the legend claims, and
// mixing in language colours when a category is missing produced 40+ hues on a
// real library and turned the scene into confetti. Uncategorised repos share
// one neutral grey so they read as "not yet sorted" instead of as a category.
function labelOf(n) {
  const meta = n.category ? CATEGORY_META[n.category] : null
  if (!meta) return UNCLASSIFIED
  return {
    key: 'c:' + n.category, kind: 'category', value: n.category,
    color: meta.color, label: meta.name,
  }
}

// Pre-rendered glow sprite per colour. Creating radial gradients for every node
// on every frame is the one thing that would make this janky; a shared sprite
// drawn with drawImage is effectively free.
function spriteFor(hex) {
  const S = 96
  const c = document.createElement('canvas')
  c.width = S
  c.height = S
  const g = c.getContext('2d')
  const r = S / 2
  const col = hexRgb(hex)
  // Halo only: the alpha falls off fast so overlapping sprites brighten the
  // cluster's air rather than stacking into a white disc. The hard, coloured
  // centre is drawn separately (see drawNodeCores) in source-over mode.
  const grad = g.createRadialGradient(r, r, 0, r, r, r)
  grad.addColorStop(0, `rgba(${col.r},${col.g},${col.b},0.5)`)
  grad.addColorStop(0.24, `rgba(${col.r},${col.g},${col.b},0.26)`)
  grad.addColorStop(0.48, `rgba(${col.r},${col.g},${col.b},0.085)`)
  grad.addColorStop(0.72, `rgba(${col.r},${col.g},${col.b},0.025)`)
  grad.addColorStop(1, `rgba(${col.r},${col.g},${col.b},0)`)
  g.fillStyle = grad
  g.fillRect(0, 0, S, S)
  return c
}

// ── layout ──────────────────────────────────────────────────────────
// One cluster per category, centres spread over a sphere so the cloud has
// volume from every camera angle, then flattened on Y the way a galaxy disc
// reads. Seeding from the node names keeps a given library stable across
// re-renders.
function rebuild() {
  const list = props.nodes || []
  const seedStr = list.map((n) => n.full_name || n.id).join('|') + '|' + list.length
  const rnd = mulberry32(hash32(seedStr) || 1)

  const byKey = new Map()
  for (const n of list) {
    const lab = labelOf(n)
    if (!byKey.has(lab.key)) byKey.set(lab.key, { lab, items: [] })
    byKey.get(lab.key).items.push(n)
  }
  const groups = [...byKey.values()].sort((a, b) => {
    // Uncategorised repos are deliberately last: they are drawn as dim halo
    // dust outside the coloured network, never as a competing cluster. A real
    // library is mostly unclassified early on, and a 600-node grey blob would
    // otherwise bury every category that gives this view its meaning.
    const au = a.lab.kind === 'none' ? 1 : 0
    const bu = b.lab.kind === 'none' ? 1 : 0
    if (au !== bu) return au - bu
    return b.items.length - a.items.length
  })

  // Colour buckets: stable indices, reused by edges and the legend.
  colors = groups.map((g) => g.lab.color)
  // Very large libraries can outgrow the palette; identical colours share a
  // sprite, which is fine because they are the same colour anyway.

  const n = list.length
  let minW = Infinity
  let maxW = -Infinity
  for (const it of list) {
    const v = Math.log10(Math.max(1, it.stargazers || 0) + 1)
    if (v < minW) minW = v
    if (v > maxW) maxW = v
  }
  const span = Math.max(0.25, maxW - minW)

  pts = new Array(n)
  // Only the coloured categories form the constellation core; the unclassified
  // bucket becomes a sparse halo shell around it.
  const coreGroups = groups.filter((g) => g.lab.kind !== 'none')
  const dustGroup = groups.find((g) => g.lab.kind === 'none')
  const G = Math.max(1, coreGroups.length)
  const fib = Math.PI * (1 + Math.sqrt(5))
  let idx = 0
  let haloIdx = -1
  if (dustGroup) haloIdx = groups.indexOf(dustGroup)

  for (let gi = 0; gi < coreGroups.length; gi++) {
    const g = coreGroups[gi]
    // Fibonacci sphere for cluster centres. The radius is deliberately tight:
    // separated islands read as unrelated marbles, while overlapping regions
    // fuse into the single woven network the reference shows.
    const phi = Math.acos(1 - (2 * (gi + 0.5)) / Math.max(1, G))
    const theta = fib * gi
    const cr = G <= 1 ? 0.14 : 0.46
    const cx = Math.cos(theta) * Math.sin(phi) * cr
    const cy = Math.cos(phi) * cr
    const cz = Math.sin(theta) * Math.sin(phi) * cr
    // Cluster radius tracks sqrt(count): volume per node stays constant, which
    // is what keeps a 700-node library from piling up into one white core.
    const gr = Math.min(0.34, Math.max(0.11, 0.05 * Math.sqrt(g.items.length)))
    const ci = groups.indexOf(g)
    for (const it of g.items) {
      // Uniform point in a sphere, then a soft Y squash.
      const u = rnd() * 2 - 1
      const a = rnd() * Math.PI * 2
      const rad = gr * Math.cbrt(rnd())
      const sxy = Math.sqrt(1 - u * u)
      const norm = (Math.log10(Math.max(1, it.stargazers || 0) + 1) - minW) / span
      // Star count drives radius on a log scale, so a 500k-star repo is visibly
      // bigger than a 5k one without being 100× wider. The floor is generous:
      // at a whole-library zoom the smallest stars must still be visible dots.
      const r = 0.016 + Math.pow(Math.min(1, Math.max(0, norm)), 0.9) * 0.105
      pts[idx++] = {
        x: cx + Math.cos(a) * sxy * rad,
        y: cy + u * rad * 0.6,
        z: cz + Math.sin(a) * sxy * rad,
        r,
        hero: norm > 0.9,
        ci,
        phase: rnd() * Math.PI * 2,
        speed: 0.6 + rnd() * 1.4,
        node: it,
      }
    }
  }

  // Halo: a thin flattened shell, biased outward so it never crowds the centre.
  if (dustGroup) {
    const ci = haloIdx
    dustGroup.items.forEach((it, k) => {
      const u = rnd() * 2 - 1
      const a = rnd() * Math.PI * 2
      // Radius from 0.55 to 1.5: the halo hugs the core so the whole thing is
      // one cloud, with the unclassified majority reading as its diffuse edge.
      const rad = 0.52 + Math.pow(rnd(), 0.75) * 0.98
      const sxy = Math.sqrt(1 - u * u)
      const norm = (Math.log10(Math.max(1, it.stargazers || 0) + 1) - minW) / span
      // Halo dust is deliberately tiny: with an unclassified library it can be
      // 80%+ of the nodes, and at full size these blobs out-shouted the colours.
      const r = 0.0035 + Math.pow(Math.min(1, Math.max(0, norm)), 1.15) * 0.015
      pts[idx++] = {
        x: Math.cos(a) * sxy * rad,
        y: u * rad * 0.5,
        z: Math.sin(a) * sxy * rad,
        r,
        hero: false,
        ci,
        // Jitter makes the halo breathe instead of pulsing as one block.
        phase: k * 1.7 + rnd() * 0.6,
        speed: 0.4 + rnd() * 0.9,
        node: it,
        dim: true,
      }
    })
  }
  // Flatten the whole cloud; it keeps the "edge-on disc" silhouette of the
  // reference instead of a beach ball.
  for (const p of pts) p.y *= 0.78

  // ── constellation edges: two nearest neighbours in 3D, deduped ──────
  // The halo is excluded: its whole job is to stay background texture, and
  // wiring it in would drag the eye away from the coloured network.
  const inCore = (i) => pts[i].ci !== haloIdx
  const seen = new Set()
  const pairs = []
  const near = []
  for (let i = 0; i < n; i++) {
    if (!inCore(i)) continue
    near.length = 0
    for (let j = 0; j < n; j++) {
      if (i === j || !inCore(j)) continue
      const dx = pts[i].x - pts[j].x
      const dy = pts[i].y - pts[j].y
      const dz = pts[i].z - pts[j].z
      const d2 = dx * dx + dy * dy + dz * dz
      if (near.length < 2) {
        near.push({ j, d2 })
        near.sort((a, b) => a.d2 - b.d2)
      } else if (d2 < near[1].d2) {
        near[1] = { j, d2 }
        near.sort((a, b) => a.d2 - b.d2)
      }
    }
    for (const c of near) {
      const a = Math.min(i, c.j)
      const b = Math.max(i, c.j)
      const key = a * n + b
      if (seen.has(key)) continue
      seen.add(key)
      pairs.push({ a, b, d2: c.d2 })
    }
  }
  pairs.sort((x, y) => x.d2 - y.d2)
  // A hair of tolerance above the median keeps clusters connected without
  // drawing long chords across the whole cloud. The edge cap scales with the
  // node count but stays under ~2 per node: at 700 nodes a dense web of lines
  // reads as a grey mesh, not a constellation.
  const median = pairs.length ? pairs[Math.floor(pairs.length / 2)].d2 : 0
  const cut = Math.max(0.01, median * 1.9)
  const maxEdges = Math.min(760, Math.round(n * 1.7))
  edges = pairs
    .filter((p) => p.d2 <= cut)
    .slice(0, maxEdges)
    .map((p) => {
      // The heavier node drives the line colour: it is what the eye tracks.
      const ci = pts[p.a].r >= pts[p.b].r ? pts[p.a].ci : pts[p.b].ci
      return { a: p.a, b: p.b, ci }
    })

  // ── colour tables: one stroke string per band × colour ──────────────
  // Brighter than a typical node stroke: on a real 700-node library the web of
  // lines is the only thing that turns a dust cloud into a constellation.
  const alphas = [0.5, 0.28, 0.13]
  strokes = alphas.map((a) => colors.map((c) => rgbaOf(c, a)))
  segs = alphas.map(() => colors.map(() => []))

  sprites = colors.map((c) => spriteFor(c))

  // ── screen caches ──────────────────────────────────────────────────
  px = new Float32Array(n)
  py = new Float32Array(n)
  pz = new Float32Array(n)
  pr = new Float32Array(n)
  pa = new Float32Array(n)
  order = new Array(n)
  for (let i = 0; i < n; i++) order[i] = i

  buildDust()

  // ── legend + stats for the HUD ─────────────────────────────────────
  let totalStars = 0
  for (const it of list) totalStars += Number(it.stargazers) || 0
  // "Unclassified" leads the list in size but not in meaning, so it is always
  // pushed to the end — the legend reads as "these are the sorted ones".
  const items = groups.map((g, i) => ({
    key: g.lab.key,
    kind: g.lab.kind,
    value: g.lab.value,
    color: colors[i],
    label: g.lab.label,
    count: g.items.length,
  }))
  const classified = items.filter((x) => x.kind !== 'none')
  const rest = items.filter((x) => x.kind === 'none')
  const shown = classified.slice(0, 8)
  const overflow = classified.slice(8)
  if (overflow.length) {
    shown.push({
      key: 'rest', kind: 'none', value: '', color: '#6b82a8',
      label: `其余 ${overflow.length} 类`, count: overflow.reduce((s, x) => s + x.count, 0),
    })
  }
  // Only shown when there actually are unclassified repos.
  shown.push(...rest)
  // Heaviest repo, for the top readout. Sorted locally: the API already orders
  // by stars, but the filter list may not, and this must never depend on order.
  let topName = ''
  let topStars = -1
  for (const it of list) {
    const s = Number(it.stargazers) || 0
    if (s > topStars) {
      topStars = s
      topName = it.name || it.full_name || ''
    }
  }
  meta.value = { totalStars, count: list.length, groups: coreGroups.length, legend: shown, topName }

  draw(0)
}

function buildDust() {
  const count = Math.min(150, Math.round((W * H) / 11000))
  dust = Array.from({ length: count }, () => ({
    x: Math.random(),
    y: Math.random(),
    r: 0.4 + Math.random() * 1.1,
    a: 0.25 + Math.random() * 0.5,
    ph: Math.random() * Math.PI * 2,
    sp: 0.4 + Math.random() * 1.2,
  }))
}

function resize() {
  const el = cv.value
  const box = wrap.value
  if (!el || !box) return
  const rect = box.getBoundingClientRect()
  if (rect.width < 2 || rect.height < 2) return
  dpr = Math.min(window.devicePixelRatio || 1, 2)
  W = Math.round(rect.width)
  H = Math.round(rect.height)
  el.width = Math.round(W * dpr)
  el.height = Math.round(H * dpr)
  el.style.width = `${W}px`
  el.style.height = `${H}px`
  ctx = el.getContext('2d')
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  size.value = { w: W, h: H }
  buildDust()
  draw(0)
}

// ── drawing ─────────────────────────────────────────────────────────
function draw(dt) {
  if (!ctx || !W || !H) return
  ctx.clearRect(0, 0, W, H)
  const cx = W * 0.5
  const cy = H * 0.52
  // Perspective scale keyed off the shorter side: the cloud must fill a
  // short-wide panel and a tall-narrow one without cropping.
  const K = Math.min(H * 0.86, W * 0.5)
  const cyaw = Math.cos(yaw)
  const syaw = Math.sin(yaw)
  const cpit = Math.cos(pitch)
  const spit = Math.sin(pitch)

  ctx.globalCompositeOperation = 'lighter'

  // Dust: screen-space, so it never competes with the real nodes for attention.
  for (const d of dust) {
    const tw = reduced ? 0.8 : 0.55 + 0.45 * Math.sin(t * d.sp + d.ph)
    ctx.beginPath()
    ctx.arc(d.x * W, d.y * H, d.r, 0, Math.PI * 2)
    ctx.fillStyle = `rgba(186,232,255,${d.a * tw * 0.55})`
    ctx.fill()
  }

  // Orbit rings: two flattened circles through the origin, rotating with the
  // scene. They are the cheapest possible way to say "this has volume".
  if (pts.length) {
    ctx.lineWidth = 1
    for (const [radius, alpha] of [[1.18, 0.09], [1.62, 0.055]]) {
      ctx.strokeStyle = `rgba(120,205,255,${alpha})`
      ctx.beginPath()
      let started = false
      for (let i = 0; i <= 72; i++) {
        const a = (i / 72) * Math.PI * 2
        const x1 = Math.cos(a) * radius
        const z1 = Math.sin(a) * radius
        const y2 = -z1 * spit
        const z2 = z1 * cpit
        const zc = dist - z2
        if (zc < 0.4) {
          started = false
          continue
        }
        const k = (CAM.focal / zc) * K
        const sx = cx + (x1 * cyaw + z1 * syaw) * k
        const sy = cy - (y2 + 0) * k
        if (!started) {
          ctx.moveTo(sx, sy)
          started = true
        } else {
          ctx.lineTo(sx, sy)
        }
      }
      ctx.stroke()
    }
  }

  // Project every node once; edges and nodes both read from these arrays.
  for (let i = 0; i < pts.length; i++) {
    const p = pts[i]
    const x1 = p.x * cyaw + p.z * syaw
    const z1 = -p.x * syaw + p.z * cyaw
    const y2 = p.y * cpit - z1 * spit
    const z2 = p.y * spit + z1 * cpit
    const zc = dist - z2
    if (zc < 0.45) {
      px[i] = NaN
      pz[i] = 1e9
      continue
    }
    const k = (CAM.focal / zc) * K
    px[i] = cx + x1 * k
    py[i] = cy - y2 * k
    pz[i] = z2
    pr[i] = Math.max(0.5, p.r * k)
    // Depth cue: far nodes fade, near ones burn.
    const d = Math.min(1, Math.max(0, (z2 + 1.15) / 2.3))
    pa[i] = 0.24 + 0.76 * d
  }

  // ── edges, bucketed by depth band and colour (one stroke per bucket) ──
  for (let b = 0; b < BANDS; b++) {
    for (let c = 0; c < colors.length; c++) segs[b][c].length = 0
  }
  const maxLen = W * 0.92
  for (let e = 0; e < edges.length; e++) {
    const a = edges[e].a
    const b2 = edges[e].b
    const ax = px[a]
    const bx = px[b2]
    if (ax !== ax || bx !== bx) continue
    const dx = bx - ax
    const dy = py[b2] - py[a]
    if (dx * dx + dy * dy > maxLen * maxLen) continue
    const depth = (pz[a] + pz[b2]) * 0.5
    const band = depth > 0.55 ? 0 : depth > -0.2 ? 1 : 2
    const arr = segs[band][edges[e].ci]
    arr.push(ax, py[a], bx, py[b2])
  }
  for (let b = 0; b < BANDS; b++) {
    for (let c = 0; c < colors.length; c++) {
      const arr = segs[b][c]
      if (!arr.length) continue
      ctx.strokeStyle = strokes[b][c]
      ctx.lineWidth = b === 0 ? 1.15 : 1
      ctx.beginPath()
      for (let i = 0; i < arr.length; i += 4) {
        ctx.moveTo(arr[i], arr[i + 1])
        ctx.lineTo(arr[i + 2], arr[i + 3])
      }
      ctx.stroke()
    }
  }

  // ── nodes, far → near so near stars overlay the ones behind them ─────
  // Pass 1: additive halos. Pass 2 (after the blend mode is reset) paints the
  // crisp coloured centres in source-over. Splitting the two is what keeps a
  // dense cluster's core readable as purple/cyan instead of a white smear —
  // additive blending on the centres themselves always converged to white.
  order.sort((a, b) => pz[a] - pz[b])
  for (let oi = 0; oi < order.length; oi++) {
    const i = order[oi]
    const x = px[i]
    if (x !== x) continue
    const p = pts[i]
    const tw = reduced ? 1 : 0.84 + 0.16 * Math.sin(t * p.speed + p.phase)
    // The unclassified halo is drawn at ~30% brightness and small: present
    // enough to convey the library's size, faint enough never to out-shout a
    // category. On a mostly-unclassified library these nodes are the majority,
    // so their ceiling decides whether the scene reads as a nebula.
    const a = Math.min(1, pa[i] * tw) * (p.dim ? 0.34 : 1)
    // Already-classified stars get a wide bloom relative to their tiny core —
    // that contrast (small hot centre, big soft halo) is what makes them read
    // as glowing stars rather than as discs.
    const s = p.dim
      ? Math.min(Math.max(1.7, pr[i] * 2.6), 6)
      : Math.min(Math.max(5, pr[i] * 5), 40)
    ctx.globalAlpha = p.dim ? a : a * 0.95
    ctx.drawImage(sprites[p.ci], x - s, py[i] - s, s * 2, s * 2)
  }
  ctx.globalAlpha = 1
  ctx.globalCompositeOperation = 'source-over'

  // Pass 2: crisp centres. Small nodes get a 1px dot; anything with weight gets
  // a radius proportional to its star count, capped so a 500k-star repo is
  // prominent without smothering its neighbours.
  for (let oi = 0; oi < order.length; oi++) {
    const i = order[oi]
    const x = px[i]
    if (x !== x) continue
    const p = pts[i]
    const a = Math.min(1, pa[i])
    if (p.dim) {
      // Halo dust: a 1px pinprick, never a disc. At full size these out-crowded
      // the coloured network, so they are drawn as faint texture only.
      ctx.globalAlpha = a * 0.42
      ctx.beginPath()
      ctx.arc(x, py[i], Math.max(0.7, Math.min(pr[i] * 0.3, 1.6)), 0, Math.PI * 2)
      ctx.fillStyle = '#9fb0c9'
      ctx.fill()
      continue
    }
    // Core stays small relative to the halo. A large opaque disc is what made
    // these look like beads; a hot pinpoint inside a wide bloom reads as light.
    const coreR = Math.max(1.1, Math.min(pr[i] * 0.26, 3.6))
    ctx.globalAlpha = a * 0.92
    ctx.beginPath()
    ctx.arc(x, py[i], coreR, 0, Math.PI * 2)
    // Lightened toward white at the very centre reads as "hot", while the body
    // of the disc stays the category colour.
    ctx.fillStyle = rgba(mixWhite(colors[p.ci], 0.62), 0.95)
    ctx.fill()
    if (p.hero) {
      ctx.globalAlpha = a * 0.6
      ctx.beginPath()
      ctx.arc(x, py[i], coreR + 2.4, 0, Math.PI * 2)
      ctx.strokeStyle = colors[p.ci]
      ctx.lineWidth = 1
      ctx.stroke()
    }
  }
  ctx.globalAlpha = 1

  // Pass 3: a tight additive bloom right on each core. A flat circle cannot
  // fall off, and without this halo the dots read as painted beads instead of
  // light sources. Kept after the cores so it never washes them out.
  ctx.globalCompositeOperation = 'lighter'
  for (let oi = 0; oi < order.length; oi++) {
    const i = order[oi]
    const x = px[i]
    if (x !== x || pts[i].dim) continue
    const coreR = Math.max(1.1, Math.min(pr[i] * 0.26, 3.6))
    const bs = Math.max(3.2, coreR * 3)
    ctx.globalAlpha = Math.min(1, pa[i]) * 0.42
    ctx.drawImage(sprites[pts[i].ci], x - bs, py[i] - bs, bs * 2, bs * 2)
  }
  ctx.globalAlpha = 1

  // ── hover: reticle + a pulse, drawn last so nothing covers it ────────
  const hv = hover.value
  if (hv) {
    const i = hv.i
    const x = px[i]
    if (x === x) {
      const r = Math.max(7, pr[i] * 1.9)
      ctx.globalAlpha = 1
      ctx.strokeStyle = 'rgba(230,248,255,0.9)'
      ctx.lineWidth = 1.2
      ctx.beginPath()
      ctx.arc(x, py[i], r, 0, Math.PI * 2)
      ctx.stroke()
      ctx.strokeStyle = 'rgba(150,225,255,0.35)'
      ctx.beginPath()
      ctx.arc(x, py[i], r + 7 + (reduced ? 0 : Math.sin(t * 3) * 2), 0, Math.PI * 2)
      ctx.stroke()
    }
  }

  ctx.globalCompositeOperation = 'source-over'
}

function loop(now) {
  if (!alive) return
  const dt = last ? Math.min((now - last) / 1000, 0.05) : 0.016
  last = now
  t += dt
  if (!dragging) {
    yaw += spin * dt
    // Inertia from a drag decays back into the slow idle spin.
    spin += (CAM.spin - spin) * Math.min(1, dt * 3.4)
  } else {
    yaw += spin * dt
  }
  draw(dt)
  raf = requestAnimationFrame(loop)
}

function start() {
  if (raf) return
  last = 0
  raf = requestAnimationFrame(loop)
}

function stop() {
  cancelAnimationFrame(raf)
  raf = 0
  last = 0
}

// ── interaction ─────────────────────────────────────────────────────
let dragging = false
let moved = false
let downX = 0
let downY = 0
let lastX = 0
let lastY = 0
let lastMoveT = 0

function localPoint(e) {
  const r = cv.value.getBoundingClientRect()
  return { x: e.clientX - r.left, y: e.clientY - r.top }
}

function pickAt(x, y) {
  let best = -1
  let bestD = Infinity
  for (let i = 0; i < pts.length; i++) {
    const sx = px[i]
    if (sx !== sx) continue
    const dx = x - sx
    const dy = y - py[i]
    const rr = Math.max(11, pr[i] * 2.2)
    const d2 = dx * dx + dy * dy
    if (d2 < rr * rr && d2 < bestD) {
      bestD = d2
      best = i
    }
  }
  return best
}

function onDown(e) {
  if (e.button !== 0 && e.pointerType === 'mouse') return
  dragging = true
  moved = false
  downX = lastX = e.clientX
  downY = lastY = e.clientY
  lastMoveT = performance.now()
  spin = 0
  cv.value.setPointerCapture(e.pointerId)
  cv.value.style.cursor = 'grabbing'
  if (reduced) draw(0)
}

function onMove(e) {
  const p = localPoint(e)
  if (dragging) {
    const dx = e.clientX - lastX
    const dy = e.clientY - lastY
    moved = moved || Math.abs(e.clientX - downX) > 4 || Math.abs(e.clientY - downY) > 4
    yaw += dx * 0.0062
    pitch = Math.max(-0.95, Math.min(0.95, pitch + dy * 0.005))
    lastX = e.clientX
    lastY = e.clientY
    const nowMs = performance.now()
    const dtm = Math.max(8, nowMs - lastMoveT)
    // Angular velocity of this gesture, capped; used as throw-inertia on release.
    spin = Math.max(-1.6, Math.min(1.6, (dx * 0.0062) / (dtm / 1000) * 0.35))
    lastMoveT = nowMs
    if (reduced) draw(0)
    return
  }
  const i = pickAt(p.x, p.y)
  if (i < 0) {
    if (hover.value) hover.value = null
    cv.value.style.cursor = 'grab'
    return
  }
  const n = pts[i].node
  const lab = labelOf(n)
  hover.value = { i, x: p.x, y: p.y, node: n, color: lab.color, label: lab.label }
  cv.value.style.cursor = 'pointer'
  if (reduced) draw(0)
}

function onUp(e) {
  if (!dragging) return
  dragging = false
  cv.value.style.cursor = hover.value ? 'pointer' : 'grab'
  try {
    cv.value.releasePointerCapture(e.pointerId)
  } catch {
    /* pointer already gone */
  }
  // A click is a drag that never moved. Only then does it navigate.
  if (!moved && hover.value?.node?.html_url) {
    window.open(hover.value.node.html_url, '_blank', 'noopener,noreferrer')
  }
}

function onLeave() {
  if (!dragging) hover.value = null
}

function onWheel(e) {
  e.preventDefault()
  dist = Math.max(1.85, Math.min(4.6, dist + Math.sign(e.deltaY) * 0.22))
  if (reduced) draw(0)
}

function onVisibility() {
  if (document.hidden) stop()
  else if (alive && !reduced) start()
}

// ── lifecycle ───────────────────────────────────────────────────────
watch(() => props.nodes, () => {
  rebuild()
  hover.value = null
}, { immediate: true })

onMounted(() => {
  reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  resize()
  ro = new ResizeObserver(() => resize())
  if (wrap.value) ro.observe(wrap.value)
  window.addEventListener('visibilitychange', onVisibility)
  if (reduced) draw(0)
  else start()
})

onBeforeUnmount(() => {
  alive = false
  stop()
  ro?.disconnect()
  window.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <div ref="wrap" class="star-map" :class="{ 'is-loading': loading }">
    <div class="sm-nebula" aria-hidden="true"></div>
    <canvas ref="cv" class="sm-canvas" role="img" :aria-label="ariaLabel"
      @pointerdown="onDown" @pointermove="onMove" @pointerup="onUp"
      @pointercancel="onUp" @pointerleave="onLeave" @wheel="onWheel"></canvas>

    <div v-if="loading" class="sm-overlay">
      <span class="spinner lg"></span>
      <span class="label" style="margin-top: 12px">mapping star positions…</span>
    </div>

    <div v-else-if="!nodes.length" class="sm-overlay">
      <svg width="46" height="46" viewBox="0 0 24 24" fill="none"
        stroke="rgba(70,227,255,.4)" stroke-width="1.2">
        <circle cx="12" cy="12" r="9" />
        <circle cx="12" cy="5" r="1.6" />
        <circle cx="17.5" cy="15" r="1.2" />
        <circle cx="7" cy="13" r="1" />
        <path d="M12 6.5l4 7M12 6.5l-4 6" />
      </svg>
      <h3>星图上没有节点</h3>
      <p>当前筛选条件下没有仓库，放宽搜索或分类后再看。</p>
    </div>

    <div v-if="hover" class="sm-tip" :style="tipStyle">
      <div class="sm-tip-top">
        <span class="sm-dot" :style="{ background: hover.color, color: hover.color }"></span>
        <b>{{ hover.node.name }}</b>
      </div>
      <div class="sm-tip-owner">{{ hover.node.owner }}</div>
      <div class="sm-tip-meta">
        <span class="sm-tip-stars">★ {{ num(hover.node.stargazers) }}</span>
        <span class="sm-tip-cat" :style="{ color: hover.color }">{{ hover.label }}</span>
      </div>
    </div>

    <div class="sm-hud">
      <!-- Top readout: the reference's headline numbers, sized to read before
           the eye reaches the graph. Kept inside the canvas so they can never
           be mistaken for list statistics. -->
      <div class="sm-top">
        <div class="sm-stat big">
          <span class="sm-key">total stars</span>
          <b>{{ num(meta.totalStars) }}</b>
        </div>
        <span class="sm-vr"></span>
        <div class="sm-stat big">
          <span class="sm-key">repositories</span>
          <b>{{ meta.count }}</b>
        </div>
        <span class="sm-vr"></span>
        <div class="sm-stat big">
          <span class="sm-key">categories</span>
          <b>{{ meta.groups }}</b>
        </div>
        <span class="sm-vr hide-sm"></span>
        <div class="sm-stat big hide-sm">
          <span class="sm-key">top repo</span>
          <b class="sm-top-name">{{ meta.topName || '—' }}</b>
        </div>
      </div>

      <div class="sm-bottom">
        <div class="sm-legend" role="list">
          <button v-for="it in meta.legend" :key="it.key" class="sm-leg" role="listitem"
            :class="{
              on: it.kind === 'category' && activeCategory === it.value,
              muted: it.kind === 'none',
            }"
            :title="it.kind === 'none' ? `${it.label}（未加入分类体系）` : `只看「${it.label}」`"
            :disabled="it.kind === 'none'"
            @click="emit('pick', it)">
            <span class="sm-dot" :style="{ background: it.color, color: it.color }"></span>
            <span class="sm-leg-label">{{ it.label }}</span>
            <span class="sm-n">{{ it.count }}</span>
          </button>
        </div>

        <span class="sm-hint hide-sm">拖拽旋转 · 滚轮缩放 · 点击节点打开仓库</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Deep-space stage: the canvas only paints light, every surface below is CSS. */
.star-map {
  position: relative;
  height: clamp(420px, calc(100vh - 268px), 820px);
  border-radius: 14px;
  overflow: hidden;
  border: 1px solid rgba(112, 180, 235, 0.16);
  background: radial-gradient(120% 100% at 50% 0%, #071022 0%, #04070f 58%, #02040a 100%);
  box-shadow:
    0 1px 0 rgba(255, 255, 255, 0.03) inset,
    0 30px 70px -40px rgba(0, 0, 0, 0.9);
  isolation: isolate;
}
.sm-nebula {
  position: absolute;
  inset: -10%;
  pointer-events: none;
  background:
    radial-gradient(38% 32% at 52% 46%, rgba(70, 227, 255, 0.16), transparent 68%),
    radial-gradient(26% 24% at 34% 38%, rgba(167, 139, 250, 0.2), transparent 72%),
    radial-gradient(30% 26% at 68% 62%, rgba(120, 140, 255, 0.12), transparent 74%),
    radial-gradient(22% 18% at 60% 34%, rgba(255, 180, 87, 0.07), transparent 76%);
  filter: blur(6px);
}
.sm-canvas {
  position: absolute;
  inset: 0;
  display: block;
  touch-action: none;
  cursor: grab;
}
.star-map.is-loading .sm-canvas {
  opacity: 0.35;
  transition: opacity 0.3s ease;
}

.sm-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  text-align: center;
  color: var(--muted);
  background: radial-gradient(60% 50% at 50% 45%, rgba(4, 7, 15, 0.5), transparent 78%);
}
.sm-overlay h3 {
  margin: 8px 0 0;
  font: 600 15px/1.3 var(--font-display);
  letter-spacing: 0.03em;
  color: var(--text);
}
.sm-overlay p {
  margin: 0;
  max-width: 300px;
  font-size: 12px;
  color: var(--faint);
}

/* Tooltip rides the cursor but is clamped inside the stage by tipStyle. */
.sm-tip {
  position: absolute;
  left: 0;
  top: 0;
  z-index: 3;
  width: 190px;
  padding: 9px 11px;
  border-radius: 9px;
  border: 1px solid rgba(70, 227, 255, 0.26);
  background: linear-gradient(170deg, rgba(11, 20, 37, 0.96), rgba(5, 9, 18, 0.98));
  box-shadow: 0 18px 44px -20px rgba(0, 0, 0, 0.9);
  pointer-events: none;
  animation: sm-tip-in 0.16s var(--ease) both;
}
@keyframes sm-tip-in {
  from { opacity: 0; }
  to { opacity: 1; }
}
.sm-tip-top {
  display: flex;
  align-items: center;
  gap: 7px;
  font: 600 12.5px/1.25 var(--font-display);
  color: var(--text);
  word-break: break-all;
}
.sm-tip-owner {
  margin-top: 3px;
  font: 400 10px/1.3 var(--mono);
  letter-spacing: 0.06em;
  color: var(--faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sm-tip-meta {
  margin-top: 7px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font: 500 10.5px/1 var(--mono);
  color: var(--amber-soft);
}
.sm-tip-cat {
  max-width: 104px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  letter-spacing: 0.02em;
}

/* HUD: a headline readout pinned to the top of the stage and a legend strip at
   the bottom — the reference's two-band layout. Both are pointer-inert surfaces
   floating over the canvas. */
.sm-hud {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 16px 18px 14px;
  pointer-events: none;
}
.sm-hud > * {
  pointer-events: auto;
}
.sm-top {
  display: flex;
  align-items: flex-start;
  gap: 22px;
  padding: 2px 0 18px;
  flex-wrap: wrap;
}
.sm-vr {
  align-self: stretch;
  width: 1px;
  margin-top: 4px;
  background: linear-gradient(180deg, rgba(112, 180, 235, 0.28), rgba(112, 180, 235, 0));
}
.sm-stat {
  display: flex;
  flex-direction: column;
  gap: 5px;
  flex-shrink: 0;
  min-width: 0;
}
.sm-key {
  font: 500 8.5px/1.5 var(--mono);
  letter-spacing: 0.18em;
  text-transform: uppercase;
  color: var(--faint);
  white-space: nowrap;
}
.sm-stat b {
  font: 600 15px/1 var(--font-display);
  letter-spacing: -0.01em;
  font-variant-numeric: tabular-nums;
  color: var(--text);
}
.sm-stat.big b {
  font: 600 clamp(22px, 2.4vw, 31px) / 1 var(--font-display);
  letter-spacing: -0.02em;
}
.sm-stat.big b.sm-top-name {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: clamp(15px, 1.5vw, 19px);
  color: var(--amber-soft);
}
.sm-bottom {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 14px;
  padding-top: 8px;
}
.sm-legend {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
  min-width: 0;
  /* One row that scrolls horizontally. Wrapping turned into two ragged rows on
     any library with 8+ categories, and a legend is a key, not a paragraph. */
  flex-wrap: nowrap;
  overflow-x: auto;
  scrollbar-width: none;
  mask-image: linear-gradient(90deg, #000 94%, transparent);
  -webkit-mask-image: linear-gradient(90deg, #000 94%, transparent);
}
.sm-legend::-webkit-scrollbar {
  display: none;
}
.sm-leg {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  padding: 5px 8px;
  border-radius: 999px;
  border: 1px solid var(--hair);
  background: rgba(255, 255, 255, 0.025);
  color: var(--muted);
  font: 400 10px/1 var(--mono);
  letter-spacing: 0.02em;
  transition:
    color var(--dur-fast),
    border-color var(--dur-fast),
    background var(--dur-fast);
}
.sm-leg:hover:not(:disabled) {
  color: var(--text);
  border-color: rgba(70, 227, 255, 0.3);
  background: rgba(70, 227, 255, 0.07);
}
.sm-leg.on {
  color: var(--cyan-soft);
  border-color: rgba(70, 227, 255, 0.45);
  background: rgba(70, 227, 255, 0.11);
}
.sm-leg.muted {
  opacity: 0.6;
  border-style: dashed;
}
.sm-leg:disabled {
  cursor: default;
  opacity: 0.75;
}
.sm-leg-label {
  max-width: 132px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sm-n {
  color: var(--faint);
  font-weight: 500;
}
.sm-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  box-shadow: 0 0 8px currentColor;
}
.sm-hint {
  flex-shrink: 0;
  font: 400 9.5px/1.4 var(--mono);
  letter-spacing: 0.06em;
  color: var(--faint);
  text-align: right;
}

@media (max-width: 960px) {
  .star-map {
    height: clamp(360px, 62vh, 620px);
  }
  .sm-hud {
    padding: 10px 12px 9px;
  }
  .sm-top {
    gap: 14px;
    padding-bottom: 10px;
  }
  .sm-hint,
  .sm-stat.hide-sm,
  .sm-vr.hide-sm {
    display: none;
  }
}
@media (max-width: 620px) {
  .star-map {
    height: 58vh;
    min-height: 340px;
  }
  .sm-stat.big b {
    font-size: 19px;
  }
  .sm-top {
    gap: 12px;
  }
  .sm-legend {
    /* Phones show the top few categories only: a wrapped 3-row legend covered
       a third of the stage. The legend scrolls instead. */
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
    mask-image: linear-gradient(90deg, #000 92%, transparent);
    -webkit-mask-image: linear-gradient(90deg, #000 92%, transparent);
  }
  .sm-legend::-webkit-scrollbar {
    display: none;
  }
  .sm-leg-label {
    max-width: 64px;
  }
}
</style>
