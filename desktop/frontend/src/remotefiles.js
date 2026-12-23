import { App, request, on } from './bridge.js'
import { el, t } from './ui.js'
import { icons } from './icons.js'

// The files of an ssh space: the other machine's, read through the saved
// connection as tend's remote files panel reads them (explorer/remote.go,
// remote_ssh.go), with a download beside each and a send into the folder
// picked. Nothing is opened in the editor: the window's editor saves on
// this machine.

const hide = new Set(['.git', 'node_modules', '__pycache__'])

export class RemoteFiles {
  constructor(host, { status }) {
    this.host = host
    this.status = status // (text, kind) for the line under the heading
    this.conn = null
    this.root = ''
    this.lists = new Map()
    this.open = new Set()
    this.selected = ''
    this.transfers = new Map()
    on('bridge', (raw) => {
      const ev = JSON.parse(raw)
      if (ev.type === 'transfer') this.progress(ev)
      if (ev.type === 'transfer-end') this.ended(ev)
    })
  }

  // show browses a connection's machine, from where it logs in.
  async show(conn) {
    if (conn && conn.id === this.conn?.id && this.host.childElementCount) return
    this.conn = conn
    this.root = ''
    this.lists.clear()
    this.open.clear()
    this.selected = ''
    if (!conn) { this.host.replaceChildren(el('div', { class: 'files-empty' }, t('No saved connection for this space.'))); return }
    this.host.replaceChildren(el('div', { class: 'files-empty' }, t('Connecting…')))
    this.status(t('connecting to') + ' ' + conn.name + '…', 'busy')
    try {
      this.root = (await request('ssh-home', { id: conn.id })).home
      if (this.conn !== conn) return
      this.status(this.root)
      await this.draw()
    } catch (err) {
      if (this.conn !== conn) return
      this.host.replaceChildren(el('div', { class: 'files-empty' }, t('The other machine did not answer.')))
      this.status(String(err), 'bad')
    }
  }

  async read(dir) {
    const list = await request('ssh-list', { id: this.conn.id, path: dir })
    list.sort((a, b) => (b.dir - a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
    this.lists.set(dir, list.filter(e => !hide.has(e.name)))
    return this.lists.get(dir)
  }

  async refresh() {
    if (!this.root) return
    this.lists.clear()
    await this.draw()
  }

  async draw() {
    const rows = []
    const walk = async (dir, depth) => {
      let list = this.lists.get(dir)
      if (!list) {
        try { list = await this.read(dir) } catch (err) { this.status(String(err), 'bad'); list = [] }
      }
      for (const e of list) {
        const path = dir.replace(/\/$/, '') + '/' + e.name
        const isOpen = e.dir && this.open.has(path)
        rows.push(this.row(e, path, depth, isOpen))
        if (isOpen) await walk(path, depth + 1)
      }
    }
    const scroll = this.host.scrollTop
    await walk(this.root, 0)
    if (!rows.length) rows.push(el('div', { class: 'files-empty' }, t('Empty folder')))
    this.host.replaceChildren(...rows)
    this.host.scrollTop = scroll
  }

  row(e, path, depth, isOpen) {
    return el('div', {
      class: 'file-row' + (e.dir ? ' dir' : '') + (path === this.selected ? ' selected' : ''),
      style: `padding-left:${8 + depth * 12}px`,
      title: path,
      onclick: () => this.click(e, path),
      ondblclick: () => { if (!e.dir) this.download(path, false) },
    },
    el('span', { class: 'twisty' }, e.dir ? (isOpen ? '▾' : '▸') : ''),
    el('span', { class: 'file-icon', html: e.dir ? (isOpen ? icons.folderOpen : icons.folder) : icons.file }),
    el('span', { class: 'file-name' }, e.name),
    el('button', { class: 'tool row-tool', title: t('Download'), html: icons.download, onclick: (ev) => { ev.stopPropagation(); this.download(path, e.dir) } }))
  }

  async click(e, path) {
    this.selected = path
    if (e.dir) {
      if (this.open.has(path)) this.open.delete(path)
      else this.open.add(path)
    }
    await this.draw()
  }

  // target is where a send goes: the folder picked, the folder of the file
  // picked, or where the connection logs in.
  target() {
    const sel = this.selected
    if (!sel) return this.root
    for (const [dir, list] of this.lists) {
      const e = list.find(x => dir.replace(/\/$/, '') + '/' + x.name === sel)
      if (e) return e.dir ? sel : dir
    }
    return this.root
  }

  async download(path, dir) {
    try {
      const { transfer } = await request('ssh-get', { id: this.conn.id, paths: [path], is_dir: dir })
      this.transfers.set(transfer, { up: false })
      this.status(t('downloading') + ' ' + path.split('/').pop() + '…', 'busy')
    } catch (err) { this.status(String(err), 'bad') }
  }

  async upload() {
    if (!this.conn || !this.root) return
    const paths = await App.ChooseFiles().catch(() => [])
    if (!paths?.length) return
    const dest = this.target()
    try {
      const { transfer } = await request('ssh-put', { id: this.conn.id, paths, dest })
      this.transfers.set(transfer, { up: true, dest })
      this.status(t('sending') + ` ${paths.length} → ${dest}…`, 'busy')
    } catch (err) { this.status(String(err), 'bad') }
  }

  progress(ev) {
    if (!this.transfers.has(ev.transfer)) return
    const pct = ev.total > 0 ? Math.min(99, Math.floor(ev.done * 100 / ev.total)) + '%' : Math.round(ev.done / 1024) + ' KB'
    this.status(`${ev.up ? t('sending') : t('downloading')} ${ev.name} · ${pct}`, 'busy')
  }

  async ended(ev) {
    const tr = this.transfers.get(ev.transfer)
    if (!tr) return
    this.transfers.delete(ev.transfer)
    if (ev.error) { this.status(ev.error, 'bad'); return }
    if (tr.up) {
      this.status(t('Sent to') + ' ' + tr.dest)
      this.lists.delete(tr.dest)
      await this.draw()
    } else {
      const where = ev.done?.[0] || ''
      this.status(t('Saved in') + ' ' + where)
    }
  }
}
