import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import {
  applyJobSnapshot,
  buildDatedExportFilename,
  buildResultsCsv,
  canStartNewJob,
  classifyLatencyBadge,
  classifySiteBadge,
  classifyTransferFailure,
  compareSemver,
  computeSummaryStats,
  filterResultsForExportScope,
  formatEtaText,
  formatSpeedBps,
  hasAnyReachableSignal,
  maskConfigSourceLabel,
  matchesQuickFilter,
  mergeResultModes,
  mergeRetestResult,
  parseSseChunks,
  pickRecommendedNode,
  sanitizeResultsForHistory,
  sortResultsList,
  summarizePreviewProxies,
  upsertResultItem,
} from '../renderer/state.js';

const require = createRequire(import.meta.url);
const { parseClashVergeProfilesIndex } = require('../profiles.cjs');

test('classifySiteBadge returns semantic status and text', () => {
  assert.deepEqual(classifySiteBadge({ status: 'available', latency_ms: 145 }), {
    tone: 'ok',
    symbol: '✓',
    text: '145ms',
  });
  assert.deepEqual(classifySiteBadge({ status: 'blocked', status_code: 403 }), {
    tone: 'warn',
    symbol: '✕',
    text: '403',
  });
  assert.deepEqual(classifySiteBadge({ status: 'error', detail: '连接超时' }), {
    tone: 'err',
    symbol: '!',
    text: '连接超时',
  });
});

test('matchesQuickFilter handles search text and AI site filters', () => {
  const sample = {
    proxyName: 'AWS日本08',
    proxyType: 'Vless',
    server: '1.2.3.4',
    latencyMs: 140,
    packetLoss: 0,
    siteResults: [
      { id: 'google', status: 'available', latency_ms: 140 },
      { id: 'chatgpt', status: 'available', latency_ms: 210 },
      { id: 'gemini', status: 'available', latency_ms: 190 },
      { id: 'claude', status: 'blocked', status_code: 403 },
    ],
  };

  assert.equal(matchesQuickFilter(sample, 'all', '日本'), true);
  assert.equal(matchesQuickFilter(sample, 'all', '新加坡'), false);
  assert.equal(matchesQuickFilter(sample, 'site:chatgpt', ''), true);
  assert.equal(matchesQuickFilter(sample, 'site:claude', ''), false);
  assert.equal(matchesQuickFilter(sample, 'ai_all', ''), false);

  sample.siteResults[3].status = 'available';
  assert.equal(matchesQuickFilter(sample, 'ai_all', ''), true);
});

test('sortResultsList puts failed latencies last and sorts download descending', () => {
  const items = [
    { proxyName: 'timeout-node', latencyMs: 0, downloadSpeed: 0 },
    { proxyName: 'slow-node', latencyMs: 320, downloadSpeed: 2 * 1024 * 1024 },
    { proxyName: 'fast-node', latencyMs: 120, downloadSpeed: 15 * 1024 * 1024 },
  ];

  const byLatency = sortResultsList(items, 'latency', 'asc');
  assert.deepEqual(
    byLatency.map((x) => x.proxyName),
    ['fast-node', 'slow-node', 'timeout-node']
  );

  const byDownload = sortResultsList(items, 'download', 'desc');
  assert.deepEqual(
    byDownload.map((x) => x.proxyName),
    ['fast-node', 'slow-node', 'timeout-node']
  );
});

test('computeSummaryStats and formatSpeedBps compute accurate summaries', () => {
  const sites = [
    { id: 'chatgpt', enabled: true },
    { id: 'gemini', enabled: true },
    { id: 'claude', enabled: true },
  ];
  const results = [
    {
      latencyMs: 100,
      packetLoss: 0,
      downloadSpeed: 10 * 1024 * 1024,
      siteResults: [
        { id: 'chatgpt', status: 'available' },
        { id: 'gemini', status: 'available' },
        { id: 'claude', status: 'available' },
      ],
    },
    {
      latencyMs: 200,
      packetLoss: 0,
      downloadSpeed: 5 * 1024 * 1024,
      siteResults: [
        { id: 'chatgpt', status: 'blocked' },
        { id: 'gemini', status: 'available' },
        { id: 'claude', status: 'available' },
      ],
    },
  ];

  const stats = computeSummaryStats(results, sites);
  assert.equal(stats.total, 2);
  assert.equal(stats.reachableCount, 2);
  assert.equal(stats.avgLatency, 150);
  assert.equal(stats.aiUnlockedCount, 1);
  assert.equal(formatSpeedBps(stats.maxDownload), '10.00 MB/s');
});

test('classifyTransferFailure explains Cloudflare 403 upload failures clearly', () => {
  const cf403 = classifyTransferFailure(
    'upload response from https://speed.cloudflare.com/__up returned 403 Forbidden, spent 120ms',
    'upload'
  );
  assert.equal(cf403.tone, 'warn');
  assert.equal(cf403.badgeText, '403 拦截');
  assert.match(cf403.hint, /Cloudflare/);
  assert.match(cf403.hint, /403/);

  const timeoutErr = classifyTransferFailure('upload request failed: context deadline exceeded', 'upload');
  assert.equal(timeoutErr.tone, 'err');
  assert.equal(timeoutErr.badgeText, '超时');
});

test('canStartNewJob prevents duplicate start while starting or running', () => {
  assert.equal(canStartNewJob('idle'), true);
  assert.equal(canStartNewJob('completed'), true);
  assert.equal(canStartNewJob('cancelled'), true);
  assert.equal(canStartNewJob('starting'), false);
  assert.equal(canStartNewJob('running'), false);
});

test('parseSseChunks parses multi-frame chunks, heartbeats, and trailing fragments', () => {
  const chunk1 = ': ping\n\nevent: result\ndata: {"completed":1,"result":{"proxyName":"n1"}}\n\nevent: do';
  const parsed1 = parseSseChunks(chunk1);
  assert.equal(parsed1.events.length, 1);
  assert.equal(parsed1.events[0].event, 'result');
  assert.equal(parsed1.events[0].data.completed, 1);

  const chunk2 = `${parsed1.rest}ne\r\ndata: {"status":"completed","completed":1}\r\n\r\n`;
  const parsed2 = parseSseChunks(chunk2);
  assert.equal(parsed2.events.length, 1);
  assert.equal(parsed2.events[0].event, 'done');
  assert.equal(parsed2.events[0].data.status, 'completed');
  assert.equal(parsed2.rest, '');
});

test('applyJobSnapshot reconciles backend results and terminal status cleanly', () => {
  const state = {
    jobStatus: 'running',
    results: [{ proxyName: 'a' }],
    completedCount: 1,
    totalCount: 2,
    elapsedMs: 100,
  };
  applyJobSnapshot(state, {
    status: 'completed',
    completed: 2,
    total: 2,
    elapsedMs: 950,
    results: [{ proxyName: 'a' }, { proxyName: 'b' }, { proxyName: 'b' }],
  });
  assert.equal(state.jobStatus, 'completed');
  assert.equal(state.results.length, 2);
  assert.equal(state.completedCount, 2);
  assert.equal(state.elapsedMs, 950);
});

test('upsertResultItem, transfer_ok filter, maskConfigSourceLabel, summarizePreviewProxies, and buildResultsCsv work cleanly', () => {
  const initial = [{ proxyName: 'n1', latencyMs: 100, packetLoss: 0, downloadSpeed: 1024 * 1024, uploadSpeed: 0, uploadError: '403' }];
  const updated = upsertResultItem(initial, { proxyName: 'n1', latencyMs: 90, packetLoss: 0, downloadSpeed: 2 * 1024 * 1024, uploadSpeed: 1024 * 1024 });
  assert.equal(updated.length, 1);
  assert.equal(updated[0].latencyMs, 90);

  const appended = upsertResultItem(updated, { proxyName: 'n2', latencyMs: 50, packetLoss: 0, downloadSpeed: 3 * 1024 * 1024, uploadError: 'timeout' });
  assert.equal(appended.length, 2);

  assert.equal(matchesQuickFilter(appended[0], 'transfer_ok', '', 'full'), true);
  assert.equal(matchesQuickFilter(appended[1], 'transfer_ok', '', 'full'), false);
  assert.equal(matchesQuickFilter(appended[1], 'transfer_ok', '', 'download'), true);

  assert.equal(maskConfigSourceLabel('https://user:pass@sub.example.com/api/v1?token=secret'), 'https://sub.example.com/api/v1?...');
  assert.equal(maskConfigSourceLabel('C:\\Users\\ren\\profiles\\abc.yaml'), 'abc.yaml');

  const summary = summarizePreviewProxies([
    { name: 'a', type: 'Vless' },
    { name: 'b', type: 'Vless' },
    { name: 'c', type: 'Shadowsocks' },
  ]);
  assert.equal(summary.total, 3);
  assert.deepEqual(summary.byType, [
    { type: 'Vless', count: 2 },
    { type: 'Shadowsocks', count: 1 },
  ]);

  const csv = buildResultsCsv(
    [
      {
        proxyName: 'JP, 01',
        proxyType: 'Vless',
        server: '1.1.1.1',
        port: '443',
        latencyMs: 120,
        jitterMs: 5,
        packetLoss: 0,
        siteResults: [{ id: 'google', detail: '可达', latency_ms: 140 }],
        downloadSpeed: 10 * 1024 * 1024,
        uploadSpeed: 2 * 1024 * 1024,
      },
    ],
    [{ id: 'google', name: 'Google' }],
    'full'
  );
  assert.ok(csv.startsWith('\uFEFF'));
  assert.ok(csv.includes('"JP, 01"'));
  assert.ok(csv.includes('10.00'));
  assert.ok(csv.includes('2.00'));
});

test('maskConfigSourceLabel masks long URL path tokens cleanly', () => {
  assert.equal(
    maskConfigSourceLabel('https://user:pass@sub.example.com/api/v1/verylongsubtoken123456/clash?token=abc'),
    'https://sub.example.com/api/v1/***/clash?...'
  );
  assert.equal(
    maskConfigSourceLabel('https://sub.example.com/short/path'),
    'https://sub.example.com/short/path'
  );
});

test('sanitizeResultsForHistory strips proxyConfig while preserving node metrics', () => {
  const sanitized = sanitizeResultsForHistory([
    {
      proxyName: 'JP-01',
      proxyType: 'Vless',
      latencyMs: 120,
      downloadSpeed: 1024,
      proxyConfig: { name: 'JP-01', uuid: 'secret-uuid', server: '1.1.1.1' },
    },
  ]);
  assert.equal(sanitized.length, 1);
  assert.equal(sanitized[0].proxyName, 'JP-01');
  assert.equal(sanitized[0].latencyMs, 120);
  assert.equal('proxyConfig' in sanitized[0], false);
});

test('buildResultsCsv neutralizes spreadsheet formula injection prefixes', () => {
  const csv = buildResultsCsv(
    [
      { proxyName: '=HYPERLINK("http://evil")', proxyType: 'Vless', server: '+1.2.3.4', port: '443', latencyMs: 10, packetLoss: 0 },
      { proxyName: '-SUM(1,2)', proxyType: 'Trojan', server: '@cmd', port: '443', latencyMs: 20, packetLoss: 0 },
    ],
    [],
    'fast'
  );
  assert.ok(csv.includes("'=HYPERLINK"));
  assert.ok(csv.includes("'+1.2.3.4"));
  assert.ok(csv.includes("'-SUM(1,2)"));
  assert.ok(csv.includes("'@cmd"));
});

test('buildDatedExportFilename and formatEtaText format expected strings', () => {
  const fixedDate = new Date(2026, 11, 1);
  const fullName = buildDatedExportFilename('clash-speedtest', 'full', 'yaml', fixedDate);
  const csvName = buildDatedExportFilename('clash-speedtest', 'fast', 'csv', fixedDate);
  assert.equal(fullName, 'clash-speedtest-20261201-full.yaml');
  assert.equal(csvName, 'clash-speedtest-20261201-fast.csv');

  assert.equal(formatEtaText(500, 1, 10), '');
  assert.equal(formatEtaText(5000, 1, 10), '');
  assert.equal(formatEtaText(10000, 10, 10), '');
  assert.equal(formatEtaText(10000, 5, 10), '预计剩余 ~10s');
  assert.equal(formatEtaText(70000, 5, 10), '预计剩余 ~1m10s');
});

test('parseClashVergeProfilesIndex keeps remote/local profiles, skips merge/script, and uses uid fallback', () => {
  const sampleYaml = [
    'current: u1',
    'items:',
    '  - uid: u1',
    '    type: "remote"',
    '    name: \'Airport Main\'',
    '    file: custom-main.yaml',
    '    url: https://secret.example.com/sub?token=xyz',
    '  - uid: u2',
    '    type: local',
    '    name: Local Backup',
    '  - uid: m1',
    '    type: merge',
    '    name: Global Merge',
    '    file: merge.yaml',
    '  - uid: s1',
    '    type: script',
    '    name: JS Hook',
    '    file: script.js',
  ].join('\n');

  const items = parseClashVergeProfilesIndex(sampleYaml);
  assert.equal(items.length, 2);
  assert.deepEqual(items[0], {
    uid: 'u1',
    type: 'remote',
    name: 'Airport Main',
    file: 'custom-main.yaml',
    updatedMs: 0,
  });
  assert.deepEqual(items[1], {
    uid: 'u2',
    type: 'local',
    name: 'Local Backup',
    file: 'u2.yaml',
    updatedMs: 0,
  });
});

test('classifyLatencyBadge and hasAnyReachableSignal separate baseline status from site checks', () => {
  assert.deepEqual(classifyLatencyBadge({ latencyMs: 125, packetLoss: 0 }), {
    tone: 'ok',
    text: '125ms',
    title: '',
  });
  assert.deepEqual(classifyLatencyBadge({ latencyMs: 380, packetLoss: 0 }), {
    tone: 'warn',
    text: '380ms',
    title: '',
  });
  assert.deepEqual(classifyLatencyBadge({ latencyMs: 850, packetLoss: 0 }), {
    tone: 'slow',
    text: '850ms',
    title: '',
  });
  const blockedBaseline = classifyLatencyBadge({ latencyMs: 0, packetLoss: 100, latencyStatusCode: 403, latencyError: 'HTTP 403 Forbidden' });
  assert.equal(blockedBaseline.tone, 'warn');
  assert.equal(blockedBaseline.text, '✕ 403');

  const timeoutBaseline = classifyLatencyBadge({ latencyMs: 0, packetLoss: 100, latencyStatusCode: 0, latencyError: '连接超时' });
  assert.equal(timeoutBaseline.tone, 'err');
  assert.equal(timeoutBaseline.text, '基准超时');

  const siteOnlyNode = {
    proxyName: 'site-only',
    latencyMs: 0,
    packetLoss: 100,
    siteResults: [{ id: 'google', status: 'available', latency_ms: 90 }],
  };
  assert.equal(hasAnyReachableSignal(siteOnlyNode), true);
  assert.equal(matchesQuickFilter(siteOnlyNode, 'reachable', '', 'fast'), true);
  const stats = computeSummaryStats([siteOnlyNode], [{ id: 'google', enabled: true }]);
  assert.equal(stats.reachableCount, 1);
  assert.equal(stats.avgLatency, 0);
});

test('filterResultsForExportScope preserves selected nodes even when hidden by UI filters', () => {
  const results = [
    { proxyName: 'HK-01', latencyMs: 120, packetLoss: 0 },
    { proxyName: 'JP-02', latencyMs: 90, packetLoss: 0 },
    { proxyName: 'US-Dead', latencyMs: 0, packetLoss: 100, siteResults: [] },
  ];
  const exported = filterResultsForExportScope(results, ['HK-01', 'JP-02', 'US-Dead'], 'latency', 'asc', false);
  assert.deepEqual(
    exported.map((r) => r.proxyName),
    ['JP-02', 'HK-01', 'US-Dead']
  );

  const reachableOnly = filterResultsForExportScope(results, ['HK-01', 'JP-02', 'US-Dead'], 'latency', 'asc', true);
  assert.deepEqual(
    reachableOnly.map((r) => r.proxyName),
    ['JP-02', 'HK-01']
  );
});

test('mergeResultModes and mergeRetestResult preserve higher-tier transfer metrics across mode changes', () => {
  assert.equal(mergeResultModes('full', 'fast'), 'full');
  assert.equal(mergeResultModes('fast', 'download'), 'download');

  const priorFull = {
    proxyName: 'JP-01',
    latencyMs: 150,
    packetLoss: 0,
    downloadSpeed: 8 * 1024 * 1024,
    downloadSize: 20 * 1024 * 1024,
    downloadTimeMs: 2500,
    uploadSpeed: 3 * 1024 * 1024,
    uploadSize: 10 * 1024 * 1024,
    uploadTimeMs: 3200,
    siteResults: [{ id: 'google', status: 'available', latency_ms: 150 }],
    lastTestedAt: 1000,
  };

  const afterFastRetest = mergeRetestResult(
    priorFull,
    {
      proxyName: 'JP-01',
      latencyMs: 95,
      packetLoss: 0,
      downloadSpeed: 0,
      uploadSpeed: 0,
      siteResults: [{ id: 'google', status: 'available', latency_ms: 95 }],
    },
    'fast',
    2000
  );
  assert.equal(afterFastRetest.latencyMs, 95);
  assert.equal(afterFastRetest.downloadSpeed, 8 * 1024 * 1024);
  assert.equal(afterFastRetest.downloadMeasuredAt, 1000);
  assert.equal(afterFastRetest.uploadSpeed, 3 * 1024 * 1024);
  assert.equal(afterFastRetest.uploadMeasuredAt, 1000);
  assert.equal(afterFastRetest.lastTestedAt, 2000);
  assert.equal(afterFastRetest.lastTestedMode, 'fast');

  const afterDownloadRetest = mergeRetestResult(
    afterFastRetest,
    {
      proxyName: 'JP-01',
      latencyMs: 90,
      packetLoss: 0,
      downloadSpeed: 12 * 1024 * 1024,
      uploadSpeed: 0,
      siteResults: [{ id: 'google', status: 'available', latency_ms: 90 }],
    },
    'download',
    3000
  );
  assert.equal(afterDownloadRetest.downloadSpeed, 12 * 1024 * 1024);
  assert.equal(afterDownloadRetest.downloadMeasuredAt, 3000);
  assert.equal(afterDownloadRetest.uploadSpeed, 3 * 1024 * 1024);
  assert.equal(afterDownloadRetest.uploadMeasuredAt, 1000);
});

test('classifySiteBadge supports full, latency, and region display modes', () => {
  const sample = { status: 'available', region: 'JP', latency_ms: 120 };
  assert.equal(classifySiteBadge(sample, 'full').text, 'JP · 120ms');
  assert.equal(classifySiteBadge(sample, 'latency').text, '120ms');
  assert.equal(classifySiteBadge(sample, 'region').text, 'JP');

  const blocked = { status: 'blocked', region: 'CN', status_code: 200 };
  assert.equal(classifySiteBadge(blocked, 'full').text, 'CN · 200');
  assert.equal(classifySiteBadge(blocked, 'latency').text, '200');
  assert.equal(classifySiteBadge(blocked, 'region').text, 'CN');
});

test('sortResultsList sorts by region with empty regions last', () => {
  const items = [
    { proxyName: 'none', siteRegions: [] },
    { proxyName: 'us-node', siteRegions: ['US'] },
    { proxyName: 'jp-node', siteRegions: ['JP'] },
  ];
  const sorted = sortResultsList(items, 'region', 'asc');
  assert.deepEqual(
    sorted.map((x) => x.proxyName),
    ['jp-node', 'us-node', 'none']
  );
});

test('pickRecommendedNode prefers AI-unlocked lowest latency node and falls back to reachable node', () => {
  const sites = [
    { id: 'chatgpt', enabled: true },
    { id: 'gemini', enabled: true },
    { id: 'claude', enabled: true },
  ];
  const results = [
    {
      proxyName: 'fast-no-ai',
      latencyMs: 50,
      packetLoss: 0,
      siteResults: [
        { id: 'chatgpt', status: 'available' },
        { id: 'gemini', status: 'blocked' },
        { id: 'claude', status: 'available' },
      ],
    },
    {
      proxyName: 'ai-ok-slow',
      latencyMs: 280,
      packetLoss: 0,
      siteResults: [
        { id: 'chatgpt', status: 'available' },
        { id: 'gemini', status: 'available' },
        { id: 'claude', status: 'available' },
      ],
    },
    {
      proxyName: 'ai-ok-fast',
      latencyMs: 130,
      packetLoss: 0,
      siteResults: [
        { id: 'chatgpt', status: 'available' },
        { id: 'gemini', status: 'available' },
        { id: 'claude', status: 'available' },
      ],
    },
  ];

  const rec = pickRecommendedNode(results, sites);
  assert.equal(rec.result.proxyName, 'ai-ok-fast');
  assert.match(rec.reason, /AI 全解锁/);

  const fallback = pickRecommendedNode(results, []);
  assert.equal(fallback.result.proxyName, 'fast-no-ai');
  assert.match(fallback.reason, /延迟最低/);
});

test('buildResultsCsv includes exitIp, regions, multiRegion, and per-site region columns', () => {
  const csv = buildResultsCsv(
    [
      {
        proxyName: 'JP-01',
        proxyType: 'Vless',
        server: '1.2.3.4',
        port: '443',
        exitIp: '54.150.73.59',
        siteRegions: ['JP', 'SG'],
        multiRegion: true,
        latencyMs: 110,
        jitterMs: 4,
        packetLoss: 0,
        siteResults: [{ id: 'chatgpt', detail: '可用', region: 'JP', latency_ms: 180 }],
      },
    ],
    [{ id: 'chatgpt', name: 'ChatGPT' }],
    'fast'
  );
  assert.ok(csv.includes('出口IP'));
  assert.ok(csv.includes('识别国家'));
  assert.ok(csv.includes('多国分流'));
  assert.ok(csv.includes('54.150.73.59'));
  assert.ok(csv.includes('JP/SG'));
  assert.ok(csv.includes('ChatGPT国家'));
});

test('compareSemver compares versions with optional v prefix and numeric segments', () => {
  assert.equal(compareSemver('1.0.0', '1.0.0'), 0);
  assert.equal(compareSemver('1.0.0', 'v1.1.0'), 1);
  assert.equal(compareSemver('1.2.0', 'v1.10.0'), 1);
  assert.equal(compareSemver('1.2.0', '1.1.9'), -1);
  assert.equal(compareSemver('1.0.0', '1.0.0-beta.1'), 0);
});
