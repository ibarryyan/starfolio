<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'

const props = defineProps({
  state: { type: Object, default: null },
  busy: { type: Boolean, default: false },
  syncing: { type: Boolean, default: false },
})
const emit = defineEmits(['toggle', 'interval', 'sync-now'])

const open = ref(false)
const btn = ref(null)
const panel = ref(null)
const pos = ref({ left: '0px', top: '0px', width: '320px' })
const now = ref(Date.now())
const customMin = ref('')

const PRESETS = [
  { sec: 60, label: '1 分钟' },
  { sec: 300, label: '5 分钟' },
  { sec: 900, label: '15 分钟' },
  { sec: 1800, label: '30 分钟' },
  { sec: 3600, label: '1 小时' },
  { sec: 21600, label: '6 小时' },
]

const enabled = computed(() => !!props.state?.enabled)
const interval = computed(() => props.state?.interval_seconds || 60)

// Header pill stays compact: "1m" / "30m" / "6h".
const shortInterval = computed(() => {
  const s = interval.value
  if (s % 3600 === 0) return `${s / 3600}h`
  if (s % 60 === 0) return `${s / 60}m`
  return `${s}s`
})

function fmtGap(ms) {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s} 秒`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} 分 ${s % 60 ? `${s % 60} 秒` : ''}`.trim()
  const h = Math.floor(m / 60)
  return `${h} 小时 ${m % 60 ? `${m % 60} 分` : ''}`.trim()
}
function fmtAgo(iso) {
  if (!iso) return '尚未运行'
  return `${fmtGap(now.value - new Date(iso).getTime())}前`
}

const nextIn = computed(() => {
  if (!enabled.value) return ''
  const at = props.state?.next_run_at
  if (!at) return ''
  const gap = new Date(at).getTime() - now.value
  // The scheduler ticks every 15s, so a due-and-pending user legitimately reads
  // "0 秒". Say "即将运行" instead of counting down into negative numbers.
  if (gap <= 0) return ''
  return fmtGap(gap)
})

const lastLine = computed(() => {
  const st = props.state
  if (!st?.last_run_at) return ''
  const trigger = st.last_trigger === 'auto' ? '自动' : '手动'
  const changed = (st.last_created || 0) + (st.last_updated || 0)
  return `${fmtAgo(st.last_run_at)} · ${trigger} · 变更 ${changed}`
})

const isPreset = computed(() => PRESETS.some((p) => p.sec === interval.value))

function place() {
  const r = btn.value?.getBoundingClientRect()
  if (!r) return
  const W = Math.min(332, window.innerWidth - 16)
  const left = Math.max(8, Math.min(r.right - W, window.innerWidth - W - 8))
  pos.value = { left: `${left}px`, top: `${r.bottom + 8}px`, width: `${W}px` }
}

function toggleOpen() {
  if (!open.value) {
    place()
    customMin.value = ''
  }
  open.value = !open.value
}

function close() {
  open.value = false
}

function onDocClick(e) {
  if (!open.value) return
  if (btn.value?.contains(e.target) || panel.value?.contains(e.target)) return
  close()
}

function onKey(e) {
  if (e.key === 'Escape' && open.value) close()
}

function applyCustom() {
  const m = Number(customMin.value)
  if (!Number.isFinite(m) || m <= 0) return
  const sec = Math.max(60, Math.round(m * 60))
  emit('interval', sec)
  customMin.value = ''
}

watch(open, (v) => {
  if (!v) return
  // Re-place after the panel renders: fonts/size can shift its width.
  requestAnimationFrame(place)
})

let tick = 0
onMounted(() => {
  tick = setInterval(() => { now.value = Date.now() }, 1000)
  window.addEventListener('resize', place)
  document.addEventListener('mousedown', onDocClick)
  document.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  clearInterval(tick)
  window.removeEventListener('resize', place)
  document.removeEventListener('mousedown', onDocClick)
  document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <button ref="btn" class="auto-pill" :class="{ on: enabled }" :aria-expanded="open"
    :title="enabled ? `自动同步已开启 · 每 ${shortInterval}` : '自动同步已关闭'" @click="toggleOpen">
    <span class="ap-track"><i class="ap-knob"></i></span>
    <span class="ap-label">AUTO</span>
    <span v-if="enabled" class="ap-val">{{ shortInterval }}</span>
  </button>

  <Teleport to="body">
    <div v-if="open" ref="panel" class="auto-panel" :style="pos" role="dialog" aria-label="自动同步设置">
      <div class="ap-row">
        <div>
          <div class="ap-title">自动同步</div>
          <div class="ap-sub">服务器按时拉取你的 Star，无需打开页面</div>
        </div>
        <button class="ap-switch" :class="{ on: enabled }" role="switch" :aria-checked="enabled"
          :disabled="busy" @click="emit('toggle', !enabled)">
          <i></i>
        </button>
      </div>

      <div class="ap-row col">
        <div class="ap-kicker">interval</div>
        <div class="ap-presets">
          <button v-for="p in PRESETS" :key="p.sec" class="ap-chip"
            :class="{ active: interval === p.sec }" :disabled="busy" @click="emit('interval', p.sec)">
            {{ p.label }}
          </button>
        </div>
        <div class="ap-custom">
          <input v-model="customMin" class="ap-input" type="number" min="1" step="1" inputmode="numeric"
            :placeholder="isPreset ? '自定义' : `当前 ${interval / 60} 分钟`" :disabled="busy"
            @keydown.enter="applyCustom" />
          <span class="ap-unit">分钟</span>
          <button class="ap-apply" :disabled="busy || !customMin" @click="applyCustom">应用</button>
        </div>
      </div>

      <div class="ap-status">
        <div v-if="!enabled" class="ap-line dim">自动同步已关闭，仅手动同步</div>
        <template v-else>
          <div class="ap-line">
            下次同步约 <b>{{ nextIn ? `${nextIn}后` : '即将运行' }}</b>
          </div>
          <div v-if="lastLine" class="ap-line dim">{{ lastLine }}</div>
          <div v-if="state?.last_status === 'error'" class="ap-line err" :title="state.last_message">
            {{ state.last_message || '上次同步失败' }}
          </div>
        </template>
      </div>

      <div class="ap-foot">
        <span v-if="enabled && interval <= 300" class="ap-hint">间隔越短，越容易触达 GitHub API 配额</span>
        <button class="btn btn-sm" :disabled="syncing" @click="emit('sync-now')">
          {{ syncing ? '同步中…' : '立即同步一次' }}
        </button>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.auto-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 11px;
  border-radius: 20px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.03);
  font: 500 9.5px/1 var(--mono);
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--faint);
  transition: color var(--dur-fast), border-color var(--dur-fast), background var(--dur-fast);
}
.auto-pill:hover {
  color: var(--cyan-soft);
  border-color: rgba(70, 227, 255, 0.3);
}
.auto-pill.on {
  color: var(--cyan);
  border-color: rgba(70, 227, 255, 0.38);
  background: rgba(70, 227, 255, 0.07);
  box-shadow: 0 0 18px -6px rgba(70, 227, 255, 0.6);
}
.ap-track {
  position: relative;
  width: 22px;
  height: 11px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: rgba(0, 0, 0, 0.4);
  flex-shrink: 0;
}
.ap-knob {
  position: absolute;
  top: 1px;
  left: 1px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--faint);
  transition: transform var(--dur-fast) var(--ease), background var(--dur-fast);
}
.auto-pill.on .ap-track {
  border-color: rgba(70, 227, 255, 0.45);
  background: rgba(70, 227, 255, 0.12);
}
.auto-pill.on .ap-knob {
  transform: translateX(11px);
  background: var(--cyan);
  box-shadow: 0 0 8px rgba(70, 227, 255, 0.7);
}
.auto-pill.on .ap-label {
  animation: ap-blink 2.6s steps(1, end) infinite;
}
@keyframes ap-blink {
  50% { opacity: 0.55; }
}
.ap-val {
  color: var(--amber-soft);
  letter-spacing: 0.06em;
}

.auto-panel {
  position: fixed;
  z-index: 70;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px;
  border-radius: 12px;
  border: 1px solid rgba(70, 227, 255, 0.24);
  background: linear-gradient(175deg, #0b1425, #060a14);
  box-shadow:
    0 30px 80px -24px rgba(0, 0, 0, 0.95),
    0 0 0 1px rgba(255, 255, 255, 0.02) inset,
    0 0 50px -30px rgba(70, 227, 255, 0.6);
  animation: ap-in 0.22s var(--ease) both;
}
@keyframes ap-in {
  from { opacity: 0; transform: translateY(-6px); }
  to { opacity: 1; transform: none; }
}
.ap-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}
.ap-row.col {
  flex-direction: column;
  gap: 9px;
}
.ap-title {
  font: 600 13px/1.3 var(--font-display);
  letter-spacing: 0.02em;
}
.ap-sub {
  margin-top: 4px;
  font-size: 11px;
  line-height: 1.5;
  color: var(--faint);
}
.ap-switch {
  position: relative;
  width: 38px;
  height: 22px;
  flex-shrink: 0;
  border-radius: 12px;
  border: 1px solid var(--border);
  background: rgba(0, 0, 0, 0.45);
  transition: border-color var(--dur-fast), background var(--dur-fast), box-shadow var(--dur-fast);
}
.ap-switch i {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #5c7396;
  transition: transform var(--dur-base) var(--ease), background var(--dur-fast);
}
.ap-switch.on {
  border-color: rgba(70, 227, 255, 0.5);
  background: rgba(70, 227, 255, 0.16);
  box-shadow: 0 0 16px -4px rgba(70, 227, 255, 0.7);
}
.ap-switch.on i {
  transform: translateX(16px);
  background: var(--cyan);
}
.ap-switch:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.ap-kicker {
  font: 500 9px/1 var(--mono);
  letter-spacing: 0.2em;
  text-transform: uppercase;
  color: var(--faint);
}
.ap-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.ap-chip {
  padding: 6px 9px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.02);
  font: 500 11px/1 var(--mono);
  color: var(--muted);
  transition: color var(--dur-fast), border-color var(--dur-fast), background var(--dur-fast);
}
.ap-chip:hover:not(:disabled) {
  color: var(--cyan-soft);
  border-color: rgba(70, 227, 255, 0.3);
}
.ap-chip.active {
  color: var(--amber-soft);
  border-color: rgba(255, 180, 87, 0.45);
  background: rgba(255, 180, 87, 0.1);
}
.ap-custom {
  display: flex;
  align-items: center;
  gap: 6px;
}
.ap-input {
  flex: 1;
  min-width: 0;
  height: 30px;
  padding: 4px 9px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: rgba(4, 8, 16, 0.7);
  font: 500 11.5px/1 var(--mono);
  outline: none;
}
.ap-input:focus {
  border-color: rgba(70, 227, 255, 0.45);
}
.ap-input::-webkit-outer-spin-button,
.ap-input::-webkit-inner-spin-button {
  -webkit-appearance: none;
  margin: 0;
}
.ap-unit {
  font: 400 10.5px/1 var(--mono);
  color: var(--faint);
}
.ap-apply {
  height: 30px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--surface-2);
  font-size: 11.5px;
}
.ap-apply:hover:not(:disabled) {
  border-color: rgba(70, 227, 255, 0.3);
  color: var(--cyan-soft);
}
.ap-apply:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}
.ap-status {
  padding: 9px 10px;
  border-radius: 8px;
  border: 1px solid var(--hair);
  background: rgba(0, 0, 0, 0.22);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.ap-line {
  font: 400 11.5px/1.5 var(--mono);
  color: var(--text);
}
.ap-line b {
  color: var(--amber-soft);
  font-weight: 600;
}
.ap-line.dim {
  color: var(--faint);
}
.ap-line.err {
  color: var(--red);
  /* Long GitHub errors must not stretch the panel: clamp to two lines with an
     ellipsis and keep the full text in the title tooltip. */
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-all;
}
.ap-foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
}
.ap-hint {
  margin-right: auto;
  font: 400 10px/1.4 var(--mono);
  color: var(--faint);
}

/* Phones: the header already wraps into rows, so the pill drops its wordmark
   and keeps the track + interval — state and cadence are still visible. */
@media (max-width: 620px) {
  .auto-pill {
    height: 32px;
    padding: 0 9px;
    gap: 5px;
  }
  .ap-label {
    display: none;
  }
}
</style>
