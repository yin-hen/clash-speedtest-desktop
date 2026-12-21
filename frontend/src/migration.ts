import type { Preferences, Run, Result, Site } from './bridge'

// Strictly limit imported data. Nothing here becomes a source, test URL or
// active connection. Source files are never executed or submitted for testing.
export function parseMigration(text: string) {
  const data = JSON.parse(text.replace(/^\uFEFF/, ''))
  const error = () => new Error('文件格式无效，请使用旧版历史记录窗口导出的迁移文件。')
  if (data?.format !== 'MihomoLens-v1' || !Array.isArray(data.history) || data.history.length > 5)
    throw error()
  const preferences: Partial<Preferences> = {}
  const old = data.preferences ?? {}
  if (['light', 'dark', 'auto'].includes(old.theme)) preferences.theme = old.theme
  if (['fast', 'download', 'full'].includes(old.mode)) preferences.mode = old.mode
  if (Number.isInteger(old.nodeConcurrent) && old.nodeConcurrent >= 1 && old.nodeConcurrent <= 24)
    preferences.nodeConcurrent = old.nodeConcurrent
  if (Number.isInteger(old.maxLatencyMs) && old.maxLatencyMs >= 100 && old.maxLatencyMs <= 60000)
    preferences.maxLatencyMs = old.maxLatencyMs
  const history: Run[] = data.history.map((h: Run) => {
    if (
      !Number.isSafeInteger(h.Time) ||
      h.Time < 1 ||
      !['fast', 'download', 'full'].includes(h.Mode) ||
      !Array.isArray(h.Results) ||
      !h.Results.length ||
      !Array.isArray(h.Sites)
    )
      throw error()
    const unique = (values: string[]) =>
      values.every((v) => typeof v === 'string' && v.length > 0) && new Set(values).size === values.length
    if (!unique(h.Results.map((r) => r.proxyName)) || !unique(h.Sites.map((s) => s.id))) throw error()
    const sites = h.Sites.map((s: Site) => ({
      id: s.id,
      name: String(s.name),
      enabled: true,
      url: '',
      method: 'GET',
    }))
    const results = h.Results.map((r: Result) => {
      if (
        !Array.isArray(r.siteResults) ||
        ![r.latencyMs, r.jitterMs, r.packetLoss, r.downloadSpeed, r.uploadSpeed].every(Number.isFinite)
      )
        throw error()
      if (
        r.siteRegions != null &&
        (!Array.isArray(r.siteRegions) || r.siteRegions.some((v) => typeof v !== 'string'))
      )
        throw error()
      return { ...r, server: '', port: '', proxyConfig: undefined }
    })
    return { ID: 'v1-' + h.Time, Time: h.Time, Mode: h.Mode, Sites: sites, Results: results }
  })
  return { preferences, history }
}
