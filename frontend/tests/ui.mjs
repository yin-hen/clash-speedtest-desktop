import { chromium } from 'playwright-core'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { join, extname, basename } from 'node:path'
import assert from 'node:assert/strict'
import { AxeBuilder } from '@axe-core/playwright'
const server = createServer((req, res) => {
  const file = basename(req.url)
  const types = { '.js': 'text/javascript', '.css': 'text/css' }
  if (req.url === '/' || req.url === '/?layout') {
    res.setHeader('Content-type', 'text/html; charset=utf-8')
    return res.end(
      readFileSync('dist/index.html', 'utf8').replace('<head>', '<head><script src="/fixture.js"></script>'),
    )
  }
  if (file === 'favicon.ico') {
    res.writeHead(204)
    return res.end()
  }
  if (!types[extname(file)]) {
    res.writeHead(404)
    return res.end()
  }
  res.setHeader('Content-Type', types[extname(file)])
  res.end(readFileSync(file === 'fixture.js' ? 'tests/fixture.js' : join('dist/assets', file)))
})
await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve))
let browser
try {
  browser = await chromium.launch({ channel: process.env.BROWSER_CHANNEL || 'chrome', headless: true })
  const ctx = await browser.newContext({ viewport: { width: 1320, height: 840 }, colorScheme: 'light' })
  const page = await ctx.newPage()
  page.setDefaultTimeout(5000)
  const errors = []
  page.on('pageerror', (e) => {
    console.error(e.message)
    errors.push(e.message)
  })
  page.on('console', (msg) => {
    if (['warning', 'error'].includes(msg.type())) {
      console.log(msg.text().slice(0, 300))
      errors.push(msg.text())
    }
  })
  await page.goto('http://127.0.0.1:' + server.address().port)
  const snap = async (file) => {
    if (process.env.SNAP) await page.screenshot({ path: join(process.env.SNAP, file + '.png') })
  }
  const btn = (name) => page.getByRole('button', { name, exact: true })
  const search = page.getByRole('searchbox')
  await snap('ready')
  await btn('开始测速').click()
  await snap('waiting')
  await page.getByText('排队中', { exact: true }).first().waitFor()
  await page.keyboard.press('Control+f')
  assert.ok(await search.evaluate((el) => el === document.activeElement))
  await search.fill('Tokyo')
  await page.locator('.summary').getByText('已完成', { exact: true }).waitFor()
  assert.equal(await page.locator('table').getAttribute('aria-rowcount'), '251')
  await search.fill('')
  const rowCount = await page.locator('tr.record').count()
  assert.ok(rowCount > 0 && rowCount < 45)
  console.log('rendered rows', rowCount)
  await snap('results')
  const axe = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  console.log(
    'axe',
    JSON.stringify(axe.violations.map((v) => [v.id, v.nodes[0]?.target, v.nodes[0]?.failureSummary])),
  )
  const latencies = []
  for (let k = 0; k < 10; k++) {
    const t = performance.now()
    await search.fill('1000')
    await page.locator('tr.record').filter({ hasText: '1000' }).first().waitFor()
    latencies.push(Math.round(performance.now() - t))
    await search.fill('')
  }
  assert.deepEqual(
    axe.violations.map((v) => v.id),
    [],
  )
  console.log('search to visible match (ms)', latencies.join(','))
  await page.locator('.scroll').hover()
  await page.mouse.wheel(0, 65000)
  await page.getByText('HK Hong Kong 1000', { exact: true }).waitFor()
  await page.locator('tr.record').last().getByRole('checkbox').click()
  await btn('复测 1').click()
  await page.getByText('复测中', { exact: true }).first().waitFor()
  await page.getByText('34 ms', { exact: true }).first().waitFor()
  await btn('HK Hong Kong 1000').click()
  await page.getByRole('dialog').waitFor()
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 780, height: 540 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await snap('small')
  assert.ok(await page.locator('.source .alias').evaluate((el) => el.scrollWidth > el.clientWidth))
  assert.ok(await page.locator('header').evaluate((el) => el.scrollWidth <= el.clientWidth))
  assert.ok(await page.locator('body').evaluate((e) => e.scrollWidth <= innerWidth))
  await btn('开始测速').click()
  await btn('停止测速').click()
  await page.getByText('已停止', { exact: true }).first().waitFor()
  await page.getByTitle('历史记录').click()
  await page.locator('dialog .entry').first().click()
  await page.getByText('历史记录', { exact: true }).last().waitFor()
  await page.setViewportSize({ width: 1305, height: 803 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.goto('http://127.0.0.1:' + server.address().port + '/?layout')
  await btn('开始测速').click()
  await page.locator('.summary').getByText('已完成', { exact: true }).waitFor()
  await page.locator('tr.record').first().waitFor()
  const density = await page.locator('.scroll').evaluate((view) => {
    const bounds = view.getBoundingClientRect()
    const top = view.querySelector('thead th').getBoundingClientRect()
    const rows = Array.from(view.querySelectorAll('tr.record'), (r) => r.getBoundingClientRect())
    return {
      headerY: top.y,
      firstRow: rows[0].top,
      rowHeight: rows[0].height,
      fullRows: rows.filter(
        (r) => r.top >= top.bottom && r.bottom <= bounds.top + view.clientTop + view.clientHeight,
      ).length,
    }
  })
  console.log('55 nodes / 7 sites', density)

  assert.ok(density.headerY <= 104, 'Space above table exceeded 104px')
  assert.equal(density.rowHeight, 36)
  assert.ok(density.fullRows >= 17, 'Expected at least 17 complete rows')
  assert.ok(await page.locator('.scroll').evaluate((el) => el.scrollWidth <= el.clientWidth))
  const sourceWidth = await page.locator('.source').evaluate((el) => el.clientWidth)
  console.log('Source width', sourceWidth)
  assert.ok(sourceWidth >= 490, 'Expected the extra space from the compact logo to reach the source field')
  const checkTheme = async (theme, background) => {
    assert.equal(await page.evaluate(() => window.captionTheme), theme)
    assert.equal(
      await page.locator('header').evaluate((el) => getComputedStyle(el).backgroundColor),
      background,
    )
  }
  const light = 'rgb(243, 243, 243)'
  const dark = 'rgb(11, 33, 48)'
  await checkTheme('auto', light)
  await page.mouse.move(0, 0)
  await snap('layout')
  await page.emulateMedia({ colorScheme: 'dark' })
  await checkTheme('auto', dark)
  await snap('layout-dark')
  await page.getByTitle('主题 · 跟随系统').click()
  await checkTheme('light', light)
  await page.emulateMedia({ colorScheme: 'light' })
  await page.getByTitle('主题 · 浅色').click()
  await checkTheme('dark', dark)
  await page.getByTitle('主题 · 深色').click()
  await checkTheme('auto', light)
  console.log('Toolbar and title bar theme selection OK')
  const view = page.locator('.scroll')
  await view.evaluate((el) => (el.scrollTop = el.scrollHeight))
  await btn('US Seattle 0055').waitFor()
  await btn('Gemini').click()
  assert.equal(await view.evaluate((el) => el.scrollTop), 0)
  await search.fill('Tokyo')
  const rows = page.locator('tr.record')
  const ids = () =>
    rows.locator('.node span').evaluateAll((nodes) => nodes.map((n) => Number(n.textContent.slice(-4))))
  // Fourteen results fit in one viewport: 9 available, 3 blocked, 1 failed, 1 not tested.
  const available = [1, 37, 5, 41, 9, 45, 29, 49, 17]
  const blocked = [53, 13, 33]
  const asc = [...available, ...blocked, 21, 25]
  assert.equal(await page.locator('th[aria-sort="ascending"]').innerText(), 'Gemini')
  assert.deepEqual(await ids(), asc)
  await search.blur()
  await page.mouse.move(0, 0)
  await snap('gemini')
  await btn('Gemini').click()
  assert.equal(await page.locator('th[aria-sort="descending"]').innerText(), 'Gemini')
  assert.deepEqual(await ids(), [...available.toReversed(), ...blocked.toReversed(), 21, 25])
  const cellMode = page.getByLabel('站点显示方式')
  const gemini = rows.first().locator('td.site').nth(2)
  await cellMode.selectOption('region')
  assert.equal(await gemini.locator('.duration').count(), 0)
  assert.equal(await gemini.locator('.code').innerText(), 'JP')
  await cellMode.selectOption('delay')
  assert.equal(await gemini.locator('.code').count(), 0)
  assert.equal(await gemini.locator('.duration').innerText(), '416')
  await cellMode.selectOption('all')
  await btn('GitHub').click()
  assert.equal((await ids()).at(-1), 5)
  await btn('基准延迟').click()
  assert.deepEqual(await ids(), [1, 53, 37, 21, 5, 41, 25, 9, 45, 29, 13, 49, 33, 17])
  await search.fill('')
  console.log('Gemini availability, both directions, display options and other columns OK')
  await btn('管理检测站点，已启用 7 个').click()
  await page.getByRole('dialog').getByLabel('YouTube').uncheck()
  await page.keyboard.press('Escape')
  await btn('管理检测站点，已启用 6 个').waitFor()
  await btn('完整').click()
  await page.getByRole('checkbox', { name: '全选当前列表' }).check()
  await search.fill('Tokyo')
  for (const width of [1440, 1305, 1211, 1101, 1024, 921, 900, 780]) {
    await page.setViewportSize({ width, height: width < 920 ? 540 : 803 })
    const overflow = await page
      .locator('header,.toolbar,.tools,footer')
      .evaluateAll((bars) =>
        bars
          .filter((b) => b.scrollWidth > b.clientWidth + 1)
          .map((b) => [b.className || b.tagName, b.scrollWidth, b.clientWidth]),
      )
    assert.deepEqual(overflow, [], 'Controls overflow at ' + width + 'px: ' + JSON.stringify(overflow))
    if (width === 780) await snap('narrow-active')
  }
  assert.deepEqual(errors, [])
  console.log('UI OK')
} finally {
  await browser?.close()
  server.close()
}
