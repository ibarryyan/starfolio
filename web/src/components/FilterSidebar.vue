<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { langColor, categoryMeta } from '../utils.js'

const language = defineModel('language', { type: String, default: '' })
const tagId = defineModel('tagId', { type: String, default: '' })
const starred = defineModel('starred', { type: String, default: '' })
const category = defineModel('category', { type: String, default: '' })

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
})
const emit = defineEmits(['manage-tags', 'classify', 'purge-unstarred'])

const statusOptions = [
  { value: '', label: '全部仓库' },
  { value: '1', label: '仍在使用' },
  { value: '0', label: '已取消 Star' },
]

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
const openSections = ref({ status: true, ai: true, languages: false, tags: false })

// On phones even one expanded list eats the whole first screen, so only status
// stays open there; on tablets status + categories fit above the fold.
let phone = false
function syncPhone() {
  phone = window.matchMedia('(max-width: 620px)').matches
  if (phone) openSections.value.ai = false
  else openSections.value.ai = true
}

function toggle(name) {
  if (!isMobile.value) return
  openSections.value[name] = !openSections.value[name]
}

function sectionOpen(name) {
  return !isMobile.value || openSections.value[name]
}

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
    <section class="side-block panel" :class="{ collapsed: !sectionOpen('status') }">
      <button class="side-title" :class="{ tappable: isMobile }" @click="toggle('status')">
        <span class="label">01 · status</span>
        <span class="mono" style="font-size: 10.5px; color: var(--amber-soft)">{{ total }}</span>
        <svg v-if="isMobile" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </button>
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

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('ai') }">
      <div class="side-title" :class="{ tappable: isMobile }" @click="toggle('ai')">
        <span class="label">02 · ai 分类</span>
        <button class="mini-btn" :disabled="classifying || !aiEnabled" title="让 AI 按固定类别整理仓库"
          @click.stop="emit('classify')">
          <span v-if="classifying" class="spinner" style="width: 10px; height: 10px; border-width: 1.5px"></span>
          <span v-else>一键分类</span>
        </button>
        <svg v-if="isMobile" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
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

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('languages') }">
      <button class="side-title" :class="{ tappable: isMobile }" @click="toggle('languages')">
        <span class="label">03 · languages</span>
        <span class="mono" style="font-size: 10.5px; color: var(--faint)">{{ languages.length }}</span>
        <svg v-if="isMobile" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" stroke-width="2.5"><polyline points="6 9 12 15 18 9" /></svg>
      </button>
      <div class="filter-list">
        <button class="filter-item" :class="{ active: language === '' }" @click="language = ''">全部语言</button>
        <button v-for="lang in languages" :key="lang" class="filter-item"
          :class="{ active: language === lang }" @click="language = language === lang ? '' : lang">
          <span class="dot" :style="{ background: langColor(lang), color: langColor(lang) }"></span>{{ lang }}
        </button>
        <div v-if="!languages.length" class="muted" style="font-size: 11.5px; padding: 6px 8px">同步后显示</div>
      </div>
    </section>

    <section class="side-block panel" :class="{ collapsed: !sectionOpen('tags') }">
      <div class="side-title" :class="{ tappable: isMobile }" @click="toggle('tags')">
        <span class="label">04 · tags</span>
        <button class="icon-btn" style="width: 24px; height: 24px" title="管理标签" @click.stop="emit('manage-tags')">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="12" y1="5" x2="12" y2="19" /><line x1="5" y1="12" x2="19" y2="12" />
          </svg>
        </button>
        <svg v-if="isMobile" class="chev" width="12" height="12" viewBox="0 0 24 24" fill="none"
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
