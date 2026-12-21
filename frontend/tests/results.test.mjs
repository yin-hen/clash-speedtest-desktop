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

import { parseMigration } from '../src/migration.ts'
test('legacy import limits settings, preserves timestamps and rejects malformed results', () => {
  const data = {
    format: 'MihomoLens-v1',
    preferences: { configInput: 'excluded', theme: 'dark', nodeConcurrent: 93 },
    history: [
      {
        Time: 123,
        Mode: 'fast',
        Sites: [],
        Results: [
          {
            proxyName: 'demo',
            latencyMs: 10,
            jitterMs: 0,
            packetLoss: 0,
            downloadSpeed: 0,
            uploadSpeed: 0,
            siteResults: [],
          },
        ],
      },
    ],
  }
  const migrated = parseMigration(JSON.stringify(data))
  assert.deepEqual(migrated.preferences, { theme: 'dark' })
  assert.equal(migrated.history[0].ID, 'v1-123')
  data.history[0].Results.push(data.history[0].Results[0])
  assert.throws(() => parseMigration(JSON.stringify(data)))
})
