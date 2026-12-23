import { App, request, on } from './bridge.js'
import { el, t, humanSize, menu, prompt, confirm, toast } from './ui.js'
import { icons } from './icons.js'

// The transfer panel: this machine on the left and the server on the right,
// as WinSCP lays them out, each a folder with its path, a way up and a
// list. Files go across by dragging them to the other side, or with the
// arrows between; each copy is a line of the queue under the two, with how
// far it has gone. The server is read and written through the saved
// connection, as tend's remote files panel does (explorer/remote_ssh.go):
// nothing is installed on it.

const join = (dir, name) => (dir === '/' ? '' : dir.replace(/\/+$/, '')) + '/' + name
const parent = (dir) => dir.replace(/\/+$/, '').replace(/\/[^/]*$/, '') || '/'

class Side {
  constructor(panel, kind) {
    this.panel = panel
    this.kind = kind // 'local' or 'remote'
    this.dir = ''
    this.entries = []
    this.selected = new Set()
    this.anchor = ''
    this.pathInput = el('input', { class: 'tx-path', spellcheck: 'false', onkeydown: (e) => { if (e.key === 'Enter') this.go(this.pathInput.value.trim()) } })
    this.list = el('div', { class: 'tx-list', tabindex: '0' })
    this.list.addEventListener('dragover', (e) => { if (panel.dragFrom && panel.dragFrom !== this) { e.preventDefault(); this.list.classList.add('drop') } })
    this.list.addEventListener('dragleave', () => this.list.classList.remove('drop'))
    this.list.addEventListener('drop', (e) => { e.preventDefault(); this.list.classList.remove('drop'); panel.dropOn(this) })
    this.list.addEventListener('contextmenu', (e) => { if (e.target === this.list) { e.preventDefault(); this.menuAt(null, e) } })
    this.list.addEventListener('keydown', (e) => this.key(e))
    this.count = el('span', { class: 'tx-count' })
    const title = kind === 'local' ? t('This computer') : panel.conn.name
    this.root = el('section', { class: 'tx-side' },
      el('div', { class: 'tx-head' },
        el('span', { class: 'tx-title', html: (kind === 'local' ? icons.files : icons.ssh) }), el('b', {}, title),
        el('span', { class: 'grow' }),
        el('button', { class: 'tool', title: t('Up'), html: icons.up || '↑', onclick: () => this.go(parent(this.dir)) }),
        el('button', { class: 'tool', title: t('Home'), html: icons.home || '⌂', onclick: () => this.goHome() }),
        el('button', { class: 'tool', title: t('New folder'), html: icons.folder, onclick: () => this.newFolder() }),
        el('button', { class: 'tool', title: t('Refresh'), html: icons.refresh, onclick: () => this.go(this.dir) })),
      this.pathInput,
      el('div', { class: 'tx-cols' }, el('span', { class: 'n' }, t('Name')), el('span', { class: 's' }, t('Size'))),
      this.list,
      el('div', { class: 'tx-foot' }, this.count))
  }

  async read(dir) {
    if (this.kind === 'local') return request('list', { path: dir })
    return request('ssh-list', { id: this.panel.conn.id, path: dir })
  }

  async goHome() {
    try {
      const home = this.kind === 'local' ? (await request('home')).home : (await request('ssh-home', { id: this.panel.conn.id })).home
      await this.go(home)
    } catch (err) { this.panel.say(String(err), 'bad') }
  }

  async go(dir) {
    if (!dir) return
    this.list.classList.add('loading')
    try {
      const list = await this.read(dir)
      list.sort((a, b) => (b.dir - a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
      this.dir = dir
      this.entries = list
      this.selected.clear()
      this.draw()
    } catch (err) {
      this.panel.say(String(err), 'bad')
    } finally {
      this.list.classList.remove('loading')
    }
    this.pathInput.value = this.dir
  }

  draw() {
    const rows = []
    if (this.dir !== '/') {
      rows.push(el('div', { class: 'tx-row dir up', ondblclick: () => this.go(parent(this.dir)) },
        el('span', { class: 'ic', html: icons.folder }), el('span', { class: 'n' }, '..'), el('span', { class: 's' }, '')))
    }
    for (const e of this.entries) {
      const path = join(this.dir, e.name)
      const row = el('div', {
        class: 'tx-row' + (e.dir ? ' dir' : '') + (this.selected.has(path) ? ' selected' : ''),
        draggable: 'true',
        title: path,
        onclick: (ev) => this.click(path, ev),
        ondblclick: () => { if (e.dir) this.go(path); else this.panel.copyFrom(this, [path]) },
        oncontextmenu: (ev) => { ev.preventDefault(); if (!this.selected.has(path)) { this.selected = new Set([path]); this.draw() } this.menuAt(path, ev) },
        ondragstart: (ev) => {
          if (!this.selected.has(path)) { this.selected = new Set([path]); this.draw() }
          this.panel.dragFrom = this
          ev.dataTransfer.effectAllowed = 'copy'
          ev.dataTransfer.setData('text/plain', [...this.selected].join('\n'))
        },
        ondragend: () => { this.panel.dragFrom = null },
      },
      el('span', { class: 'ic', html: e.dir ? icons.folder : icons.file }),
      el('span', { class: 'n' }, e.name),
      el('span', { class: 's' }, e.dir ? '' : (e.size != null ? humanSize(e.size) : '')))
      rows.push(row)
    }
    if (!this.entries.length) rows.push(el('div', { class: 'files-empty' }, t('Empty folder')))
    this.list.replaceChildren(...rows)
    const n = this.selected.size
    this.count.textContent = n ? `${n} ${t('selected')}` : `${this.entries.length} ${t('items')}`
  }

  click(path, ev) {
    const order = this.entries.map(e => join(this.dir, e.name))
    if (ev.shiftKey && this.anchor) {
      const [a, b] = [order.indexOf(this.anchor), order.indexOf(path)].sort((x, y) => x - y)
      this.selected = new Set(order.slice(a, b + 1))
    } else if (ev.metaKey || ev.ctrlKey) {
      if (this.selected.has(path)) this.selected.delete(path)
      else this.selected.add(path)
      this.anchor = path
    } else {
      this.selected = new Set([path])
      this.anchor = path
    }
    this.panel.active = this
    this.draw()
  }

  key(e) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'a') { e.preventDefault(); this.selected = new Set(this.entries.map(x => join(this.dir, x.name))); this.draw() }
    if (e.key === 'Backspace' && !e.target.closest('input')) { e.preventDefault(); this.go(parent(this.dir)) }
    if (e.key === 'F5') { e.preventDefault(); this.panel.copyFrom(this, [...this.selected]) }
    if (e.key === 'Delete' || (e.key === 'Backspace' && e.metaKey)) { e.preventDefault(); this.remove() }
  }

  entry(path) { return this.entries.find(e => join(this.dir, e.name) === path) }

  menuAt(path, ev) {
    const other = this.kind === 'local' ? t('Send to the server') : t('Download to this computer')
    const items = path ? [
      { label: other, action: () => this.panel.copyFrom(this, [...this.selected]) },
      this.entry(path)?.dir ? { label: t('Open'), action: () => this.go(path) } : null,
      '-',
      { label: t('Rename...'), action: () => this.rename(path), disabled: this.kind === 'local' || this.selected.size > 1 },
      { label: t('Delete'), danger: true, action: () => this.remove(), disabled: this.kind === 'local' },
      '-',
      { label: t('Copy path'), action: () => App.Copy([...this.selected].join('\n')) },
    ] : [
      { label: t('New folder...'), action: () => this.newFolder() },
      { label: t('Refresh'), action: () => this.go(this.dir) },
    ]
    menu(items, ev.clientX, ev.clientY)
  }

  async newFolder() {
    const name = await prompt(t('New folder'), '', t('Name'))
    if (!name) return
    try {
      if (this.kind === 'local') await request('mkdir', { path: join(this.dir, name) })
      else await request('ssh-op', { id: this.panel.conn.id, command: 'mkdir', path: join(this.dir, name) })
      await this.go(this.dir)
    } catch (err) { this.panel.say(String(err), 'bad') }
  }

  async rename(path) {
    const name = await prompt(t('Rename'), path.split('/').pop(), t('Name'))
    if (!name) return
    try {
      await request('ssh-op', { id: this.panel.conn.id, command: 'rename', path, dest: join(this.dir, name) })
      await this.go(this.dir)
    } catch (err) { this.panel.say(String(err), 'bad') }
  }

  async remove() {
    if (this.kind === 'local' || !this.selected.size) return
    const paths = [...this.selected]
    const what = paths.length === 1 ? paths[0].split('/').pop() : `${paths.length} ${t('items')}`
    if (!await confirm(t('Delete on the server?'), `${what}\n\n${t('This cannot be undone.')}`, t('Delete'))) return
    try {
      for (const p of paths) await request('ssh-op', { id: this.panel.conn.id, command: 'delete', path: p })
    } catch (err) { this.panel.say(String(err), 'bad') }
    await this.go(this.dir)
  }
}

export class Transfer {
  constructor(host, conn) {
    this.host = host
    this.conn = conn
    this.dragFrom = null
    this.jobs = new Map() // transfer id → its line in the queue
    this.local = new Side(this, 'local')
    this.remote = new Side(this, 'remote')
    this.active = this.local
    this.status = el('div', { class: 'tx-status' })
    this.queue = el('div', { class: 'tx-queue' })
    const mid = el('div', { class: 'tx-mid' },
      el('button', { class: 'tool big', title: t('Send to the server') + ' (F5)', html: icons.upload, onclick: () => this.copyFrom(this.local, [...this.local.selected]) }),
      el('button', { class: 'tool big', title: t('Download to this computer') + ' (F5)', html: icons.download, onclick: () => this.copyFrom(this.remote, [...this.remote.selected]) }))
    this.root = el('div', { class: 'transfer' },
      el('div', { class: 'tx-sides' }, this.local.root, mid, this.remote.root),
      el('div', { class: 'tx-bottom' }, el('div', { class: 'tx-qhead' }, t('Queue'), el('span', { class: 'grow' }), this.status), this.queue))
    host.replaceChildren(this.root)
    this.offs = [
      on('bridge', (raw) => {
        const ev = JSON.parse(raw)
        if (ev.type === 'transfer') this.progress(ev)
        if (ev.type === 'transfer-end') this.ended(ev)
      }),
    ]
    this.local.goHome()
    this.say(t('connecting to') + ' ' + conn.name + '…', 'busy')
    this.remote.goHome().then(() => { if (this.remote.dir) this.say('') })
  }

  say(text, kind = '') {
    this.status.textContent = text
    this.status.className = 'tx-status' + (kind ? ' ' + kind : '')
  }

  dropOn(side) {
    const from = this.dragFrom
    this.dragFrom = null
    if (from && from !== side) this.copyFrom(from, [...from.selected])
  }

  // copyFrom copies what is picked on one side into the folder the other
  // shows: up from this computer, down from the server.
  async copyFrom(side, paths) {
    paths = paths.filter(Boolean)
    if (!paths.length) { this.say(t('Pick something to copy first.'), 'bad'); return }
    const up = side === this.local
    const dest = (up ? this.remote : this.local).dir
    if (!dest) return
    const dirs = paths.filter(p => side.entry(p)?.dir)
    try {
      const req = up
        ? { id: this.conn.id, paths, dest }
        : { id: this.conn.id, paths, dirs, dest }
      const { transfer } = await request(up ? 'ssh-put' : 'ssh-get', req)
      const name = paths.length === 1 ? paths[0].split('/').pop() : `${paths.length} ${t('items')}`
      const bar = el('div', { class: 'tx-bar' }, el('div', { class: 'tx-fill' }))
      const text = el('span', { class: 'tx-jtext' }, t('waiting'))
      const line = el('div', { class: 'tx-job' },
        el('span', { class: 'ic', html: up ? icons.upload : icons.download }),
        el('span', { class: 'tx-jname', title: paths.join('\n') }, name),
        el('span', { class: 'tx-jdest', title: dest }, '→ ' + dest),
        bar, text)
      this.queue.prepend(line)
      this.jobs.set(transfer, { line, bar, text, up, dest, name })
    } catch (err) { this.say(String(err), 'bad') }
  }

  progress(ev) {
    const job = this.jobs.get(ev.transfer)
    if (!job) return
    const pct = ev.total > 0 ? Math.min(99, Math.floor(ev.done * 100 / ev.total)) : 0
    job.bar.firstChild.style.width = pct + '%'
    job.text.textContent = `${ev.name} · ${ev.total > 0 ? pct + '%' : humanSize(ev.done)}`
  }

  ended(ev) {
    const job = this.jobs.get(ev.transfer)
    if (!job) return
    this.jobs.delete(ev.transfer)
    if (ev.error) {
      job.line.classList.add('bad')
      job.text.textContent = ev.error
      toast(`${job.name}: ${ev.error}`, 'error')
      return
    }
    job.line.classList.add('done')
    job.bar.firstChild.style.width = '100%'
    job.text.textContent = t('done')
    // The side it went to is read again, when it still shows that folder.
    const side = job.up ? this.remote : this.local
    if (side.dir === job.dest) side.go(side.dir)
  }

  dispose() { for (const off of this.offs) off?.(); this.host.replaceChildren() }
}
