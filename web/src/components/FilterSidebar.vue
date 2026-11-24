<script setup>
import { computed } from 'vue'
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
})
const emit = defineEmits(['manage-tags', 'classify'])

const statusOptions = [
  { value: '', label: '全部仓库' },
  { value: '1', label: '仍在使用' },
  { value: '0', label: '已取消 Star' },
]

// Only categories that actually contain repositories are worth showing.
const visibleCategories = computed(() => props.categories.filter((c) => c.count > 0))
const catMax = computed(() => Math.max(1, ...visibleCategories.value.map((c) => c.count)))
const tagMax = computed(() => Math.max(1, ...props.tags.map((t) => t.count)))
</script>

<template>
  <aside class="sidebar">
    <section class="side-block panel">
      <div class="side-title">
        <span class="label">01 · status</span>
        <span class="mono" style="font-size: 10.5px; color: var(--amber-soft)">{{ total }}</span>
      </div>
      <div class="filter-list">
        <button v-for="opt in statusOptions" :key="opt.value" class="filter-item"
          :class="{ active: starred === opt.value }" @click="starred = opt.value">
          <span class="dot"
            :style="{ background: opt.value === '0' ? 'var(--amber)' : 'var(--cyan)', color: opt.value === '0' ? 'var(--amber)' : 'var(--cyan)' }"></span>
          {{ opt.label }}
        </button>
      </div>
    </section>

    <section class="side-block panel">
      <div class="side-title">
        <span class="label">02 · ai 分类</span>
        <button class="mini-btn" :disabled="classifying || !aiEnabled" title="让 AI 按固定类别整理仓库"
          @click="emit('classify')">
          <span v-if="classifying" class="spinner" style="width: 10px; height: 10px; border-width: 1.5px"></span>
          <span v-else>一键分类</span>
        </button>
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

    <section class="side-block panel">
      <div class="side-title">
        <span class="label">03 · languages</span>
        <span class="mono" style="font-size: 10.5px; color: var(--faint)">{{ languages.length }}</span>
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

    <section class="side-block panel">
      <div class="side-title">
        <span class="label">04 · tags</span>
        <button class="icon-btn" style="width: 24px; height: 24px" title="管理标签" @click="emit('manage-tags')">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="12" y1="5" x2="12" y2="19" /><line x1="5" y1="12" x2="19" y2="12" />
          </svg>
        </button>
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
