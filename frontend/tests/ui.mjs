import { chromium } from 'playwright-core'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { join, extname, basename } from 'node:path'
import assert from 'node:assert/strict'
import { AxeBuilder } from '@axe-core/playwright'
const server = createServer((req, res) => {
  const file = basename(req.url)
  const types = { '.js': 'text/javascript', '.css': 'text/css' }
  if (req.url === '/') {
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
  assert.ok(await page.locator('body').evaluate((e) => e.scrollWidth <= innerWidth))
  await btn('开始测速').click()
  await btn('停止测速').click()
  await page.getByText('已停止', { exact: true }).first().waitFor()
  await page.getByTitle('历史记录').click()
  await page.locator('dialog .entry').first().click()
  await page.getByText('历史记录', { exact: true }).last().waitFor()
  assert.deepEqual(errors, [])
  console.log('UI OK')
} finally {
  await browser?.close()
  server.close()
}
