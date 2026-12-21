import test from 'node:test'
import assert from 'node:assert/strict'
import { Metrics, csv, newer } from '../src/results.ts'

test('incremental totals account for a replacement, failed baseline and partial availability', () => {
  const m = new Metrics()
  const r = { latencyMs: 80, packetLoss: 0, siteResults: [{ id: 'gemini', status: 'available' }] }
  m.change(r, ['gemini'], 1)
  assert.equal(m.ai, 1)
  m.change(r, ['gemini'], -1)
  m.change({ ...r, latencyMs: 0, packetLoss: 100 }, ['gemini', 'claude'], 1)
  assert.deepEqual([m.total, m.ok, m.ai, m.sum], [1, 0, 0, 0])
})
test('CSV escapes quotes and dangerous prefixes', () => {
  const data = csv([{ proxyName: ' =1,"x"', packetLoss: 0, siteResults: [] }], [])
  assert.ok(data.includes(`"' =1,""x"""`))
})
test('release checks respect prerelease status', () => {
  assert.equal(newer('2.0.0-alpha.1', 'v1.1.1'), false)
  assert.equal(newer('2.0.0-alpha.1', 'v2.0.0'), true)
  assert.equal(newer('2.0.0', 'v2.0.0-alpha.1'), false)
})
