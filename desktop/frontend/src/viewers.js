import * as pdfjs from 'pdfjs-dist'
import pdfWorker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import Papa from 'papaparse'
import { el, esc, humanSize, t } from './ui.js'

// Viewers for what is not code: each draws one file into the viewer's area
// and says what buttons it wants above it.

pdfjs.GlobalWorkerOptions.workerSrc = pdfWorker

const EXT = {
  image: ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'ico', 'avif', 'svg', 'tif', 'tiff'],
  pdf: ['pdf'],
  markdown: ['md', 'markdown', 'mdown', 'mkd', 'mdx'],
  table: ['csv', 'tsv'],
  media: ['mp3', 'wav', 'ogg', 'oga', 'm4a', 'flac', 'aac', 'mp4', 'webm', 'mov', 'm4v', 'ogv'],
  html: ['html', 'htm'],
}
const MIME = {
  png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp', bmp: 'image/bmp', ico: 'image/x-icon',
  avif: 'image/avif', svg: 'image/svg+xml', tif: 'image/tiff', tiff: 'image/tiff', pdf: 'application/pdf',
  mp3: 'audio/mpeg', wav: 'audio/wav', ogg: 'audio/ogg', oga: 'audio/ogg', m4a: 'audio/mp4', flac: 'audio/flac', aac: 'audio/aac',
  mp4: 'video/mp4', webm: 'video/webm', mov: 'video/quicktime', m4v: 'video/mp4', ogv: 'video/ogg',
}

export const ext = (path) => { const m = /\.([^./\\]+)$/.exec(path); return m ? m[1].toLowerCase() : '' }
export function kindOf(path) {
  const e = ext(path)
  for (const [kind, list] of Object.entries(EXT)) if (list.includes(e)) return kind
  return 'code'
}
// The kinds whose own view can be swapped for their source in the editor.
export const hasSource = (kind) => ['markdown', 'table', 'html', 'image'].includes(kind)
export const textKinds = new Set(['code', 'markdown', 'table', 'html'])
export const isBinary = (bytes) => { const n = Math.min(bytes.length, 8000); for (let i = 0; i < n; i++) if (bytes[i] === 0) return true; return false }
const isSvg = (path) => ext(path) === 'svg'

// --- image -------------------------------------------------------------------

export function imageView(host, tab, bytes, bar) {
  const url = URL.createObjectURL(new Blob([bytes], { type: MIME[ext(tab.path)] || 'application/octet-stream' }))
  const img = el('img', { src: url, draggable: 'false' })
  const wrap = el('div', { class: 'img-view' }, img)
  let scale = 0 // 0 is fit
  const info = el('span', { class: 'muted' })
  img.onload = () => { info.textContent = `${img.naturalWidth} × ${img.naturalHeight} · ${humanSize(bytes.length)}` }
  const apply = () => {
    wrap.classList.toggle('actual', scale > 0)
    img.style.width = scale > 0 ? (img.naturalWidth * scale) + 'px' : ''
  }
  bar.append(
    btn('fit', t('Fit'), () => { scale = 0; apply() }),
    btn('', '1:1', () => { scale = 1; apply() }, t('Actual size')),
    btn('zoomout', '', () => { scale = Math.max(0.1, (scale || 1) / 1.25); apply() }, t('Zoom out')),
    btn('zoomin', '', () => { scale = Math.min(16, (scale || 1) * 1.25); apply() }, t('Zoom in')),
    info)
  host.append(wrap)
  return { dispose: () => URL.revokeObjectURL(url) }
}

// --- pdf -----------------------------------------------------------------------

export async function pdfView(host, tab, bytes, bar) {
  const wrap = el('div', { class: 'pdf-view' })
  host.append(wrap)
  const doc = await pdfjs.getDocument({ data: bytes.slice() }).promise
  let scale = Number(localStorage.getItem('tend.pdfScale')) || 1.3
  const info = el('span', { class: 'muted' }, `${doc.numPages} ${doc.numPages === 1 ? t('page') : t('pages')}`)
  const pages = []
  const observer = new IntersectionObserver(entries => {
    for (const e of entries) if (e.isIntersecting) draw(e.target._page)
  }, { root: host, rootMargin: '800px 0px' })
  const draw = async (p) => {
    if (p.drawn === scale) return
    p.drawn = scale
    const page = await doc.getPage(p.n)
    const vp = page.getViewport({ scale })
    const ratio = window.devicePixelRatio || 1
    p.canvas.width = Math.floor(vp.width * ratio)
    p.canvas.height = Math.floor(vp.height * ratio)
    p.canvas.style.width = Math.floor(vp.width) + 'px'
    p.canvas.style.height = Math.floor(vp.height) + 'px'
    await page.render({ canvas: p.canvas, canvasContext: p.canvas.getContext('2d'), viewport: vp, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : null }).promise
  }
  const first = await doc.getPage(1)
  const layout = () => {
    const vp = first.getViewport({ scale })
    for (const p of pages) { p.drawn = 0; p.canvas.style.width = Math.floor(vp.width) + 'px'; p.canvas.style.height = Math.floor(vp.height) + 'px' }
    localStorage.setItem('tend.pdfScale', scale)
    for (const p of pages) { const r = p.canvas.getBoundingClientRect(); const h = host.getBoundingClientRect(); if (r.bottom > h.top - 800 && r.top < h.bottom + 800) draw(p) }
  }
  for (let n = 1; n <= doc.numPages; n++) {
    const canvas = el('canvas')
    const p = { n, canvas, drawn: 0 }
    canvas._page = p
    pages.push(p)
    wrap.append(canvas)
    observer.observe(canvas)
  }
  bar.append(
    btn('zoomout', '', () => { scale = Math.max(0.4, scale / 1.15); layout() }, t('Zoom out')),
    btn('zoomin', '', () => { scale = Math.min(5, scale * 1.15); layout() }, t('Zoom in')),
    btn('fit', t('Fit'), () => { scale = Math.max(0.4, (host.clientWidth - 60) / first.getViewport({ scale: 1 }).width); layout() }),
    info)
  layout()
  // Destroying can fail on a document still drawing; the tab goes either way.
  return { dispose: () => { observer.disconnect(); try { doc.destroy()?.catch?.(() => {}) } catch { } } }
}

// --- markdown, as Typora shows it -----------------------------------------

let crepeModule = null
export async function markdownView(host, tab, text, onChange) {
  crepeModule ??= Promise.all([
    import('@milkdown/crepe'),
    import('@milkdown/crepe/theme/common/style.css'),
    import('@milkdown/crepe/theme/frame-dark.css'),
  ])
  const [{ Crepe }] = await crepeModule
  const root = el('div', { class: 'md-view' })
  host.append(root)
  const crepe = new Crepe({ root, defaultValue: text })
  await crepe.create()
  let first = true
  crepe.on(listener => listener.markdownUpdated((_ctx, md) => {
    // The first update is the document read back, not an edit.
    if (first) { first = false; if (md.trim() === text.trim()) return }
    onChange(md)
  }))
  return { dispose: () => crepe.destroy(), value: () => crepe.getMarkdown() }
}

// --- csv and tsv, as a table ---------------------------------------------

const MAX_ROWS = 20000
export function tableView(host, tab, text, bar) {
  const parsed = Papa.parse(text, { skipEmptyLines: true, delimiter: ext(tab.path) === 'tsv' ? '\t' : '' })
  const rows = parsed.data
  const head = rows[0] || []
  let body = rows.slice(1)
  const cols = Math.max(0, ...rows.slice(0, 200).map(r => r.length))
  let sortCol = -1, asc = true
  const wrap = el('div', { class: 'table-view' })
  const draw = () => {
    const shown = body.slice(0, MAX_ROWS)
    const num = (v) => v !== '' && !isNaN(Number(v))
    let html = '<table><thead><tr><th class="n">#</th>'
    for (let c = 0; c < cols; c++) html += `<th data-c="${c}">${esc(head[c] ?? '')}${sortCol === c ? (asc ? ' ▲' : ' ▼') : ''}</th>`
    html += '</tr></thead><tbody>'
    shown.forEach((r, i) => {
      html += `<tr><td class="n">${i + 1}</td>`
      for (let c = 0; c < cols; c++) { const v = r[c] ?? ''; html += `<td class="${num(v) ? 'num' : ''}" title="${esc(v)}">${esc(v)}</td>` }
      html += '</tr>'
    })
    html += '</tbody></table>'
    wrap.innerHTML = html
  }
  wrap.addEventListener('click', (e) => {
    const th = e.target.closest('th[data-c]')
    if (!th) return
    const c = Number(th.dataset.c)
    asc = sortCol === c ? !asc : true
    sortCol = c
    const cmp = (a, b) => {
      const x = a[c] ?? '', y = b[c] ?? ''
      const nx = Number(x), ny = Number(y)
      const r = (x !== '' && y !== '' && !isNaN(nx) && !isNaN(ny)) ? nx - ny : String(x).localeCompare(String(y), undefined, { numeric: true })
      return asc ? r : -r
    }
    body = [...body].sort(cmp)
    draw()
  })
  draw()
  bar.append(el('span', { class: 'muted' }, `${body.length.toLocaleString()} ${t('rows')} · ${cols} ${t('columns')}${body.length > MAX_ROWS ? ` · ${MAX_ROWS.toLocaleString()} shown` : ''}`))
  host.append(wrap)
  return { dispose() {} }
}

// --- audio and video ---------------------------------------------------------

export function mediaView(host, tab, bytes) {
  const type = MIME[ext(tab.path)] || ''
  const url = URL.createObjectURL(new Blob([bytes], { type }))
  const media = type.startsWith('audio') ? el('audio', { src: url, controls: true }) : el('video', { src: url, controls: true })
  host.append(el('div', { class: 'media-view' }, media))
  return { dispose: () => { media.pause?.(); URL.revokeObjectURL(url) } }
}

// --- a web page, drawn --------------------------------------------------------

export function htmlView(host, tab, text) {
  // Sandboxed: a page being written runs its scripts, but cannot reach the
  // window or anything the window can.
  // A page with no background of its own is white, as a browser draws it,
  // not the window's dark grey showing through.
  const frame = el('iframe', { class: 'html-view', sandbox: 'allow-scripts', srcdoc: '<style>html{background:#fff;color:#000;color-scheme:light}</style>' + text })
  host.append(frame)
  return { dispose() {} }
}

// --- what cannot be shown ----------------------------------------------------

export function hexView(host, tab, bytes) {
  const n = Math.min(bytes.length, 4096)
  let out = ''
  for (let off = 0; off < n; off += 16) {
    const row = bytes.subarray(off, Math.min(off + 16, n))
    const hex = [...row].map(b => b.toString(16).padStart(2, '0')).join(' ').padEnd(48)
    const asc = [...row].map(b => (b >= 32 && b < 127) ? String.fromCharCode(b) : '·').join('')
    out += off.toString(16).padStart(8, '0') + '  ' + hex + '  ' + asc + '\n'
  }
  host.append(el('div', { class: 'hex-view' },
    el('div', { class: 'info' }, el('b', {}, t('Binary file')), ` · ${humanSize(bytes.length)} · ${t('first bytes')}:`),
    out))
  return { dispose() {} }
}

export { isSvg }

import { icons } from './icons.js'
export function btn(icon, label, onclick, title) {
  const b = el('button', { class: 'btn small' + (label ? '' : ' icon-only'), title: title || label, onclick })
  if (icon && icons[icon]) b.insertAdjacentHTML('beforeend', icons[icon])
  if (label) b.append(label)
  return b
}
