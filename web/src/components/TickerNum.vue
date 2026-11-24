<script setup>
import { onUnmounted, ref, watch } from 'vue'

/**
 * Instrument-style number readout: eases from the previous value to the next
 * one whenever `value` changes, so totals feel like live telemetry.
 */
const props = defineProps({
  value: { type: Number, default: 0 },
  duration: { type: Number, default: 820 },
})

const shown = ref(0)
let raf = 0

const reduced = () =>
  typeof window !== 'undefined' &&
  window.matchMedia('(prefers-reduced-motion: reduce)').matches

function run(to) {
  cancelAnimationFrame(raf)
  if (reduced()) {
    shown.value = to
    return
  }
  const from = shown.value
  const delta = to - from
  if (!delta) return
  const start = performance.now()
  const step = (now) => {
    const p = Math.min(1, (now - start) / props.duration)
    // easeOutExpo — fast settle, no bounce
    const e = p === 1 ? 1 : 1 - Math.pow(2, -10 * p)
    shown.value = from + delta * e
    if (p < 1) raf = requestAnimationFrame(step)
    else shown.value = to
  }
  raf = requestAnimationFrame(step)
}

watch(() => props.value, run, { immediate: true })
onUnmounted(() => cancelAnimationFrame(raf))
</script>

<template>
  <span class="ticker">{{ Math.round(shown).toLocaleString('en-US') }}</span>
</template>

<style scoped>
.ticker {
  display: inline-block;
  font-variant-numeric: tabular-nums;
}
</style>
