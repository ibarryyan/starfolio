<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import BrandMark from './BrandMark.vue'
import AutoSyncControl from './AutoSyncControl.vue'

const q = defineModel('q', { type: String, default: '' })
const sort = defineModel('sort', { type: String, default: 'starred' })

defineProps({
  user: { type: Object, required: true },
  syncing: { type: Boolean, default: false },
  autoSync: { type: Object, default: null },
  autoBusy: { type: Boolean, default: false },
  repoUrl: { type: String, default: 'https://github.com/ibarryyan/starfolio' },
})
const emit = defineEmits(['sync', 'logout', 'toggle-auto', 'auto-interval'])

// Reading progress hairline + ⌘K focus shortcut: telemetry, not decoration.
const progress = ref(0)
const searchEl = ref(null)

function onScroll() {
  const max = document.documentElement.scrollHeight - window.innerHeight
  progress.value = max > 0 ? Math.min(1, window.scrollY / max) : 0
}

function onKey(e) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    searchEl.value?.focus()
  }
}

onMounted(() => {
  onScroll()
  window.addEventListener('scroll', onScroll, { passive: true })
  window.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  window.removeEventListener('scroll', onScroll)
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <header class="app-header">
    <div class="header-inner">
      <div class="brand">
        <BrandMark :size="30" class="brand-mark" />
        <div>
          <div class="brand-word">STAR<span>FOLIO</span></div>
          <div class="brand-sub">星集 · star map</div>
        </div>
      </div>

      <div class="header-search">
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="11" cy="11" r="7.5" />
          <line x1="16.5" y1="16.5" x2="21" y2="21" />
        </svg>
        <input ref="searchEl" v-model="q" class="input" placeholder="搜索仓库名 / 描述 / 备注…"
          aria-label="搜索仓库" />
        <span class="kbd">⌘K</span>
      </div>

      <div class="header-actions">
        <span class="status-pill" :style="syncing ? { color: 'var(--amber)', borderColor: 'rgba(255,180,87,.3)', background: 'rgba(255,180,87,.07)' } : null">
          <i :style="syncing ? { background: 'var(--amber)' } : null"></i>
          {{ syncing ? 'syncing' : 'online' }}
        </span>

        <select v-model="sort" class="input" style="width: 128px" aria-label="排序方式">
          <option value="starred">最近 Star</option>
          <option value="stars">Star 数最多</option>
          <option value="recent">最近更新</option>
          <option value="name">按名称</option>
        </select>

        <AutoSyncControl :state="autoSync" :busy="autoBusy" :syncing="syncing"
          @toggle="emit('toggle-auto', $event)" @interval="emit('auto-interval', $event)"
          @sync-now="emit('sync')" />

        <button class="btn btn-primary" :disabled="syncing" @click="emit('sync')">
          <span v-if="syncing" class="spinner"
            style="border-color: rgba(24,13,2,.25); border-top-color: #180d02"></span>
          <svg v-else width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1">
            <polyline points="23 4 23 10 17 10" />
            <polyline points="1 20 1 14 7 14" />
            <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15" />
          </svg>
          {{ syncing ? '同步中' : '同步 Stars' }}
        </button>

        <img v-if="user.avatar_url" :src="user.avatar_url" class="avatar" :alt="user.login" />
        <span class="user-name">{{ user.name || user.login }}</span>

        <button class="icon-btn" title="退出登录" aria-label="退出登录" @click="emit('logout')">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
            <polyline points="16 17 21 12 16 7" />
            <line x1="21" y1="12" x2="9" y2="12" />
          </svg>
        </button>
      </div>

      <!-- Repo link, deliberately outside .header-actions: on narrow screens the
           action cluster wraps onto its own rows, and this needs to stay pinned
           to the brand row's right edge. -->
      <a class="gh-link" :href="repoUrl" target="_blank" rel="noopener noreferrer"
        title="在 GitHub 上查看 Starfolio 源码" aria-label="在 GitHub 上查看 Starfolio 源码">
        <svg width="15" height="15" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <path d="M12 .5C5.73.5.5 5.73.5 12c0 5.08 3.29 9.39 7.86 10.91.58.11.79-.25.79-.56 0-.28-.01-1.02-.02-2-3.2.7-3.88-1.54-3.88-1.54-.53-1.34-1.28-1.7-1.28-1.7-1.04-.71.08-.7.08-.7 1.15.08 1.76 1.18 1.76 1.18 1.02 1.75 2.68 1.24 3.33.95.1-.74.4-1.25.73-1.54-2.55-.29-5.24-1.28-5.24-5.69 0-1.26.45-2.29 1.18-3.1-.12-.29-.51-1.46.11-3.05 0 0 .96-.31 3.15 1.18a10.9 10.9 0 0 1 2.87-.39c.98 0 1.96.13 2.87.39 2.19-1.49 3.15-1.18 3.15-1.18.62 1.59.23 2.76.11 3.05.73.81 1.18 1.84 1.18 3.1 0 4.42-2.7 5.4-5.26 5.68.41.36.78 1.07.78 2.16 0 1.56-.02 2.82-.02 3.2 0 .31.21.68.8.56A11.5 11.5 0 0 0 23.5 12c0-6.27-5.23-11.5-11.5-11.5z" />
        </svg>
        <span>GitHub</span>
      </a>
    </div>

    <span class="scroll-progress" :style="{ '--p': progress }" aria-hidden="true"></span>
  </header>
</template>
