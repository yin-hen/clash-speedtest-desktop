<script lang="ts">
  import { onMount } from 'svelte'
  import {
    Virtualizer,
    elementScroll,
    observeElementOffset,
    observeElementRect,
    type VirtualItem,
  } from '@tanstack/virtual-core'
  import {
    ArrowDown,
    ArrowUp,
    ChevronsUpDown,
    RotateCw,
    Copy,
    ChevronRight,
    ListFilter,
    FolderOpen,
  } from '@lucide/svelte'
  import { baseline, regions, speed, stages } from './results'
  import type { Workbench, Row } from './workbench.svelte'
  let { w }: { w: Workbench } = $props()
  let scroller: HTMLDivElement
  let items = $state.raw<VirtualItem[]>([])
  let height = $state(0)
  const rowHeight = 36
  const latencyScale = 500
  const virtual = new Virtualizer<HTMLDivElement, HTMLTableRowElement>({
    count: 0,
    getScrollElement: () => scroller,
    estimateSize: () => rowHeight,
    overscan: 6,
    scrollToFn: elementScroll,
    observeElementOffset,
    observeElementRect,
    onChange: refresh,
  })
  function refresh() {
    items = virtual.getVirtualItems()
    height = virtual.getTotalSize()
  }
  onMount(() => virtual._didMount())
  $effect(() => {
    virtual.setOptions({ ...virtual.options, count: w.visible.length })
    virtual._willUpdate()
    refresh()
  })
  const shownSites = $derived(w.rows.length ? w.sites : w.prefs.sites.filter((s) => s.enabled))
  const columns = $derived([
    ['name', '节点名称'],
    ['type', '协议'],
    ['delay', '基准延迟'],
    ['country', '识别地区'],
    ...shownSites.map((s) => [s.id, s.name, 'site']),
    ...(w.mode === 'fast' ? [] : [['down', '下载速度']]),
    ...(w.mode === 'full' ? [['up', '上传速度']] : []),
  ])
  const allSelected = $derived(
    w.visible.length > 0 &&
      w.selected.size >= w.visible.length &&
      w.visible.every((r) => w.selected.has(r.id)),
  )
  function sortBy(id: string) {
    w.order(id)
    scroller.scrollTop = 0
  }
  async function copy(row: Row) {
    try {
      await window.runtime.ClipboardSetText(row.id)
      w.toast('已复制节点名称')
    } catch (e) {
      w.fail(e)
    }
  }
</script>

<div class="scroll" style:--row-height={rowHeight + 'px'} bind:this={scroller}>
  <table aria-label="节点测速结果" aria-rowcount={w.visible.length + 1}>
    <thead>
      <tr>
        <th class="check">
          <input
            type="checkbox"
            aria-label="全选当前列表"
            disabled={!w.visible.length}
            checked={allSelected}
            indeterminate={!allSelected && w.selected.size > 0}
            onchange={(e) => w.selectAll(e.currentTarget.checked)}
          />
        </th>
        {#each columns as [id, label, kind] (id)}
          <th
            class={{ name: id === 'name', site: kind === 'site', region: id === 'country' }}
            aria-sort={w.sort === id ? (w.desc ? 'descending' : 'ascending') : 'none'}
          >
            <button
              disabled={w.busy}
              title={kind === 'site' ? '可用 → 受限 → 失败 → 未测，点击切换组内延迟升降序' : undefined}
              onclick={() => sortBy(id)}
            >
              {label}{#if w.sort === id}{#if w.desc}<ArrowDown />{:else}<ArrowUp />{/if}{:else}<ChevronsUpDown
                />{/if}
            </button>
          </th>
        {/each}
        <th class="stage">状态</th>
      </tr>
    </thead>
    <tbody>
      {#if items[0]?.start}<tr aria-hidden="true">
          <td colspan={columns.length + 2} style:height={items[0].start + 'px'}></td>
        </tr>{/if}
      {#each items as item (w.visible[item.index]?.id ?? item.index)}
        {const row = $derived(w.visible[item.index])}
        {#if row}
          {const r = $derived(row.result)}
          {const pending = $derived(row.stage !== 'done' && row.stage !== 'stopped')}
          <tr
            class={{ record: true, alternate: item.index % 2 === 1, chosen: w.selected.has(row.id) }}
            aria-rowindex={item.index + 2}
            oncontextmenu={(e) => {
              e.preventDefault()
              w.show(row)
            }}
          >
            <td class="check">
              <input
                type="checkbox"
                aria-label={'选择 ' + row.id}
                checked={w.selected.has(row.id)}
                onclick={(e) => w.toggle(row, e.shiftKey)}
              />
            </td>
            <td class="name">
              <div class="inline">
                <button class="node" title={row.id} onclick={() => w.show(row)}>
                  <ChevronRight /><span>{row.id}</span>
                </button>
                <div class="actions">
                  <button title="复制节点名称" onclick={() => copy(row)}><Copy /></button>
                  {#if !w.historyView}<button
                      title="复测此节点"
                      disabled={w.busy}
                      onclick={() => w.run(true, [row.id])}
                    >
                      <RotateCw />
                    </button>{/if}
                </div>
              </div>
            </td>
            <td><span class="protocol">{row.info.type}</span></td>
            <td>
              {#if w.retest && pending}
                <span class="working">复测中</span>
              {:else if r && row.stage !== 'latency'}
                {#if baseline(r)}
                  <strong
                    class="latency"
                    style:--value={Math.min(100, (r.latencyMs / latencyScale) * 100) + '%'}
                    title={row.stage === 'sample'
                      ? '首次成功的延迟，仍在采样'
                      : '延迟条满格为 ' + latencyScale + ' ms，越短越快'}
                  >
                    {row.stage === 'sample' ? '≈ ' : ''}{r.latencyMs} <small>ms</small>
                  </strong>
                {:else}
                  <strong class="bad" title={r.latencyError}>{r.latencyStatusCode || '超时'}</strong>
                {/if}
              {:else}—{/if}
            </td>
            <td class="region" title={r?.exitIp}>
              <span class={{ split: r?.multiRegion }}>{regions(r) || '—'}</span>
            </td>
            {#each w.sites as site (site.id)}
              {const check = $derived(r?.siteResults.find((s) => s.id === site.id))}
              <td class="site">
                {#if check}
                  {const ok = $derived(check.status === 'available')}
                  {const warn = $derived(check.status === 'blocked')}
                  {const status = $derived(ok ? '可用' : warn ? '受限' : '失败')}
                  {const region = $derived(w.prefs.cell !== 'delay' && check.region)}
                  {const timed = $derived(w.prefs.cell !== 'region' && check.latency_ms > 0)}
                  <span class={{ badge: true, ok, warn }} title={check.detail || check.error || status}>
                    <b aria-hidden="true">{ok ? '✓' : warn ? '×' : '!'}</b>
                    <span class={{ sr: region || timed }}>{status}</span>
                    {#if region}<span class="code">{region}</span>{/if}
                    {#if timed}<span class="duration">{check.latency_ms}</span><small>ms</small>{/if}
                  </span>
                {:else}—{/if}
              </td>
            {/each}
            {#if w.mode !== 'fast'}<td title={r?.downloadError}>{speed(r?.downloadSpeed || 0)}</td>{/if}
            {#if w.mode === 'full'}<td title={r?.uploadError}>{speed(r?.uploadSpeed || 0)}</td>{/if}
            <td class={{ stage: true, working: pending && row.stage !== 'queued' }}>{stages[row.stage]}</td>
          </tr>
        {/if}
      {/each}
      {#if items.length}<tr aria-hidden="true">
          <td
            colspan={columns.length + 2}
            style:height={Math.max(0, height - items[items.length - 1].end) + 'px'}
          ></td>
        </tr>{/if}
    </tbody>
  </table>
  {#if !w.visible.length}
    <div class="empty">
      {#if w.rows.length}
        <ListFilter size={32} />
        <h2>没有匹配的节点</h2>
        <button onclick={() => w.clearFilters()}>清除筛选</button>
      {:else}
        <svg class="radar" width="200" height="108" viewBox="0 0 200 108" fill="none" aria-hidden="true">
          <g stroke="currentColor" opacity=".25">
            <circle cx="100" cy="54" r="50" stroke-dasharray="3 4" /><circle cx="100" cy="54" r="37" /><circle
              cx="100"
              cy="54"
              r="22"
            /><path d="M11 54H189M100 4V104" />
          </g>
          <path d="M100 54L100 4A50 50 0 0 1 145 32Z" fill="currentColor" opacity=".12" />
          <path
            d="M100 54L145 32M20 54H65L73 44L82 64L95 35L108 75L118 54H180"
            stroke="currentColor"
            stroke-width="2"
            stroke-linejoin="round"
          />
          <g fill="currentColor">
            <circle cx="65" cy="25" r="3" /><circle cx="131" cy="72" r="3" /><circle
              cx="145"
              cy="32"
              r="4"
            /><circle cx="20" cy="54" r="3" /><circle cx="180" cy="54" r="3" />
          </g>
        </svg>
        <h2>{w.loading ? '正在解析配置…' : w.prefs.configInput ? '配置已就绪' : '添加订阅，开始测速'}</h2>
        <p>
          {w.prefs.configInput
            ? '测速结果会按节点逐步显示在这里'
            : '粘贴订阅链接，或将 YAML 配置文件拖入窗口'}
        </p>
        {#if !w.busy && !w.prefs.configInput}<button onclick={() => (w.dialog = 'sources')}>
            <FolderOpen />选择配置源
          </button>{/if}
      {/if}
    </div>
  {/if}
</div>
