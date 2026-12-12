// The single place where the frontend talks to the backend.
// Success responses are {data: ...}; errors are {error: "..."}.
const BASE = import.meta.env.VITE_API_BASE_URL || ''

export async function api(path, options = {}) {
  const res = await fetch(BASE + path, {
    credentials: 'include',
    ...options,
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
  })
  let payload = null
  try {
    payload = await res.json()
  } catch {
    // fall through to a generic HTTP error
  }
  if (!res.ok) {
    throw new Error(payload?.error || `请求失败 (${res.status})`)
  }
  return payload?.data
}

export const endpoints = {
  config: () => api('/api/config'),
  me: () => api('/api/me'),
  logout: () => api('/api/auth/logout', { method: 'POST' }),
  sync: () => api('/api/repositories/sync', { method: 'POST' }),
  syncSettings: () => api('/api/sync/settings'),
  saveSyncSettings: (payload) =>
    api('/api/sync/settings', { method: 'PUT', body: JSON.stringify(payload) }),
  languages: () => api('/api/repositories/languages'),
  repos: (params) => api(`/api/repositories?${new URLSearchParams(params)}`),
  starMap: (params = {}) => api(`/api/repositories/starmap?${new URLSearchParams(params)}`),
  patchRepo: (id, payload) =>
    api(`/api/repositories/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),
  deleteRepo: (id) => api(`/api/repositories/${id}`, { method: 'DELETE' }),
  purgeUnstarred: () => api('/api/repositories/unstarred', { method: 'DELETE' }),
  setRepoTags: (id, tagIds) =>
    api(`/api/repositories/${id}/tags`, { method: 'PUT', body: JSON.stringify({ tag_ids: tagIds }) }),
  repoSummary: (id) => api(`/api/repositories/${id}/summary`),
  classifyRepos: (all = false) =>
    api('/api/repositories/ai-classify', { method: 'POST', body: JSON.stringify({ all }) }),
  categories: () => api('/api/categories'),
  yearReport: (year) => api(`/api/report/year?${new URLSearchParams({ year })}`),
  trending: (period, limit = 10) => api(`/api/trending?${new URLSearchParams({ period, limit })}`),
  toggleStar: (fullName, starred) =>
    api('/api/trending/star', { method: 'POST', body: JSON.stringify({ full_name: fullName, starred }) }),
  trendingSummary: (repo, refresh = false) =>
    api('/api/trending/summary', {
      method: 'POST',
      body: JSON.stringify({
        full_name: repo.full_name,
        description: repo.description,
        language: repo.language,
        stars: repo.stars,
        refresh,
      }),
    }),
  tags: () => api('/api/tags'),
  createTag: (name, color) =>
    api('/api/tags', { method: 'POST', body: JSON.stringify({ name, color }) }),
  deleteTag: (id) => api(`/api/tags/${id}`, { method: 'DELETE' }),

  // Export returns a file, not a {data} envelope, so it bypasses api() and lets
  // the browser handle the download from a plain navigation to this URL.
  exportURL: (includeNotes = true) =>
    BASE + '/api/repositories/export' + (includeNotes ? '' : '?notes=0'),
  previewImport: (payload, note = '') =>
    api('/api/import/preview', { method: 'POST', body: JSON.stringify({ payload, note }) }),
  importRepos: (payload, note = '') =>
    api('/api/import', { method: 'POST', body: JSON.stringify({ payload, note }) }),
  importBatches: () => api('/api/import/batches'),
  undoImport: (batchKey) => api(`/api/import/batches/${encodeURIComponent(batchKey)}`, { method: 'DELETE' }),
}
