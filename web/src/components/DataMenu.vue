<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { endpoints } from '../api.js'

const props = defineProps({
  // The import count from the facets call: zero hides the "记录" entry, so the
  // menu never offers a page that would be empty.
  batches: { type: Number, default: 0 },
  imported: { type: Number, default: 0 },
})
const emit = defineEmits(['import', 'batches'])

const open = ref(false)
const rootEl = ref(null)

function toggle() { open.value = !open.value }
function close() { open.value = false }

// Share without publishing the private notes: a file with no notes is still a
// complete list of repositories, tags and categories.
const includeNotes = ref(true)

// The notes rule lives in api.js, not here: one place decides what travels.
const href = computed(() => endpoints.exportURL(includeNotes.value))

const summary = computed(() => {
  if (!props.imported) return ''
  return `${props.imported} 个来自导入`
})

function onDocPointer(e) {
  if (!open.value || !rootEl.value) return
  if (rootEl.value.contains(e.target)) return
  close()
}

function onKey(e) {
  if (e.key === 'Escape' && open.value) close()
}

onMounted(() => {
  document.addEventListener('mousedown', onDocPointer)
  document.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  document.removeEventListener('mousedown', onDocPointer)
  document.removeEventListener('keydown', onKey)
})

function startImport() {
  close()
  emit('import')
}

function showBatches() {
  close()
  emit('batches')
}
</script>

<template>
  <div ref="rootEl" class="data-menu">
    <button class="btn btn-sm btn-cyan" :class="{ active: open }" aria-haspopup="menu"
      :aria-expanded="open" title="导出星集、导入别人的分享，或查看导入记录" @click="toggle">
      <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
        <polyline points="7 10 12 15 17 10" />
        <line x1="12" y1="15" x2="12" y2="3" />
      </svg>
      导入 / 导出
      <span v-if="batches" class="dm-dot" aria-hidden="true"></span>
    </button>

    <div v-if="open" class="dm-panel" role="menu">
      <div class="dm-head">
        <span class="label">share your star map</span>
        <span v-if="summary" class="dm-sum mono">{{ summary }}</span>
      </div>

      <a class="dm-item" role="menuitem" :href="href" download
        @click="close">
        <span class="dm-ico">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
            <polyline points="7 10 12 15 17 10" />
            <line x1="12" y1="15" x2="12" y2="3" />
          </svg>
        </span>
        <span class="dm-text">
          <b>导出为文件</b>
          <i>{{ includeNotes ? '.starfolio.json，含标签、备注与分类' : '.starfolio.json，含标签与分类，不含备注' }}</i>
        </span>
      </a>

      <!-- A checkbox rather than a second menu entry: one file, one choice. -->
      <label class="dm-check">
        <input v-model="includeNotes" type="checkbox" />
        <span>包含我的备注</span>
        <i v-if="!includeNotes">分享文件不含个人备注</i>
      </label>

      <div class="dm-sep"></div>

      <button class="dm-item" role="menuitem" @click="startImport">
        <span class="dm-ico">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
            <polyline points="7 8 12 3 17 8" />
            <line x1="12" y1="3" x2="12" y2="15" />
          </svg>
        </span>
        <span class="dm-text">
          <b>导入别人的分享</b>
          <i>先预览差异，不会覆盖你已有的记录</i>
        </span>
      </button>

      <button class="dm-item" role="menuitem" @click="showBatches">
        <span class="dm-ico">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M3 7h18M3 12h18M3 17h18" />
          </svg>
        </span>
        <span class="dm-text">
          <b>我的导入记录</b>
          <i>{{ batches ? `${batches} 次导入，可整批撤销` : '还没有导入过' }}</i>
        </span>
        <span v-if="batches" class="dm-badge mono">{{ batches }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.data-menu {
  position: relative;
  display: inline-flex;
}
.data-menu .btn.active {
  color: var(--cyan);
  border-color: rgba(70, 227, 255, 0.45);
  background: rgba(70, 227, 255, 0.1);
}
/* A quiet marker that the menu holds import history, not just export. */
.dm-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--amber);
  box-shadow: 0 0 7px var(--amber);
  margin-left: 2px;
}

.dm-panel {
  position: absolute;
  top: calc(100% + 8px);
  right: 0;
  z-index: 40;
  width: 288px;
  padding: 12px;
  border-radius: 12px;
  border: 1px solid rgba(70, 227, 255, 0.28);
  background: linear-gradient(175deg, #0b1425, #060a14);
  box-shadow:
    0 24px 60px -18px rgba(0, 0, 0, 0.9),
    0 0 0 1px rgba(255, 255, 255, 0.02) inset;
  animation: dm-in 0.22s var(--ease) both;
}
@keyframes dm-in {
  from {
    opacity: 0;
    transform: translateY(-6px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
.dm-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 2px 6px 10px;
}
.dm-sum {
  font-size: 10px;
  color: var(--faint);
  white-space: nowrap;
}

.dm-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 9px 9px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--muted);
  text-align: left;
  text-decoration: none;
  transition:
    color var(--dur-fast),
    background var(--dur-fast),
    border-color var(--dur-fast);
}
.dm-item:hover {
  color: var(--cyan-soft);
  background: rgba(70, 227, 255, 0.07);
  border-color: var(--hair);
}
.dm-ico {
  display: inline-flex;
  color: var(--cyan);
  opacity: 0.8;
  flex-shrink: 0;
}
.dm-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.dm-text b {
  font-size: 12.5px;
  font-weight: 600;
  color: inherit;
}
.dm-text i {
  font-style: normal;
  font-size: 10.5px;
  line-height: 1.4;
  color: var(--faint);
}
.dm-badge {
  margin-left: auto;
  font-size: 10px;
  color: var(--amber);
  border: 1px solid rgba(255, 180, 87, 0.3);
  background: rgba(255, 180, 87, 0.08);
  border-radius: 20px;
  padding: 2px 7px;
  flex-shrink: 0;
}

/* Indented to sit under its export entry: the toggle belongs to that file. */
.dm-check {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 4px 9px 6px 40px;
  font-size: 11.5px;
  color: var(--muted);
  cursor: pointer;
}
.dm-check input {
  accent-color: var(--cyan);
  cursor: pointer;
}
.dm-check i {
  font-style: normal;
  font-size: 10px;
  color: var(--amber-soft);
}
.dm-sep {
  height: 1px;
  margin: 8px 4px;
  background: var(--hair);
}
</style>
