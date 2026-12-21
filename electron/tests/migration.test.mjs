import test from 'node:test';
import assert from 'node:assert/strict';
import { buildMigration } from '../renderer/state.js';

test('migration includes only measurements and basic settings', () => {
  const site = { id: 'one', name: 'Site', url: 'PRIVATE', detail: 'PRIVATE' };
  const node = {
    proxyName: 'example', latencyMs: 80, proxyConfig: { password: 'PRIVATE' },
    server: 'PRIVATE', siteResults: [site], latencyError: 'PRIVATE',
  };
  const data = buildMigration([{ timestamp: 42, mode: 'fast', sites: [site],
    sourceLabel: 'PRIVATE', results: [node] }], { theme: 'dark', configInput: 'PRIVATE' });
  assert.ok(!JSON.stringify(data).includes('PRIVATE'));
  assert.equal(data.history[0].Results[0].latencyMs, 80);
  assert.equal(data.preferences.theme, 'dark');
});
