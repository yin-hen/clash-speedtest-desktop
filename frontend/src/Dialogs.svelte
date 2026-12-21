<script lang="ts">
  import { onMount } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { X, FolderOpen, Trash2, ExternalLink, Plus, RotateCw, Copy } from '@lucide/svelte'
  import { api, defaults, version } from './bridge'
  import { modes, type Workbench } from './workbench.svelte'
  import { speed, stages, regions } from './results'
  let { w }: { w: Workbench } = $props()
  import { parseMigration } from './migration'
  async function migrate() {
    try {
      const text = await api!.PickMigration()
      if (!text) return
      const { preferences, history } = parseMigration(text)
      const existing = new Set(w.history.map((h) => h.ID))
      let count = 0
      for (const h of history) {
        if (existing.has(h.ID)) continue
        await api!.Remember(h)
        count++
      }
      Object.assign(p, preferences)
      await w.list()
      w.toast('已导入设置和 ' + count + ' 条历史记录')
    } catch (e) {
      w.fail(e)
    }
  }
  let modal: HTMLDialogElement
  const titles = {
    settings: '高级设置',
    history: '历史记录',
    sources: '选择配置源',
    details: '节点详情',
    preview: '预览节点',
    export: '导出结果',
    about: '关于 MihomoLens',
    update: '发现新版本',
    confirm: '确认复测',
    site: '管理检测站点',
  }
  const p = $derived(w.prefs)
  const r = $derived(w.detail?.result)
  let input = $state(''),
    name = $state(''),
    url = $state(''),
    method = $state('GET')
  let selection = new SvelteSet<string>()
  let format = $state('proxies'),
    rename = $state(false),
    only = $state(false),
    saving = $state(false)
  const close = () => {
    w.dialog = null
  }
  onMount(() => {
    input = p.configInput
    if (w.historyView) format = 'csv'
    if (w.dialog === 'preview') for (const n of w.preview) selection.add(n.name)
    modal.showModal()
    return () => modal.close()
  })
  async function pick() {
    try {
      const path = await api!.Pick()
      if (path) {
        p.configInput = path
        close()
      }
    } catch (e) {
      w.fail(e)
    }
  }
  function add() {
    try {
      const u = new URL(url)
      if (!['https:', 'http:'].includes(u.protocol)) throw Error()
      p.sites.push({
        id: crypto.randomUUID(),
        name: name.trim() || u.hostname,
        url: u.href,
        method,
        enabled: true,
      })
      name = url = ''
    } catch {
      w.toast('请输入有效的 HTTP 或 HTTPS 地址')
    }
  }
  async function save() {
    saving = true
    try {
      await w.exportData(format, rename, only)
    } finally {
      saving = false
    }
  }
  function reset() {
    const d = defaults()
    Object.assign(p, {
      userAgent: d.userAgent,
      nodeConcurrent: d.nodeConcurrent,
      maxLatencyMs: d.maxLatencyMs,
      timeoutSec: d.timeoutSec,
      uploadTimeoutSec: d.uploadTimeoutSec,
      downloadSizeMb: d.downloadSizeMb,
      uploadSizeMb: d.uploadSizeMb,
      serverUrl: '',
      uploadUrl: '',
      filterRegex: '',
      blockKeywords: d.blockKeywords,
    })
  }
</script>

<dialog
  bind:this={modal}
  aria-labelledby="dialog-title"
  oncancel={(e) => {
    e.preventDefault()
    if (!saving) close()
  }}
>
  <div class="inline modalhead">
    <h2 id="dialog-title">{w.dialog ? titles[w.dialog] : ''}</h2>
    <div class="spacer"></div>
    <button class="ghost" title="关闭" disabled={saving} onclick={close}><X /></button>
  </div>
  <div class="body">
    {#if w.dialog === 'sources'}
      <textarea
        rows="4"
        placeholder="订阅链接、路径、YAML 或 Base64 内容"
        aria-label="配置内容"
        bind:value={input}></textarea>
      <div class="inline">
        <button onclick={pick}><FolderOpen />打开文件</button>
        <div class="spacer"></div>
        <button
          class="primary"
          onclick={() => {
            p.configInput = input.trim()
            close()
          }}
        >
          使用配置
        </button>
      </div>
      {#if p.recent.length}<h3>最近使用</h3>
        {#each p.recent as value, i}<div class="inline">
            <button
              class="entry"
              onclick={() => {
                p.configInput = value
                close()
              }}
            >
              {value.includes('://')
                ? '订阅 ' + (i + 1) + ' · ' + value.split('://')[0]
                : value.split(/[\\/]/).pop()}
            </button><button title="移除记录" onclick={() => p.recent.splice(i, 1)}><Trash2 /></button>
          </div>{/each}{/if}
      {#if w.profiles.length}<h3>本机配置</h3>
        {#each w.profiles as profile}<button
            class="entry"
            onclick={() => {
              p.configInput = profile.Path
              close()
            }}
          >
            {profile.Name}
          </button>{/each}{/if}
    {:else if w.dialog === 'settings'}
      <form
        onsubmit={(e) => {
          e.preventDefault()
          close()
        }}
      >
        <div class="fields">
          <label>
            延迟并发数<input required type="number" min="1" max="24" bind:value={p.nodeConcurrent} />
          </label>
          <label>
            延迟超时 (ms)<input required type="number" min="100" max="60000" bind:value={p.maxLatencyMs} />
          </label>
          <label>
            站点与下载超时 (秒)<input required type="number" min="1" max="60" bind:value={p.timeoutSec} />
          </label>
          <label>
            上传超时 (秒)<input required type="number" min="1" max="120" bind:value={p.uploadTimeoutSec} />
          </label>
          <label>
            下载大小 (MB)<input
              required
              type="number"
              min="0.1"
              step="0.1"
              max="1024"
              bind:value={p.downloadSizeMb}
            />
          </label>
          <label>
            上传大小 (MB)<input
              required
              type="number"
              min="0.1"
              step="0.1"
              max="1024"
              bind:value={p.uploadSizeMb}
            />
          </label>
          <label>包含正则<input bind:value={p.filterRegex} placeholder="所有节点" /></label>
          <label>排除关键词<input bind:value={p.blockKeywords} /></label>
        </div>
        <label>
          订阅 User-Agent<input bind:value={p.userAgent} list="agents" placeholder="默认" /><datalist
            id="agents"
          >
            <option value="clash-verge/v2.0.0"></option><option value="mihomo"></option><option
              value="ClashMeta"
            ></option>
          </datalist>
        </label>
        <label>
          下载测速地址<input type="url" bind:value={p.serverUrl} placeholder="默认 Google 下载源" />
        </label>
        <label>上传测速地址<input type="url" bind:value={p.uploadUrl} placeholder="默认 Cloudflare" /></label>
        <div class="inline">
          <button type="button" onclick={reset}>恢复默认参数</button>
          <div class="spacer"></div>
          <button type="submit" class="primary">完成</button>
        </div>
      </form>
    {:else if w.dialog === 'site'}
      {#each p.sites as s, i (s.id)}<div class="inline">
          <label class="entry">
            <input type="checkbox" bind:checked={s.enabled} />{s.name}
          </label>{#if !s.builtin}<button title="删除站点" onclick={() => p.sites.splice(i, 1)}>
              <Trash2 />
            </button>{/if}
        </div>{/each}
      <h3>自定义站点</h3>
      <div class="inline">
        <input aria-label="站点名称" placeholder="名称" bind:value={name} /><select
          aria-label="请求方法"
          bind:value={method}
        >
          <option>GET</option><option>HEAD</option>
        </select>
      </div>
      <div class="inline">
        <input aria-label="检测网址" placeholder="https://example.com" bind:value={url} /><button
          onclick={add}
          disabled={!url}
        >
          <Plus />添加
        </button>
      </div>
    {:else if w.dialog === 'preview'}
      <label class="entry">
        <input
          type="checkbox"
          checked={selection.size === w.preview.length}
          onchange={(e) => {
            selection.clear()
            if (e.currentTarget.checked) for (const n of w.preview) selection.add(n.name)
          }}
        />全选 {w.preview.length} 个节点
      </label>
      <div class="preview">
        {#each w.preview as n (n.name)}<label class="entry">
            <input
              type="checkbox"
              checked={selection.has(n.name)}
              onchange={() => (selection.has(n.name) ? selection.delete(n.name) : selection.add(n.name))}
            />{n.name}<span class="spacer"></span>{n.type}
          </label>{/each}
      </div>
      <button class="primary" disabled={!selection.size} onclick={() => w.run(false, [...selection])}>
        测速选中的 {selection.size} 个节点
      </button>
    {:else if w.dialog === 'details' && w.detail}
      <h3>{w.detail.id}</h3>
      <p>{w.detail.info.type} · {w.detail.info.server}:{w.detail.info.port} · {stages[w.detail.stage]}</p>
      {#if r}
        <dl>
          <dt>出口 IP</dt>
          <dd>
            {r.exitIp || '—'}
            {regions(r)}
            {#if r.exitIp}<button title="在 ipfinal 打开" onclick={() => api?.OpenIP(r!.exitIp!)}>
                <ExternalLink />
              </button>{/if}
          </dd>
          <dt>基准延迟</dt>
          <dd>{r.latencyMs ? r.latencyMs + ' ms' : r.latencyError || '—'}</dd>
          <dt>抖动 / 丢包率</dt>
          <dd>{r.jitterMs} ms / {r.packetLoss.toFixed(1)}%</dd>
          <dt>下载 / 上传</dt>
          <dd>{r.downloadError || speed(r.downloadSpeed)} / {r.uploadError || speed(r.uploadSpeed)}</dd>
          {#each r.siteResults as s}<dt>{s.name}</dt>
            <dd>
              {s.region || ''}
              {s.status_code || ''} · {s.latency_ms} ms · {s.detail || s.error || s.status}
            </dd>{/each}
        </dl>
      {/if}
      <div class="inline">
        <button
          onclick={async () => {
            await window.runtime.ClipboardSetText(w.detail!.id)
            w.toast('已复制')
          }}
        >
          <Copy />复制名称
        </button>
        <div class="spacer"></div>
        <button
          disabled={w.busy || w.historyView}
          class="primary"
          onclick={() => w.run(true, [w.detail!.id])}
        >
          <RotateCw />复测此节点
        </button>
      </div>
    {:else if w.dialog === 'confirm'}
      <p>将复测当前列表中的 {w.targets.length} 个节点，模式为「{modes[p.mode]}」。</p>
      <button class="primary" onclick={() => w.run(true)}>开始复测</button>
    {:else if w.dialog === 'history'}
      <p>最多保留 50 条记录，恢复后可查看结果和导出 CSV。</p>
      <button onclick={migrate} title="从 v1 迁移文件导入历史、主题、模式、并发与延迟超时">
        导入 v1 历史和偏好
      </button>
      {#each w.history as h (h.ID)}
        <div class="inline">
          <button class="entry" onclick={() => w.recall(h.ID)}>
            {new Date(h.Time).toLocaleString()} · {modes[h.Mode]} · {h.Count} 个节点
          </button><button
            title="删除记录"
            onclick={async () => {
              await api!.Forget(h.ID)
              await w.list()
            }}
          >
            <Trash2 />
          </button>
        </div>
      {:else}<h3>尚无测速记录</h3>{/each}
    {:else if w.dialog === 'export'}
      <h3>导出 {w.targets.length} 个节点</h3>
      <label>
        文件类型<select bind:value={format}>
          <option disabled={w.historyView} value="proxies">Clash 节点列表 · YAML</option><option
            disabled={w.historyView}
            value="full_profile"
          >
            完整 Clash 配置 · YAML
          </option><option value="csv">测速报告 · CSV</option>
        </select>
      </label>
      <label class="entry"><input type="checkbox" bind:checked={only} />仅导出可达节点</label>
      {#if format !== 'csv'}<label class="entry">
          <input type="checkbox" bind:checked={rename} />按 IP 归属地重命名（需查询外部 IP 服务）
        </label>
        <p>YAML 文件包含节点连接凭据，请妥善保管。</p>{/if}
      <button class="primary" disabled={saving} onclick={save}>{saving ? '保存中…' : '保存文件'}</button>
    {:else if w.dialog === 'about'}
      <h3>MihomoLens v{version}</h3>
      <p>
        基于 Mihomo 的节点测速与站点可用性检测工具。项目早期基于 faceair/clash-speedtest 增强开发，遵循
        GPL-3.0。
      </p>
      <label class="entry"><input type="checkbox" bind:checked={p.autoCheck} />启动时检查更新</label>
      <div class="inline">
        <button onclick={() => api?.OpenRelease()}>GitHub Releases <ExternalLink /></button><button
          onclick={() => w.check(true)}
        >
          检查更新
        </button>
      </div>
    {:else if w.dialog === 'update' && w.release}
      <h3>{w.release.tag_name}</h3>
      <pre>{w.release.body?.slice(0, 1200)}</pre>
      <div class="inline">
        <button
          onclick={() => {
            p.skip = w.release!.tag_name
            close()
          }}
        >
          跳过此版本
        </button>
        <div class="spacer"></div>
        <button onclick={close}>关闭</button><button
          class="primary"
          onclick={() => {
            void api?.OpenRelease()
            close()
          }}
        >
          前往更新
        </button>
      </div>
    {/if}
    {#if w.notice}<p role="status">{w.notice}</p>{/if}
    {#if w.error}<div class="error" role="alert">
        {w.error}<button title="关闭错误" onclick={() => (w.error = '')}><X /></button>
      </div>{/if}
  </div>
</dialog>
