const { app, BrowserWindow, ipcMain, dialog, clipboard, safeStorage, shell } = require('electron');
const path = require('path');
const fs = require('fs');
const os = require('os');
const crypto = require('crypto');
const { spawn } = require('child_process');
const readline = require('readline');
const { pathToFileURL } = require('url');
const { parseClashVergeProfilesIndex } = require('./profiles.cjs');

if (process.env.CLASH_SPEEDTEST_SMOKE === '1') {
  app.setPath('userData', path.join(os.tmpdir(), 'clash-speedtest-desktop-smoke'));
} else if (
  process.env.CLASH_SPEEDTEST_PORTABLE === '1' ||
  fs.existsSync(path.join(path.dirname(process.execPath), 'PORTABLE'))
) {
  const portableDataDir = path.join(path.dirname(process.execPath), 'data');
  fs.mkdirSync(portableDataDir, { recursive: true });
  app.setPath('userData', portableDataDir);
}

let mainWindow = null;
let backendProcess = null;
let backendUrl = null;
let isQuitting = false;
const backendToken = crypto.randomBytes(32).toString('hex');

function resolveBackendExecutable() {
  const exeName = process.platform === 'win32' ? 'clash-speedtest.exe' : 'clash-speedtest';
  const candidates = [
    path.join(__dirname, '..', exeName),
    path.join(process.resourcesPath || '', exeName),
    path.join(path.dirname(process.execPath), exeName),
  ];
  for (const candidate of candidates) {
    if (candidate && fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return null;
}

function startBackendServer() {
  return new Promise((resolve, reject) => {
    const exePath = resolveBackendExecutable();
    if (!exePath) {
      reject(new Error('未找到 clash-speedtest 后端可执行文件，请先在仓库根目录执行 go build'));
      return;
    }

    const child = spawn(exePath, ['-serve', '-listen', '127.0.0.1:0', '-watch-stdin'], {
      windowsHide: true,
      stdio: ['pipe', 'pipe', 'pipe'],
      env: {
        ...process.env,
        CLASH_SPEEDTEST_API_TOKEN: backendToken,
      },
    });
    backendProcess = child;

    let settled = false;
    const startupTimer = setTimeout(() => {
      if (!settled) {
        settled = true;
        reject(new Error('后端服务启动超时'));
      }
    }, 15000);

    const rl = readline.createInterface({ input: child.stdout });
    rl.on('line', (line) => {
      const trimmed = line.trim();
      if (trimmed.startsWith('READY ')) {
        const url = trimmed.slice('READY '.length).trim();
        backendUrl = url;
        if (!settled) {
          settled = true;
          clearTimeout(startupTimer);
          resolve(url);
        }
      }
    });

    let stderrBuffer = '';
    const maxStderrChars = 16384;
    child.stderr.on('data', (chunk) => {
      stderrBuffer += chunk.toString();
      if (stderrBuffer.length > maxStderrChars) {
        stderrBuffer = stderrBuffer.slice(-maxStderrChars);
      }
    });

    child.on('error', (err) => {
      if (!settled) {
        settled = true;
        clearTimeout(startupTimer);
        reject(err);
      }
    });

    child.on('exit', (code) => {
      backendProcess = null;
      if (!settled) {
        settled = true;
        clearTimeout(startupTimer);
        reject(new Error(`后端进程提前退出 (code=${code}): ${stderrBuffer || '无错误输出'}`));
      } else if (!isQuitting && mainWindow && !mainWindow.isDestroyed()) {
        mainWindow.webContents.send('backend:exited', { code, stderr: stderrBuffer });
      }
    });
  });
}

function stopBackendServer() {
  if (!backendProcess) {
    return;
  }
  const proc = backendProcess;
  backendProcess = null;
  try {
    if (proc.stdin && !proc.stdin.destroyed) {
      proc.stdin.end();
    }
  } catch {
    // Ignore stdin close errors.
  }
  try {
    if (!proc.killed) {
      proc.kill();
    }
  } catch {
    // Ignore errors when process already exited.
  }
}

function createWindow() {
  const isSmokeTest = process.env.CLASH_SPEEDTEST_SMOKE === '1';
  mainWindow = new BrowserWindow({
    width: 1340,
    height: 860,
    minWidth: 980,
    minHeight: 640,
    show: !isSmokeTest,
    backgroundColor: '#ffffff',
    title: 'Clash Speedtest Desktop',
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });

  if (isSmokeTest) {
    const consoleErrors = [];
    mainWindow.webContents.on('console-message', (_event, level, message) => {
      if (level >= 3) {
        consoleErrors.push(message);
      }
    });
    mainWindow.webContents.once('did-finish-load', async () => {
      try {
        await new Promise((r) => setTimeout(r, 800));
        const versionText = await mainWindow.webContents.executeJavaScript(
          'document.getElementById("versionPill")?.textContent || ""'
        );
        const chipCount = await mainWindow.webContents.executeJavaScript(
          'document.querySelectorAll("#siteChipsContainer .site-chip").length'
        );
        if (!versionText.includes('已连接') || chipCount < 5 || consoleErrors.length > 0) {
          console.error('SMOKE_FAILED', { versionText, chipCount, consoleErrors });
          isQuitting = true;
          stopBackendServer();
          app.exit(1);
          return;
        }
        // Verify full mode keeps Google download URL while using Cloudflare for upload only, then test fast job + row expansion.
        const e2eResult = await mainWindow.webContents.executeJavaScript(`
          (async () => {
            const modeEl = document.getElementById('modeSelect');
            modeEl.value = 'full';
            modeEl.dispatchEvent(new Event('change'));
            const fullServer = document.getElementById('serverUrlInput').value;
            const fullUpload = document.getElementById('uploadUrlInput').value;
            const hintVisible = !document.getElementById('fullModeHint').classList.contains('hidden');
            modeEl.value = 'fast';
            modeEl.dispatchEvent(new Event('change'));

            document.getElementById('configInput').value = 'vless://11111111-1111-1111-1111-111111111111@127.0.0.1:1?type=tcp#SmokeNode';
            document.getElementById('timeoutInput').value = '1';
            document.getElementById('startBtn').click();
            const deadline = Date.now() + 15000;
            while (Date.now() < deadline) {
              const row = document.querySelector('#tableBody tr.node-row');
              const stopDisabled = document.getElementById('stopBtn').disabled;
              if (row && stopDisabled) {
                row.click();
                await new Promise(r => setTimeout(r, 100));
                const detail = document.querySelector('#tableBody tr.detail-row');
                const cards = document.querySelectorAll('#tableBody tr.detail-row .site-detail-card').length;
                return { rowFound: true, detailFound: Boolean(detail), cards, fullServer, fullUpload, hintVisible };
              }
              await new Promise(r => setTimeout(r, 200));
            }
            return { rowFound: false, detailFound: false, cards: 0, fullServer, fullUpload, hintVisible };
          })()
        `);
        if (
          !e2eResult.rowFound ||
          !e2eResult.detailFound ||
          e2eResult.cards !== 5 ||
          !e2eResult.fullServer.includes('dl.google.com') ||
          e2eResult.fullUpload !== 'https://speed.cloudflare.com/__up' ||
          !e2eResult.hintVisible ||
          consoleErrors.length > 0
        ) {
          console.error('SMOKE_E2E_FAILED', { e2eResult, consoleErrors });
          isQuitting = true;
          stopBackendServer();
          app.exit(1);
          return;
        }
        const screenshotPath = process.env.CLASH_SPEEDTEST_SCREENSHOT;
        if (screenshotPath) {
          mainWindow.showInactive();
          await mainWindow.webContents.executeJavaScript(
            'new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))'
          );
          await new Promise((r) => setTimeout(r, 150));
          const image = await mainWindow.webContents.capturePage();
          fs.writeFileSync(screenshotPath, image.toPNG());
        }
        console.log('SMOKE_OK', JSON.stringify({ backendUrl, versionText, chipCount, e2eResult }));
        isQuitting = true;
        stopBackendServer();
        app.exit(0);
      } catch (err) {
        console.error('SMOKE_ERROR', err);
        isQuitting = true;
        stopBackendServer();
        app.exit(1);
      }
    });
  }

  const indexHtmlPath = path.join(__dirname, 'renderer', 'index.html');
  const allowedRendererUrl = pathToFileURL(indexHtmlPath).href.toLowerCase();

  mainWindow.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  mainWindow.webContents.on('will-navigate', (event, targetUrl) => {
    const cleanTarget = String(targetUrl || '').split('#')[0].split('?')[0].toLowerCase();
    if (cleanTarget !== allowedRendererUrl) {
      event.preventDefault();
    }
  });

  mainWindow.loadFile(indexHtmlPath);
}

ipcMain.handle('app:getBackendInfo', async () => {
  return {
    backendUrl,
    authToken: backendToken,
    platform: process.platform,
  };
});

ipcMain.handle('app:restartBackend', async () => {
  stopBackendServer();
  backendUrl = null;
  await startBackendServer();
  return {
    backendUrl,
    authToken: backendToken,
    platform: process.platform,
  };
});

function getSecurePrefsPath() {
  return path.join(app.getPath('userData'), 'secure-prefs.bin');
}

ipcMain.handle('securePrefs:load', async () => {
  const available = typeof safeStorage?.isEncryptionAvailable === 'function' && safeStorage.isEncryptionAvailable();
  if (!available) {
    return { available: false, configInput: '', recentConfigs: [] };
  }
  const filePath = getSecurePrefsPath();
  if (!fs.existsSync(filePath)) {
    return { available: true, configInput: '', recentConfigs: [] };
  }
  try {
    const encrypted = fs.readFileSync(filePath);
    const plaintext = safeStorage.decryptString(encrypted);
    const parsed = JSON.parse(plaintext);
    return {
      available: true,
      configInput: typeof parsed?.configInput === 'string' ? parsed.configInput : '',
      recentConfigs: Array.isArray(parsed?.recentConfigs) ? parsed.recentConfigs.slice(0, 6) : [],
    };
  } catch {
    return { available: true, configInput: '', recentConfigs: [] };
  }
});

ipcMain.handle('securePrefs:save', async (_event, payload = {}) => {
  const available = typeof safeStorage?.isEncryptionAvailable === 'function' && safeStorage.isEncryptionAvailable();
  if (!available) {
    return { saved: false, available: false };
  }
  const sanitized = {
    configInput: typeof payload.configInput === 'string' ? payload.configInput : '',
    recentConfigs: Array.isArray(payload.recentConfigs) ? payload.recentConfigs.slice(0, 6) : [],
  };
  const filePath = getSecurePrefsPath();
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const encrypted = safeStorage.encryptString(JSON.stringify(sanitized));
  fs.writeFileSync(filePath, encrypted);
  return { saved: true, available: true };
});

ipcMain.handle('dialog:openConfigFile', async () => {
  const res = await dialog.showOpenDialog(mainWindow, {
    title: '选择 Clash 配置或订阅文件',
    properties: ['openFile'],
    filters: [
      { name: 'Config Files', extensions: ['yaml', 'yml', 'txt', 'conf'] },
      { name: 'All Files', extensions: ['*'] },
    ],
  });
  if (res.canceled || res.filePaths.length === 0) {
    return null;
  }
  return res.filePaths[0];
});

async function saveDialogAndWrite(content, title, defaultPath, filters) {
  const res = await dialog.showSaveDialog(mainWindow, {
    title,
    defaultPath,
    filters,
  });
  if (res.canceled || !res.filePath) {
    return { saved: false };
  }
  fs.writeFileSync(res.filePath, String(content || ''), 'utf8');
  return { saved: true, filePath: res.filePath };
}

ipcMain.handle('dialog:saveYamlFile', async (_event, yamlContent, defaultName) => {
  return saveDialogAndWrite(
    yamlContent,
    '导出 Clash 配置文件',
    defaultName || 'clash-speedtest-filtered.yaml',
    [
      { name: 'YAML Files', extensions: ['yaml', 'yml'] },
      { name: 'All Files', extensions: ['*'] },
    ]
  );
});

ipcMain.handle('dialog:saveTextFile', async (_event, textContent, opts = {}) => {
  return saveDialogAndWrite(
    textContent,
    opts.title || '导出文件',
    opts.defaultName || 'export.txt',
    Array.isArray(opts.filters) && opts.filters.length > 0
      ? opts.filters
      : [{ name: 'All Files', extensions: ['*'] }]
  );
});

ipcMain.handle('profiles:listLocal', async () => {
  const candidates = [];
  try {
    const appData = app.getPath('appData');
    candidates.push(
      { label: 'Clash Verge Rev', dir: path.join(appData, 'io.github.clash-verge-rev.clash-verge-rev', 'profiles') },
      { label: 'Clash Verge', dir: path.join(appData, 'clash-verge', 'profiles') }
    );
  } catch {
    // Ignore if appData unavailable.
  }
  candidates.push(
    { label: 'Clash Verge (.config)', dir: path.join(os.homedir(), '.config', 'clash-verge', 'profiles') },
    { label: 'Clash for Windows', dir: path.join(os.homedir(), '.config', 'clash', 'profiles') },
    { label: 'Mihomo', dir: path.join(os.homedir(), '.config', 'mihomo') }
  );

  const discovered = [];
  const seen = new Set();
  for (const cand of candidates) {
    try {
      if (!fs.existsSync(cand.dir)) continue;

      // Prefer Clash Verge / CFW profiles.yaml index so friendly names are shown
      // and non-proxy merge/script files are excluded cleanly.
      const indexPath = path.join(path.dirname(cand.dir), 'profiles.yaml');
      let loadedFromIndex = false;
      if (fs.existsSync(indexPath)) {
        try {
          const indexed = parseClashVergeProfilesIndex(fs.readFileSync(indexPath, 'utf8'));
          for (const item of indexed) {
            const fullPath = path.isAbsolute(item.file) ? item.file : path.join(cand.dir, item.file);
            if (!fs.existsSync(fullPath) || seen.has(fullPath)) continue;
            const stat = fs.statSync(fullPath);
            if (!stat.isFile() || stat.size <= 0) continue;
            seen.add(fullPath);
            discovered.push({
              source: cand.label,
              name: item.name || item.file,
              profileType: item.type,
              filePath: fullPath,
              mtimeMs: item.updatedMs || stat.mtimeMs,
            });
            loadedFromIndex = true;
          }
        } catch {
          loadedFromIndex = false;
        }
      }
      if (loadedFromIndex) continue;

      const entries = fs.readdirSync(cand.dir, { withFileTypes: true });
      for (const entry of entries) {
        if (!entry.isFile()) continue;
        const ext = path.extname(entry.name).toLowerCase();
        if (ext !== '.yaml' && ext !== '.yml') continue;
        const fullPath = path.join(cand.dir, entry.name);
        if (seen.has(fullPath)) continue;
        seen.add(fullPath);
        const stat = fs.statSync(fullPath);
        if (stat.size <= 0) continue;
        discovered.push({
          source: cand.label,
          name: entry.name,
          filePath: fullPath,
          mtimeMs: stat.mtimeMs,
        });
      }
    } catch {
      // Ignore inaccessible folders.
    }
  }
  discovered.sort((a, b) => b.mtimeMs - a.mtimeMs);
  return discovered.slice(0, 20);
});

ipcMain.handle('clipboard:writeText', (_event, text) => {
  clipboard.writeText(String(text || ''));
  return true;
});

const REPO_OWNER = 'yin-hen';
const REPO_NAME = 'clash-speedtest-desktop';
const REPO_URL = `https://github.com/${REPO_OWNER}/${REPO_NAME}`;

function compareSemverStrings(current, latest) {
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

ipcMain.handle('app:getAboutInfo', () => {
  return {
    appName: 'Clash Speedtest Desktop',
    version: app.getVersion(),
    electronVersion: process.versions.electron || '',
    chromeVersion: process.versions.chrome || '',
    nodeVersion: process.versions.node || '',
    platform: `${process.platform} (${process.arch})`,
    license: 'GPL-3.0',
    repoUrl: REPO_URL,
    releasesUrl: `${REPO_URL}/releases`,
    issuesUrl: `${REPO_URL}/issues`,
  };
});

ipcMain.handle('app:checkUpdate', async () => {
  const currentVersion = app.getVersion();
  const apiUrl = `https://api.github.com/repos/${REPO_OWNER}/${REPO_NAME}/releases/latest`;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  try {
    const resp = await fetch(apiUrl, {
      method: 'GET',
      signal: controller.signal,
      headers: {
        Accept: 'application/vnd.github+json',
        'User-Agent': `clash-speedtest-desktop/${currentVersion}`,
      },
    });
    if (!resp.ok) {
      throw new Error(`GitHub API 返回 HTTP ${resp.status}`);
    }
    const data = await resp.json();
    const latestTag = String(data?.tag_name || '').trim();
    if (!latestTag) {
      throw new Error('未获取到有效发布版本信息');
    }
    const hasUpdate = compareSemverStrings(currentVersion, latestTag) > 0;
    const rawBody = String(data?.body || '').trim();
    const notes = rawBody.length > 600 ? `${rawBody.slice(0, 600)}...` : rawBody;
    return {
      ok: true,
      currentVersion,
      latestVersion: latestTag.replace(/^v/i, ''),
      latestTag,
      hasUpdate,
      releaseName: String(data?.name || latestTag),
      releaseUrl: String(data?.html_url || `${REPO_URL}/releases`),
      publishedAt: String(data?.published_at || ''),
      notes,
    };
  } catch (err) {
    const isTimeout = err && err.name === 'AbortError';
    return {
      ok: false,
      currentVersion,
      error: isTimeout ? '连接 GitHub 超时，请稍后重试或直接访问 Releases 页面' : (err?.message || '检查更新失败'),
      releasesUrl: `${REPO_URL}/releases`,
    };
  } finally {
    clearTimeout(timer);
  }
});

ipcMain.handle('shell:openExternal', async (_event, rawUrl) => {
  const str = String(rawUrl || '').trim();
  if (!/^https?:\/\//i.test(str)) {
    return false;
  }
  await shell.openExternal(str);
  return true;
});

app.whenReady().then(async () => {
  try {
    await startBackendServer();
  } catch (err) {
    dialog.showErrorBox('启动后端失败', err.message || String(err));
    app.quit();
    return;
  }

  createWindow();

  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) {
      createWindow();
    }
  });
});

app.on('before-quit', () => {
  isQuitting = true;
  stopBackendServer();
});

app.on('window-all-closed', () => {
  isQuitting = true;
  stopBackendServer();
  if (process.platform !== 'darwin') {
    app.quit();
  }
});
