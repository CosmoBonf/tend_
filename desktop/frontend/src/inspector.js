import { App, on, request } from './bridge.js'
import { el, esc, humanSize, t, toast } from './ui.js'
import { icons } from './icons.js'
import { btn } from './viewers.js'

// The inspector, as a browser's "Inspect" is: the console of a page or of
// an app built on Chromium, its network requests, its elements — through
// the Chrome DevTools Protocol, spoken by the window (cdp.go). And a Logs
// tab for any other program: its command is run where tend runs, and its
// output read as a console reads it.

const now = () => new Date().toTimeString().slice(0, 8)
const LEVEL_ICON = { error: '✖', warning: '▲', info: 'ℹ', log: '›', debug: '·', result: '←', input: '›' }

export class Inspector {
  constructor(root, { onCounts, openSource }) {
    this.root = root
    this.onCounts = onCounts
    this.openSource = openSource
    this.tab = localStorage.getItem('tend.inspTab') || 'console'
    this.port = Number(localStorage.getItem('tend.cdpPort')) || 9222
    this.entries = []
    this.requests = new Map()
    this.levels = { error: true, warning: true, info: true, log: true, debug: false }
    this.filter = ''
    this.netType = 'all'
    this.preserve = false
    this.proc = { lines: [], running: false, id: '' }
    this.build()
    on('cdp', (raw) => this.event(JSON.parse(raw)))
    on('cdp-closed', () => { this.attached = null; this.drawTarget(); this.sys(t('disconnected')) })
    on('bridge', (raw) => {
      const ev = JSON.parse(raw)
      if (ev.type === 'proc' && ev.id === this.proc.id) this.procLine(ev.line, ev.stream)
      if (ev.type === 'proc-exit' && ev.id === this.proc.id) { this.proc.running = false; this.procLine(`${t('exited with')} ${ev.code}`, 'sys'); this.drawProcBar() }
    })
  }

  build() {
    this.tabsEl = el('div', { class: 'insp-tabs' })
    this.targetEl = el('div', { class: 'insp-target' })
    this.barEl = el('div', { class: 'insp-bar' })
    this.bodyEl = el('div', { class: 'insp-body' })
    this.root.replaceChildren(el('div', { class: 'insp-head' }, this.tabsEl, this.targetEl), this.barEl, this.bodyEl)
    this.drawTabs()
    this.drawTarget()
    this.drawBody()
  }

  drawTabs() {
    const errors = this.entries.filter(e => e.level === 'error').length
    const warns = this.entries.filter(e => e.level === 'warning').length
    const tabs = [['console', t('Console')], ['network', t('Network')], ['elements', t('Elements')], ['logs', t('Logs')]]
    this.tabsEl.replaceChildren(...tabs.map(([id, label]) => {
      const b = el('button', { class: this.tab === id ? 'on' : '', onclick: () => { this.tab = id; localStorage.setItem('tend.inspTab', id); this.drawTabs(); this.drawBody() } }, label)
      if (id === 'console' && errors) b.append(el('span', { class: 'count' }, errors))
      if (id === 'console' && warns) b.append(el('span', { class: 'count warn' }, warns))
      return b
    }))
    this.onCounts?.(errors, warns)
  }

  // --- choosing what to inspect ---------------------------------------------

  async drawTarget() {
    const port = el('input', { class: 'field', type: 'number', value: this.port, style: 'width:76px', title: t('Port') })
    port.addEventListener('change', () => { this.port = Number(port.value) || 9222; localStorage.setItem('tend.cdpPort', this.port); this.refreshTargets() })
    this.select = el('select', { class: 'field' })
    this.select.addEventListener('change', () => this.attach(this.select.value))
    const items = [el('span', { class: 'muted' }, t('Port')), port, this.select,
      btn('refresh', '', () => this.refreshTargets(), t('Refresh')),
      btn('globe', t('Open browser'), async () => {
        try { await App.LaunchBrowser(this.port, ''); setTimeout(() => this.refreshTargets(), 1500) } catch (err) { toast(String(err), 'error') }
      })]
    if (this.attached) items.push(btn('plug', t('Disconnect'), () => { App.CdpDetach(); this.attached = null; this.drawTarget() }))
    this.targetEl.replaceChildren(...items)
    this.refreshTargets()
  }

  async refreshTargets() {
    if (!this.select) return
    let list = []
    try { list = await App.CdpTargets(this.port) } catch { list = [] }
    this.targets = list
    const opts = [el('option', { value: '' }, list.length ? t('Choose what to inspect') : t('nothing to inspect'))]
    for (const x of list) {
      const label = `${x.type === 'page' ? '◻' : '⚙'} ${x.title || x.url}`.slice(0, 90)
      opts.push(el('option', { value: x.id, selected: this.attached?.id === x.id }, label))
    }
    this.select.replaceChildren(...opts)
  }

  async attach(id) {
    const target = this.targets?.find(x => x.id === id)
    if (!target) return
    try {
      await App.CdpAttach(target.webSocketDebuggerUrl)
    } catch (err) { toast(String(err), 'error'); return }
    this.attached = target
    if (!this.preserve) { this.entries = []; this.requests.clear() }
    this.dom = null
    this.sys(`${t('Connect')}: ${target.title || target.url}`)
    const send = (m, p) => App.CdpSend(m, p || {}).catch(() => null)
    await Promise.all([send('Runtime.enable'), send('Log.enable'), send('Network.enable', { maxPostDataSize: 65536 }), send('Page.enable'), send('DOM.enable'), send('CSS.enable'), send('Overlay.enable')])
    this.drawTarget()
    this.drawTabs()
    this.drawBody()
  }

  cdp(method, params) { return App.CdpSend(method, params || {}) }

  // --- events -----------------------------------------------------------------

  event(m) {
    const p = m.params || {}
    switch (m.method) {
      case 'Runtime.consoleAPICalled': {
        const level = { error: 'error', assert: 'error', warning: 'warning', warn: 'warning', info: 'info', debug: 'debug', trace: 'debug' }[p.type] || 'log'
        const frame = p.stackTrace?.callFrames?.[0]
        this.add({ level, args: p.args, src: frame ? { url: frame.url, line: frame.lineNumber + 1 } : null, stack: level === 'error' ? p.stackTrace : null })
        break
      }
      case 'Runtime.exceptionThrown': {
        const d = p.exceptionDetails || {}
        const text = d.exception?.description || d.text || 'Uncaught'
        this.add({ level: 'error', text, src: d.url ? { url: d.url, line: (d.lineNumber || 0) + 1 } : null })
        break
      }
      case 'Log.entryAdded': {
        const e = p.entry || {}
        const level = { error: 'error', warning: 'warning', info: 'info', verbose: 'debug' }[e.level] || 'log'
        this.add({ level, text: e.text + (e.url && e.source === 'network' ? '' : ''), src: e.url ? { url: e.url, line: (e.lineNumber || 0) + 1 } : null })
        break
      }
      case 'Runtime.executionContextsCleared':
      case 'Page.frameNavigated':
        if (m.method === 'Page.frameNavigated' && p.frame?.parentId) break
        if (!this.preserve) { this.entries = []; this.requests.clear(); this.drawTabs() }
        this.dom = null
        if (this.tab !== 'logs') this.drawBody()
        break
      case 'Network.requestWillBeSent': {
        const r = this.requests.get(p.requestId) || { id: p.requestId }
        Object.assign(r, { url: p.request.url, method: p.request.method, reqHeaders: p.request.headers, post: p.request.postData, type: p.type, start: p.timestamp, status: null })
        this.requests.set(p.requestId, r)
        this.netChanged()
        break
      }
      case 'Network.responseReceived': {
        const r = this.requests.get(p.requestId)
        if (r) Object.assign(r, { status: p.response.status, statusText: p.response.statusText, mime: p.response.mimeType, resHeaders: p.response.headers, type: p.type || r.type, remote: p.response.remoteIPAddress })
        this.netChanged()
        break
      }
      case 'Network.loadingFinished': {
        const r = this.requests.get(p.requestId)
        if (r) Object.assign(r, { size: p.encodedDataLength, end: p.timestamp, done: true })
        this.netChanged()
        break
      }
      case 'Network.loadingFailed': {
        const r = this.requests.get(p.requestId)
        if (r) Object.assign(r, { failed: p.errorText || 'failed', end: p.timestamp, done: true, canceled: p.canceled })
        this.netChanged()
        break
      }
      case 'DOM.documentUpdated': this.dom = null; if (this.tab === 'elements') this.drawBody(); break
      case 'DOM.setChildNodes': {
        const parent = this.nodes?.get(p.parentId)
        if (parent) { parent.children = p.nodes; this.index(p.nodes); this.drawDom() }
        break
      }
      case 'Overlay.inspectNodeRequested':
        this.pickNode(p.backendNodeId)
        break
    }
  }

  add(entry) {
    entry.time = now()
    this.entries.push(entry)
    if (this.entries.length > 5000) this.entries.splice(0, this.entries.length - 5000)
    clearTimeout(this.countTimer)
    this.countTimer = setTimeout(() => this.drawTabs(), 100)
    if (this.tab === 'console' && this.consoleEl && this.visible(entry)) {
      const stick = this.bodyEl.scrollTop + this.bodyEl.clientHeight >= this.bodyEl.scrollHeight - 30
      this.consoleEl.append(this.row(entry))
      if (stick) this.bodyEl.scrollTop = this.bodyEl.scrollHeight
    }
  }

  sys(text) { this.add({ level: 'debug', text, sys: true }) }

  netChanged() {
    if (this.tab !== 'network') return
    cancelAnimationFrame(this.netFrame)
    this.netFrame = requestAnimationFrame(() => this.drawNetList())
  }

  drawBody() {
    this.barEl.replaceChildren()
    this.bodyEl.replaceChildren()
    this.consoleEl = null
    const needsTarget = this.tab !== 'logs' && !this.attached
    if (needsTarget) {
      this.bodyEl.append(el('div', { class: 'insp-hint', html: `<p>${t('inspect-hint-web')}</p><p>${t('inspect-hint-app')}</p><p>${t('inspect-hint-logs')}</p>` }))
      if (this.tab === 'console' && this.entries.length) this.drawConsole()
      return
    }
    if (this.tab === 'console') this.drawConsole()
    else if (this.tab === 'network') this.drawNetwork()
    else if (this.tab === 'elements') this.drawElements()
    else this.drawLogs()
  }

  // --- console -----------------------------------------------------------------

  visible(e) {
    if (!this.levels[e.level] && !['result', 'input'].includes(e.level) && !e.sys) return false
    if (this.filter && !this.text(e).toLowerCase().includes(this.filter.toLowerCase())) return false
    return true
  }

  text(e) { return e.text ?? (e.args || []).map(a => a.value ?? a.description ?? a.unserializableValue ?? '').join(' ') }

  drawConsole() {
    const filter = el('input', { class: 'field', placeholder: t('Filter'), value: this.filter, style: 'width:200px' })
    filter.addEventListener('input', () => { this.filter = filter.value; this.drawConsoleRows() })
    const level = (key, label) => {
      const c = el('input', { type: 'checkbox', checked: this.levels[key] })
      c.addEventListener('change', () => { this.levels[key] = c.checked; this.drawConsoleRows() })
      return el('label', { class: 'check' }, c, label)
    }
    const preserve = el('input', { type: 'checkbox', checked: this.preserve })
    preserve.addEventListener('change', () => { this.preserve = preserve.checked })
    this.barEl.append(btn('clear', '', () => { this.entries = []; this.drawTabs(); this.drawConsoleRows(); this.attached && this.cdp('Runtime.discardConsoleEntries').catch(() => {}) }, t('Clear')), filter,
      el('span', { class: 'sep' }), level('error', t('Errors')), level('warning', t('Warnings')), level('info', t('Info')), level('log', 'Log'), level('debug', t('Verbose')),
      el('span', { class: 'sep' }), el('label', { class: 'check' }, preserve, t('Preserve log')))
    const wrap = el('div', { style: 'display:flex;flex-direction:column;height:100%' })
    this.consoleEl = el('div', { class: 'console', style: 'flex:1' })
    wrap.append(this.consoleEl)
    this.bodyEl.append(wrap)
    this.drawConsoleRows()
    if (this.attached) {
      // The prompt of a console: what is typed is run in the page.
      const input = el('input', { placeholder: t('Expression') })
      const history = []
      let at = 0
      input.addEventListener('keydown', async (e) => {
        if (e.key === 'ArrowUp' && history.length) { at = Math.max(0, at - 1); input.value = history[at] || ''; e.preventDefault() }
        if (e.key === 'ArrowDown' && history.length) { at = Math.min(history.length, at + 1); input.value = history[at] || ''; e.preventDefault() }
        if (e.key !== 'Enter' || !input.value.trim()) return
        const expr = input.value
        history.push(expr); at = history.length
        input.value = ''
        this.add({ level: 'input', text: expr })
        try {
          const r = await this.cdp('Runtime.evaluate', { expression: expr, replMode: true, includeCommandLineAPI: true, generatePreview: true, userGesture: true, awaitPromise: true })
          if (r.exceptionDetails) this.add({ level: 'error', text: r.exceptionDetails.exception?.description || r.exceptionDetails.text })
          else this.add({ level: 'result', args: [r.result] })
        } catch (err) { this.add({ level: 'error', text: String(err) }) }
      })
      this.root.querySelector('.repl')?.remove()
      const repl = el('div', { class: 'repl' }, el('span', {}, '›'), input)
      this.bodyEl.append(repl)
      repl.style.position = 'sticky'; repl.style.bottom = '0'
    }
  }

  drawConsoleRows() {
    if (!this.consoleEl) return
    this.consoleEl.replaceChildren(...this.entries.filter(e => this.visible(e)).map(e => this.row(e)))
    this.bodyEl.scrollTop = this.bodyEl.scrollHeight
  }

  row(e) {
    const msg = el('div', { class: 'msg' })
    if (e.args) e.args.forEach((a, i) => { if (i) msg.append(' '); msg.append(this.value(a, i === 0 && a.type === 'string')) })
    else msg.append(e.text ?? '')
    if (e.stack?.callFrames?.length) {
      msg.append(el('div', { class: 'stack' }, e.stack.callFrames.slice(0, 8).map(f => `    at ${f.functionName || '(anonymous)'} (${f.url}:${f.lineNumber + 1}:${f.columnNumber + 1})`).join('\n')))
    }
    const row = el('div', { class: 'row ' + e.level }, el('span', { class: 'lvl' }, e.sys ? '◆' : LEVEL_ICON[e.level] || ''), msg)
    if (e.src?.url) {
      const name = e.src.url.split('/').pop().split('?')[0] || e.src.url
      row.append(el('span', { class: 'src', title: e.src.url, onclick: () => this.openSource?.(e.src) }, `${name}:${e.src.line}`))
    }
    row.append(el('span', { class: 'time' }, e.time))
    return row
  }

  // value draws a remote object: a string as is, a number coloured, an
  // object as its preview, opened on a click as the console opens one.
  value(o, bare) {
    if (!o) return ''
    if (o.type === 'string') return bare ? o.value : el('span', { class: 'str' }, JSON.stringify(o.value))
    if (o.type === 'number' || o.type === 'bigint') return el('span', { class: 'num' }, o.unserializableValue ?? String(o.value))
    if (o.type === 'boolean' || o.type === 'undefined' || o.subtype === 'null') return el('span', { class: 'kw' }, o.type === 'undefined' ? 'undefined' : String(o.value))
    if (o.type === 'object' || o.type === 'function') {
      const label = o.preview ? this.preview(o.preview) : (o.description || o.className || 'Object')
      const node = el('span', { class: 'obj' }, (o.objectId ? '▸ ' : '') + label)
      if (o.objectId && this.attached) {
        let open = null
        node.addEventListener('click', async (ev) => {
          ev.stopPropagation()
          if (open) { open.remove(); open = null; node.firstChild.textContent = '▸ ' + label; return }
          node.firstChild.textContent = '▾ ' + label
          open = el('div', { class: 'tree' })
          node.after(open)
          try {
            const r = await this.cdp('Runtime.getProperties', { objectId: o.objectId, ownProperties: true, generatePreview: true })
            for (const p of (r.result || []).slice(0, 300)) {
              if (!p.value) continue
              open.append(el('div', {}, el('span', { class: 'kw' }, p.name), ': ', this.value(p.value)))
            }
          } catch (err) { open.append(String(err)) }
        })
      }
      return node
    }
    return String(o.description ?? o.value ?? '')
  }

  preview(p) {
    const items = (p.properties || []).map(x => (p.subtype === 'array' ? '' : x.name + ': ') + (x.type === 'string' ? JSON.stringify(x.value) : x.value))
    const body = items.join(', ') + (p.overflow ? ', …' : '')
    return p.subtype === 'array' ? `(${items.length}) [${body}]` : `${p.description && p.description !== 'Object' ? p.description + ' ' : ''}{${body}}`
  }

  // --- network ------------------------------------------------------------------

  drawNetwork() {
    const types = [['all', t('All')], ['fetch', 'Fetch/XHR'], ['doc', t('Docs')], ['js', 'JS'], ['css', 'CSS'], ['img', t('Images')], ['media', t('Media')], ['font', t('Fonts')], ['ws', 'WS'], ['other', t('Other')]]
    const filter = el('input', { class: 'field', placeholder: t('Filter'), value: this.netFilter || '', style: 'width:180px' })
    filter.addEventListener('input', () => { this.netFilter = filter.value; this.drawNetList() })
    const seg = el('div', { class: 'segmented' }, types.map(([id, label]) =>
      el('button', { class: this.netType === id ? 'on' : '', onclick: (e) => { this.netType = id; seg.querySelectorAll('button').forEach(b => b.classList.remove('on')); e.currentTarget.classList.add('on'); this.drawNetList() } }, label)))
    const preserve = el('input', { type: 'checkbox', checked: this.preserve })
    preserve.addEventListener('change', () => { this.preserve = preserve.checked })
    this.barEl.append(btn('clear', '', () => { this.requests.clear(); this.selected = null; this.drawNetwork2() }, t('Clear')), filter, seg, el('label', { class: 'check' }, preserve, t('Preserve log')))
    this.drawNetwork2()
  }

  drawNetwork2() {
    this.netListEl = el('div', { class: 'list' })
    this.netDetailEl = el('div', { class: 'detail', hidden: !this.selected })
    this.bodyEl.replaceChildren(el('div', { class: 'net' }, this.netListEl, this.netDetailEl))
    this.drawNetList()
    if (this.selected) this.drawNetDetail()
  }

  kindOf(r) {
    const tp = (r.type || '').toLowerCase()
    if (tp === 'xhr' || tp === 'fetch') return 'fetch'
    if (tp === 'document') return 'doc'
    if (tp === 'script') return 'js'
    if (tp === 'stylesheet') return 'css'
    if (tp === 'image') return 'img'
    if (tp === 'media') return 'media'
    if (tp === 'font') return 'font'
    if (tp === 'websocket') return 'ws'
    return 'other'
  }

  drawNetList() {
    if (!this.netListEl) return
    const rows = [...this.requests.values()].filter(r =>
      (this.netType === 'all' || this.kindOf(r) === this.netType) && (!this.netFilter || r.url.toLowerCase().includes(this.netFilter.toLowerCase())))
    const stick = this.netListEl.scrollTop + this.netListEl.clientHeight >= this.netListEl.scrollHeight - 30
    let html = `<table><colgroup><col style="width:38%"><col style="width:8%"><col style="width:9%"><col style="width:12%"><col style="width:11%"><col style="width:11%"></colgroup><thead><tr><th>${t('Name')}</th><th>${t('Method')}</th><th>${t('Status')}</th><th>${t('Type')}</th><th>${t('Size')}</th><th>${t('Time')}</th></tr></thead><tbody>`
    for (const r of rows) {
      const name = (r.url.split('?')[0].split('/').filter(Boolean).pop() || r.url).slice(0, 200)
      const status = r.failed ? (r.canceled ? '(canceled)' : `(${t('failed')})`) : (r.status ?? `(${t('pending')})`)
      const cls = r.failed || r.status >= 400 ? 'fail' : (!r.done ? 'pending' : '')
      const time = r.end && r.start ? Math.round((r.end - r.start) * 1000) + ' ms' : ''
      html += `<tr data-id="${esc(r.id)}" class="${cls} ${this.selected === r.id ? 'sel' : ''}" title="${esc(r.url)}"><td>${esc(name)}</td><td>${esc(r.method || '')}</td><td>${esc(status)}</td><td>${esc((r.type || '').toLowerCase())}</td><td>${r.size ? humanSize(r.size) : ''}</td><td>${time}</td></tr>`
    }
    html += '</tbody></table>'
    this.netListEl.innerHTML = html
    this.netListEl.onclick = (e) => {
      const tr = e.target.closest('tr[data-id]')
      if (!tr) return
      this.selected = tr.dataset.id
      this.netDetailEl.hidden = false
      this.drawNetList()
      this.drawNetDetail()
    }
    if (stick) this.netListEl.scrollTop = this.netListEl.scrollHeight
  }

  async drawNetDetail(which = this.netDetailTab || 'headers') {
    this.netDetailTab = which
    const r = this.requests.get(this.selected)
    if (!r) { this.netDetailEl.hidden = true; return }
    const tabs = [['headers', t('Headers')], ['payload', t('Payload')], ['response', t('Response')]].filter(([id]) => id !== 'payload' || r.post)
    const body = el('div', { class: 'dbody' })
    const head = el('div', { class: 'dtabs' }, tabs.map(([id, label]) => el('button', { class: which === id ? 'on' : '', onclick: () => this.drawNetDetail(id) }, label)),
      el('button', { class: 'x', title: t('Close'), onclick: () => { this.selected = null; this.netDetailEl.hidden = true; this.drawNetList() } }, '×'))
    this.netDetailEl.replaceChildren(head, body)
    const kv = (obj) => el('div', { class: 'kv' }, Object.entries(obj || {}).flatMap(([k, v]) => [el('span', { class: 'k' }, k), el('span', {}, String(v))]))
    if (which === 'headers') {
      const st = r.status >= 400 || r.failed ? 'status-bad' : r.status >= 300 ? 'status-warn' : 'status-ok'
      body.append(el('h4', {}, t('General')), el('div', { class: 'kv' },
        el('span', { class: 'k' }, 'URL'), el('span', {}, r.url),
        el('span', { class: 'k' }, t('Method')), el('span', {}, r.method),
        el('span', { class: 'k' }, t('Status')), el('span', { class: st }, r.failed || `${r.status ?? ''} ${r.statusText ?? ''}`),
        ...(r.remote ? [el('span', { class: 'k' }, 'IP'), el('span', {}, r.remote)] : [])))
      if (r.resHeaders) body.append(el('h4', {}, t('Response headers')), kv(r.resHeaders))
      body.append(el('h4', {}, t('Request headers')), kv(r.reqHeaders))
    } else if (which === 'payload') {
      body.append(pretty(r.post))
    } else {
      try {
        const res = await this.cdp('Network.getResponseBody', { requestId: r.id })
        if (res.base64Encoded) {
          if ((r.mime || '').startsWith('image/')) body.append(el('img', { src: `data:${r.mime};base64,${res.body}`, style: 'max-width:100%' }))
          else body.append(`(${humanSize(Math.floor(res.body.length * 0.75))} binary)`)
        } else body.append(pretty(res.body))
      } catch { body.append(t('No response body')) }
    }
  }

  // --- elements --------------------------------------------------------------------

  async drawElements() {
    this.barEl.append(btn('pick', t('Pick an element'), async () => {
      try { await this.cdp('Overlay.setInspectMode', { mode: 'searchForNode', highlightConfig: highlight }) } catch (err) { toast(String(err), 'error') }
    }), btn('refresh', '', () => { this.dom = null; this.drawElements2() }, t('Refresh')))
    this.drawElements2()
  }

  async drawElements2() {
    this.treeEl = el('div', { class: 'tree' })
    this.sideEl = el('div', { class: 'side' })
    this.bodyEl.replaceChildren(el('div', { class: 'dom' }, this.treeEl, this.sideEl))
    if (!this.dom) {
      try {
        const r = await this.cdp('DOM.getDocument', { depth: 4, pierce: false })
        this.dom = r.root
        this.nodes = new Map()
        this.open = new Set()
        this.index([this.dom])
        // The body and what leads to it start open, as a browser shows them.
        const html = this.dom.children?.find(n => n.nodeName === 'HTML')
        if (html) { this.open.add(html.nodeId); const body = html.children?.find(n => n.nodeName === 'BODY'); if (body) this.open.add(body.nodeId) }
      } catch (err) { this.treeEl.append(String(err)); return }
    }
    this.drawDom()
    if (this.sel) this.drawNodeSide(this.sel)
  }

  index(list) { for (const n of list || []) { this.nodes.set(n.nodeId, n); this.index(n.children); if (n.contentDocument) this.index([n.contentDocument]) } }

  drawDom() {
    if (!this.treeEl || !this.dom) return
    const out = []
    const walk = (n, d) => {
      if (n.nodeType === 9) { (n.children || []).forEach(c => walk(c, d)); return }
      if (n.nodeType === 3) { const v = n.nodeValue.trim(); if (v) out.push(this.domLine(n, d, `<span class="txt">${esc(v.length > 120 ? v.slice(0, 120) + '…' : v)}</span>`)); return }
      if (n.nodeType === 8) { out.push(this.domLine(n, d, `<span class="txt">&lt;!--${esc(n.nodeValue.slice(0, 80))}--&gt;</span>`)); return }
      if (n.nodeType === 10) { out.push(this.domLine(n, d, `<span class="txt">&lt;!DOCTYPE ${esc(n.nodeName)}&gt;</span>`)); return }
      if (n.nodeType !== 1) return
      const name = n.nodeName.toLowerCase()
      let attrs = ''
      for (let i = 0; i < (n.attributes || []).length; i += 2) attrs += ` <span class="attr">${esc(n.attributes[i])}</span>="<span class="val">${esc(n.attributes[i + 1].slice(0, 100))}</span>"`
      const has = (n.childNodeCount || n.children?.length) > 0
      const isOpen = this.open.has(n.nodeId)
      out.push(this.domLine(n, d, `<span class="tag">&lt;${name}</span>${attrs}<span class="tag">&gt;</span>${has && !isOpen ? '…<span class="tag">&lt;/' + name + '&gt;</span>' : ''}`, has ? (isOpen ? '▾' : '▸') : ''))
      if (isOpen) {
        (n.children || []).forEach(c => walk(c, d + 1))
        out.push(this.domLine(n, d, `<span class="tag">&lt;/${name}&gt;</span>`, '', true))
      }
    }
    walk(this.dom, 0)
    this.treeEl.innerHTML = out.join('')
    this.treeEl.onclick = async (e) => {
      const line = e.target.closest('.node')
      if (!line) return
      const id = Number(line.dataset.id)
      const n = this.nodes.get(id)
      if (e.target.classList.contains('tw')) {
        if (this.open.has(id)) this.open.delete(id)
        else {
          this.open.add(id)
          if (!n.children && n.childNodeCount) { await this.cdp('DOM.requestChildNodes', { nodeId: id, depth: 2 }).catch(() => {}); return }
        }
        this.drawDom()
        return
      }
      this.sel = id
      this.drawDom()
      this.drawNodeSide(id)
    }
    this.treeEl.onmousemove = (e) => {
      const line = e.target.closest('.node')
      const id = line ? Number(line.dataset.id) : 0
      if (id === this.hover) return
      this.hover = id
      if (id) this.cdp('Overlay.highlightNode', { nodeId: id, highlightConfig: highlight }).catch(() => {})
    }
    this.treeEl.onmouseleave = () => { this.hover = 0; this.cdp('Overlay.hideHighlight').catch(() => {}) }
  }

  domLine(n, d, html, tw = '', closing = false) {
    return `<div class="node${!closing && this.sel === n.nodeId ? ' sel' : ''}" data-id="${n.nodeId}" style="--d:${d}"><span class="tw">${tw}</span>${html}</div>`
  }

  async drawNodeSide(id) {
    const n = this.nodes.get(id)
    if (!n || !this.sideEl) return
    const side = this.sideEl
    side.replaceChildren(el('h4', {}, t('Attributes')))
    const attrs = el('div', { class: 'kv' })
    for (let i = 0; i < (n.attributes || []).length; i += 2) attrs.append(el('span', { class: 'k' }, n.attributes[i]), el('span', {}, n.attributes[i + 1]))
    side.append(attrs)
    try {
      const box = await this.cdp('DOM.getBoxModel', { nodeId: id })
      const m = box.model
      const w = (q) => Math.round(q[2] - q[0]), h = (q) => Math.round(q[5] - q[1])
      side.append(el('h4', {}, t('Box')), el('div', { class: 'box' }, el('div', { class: 'm' }, 'margin', el('div', { class: 'b' }, 'border', el('div', { class: 'p' }, 'padding', el('div', { class: 'c' }, `${w(m.content)} × ${h(m.content)}`))))))
    } catch { }
    try {
      const cs = await this.cdp('CSS.getComputedStyleForNode', { nodeId: id })
      const useful = new Set(['display', 'position', 'width', 'height', 'margin', 'padding', 'color', 'background-color', 'font-family', 'font-size', 'font-weight', 'line-height', 'border', 'border-radius', 'flex', 'flex-direction', 'justify-content', 'align-items', 'gap', 'grid-template-columns', 'overflow', 'z-index', 'opacity', 'top', 'left', 'right', 'bottom', 'box-sizing', 'cursor', 'visibility', 'transform'])
      const list = el('div', { class: 'kv' })
      for (const p of cs.computedStyle) if (useful.has(p.name)) list.append(el('span', { class: 'k' }, p.name), el('span', {}, p.value))
      side.append(el('h4', {}, t('Computed style')), list)
    } catch { }
  }

  async pickNode(backendNodeId) {
    try {
      if (!this.dom) await this.drawElements2()
      const r = await this.cdp('DOM.pushNodesByBackendIdsToFrontend', { backendNodeIds: [backendNodeId] })
      const id = r.nodeIds?.[0]
      await this.cdp('Overlay.setInspectMode', { mode: 'none', highlightConfig: highlight }).catch(() => {})
      if (!id) return
      // Open every ancestor, asking for the ones not known yet.
      const desc = await this.cdp('DOM.describeNode', { nodeId: id })
      this.sel = id
      this.tab = 'elements'
      this.drawTabs()
      let path = []
      let cur = this.nodes.get(id)
      if (!cur) { this.dom = null; await this.drawElements2(); cur = this.nodes.get(id) }
      for (const n of this.nodes.values()) if (n.children?.some(c => c.nodeId === id)) path.push(n)
      while (path.length) { const p = path.pop(); this.open.add(p.nodeId); for (const n of this.nodes.values()) if (n.children?.some(c => c.nodeId === p.nodeId)) path.push(n) }
      void desc
      this.drawBody()
    } catch (err) { toast(String(err), 'error') }
  }

  // --- logs of any program ----------------------------------------------------------

  drawLogs() {
    const cmd = el('input', { class: 'field', placeholder: 'npm run dev', value: localStorage.getItem('tend.procCmd') || '', style: 'flex:1;min-width:200px' })
    const dir = el('input', { class: 'field', placeholder: '~/projeto', value: localStorage.getItem('tend.procDir') || '', style: 'width:240px' })
    const filter = el('input', { class: 'field', placeholder: t('Filter'), value: this.proc.filter || '', style: 'width:150px' })
    filter.addEventListener('input', () => { this.proc.filter = filter.value; this.drawProcLines() })
    const run = async () => {
      if (!cmd.value.trim()) return
      localStorage.setItem('tend.procCmd', cmd.value)
      localStorage.setItem('tend.procDir', dir.value)
      let folder = dir.value.trim()
      if (folder.startsWith('~')) { const h = await request('home').catch(() => ({})); folder = (h.home || '') + folder.slice(1) }
      this.proc.id = 'p' + Date.now()
      this.proc.lines = []
      this.drawProcLines()
      try {
        await request('run', { id: this.proc.id, command: cmd.value, dir: folder })
        this.proc.running = true
        this.procLine(`$ ${cmd.value}  (${folder || '~'})`, 'sys')
      } catch (err) { this.procLine(String(err), 'sys') }
      this.drawProcBar()
    }
    cmd.addEventListener('keydown', (e) => { if (e.key === 'Enter') run() })
    this.procRun = btn('play', t('Run'), run)
    this.procStop = btn('stop', t('Stop'), () => request('stop', { id: this.proc.id }).catch(() => {}))
    this.barEl.append(el('span', { class: 'muted' }, t('Command')), cmd, el('span', { class: 'muted' }, t('Folder')), dir, this.procRun, this.procStop,
      el('span', { class: 'sep' }), filter, btn('clear', '', () => { this.proc.lines = []; this.drawProcLines() }, t('Clear')))
    this.procEl = el('div', { class: 'proc' })
    this.bodyEl.append(this.procEl)
    this.drawProcBar()
    this.drawProcLines()
  }

  drawProcBar() {
    if (!this.procRun) return
    this.procRun.disabled = this.proc.running
    this.procStop.disabled = !this.proc.running
  }

  procClass(line, stream) {
    if (stream === 'sys') return 'sys'
    const s = line.toLowerCase()
    if (/\b(error|err|fatal|panic|exception|failed|failure|traceback|uncaught)\b|\[error\]|level=error|"level":"error"/.test(s)) return 'error'
    if (/\b(warn|warning|deprecated)\b|\[warn|level=warn|"level":"warn/.test(s)) return 'warn'
    if (/\b(debug|trace|verbose)\b|level=debug/.test(s)) return 'debug'
    if (/\b(info|ready|listening|started|compiled)\b|level=info/.test(s)) return 'info'
    return stream === 'stderr' ? 'stderr' : ''
  }

  procLine(line, stream) {
    // Colour codes are read for their meaning and dropped from the text.
    const text = line.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '')
    const entry = { text, cls: this.procClass(text, stream) + (stream === 'stderr' ? ' stderr' : '') }
    this.proc.lines.push(entry)
    if (this.proc.lines.length > 20000) this.proc.lines.splice(0, 5000)
    if (this.tab === 'logs' && this.procEl && this.procVisible(entry)) {
      this.procEl.querySelector('.insp-hint')?.remove()
      const stick = this.bodyEl.scrollTop + this.bodyEl.clientHeight >= this.bodyEl.scrollHeight - 30
      this.procEl.append(el('div', { class: 'line ' + entry.cls }, entry.text))
      if (stick) this.bodyEl.scrollTop = this.bodyEl.scrollHeight
    }
  }

  procVisible(e) { return !this.proc.filter || e.text.toLowerCase().includes(this.proc.filter.toLowerCase()) }

  drawProcLines() {
    if (!this.procEl) return
    const lines = this.proc.lines.filter(e => this.procVisible(e))
    if (!lines.length) { this.procEl.replaceChildren(el('div', { class: 'insp-hint' }, t('logs-hint'))); return }
    this.procEl.replaceChildren(...lines.map(e => el('div', { class: 'line ' + e.cls }, e.text)))
    this.bodyEl.scrollTop = this.bodyEl.scrollHeight
  }
}

const highlight = {
  showInfo: true, showStyles: true,
  contentColor: { r: 111, g: 168, b: 220, a: 0.55 }, paddingColor: { r: 147, g: 196, b: 125, a: 0.55 },
  borderColor: { r: 255, g: 229, b: 153, a: 0.6 }, marginColor: { r: 246, g: 178, b: 107, a: 0.55 },
}

function pretty(text) {
  if (text == null) return ''
  try { return JSON.stringify(JSON.parse(text), null, 2) } catch { return text }
}

void icons
