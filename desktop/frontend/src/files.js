import { request } from './bridge.js'
import { el, t } from './ui.js'
import { icons } from './icons.js'

// The files of the space shown, as VS Code's explorer lists them: folders
// first, read a folder at a time when it is opened, kept open across spaces
// and launches. A file clicked opens in the editor in the middle.

const hidden = new Set(['.git', '.DS_Store', 'node_modules', '.next', '.cache', '__pycache__', '.venv', 'dist', 'build', '.idea', '.vscode-test'])

export class Files {
  constructor(host, { onOpen }) {
    this.host = host
    this.onOpen = onOpen
    this.root = ''
    this.open = new Set(JSON.parse(localStorage.getItem('tend.ws.filesOpen') || '[]'))
    this.selected = ''
    this.lists = new Map() // folder → its entries, as last read
  }

  // show draws the tree of a folder; with none, why says what is there
  // instead.
  async show(root, why = '') {
    if (root === this.root && why === this.why && this.host.childElementCount) return
    this.root = root
    this.why = why
    this.lists.clear()
    await this.draw()
  }

  async read(dir) {
    try {
      const list = await request('list', { path: dir })
      list.sort((a, b) => (b.dir - a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
      this.lists.set(dir, list.filter(e => !hidden.has(e.name)))
    } catch {
      this.lists.set(dir, [])
    }
    return this.lists.get(dir)
  }

  // refresh reads every folder shown again: an agent writes files while the
  // tree is up, and a tree that has to be told is one nobody trusts.
  async refresh() {
    if (!this.root) return
    const before = JSON.stringify([...this.lists])
    for (const dir of [...this.lists.keys()]) await this.read(dir)
    // Drawn again only when something changed: a tree rebuilt every few
    // seconds loses the row under the pointer.
    if (JSON.stringify([...this.lists]) !== before) await this.draw(true)
  }

  collapseAll() {
    this.open.clear()
    this.saveOpen()
    this.draw(true)
  }

  saveOpen() { localStorage.setItem('tend.ws.filesOpen', JSON.stringify([...this.open].slice(-400))) }

  async draw(keep) {
    const scroll = this.host.scrollTop
    const rows = []
    if (!this.root) {
      this.host.replaceChildren(el('div', { class: 'files-empty' }, this.why || t('No folder for this space')))
      return
    }
    const walk = async (dir, depth) => {
      const list = (keep && this.lists.get(dir)) || await this.read(dir)
      for (const e of list) {
        const path = dir.replace(/\/$/, '') + '/' + e.name
        const isOpen = e.dir && this.open.has(path)
        rows.push(this.row(e, path, depth, isOpen))
        if (isOpen) await walk(path, depth + 1)
      }
    }
    await walk(this.root, 0)
    this.host.replaceChildren(...rows)
    this.host.scrollTop = scroll
  }

  row(e, path, depth, isOpen) {
    const row = el('div', {
      class: 'file-row' + (e.dir ? ' dir' : '') + (path === this.selected ? ' selected' : ''),
      style: `padding-left:${8 + depth * 12}px`,
      title: path,
      onclick: () => this.click(e, path),
    },
    el('span', { class: 'twisty' }, e.dir ? (isOpen ? '▾' : '▸') : ''),
    el('span', { class: 'file-icon', html: e.dir ? (isOpen ? icons.folderOpen : icons.folder) : icons.file }),
    el('span', { class: 'file-name' }, e.name))
    return row
  }

  async click(e, path) {
    this.selected = path
    if (e.dir) {
      if (this.open.has(path)) this.open.delete(path)
      else this.open.add(path)
      this.saveOpen()
      await this.draw(true)
      return
    }
    this.host.querySelectorAll('.file-row.selected').forEach(r => r.classList.remove('selected'))
    this.onOpen?.(path)
    await this.draw(true)
  }
}
