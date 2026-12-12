<script setup>
import { computed, ref, watch } from 'vue'
import { endpoints } from '../api.js'

const props = defineProps({
  open: { type: Boolean, default: false },
  userName: { type: String, default: '' },
})
const emit = defineEmits(['close', 'imported'])

// stage: pick → preview → done
const stage = ref('pick')
const busy = ref(false)
const error = ref('')
const fileName = ref('')
const note = ref('')
const preview = ref(null)
const result = ref(null)
const dragging = ref(false)
const fileInput = ref(null)

function reset() {
  stage.value = 'pick'
  busy.value = false
  error.value = ''
  fileName.value = ''
  note.value = ''
  preview.value = null
  result.value = null
  dragging.value = false
}

watch(() => props.open, (open) => {
  if (open) reset()
})

// A 10MB cap matches the server's import limit: refusing here gives the user a
// clear message instead of a failed request after a long upload.
const MAX_BYTES = 10 * 1024 * 1024

function pick() {
  fileInput.value?.click()
}

async function onPick(e) {
  const file = e.target.files?.[0]
  // Clear the input so picking the same file again still fires a change event.
  e.target.value = ''
  if (file) await readFile(file)
}

async function onDrop(e) {
  dragging.value = false
  const file = e.dataTransfer?.files?.[0]
  if (file) await readFile(file)
}

async function readFile(file) {
  error.value = ''
  if (file.size > MAX_BYTES) {
    error.value = `文件 ${(file.size / 1024 / 1024).toFixed(1)}MB，超过 10MB 上限`
    return
  }
  let text
  try {
    text = await file.text()
  } catch {
    error.value = '读取文件失败'
    return
  }
  let payload
  try {
    payload = JSON.parse(text)
  } catch {
    // Name the actual problem: a wrong file and a broken file need different
    // fixes, and a generic "导入失败" sends the user looking in the wrong place.
    error.value = '这不是一个 JSON 文件，或者文件内容已损坏'
    return
  }
  if (payload?.format !== 'starfolio.export') {
    error.value = '这不是 Starfolio 导出的文件（format 字段不匹配）'
    return
  }
  fileName.value = file.name
  busy.value = true
  try {
    preview.value = await endpoints.previewImport(payload, note.value)
    stage.value = 'preview'
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
  // Keep the parsed payload for the confirm step: what the user just reviewed
  // is exactly what gets written, with no second read of the file.
  currentPayload = payload
}

let currentPayload = null

const hasNothingToImport = computed(() => preview.value && preview.value.new === 0)

async function confirmImport() {
  if (!currentPayload || busy.value) return
  busy.value = true
  error.value = ''
  try {
    result.value = await endpoints.importRepos(currentPayload, note.value)
    stage.value = 'done'
    emit('imported', result.value)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

function fmtDate(v) {
  if (!v) return ''
  return String(v).slice(0, 10)
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog import-dialog" role="dialog" aria-modal="true" aria-labelledby="import-title">
        <div class="dialog-head">
          <h3 id="import-title">导入星集</h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>

        <div class="dialog-body">
          <!-- Step 1: choose the file -->
          <template v-if="stage === 'pick'">
            <div class="drop" :class="{ over: dragging, busy }" @click="pick" @dragover.prevent="dragging = true"
              @dragleave.prevent="dragging = false" @drop.prevent="onDrop">
              <span v-if="busy" class="spinner lg"></span>
              <template v-else>
                <svg width="34" height="34" viewBox="0 0 24 24" fill="none" stroke="rgba(70,227,255,.45)"
                  stroke-width="1.4">
                  <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
                  <polyline points="7 8 12 3 17 8" />
                  <line x1="12" y1="3" x2="12" y2="15" />
                </svg>
                <p>拖入或点击选择 <b>.starfolio.json</b></p>
                <span class="drop-hint">对方在「导入 / 导出 → 导出为文件」生成的分享文件</span>
              </template>
              <input ref="fileInput" type="file" accept=".json,application/json" hidden @change="onPick" />
            </div>
            <p v-if="error" class="import-error">{{ error }}</p>
          </template>

          <!-- Step 2: the diff, before anything is written -->
          <template v-else-if="stage === 'preview' && preview">
            <div class="who">
              <span class="who-mark">@</span>
              <div>
                <b>{{ preview.owner_login || '未知用户' }}</b>
                <span v-if="preview.exported_at" class="who-date mono">导出于 {{ fmtDate(preview.exported_at) }}</span>
              </div>
            </div>

            <div class="stat-grid">
              <div class="stat">
                <span class="stat-k">将新增</span>
                <b class="stat-v cyan">{{ preview.new }}</b>
              </div>
              <div class="stat">
                <span class="stat-k">已存在，跳过</span>
                <b class="stat-v">{{ preview.skipped }}</b>
              </div>
              <div class="stat">
                <span class="stat-k">共读取</span>
                <b class="stat-v muted">{{ preview.total }}</b>
              </div>
            </div>

            <p v-if="preview.skipped_unstarred" class="import-note">
              其中 {{ preview.skipped_unstarred }} 个在你库里已被标记为「已取消 Star」，导入不会改动它们。
            </p>

            <div v-if="preview.tags_to_create.length || preview.tags_reused.length" class="tag-plan">
              <div class="label">标签处理</div>
              <p v-if="preview.tags_to_create.length">
                新建 {{ preview.tags_to_create.length }} 个：
                <span v-for="t in preview.tags_to_create" :key="t" class="plan-tag new">{{ t }}</span>
              </p>
              <p v-if="preview.tags_reused.length">
                复用你已有的 {{ preview.tags_reused.length }} 个：
                <span v-for="t in preview.tags_reused" :key="t" class="plan-tag">{{ t }}</span>
              </p>
            </div>

            <div class="label">给这批导入起个标记（可选）</div>
            <input v-model="note" class="input" maxlength="200"
              :placeholder="`来自 ${preview.owner_login || '分享者'} 的星单`" />

            <p v-if="preview.skipped && !preview.new" class="import-note warn">
              这个文件里的仓库你都已经有了，导入不会产生任何变化。
            </p>
            <p v-if="error" class="import-error">{{ error }}</p>
          </template>

          <!-- Step 3: what actually happened -->
          <template v-else-if="stage === 'done' && result">
            <div class="done">
              <svg width="40" height="40" viewBox="0 0 24 24" fill="none" stroke="var(--cyan)" stroke-width="1.6">
                <circle cx="12" cy="12" r="9.5" />
                <polyline points="7.5 12.5 10.5 15.5 16.5 9" />
              </svg>
              <h4>导入完成</h4>
              <p class="muted">
                新增 {{ result.new }} 个仓库<span v-if="result.tags_created">，新建 {{ result.tags_created }} 个标签</span>。
                <template v-if="result.skipped">已存在并跳过的有 {{ result.skipped }} 个。</template>
              </p>
              <p class="done-hint">
                在侧栏「05 · 来源」里可以只看这批导入，或到「我的导入记录」整批撤销。
              </p>
            </div>
          </template>
        </div>

        <div class="dialog-foot">
          <template v-if="stage === 'pick'">
            <button class="btn" @click="emit('close')">取消</button>
          </template>
          <template v-else-if="stage === 'preview'">
            <button class="btn" :disabled="busy" @click="reset">重新选择文件</button>
            <button class="btn btn-primary" :disabled="busy || hasNothingToImport" @click="confirmImport">
              <span v-if="busy" class="spinner" style="width: 12px; height: 12px; border-width: 1.5px"></span>
              确认导入{{ preview?.new ? ` ${preview.new} 个` : '' }}
            </button>
          </template>
          <template v-else>
            <button class="btn btn-primary" @click="emit('close')">完成</button>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.import-dialog {
  width: min(560px, 100%);
}
.drop {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 9px;
  min-height: 168px;
  padding: 22px;
  border: 1px dashed rgba(70, 227, 255, 0.28);
  border-radius: 12px;
  background: rgba(70, 227, 255, 0.03);
  cursor: pointer;
  transition:
    border-color var(--dur-fast),
    background var(--dur-fast);
}
.drop:hover,
.drop.over {
  border-color: rgba(70, 227, 255, 0.55);
  background: rgba(70, 227, 255, 0.07);
}
.drop.busy {
  cursor: progress;
}
.drop p {
  margin: 0;
  font-size: 13px;
  color: var(--text);
}
.drop p b {
  color: var(--cyan-soft);
  font-family: var(--mono);
  font-size: 12px;
}
.drop-hint {
  font-size: 11px;
  color: var(--faint);
  text-align: center;
}

.who {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 13px;
  border: 1px solid var(--hair);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.02);
}
.who-mark {
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: rgba(70, 227, 255, 0.12);
  color: var(--cyan);
  font: 600 13px/1 var(--mono);
  flex-shrink: 0;
}
.who b {
  font-size: 13px;
  font-family: var(--mono);
}
.who-date {
  margin-left: 8px;
  font-size: 10.5px;
  color: var(--faint);
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 9px;
}
.stat {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 11px 12px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid var(--hair);
}
.stat-k {
  font-size: 10.5px;
  letter-spacing: 0.05em;
  color: var(--faint);
}
.stat-v {
  font: 600 21px/1 var(--font-display);
}
.stat-v.cyan {
  color: var(--cyan);
}
.stat-v.muted {
  color: var(--muted);
}

.tag-plan {
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.tag-plan p {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
}
.plan-tag {
  padding: 2px 8px;
  border-radius: 20px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.03);
  font-size: 11px;
  color: var(--text);
}
.plan-tag.new {
  border-color: rgba(70, 227, 255, 0.35);
  color: var(--cyan-soft);
  background: rgba(70, 227, 255, 0.08);
}

.import-note {
  margin: 0;
  padding: 9px 11px;
  border-radius: 8px;
  border: 1px solid var(--hair);
  background: rgba(70, 227, 255, 0.05);
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--muted);
}
.import-note.warn {
  border-color: rgba(255, 180, 87, 0.28);
  background: rgba(255, 180, 87, 0.06);
  color: var(--amber-soft);
}
.import-error {
  margin: 0;
  font-size: 12px;
  color: #ff8b8b;
}

.done {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 14px 0 4px;
  text-align: center;
}
.done h4 {
  margin: 4px 0 0;
  font: 600 15px/1.3 var(--font-display);
  letter-spacing: 0.02em;
}
.done p {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  max-width: 400px;
}
.done-hint {
  color: var(--faint);
  font-size: 11px !important;
}
</style>
