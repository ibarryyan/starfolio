<script setup>
import { computed, ref, watch } from 'vue'
import { CATEGORY_META } from '../utils.js'

const props = defineProps({
  open: { type: Boolean, default: false },
  repo: { type: Object, default: null },
  busy: { type: Boolean, default: false },
})
const emit = defineEmits(['save', 'clear', 'close'])

const selected = ref('')

watch(() => props.open, (open) => {
  if (open) selected.value = props.repo?.category || ''
})

// The full closed set, ordered like the backend ai.Categories list. "clear"
// is a pseudo-entry rendered as its own row at the bottom.
const options = computed(() => Object.entries(CATEGORY_META).map(([slug, meta]) => ({
  slug, name: meta.name, color: meta.color,
})))

const current = computed(() => CATEGORY_META[selected.value] || null)
const dirty = computed(() => selected.value !== (props.repo?.category || ''))

function submit() {
  if (!props.repo || props.busy || !dirty.value) return
  if (selected.value === '') emit('clear')
  else emit('save', selected.value)
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog" style="width: min(440px, 100%)" role="dialog" aria-modal="true">
        <div class="dialog-head">
          <h3>设置分类 · {{ repo?.full_name }}</h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>

        <div class="dialog-body">
          <div>
            <div class="label" style="margin-bottom: 10px">category</div>
            <div v-if="current" class="cat-current" :style="{
              color: current.color,
              borderColor: current.color + '59',
              background: current.color + '16',
            }">{{ current.name }}</div>
            <div v-else class="cat-current none">当前：未分类</div>
          </div>

          <div>
            <div class="label" style="margin-bottom: 10px">选择一个分类</div>
            <div class="cat-grid">
              <button v-for="opt in options" :key="opt.slug" class="cat-item"
                :class="{ active: selected === opt.slug, current: opt.slug === repo?.category }"
                :style="selected === opt.slug ? {
                  color: opt.color,
                  borderColor: opt.color + '80',
                  background: opt.color + '1f',
                } : null" :disabled="busy" @click="selected = opt.slug">
                <span class="dot" :style="{ background: opt.color, color: opt.color }"></span>
                {{ opt.name }}
              </button>
            </div>
          </div>

          <button class="cat-clear" :class="{ active: selected === '' }" :disabled="busy" @click="selected = ''">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <circle cx="12" cy="12" r="9" /><line x1="9" y1="9" x2="15" y2="15" /><line x1="15" y1="9" x2="9" y2="15" />
            </svg>
            清除分类（回到「待分类」，可再次 AI 归类）
          </button>
        </div>

        <div class="dialog-foot">
          <button class="btn" @click="emit('close')">取消</button>
          <button class="btn btn-primary" :disabled="busy || !dirty" @click="submit">
            {{ busy ? '保存中…' : '保存' }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.cat-current {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 5px;
  border: 1px solid;
  font: 500 11px/1.5 var(--mono);
  letter-spacing: 0.06em;
}
.cat-current.none {
  color: var(--faint);
  border-color: var(--border);
}
.cat-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 8px;
}
.cat-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 11px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.02);
  font-size: 12.5px;
  color: var(--text);
  text-align: left;
  transition:
    border-color var(--dur-fast),
    background var(--dur-fast),
    color var(--dur-fast);
}
.cat-item:hover:not(:disabled) {
  border-color: rgba(70, 227, 255, 0.3);
}
.cat-item.current:not(.active) {
  border-color: rgba(255, 180, 87, 0.4);
}
.cat-item.current:not(.active)::after {
  content: "当前";
  margin-left: auto;
  font: 400 9px/1 var(--mono);
  letter-spacing: 0.12em;
  color: var(--amber-soft);
  opacity: 0.85;
}
.cat-clear {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 9px 12px;
  border-radius: 8px;
  border: 1px dashed var(--border);
  background: transparent;
  font-size: 12px;
  color: var(--muted);
  transition:
    border-color var(--dur-fast),
    color var(--dur-fast);
}
.cat-clear:hover:not(:disabled) {
  border-color: rgba(255, 122, 144, 0.4);
  color: var(--red);
}
.cat-clear.active {
  border-color: rgba(255, 122, 144, 0.55);
  border-style: solid;
  color: var(--red);
}
</style>
