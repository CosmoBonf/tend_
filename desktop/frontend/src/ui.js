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

// openSub opens an item's submenu beside it. A sub that is a function is
// asked when it opens — the worktrees of a repository are read then — and
// a menu already gone by the time it answers is not opened.
async function openSub(it, row, depth) {
  const items = typeof it.sub === 'function' ? await it.sub() : it.sub
  if (!row.isConnected || !items) return
  while (openMenus.length > depth + 1) openMenus.pop().remove()
  const r = row.getBoundingClientRect()
  menu(items, r.right - 2, r.top, depth + 1)
}

// menu shows a context menu at a point. items are { label, action, sub,
// danger, disabled } or '-' for a rule; sub is a list of its own, opened
// beside. A menu acts on what it was opened on, as tend's does
// (cmd/tend/tui_menu.go): there is no selection to be wrong about.
let openMenus = []
export function closeMenus() { for (const m of openMenus) m.remove(); openMenus = [] }
export function menu(items, x, y, depth = 0) {
  if (depth === 0) closeMenus()
  const box = el('div', { class: 'ctx-menu', role: 'menu' })
  for (const it of items) {
    if (it === '-') { box.append(el('div', { class: 'ctx-rule' })); continue }
    if (!it) continue
    const row = el('div', {
      class: 'ctx-item' + (it.danger ? ' danger' : '') + (it.disabled ? ' disabled' : '') + (it.sub ? ' has-sub' : ''),
      onclick: (e) => {
        e.stopPropagation()
        if (it.disabled) return
        if (it.sub) { openSub(it, row, depth); return }
        closeMenus()
        it.action?.()
      },
      onmouseenter: () => {
        while (openMenus.length > depth + 1) openMenus.pop().remove()
        if (it.sub && !it.disabled) openSub(it, row, depth)
      },
    }, el('span', {}, it.label), it.sub ? el('span', { class: 'ctx-arrow' }, '›') : null)
    box.append(row)
  }
  document.body.append(box)
  openMenus.push(box)
  const r = box.getBoundingClientRect()
  box.style.left = Math.max(4, Math.min(x, innerWidth - r.width - 4)) + 'px'
  box.style.top = Math.max(4, Math.min(y, innerHeight - r.height - 4)) + 'px'
  return box
}
addEventListener('mousedown', (e) => { if (!e.target.closest?.('.ctx-menu')) closeMenus() }, true)
addEventListener('keydown', (e) => { if (e.key === 'Escape' && openMenus.length) { e.stopPropagation(); closeMenus() } }, true)
addEventListener('blur', closeMenus)

// form asks for some values in a box and resolves to them, or to null when
// cancelled. fields are { key, label, value, type, placeholder, options,
// hint }; type is text, password, number or select.
export function form(title, fields, { ok = t('OK'), text = '' } = {}) {
  return new Promise(resolve => {
    const root = document.getElementById('modal-root')
    const inputs = {}
    const done = (v) => { back.remove(); document.removeEventListener('keydown', key, true); resolve(v) }
    const submit = () => {
      const out = {}
      for (const f of fields) out[f.key] = f.type === 'number' ? Number(inputs[f.key].value || 0) : inputs[f.key].value
      done(out)
    }
    const key = (e) => {
      if (e.key === 'Escape') { e.stopPropagation(); done(null) }
      if (e.key === 'Enter' && e.target.tagName !== 'TEXTAREA') { e.preventDefault(); submit() }
    }
    const body = el('div', { class: 'form' })
    for (const f of fields) {
      let input
      if (f.type === 'select') {
        input = el('select', { class: 'field' }, ...(f.options || []).map(o => {
          const [v, l] = Array.isArray(o) ? o : [o, o]
          const opt = el('option', { value: v }, l)
          if (v === (f.value ?? '')) opt.selected = true
          return opt
        }))
      } else {
        input = el('input', { class: 'field', type: f.type || 'text', placeholder: f.placeholder || '', autocomplete: 'off', spellcheck: 'false' })
        input.value = f.value ?? ''
      }
      inputs[f.key] = input
      body.append(el('label', { class: 'form-row' }, el('span', { class: 'form-label' }, f.label), input, f.hint ? el('span', { class: 'form-hint' }, f.hint) : null))
    }
    const row = el('div', { class: 'row' },
      el('button', { class: 'plain', onclick: () => done(null) }, t('Cancel')),
      el('button', { class: 'primary', onclick: submit }, ok))
    const back = el('div', { class: 'modal-back' }, el('div', { class: 'modal' }, el('h3', {}, title), text ? el('p', {}, text) : null, body, row))
    root.append(back)
    document.addEventListener('keydown', key, true)
    const first = Object.values(inputs)[0]
    first?.focus()
    first?.select?.()
  })
}

// prompt asks for one line.
export async function prompt(title, value = '', label = '') {
  const r = await form(title, [{ key: 'v', label, value }])
  return r ? r.v.trim() : null
}

// confirm asks yes or no, the yes named for what it does.
export async function confirm(title, text, yes) {
  return (await ask(title, text, [t('Cancel'), yes])) === yes
}
