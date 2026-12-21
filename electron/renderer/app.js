import {
  applyJobSnapshot,
  buildDatedExportFilename,
  buildResultsCsv,
  buildMigration,
  canStartNewJob,
  classifyLatencyBadge,
  classifySiteBadge,
  classifyTransferFailure,
  computeSummaryStats,
  filterResultsForExportScope,
  formatBytes,
  formatDurationMs,
  formatEtaText,
  formatLatencyMs,
  formatSpeedBps,
  getSiteResultMap,
  maskConfigSourceLabel,
  matchesQuickFilter,
  mergeResultModes,
  parseSseChunks,
  pickRecommendedNode,
  sanitizeResultsForHistory,
  sortResultsList,
  summarizePreviewProxies,
  summarizeResultRegions,
  upsertResultItem,
} from './state.js';
import {
  announceLive,
  bindMenuKeyboardNav,
  createEl,
  createModalFocusManager,
  debounce,
} from './a11y.js';

const modalFocus = createModalFocusManager();
let resultsVersion = 0;
let filteredCache = { key: '', resultsRef: null, ver: -1, len: -1, list: [] };
let currentVisibleList = [];
let debouncedSearchRender = null;

const CLOUDFLARE_UPLOAD_URL = 'https://speed.cloudflare.com/__up';
const PRESET_BLOCK_KEYWORDS = '剩余|到期|官网|重置|流量|过期';
const EXPECTED_API_VERSION = 2;

const STORAGE_KEYS = {
  SITES: 'clash_speedtest_sites_v1',
  CONFIG: 'clash_speedtest_config_v1',
  RECENTS: 'clash_speedtest_recent_configs_v1',
  HISTORY: 'clash_speedtest_history_v1',
};

class ApiError extends Error {
  constructor(message, status, code) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code || '';
  }
}

const appState = {
  backendUrl: '',
  authToken: '',
  engineVersion: 'dev',
  aboutInfo: null,
  latestReleaseUrl: '',
  lastUpdateResult: null,
  autoCheckUpdate: true,
  skippedUpdateVersion: '',
  defaultServerUrl: '',
  defaultUploadUrl: CLOUDFLARE_UPLOAD_URL,
  sites: [],
  results: [],
  activeSitesForResults: [],
  mode: 'fast',
  retestMode: 'fast',
  jobId: null,
  jobStatus: 'idle',
  isStopping: false,
  isRetest: false,
  hasRetested: false,
  retestingNames: new Set(),
  currentHistoryId: null,
  totalCount: 0,
  completedCount: 0,
  elapsedMs: 0,
  createJobAbortController: null,
  streamAbortController: null,
  timerHandle: null,
  tableRenderTimer: null,
  jobStartedAt: 0,
  expandedNames: new Set(),
  selectedNames: new Set(),
  quickFilter: 'all',
  siteFilter: '',
  regionFilter: '',
  searchText: '',
  sortBy: 'latency',
  sortDir: 'asc',
  theme: 'auto',
  cellDisplay: 'full',
  configCollapsed: false,
  pendingProxies: [],
  lastCheckedIndex: -1,
  recommendedNode: null,
  previewProxies: [],
  previewSelectedNames: new Set(),
  localProfiles: [],
  recentConfigs: [],
  historyRuns: [],
  securePrefsAvailable: true,
};

const dom = {
  topPanel: document.querySelector('.top-panel'),
  versionPill: document.getElementById('versionPill'),
  toggleConfigAreaBtn: document.getElementById('toggleConfigAreaBtn'),
  collapsibleConfigArea: document.getElementById('collapsibleConfigArea'),
  themeToggleBtn: document.getElementById('themeToggleBtn'),
  advancedModifiedDot: document.getElementById('advancedModifiedDot'),
  resetAdvancedBtn: document.getElementById('resetAdvancedBtn'),
  filterMatchCount: document.getElementById('filterMatchCount'),
  rowContextMenu: document.getElementById('rowContextMenu'),
  toastContainer: document.getElementById('toastContainer'),
  configInputWrap: document.querySelector('.config-input-wrap'),
  configInput: document.getElementById('configInput'),
  configFriendlyBadge: document.getElementById('configFriendlyBadge'),
  pickRecentBtn: document.getElementById('pickRecentBtn'),
  profilesDropdown: document.getElementById('profilesDropdown'),
  pickFileBtn: document.getElementById('pickFileBtn'),
  uaSelect: document.getElementById('uaSelect'),
  customUaInput: document.getElementById('customUaInput'),
  modeSegmented: document.getElementById('modeSegmented'),
  modeSelect: document.getElementById('modeSelect'),
  cellDisplaySegmented: document.getElementById('cellDisplaySegmented'),
  recommendPill: document.getElementById('recommendPill'),
  recommendText: document.getElementById('recommendText'),
  copyRecommendBtn: document.getElementById('copyRecommendBtn'),
  siteChipsContainer: document.getElementById('siteChipsContainer'),
  openAddSiteBtn: document.getElementById('openAddSiteBtn'),
  fullModeHint: document.getElementById('fullModeHint'),
  historyBtn: document.getElementById('historyBtn'),
  aboutBtn: document.getElementById('aboutBtn'),
  updateAvailableDot: document.getElementById('updateAvailableDot'),
  moreMenuWrap: document.getElementById('moreMenuWrap'),
  moreMenuBtn: document.getElementById('moreMenuBtn'),
  moreMenuDropdown: document.getElementById('moreMenuDropdown'),
  moreMenuDot: document.getElementById('moreMenuDot'),
  autoCheckUpdateCheckbox: document.getElementById('autoCheckUpdateCheckbox'),
  toggleAdvancedBtn: document.getElementById('toggleAdvancedBtn'),
  advancedPanel: document.getElementById('advancedPanel'),
  nodeConcurrentInput: document.getElementById('nodeConcurrentInput'),
  latencyTimeoutInput: document.getElementById('latencyTimeoutInput'),
  timeoutInput: document.getElementById('timeoutInput'),
  uploadTimeoutInput: document.getElementById('uploadTimeoutInput'),
  serverUrlInput: document.getElementById('serverUrlInput'),
  uploadUrlInput: document.getElementById('uploadUrlInput'),
  presetGoogleBtn: document.getElementById('presetGoogleBtn'),
  presetCloudflareBtn: document.getElementById('presetCloudflareBtn'),
  downloadSizeInput: document.getElementById('downloadSizeInput'),
  uploadSizeInput: document.getElementById('uploadSizeInput'),
  filterRegexInput: document.getElementById('filterRegexInput'),
  blockKeywordsInput: document.getElementById('blockKeywordsInput'),
  presetBlockKeywordsBtn: document.getElementById('presetBlockKeywordsBtn'),
  previewBtn: document.getElementById('previewBtn'),
  exportBtn: document.getElementById('exportBtn'),
  retestBtn: document.getElementById('retestBtn'),
  startBtn: document.getElementById('startBtn'),
  stopBtn: document.getElementById('stopBtn'),
  progressFill: document.getElementById('progressFill'),
  progressText: document.getElementById('progressText'),
  jobStatusLive: document.getElementById('jobStatusLive'),
  statAvgLatency: document.getElementById('statAvgLatency'),
  statMaxDownload: document.getElementById('statMaxDownload'),
  quickFilterChips: document.getElementById('quickFilterChips'),
  siteFilterSelect: document.getElementById('siteFilterSelect'),
  regionFilterSelect: document.getElementById('regionFilterSelect'),
  searchInput: document.getElementById('searchInput'),
  selectionNotice: document.getElementById('selectionNotice'),
  selectionNoticeText: document.getElementById('selectionNoticeText'),
  clearSelectionBtn: document.getElementById('clearSelectionBtn'),
  bannerBox: document.getElementById('bannerBox'),
  bannerText: document.getElementById('bannerText'),
  bannerActionBtn: document.getElementById('bannerActionBtn'),
  bannerCloseBtn: document.getElementById('bannerCloseBtn'),
  tableHead: document.getElementById('tableHead'),
  tableBody: document.getElementById('tableBody'),
  emptyState: document.getElementById('emptyState'),
  addSiteModal: document.getElementById('addSiteModal'),
  siteNameInput: document.getElementById('siteNameInput'),
  siteUrlInput: document.getElementById('siteUrlInput'),
  siteMethodSelect: document.getElementById('siteMethodSelect'),
  cancelAddSiteBtn: document.getElementById('cancelAddSiteBtn'),
  confirmAddSiteBtn: document.getElementById('confirmAddSiteBtn'),
  previewModal: document.getElementById('previewModal'),
  previewSummaryText: document.getElementById('previewSummaryText'),
  previewTypePills: document.getElementById('previewTypePills'),
  previewSearchInput: document.getElementById('previewSearchInput'),
  previewSelectFilteredBtn: document.getElementById('previewSelectFilteredBtn'),
  previewSelectAllBtn: document.getElementById('previewSelectAllBtn'),
  previewClearAllBtn: document.getElementById('previewClearAllBtn'),
  previewList: document.getElementById('previewList'),
  closePreviewModalBtn: document.getElementById('closePreviewModalBtn'),
  startSelectedFromPreviewBtn: document.getElementById('startSelectedFromPreviewBtn'),
  exportModal: document.getElementById('exportModal'),
  exportScopeText: document.getElementById('exportScopeText'),
  exportHistoryNotice: document.getElementById('exportHistoryNotice'),
  exportReachableOnlyCheckbox: document.getElementById('exportReachableOnlyCheckbox'),
  exportRenameCheckbox: document.getElementById('exportRenameCheckbox'),
  exportRenameHint: document.getElementById('exportRenameHint'),
  exportTemplateSelect: document.getElementById('exportTemplateSelect'),
  exportTemplateHint: document.getElementById('exportTemplateHint'),
  closeExportModalBtn: document.getElementById('closeExportModalBtn'),
  exportCsvBtn: document.getElementById('exportCsvBtn'),
  copyExportYamlBtn: document.getElementById('copyExportYamlBtn'),
  saveExportYamlBtn: document.getElementById('saveExportYamlBtn'),
  historyModal: document.getElementById('historyModal'),
  historyList: document.getElementById('historyList'),
  clearHistoryBtn: document.getElementById('clearHistoryBtn'),
  closeHistoryModalBtn: document.getElementById('closeHistoryModalBtn'),
  aboutModal: document.getElementById('aboutModal'),
  aboutAppVersion: document.getElementById('aboutAppVersion'),
  aboutEngineVersion: document.getElementById('aboutEngineVersion'),
  aboutLicenseBadge: document.getElementById('aboutLicenseBadge'),
  aboutUpdateStatus: document.getElementById('aboutUpdateStatus'),
  aboutUpdateNotes: document.getElementById('aboutUpdateNotes'),
  aboutDownloadUpdateBtn: document.getElementById('aboutDownloadUpdateBtn'),
  checkUpdateBtn: document.getElementById('checkUpdateBtn'),
  updatePromptModal: document.getElementById('updatePromptModal'),
  updatePromptTitle: document.getElementById('updatePromptTitle'),
  updatePromptSubtitle: document.getElementById('updatePromptSubtitle'),
  updatePromptNotes: document.getElementById('updatePromptNotes'),
  skipUpdateBtn: document.getElementById('skipUpdateBtn'),
  closeUpdatePromptBtn: document.getElementById('closeUpdatePromptBtn'),
  confirmUpdateBtn: document.getElementById('confirmUpdateBtn'),
  aboutRuntimeInfo: document.getElementById('aboutRuntimeInfo'),
  aboutPlatformInfo: document.getElementById('aboutPlatformInfo'),
  aboutOpenRepoBtn: document.getElementById('aboutOpenRepoBtn'),
  aboutOpenReleasesBtn: document.getElementById('aboutOpenReleasesBtn'),
  aboutOpenIssuesBtn: document.getElementById('aboutOpenIssuesBtn'),
  closeAboutModalBtn: document.getElementById('closeAboutModalBtn'),
};

let bannerActionHandler = null;

function showBanner(message, type = 'error', action = null) {
  dom.bannerText.textContent = message;
  dom.bannerBox.className = `banner banner-${type}`;
  bannerActionHandler = action && typeof action.onClick === 'function' ? action.onClick : null;
  if (action && action.label) {
    dom.bannerActionBtn.textContent = action.label;
    dom.bannerActionBtn.classList.remove('hidden');
  } else {
    dom.bannerActionBtn.classList.add('hidden');
    dom.bannerActionBtn.textContent = '';
  }
}

function hideBanner() {
  dom.bannerBox.className = 'banner hidden';
  dom.bannerText.textContent = '';
  bannerActionHandler = null;
  dom.bannerActionBtn.classList.add('hidden');
}

function showToast(message, type = 'default', durationMs = 2600) {
  if (!dom.toastContainer || !message) return;
  const item = createEl('div', `toast-item${type === 'ok' ? ' toast-ok' : ''}`, message);
  dom.toastContainer.appendChild(item);
  setTimeout(() => {
    item.classList.add('toast-fade-out');
    setTimeout(() => item.remove(), 220);
  }, durationMs);
}

function updateWindowTitle() {
  const base = 'Clash Speedtest Desktop';
  if (appState.jobStatus === 'starting') {
    document.title = `准备中... - ${base}`;
  } else if (appState.jobStatus === 'running') {
    const progress = appState.totalCount > 0 ? `[${appState.completedCount}/${appState.totalCount}] ` : '测速中 ';
    document.title = `${progress}${base}`;
  } else {
    document.title = base;
  }
}

function notifyTestCompleted() {
  if (typeof Notification === 'undefined') return;
  const stats = computeSummaryStats(appState.results, getDisplayedSites());
  const rec = appState.recommendedNode?.result?.proxyName;
  const body = rec
    ? `共测 ${stats.total} 个节点，可达 ${stats.reachableCount} 个；推荐：${rec}`
    : `共测 ${stats.total} 个节点，可达 ${stats.reachableCount} 个`;
  try {
    if (Notification.permission === 'granted') {
      new Notification('Clash Speedtest 测速完成', { body });
    } else if (Notification.permission === 'default') {
      Notification.requestPermission().then((perm) => {
        if (perm === 'granted') {
          new Notification('Clash Speedtest 测速完成', { body });
        }
      }).catch(() => {});
    }
  } catch {
    // Ignore unsupported notification environments.
  }
}

function savePreferences() {
  try {
    localStorage.setItem(STORAGE_KEYS.SITES, JSON.stringify(appState.sites));
    localStorage.setItem(
      STORAGE_KEYS.CONFIG,
      JSON.stringify({
        uaSelect: dom.uaSelect.value,
        customUa: dom.customUaInput.value,
        mode: dom.modeSelect.value,
        nodeConcurrent: dom.nodeConcurrentInput.value,
        latencyTimeoutSec: dom.latencyTimeoutInput.value,
        timeoutSec: dom.timeoutInput.value,
        uploadTimeoutSec: dom.uploadTimeoutInput.value,
        serverUrl: dom.serverUrlInput.value,
        uploadUrl: dom.uploadUrlInput.value,
        downloadSizeMb: dom.downloadSizeInput.value,
        uploadSizeMb: dom.uploadSizeInput.value,
        filterRegex: dom.filterRegexInput.value,
        blockKeywords: dom.blockKeywordsInput.value,
        sortBy: appState.sortBy,
        sortDir: appState.sortDir,
        theme: appState.theme,
        cellDisplay: appState.cellDisplay,
        configCollapsed: appState.configCollapsed,
        autoCheckUpdate: appState.autoCheckUpdate,
        skippedUpdateVersion: appState.skippedUpdateVersion,
        exportReachableOnly: Boolean(dom.exportReachableOnlyCheckbox?.checked),
        exportRename: Boolean(dom.exportRenameCheckbox?.checked),
        exportTemplate: dom.exportTemplateSelect?.value || 'proxies',
      })
    );
  } catch {
    // Ignore storage quota issues.
  }
}

async function persistSecureConfigPrefs() {
  if (!window.desktopAPI?.saveSecurePrefs) return;
  const rawInput = String(dom.configInput.value || '').trim();
  // Keep multi-line pasted YAML/node blobs in memory only instead of persisting across restarts.
  const singleLineInput = rawInput.includes('\n') || rawInput.length > 2048 ? '' : rawInput;
  try {
    await window.desktopAPI.saveSecurePrefs({
      configInput: singleLineInput,
      recentConfigs: appState.recentConfigs,
    });
  } catch {
    // Ignore encryption backend errors gracefully.
  }
}

function recordRecentConfig(rawValue) {
  const value = String(rawValue || '').trim();
  if (!value || value.length > 2048 || value.includes('\n')) {
    return;
  }
  const label = maskConfigSourceLabel(value);
  appState.recentConfigs = [
    { value, label, updatedAt: Date.now() },
    ...appState.recentConfigs.filter((item) => item.value !== value),
  ].slice(0, 6);
  void persistSecureConfigPrefs();
}

function loadHistoryFromLocalStorage() {
  try {
    const rawHist = localStorage.getItem(STORAGE_KEYS.HISTORY);
    if (rawHist) {
      const parsed = JSON.parse(rawHist);
      if (Array.isArray(parsed)) {
        // Ensure legacy history entries never retain raw proxyConfig credentials in plaintext localStorage.
        const sanitized = parsed.slice(0, 5).map((run) => ({
          ...run,
          results: sanitizeResultsForHistory(run?.results),
        }));
        appState.historyRuns = sanitized;
        localStorage.setItem(STORAGE_KEYS.HISTORY, JSON.stringify(sanitized));
      }
    }
  } catch {
    appState.historyRuns = [];
  }
}

function saveRunToHistory() {
  if (!Array.isArray(appState.results) || appState.results.length === 0) {
    return;
  }
  const sites = getDisplayedSites();
  const stats = computeSummaryStats(appState.results, sites);
  const existingIdx = appState.currentHistoryId
    ? appState.historyRuns.findIndex((r) => r.id === appState.currentHistoryId)
    : -1;
  const entryId = existingIdx >= 0 ? appState.currentHistoryId : appState.jobId || `hist-${Date.now()}`;
  const entry = {
    id: entryId,
    jobId: appState.jobId || '',
    timestamp: Date.now(),
    sourceLabel: maskConfigSourceLabel(dom.configInput.value),
    mode: appState.mode,
    hasRetest: Boolean(appState.isRetest || appState.hasRetested),
    sites,
    stats,
    elapsedMs: appState.elapsedMs,
    results: sanitizeResultsForHistory(appState.results),
  };
  appState.currentHistoryId = entryId;
  appState.historyRuns = [entry, ...appState.historyRuns.filter((r) => r.id !== entryId)].slice(0, 5);
  persistHistoryRuns();
  updateHistoryButtonBadge();
}

function persistHistoryRuns() {
  const originalCount = appState.historyRuns.length;
  if (originalCount === 0) {
    localStorage.removeItem(STORAGE_KEYS.HISTORY);
    return;
  }
  let runs = [...appState.historyRuns];
  while (runs.length > 0) {
    try {
      localStorage.setItem(STORAGE_KEYS.HISTORY, JSON.stringify(runs));
      appState.historyRuns = runs;
      if (runs.length < originalCount) {
        showBanner(`本地存储空间有限，历史记录已自动精简至最近 ${runs.length} 次。`, 'info');
      }
      return;
    } catch {
      runs.pop();
    }
  }
  if (originalCount > 0) {
    showBanner('本地存储空间已满，无法保存本次历史记录。', 'error');
  }
}

function updateHistoryButtonBadge() {
  const count = appState.historyRuns.length;
  dom.historyBtn.textContent = count > 0 ? `历史记录 (${count})` : '历史记录';
}

async function loadSavedPreferences(defaultSites, defaultServerUrl) {
  let savedSites = null;
  try {
    const rawSites = localStorage.getItem(STORAGE_KEYS.SITES);
    if (rawSites) {
      const parsed = JSON.parse(rawSites);
      if (Array.isArray(parsed) && parsed.length > 0) {
        savedSites = parsed;
      }
    }
  } catch {
    savedSites = null;
  }

  if (savedSites) {
    const existingIds = new Set(savedSites.map((s) => s.id));
    for (const def of defaultSites) {
      if (!existingIds.has(def.id)) {
        savedSites.push(def);
      }
    }
    appState.sites = savedSites;
  } else {
    appState.sites = defaultSites;
  }

  let legacyConfigInput = '';
  try {
    const rawCfg = localStorage.getItem(STORAGE_KEYS.CONFIG);
    if (rawCfg) {
      const cfg = JSON.parse(rawCfg);
      if (typeof cfg.configInput === 'string' && cfg.configInput) {
        legacyConfigInput = cfg.configInput;
      }
      if (cfg.uaSelect) dom.uaSelect.value = cfg.uaSelect;
      if (cfg.customUa) dom.customUaInput.value = cfg.customUa;
      if (cfg.mode) dom.modeSelect.value = cfg.mode;
      if (cfg.nodeConcurrent) dom.nodeConcurrentInput.value = cfg.nodeConcurrent;
      if (cfg.latencyTimeoutSec) dom.latencyTimeoutInput.value = cfg.latencyTimeoutSec;
      if (cfg.timeoutSec) dom.timeoutInput.value = cfg.timeoutSec;
      if (cfg.uploadTimeoutSec) dom.uploadTimeoutInput.value = cfg.uploadTimeoutSec;
      if (cfg.serverUrl && cfg.serverUrl !== 'https://speed.cloudflare.com') {
        dom.serverUrlInput.value = cfg.serverUrl;
      }
      if (cfg.uploadUrl) dom.uploadUrlInput.value = cfg.uploadUrl;
      if (cfg.downloadSizeMb) dom.downloadSizeInput.value = cfg.downloadSizeMb;
      if (cfg.uploadSizeMb) dom.uploadSizeInput.value = cfg.uploadSizeMb;
      if (cfg.filterRegex) dom.filterRegexInput.value = cfg.filterRegex;
      if (cfg.blockKeywords) dom.blockKeywordsInput.value = cfg.blockKeywords;
      if (cfg.sortBy) appState.sortBy = cfg.sortBy;
      if (cfg.sortDir === 'asc' || cfg.sortDir === 'desc') appState.sortDir = cfg.sortDir;
      if (cfg.theme === 'auto' || cfg.theme === 'light' || cfg.theme === 'dark') {
        appState.theme = cfg.theme;
      }
      if (cfg.cellDisplay === 'full' || cfg.cellDisplay === 'latency' || cfg.cellDisplay === 'region') {
        appState.cellDisplay = cfg.cellDisplay;
      }
      if (typeof cfg.configCollapsed === 'boolean') {
        appState.configCollapsed = cfg.configCollapsed;
      }
      if (typeof cfg.autoCheckUpdate === 'boolean') {
        appState.autoCheckUpdate = cfg.autoCheckUpdate;
      }
      if (typeof cfg.skippedUpdateVersion === 'string') {
        appState.skippedUpdateVersion = cfg.skippedUpdateVersion.trim();
      }
      if (typeof cfg.exportReachableOnly === 'boolean' && dom.exportReachableOnlyCheckbox) {
        dom.exportReachableOnlyCheckbox.checked = cfg.exportReachableOnly;
      }
      if (typeof cfg.exportRename === 'boolean' && dom.exportRenameCheckbox) {
        dom.exportRenameCheckbox.checked = cfg.exportRename;
      }
      if (cfg.exportTemplate && dom.exportTemplateSelect) {
        dom.exportTemplateSelect.value = cfg.exportTemplate;
      }
    }
  } catch {
    // Ignore malformed saved config.
  }

  // Load & migrate sensitive inputs via OS-encrypted safeStorage (N2 Option A).
  let legacyRecents = [];
  try {
    const rawRecents = localStorage.getItem(STORAGE_KEYS.RECENTS);
    if (rawRecents) {
      const parsed = JSON.parse(rawRecents);
      if (Array.isArray(parsed)) legacyRecents = parsed.slice(0, 6);
    }
  } catch {
    legacyRecents = [];
  }

  try {
    const sec = (await window.desktopAPI?.loadSecurePrefs?.()) || { available: false, configInput: '', recentConfigs: [] };
    appState.securePrefsAvailable = Boolean(sec.available);
    const chosenInput = sec.configInput || legacyConfigInput;
    if (chosenInput && !dom.configInput.value) {
      dom.configInput.value = chosenInput;
    }
    appState.recentConfigs = (sec.recentConfigs && sec.recentConfigs.length > 0 ? sec.recentConfigs : legacyRecents).map((r) => ({
      ...r,
      label: maskConfigSourceLabel(r?.value || r?.label || ''),
    }));
    if ((legacyConfigInput || legacyRecents.length > 0) && sec.available) {
      await persistSecureConfigPrefs();
    }
  } catch {
    appState.recentConfigs = legacyRecents;
  }

  // Remove legacy plaintext credentials from localStorage immediately.
  localStorage.removeItem(STORAGE_KEYS.RECENTS);
  if (legacyConfigInput) {
    savePreferences();
  }

  if (!dom.serverUrlInput.value) {
    dom.serverUrlInput.value = defaultServerUrl;
  }
  if (!dom.uploadUrlInput.value) {
    dom.uploadUrlInput.value = appState.defaultUploadUrl;
  }
  applyTheme(appState.theme);
  if (dom.autoCheckUpdateCheckbox) {
    dom.autoCheckUpdateCheckbox.checked = appState.autoCheckUpdate;
  }
  syncConfigAreaCollapse();
  syncModeSegmented();
  syncCellDisplaySegmented();
  syncUaInputVisibility();
  syncModeHints();
  syncExportModalHints();
  syncConfigFriendlyLabel();
  syncAdvancedModifiedIndicator();
}

function syncConfigAreaCollapse() {
  if (!dom.collapsibleConfigArea || !dom.toggleConfigAreaBtn) return;
  dom.collapsibleConfigArea.classList.toggle('collapsed', appState.configCollapsed);
  dom.toggleConfigAreaBtn.textContent = appState.configCollapsed ? '展开配置 ▾' : '收起配置 ▴';
}

function isAdvancedModified() {
  const defaultServer = appState.defaultServerUrl || '';
  const defaultUpload = appState.defaultUploadUrl || CLOUDFLARE_UPLOAD_URL;
  return (
    String(dom.nodeConcurrentInput.value) !== '6' ||
    String(dom.latencyTimeoutInput.value) !== '4' ||
    String(dom.timeoutInput.value) !== '5' ||
    String(dom.uploadTimeoutInput.value) !== '15' ||
    String(dom.downloadSizeInput.value) !== '20' ||
    String(dom.uploadSizeInput.value) !== '10' ||
    (dom.filterRegexInput.value || '.+') !== '.+' ||
    Boolean((dom.blockKeywordsInput.value || '').trim()) ||
    (defaultServer && dom.serverUrlInput.value !== defaultServer) ||
    (defaultUpload && dom.uploadUrlInput.value !== defaultUpload)
  );
}

function syncMoreMenuDot() {
  if (!dom.moreMenuDot) return;
  const hasAdvancedMod = Boolean(dom.advancedModifiedDot && !dom.advancedModifiedDot.classList.contains('hidden'));
  const hasUpdate = Boolean(dom.updateAvailableDot && !dom.updateAvailableDot.classList.contains('hidden'));
  dom.moreMenuDot.classList.toggle('hidden', !(hasAdvancedMod || hasUpdate));
}

function closeMoreMenu() {
  if (!dom.moreMenuDropdown) return;
  dom.moreMenuDropdown.classList.add('hidden');
  dom.moreMenuBtn?.setAttribute('aria-expanded', 'false');
}

function syncAdvancedModifiedIndicator() {
  if (!dom.advancedModifiedDot) return;
  dom.advancedModifiedDot.classList.toggle('hidden', !isAdvancedModified());
  syncMoreMenuDot();
}

function resetAdvancedDefaults() {
  dom.nodeConcurrentInput.value = '6';
  dom.latencyTimeoutInput.value = '4';
  dom.timeoutInput.value = '5';
  dom.uploadTimeoutInput.value = '15';
  dom.downloadSizeInput.value = '20';
  dom.uploadSizeInput.value = '10';
  dom.filterRegexInput.value = '.+';
  dom.blockKeywordsInput.value = '';
  dom.serverUrlInput.value = appState.defaultServerUrl || '';
  dom.uploadUrlInput.value = appState.defaultUploadUrl || CLOUDFLARE_UPLOAD_URL;
  syncAdvancedModifiedIndicator();
  savePreferences();
  showToast('已恢复全部高级参数为默认值', 'ok');
}

function applyTheme(theme) {
  const valid = theme === 'light' || theme === 'dark' ? theme : 'auto';
  appState.theme = valid;
  if (valid === 'auto') {
    delete document.documentElement.dataset.theme;
  } else {
    document.documentElement.dataset.theme = valid;
  }
  if (dom.themeToggleBtn) {
    const labelMap = { auto: '主题: 自动', light: '主题: 浅色', dark: '主题: 深色' };
    dom.themeToggleBtn.textContent = labelMap[valid];
  }
}

function syncModeSegmented() {
  const mode = dom.modeSelect.value || 'fast';
  if (!dom.modeSegmented) return;
  for (const btn of dom.modeSegmented.querySelectorAll('.seg-btn')) {
    btn.classList.toggle('active', btn.dataset.mode === mode);
  }
}

function syncCellDisplaySegmented() {
  if (!dom.cellDisplaySegmented) return;
  for (const btn of dom.cellDisplaySegmented.querySelectorAll('.seg-btn')) {
    btn.classList.toggle('active', btn.dataset.display === appState.cellDisplay);
  }
}

function resolveFriendlyConfigName(rawValue) {
  const value = String(rawValue || '').trim();
  if (!value) return '';
  const matchedProfile = (appState.localProfiles || []).find(
    (p) => p && p.filePath && p.filePath.toLowerCase() === value.toLowerCase()
  );
  if (matchedProfile) {
    return `${matchedProfile.source} · ${matchedProfile.name}`;
  }
  if (value.length > 42 && (value.includes('\\') || value.includes('/'))) {
    return maskConfigSourceLabel(value);
  }
  return '';
}

function syncConfigFriendlyLabel() {
  if (!dom.configFriendlyBadge || !dom.configInputWrap) return;
  const raw = String(dom.configInput.value || '').trim();
  const isFocused = document.activeElement === dom.configInput;
  const friendly = resolveFriendlyConfigName(raw);
  if (friendly && !isFocused) {
    dom.configFriendlyBadge.textContent = friendly;
    dom.configFriendlyBadge.title = `${raw}\n（点击编辑原始路径）`;
    dom.configFriendlyBadge.classList.remove('hidden');
    dom.configInputWrap.classList.add('has-friendly');
  } else {
    dom.configFriendlyBadge.classList.add('hidden');
    dom.configInputWrap.classList.remove('has-friendly');
  }
}

function syncModeHints() {
  const mode = dom.modeSelect.value;
  if (mode === 'full' && !dom.uploadUrlInput.value.trim()) {
    dom.uploadUrlInput.value = appState.defaultUploadUrl;
  }
  dom.fullModeHint.classList.toggle('hidden', mode !== 'full');
}

function syncUaInputVisibility() {
  if (dom.uaSelect.value === 'custom') {
    dom.customUaInput.classList.remove('hidden');
  } else {
    dom.customUaInput.classList.add('hidden');
  }
}

function getEffectiveUserAgent() {
  if (dom.uaSelect.value === 'custom') {
    return dom.customUaInput.value.trim();
  }
  return dom.uaSelect.value;
}

function buildAuthHeaders(extraHeaders = {}) {
  const headers = { ...extraHeaders };
  if (appState.authToken) {
    headers.Authorization = `Bearer ${appState.authToken}`;
  }
  return headers;
}

async function apiRequest(path, options = {}) {
  const resp = await fetch(`${appState.backendUrl}${path}`, {
    ...options,
    headers: buildAuthHeaders({
      'Content-Type': 'application/json',
      ...(options.headers || {}),
    }),
  });
  const text = await resp.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!resp.ok) {
    const msg = data?.error?.message || text || `HTTP ${resp.status}`;
    throw new ApiError(msg, resp.status, data?.error?.code || '');
  }
  return data;
}

const STREAMING_SITE_IDS = new Set(['netflix', 'youtube', 'disney', 'tiktok', 'primevideo']);
let streamingMenuOpen = false;

document.addEventListener('click', (e) => {
  if (!streamingMenuOpen) return;
  const wrap = document.getElementById('streamingSitesWrap');
  if (wrap && !wrap.contains(e.target)) {
    streamingMenuOpen = false;
    const menu = wrap.querySelector('.streaming-dropdown');
    if (menu) menu.classList.add('hidden');
  }
});

function renderSiteChips() {
  dom.siteChipsContainer.innerHTML = '';

  const mainSites = [];
  const streamingSites = [];
  for (const site of appState.sites) {
    if (site.builtin && STREAMING_SITE_IDS.has(site.id)) {
      streamingSites.push(site);
    } else {
      mainSites.push(site);
    }
  }

  for (const site of mainSites) {
    const label = createEl('label', `site-chip${site.enabled ? ' active' : ''}`);
    label.title = site.url;

    const checkbox = document.createElement('input');
    checkbox.type = 'checkbox';
    checkbox.checked = Boolean(site.enabled);
    checkbox.addEventListener('change', () => {
      site.enabled = checkbox.checked;
      savePreferences();
      renderSiteChips();
      renderQuickFilterChips();
    });

    const text = createEl('span', '', site.name);
    label.append(checkbox, text);

    if (!site.builtin) {
      const delBtn = createEl('button', 'site-remove', '×');
      delBtn.type = 'button';
      delBtn.title = `删除 ${site.name}`;
      delBtn.setAttribute('aria-label', `删除自定义站点 ${site.name}`);
      delBtn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        appState.sites = appState.sites.filter((s) => s.id !== site.id);
        if (appState.siteFilter === `site:${site.id}`) {
          appState.siteFilter = '';
        }
        savePreferences();
        renderSiteChips();
        renderQuickFilterChips();
      });
      label.appendChild(delBtn);
    }

    dom.siteChipsContainer.appendChild(label);
  }

  if (streamingSites.length > 0) {
    const enabledCount = streamingSites.filter((s) => s.enabled).length;
    const wrap = createEl('div', 'config-menu-wrap');
    wrap.id = 'streamingSitesWrap';

    const toggleBtn = createEl(
      'button',
      `btn btn-sm streaming-toggle-btn${enabledCount > 0 ? ' has-active' : ''}`,
      enabledCount > 0 ? `流媒体 (${enabledCount}) ▾` : '流媒体 ▾'
    );
    toggleBtn.type = 'button';
    toggleBtn.title = '选择要检测的流媒体平台（Netflix / YouTube / Disney+ / TikTok / Prime Video）';
    toggleBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      streamingMenuOpen = !streamingMenuOpen;
      menu.classList.toggle('hidden', !streamingMenuOpen);
    });

    const menu = createEl('div', `config-dropdown streaming-dropdown${streamingMenuOpen ? '' : ' hidden'}`);
    for (const site of streamingSites) {
      const row = createEl('label', 'streaming-option');
      row.title = site.url;
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = Boolean(site.enabled);
      cb.addEventListener('change', () => {
        site.enabled = cb.checked;
        savePreferences();
        renderSiteChips();
        renderQuickFilterChips();
      });
      row.append(cb, createEl('span', '', site.name));
      menu.appendChild(row);
    }

    wrap.append(toggleBtn, menu);
    dom.siteChipsContainer.appendChild(wrap);
  }
}

function renderQuickFilterChips() {
  const activeSites = appState.activeSitesForResults.length > 0
    ? appState.activeSitesForResults
    : appState.sites.filter((s) => s.enabled);

  const stats = computeSummaryStats(appState.results, activeSites);
  const hasResults = appState.results.length > 0;
  const items = [
    { key: 'all', label: '全部', count: hasResults ? stats.total : null },
    { key: 'reachable', label: '基准可达', count: hasResults ? stats.reachableCount : null },
    { key: 'ai_all', label: 'AI 全解锁', count: hasResults && stats.hasAiSites ? stats.aiUnlockedCount : null },
    { key: 'multi_region', label: '多国分流', count: hasResults ? stats.multiRegionCount : null },
  ];

  dom.quickFilterChips.innerHTML = '';
  for (const item of items) {
    const btn = createEl(
      'button',
      `filter-chip${appState.quickFilter === item.key ? ' active' : ''}`,
      item.label
    );
    if (item.count !== null) {
      btn.appendChild(createEl('span', 'chip-count', String(item.count)));
    }
    btn.type = 'button';
    btn.addEventListener('click', () => {
      appState.quickFilter = item.key;
      renderQuickFilterChips();
      renderTableHead();
      renderTableBody();
      updateActionButtons();
    });
    dom.quickFilterChips.appendChild(btn);
  }

  // 站点筛选下拉框（替代冗长的站点按钮列表）
  if (dom.siteFilterSelect) {
    const prevSite = appState.siteFilter;
    dom.siteFilterSelect.innerHTML = '';
    const allOpt = createEl('option', '', '站点: 全部');
    allOpt.value = '';
    dom.siteFilterSelect.appendChild(allOpt);

    const transferOpt = createEl('option', '', '测速正常');
    transferOpt.value = 'transfer_ok';
    dom.siteFilterSelect.appendChild(transferOpt);

    let hasPrev = prevSite === '' || prevSite === 'transfer_ok';
    for (const site of activeSites) {
      const val = `site:${site.id}`;
      const opt = createEl('option', '', `${site.name} 可用`);
      opt.value = val;
      dom.siteFilterSelect.appendChild(opt);
      if (val === prevSite) hasPrev = true;
    }
    appState.siteFilter = hasPrev ? prevSite : '';
    dom.siteFilterSelect.value = appState.siteFilter;
  }

  // 识别国家筛选下拉框（根据当前结果动态生成）
  if (dom.regionFilterSelect) {
    const prevRegion = appState.regionFilter;
    const regionSet = new Set();
    for (const r of appState.results) {
      const { regions } = summarizeResultRegions(r);
      for (const code of regions) regionSet.add(code);
    }
    const sortedRegions = Array.from(regionSet).sort();
    dom.regionFilterSelect.innerHTML = '';
    const allRegOpt = createEl('option', '', '国家: 全部');
    allRegOpt.value = '';
    dom.regionFilterSelect.appendChild(allRegOpt);
    for (const code of sortedRegions) {
      const opt = createEl('option', '', `国家: ${code}`);
      opt.value = code;
      dom.regionFilterSelect.appendChild(opt);
    }
    appState.regionFilter = sortedRegions.includes(prevRegion) ? prevRegion : '';
    dom.regionFilterSelect.value = appState.regionFilter;
  }
}

function getDisplayedSites() {
  if (appState.activeSitesForResults.length > 0) {
    return appState.activeSitesForResults;
  }
  return appState.sites.filter((s) => s.enabled);
}

function renderTableHead() {
  const sites = getDisplayedSites();
  const mode = appState.mode;
  const tr = document.createElement('tr');

  const checkTh = createEl('th', 'col-check sticky-col');
  const selectAllCb = document.createElement('input');
  selectAllCb.type = 'checkbox';
  selectAllCb.title = '全选当前列表节点 (Ctrl+A)';
  selectAllCb.setAttribute('aria-label', '全选当前筛选结果');
  const visible = getFilteredSortedResults();
  selectAllCb.checked = visible.length > 0 && visible.every((r) => appState.selectedNames.has(r.proxyName));
  selectAllCb.addEventListener('change', () => {
    for (const r of visible) {
      if (selectAllCb.checked) {
        appState.selectedNames.add(r.proxyName);
      } else {
        appState.selectedNames.delete(r.proxyName);
      }
    }
    renderTableBody();
    updateActionButtons();
  });
  checkTh.appendChild(selectAllCb);
  tr.appendChild(checkTh);

  tr.appendChild(createEl('th', 'col-expand sticky-col', ''));
  tr.appendChild(createEl('th', 'col-index sticky-col', '#'));
  const nameTh = buildSortHeader('节点名称', 'name');
  nameTh.classList.add('col-name', 'sticky-col');
  tr.appendChild(nameTh);
  tr.appendChild(createEl('th', '', '协议'));
  tr.appendChild(buildSortHeader('基准延迟', 'latency'));

  const regionTh = buildSortHeader('识别国家', 'region');
  const infoTip = createEl('span', 'th-info-tip', 'i');
  infoTip.title = '按单节点直连测试，可能和 Clash Verge 规则模式的结果不同';
  infoTip.addEventListener('click', (e) => e.stopPropagation());
  regionTh.appendChild(infoTip);
  tr.appendChild(regionTh);

  for (const site of sites) {
    tr.appendChild(buildSortHeader(site.name, `site:${site.id}`));
  }

  if (mode !== 'fast') {
    tr.appendChild(buildSortHeader('下载速度', 'download'));
  }
  if (mode === 'full') {
    tr.appendChild(buildSortHeader('上传速度', 'upload'));
  }

  dom.tableHead.innerHTML = '';
  dom.tableHead.appendChild(tr);
}

function buildSortHeader(label, sortKey) {
  const isCurrent = appState.sortBy === sortKey;
  const arrow = isCurrent ? (appState.sortDir === 'asc' ? ' ↑' : ' ↓') : '';
  const th = createEl('th', 'th-sort', `${label}${arrow}`);
  th.tabIndex = 0;
  th.setAttribute(
    'aria-sort',
    isCurrent ? (appState.sortDir === 'asc' ? 'ascending' : 'descending') : 'none'
  );
  th.addEventListener('click', () => toggleSort(sortKey));
  th.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      toggleSort(sortKey);
    }
  });
  return th;
}

function toggleSort(sortKey) {
  if (appState.sortBy === sortKey) {
    appState.sortDir = appState.sortDir === 'asc' ? 'desc' : 'asc';
  } else {
    appState.sortBy = sortKey;
    appState.sortDir = sortKey === 'download' || sortKey === 'upload' ? 'desc' : 'asc';
  }
  savePreferences();
  renderTableHead();
  renderTableBody();
}

function getFilteredSortedResults() {
  const key = [
    appState.quickFilter,
    appState.searchText,
    appState.mode,
    appState.siteFilter,
    appState.regionFilter,
    appState.sortBy,
    appState.sortDir,
    appState.jobStatus,
    appState.isRetest ? 1 : 0,
  ].join('\u0000');

  if (
    filteredCache.resultsRef === appState.results &&
    filteredCache.ver === resultsVersion &&
    filteredCache.len === appState.results.length &&
    filteredCache.key === key
  ) {
    return filteredCache.list;
  }

  const filtered = appState.results.filter((r) =>
    matchesQuickFilter(
      r,
      appState.quickFilter,
      appState.searchText,
      appState.mode,
      appState.siteFilter,
      appState.regionFilter
    )
  );
  // 仅全量测速进行中保持完成顺序，避免行位置频繁跳动；局部复测时保持当前排序避免节点“消失/跳走”
  const list =
    !appState.isRetest && (appState.jobStatus === 'running' || appState.jobStatus === 'starting')
      ? filtered
      : sortResultsList(filtered, appState.sortBy, appState.sortDir);

  filteredCache = {
    key,
    resultsRef: appState.results,
    ver: resultsVersion,
    len: appState.results.length,
    list,
  };
  return list;
}

function resetAllFilters() {
  debouncedSearchRender?.cancel();
  appState.quickFilter = 'all';
  appState.siteFilter = '';
  appState.regionFilter = '';
  appState.searchText = '';
  if (dom.searchInput) dom.searchInput.value = '';
  renderQuickFilterChips();
  renderTableHead();
  renderTableBody();
  updateActionButtons();
}

function closeRowContextMenu() {
  if (dom.rowContextMenu) {
    dom.rowContextMenu.classList.add('hidden');
    dom.rowContextMenu.innerHTML = '';
  }
}

function openRowContextMenu(e, result) {
  if (!dom.rowContextMenu || !result) return;
  e.preventDefault();
  e.stopPropagation();

  const { regions } = summarizeResultRegions(result);
  const firstRegion = regions[0] || '';
  const isExpanded = appState.expandedNames.has(result.proxyName);
  const canRetest = canStartNewJob(appState.jobStatus) && Boolean(appState.backendUrl);

  dom.rowContextMenu.innerHTML = '';
  const addItem = (label, onClick, disabled = false) => {
    const btn = createEl('button', 'context-menu-item', label);
    btn.type = 'button';
    btn.setAttribute('role', 'menuitem');
    btn.disabled = disabled;
    btn.addEventListener('click', () => {
      closeRowContextMenu();
      onClick();
    });
    dom.rowContextMenu.appendChild(btn);
  };

  addItem('复制节点名', async () => {
    await window.desktopAPI.copyText(result.proxyName);
    showToast(`已复制节点名: ${result.proxyName}`, 'ok');
  });
  addItem(
    result.exitIp ? `复制出口 IP (${result.exitIp})` : '复制出口 IP（无）',
    async () => {
      await window.desktopAPI.copyText(result.exitIp);
      showToast(`已复制出口 IP: ${result.exitIp}`, 'ok');
    },
    !result.exitIp
  );
  addItem(
    '在 ipfinal 查看出口 IP ↗',
    () => {
      const target = `https://ipfinal.com/ip?q=${encodeURIComponent(result.exitIp)}`;
      window.desktopAPI?.openExternalUrl?.(target);
    },
    !result.exitIp
  );

  dom.rowContextMenu.appendChild(createEl('div', 'context-menu-sep'));

  addItem(
    '复测此节点',
    () => void handleStartTest({ targetNames: [result.proxyName], isRetest: true }),
    !canRetest
  );
  addItem(
    firstRegion ? `仅看同国家 (${firstRegion})` : '仅看同国家（无）',
    () => {
      appState.regionFilter = firstRegion;
      renderQuickFilterChips();
      renderTableHead();
      renderTableBody();
      updateActionButtons();
    },
    !firstRegion
  );
  addItem(isExpanded ? '收起详情' : '展开详情', () => {
    if (appState.expandedNames.has(result.proxyName)) {
      appState.expandedNames.delete(result.proxyName);
    } else {
      appState.expandedNames.add(result.proxyName);
    }
    renderTableBody();
  });

  dom.rowContextMenu.classList.remove('hidden');
  const rect = dom.rowContextMenu.getBoundingClientRect();
  const x = Math.min(e.clientX, window.innerWidth - rect.width - 10);
  const y = Math.min(e.clientY, window.innerHeight - rect.height - 10);
  dom.rowContextMenu.style.left = `${Math.max(8, x)}px`;
  dom.rowContextMenu.style.top = `${Math.max(8, y)}px`;
}

function syncFilterIndicators(visibleCount) {
  const hasSite = Boolean(appState.siteFilter);
  const hasRegion = Boolean(appState.regionFilter);
  const hasSearch = Boolean((appState.searchText || '').trim());
  const hasAnyFilter = appState.quickFilter !== 'all' || hasSite || hasRegion || hasSearch;

  dom.siteFilterSelect?.classList.toggle('filter-active', hasSite);
  dom.regionFilterSelect?.classList.toggle('filter-active', hasRegion);
  dom.searchInput?.classList.toggle('filter-active', hasSearch);

  if (dom.filterMatchCount) {
    if (hasAnyFilter && appState.results.length > 0) {
      dom.filterMatchCount.textContent = `显示 ${visibleCount} / ${appState.results.length}`;
      dom.filterMatchCount.classList.remove('hidden');
    } else {
      dom.filterMatchCount.classList.add('hidden');
    }
  }
}

function computeRowSignature(result, idx, isExpanded, isSelected, isBusy, isRetesting, cellDisplay, mode, sitesKey) {
  const siteParts = Array.isArray(result.siteResults)
    ? result.siteResults.map((s) => `${s.id}:${s.status}:${s.status_code}:${s.latency_ms}:${s.region || ''}`).join(',')
    : '';
  return [
    idx,
    isExpanded ? 1 : 0,
    isSelected ? 1 : 0,
    isRetesting ? 1 : 0,
    cellDisplay,
    mode,
    isBusy ? 1 : 0,
    sitesKey,
    result.latencyMs ?? '',
    result.latencyStatusCode ?? '',
    result.jitterMs ?? '',
    result.packetLoss ?? '',
    result.exitRegion || '',
    result.latencyError || '',
    result.exitIp || '',
    result.downloadSpeed ?? '',
    result.downloadError || '',
    result.uploadSpeed ?? '',
    result.uploadError || '',
    siteParts,
  ].join('|');
}

function buildNodeRow(result, idx, sites, mode, isExpanded, isSelected, isBusy, isRetesting, sig) {
  const tr = createEl('tr', `node-row${isExpanded ? ' expanded' : ''}${isRetesting ? ' is-retesting' : ''}`);
  tr.dataset.proxyName = result.proxyName;
  tr.dataset.index = String(idx);
  tr.dataset.rowSig = sig;
  tr.setAttribute('aria-expanded', String(isExpanded));

  // Checkbox cell (支持 Shift 连选，事件委托至 tbody)
  const checkTd = createEl('td', 'col-check sticky-col');
  const cb = document.createElement('input');
  cb.type = 'checkbox';
  cb.checked = isSelected;
  cb.dataset.action = 'check';
  cb.setAttribute('aria-label', `选择节点 ${result.proxyName}`);
  checkTd.appendChild(cb);
  tr.appendChild(checkTd);

  // Expand indicator (仅点 ▸ 或节点名展开)
  const expandTd = createEl('td', 'col-expand sticky-col', isExpanded ? '▾' : '▸');
  expandTd.title = isExpanded ? '收起详情' : '展开详情';
  expandTd.tabIndex = 0;
  expandTd.dataset.action = 'expand';
  tr.appendChild(expandTd);

  tr.appendChild(createEl('td', 'col-index sticky-col', `${idx + 1}`));

  const nameTd = createEl('td', 'node-name-cell col-name sticky-col');
  nameTd.title = `${result.proxyName}（点击展开详情，右键更多操作）`;
  nameTd.dataset.action = 'expand-name';
  const nameWrap = createEl('div', 'node-name-wrap');
  nameWrap.appendChild(createEl('span', 'node-name-text', result.proxyName));

  const hoverActions = createEl('span', 'row-hover-actions');
  const quickCopyBtn = createEl('button', 'row-icon-btn', '复制');
  quickCopyBtn.type = 'button';
  quickCopyBtn.title = '复制节点名';
  quickCopyBtn.dataset.action = 'copy';
  const quickRetestBtn = createEl('button', 'row-icon-btn', '复测');
  quickRetestBtn.type = 'button';
  quickRetestBtn.title = '单独复测此节点';
  quickRetestBtn.dataset.action = 'retest';
  quickRetestBtn.disabled = !canStartNewJob(appState.jobStatus) || !appState.backendUrl;
  hoverActions.append(quickCopyBtn, quickRetestBtn);
  nameWrap.appendChild(hoverActions);
  nameTd.appendChild(nameWrap);
  tr.appendChild(nameTd);

  const typeTd = document.createElement('td');
  typeTd.appendChild(createEl('span', 'proto-badge', result.proxyType));
  tr.appendChild(typeTd);

  const latencyTd = createEl('td', 'mono-metric');
  if (isRetesting) {
    latencyTd.appendChild(createEl('span', 'site-badge tone-testing', '复测中...'));
  } else {
    const latencyInfo = classifyLatencyBadge(result);
    const latencyBadge = createEl('span', `site-badge tone-${latencyInfo.tone}`, latencyInfo.text);
    if (latencyInfo.title) {
      latencyBadge.title = latencyInfo.title;
    }
    latencyTd.appendChild(latencyBadge);
  }
  tr.appendChild(latencyTd);

  // Region summary column
  const regionTd = createEl('td', 'region-cell');
  const { regions, multiRegion } = summarizeResultRegions(result);
  if (regions.length > 0) {
    const regBadge = createEl(
      'span',
      `site-badge ${multiRegion ? 'tone-multi' : 'tone-region'}`,
      multiRegion ? `${regions.join('/')} 分流` : regions[0]
    );
    regBadge.title = multiRegion
      ? `各平台识别国家不一致: ${regions.join(' / ')}`
      : `识别国家: ${regions[0]}`;
    regionTd.appendChild(regBadge);
  } else {
    regionTd.appendChild(createEl('span', 'site-badge tone-neutral', '—'));
  }
  tr.appendChild(regionTd);

  // Site check columns
  const siteMap = getSiteResultMap(result);
  for (const site of sites) {
    const td = document.createElement('td');
    const siteRes = siteMap.get(site.id);
    const badge = classifySiteBadge(siteRes, appState.cellDisplay);
    const badgeEl = createEl('span', `site-badge tone-${badge.tone}`, `${badge.symbol} ${badge.text}`);
    if (siteRes) {
      const regText = siteRes.region ? `[${siteRes.region}] ` : '';
      const latText = siteRes.latency_ms > 0 ? ` · ${siteRes.latency_ms}ms` : '';
      badgeEl.title = `${site.name}: ${regText}${siteRes.detail}${latText}${siteRes.error ? ' - ' + siteRes.error : ''}`;
    }
    td.appendChild(badgeEl);
    tr.appendChild(td);
  }

  if (mode !== 'fast') {
    tr.appendChild(buildTransferCell(result.downloadSpeed, result.downloadError, 'download'));
  }

  if (mode === 'full') {
    tr.appendChild(buildTransferCell(result.uploadSpeed, result.uploadError, 'upload'));
  }

  return tr;
}

function toggleRowExpand(proxyName) {
  if (!proxyName) return;
  if (appState.expandedNames.has(proxyName)) {
    appState.expandedNames.delete(proxyName);
  } else {
    appState.expandedNames.add(proxyName);
  }
  renderTableBody();
}

function findResultByName(proxyName) {
  return currentVisibleList.find((r) => r.proxyName === proxyName) || appState.results.find((r) => r.proxyName === proxyName);
}

function wireTableDelegation() {
  if (!dom.tableBody || dom.tableBody.dataset.delegated === '1') return;
  dom.tableBody.dataset.delegated = '1';

  dom.tableBody.addEventListener('click', (e) => {
    const actionEl = e.target.closest('[data-action]');
    if (!actionEl) return;
    const tr = actionEl.closest('tr.node-row');
    const proxyName = tr?.dataset.proxyName;
    if (!proxyName) return;
    const action = actionEl.dataset.action;

    if (action === 'check') {
      e.stopPropagation();
      const list = currentVisibleList;
      const idx = Number(tr.dataset.index);
      const targetChecked = Boolean(actionEl.checked);
      if (e.shiftKey && appState.lastCheckedIndex >= 0 && appState.lastCheckedIndex < list.length && !Number.isNaN(idx)) {
        const start = Math.min(appState.lastCheckedIndex, idx);
        const end = Math.max(appState.lastCheckedIndex, idx);
        for (let i = start; i <= end; i++) {
          if (targetChecked) {
            appState.selectedNames.add(list[i].proxyName);
          } else {
            appState.selectedNames.delete(list[i].proxyName);
          }
        }
        renderTableBody();
      } else {
        if (targetChecked) {
          appState.selectedNames.add(proxyName);
        } else {
          appState.selectedNames.delete(proxyName);
        }
      }
      if (!Number.isNaN(idx)) appState.lastCheckedIndex = idx;
      updateActionButtons();
      renderTableHead();
    } else if (action === 'expand' || action === 'expand-name') {
      e.stopPropagation();
      toggleRowExpand(proxyName);
    } else if (action === 'copy') {
      e.stopPropagation();
      void window.desktopAPI.copyText(proxyName).then(() => {
        showToast(`已复制: ${proxyName}`, 'ok');
      });
    } else if (action === 'retest') {
      e.stopPropagation();
      if (!actionEl.disabled) {
        void handleStartTest({ targetNames: [proxyName], isRetest: true });
      }
    }
  });

  dom.tableBody.addEventListener('keydown', (e) => {
    const actionEl = e.target.closest('[data-action="expand"]');
    if (!actionEl) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      const proxyName = actionEl.closest('tr.node-row')?.dataset.proxyName;
      toggleRowExpand(proxyName);
    }
  });

  dom.tableBody.addEventListener('contextmenu', (e) => {
    const tr = e.target.closest('tr.node-row:not(.pending-row)');
    const proxyName = tr?.dataset.proxyName;
    if (!proxyName) return;
    const result = findResultByName(proxyName);
    if (result) openRowContextMenu(e, result);
  });
}

function renderTableBody() {
  const sites = getDisplayedSites();
  const sitesKey = sites.map((s) => s.id).join(',');
  const mode = appState.mode;
  const list = getFilteredSortedResults();
  currentVisibleList = list;
  syncFilterIndicators(list.length);
  const isBusy = appState.jobStatus === 'running' || appState.jobStatus === 'starting';
  const completedSet = new Set(appState.results.map((r) => r.proxyName));
  const pendingList =
    isBusy && !appState.isRetest && Array.isArray(appState.pendingProxies)
      ? appState.pendingProxies.filter((p) => p && !completedSet.has(p.name))
      : [];

  if (appState.results.length === 0 && pendingList.length === 0) {
    dom.tableBody.innerHTML = '';
    dom.emptyState.classList.remove('hidden');
    return;
  }

  dom.emptyState.classList.add('hidden');
  const colSpan = 7 + sites.length + (mode !== 'fast' ? 1 : 0) + (mode === 'full' ? 1 : 0);

  // Preserve keyboard focus across row updates/expansions
  const activeEl = document.activeElement;
  let focusRestore = null;
  if (activeEl && dom.tableBody.contains(activeEl)) {
    const activeTr = activeEl.closest('tr.node-row');
    const activeAction = activeEl.dataset?.action;
    if (activeTr?.dataset.proxyName && activeAction) {
      focusRestore = { proxyName: activeTr.dataset.proxyName, action: activeAction };
    }
  }

  // Index existing DOM rows for in-place incremental reconciliation
  const existingRows = new Map();
  const existingDetails = new Map();
  for (const child of Array.from(dom.tableBody.children)) {
    if (child.dataset.detailFor) {
      existingDetails.set(child.dataset.detailFor, child);
    } else if (child.dataset.proxyName && child.classList.contains('node-row') && !child.classList.contains('pending-row')) {
      existingRows.set(child.dataset.proxyName, child);
    }
  }

  const desiredNodes = [];

  list.forEach((result, idx) => {
    const isExpanded = appState.expandedNames.has(result.proxyName);
    const isSelected = appState.selectedNames.has(result.proxyName);
    const isRetesting = isBusy && appState.isRetest && appState.retestingNames.has(result.proxyName);
    const sig = computeRowSignature(result, idx, isExpanded, isSelected, isBusy, isRetesting, appState.cellDisplay, mode, sitesKey);

    let tr = existingRows.get(result.proxyName);
    if (tr && tr.dataset.rowSig === sig) {
      existingRows.delete(result.proxyName);
    } else {
      tr = buildNodeRow(result, idx, sites, mode, isExpanded, isSelected, isBusy, isRetesting, sig);
    }
    desiredNodes.push(tr);

    if (isExpanded) {
      let detailTr = existingDetails.get(result.proxyName);
      if (detailTr && detailTr.dataset.detailSig === sig) {
        existingDetails.delete(result.proxyName);
      } else {
        detailTr = buildDetailRow(result, colSpan);
        detailTr.dataset.detailFor = result.proxyName;
        detailTr.dataset.detailSig = sig;
      }
      desiredNodes.push(detailTr);
    }
  });

  // 测速进行中：展示尚未完成的排队中/测试中节点
  if (pendingList.length > 0 && appState.quickFilter === 'all' && !appState.siteFilter && !appState.regionFilter) {
    const query = (appState.searchText || '').trim().toLowerCase();
    const concurrency = Math.max(1, Number(dom.nodeConcurrentInput?.value) || 6);
    const visiblePending = query
      ? pendingList.filter((p) =>
          `${p.name || ''} ${p.type || ''} ${p.server || ''}`.toLowerCase().includes(query)
        )
      : pendingList;

    visiblePending.forEach((p, pIdx) => {
      const tr = createEl('tr', 'node-row pending-row');
      tr.appendChild(createEl('td', 'col-check sticky-col', ''));
      tr.appendChild(createEl('td', 'col-expand sticky-col', '·'));
      tr.appendChild(createEl('td', 'col-index sticky-col', `${list.length + pIdx + 1}`));
      const nameTd = createEl('td', 'node-name-cell col-name sticky-col', p.name);
      nameTd.title = p.name;
      tr.appendChild(nameTd);

      const typeTd = document.createElement('td');
      typeTd.appendChild(createEl('span', 'proto-badge', p.type || 'Proxy'));
      tr.appendChild(typeTd);

      const statusTd = document.createElement('td');
      statusTd.colSpan = Math.max(1, colSpan - 5);
      const isTestingNow = pIdx < concurrency;
      statusTd.appendChild(
        createEl(
          'span',
          `site-badge ${isTestingNow ? 'tone-testing' : 'tone-neutral'}`,
          isTestingNow ? '测试中...' : '排队中'
        )
      );
      tr.appendChild(statusTd);
      desiredNodes.push(tr);
    });
  }

  if (list.length === 0 && pendingList.length === 0) {
    const emptyRow = document.createElement('tr');
    const td = createEl('td', 'empty-filter-cell');
    td.colSpan = colSpan;
    const wrap = createEl('div', 'empty-filter-wrap');
    wrap.appendChild(createEl('span', '', '当前筛选条件下没有匹配的节点'));
    const clearBtn = createEl('button', 'btn btn-sm', '清除所有筛选');
    clearBtn.type = 'button';
    clearBtn.addEventListener('click', resetAllFilters);
    wrap.appendChild(clearBtn);
    td.appendChild(wrap);
    emptyRow.appendChild(td);
    desiredNodes.push(emptyRow);
  }

  // Reconcile children in place without wiping unchanged rows
  const desiredSet = new Set(desiredNodes);
  for (const child of Array.from(dom.tableBody.children)) {
    if (!desiredSet.has(child)) {
      child.remove();
    }
  }
  let cursor = dom.tableBody.firstChild;
  for (const node of desiredNodes) {
    if (node === cursor) {
      cursor = cursor.nextSibling;
    } else {
      dom.tableBody.insertBefore(node, cursor);
    }
  }

  if (focusRestore) {
    const targetRow = dom.tableBody.querySelector(
      `tr.node-row[data-proxy-name="${CSS.escape(focusRestore.proxyName)}"]`
    );
    const targetEl = targetRow?.querySelector(`[data-action="${focusRestore.action}"]`);
    if (targetEl && document.activeElement !== targetEl) {
      targetEl.focus({ preventScroll: true });
    }
  }
}

function buildDetailRow(result, colSpan) {
  const detailTr = createEl('tr', 'detail-row');
  const td = document.createElement('td');
  td.colSpan = colSpan;

  const layout = createEl('div', 'detail-layout');

  // 1. 出口 IP 与分流归属（优先展示，最实用）
  const { regions: detailRegions, multiRegion: detailMulti } = summarizeResultRegions(result);
  if (result.exitIp || detailRegions.length > 0) {
    layout.appendChild(createEl('h4', 'detail-section-title', '出口 IP 与分流归属'));
    const ipGrid = createEl('div', 'metrics-detail-grid');

    const exitIpCard = createEl('div', 'metric-detail-item');
    exitIpCard.appendChild(createEl('span', 'metric-detail-label', '真实出口 IP'));
    const ipValRow = createEl('div', 'exit-ip-actions');
    ipValRow.appendChild(createEl('span', 'metric-detail-value mono-metric', result.exitIp || '—'));
    if (result.exitIp) {
      const ipfinalBtn = createEl('button', 'link-pill-btn', 'ipfinal ↗');
      ipfinalBtn.type = 'button';
      ipfinalBtn.title = `在浏览器中查看 https://ipfinal.com/ip?q=${result.exitIp}`;
      ipfinalBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        const target = `https://ipfinal.com/ip?q=${encodeURIComponent(result.exitIp)}`;
        if (window.desktopAPI && typeof window.desktopAPI.openExternalUrl === 'function') {
          window.desktopAPI.openExternalUrl(target);
        }
      });
      ipValRow.appendChild(ipfinalBtn);
    }
    exitIpCard.appendChild(ipValRow);
    ipGrid.appendChild(exitIpCard);

    const regItem = createEl('div', 'metric-detail-item');
    regItem.appendChild(createEl('span', 'metric-detail-label', '识别国家汇总'));
    regItem.appendChild(
      createEl(
        'span',
        'metric-detail-value',
        detailRegions.length > 0 ? `${detailRegions.join(' / ')}${detailMulti ? '（多国分流）' : '（一致）'}` : '—'
      )
    );
    ipGrid.appendChild(regItem);
    layout.appendChild(ipGrid);
  }

  // 2. 节点信息与快捷操作（含单节点复测）
  const footer = createEl('div', 'detail-footer');
  const testedMeta = result.lastTestedAt
    ? ` · 更新于 ${new Date(result.lastTestedAt).toLocaleTimeString()} (${result.lastTestedMode || appState.mode})`
    : '';
  const endpointText = `节点地址: ${result.server || '未知'}${result.port ? ':' + result.port : ''} · 协议: ${result.proxyType}${testedMeta}`;
  footer.appendChild(createEl('span', 'mono-metric', endpointText));

  const actions = createEl('div', 'detail-actions');
  const retestOneBtn = createEl('button', 'btn btn-sm', '复测此节点');
  retestOneBtn.type = 'button';
  retestOneBtn.disabled = !canStartNewJob(appState.jobStatus) || !appState.backendUrl;
  retestOneBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    void handleStartTest({ targetNames: [result.proxyName], isRetest: true });
  });

  const copyNameBtn = createEl('button', 'btn btn-sm', '复制节点名');
  copyNameBtn.type = 'button';
  copyNameBtn.addEventListener('click', async (e) => {
    e.stopPropagation();
    await window.desktopAPI.copyText(result.proxyName);
    copyNameBtn.textContent = '已复制';
    setTimeout(() => {
      copyNameBtn.textContent = '复制节点名';
    }, 1200);
  });

  const copyConfigBtn = createEl('button', 'btn btn-sm', '复制节点配置 JSON');
  copyConfigBtn.type = 'button';
  copyConfigBtn.addEventListener('click', async (e) => {
    e.stopPropagation();
    await window.desktopAPI.copyText(JSON.stringify(result.proxyConfig || {}, null, 2));
    copyConfigBtn.textContent = '已复制';
    setTimeout(() => {
      copyConfigBtn.textContent = '复制节点配置 JSON';
    }, 1200);
  });

  actions.append(retestOneBtn, copyNameBtn, copyConfigBtn);
  footer.appendChild(actions);
  layout.appendChild(footer);

  // 3. 网络质量与传输详情
  layout.appendChild(createEl('h4', 'detail-section-title', '网络质量与传输详情'));
  const metricsGrid = createEl('div', 'metrics-detail-grid');
  const baselineStatusText =
    result.latencyMs > 0 && result.packetLoss < 100
      ? '正常'
      : Number(result.latencyStatusCode) >= 400
        ? `HTTP ${result.latencyStatusCode} 拦截`
        : result.latencyError === '连接超时'
          ? '连接超时'
          : '连接失败';
  const dlMergedHint =
    result.downloadMeasuredAt && result.lastTestedAt && result.downloadMeasuredAt !== result.lastTestedAt
      ? `（沿用 ${new Date(result.downloadMeasuredAt).toLocaleTimeString()}）`
      : '';
  const ulMergedHint =
    result.uploadMeasuredAt && result.lastTestedAt && result.uploadMeasuredAt !== result.lastTestedAt
      ? `（沿用 ${new Date(result.uploadMeasuredAt).toLocaleTimeString()}）`
      : '';
  const metricPairs = [
    ['基准测速状态', baselineStatusText],
    ['基准平均延迟', formatLatencyMs(result.latencyMs)],
    ['抖动 (Jitter)', result.jitterMs > 0 ? `${result.jitterMs}ms` : '0ms'],
    ['丢包率', `${Number(result.packetLoss || 0).toFixed(1)}%`],
  ];
  if (appState.mode !== 'fast') {
    metricPairs.push([`下载速度${dlMergedHint}`, result.downloadError ? '失败' : formatSpeedBps(result.downloadSpeed)]);
    metricPairs.push(['下载数据量 / 耗时', `${formatBytes(result.downloadSize)} / ${result.downloadTimeMs || 0}ms`]);
  }
  if (appState.mode === 'full') {
    metricPairs.push([`上传速度${ulMergedHint}`, result.uploadError ? '失败' : formatSpeedBps(result.uploadSpeed)]);
    metricPairs.push(['上传数据量 / 耗时', `${formatBytes(result.uploadSize)} / ${result.uploadTimeMs || 0}ms`]);
  }
  for (const [label, value] of metricPairs) {
    const box = createEl('div', 'metric-box');
    box.appendChild(createEl('div', 'metric-box-label', label));
    box.appendChild(createEl('div', 'metric-box-value', value));
    metricsGrid.appendChild(box);
  }
  layout.appendChild(metricsGrid);

  if (result.latencyError && result.latencyMs <= 0) {
    const isHttpWarn = Number(result.latencyStatusCode) >= 400;
    const box = createEl('div', `transfer-error-box ${isHttpWarn ? 'tone-warn' : 'tone-err'}`);
    box.appendChild(
      createEl(
        'div',
        'transfer-error-title',
        isHttpWarn
          ? `基准测速地址返回 HTTP ${result.latencyStatusCode}（仅表示测速源异常或拒访，站点结果为独立实测）`
          : '基准测速地址连接失败（仅反映测速源连通性；若站点显示可用，节点仍可用于对应站点）'
      )
    );
    box.appendChild(createEl('div', 'transfer-error-raw', result.latencyError));
    layout.appendChild(box);
  }
  if (result.downloadError) {
    layout.appendChild(buildTransferErrorBox(result.downloadError, 'download'));
  }
  if (result.uploadError) {
    layout.appendChild(buildTransferErrorBox(result.uploadError, 'upload'));
  }

  // 4. 站点连通性与 AI 解锁详情（默认收起，避免与表格重复占屏）
  if (Array.isArray(result.siteResults) && result.siteResults.length > 0) {
    const details = createEl('details', 'detail-collapsible');
    details.appendChild(createEl('summary', '', `站点连通性与 AI 解锁详情（${result.siteResults.length} 个站点）`));
    const grid = createEl('div', 'site-detail-grid');

    for (const site of result.siteResults) {
      const card = createEl('div', 'site-detail-card');
      const head = createEl('div', 'site-detail-head');
      head.appendChild(createEl('span', 'site-detail-name', site.name));

      const badge = classifySiteBadge(site, 'full');
      const statusText =
        site.status === 'available' ? '可用' : site.status === 'blocked' ? '受限 / 拦截' : '失败';
      const regionSuffix = site.region ? ` · ${site.region}` : '';
      head.appendChild(createEl('span', `site-badge tone-${badge.tone}`, `${badge.symbol} ${statusText}${regionSuffix}`));
      card.appendChild(head);

      const urlEl = createEl('div', 'site-detail-url', site.url);
      urlEl.title = site.url;
      card.appendChild(urlEl);

      const meta = createEl('div', 'site-detail-meta');
      meta.appendChild(createEl('span', '', site.detail || '—'));
      meta.appendChild(
        createEl('span', 'mono-metric', site.latency_ms > 0 ? `${site.latency_ms}ms` : '—')
      );
      card.appendChild(meta);

      if (site.error) {
        card.appendChild(createEl('div', 'error-inline', site.error));
      }

      grid.appendChild(card);
    }
    details.appendChild(grid);
    layout.appendChild(details);
  }

  td.appendChild(layout);
  detailTr.appendChild(td);
  return detailTr;
}

function buildTransferCell(speedValue, errorMsg, kind) {
  const td = createEl('td', 'mono-metric');
  if (errorMsg) {
    const info = classifyTransferFailure(errorMsg, kind);
    const badge = createEl('span', `site-badge tone-${info.tone}`, `${info.symbol} ${info.badgeText}`);
    badge.title = `${info.hint}\n${errorMsg}`;
    td.appendChild(badge);
    return td;
  }
  td.textContent = formatSpeedBps(speedValue);
  return td;
}

function buildTransferErrorBox(errorMsg, kind) {
  const info = classifyTransferFailure(errorMsg, kind);
  const box = createEl('div', `transfer-error-box tone-${info.tone}`);
  box.appendChild(createEl('div', 'transfer-error-title', info.hint));
  box.appendChild(createEl('div', 'transfer-error-raw', errorMsg));
  return box;
}

function renderProgressAndStats() {
  const total = appState.totalCount;
  const completed = appState.completedCount;
  const pct = total > 0 ? Math.min(100, Math.round((completed / total) * 100)) : 0;
  dom.progressFill.style.width = `${pct}%`;

  const elapsed =
    appState.jobStatus === 'running' && appState.jobStartedAt > 0
      ? Date.now() - appState.jobStartedAt
      : appState.elapsedMs;

  if (appState.jobStatus === 'starting') {
    dom.progressText.textContent = appState.isRetest ? '正在准备局部复测...' : '正在解析配置并启动测速...';
  } else if (appState.jobStatus === 'running') {
    const prefix = appState.isRetest ? '复测中' : '测试中';
    const eta = formatEtaText(elapsed, completed, total);
    dom.progressText.textContent = `${prefix} ${completed}/${total} (${pct}%) · ${formatDurationMs(elapsed)}${eta ? ` · ${eta}` : ''}`;
  } else if (appState.jobStatus === 'completed') {
    const prefix = appState.isRetest ? '复测完成' : '已完成';
    dom.progressText.textContent = `${prefix} ${completed}/${total} · 耗时 ${formatDurationMs(elapsed)}`;
  } else if (appState.jobStatus === 'cancelled') {
    dom.progressText.textContent = `已停止 ${completed}/${total} · 耗时 ${formatDurationMs(elapsed)}`;
  } else if (appState.jobStatus === 'failed') {
    dom.progressText.textContent = `测试失败 ${completed}/${total} · 耗时 ${formatDurationMs(elapsed)}`;
  } else {
    dom.progressText.textContent = '就绪';
  }

  const activeSites = getDisplayedSites();
  const stats = computeSummaryStats(appState.results, activeSites);
  dom.statAvgLatency.textContent = stats.avgLatency > 0 ? `${stats.avgLatency}ms` : '—';
  dom.statMaxDownload.textContent = stats.maxDownload > 0 ? formatSpeedBps(stats.maxDownload) : '—';
  updateWindowTitle();

  // 测完后展示推荐节点
  const isBusy = appState.jobStatus === 'running' || appState.jobStatus === 'starting';
  if (!isBusy && appState.results.length > 0 && dom.recommendPill && dom.recommendText) {
    const rec = pickRecommendedNode(appState.results, activeSites);
    appState.recommendedNode = rec;
    if (rec && rec.result) {
      dom.recommendText.textContent = `推荐: ${rec.result.proxyName}（${rec.reason}）`;
      dom.recommendText.title = `${rec.result.proxyName}（${rec.reason}）`;
      dom.recommendPill.classList.remove('hidden');
    } else {
      dom.recommendPill.classList.add('hidden');
    }
  } else if (dom.recommendPill) {
    appState.recommendedNode = null;
    dom.recommendPill.classList.add('hidden');
  }
}

function getTargetScopeForAction() {
  const selected = Array.from(appState.selectedNames);
  if (selected.length > 0) {
    return { names: selected, isSelected: true };
  }
  const visible = getFilteredSortedResults().map((r) => r.proxyName);
  return { names: visible, isSelected: false };
}

function updateSelectionNotice() {
  const totalSelected = appState.selectedNames.size;
  if (totalSelected === 0) {
    dom.selectionNotice.classList.add('hidden');
    return;
  }
  const visibleSet = new Set(getFilteredSortedResults().map((r) => r.proxyName));
  let hiddenCount = 0;
  for (const name of appState.selectedNames) {
    if (!visibleSet.has(name)) hiddenCount++;
  }
  if (hiddenCount > 0) {
    dom.selectionNoticeText.textContent = `已勾选 ${totalSelected} 个（${hiddenCount} 个不在当前视图）`;
    dom.selectionNotice.classList.remove('hidden');
  } else {
    dom.selectionNotice.classList.add('hidden');
  }
}

function scheduleTableRender() {
  if (appState.tableRenderTimer) return;
  appState.tableRenderTimer = setTimeout(() => {
    appState.tableRenderTimer = null;
    requestAnimationFrame(() => {
      renderQuickFilterChips();
      renderTableBody();
    });
  }, 150);
}

function flushTableRender() {
  if (appState.tableRenderTimer) {
    clearTimeout(appState.tableRenderTimer);
    appState.tableRenderTimer = null;
  }
  renderTableBody();
}

function updateActionButtons() {
  const isStarting = appState.jobStatus === 'starting';
  const isRunning = appState.jobStatus === 'running';
  const isBusy = isStarting || isRunning;
  const scope = getTargetScopeForAction();
  const hasResults = appState.results.length > 0;

  dom.startBtn.disabled = isBusy || !appState.backendUrl;
  dom.previewBtn.disabled = isBusy || !appState.backendUrl;
  dom.historyBtn.disabled = isBusy;
  dom.stopBtn.disabled = !isBusy || appState.isStopping;
  dom.stopBtn.classList.toggle('hidden', !isBusy);
  dom.stopBtn.textContent = appState.isStopping ? '正在停止...' : isStarting ? '取消加载' : '停止测速';
  dom.startBtn.classList.toggle('hidden', isBusy);
  dom.startBtn.textContent = isStarting ? '启动中...' : '开始测速';

  dom.retestBtn.classList.toggle('hidden', !hasResults || isRunning);
  dom.retestBtn.disabled = isBusy || !appState.backendUrl || scope.names.length === 0;
  dom.retestBtn.textContent = scope.isSelected
    ? `复测选中 (${scope.names.length})`
    : `复测 (${scope.names.length})`;
  dom.retestBtn.title = scope.isSelected
    ? `复测选中的 ${scope.names.length} 个节点`
    : `复测全部可见的 ${scope.names.length} 个节点`;

  dom.exportBtn.disabled = isBusy || !hasResults || scope.names.length === 0;
  dom.exportBtn.textContent = hasResults
    ? scope.isSelected
      ? `导出选中 (${scope.names.length})`
      : `导出 (${scope.names.length})`
    : '导出';
  dom.exportBtn.title = hasResults
    ? scope.isSelected
      ? `导出选中的 ${scope.names.length} 个节点`
      : `导出全部可见的 ${scope.names.length} 个节点`
    : '暂无可导出的测速结果';

  updateSelectionNotice();
}

function closeEventStream() {
  if (appState.streamAbortController) {
    appState.streamAbortController.abort();
    appState.streamAbortController = null;
  }
  if (appState.timerHandle) {
    clearInterval(appState.timerHandle);
    appState.timerHandle = null;
  }
  if (appState.tableRenderTimer) {
    clearTimeout(appState.tableRenderTimer);
    appState.tableRenderTimer = null;
  }
}

function openPreviewModal() {
  dom.previewSearchInput.value = '';
  renderPreviewModalBody();
  modalFocus.open(dom.previewModal, dom.previewSearchInput);
}

function closePreviewModal() {
  modalFocus.close(dom.previewModal);
}

function renderPreviewModalBody() {
  const list = appState.previewProxies || [];
  const summary = summarizePreviewProxies(list);
  const selectedCount = appState.previewSelectedNames.size;
  dom.previewSummaryText.textContent = `共 ${summary.total} 个节点 · 已勾选 ${selectedCount} 个`;

  dom.previewTypePills.innerHTML = '';
  for (const item of summary.byType) {
    dom.previewTypePills.appendChild(createEl('span', 'stat-item', `${item.type}: ${item.count}`));
  }

  const query = dom.previewSearchInput.value.trim().toLowerCase();
  const filtered = list.filter((p) => {
    if (!query) return true;
    return (
      (p.name || '').toLowerCase().includes(query) ||
      (p.type || '').toLowerCase().includes(query) ||
      (p.server || '').toLowerCase().includes(query)
    );
  });

  dom.previewList.innerHTML = '';
  if (filtered.length === 0) {
    dom.previewList.appendChild(createEl('div', 'empty-filter-cell', '没有匹配的节点'));
  } else {
    const frag = document.createDocumentFragment();
    for (const item of filtered) {
      const row = createEl('label', 'preview-item');
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = appState.previewSelectedNames.has(item.name);
      cb.addEventListener('change', () => {
        if (cb.checked) {
          appState.previewSelectedNames.add(item.name);
        } else {
          appState.previewSelectedNames.delete(item.name);
        }
        dom.previewSummaryText.textContent = `共 ${summary.total} 个节点 · 已勾选 ${appState.previewSelectedNames.size} 个`;
        dom.startSelectedFromPreviewBtn.disabled = appState.previewSelectedNames.size === 0;
      });
      const badge = createEl('span', 'proto-badge', item.type);
      const nameEl = createEl('span', 'preview-item-name', item.name);
      nameEl.title = item.name;
      const endpoint = createEl('span', 'preview-item-endpoint', `${item.server}:${item.port}`);
      row.append(cb, badge, nameEl, endpoint);
      frag.appendChild(row);
    }
    dom.previewList.appendChild(frag);
  }
  dom.startSelectedFromPreviewBtn.disabled = selectedCount === 0;
}

async function handlePreviewProxies() {
  hideBanner();
  savePreferences();
  try {
    const res = await apiRequest('/api/proxies/preview', {
      method: 'POST',
      body: JSON.stringify({
        configInput: dom.configInput.value,
        userAgent: getEffectiveUserAgent(),
        filterRegex: dom.filterRegexInput.value,
        blockKeywords: dom.blockKeywordsInput.value,
      }),
    });
    appState.previewProxies = Array.isArray(res.proxies) ? res.proxies : [];
    appState.previewSelectedNames = new Set(appState.previewProxies.map((p) => p.name));
    openPreviewModal();
  } catch (err) {
    showBanner(`解析配置失败: ${err.message}`, 'error');
  }
}

function renderSettledJobUI() {
  appState.isStopping = false;
  appState.pendingProxies = [];
  appState.retestingNames.clear();
  renderProgressAndStats();
  renderQuickFilterChips();
  renderTableHead();
  flushTableRender();
  updateActionButtons();
  if (appState.jobStatus === 'completed') {
    announceLive(dom.jobStatusLive, `测速完成，共 ${appState.completedCount} 个节点`);
  } else if (appState.jobStatus === 'cancelled') {
    announceLive(dom.jobStatusLive, `测速已停止，已完成 ${appState.completedCount} 个节点`);
  } else if (appState.jobStatus === 'failed') {
    announceLive(dom.jobStatusLive, '测速失败，请查看错误提示');
  }
}

function applyIncomingResultItem(item) {
  if (!item) return;
  if (appState.isRetest) {
    appState.results = upsertResultItem(appState.results, item, appState.retestMode);
    appState.retestingNames.delete(item.proxyName);
    resultsVersion++;
  } else {
    const exists = appState.results.some((r) => r.proxyName === item.proxyName);
    if (!exists) {
      appState.results.push(item);
      resultsVersion++;
    }
  }
}

function applySnapshotResponse(snap) {
  if (!snap) return;
  if (appState.isRetest) {
    for (const item of Array.isArray(snap.results) ? snap.results : []) {
      appState.results = upsertResultItem(appState.results, item, appState.retestMode);
      appState.retestingNames.delete(item.proxyName);
    }
    resultsVersion++;
    if (snap.status) appState.jobStatus = snap.status;
    if (typeof snap.total === 'number') appState.totalCount = snap.total;
    if (typeof snap.completed === 'number') appState.completedCount = snap.completed;
    if (typeof snap.elapsedMs === 'number') appState.elapsedMs = snap.elapsedMs;
    return;
  }
  applyJobSnapshot(appState, snap);
  resultsVersion++;
}

function handleStreamEvent(eventName, payload) {
  if (!payload || typeof payload !== 'object') {
    return;
  }
  if (eventName === 'snapshot') {
    applySnapshotResponse(payload);
    renderProgressAndStats();
    scheduleTableRender();
    updateActionButtons();
    return;
  }
  if (eventName === 'result') {
    applyIncomingResultItem(payload.result);
    appState.completedCount = payload.completed ?? appState.results.length;
    appState.totalCount = payload.total ?? appState.totalCount;
    appState.elapsedMs = payload.elapsedMs ?? appState.elapsedMs;
    renderProgressAndStats();
    scheduleTableRender();
    updateActionButtons();
    return;
  }
  if (eventName === 'done') {
    const jobId = appState.jobId;
    appState.jobStatus = payload.status || 'completed';
    appState.completedCount = payload.completed ?? appState.totalCount;
    appState.totalCount = payload.total ?? appState.totalCount;
    appState.elapsedMs = payload.elapsedMs ?? Date.now() - appState.jobStartedAt;
    closeEventStream();
    renderSettledJobUI();
    if (appState.jobStatus === 'completed') {
      notifyTestCompleted();
    }
    const expectedMinCount = appState.isRetest ? appState.results.length : appState.completedCount;
    if (jobId && appState.results.length < expectedMinCount) {
      void syncJobSnapshot(jobId).then(() => saveRunToHistory()).catch(() => {});
    } else {
      saveRunToHistory();
    }
  }
}

async function syncJobSnapshot(jobId) {
  const snap = await apiRequest(`/api/jobs/${jobId}`);
  if (appState.jobId !== jobId) {
    return snap;
  }
  applySnapshotResponse(snap);
  renderSettledJobUI();
  if (snap && snap.status !== 'running') {
    saveRunToHistory();
  }
  return snap;
}

async function pollJobUntilSettled(jobId) {
  while (appState.jobId === jobId && appState.jobStatus === 'running') {
    await new Promise((r) => setTimeout(r, 1000));
    if (appState.jobId !== jobId || appState.jobStatus !== 'running') {
      break;
    }
    try {
      const snap = await syncJobSnapshot(jobId);
      if (!snap || snap.status !== 'running') {
        break;
      }
    } catch (err) {
      appState.jobStatus = 'cancelled';
      closeEventStream();
      renderSettledJobUI();
      showBanner(`与后端同步测速状态失败: ${err.message}`, 'error');
      break;
    }
  }
}

async function streamJobEvents(jobId) {
  const controller = new AbortController();
  appState.streamAbortController = controller;
  let streamErr = null;

  try {
    const resp = await fetch(`${appState.backendUrl}/api/jobs/${jobId}/events`, {
      method: 'GET',
      headers: buildAuthHeaders({ Accept: 'text/event-stream' }),
      signal: controller.signal,
    });
    if (!resp.ok || !resp.body) {
      throw new Error(`事件流连接失败 (HTTP ${resp.status})`);
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder('utf-8');
    let buffer = '';

    while (true) {
      const { value, done } = await reader.read();
      if (done) {
        buffer += decoder.decode();
        break;
      }
      buffer += decoder.decode(value, { stream: true });
      const parsed = parseSseChunks(buffer);
      buffer = parsed.rest;
      for (const evt of parsed.events) {
        handleStreamEvent(evt.event, evt.data);
        if (evt.event === 'done' || appState.jobId !== jobId) {
          return;
        }
      }
    }

    if (buffer.trim()) {
      const parsed = parseSseChunks(`${buffer}\n\n`);
      for (const evt of parsed.events) {
        handleStreamEvent(evt.event, evt.data);
      }
    }
  } catch (err) {
    if (controller.signal.aborted || appState.jobId !== jobId) {
      return;
    }
    streamErr = err;
  }

  // Fallback reconciliation: recover final status/results from backend snapshot if stream dropped or ended without done.
  if (appState.jobId === jobId && appState.jobStatus === 'running') {
    try {
      const snap = await syncJobSnapshot(jobId);
      if (snap && snap.status === 'running') {
        await pollJobUntilSettled(jobId);
      }
    } catch (syncErr) {
      appState.jobStatus = 'cancelled';
      closeEventStream();
      renderSettledJobUI();
      const detail = streamErr ? `${streamErr.message}; ${syncErr.message}` : syncErr.message;
      showBanner(`与后端事件流连接中断，可查看当前已测结果或重新启动测试 (${detail})。`, 'error');
    } finally {
      if (appState.jobStatus !== 'running') {
        closeEventStream();
      }
    }
  }
}

function mergeDisplaySiteTargets(existingSites, enabledSites) {
  const prev = Array.isArray(existingSites) ? existingSites : [];
  const next = Array.isArray(enabledSites) ? enabledSites : [];
  const merged = [];
  const seen = new Set();
  for (const s of [...prev, ...next]) {
    if (s && s.id && !seen.has(s.id)) {
      seen.add(s.id);
      merged.push(s);
    }
  }
  return merged;
}

async function handleStartTest(options = {}) {
  if (!canStartNewJob(appState.jobStatus)) {
    return;
  }
  hideBanner();
  syncModeHints();
  savePreferences();
  recordRecentConfig(dom.configInput.value);
  closeEventStream();

  const targetNames = Array.isArray(options.targetNames) && options.targetNames.length > 0 ? options.targetNames : null;
  const isRetest = Boolean(options.isRetest && targetNames);
  const enabledSites = appState.sites.filter((s) => s.enabled);
  const requestedMode = dom.modeSelect.value;
  const prevRetestState = isRetest
    ? {
        mode: appState.mode,
        retestMode: appState.retestMode,
        sites: [...appState.activeSitesForResults],
        hasRetested: appState.hasRetested,
      }
    : null;

  appState.retestMode = requestedMode;
  appState.jobId = null;
  appState.jobStatus = 'starting';
  appState.isStopping = false;
  appState.isRetest = isRetest;
  if (isRetest) {
    appState.mode = mergeResultModes(appState.mode, requestedMode);
    appState.hasRetested = true;
    appState.retestingNames = new Set(targetNames);
    appState.activeSitesForResults = mergeDisplaySiteTargets(appState.activeSitesForResults, enabledSites);
  } else {
    appState.mode = requestedMode;
    appState.hasRetested = false;
    appState.retestingNames.clear();
    appState.currentHistoryId = null;
    appState.results = [];
    appState.pendingProxies = [];
    appState.lastCheckedIndex = -1;
    appState.expandedNames.clear();
    appState.selectedNames.clear();
    appState.activeSitesForResults = enabledSites;
  }
  appState.completedCount = 0;
  appState.totalCount = targetNames ? targetNames.length : 0;
  appState.elapsedMs = 0;

  const createCtrl = new AbortController();
  appState.createJobAbortController = createCtrl;

  updateActionButtons();
  renderProgressAndStats();
  renderQuickFilterChips();
  renderTableHead();
  renderTableBody();

  try {
    const job = await apiRequest('/api/jobs', {
      method: 'POST',
      signal: createCtrl.signal,
      body: JSON.stringify({
        configInput: dom.configInput.value,
        userAgent: getEffectiveUserAgent(),
        filterRegex: dom.filterRegexInput.value,
        blockKeywords: dom.blockKeywordsInput.value,
        mode: requestedMode,
        serverUrl: dom.serverUrlInput.value,
        uploadUrl: dom.uploadUrlInput.value,
        downloadSizeMb: Number(dom.downloadSizeInput.value) || 20,
        uploadSizeMb: Number(dom.uploadSizeInput.value) || 10,
        timeoutSec: Number(dom.timeoutInput.value) || 5,
        uploadTimeoutSec: Number(dom.uploadTimeoutInput.value) || 15,
        maxLatencyMs: Math.round((Number(dom.latencyTimeoutInput.value) || 4) * 1000),
        nodeConcurrent: Number(dom.nodeConcurrentInput.value) || 6,
        concurrent: 4,
        sites: appState.sites,
        ...(targetNames ? { targetNames } : {}),
      }),
    });
    appState.createJobAbortController = null;

    if (createCtrl.signal.aborted) {
      if (job?.jobId) {
        await apiRequest(`/api/jobs/${job.jobId}/cancel`, { method: 'POST', body: '{}' }).catch(() => {});
      }
      if (prevRetestState) {
        appState.mode = prevRetestState.mode;
        appState.retestMode = prevRetestState.retestMode;
        appState.activeSitesForResults = prevRetestState.sites;
        appState.hasRetested = prevRetestState.hasRetested;
      }
      appState.isRetest = false;
      appState.jobStatus = appState.results.length > 0 ? 'completed' : 'idle';
      closeEventStream();
      renderSettledJobUI();
      showToast('已取消订阅加载');
      return;
    }

    appState.jobId = job.jobId;
    appState.jobStatus = job.status;
    if (!isRetest && Array.isArray(job.proxies)) {
      appState.pendingProxies = job.proxies;
      scheduleTableRender();
    }
    appState.totalCount = job.total;
    appState.completedCount = job.completed;
    appState.jobStartedAt = Date.now();
    announceLive(
      dom.jobStatusLive,
      appState.isRetest ? `开始复测 ${job.total} 个节点` : `开始测速，共 ${job.total} 个节点`
    );
    updateActionButtons();
    renderProgressAndStats();

    appState.timerHandle = setInterval(renderProgressAndStats, 400);
    void streamJobEvents(job.jobId);
  } catch (err) {
    appState.createJobAbortController = null;
    const wasAborted = err?.name === 'AbortError' || err?.code === 'REQUEST_CANCELLED' || createCtrl.signal.aborted;
    if (prevRetestState) {
      appState.mode = prevRetestState.mode;
      appState.retestMode = prevRetestState.retestMode;
      appState.activeSitesForResults = prevRetestState.sites;
      appState.hasRetested = prevRetestState.hasRetested;
    }
    appState.jobStatus = appState.results.length > 0 ? 'completed' : 'idle';
    appState.isRetest = false;
    closeEventStream();
    renderSettledJobUI();
    if (wasAborted) {
      showToast('已取消订阅加载');
    } else {
      showBanner(`启动测速失败: ${err.message}`, 'error');
    }
  }
}

function handleRetestScope() {
  const scope = getTargetScopeForAction();
  if (scope.names.length === 0) {
    showBanner('请先勾选或筛选至少一个节点再复测。', 'error');
    return;
  }
  if (!scope.isSelected && scope.names.length > 20) {
    const ok = window.confirm(`当前未勾选具体节点，将复测全部可见的 ${scope.names.length} 个节点，确定继续吗？`);
    if (!ok) return;
  }
  void handleStartTest({ targetNames: scope.names, isRetest: true });
}

async function handleStopTest() {
  if (appState.isStopping) return;
  if (appState.jobStatus === 'starting' && !appState.jobId) {
    if (!appState.createJobAbortController) return;
    appState.isStopping = true;
    updateActionButtons();
    appState.createJobAbortController.abort();
    return;
  }
  if (!appState.jobId) return;
  appState.isStopping = true;
  updateActionButtons();
  try {
    const snap = await apiRequest(`/api/jobs/${appState.jobId}/cancel`, { method: 'POST', body: '{}' });
    if (snap && snap.jobId === appState.jobId) {
      applySnapshotResponse(snap);
      closeEventStream();
      renderSettledJobUI();
      saveRunToHistory();
    }
  } catch (err) {
    appState.isStopping = false;
    updateActionButtons();
    showBanner(`停止测试失败: ${err.message}`, 'error');
  }
}

function hasExportableProxyConfigs() {
  return appState.results.some((r) => r && r.proxyConfig && r.proxyConfig.server);
}

function syncExportModalHints() {
  if (!dom.exportRenameHint || !dom.exportTemplateHint) return;
  dom.exportRenameHint.classList.toggle('hidden', !dom.exportRenameCheckbox.checked);
  dom.exportTemplateHint.textContent =
    dom.exportTemplateSelect.value === 'full_profile'
      ? '完整配置：含 7890 端口、🚀 节点选择 / ♻️ 自动选择策略组及国内直连分流规则，可直接导入 Clash。'
      : '仅代理列表：仅输出 proxies: 段落，方便直接粘贴进你现有的 Clash 配置。';
}

function setExportButtonsBusy(busy, activeAction = '') {
  const hasYamlConfig = hasExportableProxyConfigs();
  dom.exportCsvBtn.disabled = busy;
  dom.copyExportYamlBtn.disabled = busy || !hasYamlConfig;
  dom.saveExportYamlBtn.disabled = busy || !hasYamlConfig;
  dom.closeExportModalBtn.disabled = busy;
  const renameOn = Boolean(dom.exportRenameCheckbox.checked);
  const busyLabel = renameOn ? '正在解析归属地并导出...' : '正在生成导出...';
  dom.exportCsvBtn.textContent = busy && activeAction === 'csv' ? '正在导出 CSV...' : '导出 CSV 报告';
  dom.copyExportYamlBtn.textContent = busy && activeAction === 'copy' ? busyLabel : '复制 YAML';
  dom.saveExportYamlBtn.textContent = busy && activeAction === 'save' ? busyLabel : '保存 YAML 文件';
}

function openExportModal() {
  const scope = getTargetScopeForAction();
  if (scope.names.length === 0) {
    showBanner('当前没有可导出的节点。', 'error');
    return;
  }
  const hasYamlConfig = hasExportableProxyConfigs();
  dom.exportScopeText.textContent = scope.isSelected
    ? `将导出手动勾选的 ${scope.names.length} 个节点。`
    : `将导出当前筛选视图中的全部 ${scope.names.length} 个节点（可点击行首复选框只导出部分）。`;
  if (!hasYamlConfig) {
    dom.exportHistoryNotice.textContent =
      '当前查看的是本地历史记录（为保护安全，未落盘保存节点密码/UUID），仅支持导出 CSV 测速报告；若需导出 YAML，请重新执行测速。';
    dom.exportHistoryNotice.classList.remove('hidden');
  } else {
    dom.exportHistoryNotice.classList.add('hidden');
  }
  syncExportModalHints();
  setExportButtonsBusy(false);
  modalFocus.open(dom.exportModal, dom.exportCsvBtn);
}

function closeExportModal() {
  modalFocus.close(dom.exportModal);
}

async function requestExportYamlFromBackend(namesToExport) {
  const rename = Boolean(dom.exportRenameCheckbox.checked);
  const reachableOnly = Boolean(dom.exportReachableOnlyCheckbox.checked);
  const templateMode = dom.exportTemplateSelect.value || 'proxies';
  savePreferences();

  // Always pass the current frontend items slice when available so selective retest
  // results stay complete and consistent with the visible table (fixes N1).
  const itemsPayload = appState.results
    .filter((r) => r && r.proxyConfig)
    .map((r) => ({
      proxyName: r.proxyName,
      latencyMs: r.latencyMs || 0,
      packetLoss: r.packetLoss ?? 0,
      downloadSpeed: r.downloadSpeed || 0,
      uploadSpeed: r.uploadSpeed || 0,
      siteResults: Array.isArray(r.siteResults) ? r.siteResults : [],
      proxyConfig: r.proxyConfig,
    }));

  const bodyPayload = {
    jobId: appState.jobId || '',
    selectedNames: namesToExport,
    rename,
    reachableOnly,
    templateMode,
    ...(itemsPayload.length > 0 ? { items: itemsPayload } : {}),
  };

  try {
    return await apiRequest('/api/export', {
      method: 'POST',
      body: JSON.stringify(bodyPayload),
    });
  } catch (err) {
    if (err?.code === 'JOB_NOT_FOUND' && itemsPayload.length > 0) {
      return await apiRequest('/api/export', {
        method: 'POST',
        body: JSON.stringify({ ...bodyPayload, jobId: '', items: itemsPayload }),
      });
    }
    throw err;
  }
}

async function handleExportAction(action) {
  const scope = getTargetScopeForAction();
  if (scope.names.length === 0) {
    showBanner('当前没有可导出的节点。', 'error');
    return;
  }
  hideBanner();
  setExportButtonsBusy(true, action);
  try {
    if (action === 'csv') {
      const reachableOnly = Boolean(dom.exportReachableOnlyCheckbox.checked);
      const rows = filterResultsForExportScope(
        appState.results,
        scope.names,
        appState.sortBy,
        appState.sortDir,
        reachableOnly
      );
      if (rows.length === 0) {
        showBanner('没有符合条件的节点可导出 CSV（可取消勾选“仅导出可达节点”）。', 'error');
        return;
      }
      const csv = buildResultsCsv(rows, getDisplayedSites(), appState.mode);
      const defaultCsvName = buildDatedExportFilename('clash-speedtest', appState.mode, 'csv');
      const saveRes = await window.desktopAPI.saveTextFile(csv, {
        title: '导出测速报告 (CSV)',
        defaultName: defaultCsvName,
        filters: [{ name: 'CSV Files', extensions: ['csv'] }],
      });
      closeExportModal();
      if (saveRes?.saved) {
        showToast(`已导出 ${rows.length} 条测速报告到 ${saveRes.filePath}`, 'ok', 3500);
      }
      return;
    }

    const res = await requestExportYamlFromBackend(scope.names);
    const notices = [];
    if (res.renameFailed > 0) {
      notices.push(`其中 ${res.renameFailed} 个节点因归属地查询失败保留原名`);
    }
    if (res.missingCount > 0) {
      notices.push(`有 ${res.missingCount} 个勾选节点未能导出`);
    }
    const suffix = notices.length > 0 ? `（${notices.join('；')}）` : '';

    if (action === 'copy') {
      await window.desktopAPI.copyText(res.yaml);
      closeExportModal();
      if (res.missingCount > 0) {
        showBanner(`已复制 ${res.count} 个节点的 YAML 到剪贴板${suffix}。`, 'error');
      } else {
        showToast(`已复制 ${res.count} 个节点的 YAML 到剪贴板${suffix}`, 'ok');
      }
      return;
    }

    const defaultYamlName = buildDatedExportFilename('clash-speedtest', appState.mode, 'yaml');
    const saveRes = await window.desktopAPI.saveYamlFile(res.yaml, defaultYamlName);
    closeExportModal();
    if (saveRes?.saved) {
      if (res.missingCount > 0) {
        showBanner(`已导出 ${res.count} 个节点到 ${saveRes.filePath}${suffix}`, 'error');
      } else {
        showToast(`已导出 ${res.count} 个节点到 ${saveRes.filePath}${suffix}`, 'ok', 3500);
      }
    }
  } catch (err) {
    showBanner(`导出失败: ${err.message}`, 'error');
  } finally {
    setExportButtonsBusy(false);
  }
}

async function renderProfilesDropdown() {
  try {
    appState.localProfiles = (await window.desktopAPI.listLocalProfiles()) || [];
  } catch {
    appState.localProfiles = [];
  }

  dom.profilesDropdown.innerHTML = '';

  const appendSection = (title, items, getTitle, getMeta, getValue) => {
    dom.profilesDropdown.appendChild(createEl('div', 'dropdown-section-title', title));
    for (const entry of items) {
      const btn = createEl('button', 'dropdown-item');
      btn.type = 'button';
      btn.appendChild(createEl('div', 'dropdown-item-title', getTitle(entry)));
      btn.appendChild(createEl('div', 'dropdown-item-meta', getMeta(entry)));
      btn.addEventListener('click', () => {
        dom.configInput.value = getValue(entry);
        syncConfigFriendlyLabel();
        void persistSecureConfigPrefs();
        closeProfilesDropdown();
      });
      dom.profilesDropdown.appendChild(btn);
    }
  };

  if (appState.recentConfigs.length > 0) {
    appendSection(
      '最近使用的配置',
      appState.recentConfigs,
      (x) => x.label,
      (x) => new Date(x.updatedAt).toLocaleString(),
      (x) => x.value
    );
  }
  if (appState.localProfiles.length > 0) {
    appendSection(
      '本机 Clash / Mihomo 配置',
      appState.localProfiles,
      (x) => `${x.source} · ${x.name}`,
      (x) => x.filePath,
      (x) => x.filePath
    );
  }
  if (appState.recentConfigs.length === 0 && appState.localProfiles.length === 0) {
    dom.profilesDropdown.appendChild(createEl('div', 'empty-filter-cell', '暂无历史配置或本机预设配置'));
  }
}

function closeProfilesDropdown() {
  dom.profilesDropdown.classList.add('hidden');
  dom.pickRecentBtn?.setAttribute('aria-expanded', 'false');
}

function openHistoryModal() {
  renderHistoryModalList();
  modalFocus.open(dom.historyModal, dom.closeHistoryModalBtn);
}

function closeHistoryModal() {
  modalFocus.close(dom.historyModal);
}

async function openAboutModal() {
  if (!appState.aboutInfo && window.desktopAPI?.getAboutInfo) {
    try {
      appState.aboutInfo = await window.desktopAPI.getAboutInfo();
    } catch {
      appState.aboutInfo = null;
    }
  }
  const info = appState.aboutInfo || {
    version: '1.0.0',
    electronVersion: '',
    nodeVersion: '',
    platform: '',
    license: 'GPL-3.0',
    repoUrl: 'https://github.com/yin-hen/clash-speedtest-desktop',
    releasesUrl: 'https://github.com/yin-hen/clash-speedtest-desktop/releases',
    issuesUrl: 'https://github.com/yin-hen/clash-speedtest-desktop/issues',
  };
  if (dom.aboutAppVersion) dom.aboutAppVersion.textContent = `v${info.version}`;
  if (dom.aboutEngineVersion) dom.aboutEngineVersion.textContent = `引擎 ${appState.engineVersion || 'dev'}`;
  if (dom.aboutLicenseBadge) dom.aboutLicenseBadge.textContent = info.license || 'GPL-3.0';
  if (dom.aboutRuntimeInfo) {
    const parts = [];
    if (info.electronVersion) parts.push(`Electron ${info.electronVersion}`);
    if (info.nodeVersion) parts.push(`Node ${info.nodeVersion}`);
    dom.aboutRuntimeInfo.textContent = parts.join(' · ') || '—';
  }
  if (dom.aboutPlatformInfo) {
    dom.aboutPlatformInfo.textContent = info.platform || '—';
  }
  if (appState.lastUpdateResult) {
    renderUpdateCheckResult(appState.lastUpdateResult);
  }
  modalFocus.open(dom.aboutModal, dom.closeAboutModalBtn);
}

function closeAboutModal() {
  modalFocus.close(dom.aboutModal);
}

function renderUpdateCheckResult(res) {
  if (!dom.aboutUpdateStatus) return;
  if (!res || !res.ok) {
    dom.aboutUpdateStatus.className = 'about-update-status is-error';
    dom.aboutUpdateStatus.textContent = res?.error || '检查更新失败，请稍后重试';
    dom.aboutDownloadUpdateBtn?.classList.add('hidden');
    dom.aboutUpdateNotes?.classList.add('hidden');
    return;
  }
  appState.latestReleaseUrl = res.releaseUrl || '';
  const isSkipped = Boolean(res.hasUpdate && res.latestVersion && res.latestVersion === appState.skippedUpdateVersion);
  dom.updateAvailableDot?.classList.toggle('hidden', !res.hasUpdate || isSkipped);
  syncMoreMenuDot();
  const dateStr = res.publishedAt ? new Date(res.publishedAt).toLocaleDateString() : '';
  if (res.hasUpdate) {
    dom.aboutUpdateStatus.className = 'about-update-status has-update';
    dom.aboutUpdateStatus.textContent = `发现新版本 v${res.latestVersion}${dateStr ? `（发布于 ${dateStr}）` : ''}，当前 v${res.currentVersion}`;
    dom.aboutDownloadUpdateBtn?.classList.remove('hidden');
    if (res.notes && dom.aboutUpdateNotes) {
      dom.aboutUpdateNotes.textContent = res.notes;
      dom.aboutUpdateNotes.classList.remove('hidden');
    } else {
      dom.aboutUpdateNotes?.classList.add('hidden');
    }
  } else {
    dom.aboutUpdateStatus.className = 'about-update-status has-update';
    dom.aboutUpdateStatus.textContent = `当前已是最新版本（v${res.currentVersion}，GitHub 最新 ${res.latestTag}）`;
    dom.aboutDownloadUpdateBtn?.classList.add('hidden');
    dom.aboutUpdateNotes?.classList.add('hidden');
  }
}

function openUpdatePromptModal(res) {
  if (!dom.updatePromptModal || !res) return;
  const dateStr = res.publishedAt ? new Date(res.publishedAt).toLocaleDateString() : '';
  if (dom.updatePromptTitle) {
    dom.updatePromptTitle.textContent = `发现新版本 v${res.latestVersion}`;
  }
  if (dom.updatePromptSubtitle) {
    dom.updatePromptSubtitle.textContent = `当前版本 v${res.currentVersion}${dateStr ? ` · 发布于 ${dateStr}` : ''}`;
  }
  if (res.notes && dom.updatePromptNotes) {
    dom.updatePromptNotes.textContent = res.notes;
    dom.updatePromptNotes.classList.remove('hidden');
  } else {
    dom.updatePromptNotes?.classList.add('hidden');
  }
  modalFocus.open(dom.updatePromptModal, dom.confirmUpdateBtn);
}

function closeUpdatePromptModal() {
  modalFocus.close(dom.updatePromptModal);
}

function hasAnyOpenModal() {
  return !(
    dom.addSiteModal.classList.contains('hidden') &&
    dom.previewModal.classList.contains('hidden') &&
    dom.exportModal.classList.contains('hidden') &&
    dom.historyModal.classList.contains('hidden') &&
    (!dom.aboutModal || dom.aboutModal.classList.contains('hidden')) &&
    (!dom.updatePromptModal || dom.updatePromptModal.classList.contains('hidden'))
  );
}

async function handleCheckUpdate({ silent = false } = {}) {
  if (!window.desktopAPI?.checkUpdate) return;
  if (!silent && dom.checkUpdateBtn && dom.aboutUpdateStatus) {
    dom.checkUpdateBtn.disabled = true;
    dom.checkUpdateBtn.textContent = '检测中...';
    dom.aboutUpdateStatus.className = 'about-update-status';
    dom.aboutUpdateStatus.textContent = '正在连接 GitHub Releases 检查最新版本...';
    dom.aboutDownloadUpdateBtn?.classList.add('hidden');
    dom.aboutUpdateNotes?.classList.add('hidden');
  }

  try {
    const res = await window.desktopAPI.checkUpdate();
    appState.lastUpdateResult = res;
    if (res && res.ok) {
      renderUpdateCheckResult(res);
      if (silent && res.hasUpdate) {
        const isSkipped = Boolean(res.latestVersion && res.latestVersion === appState.skippedUpdateVersion);
        if (!isSkipped && !hasAnyOpenModal()) {
          openUpdatePromptModal(res);
        }
      }
    } else if (!silent) {
      renderUpdateCheckResult(res);
    }
  } catch (err) {
    if (!silent && dom.aboutUpdateStatus) {
      dom.aboutUpdateStatus.className = 'about-update-status is-error';
      dom.aboutUpdateStatus.textContent = `检查更新异常: ${err?.message || '未知错误'}`;
    }
  } finally {
    if (!silent && dom.checkUpdateBtn) {
      dom.checkUpdateBtn.disabled = false;
      dom.checkUpdateBtn.textContent = '重新检测';
    }
  }
}

function renderHistoryModalList() {
  dom.historyList.innerHTML = '';
  const runs = appState.historyRuns;
  if (runs.length === 0) {
    dom.historyList.appendChild(createEl('div', 'empty-filter-cell', '暂无本地历史测速记录'));
    return;
  }
  const frag = document.createDocumentFragment();
  runs.forEach((run, index) => {
    const card = createEl('div', 'history-card');
    const meta = createEl('div', 'history-meta');
    const titleRow = createEl('div', 'history-title-row');
    titleRow.appendChild(createEl('span', 'proto-badge', run.mode));
    if (run.hasRetest) {
      titleRow.appendChild(createEl('span', 'proto-badge', '含局部复测'));
    }
    titleRow.appendChild(createEl('strong', '', run.sourceLabel || '未命名配置'));
    titleRow.appendChild(createEl('span', 'modal-subtitle', new Date(run.timestamp).toLocaleString()));
    meta.appendChild(titleRow);

    const s = run.stats || computeSummaryStats(run.results || [], run.sites || []);
    let statsText = `总节点 ${s.total} · 可达 ${s.reachableCount} · AI解锁 ${s.hasAiSites ? s.aiUnlockedCount : '—'} · 均延 ${s.avgLatency || '—'}ms · 最快 ${s.maxDownload > 0 ? formatSpeedBps(s.maxDownload) : '—'}`;
    // Compare delta only against the most recent earlier run of the same subscription source.
    const sameSourcePrev = runs.slice(index + 1).find((cand) => cand.sourceLabel === run.sourceLabel);
    if (sameSourcePrev && sameSourcePrev.stats && s.maxDownload > 0 && sameSourcePrev.stats.maxDownload > 0) {
      const diff = s.maxDownload - sameSourcePrev.stats.maxDownload;
      const sign = diff >= 0 ? '+' : '-';
      statsText += `（同源较上次 ${sign}${formatSpeedBps(Math.abs(diff))}）`;
    }
    meta.appendChild(createEl('div', 'history-stats-row', statsText));

    const loadBtn = createEl('button', 'btn btn-sm', '加载查看');
    loadBtn.type = 'button';
    loadBtn.addEventListener('click', () => {
      appState.results = Array.isArray(run.results) ? run.results : [];
      appState.mode = run.mode || 'fast';
      appState.retestMode = appState.mode;
      dom.modeSelect.value = appState.mode;
      syncModeSegmented();
      syncModeHints();
      appState.activeSitesForResults = Array.isArray(run.sites) ? run.sites : [];
      appState.jobId = run.jobId || `history-${run.id}`;
      appState.currentHistoryId = run.id || null;
      appState.jobStatus = 'completed';
      appState.isRetest = false;
      appState.hasRetested = false;
      appState.totalCount = appState.results.length;
      appState.completedCount = appState.results.length;
      appState.elapsedMs = run.elapsedMs || 0;
      appState.expandedNames.clear();
      appState.selectedNames.clear();
      renderQuickFilterChips();
      renderSettledJobUI();
      closeHistoryModal();
      showToast(`已加载 ${new Date(run.timestamp).toLocaleString()} 的历史记录（可查看与导出 CSV）`, 'ok', 3200);
    });

    const delBtn = createEl('button', 'btn btn-sm', '删除');
    delBtn.type = 'button';
    delBtn.title = '删除该条历史记录';
    delBtn.addEventListener('click', () => {
      appState.historyRuns = appState.historyRuns.filter((item) => item.id !== run.id);
      if (appState.currentHistoryId === run.id) {
        appState.currentHistoryId = null;
      }
      persistHistoryRuns();
      updateHistoryButtonBadge();
      renderHistoryModalList();
      showToast('已删除该条历史记录');
    });

    const cardActions = createEl('div', 'history-card-actions');
    cardActions.append(loadBtn, delBtn);
    card.append(meta, cardActions);
    frag.appendChild(card);
  });
  dom.historyList.appendChild(frag);
}

function openAddSiteModal() {
  dom.siteNameInput.value = '';
  dom.siteUrlInput.value = '';
  dom.siteMethodSelect.value = 'GET';
  modalFocus.open(dom.addSiteModal, dom.siteNameInput);
}

function closeAddSiteModal() {
  modalFocus.close(dom.addSiteModal);
}

function handleConfirmAddSite() {
  const urlStr = dom.siteUrlInput.value.trim();
  const nameStr = dom.siteNameInput.value.trim();
  const method = dom.siteMethodSelect.value;

  let parsed;
  try {
    parsed = new URL(urlStr);
  } catch {
    showBanner('请输入合法的 http:// 或 https:// 网址', 'error');
    return;
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    showBanner('检测网址必须使用 http:// 或 https://', 'error');
    return;
  }
  const normalizedUrl = urlStr.toLowerCase();
  if (appState.sites.some((s) => String(s.url || '').trim().toLowerCase() === normalizedUrl)) {
    showBanner('已存在相同检测网址的站点，无需重复添加', 'error');
    return;
  }

  appState.sites.push({
    id: `custom-${Date.now()}`,
    name: nameStr || parsed.hostname,
    url: urlStr,
    method,
    rule: '',
    enabled: true,
    builtin: false,
  });
  savePreferences();
  renderSiteChips();
  renderQuickFilterChips();
  closeAddSiteModal();
}

function wireConfigDropZone() {
  dom.topPanel.addEventListener('dragover', (e) => {
    e.preventDefault();
    dom.topPanel.classList.add('drag-over');
  });
  dom.topPanel.addEventListener('dragleave', (e) => {
    if (!dom.topPanel.contains(e.relatedTarget)) {
      dom.topPanel.classList.remove('drag-over');
    }
  });
  dom.topPanel.addEventListener('drop', async (e) => {
    e.preventDefault();
    dom.topPanel.classList.remove('drag-over');
    const file = e.dataTransfer?.files?.[0];
    if (!file) return;
    const filePath = window.desktopAPI.getPathForFile(file);
    if (filePath) {
      dom.configInput.value = filePath;
      syncConfigFriendlyLabel();
      recordRecentConfig(filePath);
      savePreferences();
      showToast(`已拖入配置文件: ${file.name}`, 'ok');
      return;
    }
    const text = await file.text();
    if (text && text.trim()) {
      dom.configInput.value = text.trim();
      syncConfigFriendlyLabel();
      savePreferences();
      showToast(`已载入拖入配置内容 (${file.name})`, 'ok');
    }
  });
}

function wireEvents() {
  if (dom.toggleConfigAreaBtn) {
    dom.toggleConfigAreaBtn.addEventListener('click', () => {
      appState.configCollapsed = !appState.configCollapsed;
      syncConfigAreaCollapse();
      savePreferences();
    });
  }

  if (dom.resetAdvancedBtn) {
    dom.resetAdvancedBtn.addEventListener('click', resetAdvancedDefaults);
  }

  const advancedInputs = [
    dom.nodeConcurrentInput,
    dom.latencyTimeoutInput,
    dom.timeoutInput,
    dom.uploadTimeoutInput,
    dom.serverUrlInput,
    dom.uploadUrlInput,
    dom.downloadSizeInput,
    dom.uploadSizeInput,
    dom.filterRegexInput,
    dom.blockKeywordsInput,
  ];
  for (const inp of advancedInputs) {
    if (!inp) continue;
    inp.addEventListener('input', syncAdvancedModifiedIndicator);
    inp.addEventListener('change', () => {
      syncAdvancedModifiedIndicator();
      savePreferences();
    });
  }

  document.addEventListener('click', (e) => {
    if (dom.rowContextMenu && !dom.rowContextMenu.classList.contains('hidden') && !dom.rowContextMenu.contains(e.target)) {
      closeRowContextMenu();
    }
  });
  document.querySelector('.table-container')?.addEventListener('scroll', closeRowContextMenu, { passive: true });

  if (dom.themeToggleBtn) {
    dom.themeToggleBtn.addEventListener('click', () => {
      const order = ['auto', 'dark', 'light'];
      const next = order[(order.indexOf(appState.theme) + 1) % order.length];
      applyTheme(next);
      savePreferences();
    });
  }

  if (dom.configFriendlyBadge) {
    dom.configFriendlyBadge.addEventListener('click', () => {
      dom.configFriendlyBadge.classList.add('hidden');
      dom.configInputWrap?.classList.remove('has-friendly');
      dom.configInput.focus();
      dom.configInput.select();
    });
  }

  dom.configInput.addEventListener('focus', () => {
    dom.configFriendlyBadge?.classList.add('hidden');
    dom.configInputWrap?.classList.remove('has-friendly');
  });

  dom.configInput.addEventListener('blur', () => {
    syncConfigFriendlyLabel();
  });

  if (dom.modeSegmented) {
    dom.modeSegmented.addEventListener('click', (e) => {
      const btn = e.target.closest('.seg-btn');
      if (!btn || !btn.dataset.mode) return;
      dom.modeSelect.value = btn.dataset.mode;
      syncModeSegmented();
      syncModeHints();
      savePreferences();
    });
  }

  if (dom.cellDisplaySegmented) {
    dom.cellDisplaySegmented.addEventListener('click', (e) => {
      const btn = e.target.closest('.seg-btn');
      if (!btn || !btn.dataset.display) return;
      appState.cellDisplay = btn.dataset.display;
      syncCellDisplaySegmented();
      savePreferences();
      renderTableBody();
    });
  }

  if (dom.copyRecommendBtn) {
    dom.copyRecommendBtn.addEventListener('click', async () => {
      const name = appState.recommendedNode?.result?.proxyName;
      if (!name) return;
      await window.desktopAPI.copyText(name);
      dom.copyRecommendBtn.textContent = '已复制';
      setTimeout(() => {
        dom.copyRecommendBtn.textContent = '复制节点名';
      }, 1200);
    });
  }

  dom.pickFileBtn.addEventListener('click', async () => {
    const picked = await window.desktopAPI.openConfigFile();
    if (picked) {
      dom.configInput.value = picked;
      syncConfigFriendlyLabel();
      recordRecentConfig(picked);
      void persistSecureConfigPrefs();
    }
  });

  dom.configInput.addEventListener('change', () => {
    void persistSecureConfigPrefs();
  });

  dom.bannerActionBtn.addEventListener('click', () => {
    if (typeof bannerActionHandler === 'function') {
      void bannerActionHandler();
    }
  });

  dom.clearSelectionBtn.addEventListener('click', () => {
    appState.selectedNames.clear();
    renderTableHead();
    renderTableBody();
    updateActionButtons();
  });

  dom.pickRecentBtn.addEventListener('click', async (e) => {
    e.stopPropagation();
    const isHidden = dom.profilesDropdown.classList.contains('hidden');
    if (isHidden) {
      await renderProfilesDropdown();
      dom.profilesDropdown.classList.remove('hidden');
      dom.pickRecentBtn.setAttribute('aria-expanded', 'true');
    } else {
      closeProfilesDropdown();
    }
  });

  document.addEventListener('click', (e) => {
    if (!dom.profilesDropdown.contains(e.target) && !dom.pickRecentBtn.contains(e.target)) {
      closeProfilesDropdown();
    }
  });

  dom.presetBlockKeywordsBtn.addEventListener('click', () => {
    dom.blockKeywordsInput.value = PRESET_BLOCK_KEYWORDS;
    syncAdvancedModifiedIndicator();
    savePreferences();
  });

  dom.uaSelect.addEventListener('change', () => {
    syncUaInputVisibility();
    savePreferences();
  });

  dom.modeSelect.addEventListener('change', () => {
    syncModeHints();
    savePreferences();
  });

  dom.presetGoogleBtn.addEventListener('click', () => {
    dom.serverUrlInput.value = appState.defaultServerUrl || '';
    syncAdvancedModifiedIndicator();
    savePreferences();
  });

  dom.presetCloudflareBtn.addEventListener('click', () => {
    dom.uploadUrlInput.value = appState.defaultUploadUrl || CLOUDFLARE_UPLOAD_URL;
    syncAdvancedModifiedIndicator();
    savePreferences();
  });

  dom.moreMenuBtn?.addEventListener('click', (e) => {
    e.stopPropagation();
    const isHidden = dom.moreMenuDropdown?.classList.contains('hidden');
    if (isHidden) {
      closeProfilesDropdown();
      dom.moreMenuDropdown?.classList.remove('hidden');
      dom.moreMenuBtn?.setAttribute('aria-expanded', 'true');
    } else {
      closeMoreMenu();
    }
  });
  document.addEventListener('click', (e) => {
    if (dom.moreMenuWrap && !dom.moreMenuWrap.contains(e.target)) {
      closeMoreMenu();
    }
  });

  dom.toggleAdvancedBtn.addEventListener('click', () => {
    closeMoreMenu();
    dom.advancedPanel.classList.toggle('hidden');
  });

  dom.previewBtn.addEventListener('click', () => {
    closeMoreMenu();
    void handlePreviewProxies();
  });
  dom.startBtn.addEventListener('click', () => void handleStartTest());
  dom.retestBtn.addEventListener('click', handleRetestScope);
  dom.stopBtn.addEventListener('click', handleStopTest);
  dom.exportBtn.addEventListener('click', openExportModal);
  dom.historyBtn.addEventListener('click', () => {
    closeMoreMenu();
    openHistoryModal();
  });
  dom.aboutBtn?.addEventListener('click', () => {
    closeMoreMenu();
    void openAboutModal();
  });
  dom.closeAboutModalBtn?.addEventListener('click', closeAboutModal);
  dom.aboutModal?.addEventListener('click', (e) => {
    if (e.target === dom.aboutModal) closeAboutModal();
  });
  dom.checkUpdateBtn?.addEventListener('click', () => void handleCheckUpdate({ silent: false }));
  dom.autoCheckUpdateCheckbox?.addEventListener('change', () => {
    appState.autoCheckUpdate = Boolean(dom.autoCheckUpdateCheckbox.checked);
    savePreferences();
  });
  dom.aboutDownloadUpdateBtn?.addEventListener('click', () => {
    const url = appState.latestReleaseUrl || appState.aboutInfo?.releasesUrl || 'https://github.com/yin-hen/clash-speedtest-desktop/releases';
    window.desktopAPI?.openExternalUrl?.(url);
  });
  dom.closeUpdatePromptBtn?.addEventListener('click', closeUpdatePromptModal);
  dom.updatePromptModal?.addEventListener('click', (e) => {
    if (e.target === dom.updatePromptModal) closeUpdatePromptModal();
  });
  dom.confirmUpdateBtn?.addEventListener('click', () => {
    const url = appState.latestReleaseUrl || appState.aboutInfo?.releasesUrl || 'https://github.com/yin-hen/clash-speedtest-desktop/releases';
    window.desktopAPI?.openExternalUrl?.(url);
    closeUpdatePromptModal();
  });
  dom.skipUpdateBtn?.addEventListener('click', () => {
    const ver = appState.lastUpdateResult?.latestVersion || '';
    if (ver) {
      appState.skippedUpdateVersion = ver;
      savePreferences();
    }
    dom.updateAvailableDot?.classList.add('hidden');
    syncMoreMenuDot();
    closeUpdatePromptModal();
    if (ver) {
      showToast(`已跳过 v${ver}，后续新版本仍会提醒`, 'ok');
    }
  });
  dom.aboutOpenRepoBtn?.addEventListener('click', () => {
    window.desktopAPI?.openExternalUrl?.(appState.aboutInfo?.repoUrl || 'https://github.com/yin-hen/clash-speedtest-desktop');
  });
  dom.aboutOpenReleasesBtn?.addEventListener('click', () => {
    window.desktopAPI?.openExternalUrl?.(appState.aboutInfo?.releasesUrl || 'https://github.com/yin-hen/clash-speedtest-desktop/releases');
  });
  dom.aboutOpenIssuesBtn?.addEventListener('click', () => {
    window.desktopAPI?.openExternalUrl?.(appState.aboutInfo?.issuesUrl || 'https://github.com/yin-hen/clash-speedtest-desktop/issues');
  });
  dom.bannerCloseBtn.addEventListener('click', hideBanner);

  wireConfigDropZone();

  if (dom.siteFilterSelect) {
    dom.siteFilterSelect.addEventListener('change', () => {
      appState.siteFilter = dom.siteFilterSelect.value;
      renderTableBody();
      updateActionButtons();
    });
  }

  if (dom.regionFilterSelect) {
    dom.regionFilterSelect.addEventListener('change', () => {
      appState.regionFilter = dom.regionFilterSelect.value;
      renderTableBody();
      updateActionButtons();
    });
  }

  bindMenuKeyboardNav(dom.moreMenuDropdown, dom.moreMenuBtn, closeMoreMenu);
  bindMenuKeyboardNav(dom.profilesDropdown, dom.pickRecentBtn, closeProfilesDropdown);
  bindMenuKeyboardNav(dom.rowContextMenu, null, closeRowContextMenu);
  wireTableDelegation();

  debouncedSearchRender = debounce(() => {
    renderTableBody();
    updateActionButtons();
  }, 150);

  dom.searchInput.addEventListener('input', () => {
    appState.searchText = dom.searchInput.value;
    if (!appState.searchText) {
      debouncedSearchRender.flush();
    } else {
      debouncedSearchRender();
    }
  });

  // Preview modal events
  dom.previewSearchInput.addEventListener('input', renderPreviewModalBody);
  dom.previewSelectFilteredBtn.addEventListener('click', () => {
    const q = dom.previewSearchInput.value.trim().toLowerCase();
    appState.previewSelectedNames = new Set(
      (appState.previewProxies || [])
        .filter((p) => !q || (p.name || '').toLowerCase().includes(q) || (p.type || '').toLowerCase().includes(q) || (p.server || '').toLowerCase().includes(q))
        .map((p) => p.name)
    );
    renderPreviewModalBody();
  });
  dom.previewSelectAllBtn.addEventListener('click', () => {
    appState.previewSelectedNames = new Set((appState.previewProxies || []).map((p) => p.name));
    renderPreviewModalBody();
  });
  dom.previewClearAllBtn.addEventListener('click', () => {
    appState.previewSelectedNames.clear();
    renderPreviewModalBody();
  });
  dom.closePreviewModalBtn.addEventListener('click', closePreviewModal);
  dom.startSelectedFromPreviewBtn.addEventListener('click', () => {
    const selected = Array.from(appState.previewSelectedNames);
    if (selected.length === 0) return;
    closePreviewModal();
    const allSelected = selected.length === appState.previewProxies.length;
    void handleStartTest({ targetNames: allSelected ? null : selected, isRetest: false });
  });
  dom.previewModal.addEventListener('click', (e) => {
    if (e.target === dom.previewModal) closePreviewModal();
  });

  // Export modal events
  dom.exportRenameCheckbox.addEventListener('change', () => {
    syncExportModalHints();
    savePreferences();
  });
  dom.exportTemplateSelect.addEventListener('change', () => {
    syncExportModalHints();
    savePreferences();
  });
  dom.exportReachableOnlyCheckbox.addEventListener('change', savePreferences);
  dom.closeExportModalBtn.addEventListener('click', closeExportModal);
  dom.exportCsvBtn.addEventListener('click', () => void handleExportAction('csv'));
  dom.copyExportYamlBtn.addEventListener('click', () => void handleExportAction('copy'));
  dom.saveExportYamlBtn.addEventListener('click', () => void handleExportAction('save'));
  dom.exportModal.addEventListener('click', (e) => {
    if (e.target === dom.exportModal) closeExportModal();
  });

  // History modal events
  dom.closeHistoryModalBtn.addEventListener('click', closeHistoryModal);
  document.getElementById('migrateBtn').addEventListener('click', async () => {
    if (!window.confirm('迁移文件包含节点名称、出口 IP、测速结果和部分设置，为明文 JSON。请妥善保管。继续导出？')) return;
    try {
      const prefs = JSON.parse(localStorage.getItem(STORAGE_KEYS.CONFIG) || '{}');
      const data = JSON.stringify(buildMigration(appState.historyRuns, prefs));
      const saved = await window.desktopAPI.saveTextFile(data, {
        title: '导出到 MihomoLens', defaultName: 'MihomoLens-v1.json',
        filters: [{ name: 'JSON', extensions: ['json'] }],
      });
      if (saved?.saved) showToast('迁移文件已保存', 'ok');
    } catch (err) {
      showToast('无法保存迁移文件，请检查文件路径。', 'error');
    }
  });

  dom.clearHistoryBtn.addEventListener('click', () => {
    if (appState.historyRuns.length === 0) return;
    if (!window.confirm('确定清空全部本地历史测速记录吗？')) return;
    appState.historyRuns = [];
    appState.currentHistoryId = null;
    localStorage.removeItem(STORAGE_KEYS.HISTORY);
    updateHistoryButtonBadge();
    renderHistoryModalList();
  });
  dom.historyModal.addEventListener('click', (e) => {
    if (e.target === dom.historyModal) closeHistoryModal();
  });

  // Add custom site modal events
  dom.openAddSiteBtn.addEventListener('click', openAddSiteModal);
  dom.cancelAddSiteBtn.addEventListener('click', closeAddSiteModal);
  dom.confirmAddSiteBtn.addEventListener('click', handleConfirmAddSite);
  const submitSiteOnEnter = (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      handleConfirmAddSite();
    }
  };
  dom.siteNameInput.addEventListener('keydown', submitSiteOnEnter);
  dom.siteUrlInput.addEventListener('keydown', submitSiteOnEnter);
  dom.addSiteModal.addEventListener('click', (e) => {
    if (e.target === dom.addSiteModal) closeAddSiteModal();
  });

  window.addEventListener('keydown', (e) => {
    if (modalFocus.handleTabKey(e)) {
      return;
    }
    const noModalOpen = !hasAnyOpenModal();
    const activeTag = (document.activeElement?.tagName || '').toLowerCase();
    const isTyping =
      activeTag === 'input' ||
      activeTag === 'textarea' ||
      activeTag === 'select' ||
      Boolean(document.activeElement?.isContentEditable);

    if (e.key === 'Escape') {
      closeRowContextMenu();
      closeProfilesDropdown();
      closeMoreMenu();
      if (streamingMenuOpen) {
        streamingMenuOpen = false;
        const menu = document.querySelector('#streamingSitesWrap .streaming-dropdown');
        if (menu) menu.classList.add('hidden');
      }
      closeAddSiteModal();
      closePreviewModal();
      closeExportModal();
      closeHistoryModal();
      closeAboutModal();
      closeUpdatePromptModal();
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f' && noModalOpen) {
      e.preventDefault();
      dom.searchInput?.focus();
      dom.searchInput?.select();
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a' && noModalOpen && !isTyping) {
      const visible = getFilteredSortedResults();
      if (visible.length > 0) {
        e.preventDefault();
        const allSelected = visible.every((r) => appState.selectedNames.has(r.proxyName));
        for (const r of visible) {
          if (allSelected) {
            appState.selectedNames.delete(r.proxyName);
          } else {
            appState.selectedNames.add(r.proxyName);
          }
        }
        renderTableHead();
        renderTableBody();
        updateActionButtons();
      }
    } else if (!e.ctrlKey && !e.metaKey && !e.altKey && e.key.toLowerCase() === 'r' && noModalOpen && !isTyping) {
      if (appState.results.length > 0 && canStartNewJob(appState.jobStatus) && appState.backendUrl) {
        e.preventDefault();
        handleRetestScope();
      }
    } else if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && canStartNewJob(appState.jobStatus)) {
      if (noModalOpen) {
        e.preventDefault();
        void handleStartTest();
      }
    }
  });

  window.desktopAPI.onBackendExited((payload) => {
    dom.versionPill.textContent = '后端已断开';
    appState.backendUrl = '';
    if (appState.createJobAbortController) {
      appState.createJobAbortController.abort();
      appState.createJobAbortController = null;
    }
    if (appState.jobStatus === 'running' || appState.jobStatus === 'starting') {
      appState.jobStatus = 'cancelled';
      closeEventStream();
      renderSettledJobUI();
    } else {
      updateActionButtons();
    }
    showBanner(`后端服务意外退出 (code=${payload?.code ?? 'unknown'})`, 'error', {
      label: '重启测速引擎',
      onClick: async () => {
        try {
          dom.versionPill.textContent = '正在重启引擎...';
          const restarted = await window.desktopAPI.restartBackend();
          appState.backendUrl = restarted.backendUrl;
          appState.authToken = restarted.authToken || '';
          const health = await apiRequest('/api/health');
          dom.versionPill.textContent = `引擎 ${health.version || 'dev'} · 已连接`;
          hideBanner();
          updateActionButtons();
        } catch (err) {
          dom.versionPill.textContent = '重启失败';
          showBanner(`重启测速引擎失败: ${err.message}`, 'error');
        }
      },
    });
  });
}

async function init() {
  loadHistoryFromLocalStorage();
  updateHistoryButtonBadge();
  wireEvents();
  try {
    const info = await window.desktopAPI.getBackendInfo();
    appState.backendUrl = info.backendUrl;
    appState.authToken = info.authToken || '';
    const health = await apiRequest('/api/health');
    appState.engineVersion = health.version || 'dev';
    appState.defaultServerUrl = health.defaultServerUrl || '';
    appState.defaultUploadUrl = health.defaultUploadUrl || CLOUDFLARE_UPLOAD_URL;
    dom.versionPill.textContent = `引擎 ${health.version || 'dev'} · 已连接`;
    await loadSavedPreferences(health.defaultSites || [], appState.defaultServerUrl);
    try {
      appState.localProfiles = (await window.desktopAPI.listLocalProfiles()) || [];
      syncConfigFriendlyLabel();
    } catch {
      // Ignore profile scan failure on startup.
    }
    renderSiteChips();
    renderQuickFilterChips();
    renderTableHead();
    renderTableBody();
    renderProgressAndStats();
    updateActionButtons();
    if (appState.autoCheckUpdate) {
      setTimeout(() => {
        void handleCheckUpdate({ silent: true });
      }, 3000);
    }
    if (!health.apiVersion || health.apiVersion < EXPECTED_API_VERSION) {
      showBanner('检测到后端可执行文件版本较旧，部分新导出/复测能力可能受限，请重新编译 clash-speedtest.exe。', 'error');
    }
  } catch (err) {
    dom.versionPill.textContent = '连接失败';
    showBanner(`无法连接到本地测速引擎: ${err.message}`, 'error');
  }
}

init();
