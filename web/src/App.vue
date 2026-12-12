<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { endpoints } from './api.js'
import { CATEGORY_META } from './utils.js'
import StarField from './components/StarField.vue'
import StarMap3D from './components/StarMap3D.vue'
import LoginView from './components/LoginView.vue'
import AppHeader from './components/AppHeader.vue'
import FilterSidebar from './components/FilterSidebar.vue'
import RepoCard from './components/RepoCard.vue'
import RepoSummaryCard from './components/RepoSummaryCard.vue'
import TickerNum from './components/TickerNum.vue'
import TagDialog from './components/TagDialog.vue'
import NoteDialog from './components/NoteDialog.vue'
import CategoryDialog from './components/CategoryDialog.vue'
import ConfirmDialog from './components/ConfirmDialog.vue'
import TrendingBoard from './components/TrendingBoard.vue'
import YearReportDialog from './components/YearReportDialog.vue'
import DataMenu from './components/DataMenu.vue'
import ImportDialog from './components/ImportDialog.vue'
import ImportBatchPanel from './components/ImportBatchPanel.vue'

// ── session ──────────────────────────────────────────────────────────
const booted = ref(false)
const user = ref(null)
const oauthConfigured = ref(false)
const aiConfigured = ref(false)
const authError = ref('')
// Platform-wide head count, shown as social proof on the login screen and in
// the readout. -1 means "could not read it"; the UI prints "—" rather than 0.
const userCount = ref(-1)

// ── filters & data ───────────────────────────────────────────────────
const q = ref('')
const language = ref('')
const tagId = ref('')
const starred = ref('')
const category = ref('')
// Provenance filter: '' / 'github' / 'import'. Imported rows are a view of the
// same library, not a separate list, so this narrows the normal query.
const source = ref('')
const batchKey = ref('')
const sort = ref('starred')
const page = ref(1)
const pageSize = 20

const repos = ref([])
const total = ref(0)
const tags = ref([])
const languages = ref([])
const categories = ref([])
const classifiedCount = ref(0)
const remainingCount = ref(0)
// How many local rows are flagged "un-starred on GitHub": the purge button is
// disabled at zero and its label shows this number.
const unstarredCount = ref(0)
// How much of the library arrived through a share file, plus how many imports
// were made. Both come from the facets call, so no extra request.
const importedCount = ref(0)
const importBatchCount = ref(0)
const lastSync = ref(null)
// Filter-independent library size. `total` is the count of the *current filter*,
// so it must never drive the readout or the sidebar bars.
const libraryCount = ref(0)

const loading = ref(false)
const syncing = ref(false)
const classifying = ref(false)
const dialogBusy = ref(false)
const toast = ref({ show: false, msg: '', type: 'success' })

// ── 3D star map (opt-in, default off) ────────────────────────────────
// The switch is a view preference, not library data: it lives in localStorage
// so it survives reloads, and the node payload is only fetched while it is on.
const MAP_PREF_KEY = 'starfolio:map3d'
const map3d = ref(false)
const mapNodes = ref([])
const mapLoading = ref(false)
let mapReq = 0

function readMapPref() {
  try {
    return localStorage.getItem(MAP_PREF_KEY) === '1'
  } catch {
    return false
  }
}

function setMap3d(on) {
  map3d.value = on
  try {
    localStorage.setItem(MAP_PREF_KEY, on ? '1' : '0')
  } catch {
    /* private mode: the switch just won't persist */
  }
  hideHoverNow()
  if (on) loadMap()
}

// The map is library-wide but honours the active filters, so a filtered scene
// always explains itself instead of silently showing rows the list hides.
async function loadMap() {
  const seq = ++mapReq
  mapLoading.value = true
  try {
    const data = await endpoints.starMap({
      q: q.value, language: language.value, tag_id: tagId.value,
      starred: starred.value, category: category.value, source: source.value,
      batch: batchKey.value,
    })
    if (seq !== mapReq) return // a newer filter change already won
    mapNodes.value = data.nodes || []
  } catch (e) {
    if (seq === mapReq) {
      mapNodes.value = []
      notify(e.message, 'error')
    }
  } finally {
    if (seq === mapReq) mapLoading.value = false
  }
}

// Legend clicks double as filters: a category chip narrows both views, and
// clicking the active chip again clears it (one gesture, one meaning).
function pickMapGroup(it) {
  if (it.kind === 'category') category.value = category.value === it.value ? '' : it.value
  else if (it.kind === 'language') language.value = language.value === it.value ? '' : it.value
}

// Auto-sync: the switch itself lives on the server. The SPA only mirrors it,
// and re-reads it on a timer so the countdown and the last-run badge stay fresh.
const autoSync = ref(null)
const autoBusy = ref(false)
let autoPoll = 0

// Hover preview state: repo + the card's viewport rect at hover time.
const hover = ref({ open: false, repo: null, rect: null })
let hoverTimer = 0
let hideTimer = 0

const tagDialog = ref({ open: false, repo: null })
const noteDialog = ref({ open: false, repo: null })
const categoryDialog = ref({ open: false, repo: null })
const boardOpen = ref(false)
const reportOpen = ref(false)
const importOpen = ref(false)
const batchesOpen = ref(false)
// The yearly report is an operator-gated feature: the flag comes from the
// server so a config change takes effect without rebuilding the SPA.
const yearReportEnabled = ref(false)
const siteURL = ref('')
const confirmState = ref({ open: false, title: '', message: '', confirmText: '确认', danger: true, action: null })

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize)))
const rangeStart = computed(() => (total.value ? (page.value - 1) * pageSize + 1 : 0))
const rangeEnd = computed(() => Math.min(page.value * pageSize, total.value))
// Filters were a one-way street: the only way back was to click each group's
// "全部…" entry. Surface a single summary + reset as soon as anything is active.
const activeFilters = computed(() => {
  const out = []
  if (q.value.trim()) out.push({ key: 'q', label: `搜索「${q.value.trim()}」` })
  if (category.value) out.push({ key: 'category', label: categoryLabel(category.value) })
  if (language.value) out.push({ key: 'language', label: language.value })
  if (tagId.value) {
    const t = tags.value.find((x) => String(x.id) === tagId.value)
    out.push({ key: 'tag', label: t ? `标签「${t.name}」` : '标签' })
  }
  if (starred.value) out.push({ key: 'starred', label: starred.value === '0' ? '已取消 Star' : '仍在使用' })
  if (source.value) out.push({ key: 'source', label: source.value === 'import' ? '导入的仓库' : '我在 GitHub Star 的' })
  if (batchKey.value) out.push({ key: 'batch', label: '某一批导入' })
  return out
})
const hasFilters = computed(() => activeFilters.value.length > 0)

function categoryLabel(slug) {
  return CATEGORY_META[slug]?.name || slug
}

function clearFilters() {
  q.value = ''
  category.value = ''
  language.value = ''
  tagId.value = ''
  starred.value = ''
  source.value = ''
  batchKey.value = ''
}
function clearOne(key) {
  if (key === 'q') q.value = ''
  else if (key === 'category') category.value = ''
  else if (key === 'language') language.value = ''
  else if (key === 'tag') tagId.value = ''
  else if (key === 'starred') starred.value = ''
  else if (key === 'source') source.value = ''
  else if (key === 'batch') batchKey.value = ''
}
const pageList = computed(() => {
  const pages = []
  const n = totalPages.value
  const cur = page.value
  for (let p = 1; p <= n; p++) {
    if (p === 1 || p === n || Math.abs(p - cur) <= 2) pages.push(p)
    else if (pages[pages.length - 1] !== '...') pages.push('...')
  }
  return pages
})

function notify(msg, type = 'success') {
  toast.value = { show: true, msg, type }
  setTimeout(() => { toast.value.show = false }, 3200)
}

function askConfirm(options) {
  confirmState.value = { open: true, confirmText: '确认', danger: true, action: null, ...options }
}
async function runConfirm() {
  const action = confirmState.value.action
  confirmState.value.open = false
  if (action) await action()
}

// ── loading ──────────────────────────────────────────────────────────
async function loadRepos() {
  loading.value = true
  try {
    const data = await endpoints.repos({
      q: q.value, language: language.value, tag_id: tagId.value,
      starred: starred.value, category: category.value, source: source.value,
      batch: batchKey.value, sort: sort.value,
      page: page.value, page_size: pageSize,
    })
    repos.value = data.items || []
    total.value = data.total || 0
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    loading.value = false
  }
}

async function loadFacets() {
  const [t, l, c] = await Promise.allSettled([
    endpoints.tags(), endpoints.languages(), endpoints.categories(),
  ])
  if (t.status === 'fulfilled') tags.value = t.value.items || []
  if (l.status === 'fulfilled') languages.value = l.value.languages || []
  if (c.status === 'fulfilled') {
    categories.value = c.value.categories || []
    classifiedCount.value = c.value.classified || 0
    remainingCount.value = c.value.remaining || 0
    libraryCount.value = c.value.total || 0
    unstarredCount.value = c.value.unstarred || 0
    importedCount.value = c.value.imported || 0
    importBatchCount.value = c.value.import_batches || 0
    if (c.value.ai_configured !== undefined) aiConfigured.value = !!c.value.ai_configured
  }
}

function refresh() {
  const jobs = [loadRepos(), loadFacets()]
  if (map3d.value) jobs.push(loadMap())
  return Promise.all(jobs)
}

async function loadAutoSync() {
  try {
    autoSync.value = await endpoints.syncSettings()
  } catch {
    // A stale poll must not nag: the header just keeps the last known state.
  }
}

async function toggleAutoSync(enabled) {
  if (autoBusy.value) return
  autoBusy.value = true
  try {
    autoSync.value = await endpoints.saveSyncSettings({ enabled })
    notify(enabled ? '已开启自动同步' : '已关闭自动同步')
    if (enabled) startAutoPoll()
    else stopAutoPoll()
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    autoBusy.value = false
  }
}

async function setAutoInterval(seconds) {
  if (autoBusy.value) return
  autoBusy.value = true
  try {
    autoSync.value = await endpoints.saveSyncSettings({ interval_seconds: seconds })
    notify(`同步间隔已设为 ${seconds >= 3600 ? `${seconds / 3600} 小时` : `${Math.round(seconds / 60)} 分钟`}`)
    if (autoSync.value.enabled) startAutoPoll()
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    autoBusy.value = false
  }
}

function stopAutoPoll() {
  clearInterval(autoPoll)
  autoPoll = 0
}

// Re-read the setting often enough that a background run shows up shortly after
// it happens, then refresh the list when the last-run timestamp moved. The poll
// stops itself as soon as the switch is off, including when it was turned off
// from another device.
function startAutoPoll() {
  clearInterval(autoPoll)
  autoPoll = setInterval(async () => {
    const before = autoSync.value?.last_run_at
    await loadAutoSync()
    if (!autoSync.value?.enabled) {
      stopAutoPoll()
      return
    }
    if (autoSync.value.last_run_at && autoSync.value.last_run_at !== before) {
      await refresh()
    }
  }, 20_000)
}

async function onMountedInit() {
  const params = new URLSearchParams(window.location.search)
  authError.value = params.get('auth_error') || ''
  if (authError.value) window.history.replaceState({}, '', '/')
  map3d.value = readMapPref()

  try {
    const cfg = await endpoints.config()
    oauthConfigured.value = cfg.oauth_configured
    aiConfigured.value = !!cfg.ai_configured
    userCount.value = Number.isFinite(cfg.user_count) && cfg.user_count >= 0 ? cfg.user_count : -1
    yearReportEnabled.value = !!cfg.year_report_enabled
    siteURL.value = cfg.site_url || ''
    try {
      const me = await endpoints.me()
      user.value = me.user
      if (me.ai_configured !== undefined) aiConfigured.value = !!me.ai_configured
      await refresh()
      await loadAutoSync()
      if (autoSync.value?.enabled) startAutoPoll()
      if (map3d.value) await loadMap()
    } catch {
      user.value = null // 401 → show the login screen
    }
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    booted.value = true
  }
}

function onKeydown(e) {
  if (e.key !== 'Escape') return
  if (confirmState.value.open) confirmState.value.open = false
  else if (categoryDialog.value.open) categoryDialog.value.open = false
  else if (noteDialog.value.open) noteDialog.value.open = false
  else if (tagDialog.value.open) tagDialog.value.open = false
  else if (boardOpen.value) boardOpen.value = false
  else if (reportOpen.value) reportOpen.value = false
  else if (importOpen.value) importOpen.value = false
  else if (batchesOpen.value) batchesOpen.value = false
  else hideHoverNow()
}

onMounted(() => {
  onMountedInit()
  // A hover card is anchored to a snapshot of the card rect; hide it when the
  // page moves so it never floats detached from its card.
  window.addEventListener('scroll', hideHoverNow, { passive: true })
  window.addEventListener('resize', hideHoverNow)
  window.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  window.removeEventListener('scroll', hideHoverNow)
  window.removeEventListener('resize', hideHoverNow)
  window.removeEventListener('keydown', onKeydown)
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  clearTimeout(mapDebounce)
  stopAutoPoll()
})

let debounce
watch([q, language, tagId, starred, category, source, batchKey, sort], () => {
  page.value = 1
  clearTimeout(debounce)
  debounce = setTimeout(loadRepos, 250)
  // The map is unfiltered-by-page by design: it re-reads only the active
  // filters, and only while it is on screen.
  if (map3d.value) {
    clearTimeout(mapDebounce)
    mapDebounce = setTimeout(loadMap, 320)
  }
})
watch(page, loadRepos)
let mapDebounce = 0

// ── actions ──────────────────────────────────────────────────────────
async function syncStars() {
  syncing.value = true
  try {
    const result = await endpoints.sync()
    lastSync.value = result
    notify(`同步完成：新增 ${result.created}，更新 ${result.updated}，取消 Star ${result.unstarred}`)
    await refresh()
    await loadAutoSync()
  } catch (e) {
    notify(e.message, 'error')
    await loadAutoSync()
  } finally {
    syncing.value = false
  }
}

async function logout() {
  try { await endpoints.logout() } catch { /* local logout still applies */ }
  user.value = null
  repos.value = []
  total.value = 0
  autoSync.value = null
  stopAutoPoll()
  hideHoverNow()
  notify('已退出登录')
}

// ── hover preview ────────────────────────────────────────────────────
function onRepoHover(repo, rect) {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  // Already showing this repo (e.g. moving back from the card): keep it open.
  if (hover.value.open && hover.value.repo?.id === repo.id) return
  hoverTimer = setTimeout(() => {
    hover.value = { open: true, repo, rect }
  }, 300)
}

function onRepoLeave() {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  hideTimer = setTimeout(() => { hover.value.open = false }, 420)
}

function keepHover() {
  clearTimeout(hideTimer)
}

function hideHoverNow() {
  clearTimeout(hoverTimer)
  clearTimeout(hideTimer)
  hover.value.open = false
}

// ── AI classification (button triggered only) ────────────────────────
async function classifyRepos() {
  if (!aiConfigured.value) {
    notify('请先在 .env 中配置 DEEPSEEK_API_KEY', 'error')
    return
  }
  if (classifying.value) return
  hideHoverNow()
  classifying.value = true
  try {
    const res = await endpoints.classifyRepos(false)
    await refresh()
    if (res.remaining > 0) {
      notify(`已分类 ${res.classified} 个，剩余 ${res.remaining} 个，可再次点击继续`)
    } else if (res.classified === 0) {
      notify('所有仓库都已完成分类')
    } else {
      notify(`分类完成，本次处理 ${res.classified} 个仓库`)
    }
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    classifying.value = false
  }
}

function goPage(p) {
  if (p < 1 || p > totalPages.value) return
  page.value = p
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

function openTagDialog(repo) {
  tagDialog.value = { open: true, repo }
}

async function createTag(name, color) {
  dialogBusy.value = true
  try {
    await endpoints.createTag(name, color)
    await loadFacets()
    notify('标签已创建')
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    dialogBusy.value = false
  }
}

function deleteTag(tag) {
  askConfirm({
    title: '删除标签',
    message: `删除「${tag.name}」后，它会从所有仓库上移除。此操作不可撤销。`,
    confirmText: '删除',
    action: async () => {
      try {
        await endpoints.deleteTag(tag.id)
        await refresh()
        notify('标签已删除')
      } catch (e) { notify(e.message, 'error') }
    },
  })
}

async function assignTags(ids) {
  const repo = tagDialog.value.repo
  if (!repo) return
  dialogBusy.value = true
  try {
    await endpoints.setRepoTags(repo.id, ids)
    await refresh()
    tagDialog.value.repo = repos.value.find((r) => r.id === repo.id) || repo
    notify('标签已更新')
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    dialogBusy.value = false
  }
}

function openNote(repo) { noteDialog.value = { open: true, repo } }

async function saveNote(note) {
  const repo = noteDialog.value.repo
  dialogBusy.value = true
  try {
    await endpoints.patchRepo(repo.id, { note })
    noteDialog.value.open = false
    await loadRepos()
    notify('备注已保存')
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    dialogBusy.value = false
  }
}

function openCategory(repo) { categoryDialog.value = { open: true, repo } }

// Starring is a GitHub-side write: the local library only gains the repo on the
// next sync, so the message sets that expectation instead of refreshing.
function onBoardStar({ repo, starred }) {
  notify(starred
    ? `已在 GitHub 上 Star ${repo.full_name}，下次同步后会进入星集`
    : `已取消 Star ${repo.full_name}`)
}

async function saveCategory(slug) {
  const repo = categoryDialog.value.repo
  if (!repo) return
  dialogBusy.value = true
  try {
    await endpoints.patchRepo(repo.id, { category: slug })
    categoryDialog.value.open = false
    await refresh()
    notify('分类已更新')
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    dialogBusy.value = false
  }
}

async function clearCategory() {
  const repo = categoryDialog.value.repo
  if (!repo) return
  dialogBusy.value = true
  try {
    await endpoints.patchRepo(repo.id, { category: '' })
    categoryDialog.value.open = false
    await refresh()
    notify('已清除分类，可再次 AI 归类')
  } catch (e) {
    notify(e.message, 'error')
  } finally {
    dialogBusy.value = false
  }
}

function deleteRepo(repo) {
  askConfirm({
    title: '删除仓库记录',
    message: `从本地移除「${repo.full_name}」。这不会影响你在 GitHub 上的 Star，下次同步会重新出现。`,
    confirmText: '删除',
    action: async () => {
      try {
        await endpoints.deleteRepo(repo.id)
        await refresh()
        notify('记录已删除')
      } catch (e) { notify(e.message, 'error') }
    },
  })
}

function purgeUnstarred() {
  if (!unstarredCount.value) {
    notify('没有可清理的已取消 Star 仓库')
    return
  }
  askConfirm({
    title: '清理已取消 Star 的仓库',
    message: `将永久删除 ${unstarredCount.value} 个在 GitHub 上已取消 Star 的本地记录，`
      + '连同它们的标签、备注与 AI 分类一起移除。此操作不可撤销，且不会影响 GitHub 上的任何仓库。',
    confirmText: `删除 ${unstarredCount.value} 个`,
    action: async () => {
      try {
        const res = await endpoints.purgeUnstarred()
        // Staying on the "已取消 Star" filter after clearing it would show an
        // empty page, which reads like the delete failed. Drop back to 全部.
        if (starred.value === '0') starred.value = ''
        await refresh()
        notify(res.removed ? `已删除 ${res.removed} 个已取消 Star 的仓库` : '没有可删除的仓库')
      } catch (e) { notify(e.message, 'error') }
    },
  })
}

// ── import / export ──────────────────────────────────────────────────
function onImported(result) {
  // A fresh import changes the list, the facets and the "来源" block at once.
  refresh()
  notify(`已导入 ${result.new} 个仓库${result.tags_created ? `，新建 ${result.tags_created} 个标签` : ''}`)
}

function viewBatch(batch) {
  // Narrow the list to one import and close the panel, so the user lands on the
  // rows they just asked about instead of a dialog covering them.
  source.value = 'import'
  batchKey.value = batch.batch_key
  batchesOpen.value = false
}

function onImportUndone(res) {
  if (batchKey.value) batchKey.value = ''
  if (source.value === 'import' && !res.removed) source.value = ''
  refresh()
  notify(res.removed ? `已撤销该次导入，删除 ${res.removed} 个仓库` : '这批导入已无记录可撤销')
}
</script>

<template>
  <StarField />
  <div class="atmos" aria-hidden="true"></div>

  <div v-if="!booted" class="boot">
    <span class="spinner lg"></span>
    <span class="label" style="margin-top: 16px">initializing star map</span>
  </div>

  <LoginView v-else-if="!user" :oauth-configured="oauthConfigured" :auth-error="authError"
    :user-count="userCount" />

  <div v-else class="shell">
    <AppHeader v-model:q="q" v-model:sort="sort" :user="user" :syncing="syncing"
      :auto-sync="autoSync" :auto-busy="autoBusy"
      @sync="syncStars" @logout="logout"
      @toggle-auto="toggleAutoSync" @auto-interval="setAutoInterval" />

    <main class="app-main">
      <FilterSidebar v-model:language="language" v-model:tag-id="tagId" v-model:starred="starred"
        v-model:category="category" v-model:source="source" :languages="languages" :tags="tags"
        :total="libraryCount" :categories="categories" :classified="classifiedCount"
        :remaining="remainingCount" :ai-enabled="aiConfigured" :classifying="classifying"
        :unstarred="unstarredCount" :imported="importedCount" :import-batches="importBatchCount"
        @manage-tags="openTagDialog(null)" @classify="classifyRepos"
        @purge-unstarred="purgeUnstarred" />

      <section class="content">
        <div class="readout panel">
          <div class="readout-cell">
            <div class="readout-key">repos tracked</div>
            <div class="readout-value accent">
              <TickerNum :value="libraryCount" /><span class="readout-unit">repos</span>
            </div>
          </div>
          <div class="readout-cell">
            <div class="readout-key">languages</div>
            <div class="readout-value">
              <TickerNum :value="languages.length" /><span class="readout-unit">lang</span>
            </div>
          </div>
          <div class="readout-cell">
            <div class="readout-key">tags</div>
            <div class="readout-value">
              <TickerNum :value="tags.length" /><span class="readout-unit">sets</span>
            </div>
          </div>
          <div class="readout-cell">
            <div class="readout-key">ai classified</div>
            <div class="readout-value">
              <TickerNum :value="classifiedCount" /><span class="readout-unit">/ {{ libraryCount }}</span>
            </div>
          </div>
          <!-- The four cells to its left describe *your* library; this one is
               the whole instance. "joined" keeps it from reading as a stat
               about your own data. -->
          <div class="readout-cell">
            <div class="readout-key">users</div>
            <div class="readout-value">
              <TickerNum v-if="userCount >= 0" :value="userCount" />
              <span v-else>—</span>
              <span class="readout-unit">joined</span>
            </div>
          </div>
        </div>

        <div class="toolbar">
          <span class="range">showing {{ rangeStart }}–{{ rangeEnd }} / {{ total }}</span>
          <span v-if="lastSync" class="sync-note">
            sync ok · {{ lastSync.created + lastSync.updated }} changed
          </span>
          <template v-if="hasFilters">
            <span class="filter-chips">
              <button v-for="f in activeFilters" :key="f.key" class="filter-chip" @click="clearOne(f.key)"
                :title="`取消 ${f.label}`">
                {{ f.label }}<span class="x">×</span>
              </button>
            </span>
            <button class="link-btn" @click="clearFilters">清除全部</button>
          </template>
          <span class="spacer"></span>
          <!-- View switch: off by default, and the only thing that mounts the
               3D scene. It sits beside the list actions because it changes how
               the library is read, not what it contains. -->
          <button class="map-switch" :class="{ on: map3d }" role="switch" :aria-checked="map3d"
            title="3D 星图：按 Star 数决定大小、按分类决定颜色"
            @click="setMap3d(!map3d)">
            <span class="ms-track"><i class="ms-knob"></i></span>
            <span class="ms-icon" aria-hidden="true">
              <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
                <circle cx="12" cy="12" r="3.2" />
                <ellipse cx="12" cy="12" rx="10" ry="4.6" transform="rotate(-28 12 12)" />
                <ellipse cx="12" cy="12" rx="10" ry="4.6" transform="rotate(52 12 12)" />
              </svg>
            </span>
            <span class="ms-label">3D 星图</span>
          </button>
          <DataMenu :batches="importBatchCount" :imported="importedCount"
            @import="importOpen = true" @batches="batchesOpen = true" />
          <button v-if="yearReportEnabled" class="btn btn-sm btn-cyan" @click="reportOpen = true"
            title="生成今年的收藏统计，可保存成竖版图片分享">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M4 20V9M10 20V4M16 20v-7M22 20v-3" />
            </svg>
            年度报告
          </button>
          <button class="btn btn-sm btn-cyan" @click="boardOpen = true"
            title="查看 GitHub 今日 / 本周 / 本月 Star 增长榜前十">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M8 21h8M12 17v4M7 4h10v5a5 5 0 0 1-10 0z" />
              <path d="M17 5h3v2a3 3 0 0 1-3 3M7 5H4v2a3 3 0 0 0 3 3" />
            </svg>
            Trending 星榜
          </button>
          <button class="btn btn-sm btn-cyan" data-mobile-hide :disabled="classifying || !aiConfigured"
            title="让 AI 按固定类别整理仓库" @click="classifyRepos">
            <span v-if="classifying" class="spinner" style="width: 12px; height: 12px; border-width: 1.5px"></span>
            <svg v-else width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M12 3l1.9 4.6L18.5 9.5 13.9 11.4 12 16l-1.9-4.6L5.5 9.5l4.6-1.9z" />
              <path d="M19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8z" />
            </svg>
            {{ classifying ? 'AI 分类中' : 'AI 分类' }}
          </button>
          <button class="btn btn-sm" @click="refresh">刷新列表</button>
          <button class="btn btn-sm" @click="openTagDialog(null)">管理标签</button>
        </div>

        <div v-if="map3d" class="map-3d-wrap">
          <StarMap3D :nodes="mapNodes" :loading="mapLoading" :active-category="category"
            @pick="pickMapGroup" />
          <div class="map-3d-foot">
            <span class="mono map-3d-key">
              <i class="kdot"><em></em><em></em><em style="width: 3px; height: 3px"></em></i>
              节点越大 Star 越多 · 颜色 = AI 分类（未分类为灰色）
            </span>
            <button class="link-btn" :disabled="mapLoading" @click="loadMap">重新生成星图</button>
          </div>
          <!-- The list view's rows are the actual library; switching back is one
               click, so the footer states the consequence instead of hiding it. -->
          <div class="map-3d-listbar">
            <span class="mono">列表视图仍在 · 当前筛选 {{ total }} 个仓库</span>
            <button class="btn btn-sm" @click="setMap3d(false)">返回列表视图</button>
          </div>
        </div>
        <div v-else-if="loading" class="empty">
          <span class="spinner lg"></span>
          <p>正在读取星图…</p>
        </div>
        <div v-else-if="!repos.length" class="empty">
          <svg width="52" height="52" viewBox="0 0 24 24" fill="none" stroke="rgba(70,227,255,.4)" stroke-width="1.2">
            <circle cx="12" cy="12" r="9" />
            <circle cx="12" cy="12" r="3" />
            <path d="M12 3v3M12 18v3M3 12h3M18 12h3" />
          </svg>
          <h3>{{ total ? '没有匹配的仓库' : '星图还是空的' }}</h3>
          <p>{{ total ? '试试调整搜索词或筛选条件' : '点击右上角「同步 Stars」从 GitHub 拉取你的收藏' }}</p>
        </div>
        <div v-else class="repo-grid">
          <RepoCard v-for="(repo, i) in repos" :key="repo.id" :repo="repo" :index="i"
            @tag="openTagDialog(repo)" @note="openNote(repo)" @delete="deleteRepo(repo)"
            @category="openCategory(repo)"
            @hover="onRepoHover" @leave="onRepoLeave" />
        </div>

        <div v-if="totalPages > 1 && !map3d" class="pagination">
          <button class="page-btn" :disabled="page <= 1" @click="goPage(page - 1)">‹</button>
          <template v-for="(p, i) in pageList" :key="`${p}-${i}`">
            <span v-if="p === '...'" class="muted mono" style="padding: 0 4px">…</span>
            <button v-else class="page-btn" :class="{ active: p === page }" @click="goPage(p)">{{ p }}</button>
          </template>
          <button class="page-btn" :disabled="page >= totalPages" @click="goPage(page + 1)">›</button>
        </div>
      </section>
    </main>

    <TagDialog :open="tagDialog.open" :repo="tagDialog.repo" :tags="tags" :busy="dialogBusy"
      @close="tagDialog.open = false" @create="createTag" @delete-tag="deleteTag" @assign="assignTags" />

    <NoteDialog :open="noteDialog.open" :repo="noteDialog.repo" :busy="dialogBusy"
      @close="noteDialog.open = false" @save="saveNote" />

    <CategoryDialog :open="categoryDialog.open" :repo="categoryDialog.repo" :busy="dialogBusy"
      @close="categoryDialog.open = false" @save="saveCategory" @clear="clearCategory" />

    <ConfirmDialog :open="confirmState.open" :title="confirmState.title" :message="confirmState.message"
      :confirm-text="confirmState.confirmText" :danger="confirmState.danger"
      @cancel="confirmState.open = false" @confirm="runConfirm" />

    <TrendingBoard :open="boardOpen" :ai-enabled="aiConfigured" @close="boardOpen = false" @starred="onBoardStar" />
    <YearReportDialog :open="reportOpen" :user-name="user?.name || user?.login || ''"
      :site-url="siteURL" @close="reportOpen = false" />

    <ImportDialog :open="importOpen" :user-name="user?.name || user?.login || ''"
      @close="importOpen = false" @imported="onImported" />
    <ImportBatchPanel :open="batchesOpen" @close="batchesOpen = false"
      @view-batch="viewBatch" @changed="onImportUndone" />

    <RepoSummaryCard v-if="hover.open && hover.repo" :repo="hover.repo" :rect="hover.rect"
      :ai-enabled="aiConfigured" @enter="keepHover" @leave="onRepoLeave" />

    <Teleport to="body">
      <div v-if="toast.show" class="toast" :class="toast.type">{{ toast.msg }}</div>
    </Teleport>
  </div>
</template>

<style scoped>
.boot {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}

/* 3D switch: a toggle because the wording "3D 星图" reads as a mode, not an
   instant action — the knob also makes the default-off state obvious. */
.map-switch {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 11px 0 9px;
  border-radius: 20px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.03);
  color: var(--faint);
  font: 500 11px/1 var(--mono);
  letter-spacing: 0.04em;
  transition:
    color var(--dur-fast),
    border-color var(--dur-fast),
    background var(--dur-fast),
    box-shadow var(--dur-fast);
}
.map-switch:hover {
  color: var(--cyan-soft);
  border-color: rgba(70, 227, 255, 0.3);
}
.map-switch.on {
  color: var(--cyan);
  border-color: rgba(70, 227, 255, 0.4);
  background: rgba(70, 227, 255, 0.08);
  box-shadow: 0 0 20px -6px rgba(70, 227, 255, 0.65);
}
.ms-track {
  position: relative;
  width: 24px;
  height: 12px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: rgba(0, 0, 0, 0.42);
  flex-shrink: 0;
  transition:
    border-color var(--dur-fast),
    background var(--dur-fast);
}
.ms-knob {
  position: absolute;
  top: 1px;
  left: 1px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--faint);
  transition:
    transform var(--dur-fast) var(--ease),
    background var(--dur-fast);
}
.map-switch.on .ms-track {
  border-color: rgba(70, 227, 255, 0.5);
  background: rgba(70, 227, 255, 0.16);
}
.map-switch.on .ms-knob {
  transform: translateX(12px);
  background: var(--cyan);
  box-shadow: 0 0 8px rgba(70, 227, 255, 0.75);
}
.ms-icon {
  display: inline-flex;
  flex-shrink: 0;
  opacity: 0.85;
}
.map-switch.on .ms-icon {
  opacity: 1;
  filter: drop-shadow(0 0 6px rgba(70, 227, 255, 0.6));
}
.ms-label {
  white-space: nowrap;
}

.map-3d-wrap {
  display: flex;
  flex-direction: column;
  gap: 9px;
  animation: reveal-up 0.5s var(--ease) both;
}
.map-3d-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0;
  padding: 0 3px;
  font-size: 10.5px;
  letter-spacing: 0.04em;
  color: var(--faint);
  flex-wrap: wrap;
}
.map-3d-key {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
/* Three dots of growing size: the legend for "bigger = more stars" in 20px. */
.kdot {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-style: normal;
}
.kdot em {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--cyan);
  box-shadow: 0 0 6px rgba(70, 227, 255, 0.7);
}
.map-3d-listbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  border-radius: 10px;
  border: 1px solid var(--hair);
  background: rgba(6, 11, 21, 0.5);
  font-size: 10.5px;
  letter-spacing: 0.04em;
  color: var(--faint);
}

@media (max-width: 960px) {
  .map-switch {
    order: 2;
  }
  .ms-label {
    display: none;
  }
}
</style>
