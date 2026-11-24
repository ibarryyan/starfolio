<script setup>
import { computed, ref, watch } from 'vue'
import { endpoints } from '../api.js'
import { categoryMeta, summaryCache } from '../utils.js'

const props = defineProps({
  repo: { type: Object, required: true },
  rect: { type: Object, required: true },
  aiEnabled: { type: Boolean, default: true },
})
const emit = defineEmits(['enter', 'leave'])

const data = ref(null)
const loading = ref(false)
const error = ref('')
const category = computed(() => categoryMeta(props.repo.category))

let seq = 0

async function load(id) {
  if (!props.aiEnabled || !id) return
  const cached = summaryCache.get(id)
  if (cached) {
    data.value = cached
    return
  }
  const mine = ++seq
  loading.value = true
  error.value = ''
  try {
    const res = await endpoints.repoSummary(id)
    if (mine !== seq) return
    data.value = { ...res.summary, cached: res.cached }
    summaryCache.set(id, data.value)
  } catch (e) {
    if (mine !== seq) return
    error.value = e.message
  } finally {
    if (mine === seq) loading.value = false
  }
}

watch(
  () => props.repo.id,
  (id) => {
    data.value = null
    error.value = ''
    loading.value = false
    load(id)
  },
  { immediate: true },
)

// Position beside the card, flipping to the left when the right edge is full,
// and clamping vertically so the card never runs off screen.
const posStyle = computed(() => {
  const r = props.rect
  const PAD = 12
  const GAP = 14
  const vw = window.innerWidth
  const vh = window.innerHeight
  const W = Math.min(378, vw - PAD * 2)
  let left = r.right + GAP
  if (left + W > vw - PAD) left = r.left - W - GAP
  if (left < PAD) left = Math.max(PAD, Math.min(vw - W - PAD, r.left + 24))
  let top = r.top - 4
  const H = Math.min(430, vh * 0.7)
  if (top + H > vh - PAD) top = vh - H - PAD
  if (top < 76) top = 76
  return { left: `${left}px`, top: `${top}px`, width: `${W}px` }
})
</script>

<template>
  <Teleport to="body">
    <div class="repo-hover" :style="posStyle" @mouseenter="emit('enter')" @mouseleave="emit('leave')">
      <span class="rh-ticks" aria-hidden="true"></span>

      <div class="rh-eyebrow">
        <span class="rh-scan"><i></i> ai · readme digest</span>
        <span v-if="category" class="rh-cat"
          :style="{ color: category.color, borderColor: category.color + '59', background: category.color + '16' }">
          {{ category.name }}
        </span>
      </div>

      <div class="rh-head">
        <div class="rh-title">
          <div class="rh-owner">{{ repo.owner }}</div>
          <div class="rh-name">{{ repo.name }}</div>
        </div>
      </div>

      <div v-if="!aiEnabled" class="rh-note">
        在 <code>.env</code> 中配置 <code>DEEPSEEK_API_KEY</code> 后，悬浮即可查看 AI 简介。
      </div>

      <div v-else-if="loading" class="rh-loading">
        <span class="spinner"></span>
        <span>正在阅读 README…</span>
        <span class="rh-bars"><i></i><i></i><i></i></span>
      </div>

      <div v-else-if="error" class="rh-note error">
        <strong>AI 简介暂不可用</strong>
        <p>{{ error }}</p>
      </div>

      <template v-else-if="data">
        <p v-if="data.tagline" class="rh-tagline">{{ data.tagline }}</p>
        <p v-if="data.summary" class="rh-summary">{{ data.summary }}</p>
        <ul v-if="data.highlights && data.highlights.length" class="rh-list">
          <li v-for="h in data.highlights" :key="h">{{ h }}</li>
        </ul>
        <div v-if="data.audience" class="rh-audience">适合：{{ data.audience }}</div>
        <div class="rh-foot">
          <span>parsed from readme</span>
          <span v-if="data.cached === false" class="fresh">刚刚生成</span>
        </div>
      </template>
    </div>
  </Teleport>
</template>

<style scoped>
.repo-hover {
  position: fixed;
  z-index: 45;
  max-height: min(430px, 70vh);
  overflow-y: auto;
  padding: 15px 17px 13px;
  border-radius: 12px;
  border: 1px solid rgba(70, 227, 255, 0.26);
  background: linear-gradient(172deg, rgba(15, 26, 46, 0.97), rgba(5, 9, 18, 0.99));
  box-shadow:
    0 30px 70px -20px rgba(0, 0, 0, 0.92),
    0 0 50px -26px rgba(70, 227, 255, 0.7);
  backdrop-filter: blur(18px);
  animation: rh-in 0.2s var(--ease) both;
}
.repo-hover::before {
  content: "";
  position: absolute;
  inset: 0 0 auto 0;
  height: 1px;
  background: linear-gradient(90deg, transparent, var(--cyan), var(--amber), transparent);
  opacity: 0.8;
}
@keyframes rh-in {
  from {
    opacity: 0;
    transform: translateY(6px) scale(0.99);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
.rh-ticks {
  position: absolute;
  inset: 6px;
  pointer-events: none;
  opacity: 0.45;
  background:
    linear-gradient(var(--cyan), var(--cyan)) left top / 8px 1px no-repeat,
    linear-gradient(var(--cyan), var(--cyan)) left top / 1px 8px no-repeat,
    linear-gradient(var(--cyan), var(--cyan)) right bottom / 8px 1px no-repeat,
    linear-gradient(var(--cyan), var(--cyan)) right bottom / 1px 8px no-repeat;
}
.rh-eyebrow {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}
.rh-scan {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font: 500 8.5px/1 var(--mono);
  letter-spacing: 0.22em;
  text-transform: uppercase;
  color: var(--faint);
}
.rh-scan i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--green);
  animation: blink 2.2s steps(1, end) infinite;
}
.rh-cat {
  flex-shrink: 0;
  font: 500 9px/1.5 var(--mono);
  letter-spacing: 0.08em;
  padding: 2px 7px;
  border-radius: 4px;
  border: 1px solid;
  white-space: nowrap;
}
.rh-head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}
.rh-title {
  min-width: 0;
  flex: 1;
}
.rh-owner {
  font: 400 9.5px/1.3 var(--mono);
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--faint);
}
.rh-name {
  margin-top: 3px;
  font: 600 15px/1.3 var(--font-display);
  color: var(--text);
  word-break: break-all;
}
.rh-tagline {
  margin: 11px 0 0;
  padding-left: 10px;
  border-left: 2px solid var(--amber);
  font-size: 12.5px;
  font-weight: 600;
  color: var(--amber-soft);
  line-height: 1.55;
}
.rh-summary {
  margin: 9px 0 0;
  font-size: 12px;
  line-height: 1.75;
  color: var(--muted);
}
.rh-list {
  margin: 11px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rh-list li {
  position: relative;
  padding-left: 15px;
  font-size: 12px;
  line-height: 1.55;
  color: #cfdcf2;
}
.rh-list li::before {
  content: "";
  position: absolute;
  left: 2px;
  top: 0.62em;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--cyan);
  box-shadow: 0 0 8px rgba(70, 227, 255, 0.8);
}
.rh-audience {
  margin-top: 11px;
  font: 400 10.5px/1.6 var(--mono);
  letter-spacing: 0.02em;
  color: var(--cyan-soft);
  background: linear-gradient(90deg, rgba(70, 227, 255, 0.1), transparent);
  border-left: 2px solid rgba(70, 227, 255, 0.55);
  padding: 6px 9px;
  border-radius: 0 5px 5px 0;
}
.rh-foot {
  margin-top: 11px;
  padding-top: 8px;
  border-top: 1px solid var(--hair);
  display: flex;
  justify-content: space-between;
  font: 400 8.5px/1 var(--mono);
  letter-spacing: 0.18em;
  text-transform: uppercase;
  color: var(--faint);
}
.rh-foot .fresh {
  color: var(--green);
}
.rh-loading {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 20px 0 12px;
  font-size: 12px;
  color: var(--muted);
}
.rh-bars {
  display: inline-flex;
  gap: 3px;
  margin-left: auto;
}
.rh-bars i {
  width: 2px;
  height: 10px;
  background: var(--cyan);
  opacity: 0.5;
  animation: rh-bar 1s ease-in-out infinite;
}
.rh-bars i:nth-child(2) {
  animation-delay: 0.15s;
}
.rh-bars i:nth-child(3) {
  animation-delay: 0.3s;
}
@keyframes rh-bar {
  0%,
  100% {
    transform: scaleY(0.4);
    opacity: 0.3;
  }
  50% {
    transform: scaleY(1);
    opacity: 0.9;
  }
}
.rh-note {
  margin-top: 12px;
  font-size: 12px;
  line-height: 1.75;
  color: var(--muted);
}
.rh-note p {
  margin: 4px 0 0;
}
.rh-note.error strong {
  color: var(--red);
  font-weight: 600;
}
.rh-note code {
  font-family: var(--mono);
  font-size: 10.5px;
  color: var(--cyan-soft);
  background: rgba(70, 227, 255, 0.1);
  padding: 1px 5px;
  border-radius: 3px;
}
</style>
