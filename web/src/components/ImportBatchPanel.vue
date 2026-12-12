<script setup>
import { ref, watch } from 'vue'
import { endpoints } from '../api.js'

const props = defineProps({
  open: { type: Boolean, default: false },
})
const emit = defineEmits(['close', 'view-batch', 'changed'])

const items = ref([])
const loading = ref(false)
const error = ref('')
const busyKey = ref('')
// Undo is confirmed inline rather than through the global confirm dialog: the
// count and the warning belong next to the batch being removed.
const confirmKey = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const data = await endpoints.importBatches()
    items.value = data.items || []
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}

watch(() => props.open, (open) => {
  confirmKey.value = ''
  if (open) load()
})

async function undo(batch) {
  if (busyKey.value) return
  busyKey.value = batch.batch_key
  error.value = ''
  try {
    const res = await endpoints.undoImport(batch.batch_key)
    confirmKey.value = ''
    await load()
    emit('changed', res)
  } catch (e) {
    error.value = e.message
  } finally {
    busyKey.value = ''
  }
}

function fmtDate(v) {
  if (!v) return ''
  const d = String(v).slice(0, 10)
  return d
}

function label(b) {
  if (b.note) return b.note
  if (b.source_login) return `来自 ${b.source_login}`
  return '未命名导入'
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog batch-dialog" role="dialog" aria-modal="true" aria-labelledby="batch-title">
        <div class="dialog-head">
          <h3 id="batch-title">我的导入记录</h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>

        <div class="dialog-body">
          <div v-if="loading" class="batch-empty">
            <span class="spinner"></span>
            <span class="muted">读取中…</span>
          </div>

          <div v-else-if="error" class="batch-empty">
            <p class="import-error">{{ error }}</p>
            <button class="btn btn-sm" @click="load">重试</button>
          </div>

          <div v-else-if="!items.length" class="batch-empty">
            <svg width="34" height="34" viewBox="0 0 24 24" fill="none" stroke="rgba(70,227,255,.35)" stroke-width="1.4">
              <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
              <polyline points="7 8 12 3 17 8" />
              <line x1="12" y1="3" x2="12" y2="15" />
            </svg>
            <p class="muted">还没有导入过别人的文件。</p>
            <p class="faint-sm">在「导入 / 导出」里选择一份 .starfolio.json 开始。</p>
          </div>

          <div v-else class="batch-list">
            <div v-for="b in items" :key="b.batch_key" class="batch"
              :class="{ fading: confirmKey === b.batch_key }">
              <div class="batch-main">
                <div class="batch-title">
                  <b>{{ label(b) }}</b>
                  <span class="batch-date mono">{{ fmtDate(b.created_at) }}</span>
                </div>
                <div class="batch-meta">
                  <span v-if="b.source_login" class="batch-src mono">@{{ b.source_login }}</span>
                  <span>新增 {{ b.new_count }}</span>
                  <span v-if="b.skipped_count">跳过 {{ b.skipped_count }}</span>
                  <span v-if="b.tag_count">标签 +{{ b.tag_count }}</span>
                  <span class="batch-left" :class="{ zero: !b.remaining }">
                    {{ b.remaining ? `还剩 ${b.remaining} 个可撤销` : '已全部并入你的 Star' }}
                  </span>
                </div>
              </div>

              <div class="batch-actions">
                <button v-if="b.remaining" class="btn btn-sm" @click="emit('view-batch', b)">查看</button>
                <button v-if="b.remaining" class="btn btn-sm btn-danger"
                  :disabled="!!busyKey" @click="confirmKey = b.batch_key">
                  撤销
                </button>
              </div>

              <!-- Confirmation replaces the row's actions rather than stacking
                   another modal on top of this one. -->
              <div v-if="confirmKey === b.batch_key" class="batch-confirm">
                <p>
                  将删除这批导入中仍在库里的 <b>{{ b.remaining }}</b> 个仓库，连同它们的标签关联。
                  你后来手动加过的备注、分类会一起丢失。
                  <span class="warn-line">不可撤销，也不会影响 GitHub。</span>
                </p>
                <div class="batch-confirm-actions">
                  <button class="btn btn-sm" :disabled="!!busyKey" @click="confirmKey = ''">取消</button>
                  <button class="btn btn-sm btn-danger" :disabled="!!busyKey" @click="undo(b)">
                    <span v-if="busyKey === b.batch_key" class="spinner"
                      style="width: 11px; height: 11px; border-width: 1.5px"></span>
                    确认删除 {{ b.remaining }} 个
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="dialog-foot">
          <span class="foot-note">撤销只删除导入带来的记录，你在 GitHub 上真实 Star 的不受影响</span>
          <button class="btn" @click="emit('close')">关闭</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.batch-dialog {
  width: min(600px, 100%);
}
.batch-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 9px;
  padding: 30px 0;
  text-align: center;
}
.batch-empty p {
  margin: 0;
  font-size: 12.5px;
}
.faint-sm {
  color: var(--faint);
  font-size: 11px !important;
}

.batch-list {
  display: flex;
  flex-direction: column;
  gap: 9px;
}
.batch {
  border: 1px solid var(--hair);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.02);
  overflow: hidden;
  transition: border-color var(--dur-fast);
}
.batch.fading {
  border-color: rgba(200, 70, 70, 0.4);
}
.batch-main {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 11px 12px;
}
.batch-title {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}
.batch-title b {
  font-size: 12.5px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 250px;
}
.batch-date {
  font-size: 10px;
  color: var(--faint);
  flex-shrink: 0;
}
.batch-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 9px;
  margin-top: 4px;
  font-size: 10.5px;
  color: var(--muted);
}
.batch-src {
  color: var(--cyan-soft);
  font-size: 10px;
}
.batch-left {
  color: var(--amber-soft);
}
.batch-left.zero {
  color: var(--faint);
}
.batch-main > .batch-title,
.batch-main > div {
  min-width: 0;
}
.batch-actions {
  display: flex;
  gap: 6px;
  margin-left: auto;
  flex-shrink: 0;
}

.batch-confirm {
  padding: 10px 12px 12px;
  border-top: 1px solid var(--hair);
  background: rgba(200, 70, 70, 0.05);
  display: flex;
  flex-direction: column;
  gap: 9px;
}
.batch-confirm p {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.65;
  color: var(--muted);
}
.batch-confirm b {
  color: var(--text);
}
.warn-line {
  display: block;
  margin-top: 3px;
  color: #ff9a9a;
}
.batch-confirm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.dialog-foot {
  align-items: center;
  justify-content: space-between;
}
.foot-note {
  font-size: 10.5px;
  color: var(--faint);
  text-align: left;
}
.import-error {
  margin: 0;
  font-size: 12px;
  color: #ff8b8b;
}
</style>
