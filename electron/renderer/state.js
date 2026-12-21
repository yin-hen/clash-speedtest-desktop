export function formatLatencyMs(ms) {
  if (!Number.isFinite(ms) || ms <= 0) {
    return '超时 / 失败';
  }
  return `${Math.round(ms)}ms`;
}

export function hasAnyReachableSignal(result) {
  if (!result) return false;
  if (result.latencyMs > 0 && result.packetLoss < 100) {
    return true;
  }
  return Array.isArray(result.siteResults)
    && result.siteResults.some((s) => s && (s.status === 'available' || s.status === 'blocked'));
}

export function classifyLatencyBadge(result) {
  if (!result) {
    return { tone: 'err', text: '超时 / 失败', title: '' };
  }
  if (result.latencyMs > 0 && result.packetLoss < 100) {
    const ms = Math.round(result.latencyMs);
    const tone = ms < 250 ? 'ok' : ms <= 600 ? 'warn' : 'slow';
    return { tone, text: `${ms}ms`, title: '' };
  }
  if (Number(result.latencyStatusCode) >= 400) {
    const code = Number(result.latencyStatusCode);
    return {
      tone: 'warn',
      text: `✕ ${code}`,
      title: `基准测速地址返回 HTTP ${code}（测速源拒访或异常，右侧站点结果为独立实测）`,
    };
  }
  if (result.latencyError) {
    return {
      tone: 'err',
      text: result.latencyError === '连接超时' ? '基准超时' : '基准失败',
      title: `基准测速地址不可达: ${result.latencyError}`,
    };
  }
  return { tone: 'err', text: '超时 / 失败', title: '' };
}

export function formatSpeedBps(bytesPerSec) {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) {
    return '—';
  }
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s'];
  let value = bytesPerSec;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  return `${value.toFixed(2)} ${units[idx]}`;
}

export function formatBytes(bytes) {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B';
  }
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = bytes;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  return `${value.toFixed(2)} ${units[idx]}`;
}

export function formatDurationMs(ms) {
  if (!Number.isFinite(ms) || ms < 0) {
    return '00:00';
  }
  const totalSec = Math.floor(ms / 1000);
  const mins = String(Math.floor(totalSec / 60)).padStart(2, '0');
  const secs = String(totalSec % 60).padStart(2, '0');
  return `${mins}:${secs}`;
}

export function getSiteResultMap(result) {
  const map = new Map();
  if (!result || !Array.isArray(result.siteResults)) {
    return map;
  }
  for (const site of result.siteResults) {
    map.set(site.id, site);
  }
  return map;
}

export function summarizeResultRegions(result) {
  if (!result) {
    return { regions: [], multiRegion: false };
  }
  const seen = new Set();
  const regions = [];
  const add = (code) => {
    const c = String(code || '').trim().toUpperCase();
    if (c && !seen.has(c)) {
      seen.add(c);
      regions.push(c);
    }
  };
  if (Array.isArray(result.siteRegions) && result.siteRegions.length > 0) {
    for (const c of result.siteRegions) add(c);
  } else {
    if (result.exitRegion) add(result.exitRegion);
    if (Array.isArray(result.siteResults)) {
      for (const s of result.siteResults) {
        if (s && s.region) add(s.region);
      }
    }
  }
  return {
    regions,
    multiRegion: Boolean(result.multiRegion) || regions.length > 1,
  };
}

export function classifySiteBadge(siteResult, displayMode = 'full') {
  if (!siteResult) {
    return { tone: 'neutral', symbol: '—', text: '未测' };
  }
  const region = siteResult.region ? String(siteResult.region).trim().toUpperCase() : '';
  if (siteResult.status === 'available') {
    const latText = siteResult.latency_ms > 0 ? `${siteResult.latency_ms}ms` : '可用';
    let text = region ? `${region} · ${latText}` : latText;
    if (displayMode === 'latency') {
      text = latText;
    } else if (displayMode === 'region') {
      text = region || latText;
    }
    return {
      tone: 'ok',
      symbol: '✓',
      text,
    };
  }
  if (siteResult.status === 'blocked') {
    const code = siteResult.status_code ? String(siteResult.status_code) : '拦截';
    let text = region ? `${region} · ${code}` : code;
    if (displayMode === 'latency') {
      text = code;
    } else if (displayMode === 'region') {
      text = region || code;
    }
    return {
      tone: 'warn',
      symbol: '✕',
      text,
    };
  }
  return {
    tone: 'err',
    symbol: '!',
    text: siteResult.detail || '失败',
  };
}

export function classifyTransferFailure(errorMessage, kind = 'upload') {
  const msg = String(errorMessage || '');
  const lower = msg.toLowerCase();
  const label = kind === 'download' ? '下载' : '上传';

  if (lower.includes('403') || lower.includes('forbidden')) {
    const isCloudflare = lower.includes('cloudflare');
    return {
      tone: 'warn',
      symbol: '✕',
      badgeText: '403 拦截',
      hint: isCloudflare
        ? `${label}测试失败：Cloudflare 返回 403 Forbidden（部分代理节点 IP 可能会被 Cloudflare 拦截/风控，可更换其他节点重试，或在「高级参数」改用自建 download-server 服务地址）。`
        : `${label}测试失败：测速服务器返回 403 Forbidden（该代理节点 IP 可能被目标测速站点拒绝访问，可更换节点或测速地址）。`,
    };
  }

  if (lower.includes('timeout') || lower.includes('deadline exceeded')) {
    return {
      tone: 'err',
      symbol: '!',
      badgeText: '超时',
      hint: `${label}测试超时：节点连接速度过慢或未能在超时时间内完成传输。`,
    };
  }

  return {
    tone: 'err',
    symbol: '!',
    badgeText: '失败',
    hint: `${label}测试失败：${msg || '未知错误'}`,
  };
}

export function matchesQuickFilter(
  result,
  filterKey,
  searchText,
  mode = 'fast',
  siteFilter = '',
  regionFilter = ''
) {
  if (!result) return false;
  const query = (searchText || '').trim().toLowerCase();
  if (query) {
    const { regions } = summarizeResultRegions(result);
    const hay = [
      result.proxyName,
      result.proxyType,
      result.server,
      result.exitIp,
      regions.join(' '),
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    if (!hay.includes(query)) {
      return false;
    }
  }

  const siteMap = getSiteResultMap(result);
  if (siteFilter) {
    if (siteFilter === 'transfer_ok') {
      if (!(result.latencyMs > 0 && result.packetLoss < 100)) return false;
      if (mode !== 'fast') {
        const downloadOK = !result.downloadError && (result.downloadSpeed || 0) > 0;
        if (!downloadOK) return false;
        if (mode === 'full' && !(!result.uploadError && (result.uploadSpeed || 0) > 0)) return false;
      }
    } else if (siteFilter.startsWith('site:')) {
      const siteId = siteFilter.slice(5);
      const site = siteMap.get(siteId);
      if (!site || site.status !== 'available') return false;
    }
  }
  if (regionFilter) {
    const targetRegion = String(regionFilter).trim().toUpperCase();
    const { regions } = summarizeResultRegions(result);
    if (!regions.includes(targetRegion)) {
      return false;
    }
  }
  switch (filterKey) {
    case 'reachable':
      return hasAnyReachableSignal(result);
    case 'transfer_ok': {
      if (!(result.latencyMs > 0 && result.packetLoss < 100)) {
        return false;
      }
      if (mode === 'fast') {
        return true;
      }
      const downloadOK = !result.downloadError && (result.downloadSpeed || 0) > 0;
      if (mode === 'full') {
        return downloadOK && !result.uploadError && (result.uploadSpeed || 0) > 0;
      }
      return downloadOK;
    }
    case 'ai_all': {
      const aiIds = ['chatgpt', 'gemini', 'claude'].filter((id) => siteMap.has(id));
      if (aiIds.length === 0) return false;
      return aiIds.every((id) => siteMap.get(id).status === 'available');
    }
    case 'multi_region': {
      return summarizeResultRegions(result).multiRegion;
    }
    case 'all':
    case '':
      return true;
    default:
      if (filterKey.startsWith('site:')) {
        const siteId = filterKey.slice(5);
        const site = siteMap.get(siteId);
        return Boolean(site && site.status === 'available');
      }
      return true;
  }
}

export function sortResultsList(results, sortBy, sortDir) {
  const dir = sortDir === 'desc' ? -1 : 1;
  const list = [...results];
  list.sort((a, b) => {
    if (sortBy === 'name') {
      return dir * (a.proxyName || '').localeCompare(b.proxyName || '');
    }
    if (sortBy === 'region') {
      const ra = summarizeResultRegions(a).regions.join('/');
      const rb = summarizeResultRegions(b).regions.join('/');
      if (!ra && !rb) return 0;
      if (!ra) return 1;
      if (!rb) return -1;
      return dir * ra.localeCompare(rb);
    }
    if (sortBy === 'download') {
      return dir * ((a.downloadSpeed || 0) - (b.downloadSpeed || 0));
    }
    if (sortBy === 'upload') {
      return dir * ((a.uploadSpeed || 0) - (b.uploadSpeed || 0));
    }
    if (sortBy && sortBy.startsWith('site:')) {
      const siteId = sortBy.slice(5);
      const sa = getSiteResultMap(a).get(siteId);
      const sb = getSiteResultMap(b).get(siteId);
      const va = siteSortWeight(sa);
      const vb = siteSortWeight(sb);
      return dir * (va - vb);
    }
    // Default: latency ascending, failed/0ms goes to bottom
    const la = a.latencyMs > 0 ? a.latencyMs : Number.MAX_SAFE_INTEGER;
    const lb = b.latencyMs > 0 ? b.latencyMs : Number.MAX_SAFE_INTEGER;
    return dir * (la - lb);
  });
  return list;
}

function siteSortWeight(site) {
  if (!site) return 9999999;
  if (site.status === 'available') {
    return site.latency_ms > 0 ? site.latency_ms : 1;
  }
  if (site.status === 'blocked') {
    return 1000000 + (site.latency_ms || 0);
  }
  return 5000000;
}

export function computeSummaryStats(results, activeSites) {
  const total = results.length;
  const baselineOk = results.filter((r) => r.latencyMs > 0 && r.packetLoss < 100);
  const reachable = results.filter((r) => hasAnyReachableSignal(r));
  const avgLatency = baselineOk.length
    ? Math.round(baselineOk.reduce((sum, r) => sum + r.latencyMs, 0) / baselineOk.length)
    : 0;
  const maxDownload = results.reduce((max, r) => Math.max(max, r.downloadSpeed || 0), 0);

  const aiKeys = ['chatgpt', 'gemini', 'claude'].filter((id) =>
    activeSites.some((s) => s.id === id && s.enabled)
  );
  const aiUnlockedCount = aiKeys.length
    ? results.filter((r) => {
        const m = getSiteResultMap(r);
        return aiKeys.every((id) => m.get(id)?.status === 'available');
      }).length
    : 0;
  const multiRegionCount = results.filter((r) => summarizeResultRegions(r).multiRegion).length;

  return {
    total,
    reachableCount: reachable.length,
    avgLatency,
    maxDownload,
    aiUnlockedCount,
    multiRegionCount,
    hasAiSites: aiKeys.length > 0,
  };
}

export function pickRecommendedNode(results, activeSites = []) {
  if (!Array.isArray(results) || results.length === 0) {
    return null;
  }
  const aiKeys = ['chatgpt', 'gemini', 'claude'].filter((id) =>
    (Array.isArray(activeSites) ? activeSites : []).some((s) => s && s.id === id && s.enabled !== false)
  );
  const effectiveLatency = (r) => {
    if (r.latencyMs > 0 && r.packetLoss < 100) return r.latencyMs;
    const siteLatencies = (Array.isArray(r.siteResults) ? r.siteResults : [])
      .filter((s) => s && s.status === 'available' && s.latency_ms > 0)
      .map((s) => s.latency_ms);
    if (siteLatencies.length > 0) {
      return Math.round(siteLatencies.reduce((a, b) => a + b, 0) / siteLatencies.length);
    }
    return Number.MAX_SAFE_INTEGER;
  };
  const sortBest = (list) =>
    [...list].sort((a, b) => {
      const la = effectiveLatency(a);
      const lb = effectiveLatency(b);
      if (la !== lb) return la - lb;
      return (b.downloadSpeed || 0) - (a.downloadSpeed || 0);
    });

  if (aiKeys.length > 0) {
    const aiNodes = results.filter((r) => {
      if (!r) return false;
      const m = getSiteResultMap(r);
      return aiKeys.every((id) => m.get(id)?.status === 'available');
    });
    if (aiNodes.length > 0) {
      const best = sortBest(aiNodes)[0];
      const lat = effectiveLatency(best);
      const latLabel = lat < Number.MAX_SAFE_INTEGER ? `${lat}ms` : '';
      return {
        result: best,
        reason: latLabel ? `AI 全解锁 · ${latLabel}` : 'AI 全解锁',
      };
    }
  }

  const reachableNodes = results.filter((r) => r && r.latencyMs > 0 && r.packetLoss < 100);
  if (reachableNodes.length > 0) {
    const best = sortBest(reachableNodes)[0];
    return {
      result: best,
      reason: `延迟最低 · ${Math.round(best.latencyMs)}ms`,
    };
  }
  return null;
}

export function canStartNewJob(jobStatus) {
  return jobStatus !== 'starting' && jobStatus !== 'running';
}

export function applyJobSnapshot(state, snap) {
  if (!state || !snap) {
    return state;
  }
  const incoming = Array.isArray(snap.results) ? snap.results : [];
  if (incoming.length > 0 || !Array.isArray(state.results)) {
    const merged = [];
    const seen = new Set();
    for (const item of incoming) {
      if (item && !seen.has(item.proxyName)) {
        seen.add(item.proxyName);
        merged.push(item);
      }
    }
    state.results = merged;
  }
  if (snap.status) {
    state.jobStatus = snap.status;
  }
  if (typeof snap.total === 'number' && snap.total >= 0) {
    state.totalCount = snap.total;
  }
  if (typeof snap.completed === 'number' && snap.completed >= 0) {
    state.completedCount = snap.completed;
  } else {
    state.completedCount = state.results.length;
  }
  if (typeof snap.elapsedMs === 'number' && snap.elapsedMs >= 0) {
    state.elapsedMs = snap.elapsedMs;
  }
  return state;
}

/**
 * Splits complete SSE frames from a streaming text buffer.
 * Supports LF/CRLF separators and preserves partial trailing data.
 */
export function parseSseChunks(buffer) {
  const normalized = String(buffer || '').replace(/\r\n/g, '\n');
  const events = [];
  let cursor = 0;

  while (true) {
    const boundary = normalized.indexOf('\n\n', cursor);
    if (boundary === -1) {
      break;
    }
    const rawBlock = normalized.slice(cursor, boundary);
    cursor = boundary + 2;

    if (!rawBlock.trim()) {
      continue;
    }
    let eventName = 'message';
    const dataLines = [];
    for (const line of rawBlock.split('\n')) {
      if (!line || line.startsWith(':')) {
        continue;
      }
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim() || 'message';
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trimStart());
      }
    }
    if (dataLines.length === 0) {
      continue;
    }
    const rawPayload = dataLines.join('\n');
    try {
      events.push({ event: eventName, data: JSON.parse(rawPayload) });
    } catch {
      events.push({ event: eventName, data: rawPayload });
    }
  }

  return {
    events,
    rest: normalized.slice(cursor),
  };
}

const MODE_RANK = { fast: 1, download: 2, full: 3 };

export function mergeResultModes(prevMode, nextMode) {
  const p = MODE_RANK[prevMode] ? prevMode : 'fast';
  const n = MODE_RANK[nextMode] ? nextMode : 'fast';
  return MODE_RANK[p] >= MODE_RANK[n] ? p : n;
}

function mergeSiteResults(existingSites, incomingSites) {
  const incomingList = Array.isArray(incomingSites) ? incomingSites : [];
  const existingList = Array.isArray(existingSites) ? existingSites : [];
  if (existingList.length === 0) return incomingList;
  if (incomingList.length === 0) return existingList;

  const byId = new Map();
  for (const s of existingList) {
    if (s && s.id) byId.set(s.id, s);
  }
  for (const s of incomingList) {
    if (s && s.id) byId.set(s.id, s);
  }
  return Array.from(byId.values());
}

export function mergeRetestResult(existing, incoming, retestMode = 'fast', nowMs = Date.now()) {
  if (!incoming) return existing;
  const baseDownloadAt = existing?.downloadMeasuredAt || existing?.lastTestedAt || 0;
  const baseUploadAt = existing?.uploadMeasuredAt || existing?.lastTestedAt || 0;
  const merged = {
    ...(existing || {}),
    ...incoming,
    siteResults: mergeSiteResults(existing?.siteResults, incoming.siteResults),
    lastTestedAt: nowMs,
    lastTestedMode: retestMode,
  };

  if (retestMode === 'fast' && existing) {
    merged.downloadSize = existing.downloadSize || 0;
    merged.downloadTimeMs = existing.downloadTimeMs || 0;
    merged.downloadSpeed = existing.downloadSpeed || 0;
    merged.downloadError = existing.downloadError || '';
    if (baseDownloadAt > 0) merged.downloadMeasuredAt = baseDownloadAt;
  } else if (retestMode !== 'fast') {
    merged.downloadMeasuredAt = nowMs;
  }

  if (retestMode !== 'full' && existing) {
    merged.uploadSize = existing.uploadSize || 0;
    merged.uploadTimeMs = existing.uploadTimeMs || 0;
    merged.uploadSpeed = existing.uploadSpeed || 0;
    merged.uploadError = existing.uploadError || '';
    if (baseUploadAt > 0) merged.uploadMeasuredAt = baseUploadAt;
  } else if (retestMode === 'full') {
    merged.uploadMeasuredAt = nowMs;
  }

  return merged;
}

export function upsertResultItem(list, item, retestMode = null, nowMs = Date.now()) {
  if (!Array.isArray(list) || !item || !item.proxyName) {
    return Array.isArray(list) ? list : [];
  }
  const idx = list.findIndex((r) => r && r.proxyName === item.proxyName);
  if (idx >= 0) {
    const next = [...list];
    next[idx] = retestMode ? mergeRetestResult(list[idx], item, retestMode, nowMs) : item;
    return next;
  }
  return [...list, retestMode ? mergeRetestResult(null, item, retestMode, nowMs) : item];
}

export function filterResultsForExportScope(
  results,
  selectedNames = [],
  sortBy = 'latency',
  sortDir = 'asc',
  reachableOnly = false
) {
  const sorted = sortResultsList(Array.isArray(results) ? results : [], sortBy, sortDir);
  const selectedSet = new Set(Array.isArray(selectedNames) ? selectedNames : []);
  return sorted.filter((r) => {
    if (!r) return false;
    if (selectedSet.size > 0 && !selectedSet.has(r.proxyName)) return false;
    if (reachableOnly && !hasAnyReachableSignal(r)) return false;
    return true;
  });
}

export function maskConfigSourceLabel(rawInput) {
  const trimmed = String(rawInput || '').trim();
  if (!trimmed) return '未命名配置';
  const lower = trimmed.toLowerCase();
  if (lower.startsWith('http://') || lower.startsWith('https://')) {
    try {
      const parsed = new URL(trimmed);
      const maskedPath = parsed.pathname
        .split('/')
        .map((seg) => (seg.length > 16 ? '***' : seg))
        .join('/');
      const q = parsed.search ? '?...' : '';
      return `${parsed.protocol}//${parsed.host}${maskedPath}${q}`;
    } catch {
      return `${trimmed.split(/[?#]/)[0]}?...`;
    }
  }
  if (trimmed.includes('\n') || trimmed.startsWith('vless://') || trimmed.startsWith('vmess://') || trimmed.startsWith('ss://')) {
    return '粘贴的节点配置';
  }
  const parts = trimmed.split(/[\\/]/);
  return parts[parts.length - 1] || trimmed;
}

export function sanitizeResultsForHistory(results) {
  if (!Array.isArray(results)) return [];
  return results.map((r) => {
    if (!r || typeof r !== 'object') return r;
    const { proxyConfig: _omitted, ...safeFields } = r;
    return safeFields;
  });
}

export function buildDatedExportFilename(prefix, mode, ext, date = new Date()) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  const safeMode = String(mode || 'fast').replace(/[^a-z0-9_-]/gi, '') || 'fast';
  return `${prefix}-${y}${m}${d}-${safeMode}.${ext}`;
}

export function formatEtaText(elapsedMs, completed, total) {
  if (!Number.isFinite(elapsedMs) || elapsedMs < 800 || completed < 2 || total <= completed) {
    return '';
  }
  const remainingSec = Math.max(1, Math.round(((elapsedMs / completed) * (total - completed)) / 1000));
  if (remainingSec < 60) {
    return `预计剩余 ~${remainingSec}s`;
  }
  const mins = Math.floor(remainingSec / 60);
  const secs = remainingSec % 60;
  return secs > 0 ? `预计剩余 ~${mins}m${secs}s` : `预计剩余 ~${mins}m`;
}

export function summarizePreviewProxies(proxies) {
  const list = Array.isArray(proxies) ? proxies : [];
  const counts = new Map();
  for (const p of list) {
    const t = (p && p.type) || 'Unknown';
    counts.set(t, (counts.get(t) || 0) + 1);
  }
  const byType = Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([type, count]) => ({ type, count }));
  return { total: list.length, byType };
}

function escapeCsvField(value) {
  let str = String(value ?? '');
  if (/^[=+\-@\t\r]/.test(str)) {
    str = `'${str}`;
  }
  if (/[",\r\n]/.test(str)) {
    return `"${str.replace(/"/g, '""')}"`;
  }
  return str;
}

export function compareSemver(current, latest) {
  const parse = (v) =>
    String(v || '')
      .trim()
      .replace(/^v/i, '')
      .split('-')[0]
      .split('.')
      .map((n) => parseInt(n, 10) || 0);
  const a = parse(current);
  const b = parse(latest);
  const len = Math.max(a.length, b.length, 3);
  for (let i = 0; i < len; i++) {
    const va = a[i] || 0;
    const vb = b[i] || 0;
    if (vb > va) return 1;
    if (vb < va) return -1;
  }
  return 0;
}

export function buildResultsCsv(results, sites = [], mode = 'fast') {
  const enabledSites = Array.isArray(sites) ? sites : [];
  const headers = ['节点名称', '协议', '地址', '端口', '出口IP', '识别国家', '多国分流', '基准延迟(ms)', '抖动(ms)', '丢包率(%)'];
  for (const site of enabledSites) {
    headers.push(`${site.name}状态`, `${site.name}国家`, `${site.name}延迟(ms)`);
  }
  if (mode !== 'fast') {
    headers.push('下载速度(MB/s)', '下载备注');
  }
  if (mode === 'full') {
    headers.push('上传速度(MB/s)', '上传备注');
  }

  const rows = [headers.map(escapeCsvField).join(',')];
  for (const r of Array.isArray(results) ? results : []) {
    const siteMap = getSiteResultMap(r);
    const { regions, multiRegion } = summarizeResultRegions(r);
    const cols = [
      r.proxyName || '',
      r.proxyType || '',
      r.server || '',
      r.port || '',
      r.exitIp || '',
      regions.join('/'),
      multiRegion ? '是' : '否',
      r.latencyMs > 0 ? String(r.latencyMs) : '0',
      r.jitterMs > 0 ? String(r.jitterMs) : '0',
      Number(r.packetLoss || 0).toFixed(1),
    ];
    for (const site of enabledSites) {
      const sr = siteMap.get(site.id);
      if (!sr) {
        cols.push('未测', '', '');
      } else {
        cols.push(sr.detail || sr.status, sr.region || '', sr.latency_ms > 0 ? String(sr.latency_ms) : '');
      }
    }
    if (mode !== 'fast') {
      const dlMbps = r.downloadSpeed > 0 ? (r.downloadSpeed / (1024 * 1024)).toFixed(2) : '0.00';
      cols.push(dlMbps, r.downloadError || (r.downloadSpeed > 0 ? '正常' : '未测'));
    }
    if (mode === 'full') {
      const ulMbps = r.uploadSpeed > 0 ? (r.uploadSpeed / (1024 * 1024)).toFixed(2) : '0.00';
      cols.push(ulMbps, r.uploadError || (r.uploadSpeed > 0 ? '正常' : '未测'));
    }
    rows.push(cols.map(escapeCsvField).join(','));
  }

  return `\uFEFF${rows.join('\r\n')}`;
}

// Only transfer display values. Error text, configuration, URLs and source
// addresses may contain secrets and must not be part of a portable export.
export function buildMigration(runs, prefs) {
  return {
    format: 'MihomoLens-v1',
    preferences: {
      theme: prefs.theme, mode: prefs.mode, nodeConcurrent: Number(prefs.nodeConcurrent),
      maxLatencyMs: Math.round(Number(prefs.latencyTimeoutSec) * 1000),
    },
    history: runs.slice(0, 5).filter((run) => run.results?.length).map((run) => ({
      Time: run.timestamp, Mode: run.mode,
      Sites: (run.sites || []).map(({ id, name }) => ({ id, name })),
      Results: run.results.map((r) => ({
        proxyName: r.proxyName, proxyType: r.proxyType, exitIp: r.exitIp, exitRegion: r.exitRegion,
        siteRegions: r.siteRegions, multiRegion: r.multiRegion, latencyMs: r.latencyMs || 0,
        jitterMs: r.jitterMs || 0, packetLoss: r.packetLoss || 0,
        downloadSpeed: r.downloadSpeed || 0, uploadSpeed: r.uploadSpeed || 0,
        siteResults: (r.siteResults || []).map(({ id, name, status, status_code, latency_ms, region }) =>
          ({ id, name, status, status_code, latency_ms, region })),
      })),
    })),
  };
}
