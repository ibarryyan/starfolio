<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { langColor, categoryMeta } from '../utils.js'

const language = defineModel('language', { type: String, default: '' })
const tagId = defineModel('tagId', { type: String, default: '' })
const starred = defineModel('starred', { type: String, default: '' })
const category = defineModel('category', { type: String, default: '' })
const source = defineModel('source', { type: String, default: '' })

const props = defineProps({
  languages: { type: Array, default: () => [] },
  tags: { type: Array, default: () => [] },
  categories: { type: Array, default: () => [] },
  total: { type: Number, default: 0 },
  classified: { type: Number, default: 0 },
  remaining: { type: Number, default: 0 },
  aiEnabled: { type: Boolean, default: false },
  classifying: { type: Boolean, default: false },
  unstarred: { type: Number, default: 0 },
  imported: { type: Number, default: 0 },
  importBatches: { type: Number, default: 0 },
})
const emit = defineEmits(['manage-tags', 'classify', 'purge-unstarred'])

const statusOptions = [
  { value: '', label: '全部仓库' },
  { value: '1', label: '仍在使用' },
  { value: '0', label: '已取消 Star' },
]

// Provenance, not state: a repo can be starred and still have arrived through
// someone's share file. The block only renders once an import exists, so a
// user who never imported never sees a filter with nothing behind it.
const sourceOptions = computed(() => {
  const opts = [
    { value: '', label: '全部来源' },
    { value: 'github', label: '我在 GitHub Star 的' },
  ]
  if (props.imported) {
    opts.push({ value: 'import', label: '导入的', count: props.imported })
  }
  return opts
})

// Only categories that actually contain repositories are worth showing.
const visibleCategories = computed(() => props.categories.filter((c) => c.count > 0))
// Bars are scaled against the whole library, not the largest bucket: with one
// dominant category every other bar collapsed into a sliver and read as noise.
const catMax = computed(() => Math.max(1, props.total))
const tagMax = computed(() => Math.max(1, ...props.tags.map((t) => t.count)))

// The four blocks stacked to ~1050px on phones and ~745px on tablets, which
// pushed the first repo card below the fold. They become an accordion at both
// sizes; status stays open because it is the cheapest way to narrow the list.
const isMobile = ref(false)
const openSections = ref({ status: true, ai: true, source: true, languages: false, tags: false })

// On phones even one expanded list eats the whole first screen, so only status
// stays open there; on tablets status + categories fit above the fold.
function syncPhone() {
  const phone = window.matchMedia('(max-width: 620px)').matches
  openSections.value.ai = !phone
}

// Folding on a wide screen is a manual, remembered action. All four blocks fold
// there — the two long lists are the usual targets, but collapsing a block you
// are not using should never be a dead end.
const FOLDABLE = ['status', 'ai', 'source', 'languages', 'tags']
const FOLD_KEY = 'starfolio.sidebar.folded'
const SECTION_NAMES = FOLDABLE

function loadFolded() {
  try {
    const parsed = JSON.parse(localStorage.getItem(FOLD_KEY) || '{}')
    const out = {}
    // Only booleans for known sections: a stale or hand-edited value must not
    // be able to render a section in an undefined state.
    for (const name of SECTION_NAMES) {
      if (typeof parsed?.[name] === 'boolean') out[name] = parsed[name]
    }
    return out
  } catch {
    return {}
  }
}

function saveFolded() {
  try {
    localStorage.setItem(FOLD_KEY, JSON.stringify(folded.value))
  } catch {
    // Storage can be blocked (private mode): folding still works this session.
  }
}

// Explicit folds beat the per-breakpoint defaults, so a section the user closed
// by hand stays closed when the window is resized.
const folded = ref(loadFolded())

function canFold(name) {
  return isMobile.value || FOLDABLE.includes(name)
}

function sectionOpen(name) {
  if (typeof folded.value[name] === 'boolean') return !folded.value[name]
  return !isMobile.value || openSections.value[name]
}

function toggle(name) {
  if (!canFold(name)) return
  folded.value = { ...folded.value, [name]: sectionOpen(name) }
  saveFolded()
}

function onTitleKey(e, name) {
  // The 02 header wraps a real button; its Enter/Space must not fold the section.
  if (e.target !== e.currentTarget) return
  if (e.key !== 'Enter' && e.key !== ' ') return
  e.preventDefault()
  toggle(name)
}

// A folded section still filters the list, so the header has to say so —
// otherwise the results look arbitrarily narrowed with nothing on screen
// explaining why. Empty string = no filter, which must not render a hint.
const activeHint = computed(() => ({
  ai: props.categories.find((c) => c.slug === category.value)?.name || '',
  languages: language.value,
  tags: props.tags.find((t) => String(t.id) === tagId.value)?.name || '',
  // "全部仓库" is the unfiltered state; echoing it would just be noise.
  status: starred.value ? (statusOptions.find((o) => o.value === starred.value)?.label || '') : '',
  source: source.value ? (sourceOptions.find((o) => o.value === source.value)?.label || '') : '',
}))

let mq
let mqPhone
function syncMobile() {
  isMobile.value = mq.matches
  syncPhone()
}

onMounted(() => {
  mq = window.matchMedia('(max-width: 960px)')
  mqPhone = window.matchMedia('(max-width: 620px)')
  syncMobile()
  mq.addEventListener('change', syncMobile)
  mqPhone.addEventListener('change', syncPhone)
})
onUnmounted(() => {
  mq?.removeEventListener('change', syncMobile)
  mqPhone?.removeEventListener('change', syncPhone)
})
</script>

<template>
  <aside class="sidebar" :class="{ accordion: isMobile }">
    <section class="side-block panel" :class="{ collapsed: !sectionOpen('status'), foldable: canFold('status') }">
      <div class="side-title" :class="{ tappable: canFold('status') }"
        :role="canFold('status') ? 'button' : null" :tabindex="canFold('status') ? 0 : null"
        :aria-expanded="canFold('status') ? sectionOpen('status') : null"
        @click="toggle('status')" @keydown="onTitleKey($event, 'status')">
        <span class="label">01 · status</span>
        <span v-if="!sectionOpen('status') && activeHint.status" class="fold-hint"
          :title="activeHint.status">{{ activeHint.status }}</span>
        <span class="mono" style="font-size: 10.5px; color: var(--amber-soft)">{{ total }}</span>
        <svg v-if="canFold('status')" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </div>
      <div class="filter-list">
        <button v-for="opt in statusOptions" :key="opt.value" class="filter-item"
          :class="{ active: starred === opt.value }" @click="starred = opt.value">
          <span class="dot"
            :style="{ background: opt.value === '0' ? 'var(--amber)' : 'var(--cyan)', color: opt.value === '0' ? 'var(--amber)' : 'var(--cyan)' }"></span>
          {{ opt.label }}
          <span v-if="opt.value === '0' && unstarred" class="count">{{ unstarred }}</span>
        </button>
      </div>
      <!-- The purge action lives next to the filter it belongs to: it is the
           only place where "un-starred" is a visible concept. Hidden while the
           bucket is empty so the sidebar never shows a dead control. -->
      <button v-if="unstarred" class="purge-btn" @click="emit('purge-unstarred')">
        <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14" />
        </svg>
        清理这 {{ unstarred }} 个
      </button>
    </section>

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('ai'), foldable: canFold('ai') }">
      <div class="side-title" :class="{ tappable: canFold('ai') }" :role="canFold('ai') ? 'button' : null"
        :tabindex="canFold('ai') ? 0 : null" :aria-expanded="canFold('ai') ? sectionOpen('ai') : null"
        @click="toggle('ai')" @keydown="onTitleKey($event, 'ai')">
        <span class="label">02 · ai 分类</span>
        <!-- The active category stays visible while folded, so the header
             explains the narrowing instead of hiding it. -->
        <span v-if="!sectionOpen('ai') && activeHint.ai" class="fold-hint" :title="activeHint.ai">{{ activeHint.ai }}</span>
        <!-- Folded, the classify button has nothing to act on and no progress to
             show; keeping it would squeeze the active-category hint into an
             ellipsis. It returns with the list. -->
        <button v-if="sectionOpen('ai')" class="mini-btn" :disabled="classifying || !aiEnabled"
          title="让 AI 按固定类别整理仓库" @click.stop="emit('classify')">
          <span v-if="classifying" class="spinner" style="width: 10px; height: 10px; border-width: 1.5px"></span>
          <span v-else>一键分类</span>
        </button>
        <svg v-if="canFold('ai')" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </div>
      <div class="category-hint">
        固定 {{ categories.length }} 类 · 已分类 {{ classified }}<span v-if="remaining"> · 待分类 {{ remaining }}</span>
      </div>
      <div class="filter-list">
        <button class="filter-item" :class="{ active: category === '' }" @click="category = ''">全部分类</button>
        <button v-for="c in visibleCategories" :key="c.slug" class="filter-item"
          :class="{ active: category === c.slug }"
          @click="category = category === c.slug ? '' : c.slug">
          <span class="dot"
            :style="{ background: categoryMeta(c.slug)?.color || 'var(--cyan)', color: categoryMeta(c.slug)?.color || 'var(--cyan)' }"></span>
          {{ c.name }}<span class="count">{{ c.count }}</span>
          <span class="bar" :style="{ transform: `scaleX(${Math.max(0.06, c.count / catMax)})` }"></span>
        </button>
        <div v-if="!visibleCategories.length" class="category-hint empty">
          {{ aiEnabled ? '还没有分类，点击「一键分类」试试' : '配置 DEEPSEEK_API_KEY 后启用' }}
        </div>
      </div>
    </section>

    <section v-if="imported" class="side-block panel"
      :class="{ collapsed: !sectionOpen('source'), foldable: canFold('source') }">
      <div class="side-title" :class="{ tappable: canFold('source') }"
        :role="canFold('source') ? 'button' : null" :tabindex="canFold('source') ? 0 : null"
        :aria-expanded="canFold('source') ? sectionOpen('source') : null"
        @click="toggle('source')" @keydown="onTitleKey($event, 'source')">
        <span class="label">03 · 来源</span>
        <span v-if="!sectionOpen('source') && activeHint.source" class="fold-hint"
          :title="activeHint.source">{{ activeHint.source }}</span>
        <span class="mono" style="font-size: 10.5px; color: var(--faint)">{{ importBatches }}</span>
        <svg v-if="canFold('source')" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </div>
      <div class="filter-list">
        <button v-for="opt in sourceOptions" :key="opt.value" class="filter-item"
          :class="{ active: source === opt.value }" @click="source = source === opt.value ? '' : opt.value">
          <span class="dot"
            :style="{ background: opt.value === 'import' ? 'var(--amber)' : 'var(--cyan)', color: opt.value === 'import' ? 'var(--amber)' : 'var(--cyan)' }"></span>
          {{ opt.label }}
          <span v-if="opt.count" class="count">{{ opt.count }}</span>
        </button>
      </div>
    </section>

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('languages'), foldable: canFold('languages') }">
      <div class="side-title" :class="{ tappable: canFold('languages') }"
        :role="canFold('languages') ? 'button' : null" :tabindex="canFold('languages') ? 0 : null"
        :aria-expanded="canFold('languages') ? sectionOpen('languages') : null"
        @click="toggle('languages')" @keydown="onTitleKey($event, 'languages')">
        <span class="label">04 · languages</span>
        <span v-if="!sectionOpen('languages') && activeHint.languages" class="fold-hint"
          :title="activeHint.languages">{{ activeHint.languages }}</span>
        <span class="mono" style="font-size: 10.5px; color: var(--faint)">{{ languages.length }}</span>
        <svg v-if="canFold('languages')" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </div>
      <div class="filter-list">
        <button class="filter-item" :class="{ active: language === '' }" @click="language = ''">全部语言</button>
        <button v-for="lang in languages" :key="lang" class="filter-item"
          :class="{ active: language === lang }" @click="language = language === lang ? '' : lang">
          <span class="dot" :style="{ background: langColor(lang), color: langColor(lang) }"></span>{{ lang }}
        </button>
        <div v-if="!languages.length" class="muted" style="font-size: 11.5px; padding: 6px 8px">同步后显示</div>
      </div>
    </section>

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('tags'), foldable: canFold('tags') }">
      <div class="side-title" :class="{ tappable: canFold('tags') }"
        :role="canFold('tags') ? 'button' : null" :tabindex="canFold('tags') ? 0 : null"
        :aria-expanded="canFold('tags') ? sectionOpen('tags') : null"
        @click="toggle('tags')" @keydown="onTitleKey($event, 'tags')">
        <span class="label">05 · tags</span>
        <span v-if="!sectionOpen('tags') && activeHint.tags" class="fold-hint" :title="activeHint.tags">{{ activeHint.tags }}</span>
        <button class="icon-btn" style="width: 24px; height: 24px" title="管理标签" @click.stop="emit('manage-tags')">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="12" y1="5" x2="12" y2="19" /><line x1="5" y1="12" x2="19" y2="12" />
          </svg>
        </button>
        <svg v-if="canFold('tags')" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </div>
      <div class="filter-list">
        <button class="filter-item" :class="{ active: tagId === '' }" @click="tagId = ''">全部标签</button>
        <button v-for="tag in tags" :key="tag.id" class="filter-item"
          :class="{ active: tagId === String(tag.id) }"
          @click="tagId = tagId === String(tag.id) ? '' : String(tag.id)">
          <span class="dot" :style="{ background: tag.color || 'var(--cyan)', color: tag.color || 'var(--cyan)' }"></span>
          {{ tag.name }}<span class="count">{{ tag.count }}</span>
          <span class="bar" :style="{ transform: `scaleX(${Math.max(0.06, tag.count / tagMax)})` }"></span>
        </button>
        <div v-if="!tags.length" class="muted" style="font-size: 11.5px; padding: 6px 8px">还没有标签</div>
      </div>
    </section>
  </aside>
</template>
