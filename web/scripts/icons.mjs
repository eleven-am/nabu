import { mkdir, writeFile } from 'node:fs/promises'
import { Resvg } from '@resvg/resvg-js'

const outDir = new URL('../public/icons/', import.meta.url)
const paper = '#0f0f0e'
const ink = '#ecebe6'
const accent = '#f07a4f'

const geistMediumN = [
  'M17.813 49.5V15.272H24.054L24.312 24.408L23.475 23.958',
  'Q24.054 20.612 25.663 18.553Q27.271 16.494 29.587 15.529Q31.903 14.5 34.606 14.5',
  'Q38.466 14.5 40.975 16.237Q43.549 17.91 44.835 20.869Q46.187 23.765 46.187 27.496',
  'V49.5H39.367V29.555Q39.367 26.531 38.723 24.472Q38.08 22.414 36.6 21.32',
  'Q35.12 20.226 32.74 20.226Q29.137 20.226 26.885 22.607Q24.633 24.987 24.633 29.555',
  'V49.5Z',
].join('')

function mark({ rounded, inset }) {
  const radius = rounded ? 14 : 0
  const scale = (64 - inset * 2) / 64
  return [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">',
    '<title>nabu</title>',
    `<rect width="64" height="64" rx="${radius}" fill="${paper}"/>`,
    `<g transform="translate(${inset} ${inset}) scale(${scale})">`,
    '<defs><clipPath id="accent"><rect x="36" y="39" width="12" height="12"/></clipPath></defs>',
    `<path d="${geistMediumN}" fill="${ink}"/>`,
    `<path d="${geistMediumN}" fill="${accent}" clip-path="url(#accent)"/>`,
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
