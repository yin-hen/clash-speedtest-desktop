// Regenerate the checked-in ICO only when the SVG changes.
import { readFileSync, writeFileSync } from 'node:fs'
import { chromium } from 'playwright-core'

const assets = new URL('../../desktop/assets/', import.meta.url)
const svg = readFileSync(new URL('mihomolens.svg', assets), 'base64')
const sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
const browser = await chromium.launch({ channel: process.env.BROWSER_CHANNEL || 'chrome', headless: true })
try {
  const page = await browser.newPage()
  const frames = await page.evaluate(
    async ({ svg, sizes }) => {
      const image = new Image()
      image.src = 'data:image/svg+xml;base64,' + svg
      await image.decode()
      return sizes.map((size) => {
        const canvas = document.createElement('canvas')
        canvas.width = canvas.height = size
        const ctx = canvas.getContext('2d')
        ctx.imageSmoothingQuality = 'high'
        ctx.drawImage(image, 0, 0, size, size)
        return canvas.toDataURL('image/png').split(',')[1]
      })
    },
    { svg, sizes },
  )
  const images = frames.map((data) => Buffer.from(data, 'base64'))
  const header = Buffer.alloc(6 + 16 * images.length)
  header.writeUInt16LE(1, 2) // ICO
  header.writeUInt16LE(images.length, 4)
  let offset = header.length
  images.forEach((image, i) => {
    const entry = 6 + 16 * i
    header[entry] = header[entry + 1] = sizes[i] % 256 // 0 denotes 256 px
    header.writeUInt16LE(1, entry + 4)
    header.writeUInt16LE(32, entry + 6)
    header.writeUInt32LE(image.length, entry + 8)
    header.writeUInt32LE(offset, entry + 12)
    offset += image.length
  })
  writeFileSync(new URL('mihomolens.ico', assets), Buffer.concat([header, ...images]))
} finally {
  await browser.close()
}
