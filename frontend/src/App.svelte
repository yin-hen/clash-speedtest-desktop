<script lang="ts">
  import { onMount } from 'svelte'
  import {
    Play,
    Square,
    Radar,
    History,
    SlidersHorizontal,
    FolderOpen,
    ChevronDown,
    Sun,
    Moon,
    Monitor,
    Info,
    Search,
    Download,
    RotateCw,
    Eye,
    X,
    Activity,
    Globe2,
    ListRestart,
  } from '@lucide/svelte'
  import { api, version } from './bridge'
  import { Workbench, modes } from './workbench.svelte'
  import { elapsed } from './results'
  import Table from './Table.svelte'
  import Dialogs from './Dialogs.svelte'
  const w = new Workbench()
  let search: HTMLInputElement
  const count = $derived(w.busy ? 0 : w.targets.length)
  const p = $derived(w.prefs)
  const enabled = $derived(p.sites.filter((s) => s.enabled))
  const siteTitle = $derived('管理检测站点 · ' + (enabled.map((s) => s.name).join('、') || '尚未选择'))
  const themes = ['auto', 'light', 'dark'] as const
  const filters = $derived([
    ['all', '全部', w.rows.length],
    ['ok', '基准可达', w.metrics.ok],
    ['ai', 'AI 全解锁', w.metrics.ai],
    ['multi', '多国分流', w.metrics.multi],
  ] as const)
  onMount(() => {
    const off = window.runtime?.EventsOn('progress', w.receive)
    window.runtime?.OnFileDrop((_x, _y, paths) => {
      if (!w.busy && paths?.[0]) {
        p.configInput = paths[0]
        w.dialog = null
      }
    }, false)
    void w.init()
    const t = setTimeout(() => {
      if (w.ready && p.autoCheck) void w.check(false)
    }, 3500)
    return () => {
      off?.()
      clearTimeout(t)
      window.runtime?.OnFileDropOff()
    }
  })
  $effect(() => {
    document.documentElement.dataset.theme = p.theme
    if (!w.ready || !window.runtime) return
    if (p.theme === 'light') window.runtime.WindowSetLightTheme()
    else if (p.theme === 'dark') window.runtime.WindowSetDarkTheme()
    else window.runtime.WindowSetSystemDefaultTheme()
  })
  $effect(() => {
    if (!w.ready) return
    const value = JSON.stringify({
      ...p,
      configInput: p.configInput.includes('\n') || p.configInput.length > 2048 ? '' : p.configInput,
    })
    const t = setTimeout(() => w.persist(value), 300)
    return () => clearTimeout(t)
  })
  function keydown(e: KeyboardEvent) {
    if (w.dialog || e.isComposing) return
    if (e.ctrlKey && e.key === 'Enter') {
      e.preventDefault()
      if (w.busy) void w.stop()
      else void w.run()
      return
    }
    if (e.ctrlKey && e.key === 'f') {
      e.preventDefault()
      search.focus()
      return
    }
    if (
      e.target instanceof HTMLInputElement ||
      e.target instanceof HTMLTextAreaElement ||
      e.target instanceof HTMLSelectElement
    )
      return
    if (e.ctrlKey && e.key === 'a') {
      e.preventDefault()
      w.selectAll(true)
    }
    if (e.key === 'Escape') {
      w.selected.clear()
      w.clearFilters()
    }
    if (!e.ctrlKey && !e.altKey && e.key === 'r' && count && !w.historyView) w.retry()
  }
</script>

<svelte:window onkeydown={keydown} />
<svelte:head>
  <title>{w.busy ? '[' + w.metrics.total + '/' + w.rows.length + '] ' : ''}MihomoLens · 节点测速</title>
</svelte:head>
<header>
  <h1 class="brand" title={'MihomoLens v' + version}>
    <Radar size={25} strokeWidth={2.2} /><span class="sr">MihomoLens</span>
  </h1>
  <div class="inline configline">
    <div class="source">
      <button class="ghost" disabled={w.busy} title="本机与最近配置" onclick={() => (w.dialog = 'sources')}>
        <FolderOpen />
      </button>
      {#if w.title || p.configInput.includes('\n')}
        <button class="ghost alias" disabled={w.busy} onclick={() => (w.dialog = 'sources')}>
          {w.title || '已粘贴配置内容'}
        </button>
      {:else}
        <input
          aria-label="配置源"
          disabled={w.busy}
          placeholder="输入订阅链接或本地文件路径"
          type={p.configInput.includes('://') || p.configInput.length > 180 ? 'password' : 'text'}
          autocomplete="off"
          bind:value={p.configInput}
          onpaste={(e) => {
            const s = e.clipboardData?.getData('text').trim()
            if (s?.includes('\n')) {
              e.preventDefault()
              p.configInput = s
            }
          }}
        />
      {/if}
      <button class="ghost" title="选择配置源" disabled={w.busy} onclick={() => (w.dialog = 'sources')}>
        <ChevronDown />
      </button>
    </div>
    <button
      class="ghost"
      title="预览节点"
      disabled={w.busy || !p.configInput || !w.ready}
      onclick={() => w.inspect()}
    >
      <Eye /><span class="wide">预览</span>
    </button>

    <div class="segment">
      {#each Object.entries(modes) as [id, label]}<button
          disabled={w.busy}
          class={{ active: p.mode === id }}
          aria-pressed={p.mode === id}
          onclick={() => (p.mode = id as keyof typeof modes)}
        >
          {label}
        </button>{/each}
    </div>

    <button
      class="ghost sites-btn"
      title={siteTitle}
      aria-haspopup="dialog"
      aria-label={'管理检测站点，已启用 ' + enabled.length + ' 个'}
      disabled={w.busy}
      onclick={() => (w.dialog = 'site')}
    >
      <Globe2 />站点 <span>{enabled.length}</span>
    </button>
  </div>
  <div class="inline utilities">
    <button class="ghost" disabled={w.busy} onclick={() => w.list()} title="历史记录">
      <History /><span class="wide">历史记录</span>
    </button>
    <button class="ghost" disabled={w.busy} onclick={() => (w.dialog = 'settings')} title="高级设置">
      <SlidersHorizontal /><span class="wide">设置</span>
    </button>
    <button
      class="ghost"
      title={'主题 · ' + { auto: '跟随系统', light: '浅色', dark: '深色' }[p.theme]}
      onclick={() => (p.theme = themes[(themes.indexOf(p.theme) + 1) % 3])}
    >
      {#if p.theme === 'auto'}<Monitor />{:else if p.theme === 'light'}<Sun />{:else}<Moon />{/if}
    </button>
    <button class="ghost" title="关于与更新" onclick={() => (w.dialog = 'about')}><Info /></button>
    <span class="divider"></span>
    {#if w.busy}<button class="danger primary" disabled={w.stopping} onclick={() => w.stop()}>
        <Square fill="currentColor" />{w.stopping ? '正在停止' : w.loading ? '取消加载' : '停止测速'}
      </button>
    {:else}<button class="primary" disabled={!w.ready} title="Ctrl + Enter" onclick={() => w.run()}>
        <Play fill="currentColor" />开始测速
      </button>{/if}
  </div>
</header>
<main>
  {#if w.error}<div class="error" role="alert">
      {w.error}<button title="关闭错误" class="ghost" onclick={() => (w.error = '')}><X /></button>
    </div>{/if}
  <section class="panel workspace">
    <div class="toolbar">
      <div class="tabs">
        {#each filters as [id, label, n]}<button
            class={{ current: w.filter === id }}
            aria-pressed={w.filter === id}
            disabled={w.retest}
            onclick={() => (w.filter = id)}
          >
            {label} <span>{n}</span>
          </button>{/each}
      </div>

      <div class="inline tools">
        <label class="search">
          <Search /><input
            type="search"
            placeholder="搜索节点、协议、IP 或地区"
            aria-label="搜索节点"
            disabled={w.retest}
            bind:this={search}
            bind:value={w.search}
          /><kbd>Ctrl F</kbd>
        </label>
        <select aria-label="筛选站点" disabled={w.retest} bind:value={w.site}>
          <option value="">全部站点</option>{#each w.sites as s}<option value={s.id}>
              {s.name} 可用
            </option>{/each}
        </select>
        <select aria-label="筛选地区" disabled={w.retest} bind:value={w.country}>
          <option value="">全部地区</option>{#each w.regions as region}<option>{region}</option>{/each}
        </select>
        {#if w.search || w.site || w.country || w.filter !== 'all'}<button
            class="ghost reset"
            title="清除筛选"
            disabled={w.retest}
            onclick={() => w.clearFilters()}
          >
            <ListRestart />
          </button>{/if}
        <select aria-label="站点显示方式" bind:value={p.cell}>
          <option value="all">地区和延迟</option><option value="region">仅地区</option><option value="delay">
            仅延迟
          </option>
        </select>
      </div>

      <div class="inline batch">
        {#if !w.historyView}<button disabled={!count} onclick={() => w.retry()}>
            <RotateCw />复测{count ? ' ' + count : ''}
          </button>{/if}
        <button disabled={!count} onclick={() => (w.dialog = 'export')}>
          <Download />导出{count ? ' ' + count : ''}
        </button>
      </div>
    </div>
    <Table {w} />
    <footer>
      <div class="inline summary">
        {#if w.status === '就绪'}<span class={{ dot: true, online: w.ready }}></span><strong>
            {w.ready ? '引擎就绪' : '连接中'}
          </strong>{:else}<Activity /><strong>{w.status}</strong>{/if}
        <span class="numbers">{w.metrics.total} / {w.rows.length}</span>
        <div class="track">
          <div style:width={(w.rows.length ? (100 * w.metrics.total) / w.rows.length : 0) + '%'}></div>
        </div>
        <span class="numbers">{elapsed(w.time)}</span>
        <span class="divider"></span>
        <span>平均延迟 <b>{w.metrics.ok ? Math.round(w.metrics.sum / w.metrics.ok) + ' ms' : '—'}</b></span>
      </div>
      <div class="inline scope">
        <span class="divider"></span>显示 {w.visible.length} 个节点
        {#if w.selected.size}<button class="ghost" onclick={() => w.selected.clear()}>
            已选 {w.selected.size} 个 <X />
          </button>{/if}
      </div>
      <div class="spacer"></div>
      <div class="inline context">
        {#if w.best}<button
            class="recommend"
            title={w.best.proxyName}
            onclick={() => w.show(w.index.get(w.best!.proxyName)!)}
          >
            推荐 · {w.best.proxyName} · {w.best.latencyMs} ms
          </button>{/if}
      </div>

      {#if w.historyView}<span class="info">历史快照 · 仅可导出 CSV</span>
      {:else if p.mode !== 'fast'}<span class="cost">
          每节点 ↓ {p.downloadSizeMb} MB{p.mode === 'full' ? '　↑ ' + p.uploadSizeMb + ' MB' : ''}
        </span>
      {:else}<span class="info">延迟并发 {p.nodeConcurrent}　·　{enabled.length} 个检测站点</span>{/if}
    </footer>
  </section>
</main>
{#if w.dialog}<Dialogs {w} />{/if}
{#if w.notice && !w.dialog}<div class="toast" role="status">{w.notice}</div>{/if}
<div class="sr" aria-live="polite">{w.status}</div>
