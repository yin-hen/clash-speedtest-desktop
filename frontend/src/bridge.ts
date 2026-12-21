declare const __VERSION__: string
export const version = __VERSION__
export type Mode = 'fast' | 'download' | 'full'
export type Site = {
  id: string
  name: string
  url: string
  method: string
  enabled: boolean
  rule?: string
  builtin?: boolean
  description?: string
}
export type Check = {
  id: string
  name: string
  status: string
  status_code: number
  latency_ms: number
  region?: string
  detail: string
  error?: string
}
export type Summary = { name: string; type: string; server: string; port: string }
export interface Result {
  proxyName: string
  proxyType: string
  server: string
  port: string
  exitIp?: string
  exitRegion?: string
  siteRegions?: string[]
  multiRegion?: boolean
  latencyMs: number
  jitterMs: number
  packetLoss: number
  latencyError?: string
  latencyStatusCode?: number
  downloadSpeed: number
  uploadSpeed: number
  downloadError?: string
  uploadError?: string
  siteResults: Check[]
}
export type Stage =
  | 'queued'
  | 'latency'
  | 'sample'
  | 'measured'
  | 'sites'
  | 'checked'
  | 'download'
  | 'downloaded'
  | 'upload'
  | 'done'
  | 'stopped'
export type Update = { Stage: Stage; Node: Result }
export type Progress = { ID: string; Nodes: Summary[] | null; Updates: Update[] | null }
export type Entry = { ID: string; Time: number; Mode: Mode; Count: number }
export type Run = Omit<Entry, 'Count'> & { Results: Result[]; Sites: Site[] }
export type Release = { tag_name: string; body: string }
export type Source = { configInput: string; userAgent: string; filterRegex: string; blockKeywords: string }
export interface Request extends Source {
  mode: Mode
  nodeConcurrent: number
  maxLatencyMs: number
  timeoutSec: number
  uploadTimeoutSec: number
  downloadSizeMb: number
  uploadSizeMb: number
  serverUrl: string
  uploadUrl: string
  sites: Site[]
  targetNames?: string[]
}
export interface Preferences extends Request {
  theme: 'auto' | 'light' | 'dark'
  cell: 'all' | 'region' | 'delay'
  recent: string[]
  autoCheck: boolean
  skip: string
}
export function defaults(): Preferences {
  return {
    configInput: '',
    userAgent: '',
    mode: 'fast',
    nodeConcurrent: 12,
    maxLatencyMs: 4000,
    timeoutSec: 5,
    uploadTimeoutSec: 15,
    downloadSizeMb: 20,
    uploadSizeMb: 10,
    serverUrl: '',
    uploadUrl: '',
    sites: [],
    filterRegex: '',
    blockKeywords: '剩余|到期|官网|重置|流量|过期',
    theme: 'auto',
    cell: 'all',
    recent: [],
    autoCheck: true,
    skip: '',
  }
}
export interface Bridge {
  Defaults(): Promise<Site[]>
  Preferences(): Promise<string>
  SavePreferences(value: string): Promise<void>
  Profiles(): Promise<{ Name: string; Path: string }[]>
  Pick(): Promise<string>
  PickMigration(): Promise<string>
  Run(
    id: string,
    req: Request,
    retest: boolean,
  ): Promise<{ Cancelled: boolean; Nodes: Summary[] | null; Results: Result[] | null }>
  Stop(id: string): Promise<void>
  Inspect(id: string, req: Source): Promise<Summary[]>
  ListHistory(): Promise<Entry[]>
  Remember(run: Run): Promise<void>
  Recall(id: string): Promise<Run>
  Forget(id: string): Promise<void>
  Export(options: {
    selectedNames: string[]
    templateMode: string
    rename: boolean
    reachableOnly: boolean
  }): Promise<string>
  CSV(data: string): Promise<string>
  CheckUpdate(): Promise<Release>
  OpenRelease(): Promise<void>
  OpenIP(ip: string): Promise<void>
}
declare global {
  interface Window {
    go?: { main: { Desktop: Bridge } }
    runtime: {
      EventsOn(name: string, cb: (e: Progress) => void): () => void
      OnFileDrop(cb: (x: number, y: number, paths: string[]) => void, onlyTarget: boolean): void
      OnFileDropOff(): void
      WindowSetLightTheme(): void
      WindowSetDarkTheme(): void
      WindowSetSystemDefaultTheme(): void
      ClipboardSetText(text: string): Promise<boolean>
    }
  }
}
export const api = window.go?.main.Desktop
