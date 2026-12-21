import { SvelteSet } from 'svelte/reactivity'
import {
  api,
  defaults,
  version,
  type Entry,
  type Mode,
  type Progress,
  type Release,
  type Result,
  type Site,
  type Stage,
  type Summary,
} from './bridge'
import {
  aiKeys,
  baseline,
  compareSiteChecks,
  csv,
  Metrics,
  newer,
  regions,
  unlocked,
  reachable,
} from './results'
type Dialog =
  | 'settings'
  | 'history'
  | 'sources'
  | 'details'
  | 'preview'
  | 'export'
  | 'about'
  | 'update'
  | 'confirm'
  | 'site'
export class Row {
  info: Summary
  stage = $state<Stage>('queued')
  result = $state.raw<Result>()
  prior?: Result
  constructor(info: Summary) {
    this.info = info
  }
  get id() {
    return this.info.name
  }
}
const resultInfo = (r: Result) => ({ name: r.proxyName, type: r.proxyType, server: r.server, port: r.port })
export const modes: Record<Mode, string> = { fast: '快速', download: '下载', full: '完整' }
const rank = (m: Mode) => ['fast', 'download', 'full'].indexOf(m)
export class Workbench {
  prefs = $state(defaults())
  ready = $state(false)
  profiles = $state.raw<{ Name: string; Path: string }[]>([])
  rows = $state.raw<Row[]>([])
  sites = $state.raw<Site[]>([])
  mode = $state<Mode>('fast')
  keys = $derived(aiKeys(this.sites))
  index = new Map<string, Row>()
  selected = new SvelteSet<string>()
  selectionAnchor = ''
  search = $state('')
  filter = $state('all')
  country = $state('')
  site = $state('')
  sort = $state('')
  desc = $state(false)
  metrics = $state.raw(new Metrics())
  busy = $state(false)
  stopping = $state(false)
  loading = $state(false)
  retest = $state(false)
  historyView = $state(false)
  time = $state(0)
  runID = ''
  job = ''
  source = $state('')
  dialog = $state<Dialog | null>(null)
  detail = $state<Row>()
  preview = $state.raw<Summary[]>([])
  history = $state.raw<Entry[]>([])
  release = $state.raw<Release>()
  error = $state('')
  notice = $state('')
  timer?: ReturnType<typeof setTimeout>
  status = $state('就绪')
  frozen = $state.raw<Row[] | null>(null)
  fail = (e: unknown) => {
    this.error = String(e).replace(/https?:\/\/[^\s"]+/gi, '[订阅地址]')
  }
  toast(s: string) {
    clearTimeout(this.timer)
    this.notice = s
    this.timer = setTimeout(() => (this.notice = ''), 3200)
  }
  async init() {
    if (!api) {
      this.error = '未连接桌面引擎，请从 MihomoLens.exe 启动。'
      return
    }
    try {
      const [sites, value] = await Promise.all([api.Defaults(), api.Preferences()])
      this.prefs = { ...defaults(), ...JSON.parse(value) }
      if (!this.prefs.sites.length) this.prefs.sites = sites
      this.ready = true
      this.profiles = await api.Profiles()
    } catch (e) {
      this.fail(e)
    }
  }
  private saving = Promise.resolve()
  persist(value: string) {
    this.saving = this.saving.then(() => api!.SavePreferences(value)).catch(this.fail)
  }
  async check(manual: boolean) {
    try {
      const r = await api!.CheckUpdate()
      if (newer(version, r.tag_name)) {
        this.release = r
        if ((manual || this.prefs.skip !== r.tag_name) && (!this.dialog || manual) && !this.busy)
          this.dialog = 'update'
      } else if (manual) this.toast('已是最新版本')
    } catch (e) {
      if (manual) this.fail(e)
    }
  }
  get title() {
    return this.profiles.find((v) => v.Path === this.prefs.configInput)?.Name || ''
  }
  regions = $derived.by(() => [...this.metrics.countries.keys()].sort())
  visible = $derived.by(() => {
    if (this.frozen) return this.frozen
    const q = this.search.toLowerCase().trim()
    let list = this.rows
    if (q || this.country || this.site || this.filter !== 'all')
      list = list.filter((row) => {
        const r = row.result
        if (
          q &&
          ![row.id, row.info.type, row.info.server, r?.exitIp, regions(r)].join(' ').toLowerCase().includes(q)
        )
          return false
        if (this.country && !r?.siteRegions?.includes(this.country)) return false
        if (this.site && !r?.siteResults.some((s) => s.id === this.site && s.status === 'available'))
          return false
        if (this.filter === 'ai') return !!r && unlocked(r, this.keys)
        if (this.filter === 'ok') return !!r && baseline(r)
        if (this.filter === 'multi') return !!r?.multiRegion
        return true
      })
    if (this.sort && !this.busy) {
      const key = this.sort
      if (this.sites.some((site) => site.id === key)) {
        const desc = this.desc
        return list
          .map((row) => ({ row, check: row.result?.siteResults.find((site) => site.id === key) }))
          .sort((a, b) => compareSiteChecks(a.check, b.check, desc))
          .map(({ row }) => row)
      }
      const val = (row: Row) => {
        const r = row.result
        switch (key) {
          case 'name':
            return row.id
          case 'type':
            return row.info.type
          case 'country':
            return regions(r)
          case 'down':
            return r?.downloadSpeed || 0
          case 'up':
            return r?.uploadSpeed || 0
          case 'delay':
            return r?.latencyMs || 0
          default:
            return ''
        }
      }
      return [...list].sort((a, b) => {
        const x = val(a),
          y = val(b)
        if (!x || !y) return Number(!x) - Number(!y)
        return (
          (this.desc ? -1 : 1) *
          (typeof x === 'number' ? x - Number(y) : x.localeCompare(String(y), 'zh', { numeric: true }))
        )
      })
    }
    return list
  })
  targets = $derived.by(() =>
    this.busy
      ? []
      : this.visible.filter((r) => r.stage === 'done' && (!this.selected.size || this.selected.has(r.id))),
  )
  best = $derived.by(() => {
    if (this.busy) return
    let best: Result | undefined
    for (const row of this.rows) {
      const r = row.result
      if (!r || row.stage !== 'done' || !baseline(r)) continue
      if (
        !best ||
        Number(unlocked(r, this.keys)) > Number(unlocked(best, this.keys)) ||
        (unlocked(r, this.keys) === unlocked(best, this.keys) && r.latencyMs < best.latencyMs)
      )
        best = r
    }
    return best
  })
  clearFilters() {
    this.search = this.site = this.country = ''
    this.filter = 'all'
  }
  order(key: string) {
    if (this.sort === key) this.desc = !this.desc
    else {
      this.sort = key
      this.desc = ['up', 'down'].includes(key)
    }
  }
  toggle(row: Row, shift: boolean) {
    const select = !this.selected.has(row.id)
    const anchor = this.visible.findIndex((r) => r.id === this.selectionAnchor)
    const i = this.visible.indexOf(row)
    for (const r of shift && anchor >= 0
      ? this.visible.slice(Math.min(anchor, i), Math.max(anchor, i) + 1)
      : [row]) {
      if (select) this.selected.add(r.id)
      else this.selected.delete(r.id)
    }
    this.selectionAnchor = row.id
  }
  selectAll(on: boolean) {
    for (const r of this.visible)
      if (on) this.selected.add(r.id)
      else this.selected.delete(r.id)
  }
  show(row: Row) {
    this.detail = row
    this.dialog = 'details'
  }
  private replace(rows: Row[]) {
    this.rows = rows
    this.index = new Map(rows.map((r) => [r.id, r]))
    this.selected.clear()
    this.selectionAnchor = ''
    this.clearFilters()
    this.sort = ''
    this.metrics = new Metrics()
  }
  recompute() {
    const m = new Metrics()
    for (const row of this.rows) if (row.stage === 'done' && row.result) m.change(row.result, this.keys, 1)
    this.metrics = m
  }
  receive = (e: Progress) => {
    if (!this.job || e.ID !== this.job) return
    if (e.Nodes && this.loading) {
      this.loading = false
      this.status = this.retest ? '复测中' : '测速中'
      if (!this.retest) {
        this.replace(e.Nodes.map((n) => new Row(n)))
        this.historyView = false
        this.source = this.prefs.configInput
        this.runID = this.job
      } else
        for (const n of e.Nodes) {
          const row = this.index.get(n.name)
          if (row) {
            row.prior = row.result
            row.stage = 'queued'
          }
        }
      if (!this.retest || rank(this.prefs.mode) > rank(this.mode)) this.mode = this.prefs.mode
      const active = this.prefs.sites.filter((s) => s.enabled)
      this.sites = this.retest
        ? [...new Map([...this.sites, ...active].map((s) => [s.id, s])).values()]
        : active
      this.recompute()
    }
    if (!e.Updates) return
    const m = this.metrics.copy()
    for (const { Stage, Node } of e.Updates) {
      const row = this.index.get(Node.proxyName)
      if (!row) continue
      if (row.stage === 'done' && row.result) m.change(row.result, this.keys, -1)
      row.stage = Stage
      if (Stage !== 'latency' && (!this.retest || Stage === 'done')) row.result = Node
      if (Stage === 'done') m.change(Node, this.keys, 1)
    }
    this.metrics = m
  }
  private begin() {
    this.job = crypto.randomUUID()
    this.error = ''
    this.dialog = null
    this.loading = true
    this.status = '解析配置中'
    this.busy = true
    return this.job
  }
  private finish() {
    this.job = ''
    this.busy = this.stopping = this.loading = this.retest = false
    this.frozen = null
  }
  async stop() {
    if (!this.job || this.stopping) return
    this.stopping = true
    this.status = '正在停止'
    try {
      await api!.Stop(this.job)
    } catch (e) {
      this.stopping = false
      this.fail(e)
    }
  }
  async inspect() {
    if (this.busy || !api) return
    const id = this.begin()
    try {
      this.preview = await api.Inspect(id, this.prefs)
      if (!this.stopping) this.dialog = 'preview'
    } catch (e) {
      if (!this.stopping) this.fail(e)
    } finally {
      this.status = '就绪'
      this.finish()
    }
  }
  retry() {
    if (this.targets.length > 20) {
      this.dialog = 'confirm'
      return
    }
    void this.run(true)
  }
  async run(retest = false, names?: string[]) {
    if (this.busy || !api || !this.ready) return
    if (!this.prefs.configInput.trim()) {
      this.dialog = 'sources'
      return
    }
    if (retest && !names) names = this.targets.map((r) => r.id)
    if (names && !names.length) return
    if (retest && this.source !== this.prefs.configInput) {
      this.dialog = null
      this.error = '配置源已改变，请重新开始测速。'
      return
    }
    if (retest) {
      this.frozen = this.visible
      this.retest = true
    }
    const id = this.begin()
    const start = Date.now()
    this.time = 0
    const clock = setInterval(() => {
      this.time = Date.now() - start
    }, 250)
    const input = this.prefs.configInput.trim()
    if (!input.includes('\n') && input.length <= 2048)
      this.prefs.recent = [...new Set([input, ...this.prefs.recent])].slice(0, 8)
    try {
      const report = await api.Run(id, { ...this.prefs, targetNames: names }, retest)
      if (this.loading && report.Nodes) this.receive({ ID: id, Nodes: report.Nodes, Updates: null })
      this.status = report.Cancelled ? '已停止' : '已完成'
      if (!this.loading) {
        for (const r of report.Results ?? []) {
          const row = this.index.get(r.proxyName)
          if (row) {
            if (row.stage !== 'done') row.result = r
            row.stage = 'done'
            row.info = resultInfo(r)
          }
        }
      }
    } catch (e) {
      this.status = this.stopping ? '已停止' : '启动失败'
      if (!this.stopping) this.fail(e)
    } finally {
      clearInterval(clock)
      this.time = Date.now() - start
      if (!this.loading) {
        for (const row of this.rows) {
          if (row.stage !== 'done') {
            if (row.prior) {
              row.result = row.prior
              row.stage = 'done'
            } else row.stage = 'stopped'
          }
          row.prior = undefined
        }
        this.recompute()
        const results = this.rows.filter((r) => r.stage === 'done').map((r) => r.result!)
        if (results.length)
          void api
            .Remember({
              ID: this.runID,
              Time: Date.now(),
              Mode: this.mode,
              Sites: this.sites,
              Results: results,
            })
            .catch(this.fail)
      }
      this.finish()
    }
  }
  async list() {
    try {
      this.history = await api!.ListHistory()
      this.dialog = 'history'
    } catch (e) {
      this.fail(e)
    }
  }
  async recall(id: string) {
    try {
      const h = await api!.Recall(id)
      this.replace(
        h.Results.map((r) => {
          const row = new Row(resultInfo(r))
          row.result = r
          row.stage = 'done'
          return row
        }),
      )
      this.mode = h.Mode
      this.sites = h.Sites ?? []
      this.historyView = true
      this.dialog = null
      this.time = 0
      this.status = '历史记录'
      this.recompute()
    } catch (e) {
      this.fail(e)
    }
  }
  async exportData(type: string, rename: boolean, only: boolean) {
    const rows = this.targets.filter((row) => !only || reachable(row.result!))
    if (!rows.length) {
      this.toast('没有符合条件的节点')
      return
    }
    try {
      const msg =
        type === 'csv'
          ? await api!.CSV(
              csv(
                rows.map((r) => r.result!),
                this.sites,
              ),
            )
          : await api!.Export({
              selectedNames: rows.map((r) => r.id),
              templateMode: type,
              rename,
              reachableOnly: only,
            })
      if (msg) {
        this.toast(type === 'csv' ? '已保存 CSV 报告' : msg)
        this.dialog = null
      }
    } catch (e) {
      this.fail(e)
    }
  }
}
