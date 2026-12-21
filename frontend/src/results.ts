import type { Check, Result, Site, Stage } from './bridge.ts'
export const stages: Record<Stage, string> = {
  queued: '排队中',
  latency: '测延迟',
  sample: '采样中',
  measured: '等待检测',
  sites: '检测中',
  checked: '等待下载',
  download: '下载中',
  downloaded: '等待上传',
  upload: '上传中',
  done: '完成',
  stopped: '已停止',
}
export const aiKeys = (sites: Site[]) =>
  sites.filter((s) => s.enabled && ['chatgpt', 'gemini', 'claude'].includes(s.id)).map((s) => s.id)
export const baseline = (r: Result) => r.latencyMs > 0 && r.packetLoss < 100
export const reachable = (r: Result) =>
  baseline(r) || r.siteResults.some((s) => ['available', 'blocked'].includes(s.status))
export const unlocked = (r: Result, keys: string[]) =>
  keys.length > 0 && keys.every((k) => r.siteResults.some((s) => s.id === k && s.status === 'available'))
function siteRank(check?: Check) {
  if (!check) return 3
  if (check.status === 'available') return 0
  if (check.status === 'blocked') return 1
  return 2
}
export function compareSiteChecks(a: Check | undefined, b: Check | undefined, desc: boolean) {
  // A fast rejection is still a rejection. Only reverse measured times within a group.
  const group = siteRank(a) - siteRank(b)
  if (group || !a || !b) return group
  const x = a.latency_ms
  const y = b.latency_ms
  if (!(x > 0 && y > 0)) return Number(y > 0) - Number(x > 0)
  return desc ? y - x : x - y
}
export function speed(n: number) {
  return n > 0 ? (n / 1048576).toFixed(2) + ' MB/s' : '—'
}
export function regions(r?: Result) {
  return r?.siteRegions?.join('/') || r?.exitRegion || ''
}
export function elapsed(ms: number) {
  return [Math.floor(ms / 60000), Math.floor(ms / 1000) % 60].map((n) => String(n).padStart(2, '0')).join(':')
}
export class Metrics {
  total = 0
  ok = 0
  ai = 0
  multi = 0
  sum = 0
  countries = new Map<string, number>()
  copy() {
    return Object.assign(new Metrics(), this, { countries: new Map(this.countries) })
  }
  change(r: Result, keys: string[], direction: 1 | -1) {
    this.total += direction
    for (const country of r.siteRegions ?? []) {
      const n = (this.countries.get(country) ?? 0) + direction
      if (n) this.countries.set(country, n)
      else this.countries.delete(country)
    }
    if (baseline(r)) {
      this.ok += direction
      this.sum += direction * r.latencyMs
    }
    if (r.multiRegion) this.multi += direction
    if (unlocked(r, keys)) this.ai += direction
  }
}
function field(value: unknown) {
  let s = String(value ?? '')
  if (/^[\s\uFEFF]*[=+@-]|^[\t\r\n]/.test(s)) s = "'" + s
  return '"' + s.replaceAll('"', '""') + '"'
}
export function csv(results: Result[], sites: Site[]) {
  const header = [
    '节点',
    '协议',
    '地址',
    '端口',
    '出口 IP',
    '识别地区',
    '多国分流',
    '延迟 (ms)',
    '抖动 (ms)',
    '丢包率 (%)',
    ...sites.flatMap((s) => [s.name, s.name + ' 地区', s.name + ' 延迟 (ms)']),
    '下载 (MB/s)',
    '下载备注',
    '上传 (MB/s)',
    '上传备注',
  ]
  const rows = results.map((r) => [
    r.proxyName,
    r.proxyType,
    r.server,
    r.port,
    r.exitIp,
    regions(r),
    r.multiRegion ? '是' : '否',
    r.latencyMs,
    r.jitterMs,
    r.packetLoss,
    ...sites.flatMap((site) => {
      const s = r.siteResults.find((v) => v.id === site.id)
      return [s?.detail || s?.status || '未测', s?.region, s?.latency_ms]
    }),
    r.downloadSpeed ? (r.downloadSpeed / 1048576).toFixed(2) : '',
    r.downloadError,
    r.uploadSpeed ? (r.uploadSpeed / 1048576).toFixed(2) : '',
    r.uploadError,
  ])
  return [header, ...rows].map((r) => r.map(field).join(',')).join('\r\n')
}
export function newer(current: string, tag: string) {
  const parse = (s: string) => s.replace(/^v/, '').split(/[.-]/)
  const a = parse(current),
    b = parse(tag)
  if (!/^v?\d+\.\d+\.\d+([-.][\w.]+)?$/.test(tag)) return false
  for (let i = 0; i < 3; i++) if (+a[i] !== +b[i]) return +b[i] > +a[i]
  if (!a[3] || !b[3]) return !!a[3] && !b[3]
  return b.slice(3).join('.').localeCompare(a.slice(3).join('.'), 'en', { numeric: true }) > 0
}
