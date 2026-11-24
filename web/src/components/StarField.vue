<script setup>
import { onMounted, onUnmounted, ref } from 'vue'

/**
 * Live parallax starfield.
 * Three depth layers drift upward at different speeds and shift with the
 * cursor, which sells "you are looking up at a sky" without costing GPU time.
 * Honours prefers-reduced-motion (static render) and pauses on tab hide.
 */
const canvas = ref(null)

let ctx = null
let raf = 0
let stars = []
let shots = []
let w = 0
let h = 0
let dpr = 1
let last = 0
let nextShot = 4
let t = 0
let alive = true
let reduced = false
const pointer = { x: 0, y: 0 }
const eased = { x: 0, y: 0 }

const rand = (a, b) => a + Math.random() * (b - a)

function build() {
  // Density scales with viewport area, capped so 4K screens stay smooth.
  const count = Math.min(260, Math.round((w * h) / 9000))
  stars = Array.from({ length: count }, () => {
    const depth = Math.random() // 0 = far, 1 = near
    return {
      x: Math.random() * w,
      y: Math.random() * h,
      r: 0.35 + depth * 1.35,
      depth,
      base: 0.18 + Math.random() * 0.62,
      phase: rand(0.5, 2.2),
      off: Math.random() * Math.PI * 2,
      drift: (0.4 + depth * 2.6) / 100,
      warm: Math.random() > 0.86, // a few amber stars keep the sky from being monochrome
    }
  })
}

function resize() {
  const el = canvas.value
  if (!el) return
  dpr = Math.min(window.devicePixelRatio || 1, 2)
  w = window.innerWidth
  h = window.innerHeight
  el.width = Math.round(w * dpr)
  el.height = Math.round(h * dpr)
  el.style.width = `${w}px`
  el.style.height = `${h}px`
  ctx = el.getContext('2d')
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  build()
  draw(0)
}

function draw(dt) {
  if (!ctx) return
  ctx.clearRect(0, 0, w, h)
  eased.x += (pointer.x - eased.x) * 0.045
  eased.y += (pointer.y - eased.y) * 0.045

  for (const s of stars) {
    if (!reduced) {
      s.y -= s.drift * dt * 6
      if (s.y < -4) {
        s.y = h + 4
        s.x = Math.random() * w
      }
    }
    const px = s.x + eased.x * (4 + s.depth * 22)
    const py = s.y + eased.y * (4 + s.depth * 22)
    const twinkle = reduced ? 1 : 0.68 + 0.32 * Math.sin(t * s.phase + s.off)
    const a = Math.min(1, s.base * twinkle)
    ctx.beginPath()
    ctx.arc(px, py, s.r, 0, Math.PI * 2)
    ctx.fillStyle = s.warm
      ? `rgba(255, 196, 130, ${a})`
      : `rgba(186, 232, 255, ${a})`
    ctx.fill()

    // Near stars get a cheap halo so the sky has depth.
    if (s.r > 1.15) {
      ctx.beginPath()
      ctx.arc(px, py, s.r * 3.4, 0, Math.PI * 2)
      ctx.fillStyle = s.warm
        ? `rgba(255, 180, 87, ${a * 0.07})`
        : `rgba(70, 227, 255, ${a * 0.07})`
      ctx.fill()
    }
  }

  // Occasional shooting star.
  if (!reduced) {
    nextShot -= dt
    if (nextShot <= 0 && shots.length < 2) {
      nextShot = rand(6, 15)
      const fromLeft = Math.random() > 0.4
      shots.push({
        x: fromLeft ? rand(-80, w * 0.4) : rand(w * 0.6, w),
        y: rand(-40, h * 0.4),
        vx: (fromLeft ? 1 : -1) * rand(0.42, 0.72),
        vy: rand(0.2, 0.42),
        life: 1,
        len: rand(90, 190),
      })
    }
    shots = shots.filter((sh) => {
      sh.x += sh.vx * dt * 620
      sh.y += sh.vy * dt * 620
      sh.life -= dt * 0.42
      if (sh.life <= 0 || sh.x < -260 || sh.x > w + 260) return false
      const tailX = sh.x - sh.vx * sh.len * 1.7
      const tailY = sh.y - sh.vy * sh.len * 1.7
      const g = ctx.createLinearGradient(sh.x, sh.y, tailX, tailY)
      g.addColorStop(0, `rgba(220, 250, 255, ${sh.life * 0.85})`)
      g.addColorStop(0.35, `rgba(70, 227, 255, ${sh.life * 0.28})`)
      g.addColorStop(1, 'rgba(70, 227, 255, 0)')
      ctx.strokeStyle = g
      ctx.lineWidth = 1.4
      ctx.beginPath()
      ctx.moveTo(sh.x, sh.y)
      ctx.lineTo(tailX, tailY)
      ctx.stroke()
      return true
    })
  }
}

function loop(now) {
  if (!alive) return
  const dt = last ? Math.min((now - last) / 1000, 0.05) : 0.016
  last = now
  t += dt
  draw(dt)
  raf = requestAnimationFrame(loop)
}

function onPointer(e) {
  pointer.x = (e.clientX / window.innerWidth - 0.5) * 2
  pointer.y = (e.clientY / window.innerHeight - 0.5) * 2
}

function onVisibility() {
  if (document.hidden) {
    cancelAnimationFrame(raf)
    raf = 0
    last = 0
  } else if (alive && !raf) {
    raf = requestAnimationFrame(loop)
  }
}

onMounted(() => {
  reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  resize()
  window.addEventListener('resize', resize)
  if (!reduced) {
    window.addEventListener('pointermove', onPointer, { passive: true })
    document.addEventListener('visibilitychange', onVisibility)
    raf = requestAnimationFrame(loop)
  }
})

onUnmounted(() => {
  alive = false
  cancelAnimationFrame(raf)
  window.removeEventListener('resize', resize)
  window.removeEventListener('pointermove', onPointer)
  document.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <canvas ref="canvas" class="sky" aria-hidden="true"></canvas>
</template>
