<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { endpoints } from '../api.js'
import { formatNum, langColor } from '../utils.js'
import TrendingSummaryCard from './TrendingSummaryCard.vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  aiEnabled: { type: Boolean, default: true },
})
const emit = defineEmits(['close', 'starred'])

// Data for each tab is fetched once and kept, so flipping back and forth is
// instant. The server also caches upstream for ten minutes.
const PERIODS = [
  { key: 'daily', label: '今日', en: 'today' },
  { key: 'weekly', label: '本周', en: 'this week' },
  { key: 'monthly', label: '本月', en: 'this month' },
]

const period = ref('daily')
const boards = ref({}) // period -> { items, can_star, scope_hint, fetched_at }
const loading = ref({})
const loadError = ref('') // a fetch failure: nothing to show, so it replaces the list
const actionError = ref('') // a star failure: the list stays, the reason sits below it
const busyName = ref('')
// Optimistic star state: full_name -> boolean the user just toggled.
const pending = ref({})

const current = computed(() => boards.value[period.value] || null)
const items = computed(() => current.value?.items || [])
const canStar = computed(() => current.value?.can_star !== false)

// The hover card shows the same period label the row does.
const hoverRepo = computed(() => {
  if (!hover.value.repo) return null
  const unit = period.value === 'daily' ? 'today'
    : period.value === 'weekly' ? 'week' : 'month'
  return { ...hover.value.repo, periodUnit: unit }
})

async function load(force = false) {
  const p = period.value
  if (loading.value[p]) return
  if (!force && boards.value[p]) return
  loading.value = { ...loading.value, [p]: true }
  loadError.value = ''
  try {
    const res = await endpoints.trending(p)
    boards.value = { ...boards.value, [p]: res }
  } catch (e) {
    loadError.value = e.message
  } finally {
    const next = { ...loading.value }
    delete next[p]
    loading.value = next
  }
}

watch(() => props.open, (open) => {
  if (open) {
    loadError.value = ''
    actionError.value = ''
    load()
  } else {
    // Closing must not leave a floating card behind.
    hideHoverNow()
  }
})
watch(period, () => load())

function gainedLabel(repo) {
  const unit = period.value === 'daily' ? 'today'
    : period.value === 'weekly' ? 'week' : 'month'
  return `+${formatNum(repo.gained)} ${unit}`
}

function starredNow(repo) {
  const optimistic = pending.value[repo.full_name]
  if (optimistic !== undefined) return optimistic
  return repo.in_library
}

async function toggleStar(repo) {
  const target = !starredNow(repo)
  busyName.value = repo.full_name
  actionError.value = ''
  try {
    await endpoints.toggleStar(repo.full_name, target)
    pending.value = { ...pending.value, [repo.full_name]: target }
    emit('starred', { repo, starred: target })
  } catch (e) {
    actionError.value = e.message
  } finally {
    busyName.value = ''
  }
}

function openRepo(repo) {
  window.open(repo.html_url || `https://github.com/${repo.full_name}`, '_blank', 'noopener')
}

// ── hover preview ─────────────────────────────────────────────────────
// Mirroring the library grid: a short dwell before the card appears, and a
// grace period after leaving so the pointer can travel onto the card itself.
const hover = ref({ open: false, repo: null, rect: null })
let hoverTimer = 0
let hideTimer = 0
const dialogEl = ref(null)
const dialogRect = ref(null)
// Below this width the dialog fills the screen and there is no side margin
// left for a floating card, so the summary expands inside the row instead.
const NARROW = 900
const isNarrow = ref(window.innerWidth < NARROW)

function onResize() {
  isNarrow.value = window.innerWidth < NARROW
  if (isNarrow.value) hideHoverNow()
}
onMounted(() => window.addEventListener('resize', onResize))
onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  hideHoverNow()
})

function onRowHover(repo, ev) {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  // The dialog rect is read on hover, after layout has settled.
  dialogRect.value = dialogEl.value?.getBoundingClientRect() || null
  if (hover.value.open && hover.value.repo?.full_name === repo.full_name) return
  // A card sitting on top of the row must not eat the next row's hover.
  const rect = ev.currentTarget.getBoundingClientRect()
  hoverTimer = setTimeout(() => {
    hover.value = { open: true, repo, rect }
  }, 320)
}

function onRowLeave() {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  hideTimer = setTimeout(() => { hover.value.open = false }, 400)
}

function keepHover() {
  clearTimeout(hideTimer)
}

function hideHoverNow() {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  hover.value.open = false
}

// The dialog body scrolls, so a card anchored to a snapshot of the row rect
// would drift away from its row. Dismissing on scroll is the cheapest honest
// answer; re-hovering brings it back on the right row.
function onBodyScroll() {
  if (hover.value.open) hideHoverNow()
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog board-dialog" ref="dialogEl" role="dialog" aria-modal="true" aria-label="GitHub Trending 排行榜">
        <div class="dialog-head">
          <h3>
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="var(--amber)"
              stroke-width="2" style="vertical-align: -3px; margin-right: 7px">
              <path d="M8 21h8M12 17v4M7 4h10v5a5 5 0 0 1-10 0z" />
              <path d="M17 5h3v2a3 3 0 0 1-3 3M7 5H4v2a3 3 0 0 0 3 3" />
            </svg>
            Trending · 星榜前十
          </h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>

        <div class="board-tabs" role="tablist">
          <button v-for="p in PERIODS" :key="p.key" class="board-tab" role="tab"
            :class="{ active: period === p.key }" :aria-selected="period === p.key"
            @click="period = p.key">
            {{ p.label }}<span class="board-tab-en">{{ p.en }}</span>
          </button>
          <span class="spacer"></span>
          <button class="icon-btn" title="刷新" aria-label="刷新" :disabled="!!loading[period]"
            @click="load(true)">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <polyline points="23 4 23 10 17 10" /><polyline points="1 20 1 14 7 14" />
              <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15" />
            </svg>
          </button>
        </div>

        <div class="dialog-body board-body" @scroll="onBodyScroll">
          <p v-if="actionError" class="board-hint err" role="alert">{{ actionError }}</p>
          <p v-if="current?.scope_hint && !actionError" class="board-hint">{{ current.scope_hint }}</p>

          <div v-if="loading[period]" class="board-state">
            <span class="spinner"></span> 正在读取 GitHub 趋势榜…
          </div>
          <div v-else-if="loadError" class="board-state err">{{ loadError }}</div>
          <div v-else-if="!items.length" class="board-state">这一期榜单暂时为空</div>

          <ol v-else class="board-list">
            <li v-for="repo in items" :key="repo.full_name" class="board-row"
              @mouseenter="onRowHover(repo, $event)" @mouseleave="onRowLeave">
              <span class="board-rank" :class="{ top: repo.rank <= 3 }">{{ repo.rank }}</span>

              <div class="board-main">
                <button class="board-name" @click="openRepo(repo)" :title="`在 GitHub 打开 ${repo.full_name}`">
                  <span class="board-owner">{{ repo.owner }}/</span><span>{{ repo.name }}</span>
                </button>
                <p v-if="repo.description" class="board-desc">{{ repo.description }}</p>
                <div class="board-meta">
                  <span v-if="repo.language" class="board-lang">
                    <i :style="{ background: repo.language_color || langColor(repo.language) }"></i>
                    {{ repo.language }}
                  </span>
                  <span class="board-num" title="总 Star 数">
                    <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                      <polygon points="12 2 15 9 22 9.5 17 14.5 18.5 22 12 18 5.5 22 7 14.5 2 9.5 9 9" />
                    </svg>
                    {{ formatNum(repo.stars) }}
                  </span>
                  <span class="board-gain">{{ gainedLabel(repo) }}</span>
                </div>
                <TrendingSummaryCard v-if="isNarrow && hover.open && hover.repo?.full_name === repo.full_name"
                  :repo="hoverRepo" :rect="hover.rect" inline :ai-enabled="props.aiEnabled"
                  @enter="keepHover" @leave="onRowLeave" />
              </div>

              <div class="board-actions">
                <button class="btn btn-sm star-btn" :class="{ on: starredNow(repo) }"
                  :disabled="busyName === repo.full_name || !canStar"
                  :title="canStar ? (starredNow(repo) ? '取消 Star' : 'Star 这个仓库') : '当前授权缺少 public_repo 范围'"
                  @click="toggleStar(repo)">
                  <span v-if="busyName === repo.full_name" class="spinner"
                    style="width: 11px; height: 11px; border-width: 1.5px"></span>
                  <svg v-else width="12" height="12" viewBox="0 0 24 24" :fill="starredNow(repo) ? 'currentColor' : 'none'"
                    stroke="currentColor" stroke-width="2">
                    <polygon points="12 2 15 9 22 9.5 17 14.5 18.5 22 12 18 5.5 22 7 14.5 2 9.5 9 9" />
                  </svg>
                  {{ starredNow(repo) ? '已 Star' : 'Star' }}
                </button>
                <button class="icon-btn" title="在 GitHub 打开" aria-label="在 GitHub 打开" @click="openRepo(repo)">
                  <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />
                    <polyline points="15 3 21 3 21 9" /><line x1="10" y1="14" x2="21" y2="3" />
                  </svg>
                </button>
              </div>
            </li>
          </ol>

          <TrendingSummaryCard v-if="!isNarrow && hover.open && hover.repo" :repo="hoverRepo" :rect="hover.rect"
            :dialog-rect="dialogRect" :ai-enabled="props.aiEnabled"
            @enter="keepHover" @leave="onRowLeave" />
        </div>

        <div class="dialog-foot">
          <span class="board-foot-note">数据来自 GitHub Trending，每次进入缓存 10 分钟</span>
          <button class="btn" @click="emit('close')">关闭</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.board-dialog {
  width: min(680px, 100%);
}
.board-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 12px 20px 0;
  border-bottom: 1px solid var(--hair);
}
.board-tab {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  padding: 7px 13px 9px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--muted);
  font: 600 13px/1 var(--font-display);
  letter-spacing: 0.02em;
  white-space: nowrap;
  transition:
    color var(--dur-fast),
    border-color var(--dur-fast);
}
.board-tab:hover {
  color: var(--text);
}
.board-tab.active {
  color: var(--amber);
  border-bottom-color: var(--amber);
}
.board-tab-en {
  font: 400 9px/1 var(--mono);
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--faint);
}
.board-tab.active .board-tab-en {
  color: var(--amber-soft);
  opacity: 0.8;
}
.board-tabs .spacer {
  flex: 1;
}
.board-body {
  padding: 14px 20px 18px;
  gap: 10px;
}
.board-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  min-height: 150px;
  font-size: 12.5px;
  color: var(--muted);
  text-align: center;
}
.board-state.err {
  color: var(--red);
}
.board-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.board-row {
  display: grid;
  grid-template-columns: 34px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 10px 11px;
  border-radius: 9px;
  border: 1px solid transparent;
  background: rgba(255, 255, 255, 0.018);
  transition:
    background var(--dur-fast),
    border-color var(--dur-fast),
    transform var(--dur-fast) var(--ease);
}
.board-row:hover {
  background: rgba(70, 227, 255, 0.055);
  border-color: rgba(70, 227, 255, 0.2);
  transform: translateX(2px);
}
.board-rank {
  font: 600 13px/1 var(--mono);
  color: var(--faint);
  text-align: center;
}
.board-rank.top {
  color: var(--amber);
}
.board-main {
  min-width: 0;
}
.board-name {
  padding: 0;
  border: none;
  background: none;
  text-align: left;
  font: 600 13.5px/1.4 var(--font-body);
  color: var(--text);
  cursor: pointer;
  transition: color var(--dur-fast);
}
.board-name:hover {
  color: var(--cyan-soft);
}
.board-owner {
  font-weight: 400;
  color: var(--faint);
}
.board-desc {
  margin: 3px 0 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--muted);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.board-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 11px;
  margin-top: 5px;
  font: 400 10px/1 var(--mono);
  color: var(--faint);
}
.board-lang {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.board-lang i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.board-num {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.board-gain {
  color: var(--amber);
  letter-spacing: 0.02em;
}
.board-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}
.star-btn.on {
  color: var(--amber);
  border-color: rgba(255, 180, 87, 0.42);
  background: rgba(255, 180, 87, 0.1);
}
.board-hint.err {
  border-color: rgba(255, 122, 144, 0.35);
  background: rgba(255, 122, 144, 0.06);
  color: var(--red);
}
.board-hint {
  margin: 4px 0 0;
  padding: 9px 11px;
  border-radius: 7px;
  border: 1px dashed rgba(255, 180, 87, 0.3);
  background: rgba(255, 180, 87, 0.05);
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--amber-soft);
}
.board-foot-note {
  margin-right: auto;
  font: 400 10px/1.4 var(--mono);
  letter-spacing: 0.02em;
  color: var(--faint);
  align-self: center;
  text-align: left;
}

@media (max-width: 620px) {
  .board-row {
    grid-template-columns: 26px minmax(0, 1fr);
    grid-template-areas:
      "rank main"
      ". actions";
    row-gap: 7px;
  }
  .board-rank {
    grid-area: rank;
    align-self: start;
    padding-top: 2px;
  }
  .board-main {
    grid-area: main;
  }
  .board-actions {
    grid-area: actions;
    justify-self: start;
  }
  .board-foot-note {
    display: none;
  }
  /* The English sub-label is the first thing to go: three tabs plus a refresh
     button do not fit 390px once each label also carries a second line. */
  .board-tab {
    padding: 7px 9px 9px;
    font-size: 12.5px;
  }
  .board-tab-en {
    display: none;
  }
  .board-tabs {
    padding: 10px 14px 0;
  }
}
</style>
