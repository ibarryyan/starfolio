export const LANG_COLORS = {
  Go: '#00ADD8', JavaScript: '#f1e05a', TypeScript: '#3178c6', Python: '#3572A5',
  Java: '#b07219', Rust: '#dea584', 'C++': '#f34b7d', C: '#555555', 'C#': '#178600',
  Ruby: '#701516', Swift: '#F05138', Kotlin: '#A97BFF', PHP: '#4F5D95', Shell: '#89e051',
  Vue: '#41b883', HTML: '#e34c26', CSS: '#563d7c', Dart: '#00B4AB', Scala: '#c22d40',
  Lua: '#000080', Zig: '#ec915c', Elixir: '#6e4a7e', Haskell: '#5e5086',
}

export function langColor(lang) {
  return LANG_COLORS[lang] || '#7c8db5'
}

export function formatNum(n) {
  if (!n) return '0'
  if (n >= 1000) return (n / 1000).toFixed(1).replace(/\.0$/, '') + 'k'
  return String(n)
}

export function topics(raw) {
  if (!raw) return []
  return raw.split(',').map((s) => s.trim()).filter(Boolean)
}

export function shortDate(iso) {
  if (!iso) return ''
  return String(iso).slice(0, 10)
}

// Fixed AI category set. Slugs must match internal/ai.Categories on the server.
export const CATEGORY_META = {
  ai: { name: 'AI / 机器学习', color: '#a78bfa' },
  frontend: { name: '前端 / 界面', color: '#38bdf8' },
  backend: { name: '后端 / 服务', color: '#4ade80' },
  mobile: { name: '移动端', color: '#f472b6' },
  data: { name: '数据 / 数据库', color: '#fbbf24' },
  devops: { name: 'DevOps / 基础设施', color: '#22d3ee' },
  tools: { name: '开发工具 / 效率', color: '#93c5fd' },
  systems: { name: '系统 / 底层', color: '#fb7185' },
  security: { name: '安全 / 隐私', color: '#fca5a5' },
  learning: { name: '学习 / 资源', color: '#c4b5fd' },
  other: { name: '其他', color: '#7c8db5' },
}

export function categoryMeta(slug) {
  return CATEGORY_META[slug] || null
}

export function categoryName(slug) {
  return CATEGORY_META[slug]?.name || ''
}

// Session-wide cache of AI README summaries, keyed by repository id, so
// re-hovering a card never re-triggers generation.
export const summaryCache = new Map()

// Same idea for the trending board, keyed by full name: the text is shared
// across users on the server anyway, so one hover per session is enough.
export const trendingSummaryCache = new Map()

