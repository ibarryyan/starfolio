<script setup>
import { computed } from 'vue'
import { langColor, formatNum, topics, shortDate, categoryMeta } from '../utils.js'

const props = defineProps({
  repo: { type: Object, required: true },
  index: { type: Number, default: 0 },
})
const emit = defineEmits(['tag', 'note', 'delete', 'hover', 'leave', 'category'])

const category = computed(() => categoryMeta(props.repo.category))
const seat = computed(() => String(props.index + 1).padStart(2, '0'))

function onEnter(e) {
  emit('hover', props.repo, e.currentTarget.getBoundingClientRect())
}

// Cursor spotlight: card-local coordinates feed two CSS custom properties.
function onMove(e) {
  const el = e.currentTarget
  const r = el.getBoundingClientRect()
  el.style.setProperty('--mx', `${e.clientX - r.left}px`)
  el.style.setProperty('--my', `${e.clientY - r.top}px`)
}
</script>

<style scoped>
.badge.cat.btn-cat {
  cursor: pointer;
  transition:
    border-color var(--dur-fast),
    background var(--dur-fast);
}
.badge.cat.btn-cat:hover {
  filter: brightness(1.25);
}
</style>

<template>
  <article class="repo-card" :class="{ unstarred: !repo.starred }" :style="{ '--i': Math.min(index, 14) }"
    @mouseenter="onEnter" @mouseleave="emit('leave')" @mousemove="onMove">
    <span class="ticks" aria-hidden="true"></span>

    <div class="repo-top">
      <div class="repo-title">
        <div class="repo-owner">
          <span class="repo-index">{{ seat }}</span>
          {{ repo.owner }}
        </div>
        <a class="repo-name" :href="repo.html_url || `https://github.com/${repo.full_name}`"
          target="_blank" rel="noopener">{{ repo.name }}</a>
      </div>
      <div class="card-actions">
        <button class="icon-btn" title="设置分类" aria-label="设置分类" @click="emit('category')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <rect x="3" y="3" width="7" height="7" rx="1" />
            <rect x="14" y="3" width="7" height="7" rx="1" />
            <rect x="3" y="14" width="7" height="7" rx="1" />
            <rect x="14" y="14" width="7" height="7" rx="1" />
          </svg>
        </button>
        <button class="icon-btn" title="设置标签" aria-label="设置标签" @click="emit('tag')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z" />
            <line x1="7" y1="7" x2="7.01" y2="7" />
          </svg>
        </button>
        <button class="icon-btn" title="编辑备注" aria-label="编辑备注" @click="emit('note')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M12 20h9" />
            <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4z" />
          </svg>
        </button>
        <button class="icon-btn" title="删除记录" aria-label="删除记录" @click="emit('delete')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <polyline points="3 6 5 6 21 6" />
            <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
          </svg>
        </button>
      </div>
    </div>

    <div v-if="category || !repo.starred || repo.archived || repo.is_fork" class="repo-badges">
      <button v-if="category" class="badge cat btn-cat"
        :style="{ color: category.color, borderColor: category.color + '66', background: category.color + '14' }"
        title="点击修改分类" @click="emit('category')">
        {{ category.name }}
      </button>
      <span v-if="!repo.starred" class="badge warn">已取消 Star</span>
      <span v-if="repo.archived" class="badge">Archived</span>
      <span v-if="repo.is_fork" class="badge">Fork</span>
    </div>

    <p class="repo-desc">{{ repo.description || '这个仓库还没有描述。' }}</p>
    <div v-if="repo.note" class="repo-note">{{ repo.note }}</div>

    <div v-if="topics(repo.topics).length" class="chips">
      <span v-for="t in topics(repo.topics).slice(0, 4)" :key="t" class="chip">{{ t }}</span>
    </div>

    <div v-if="repo.tags && repo.tags.length" class="chips">
      <span v-for="tag in repo.tags" :key="tag.id" class="tag-chip"
        :style="{ color: tag.color || 'var(--cyan-soft)' }">{{ tag.name }}</span>
    </div>

    <div class="repo-meta">
      <span v-if="repo.language">
        <span class="dot" :style="{ background: langColor(repo.language), color: langColor(repo.language) }"></span>
        {{ repo.language }}
      </span>
      <span>
        <svg width="11" height="11" viewBox="0 0 24 24" fill="currentColor">
          <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
        </svg>
        {{ formatNum(repo.stargazers) }}
      </span>
      <span>
        <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="18" cy="6" r="3" /><circle cx="6" cy="18" r="3" /><circle cx="6" cy="6" r="3" />
          <path d="M18 9a9 9 0 0 1-9 9" />
        </svg>
        {{ formatNum(repo.forks) }}
      </span>
      <span v-if="shortDate(repo.pushed_at)">upd {{ shortDate(repo.pushed_at) }}</span>
    </div>
  </article>
</template>
