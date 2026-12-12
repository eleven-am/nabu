import { mkdir, writeFile } from 'node:fs/promises'
import { Resvg } from '@resvg/resvg-js'

const outDir = new URL('../public/icons/', import.meta.url)
const paper = '#0f0f0e'
const ink = '#ecebe6'
const accent = '#f07a4f'

function mark({ rounded, inset }) {
  const radius = rounded ? 14 : 0
  const scale = (64 - inset * 2) / 64
  return [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">',
    '<title>nabu</title>',
    `<rect width="64" height="64" rx="${radius}" fill="${paper}"/>`,
    `<g transform="translate(${inset} ${inset}) scale(${scale})">`,
    `<path d="M19 45V24M19 31.5c0-4.6 3.6-7.5 8.3-7.5 4.9 0 8.2 2.9 8.2 8.2V45" fill="none" stroke="${ink}" stroke-width="5.2" stroke-linecap="round" stroke-linejoin="round"/>`,
    `<circle cx="45" cy="42.6" r="3.4" fill="${accent}"/>`,
    '</g>',
    '</svg>',
  ].join('')
}

function png(svg, size) {
  return new Resvg(svg, { fitTo: { mode: 'width', value: size } }).render().asPng()
}

function ico(images) {
  const header = Buffer.alloc(6)
  header.writeUInt16LE(0, 0)
  header.writeUInt16LE(1, 2)
  header.writeUInt16LE(images.length, 4)
  const entries = []
  let offset = 6 + images.length * 16
  for (const { size, data } of images) {
    const entry = Buffer.alloc(16)
    entry.writeUInt8(size >= 256 ? 0 : size, 0)
    entry.writeUInt8(size >= 256 ? 0 : size, 1)
    entry.writeUInt8(0, 2)
    entry.writeUInt8(0, 3)
    entry.writeUInt16LE(1, 4)
    entry.writeUInt16LE(32, 6)
    entry.writeUInt32LE(data.length, 8)
    entry.writeUInt32LE(offset, 12)
    offset += data.length
    entries.push(entry)
  }
  return Buffer.concat([header, ...entries, ...images.map((image) => image.data)])
}

const tab = mark({ rounded: true, inset: 0 })
const full = mark({ rounded: false, inset: 0 })
const maskable = mark({ rounded: false, inset: 8 })

const files = {
  'favicon.svg': tab,
  'favicon-16.png': png(tab, 16),
  'favicon-32.png': png(tab, 32),
  'favicon.ico': ico([16, 32, 48].map((size) => ({ size, data: png(tab, size) }))),
  'apple-touch-icon.png': png(full, 180),
  'icon-192.png': png(full, 192),
  'icon-512.png': png(full, 512),
  'icon-maskable-512.png': png(maskable, 512),
}

await mkdir(outDir, { recursive: true })
await Promise.all(Object.entries(files).map(([name, data]) => writeFile(new URL(name, outDir), data)))
console.log(`wrote ${Object.keys(files).length} icons`)
