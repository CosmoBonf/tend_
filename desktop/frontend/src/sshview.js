import { App, request } from './bridge.js'
import { el, t, menu, form, prompt, confirm, toast } from './ui.js'
import { icons } from './icons.js'

// The SSH list, as a connection manager: tend's saved connections
// (ssh.toml, the same file tend's terminal list keeps) in their groups, as
// Ásbrú keeps them — a tree of folders made first and filled after, a
// filter over it, and a menu on each thing to add, edit, copy, move and
// delete. A double click connects, in a tab of its own in the middle of the
// window; the agent on the right is left where it is.
//
// Who and where a connection logs in — its user, host and port — is in
// the edit form only, never written in the list: the window is shown to
// others, and those are the keys to a server. The saved password never
// reaches the page at all.

export class SSHView {
  constructor(host, tools, { connect, openFiles, isOpen, onChange, fail }) {
    this.host = host
    this.cb = { connect, openFiles, isOpen, onChange, fail }
    this.list = { connections: [], groups: [] }
    this.filter = ''
    this.picked = ''
    this.folded = new Set(JSON.parse(localStorage.getItem('tend.ws.sshFolded') || '[]'))
    this.dragging = ''
    this.search = el('input', { class: 'ssh-filter', placeholder: t('Filter connections'), spellcheck: 'false', oninput: () => { this.filter = this.search.value.trim().toLowerCase(); this.draw() } })
    tools.append(
      el('button', { class: 'tool', title: t('New connection'), html: icons.plus, onclick: () => this.edit(null) }),
      el('button', { class: 'tool', title: t('New group'), html: icons.folder, onclick: () => this.newGroup() }),
    )
  }

  async load() {
    try { this.list = await request('ssh') } catch (err) { this.cb.fail(err) }
    this.cb.onChange?.()
  }

  connections() { return this.list.connections }
  find(id) { return this.list.connections.find(c => c.id === id) }

  saveFolded() { localStorage.setItem('tend.ws.sshFolded', JSON.stringify([...this.folded])) }

  // draw is the tree; others are the ssh spaces no connection is — opened by
  // hand, or left by one — with a close each.
  //
  // The spaces come from setSpaces, the rest from the list itself, so a
  // click on a group that only folds it can draw again alone.
  setSpaces(ctx) { this.ctx = ctx }
  draw() {
    const { others = [], closeSpace, showSpace, currentSpace } = this.ctx || {}
    const rows = [this.search]
    const match = (c) => !this.filter || c.name.toLowerCase().includes(this.filter) || (c.group || '').toLowerCase().includes(this.filter)
    const byGroup = new Map([['', []], ...this.list.groups.map(g => [g, []])])
    for (const c of this.list.connections) {
      if (!byGroup.has(c.group || '')) byGroup.set(c.group, [])
      byGroup.get(c.group || '').push(c)
    }
    for (const [group, list] of byGroup) {
      const shown = list.filter(match)
      if (group) {
        if (this.filter && !shown.length && !group.toLowerCase().includes(this.filter)) continue
        const folded = this.folded.has(group) && !this.filter
        const head = el('div', {
          class: 'space-group ssh-group' + (folded ? ' folded' : ''),
          onclick: () => { if (this.folded.has(group)) this.folded.delete(group); else this.folded.add(group); this.saveFolded(); this.draw() },
          oncontextmenu: (e) => { e.preventDefault(); this.groupMenu(group, e.clientX, e.clientY) },
          ondragover: (e) => { if (this.dragging) { e.preventDefault(); head.classList.add('drop') } },
          ondragleave: () => head.classList.remove('drop'),
          ondrop: (e) => { e.preventDefault(); head.classList.remove('drop'); this.move(this.dragging, group) },
        },
        el('span', { class: 'ssh-folder', html: folded ? icons.folder : icons.folderOpen }),
        el('span', {}, group),
        el('span', { class: 'grow' }),
        el('span', { class: 'ssh-n' }, String(list.length)),
        el('button', { class: 'tool row-more', title: t('More'), html: icons.menu, onclick: (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); this.groupMenu(group, r.left, r.bottom) } }))
        rows.push(head)
        if (folded) continue
      }
      for (const c of shown) rows.push(this.row(c, !!group))
    }
    if (!this.list.connections.length) rows.push(el('div', { class: 'files-empty' }, t('No saved connections yet: + adds one.')))
    if (others.length) {
      rows.push(el('div', { class: 'space-group' }, t('Other ssh spaces')))
      for (const ws of others) {
        rows.push(el('div', {
          class: 'space-row grouped' + (ws.id === currentSpace ? ' selected' : ''),
          onclick: () => showSpace(ws.id),
        },
        el('span', { class: 'state-dot ' + (ws.tabs.length ? 'idle' : 'none') }),
        el('span', { class: 'space-name' }, ws.name || `space ${ws.id}`),
        el('button', { class: 'tool', title: t('Close space'), html: icons.close, onclick: (e) => { e.stopPropagation(); closeSpace(ws.id) } })))
      }
    }
    const focus = document.activeElement === this.search
    this.host.replaceChildren(...rows)
    if (focus) this.search.focus()
  }

  row(c, grouped) {
    const open = this.cb.isOpen(c)
    return el('div', {
      class: 'space-row ssh-row' + (grouped ? ' grouped' : '') + (this.picked === c.id ? ' picked' : ''),
      draggable: 'true',
      title: open ? t('connected') : t('double-click to connect'),
      onclick: () => { this.picked = c.id; this.draw() },
      ondblclick: () => this.cb.connect(c),
      oncontextmenu: (e) => { e.preventDefault(); this.picked = c.id; this.draw(); this.menu(c, e.clientX, e.clientY) },
      ondragstart: (e) => { this.dragging = c.id; e.dataTransfer.setData('text/plain', c.name) },
      ondragend: () => { this.dragging = '' },
    },
    el('span', { class: 'state-dot ' + (open ? 'idle' : 'none'), title: open ? t('connected') : '' }),
    el('span', { class: 'ssh-icon', html: icons.ssh }),
    el('span', { class: 'space-name' }, c.name),
    c.password ? el('span', { class: 'ssh-key', title: t('password saved') }, '🔑') : null,
    el('button', { class: 'tool row-more', title: t('More'), html: icons.menu, onclick: (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); this.menu(c, r.left, r.bottom) } }))
  }

  menu(c, x, y) {
    const open = this.cb.isOpen(c)
    menu([
      { label: open ? t('Go to the connection') : t('Connect'), action: () => this.cb.connect(c) },
      open ? { label: t('Connect again, in another tab'), action: () => this.cb.connect(c, true) } : null,
      { label: t('Files (send and download)'), action: () => this.cb.openFiles(c) },
      '-',
      { label: t('Edit...'), action: () => this.edit(c) },
      { label: t('Duplicate...'), action: () => this.edit(c, true) },
      { label: t('Move to group'), sub: this.moveItems(c) },
      { label: t('Copy ssh command'), action: () => this.copyCommand(c) },
      '-',
      { label: t('Delete'), danger: true, action: () => this.remove(c) },
    ], x, y)
  }

  moveItems(c) {
    return [
      ...this.list.groups.filter(g => g !== c.group).map(g => ({ label: g, action: () => this.move(c.id, g) })),
      c.group ? { label: t('Out of the group'), action: () => this.move(c.id, '') } : null,
      '-',
      { label: t('New group...'), action: async () => { const g = await prompt(t('New group'), '', t('Name')); if (g) this.move(c.id, g) } },
    ]
  }

  groupMenu(group, x, y) {
    menu([
      { label: this.folded.has(group) ? t('Unfold') : t('Fold'), action: () => { if (this.folded.has(group)) this.folded.delete(group); else this.folded.add(group); this.saveFolded(); this.draw() } },
      { label: t('New connection here...'), action: () => this.edit(null, false, group) },
      '-',
      { label: t('Rename group...'), action: () => this.renameGroup(group) },
      { label: t('Delete group'), danger: true, action: () => this.deleteGroup(group) },
    ], x, y)
  }

  async change(params) {
    try { await request('ssh-edit', { params }); await this.load() } catch (err) { this.cb.fail(err) }
  }

  move(id, group) { if (id) this.change({ op: 'move', id, group }) }

  async newGroup() {
    const name = await prompt(t('New group'), '', t('Name'))
    if (name) this.change({ op: 'group-add', name })
  }

  async renameGroup(group) {
    const name = await prompt(t('Rename group'), group, t('Name'))
    if (name && name !== group) this.change({ op: 'group-rename', group, name })
  }

  async deleteGroup(group) {
    if (await confirm(t('Delete the group?'), `${group}\n\n${t('Its connections are kept, out of any group.')}`, t('Delete group'))) this.change({ op: 'group-delete', group })
  }

  async remove(c) {
    if (await confirm(t('Delete the connection?'), c.name, t('Delete'))) this.change({ op: 'delete', id: c.id })
  }

  async copyCommand(c) {
    try {
      const d = await request('ssh-details', { id: c.id })
      App.Copy(d.command)
      toast(t('copied the ssh command'))
    } catch (err) { this.cb.fail(err) }
  }

  // edit is the connection's form: a new one (c null), an edit, or a copy.
  async edit(c, duplicate = false, group = '') {
    let d = { name: '', group, host: '', port: '', user: '', password: false }
    if (c) {
      try { d = await request('ssh-details', { id: c.id }) } catch (err) { this.cb.fail(err); return }
    }
    const groups = [['', t('(no group)')], ...this.list.groups.map(g => [g, g]), ['\u0000new', t('New group...')]]
    const title = !c ? t('New connection') : duplicate ? t('Duplicate connection') : t('Edit connection')
    const v = await form(title, [
      { key: 'name', label: t('Name'), value: duplicate ? `${d.name} (2)` : d.name },
      { key: 'group', label: t('Group'), type: 'select', options: groups, value: d.group || '' },
      { key: 'host', label: t('Host'), value: d.host, placeholder: 'server.example.com', hint: t('user@host also works') },
      { key: 'port', label: t('Port'), value: d.port, placeholder: '22' },
      { key: 'user', label: t('User'), value: d.user, placeholder: 'root' },
      { key: 'password', label: t('Password'), type: 'password', placeholder: d.password ? t('saved — leave empty to keep it') : t('none: ssh uses your keys') },
    ], { ok: t('Save') })
    if (!v) return
    if (v.group === '\u0000new') {
      v.group = (await prompt(t('New group'), '', t('Name'))) || ''
    }
    const params = { ...v }
    if (c && !duplicate) params.id = c.id
    if (c && duplicate) params.keep_from = c.id
    try {
      await request('ssh-save', { params })
      await this.load()
    } catch (err) { this.cb.fail(err) }
  }
}
