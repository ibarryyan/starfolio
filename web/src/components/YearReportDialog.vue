<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { endpoints } from '../api.js'
import { drawYearCard, cardBlob } from '../reportCard.js'

const props = defineProps({
  open: { type: Boolean, default: false },
  userName: { type: String, default: '' },
  // Printed on the card and encoded into its QR code. Comes from the server so
  // the deployed domain never has to be duplicated in the frontend.
  siteUrl: { type: String, default: '' },
})
const emit = defineEmits(['close'])

const canvas = ref(null)
const stats = ref(null)
const loading = ref(false)
const error = ref('')
const year = ref(new Date().getFullYear())
const exporting = ref(false)
// Sharing is only offered where the platform exposes it; on desktop the button
// would open a download dialog with no useful alternatives, so it stays hidden.
const canShare = ref(false)

const thisYear = new Date().getFullYear()
const years = computed(() => {
  const out = []
  for (let y = thisYear; y >= thisYear - 6; y--) out.push(y)
  return out
})

async function load() {
  if (!props.open) return
  loading.value = true
  error.value = ''
  try {
    stats.value = await endpoints.yearReport(year.value)
    await nextTick()
    if (canvas.value && stats.value) {
      drawYearCard(canvas.value, stats.value, props.userName || '我', props.siteUrl)
    }
  } catch (e) {
    error.value = e.message || '生成报告失败'
  } finally {
    loading.value = false
  }
}

watch(() => props.open, (open) => {
  if (open) {
    canShare.value = typeof navigator !== 'undefined' && !!navigator.share
      && !!navigator.canShare
      && navigator.canShare({ files: [new File([new Blob([''])], 'a.png', { type: 'image/png' })] })
    load()
  }
})

watch(year, () => { if (props.open) load() })

async function fileName() {
  return `starfolio-${year.value}.png`
}

async function ensureBlob() {
  if (!canvas.value) throw new Error('画布尚未就绪')
  return cardBlob(canvas.value)
}

// A real download link rather than window.open: mobile browsers block the
// latter, and Safari's share sheet prefers a File object anyway.
async function download() {
  if (exporting.value || !canvas.value) return
  exporting.value = true
  try {
    const blob = await ensureBlob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = await fileName()
    a.rel = 'noopener'
    document.body.appendChild(a)
    a.click()
    a.remove()
    // Revoking immediately can cancel the download in Safari; a tick is enough.
    setTimeout(() => URL.revokeObjectURL(url), 2000)
  } catch (e) {
    error.value = e.message || '导出失败'
  } finally {
    exporting.value = false
  }
}

async function share() {
  if (exporting.value || !canvas.value) return
  exporting.value = true
  try {
    const blob = await ensureBlob()
    const file = new File([blob], await fileName(), { type: 'image/png' })
    if (navigator.canShare?.({ files: [file] })) {
      await navigator.share({ files: [file], title: `${year.value} 年度星图` })
    } else {
      await download()
    }
  } catch (e) {
    // Dismissing the share sheet throws AbortError; that is not a failure.
    if (e?.name !== 'AbortError') error.value = e.message || '分享失败'
  } finally {
    exporting.value = false
  }
}

function close() {
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="close">
      <div class="dialog report-dialog" role="dialog" aria-modal="true" aria-label="年度报告">
        <div class="dialog-head">
          <h3>年度星图 · {{ year }}</h3>
          <div style="display: flex; align-items: center; gap: 8px">
            <select v-model.number="year" class="report-year mono" aria-label="选择年份">
              <option v-for="y in years" :key="y" :value="y">{{ y }}</option>
            </select>
            <button class="icon-btn" aria-label="关闭" @click="close">
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
              </svg>
            </button>
          </div>
        </div>

        <div class="dialog-body report-body">
          <p v-if="error" class="report-error">{{ error }}</p>
          <div v-if="loading" class="report-loading">
            <span class="spinner" style="width: 14px; height: 14px"></span>
            正在统计 {{ year }} 年的记录…
          </div>
          <!-- The canvas is never hidden: its pixels are the export, so hiding
               and re-showing it would risk drawing into a display:none surface
               on some browsers. -->
          <canvas ref="canvas" class="report-canvas" :class="{ dim: loading || !!error }"></canvas>
          <p class="report-hint">长按图片可直接保存；下面的按钮也能存成 PNG。</p>
        </div>

        <div class="dialog-foot">
          <button class="btn btn-sm" :disabled="exporting || loading || !!error" @click="download">
            {{ exporting ? '处理中…' : '下载图片' }}
          </button>
          <button v-if="canShare" class="btn btn-sm btn-cyan" :disabled="exporting || loading || !!error"
            @click="share">
            分享
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
