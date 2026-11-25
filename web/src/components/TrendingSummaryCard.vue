<script setup>
import { computed, ref, watch } from 'vue'
import { endpoints } from '../api.js'
import { trendingSummaryCache } from '../utils.js'

const props = defineProps({
  repo: { type: Object, required: true },
  rect: { type: Object, required: true },
  // The dialog's box, if known: the card prefers to sit outside it so the
  // ranking list stays readable while the note is shown.
  dialogRect: { type: Object, default: null },
  // Inline mode drops the floating card and expands inside the hovered row.
  // A narrow window has no margin to spare, and covering the list there costs
  // more than it gains.
  inline: { type: Boolean, default: false },
  aiEnabled: { type: Boolean, default: true },
})
const emit = defineEmits(['enter', 'leave'])

const data = ref(null)
const loading = ref(false)
const error = ref('')
let seq = 0

async function load(repo) {
  if (!props.aiEnabled || !repo?.full_name) return
  const cached = trendingSummaryCache.get(repo.full_name)
  if (cached) {
    data.value = cached
    return
  }
  const mine = ++seq
  loading.value = true
  error.value = ''
  try {
    const res = await endpoints.trendingSummary(repo)
    if (mine !== seq) return
    data.value = { ...res.summary, cached: res.cached }
    trendingSummaryCache.set(repo.full_name, data.value)
  } catch (e) {
    if (mine !== seq) return
    error.value = e.message
  } finally {
    if (mine === seq) loading.value = false
  }
}

watch(
  () => props.repo.full_name,
  () => {
    data.value = null
    error.value = ''
    loading.value = false
    load(props.repo)
  },
  { immediate: true },
)

// Anchor to the row, preferring the empty margin outside the dialog. Falling
// back to the row itself only happens when the window is too narrow for a
// side column, where overlapping the list is unavoidable.
const posStyle = computed(() => {
  const r = props.rect
  const d = props.dialogRect
  const PAD = 12
  const GAP = 14
  const vw = window.innerWidth
  const vh = window.innerHeight
  const W = Math.min(340, vw - PAD * 2)

  // Outside the dialog: left margin first, then right margin.
  if (d) {
    const leftRoom = d.left - GAP - PAD
    const rightRoom = vw - d.right - GAP - PAD
    if (leftRoom >= W) {
      let top = clampTop(r.top - 6, 380, vh, PAD)
      return { left: `${d.left - GAP - W}px`, top: `${top}px`, width: `${W}px` }
    }
    if (rightRoom >= W) {
      let top = clampTop(r.top - 6, 380, vh, PAD)
      return { left: `${d.right + GAP}px`, top: `${top}px`, width: `${W}px` }
    }
  }

  // Narrow window: hug the row, staying inside the viewport.
  let left = r.left - W - GAP
  if (left < PAD) left = r.right + GAP
  if (left + W > vw - PAD) left = Math.max(PAD, vw - W - PAD)
  const top = clampTop(r.top - 6, 380, vh, PAD)
  return { left: `${left}px`, top: `${top}px`, width: `${W}px` }
})

function clampTop(top, maxHeight, vh, pad) {
  const H = Math.min(maxHeight, vh * 0.72)
  if (top + H > vh - pad) top = Math.max(pad, vh - H - pad)
  return Math.max(pad, top)
}
</script>

<template>
  <Teleport to="body" :disabled="inline">
    <div class="tr-hover" :class="{ inline }" :style="inline ? null : posStyle"
      @mouseenter="emit('enter')" @mouseleave="emit('leave')">
      <div class="tr-eyebrow">
        <span class="tr-scan"><i></i> ai · readme digest</span>
        <span class="tr-gain">+{{ repo.gained }} {{ repo.periodUnit || 'stars' }}</span>
      </div>

      <!-- The row already shows the name, so inline mode skips the repeat. -->
      <div v-if="!inline" class="tr-name">
        <span class="tr-owner">{{ repo.owner }}/</span><span>{{ repo.name }}</span>
      </div>

      <div v-if="!aiEnabled" class="tr-note">
        在 <code>.env</code> 中配置 <code>DEEPSEEK_API_KEY</code> 后，悬浮即可查看 AI 简介。
      </div>

      <div v-else-if="loading" class="tr-loading">
        <span class="spinner"></span>
        <span>正在阅读 README…</span>
        <span class="tr-bars"><i></i><i></i><i></i></span>
      </div>

      <div v-else-if="error" class="tr-note error">
        <strong>AI 简介暂不可用</strong>
        <p>{{ error }}</p>
      </div>

      <template v-else-if="data">
        <p v-if="data.tagline" class="tr-tagline">{{ data.tagline }}</p>
        <p v-if="data.summary" class="tr-summary">{{ data.summary }}</p>
        <ul v-if="data.highlights && data.highlights.length" class="tr-list">
          <li v-for="h in data.highlights" :key="h">{{ h }}</li>
        </ul>
        <div v-if="data.audience" class="tr-audience">适合：{{ data.audience }}</div>
        <div class="tr-foot">
          <span>parsed from readme</span>
          <span v-if="data.cached === false" class="fresh">刚刚生成</span>
        </div>
      </template>
    </div>
  </Teleport>
</template>

<style scoped>
.tr-hover {
  position: fixed;
  /* Above the dialog overlay (60) but below toasts (80). */
  z-index: 70;
  max-height: min(380px, 72vh);
  overflow-y: auto;
  padding: 13px 15px 11px;
  border-radius: 11px;
  border: 1px solid rgba(70, 227, 255, 0.26);
  background: linear-gradient(172deg, rgba(15, 26, 46, 0.97), rgba(5, 9, 18, 0.99));
  box-shadow:
    0 26px 60px -18px rgba(0, 0, 0, 0.92),
    0 0 44px -24px rgba(70, 227, 255, 0.7);
  backdrop-filter: blur(18px);
  animation: tr-in 0.18s var(--ease) both;
}
/* Inline: a plain block inside the row, so nothing is covered. */
.tr-hover.inline {
  position: static;
  z-index: auto;
  max-height: none;
  margin-top: 8px;
  padding: 10px 12px 9px;
  border-radius: 8px;
  background: rgba(70, 227, 255, 0.045);
  box-shadow: none;
  backdrop-filter: none;
  animation: none;
}
.tr-hover:not(.inline)::before {
  content: "";
  position: absolute;
  inset: 0 0 auto 0;
  height: 1px;
  background: linear-gradient(90deg, transparent, var(--cyan), var(--amber), transparent);
  opacity: 0.8;
}
@keyframes tr-in {
  from {
    opacity: 0;
    transform: translateY(5px) scale(0.995);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
.tr-eyebrow {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 8px;
}
.tr-scan {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font: 500 8px/1 var(--mono);
  letter-spacing: 0.22em;
  text-transform: uppercase;
  color: var(--faint);
}
.tr-scan i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--green);
  animation: blink 2.2s steps(1, end) infinite;
}
.tr-gain {
  flex-shrink: 0;
  font: 500 9px/1 var(--mono);
  letter-spacing: 0.06em;
  color: var(--amber);
  white-space: nowrap;
}
.tr-name {
  font: 600 13.5px/1.3 var(--font-display);
  color: var(--text);
  word-break: break-all;
}
.tr-owner {
  font-weight: 400;
  color: var(--faint);
}
.tr-tagline {
  margin: 10px 0 0;
  padding-left: 9px;
  border-left: 2px solid var(--amber);
  font-size: 12px;
  font-weight: 600;
  color: var(--amber-soft);
  line-height: 1.55;
}
.tr-summary {
  margin: 8px 0 0;
  font-size: 11.5px;
  line-height: 1.75;
  color: var(--muted);
}
.tr-list {
  margin: 9px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.tr-list li {
  position: relative;
  padding-left: 14px;
  font-size: 11.5px;
  line-height: 1.5;
  color: #cfdcf2;
}
.tr-list li::before {
  content: "";
  position: absolute;
  left: 2px;
  top: 0.6em;
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: var(--cyan);
  box-shadow: 0 0 7px rgba(70, 227, 255, 0.8);
}
.tr-audience {
  margin-top: 9px;
  font: 400 10px/1.6 var(--mono);
  color: var(--cyan-soft);
  background: linear-gradient(90deg, rgba(70, 227, 255, 0.1), transparent);
  border-left: 2px solid rgba(70, 227, 255, 0.55);
  padding: 5px 8px;
  border-radius: 0 5px 5px 0;
}
.tr-foot {
  margin-top: 9px;
  padding-top: 7px;
  border-top: 1px solid var(--hair);
  display: flex;
  justify-content: space-between;
  font: 400 8px/1 var(--mono);
  letter-spacing: 0.18em;
  text-transform: uppercase;
  color: var(--faint);
}
.tr-foot .fresh {
  color: var(--green);
}
.tr-loading {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 16px 0 10px;
  font-size: 11.5px;
  color: var(--muted);
}
.tr-bars {
  display: inline-flex;
  gap: 3px;
  margin-left: auto;
}
.tr-bars i {
  width: 2px;
  height: 9px;
  background: var(--cyan);
  opacity: 0.5;
  animation: tr-bar 1s ease-in-out infinite;
}
.tr-bars i:nth-child(2) {
  animation-delay: 0.15s;
}
.tr-bars i:nth-child(3) {
  animation-delay: 0.3s;
}
@keyframes tr-bar {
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
.tr-note {
  margin-top: 10px;
  font-size: 11.5px;
  line-height: 1.7;
  color: var(--muted);
}
.tr-note p {
  margin: 4px 0 0;
}
.tr-note.error strong {
  color: var(--red);
  font-weight: 600;
}
.tr-note code {
  font-family: var(--mono);
  font-size: 10px;
  color: var(--cyan-soft);
  background: rgba(70, 227, 255, 0.1);
  padding: 1px 5px;
  border-radius: 3px;
}
</style>
