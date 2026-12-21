import { t } from './i18n.js'

export const $ = (sel, root = document) => root.querySelector(sel)
export function el(tag, attrs = {}, ...children) {
  const e = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) {
    if (k === 'class') e.className = v
    else if (k === 'html') e.innerHTML = v
    else if (k.startsWith('on')) e.addEventListener(k.slice(2), v)
    else if (v !== undefined && v !== null && v !== false) e.setAttribute(k, v === true ? '' : v)
  }
  for (const c of children.flat()) if (c != null) e.append(c.nodeType ? c : document.createTextNode(String(c)))
  return e
}
export const esc = (s) => String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))

export function toast(text, kind = '') {
  const node = el('div', { class: 'toast ' + kind }, text)
  document.getElementById('toast-root').append(node)
  setTimeout(() => node.remove(), kind === 'error' ? 7000 : 3500)
}

// ask shows a question with buttons and resolves to the one pressed, or to
// null on Escape.
export function ask(title, text, buttons) {
  return new Promise(resolve => {
    const root = document.getElementById('modal-root')
    const done = (v) => { back.remove(); document.removeEventListener('keydown', key, true); resolve(v) }
    const key = (e) => { if (e.key === 'Escape') { e.stopPropagation(); done(null) } }
    const row = el('div', { class: 'row' })
    buttons.forEach((b, i) => row.append(el('button', { class: i === buttons.length - 1 ? 'primary' : 'plain', onclick: () => done(b) }, b)))
    const back = el('div', { class: 'modal-back' }, el('div', { class: 'modal' }, el('h3', {}, title), el('p', {}, text), row))
    root.append(back)
    document.addEventListener('keydown', key, true)
    row.lastChild.focus()
  })
}

// splitter makes a bar drag the size of the element before or after it,
// remembered across launches.
export function splitter(bar, target, { axis, key, min = 120, invert = false, onMove }) {
  const saved = Number(localStorage.getItem(key))
  if (saved > 0) target.style.flex = `0 0 ${saved}px`, axis === 'y' && (target.style.height = saved + 'px')
  bar.addEventListener('pointerdown', (e) => {
    e.preventDefault()
    bar.setPointerCapture(e.pointerId)
    bar.classList.add('drag')
    const start = axis === 'x' ? e.clientX : e.clientY
    const rect = target.getBoundingClientRect()
    const size0 = axis === 'x' ? rect.width : rect.height
    const move = (ev) => {
      const d = (axis === 'x' ? ev.clientX : ev.clientY) - start
      const max = (axis === 'x' ? window.innerWidth : window.innerHeight) - 160
      const size = Math.max(min, Math.min(max, size0 + (invert ? -d : d)))
      target.style.flex = `0 0 ${size}px`
      if (axis === 'y') target.style.height = size + 'px'
      onMove?.()
    }
    const up = () => {
      bar.classList.remove('drag')
      bar.removeEventListener('pointermove', move)
      bar.removeEventListener('pointerup', up)
      const r = target.getBoundingClientRect()
      localStorage.setItem(key, Math.round(axis === 'x' ? r.width : r.height))
      onMove?.()
    }
    bar.addEventListener('pointermove', move)
    bar.addEventListener('pointerup', up)
  })
}

export function humanSize(n) {
  if (n == null) return ''
  if (n < 1024) return n + ' B'
  if (n < 1 << 20) return (n / 1024).toFixed(1) + ' KB'
  return (n / (1 << 20)).toFixed(1) + ' MB'
}

export const isMac = () => document.body.classList.contains('mac')
export { t }
