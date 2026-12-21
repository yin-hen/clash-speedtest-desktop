// Local computation only. Does not include rendering, the bridge, or network time.
import { Metrics, aiKeys } from '../src/results.ts'
import assert from 'node:assert/strict'
const sites = ['google', 'chatgpt', 'gemini', 'claude', 'github'].map((id) => ({ id, enabled: true }))
const keys = aiKeys(sites)
const rows = Array.from({ length: 1000 }, (_, i) => ({
  proxyName: 'node-' + i,
  latencyMs: 80 + (i % 200),
  packetLoss: i % 11 === 0 ? 100 : 0,
  multiRegion: i % 3 === 0,
  exitRegion: 'JP',
  siteRegions: i % 3 === 0 ? ['JP', 'SG'] : ['JP'],
  siteResults: sites.map(({ id }) => ({
    id,
    status: id === 'gemini' && i % 5 === 0 ? 'blocked' : 'available',
    status_code: 200,
    region: id === 'chatgpt' && i % 3 === 0 ? 'SG' : 'JP',
    latency_ms: 90 + (i % 120),
  })),
}))
function run(count, incremental) {
  let metrics = new Metrics()
  const start = performance.now()
  for (let i = 0; i < count; i++) {
    if (incremental) {
      if (i % 10 === 0) metrics = metrics.copy()
      metrics.change(rows[i], keys, 1)
    } else {
      metrics = new Metrics()
      for (let j = 0; j <= i; j++) metrics.change(rows[j], keys, 1)
    }
  }
  return { elapsed: performance.now() - start, metrics }
}
const median = (times) => times.sort((a, b) => a - b)[Math.floor(times.length / 2)].toFixed(2)
for (const n of [500, 1000]) {
  run(n, true)
  run(n, false)
  const fullTimes = [],
    incrementalTimes = []
  for (let i = 0; i < 5; i++) {
    const full = run(n, false),
      current = run(n, true)
    assert.deepEqual(current.metrics, full.metrics)
    fullTimes.push(full.elapsed)
    incrementalTimes.push(current.elapsed)
  }
  console.log(n, 'rows, median cumulative ms, full:', median(fullTimes), 'incremental:', median(incrementalTimes))
}
