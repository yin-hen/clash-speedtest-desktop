// Local computation only. Does not include rendering, the bridge, or network time.
import { computeSummaryStats } from '../../electron/renderer/state.js'
import { Metrics, aiKeys } from '../src/results.ts'
import assert from 'node:assert/strict'
const sites = ['google', 'chatgpt', 'gemini', 'claude', 'github'].map((id) => ({ id, enabled: true }))
const keys = aiKeys(sites)
const rows = Array.from({ length: 1000 }, (_, i) => ({
  proxyName: 'node-' + i,
  latencyMs: 80 + (i % 200),
  packetLoss: 0,
  exitRegion: 'JP',
  siteRegions: ['JP'],
  siteResults: sites.map(({ id }) => ({
    id,
    status: 'available',
    status_code: 200,
    region: 'JP',
    latency_ms: 90 + (i % 120),
  })),
}))
function run(count, incremental) {
  const results = []
  let metrics = new Metrics()
  let stats
  const start = performance.now()
  for (let i = 0; i < count; i++) {
    if (incremental) {
      if (i % 10 === 0) metrics = metrics.copy()
      metrics.change(rows[i], keys, 1)
    } else {
      results.push(rows[i])
      stats = computeSummaryStats(results, sites)
    }
  }
  const elapsed = performance.now() - start
  const output = incremental
    ? [metrics.total, Math.round(metrics.sum / metrics.ok), metrics.ai, metrics.multi]
    : [stats.total, stats.avgLatency, stats.aiUnlockedCount, stats.multiRegionCount]
  return { elapsed, output }
}
const median = (times) => times.sort((a, b) => a - b)[Math.floor(times.length / 2)].toFixed(2)
for (const n of [500, 1000]) {
  run(n, true)
  run(n, false)
  const before = [],
    after = []
  for (let i = 0; i < 5; i++) {
    const old = run(n, false),
      current = run(n, true)
    assert.deepEqual(current.output, old.output)
    before.push(old.elapsed)
    after.push(current.elapsed)
  }
  console.log(n, 'rows, median cumulative ms, full summary:', median(before), 'incremental:', median(after))
}
