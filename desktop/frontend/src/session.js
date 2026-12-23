import { App, on } from './bridge.js'

// The session as the window sees it: tend's snapshot — spaces, their tabs,
// every pane and what its agent is doing — read again whenever the server
// says something changed. Which space and tab are shown is the window's own,
// as it is each of tend's clients': looking at a space here moves nobody
// else's view.

// call asks the session's server something (desktopbridge.go passes it on).
export async function call(method, params) {
  // Never null: Wails cannot pass a null to a Go any.
  const raw = await App.Call(method, params ?? {})
  return typeof raw === 'string' ? JSON.parse(raw) : raw
}

// What a pane is for, by the name tend gives it (internal/explorer/code.go,
// cmd/tend/tui_files.go): the window has its own files, editor and log, so
// tend's panes for those are not shown; the terminals go to the bottom and
// everything else — agents, shells — is the work, on the right.
export function roleOf(pane) {
  const title = pane?.title || ''
  if (title === 'files') return 'files'
  if (title === 'code' || title.startsWith('code · ') || title.startsWith('code ✎')) return 'code'
  if (title === 'terminal') return 'terminal'
  if (title === 'log' || title.endsWith('· log')) return 'log'
  return 'main'
}

// normalize gives every list in the snapshot a value. Go sends an empty
// slice as null, and a space with no tab here — an ssh space, whose panes
// are on the other machine — came as "tabs": null: the first loop over it
// threw, and the window drew nothing of the session at all.
function normalize(snap) {
  snap ||= {}
  snap.workspaces ||= []
  snap.panes ||= []
  for (const ws of snap.workspaces) {
    ws.tabs ||= []
    for (const tab of ws.tabs) tab.panes ||= []
  }
  return snap
}

export const baseName = (p) => (p || '').replace(/\/+$/, '').split('/').pop() || p

export class Session {
  constructor() {
    this.snap = null
    this.listeners = new Set()
    this.pending = null
    this.workspace = Number(localStorage.getItem('tend.ws.workspace')) || 0
    // The tab shown in each space, by the window: tend's active tab is the
    // last any client chose.
    this.tabs = JSON.parse(localStorage.getItem('tend.ws.tabs') || '{}')
    on('bridge', (raw) => {
      const ev = JSON.parse(raw)
      if (ev.type === 'tend') this.onEvent(ev.event)
    })
  }

  onChange(fn) { this.listeners.add(fn); return () => this.listeners.delete(fn) }
  emit(why) { for (const fn of this.listeners) fn(why) }

  // refresh reads the snapshot again, once for a burst of events.
  //
  // Two reads can be in flight — one asked for while another was on its
  // way — and their answers may come back in either order. An older answer
  // arriving last put the session back as it was: a connection just opened
  // read as not open until something else happened, which in a quiet
  // session was never.
  refresh() {
    this.pending ??= new Promise((done) => setTimeout(async () => {
      this.pending = null
      const seq = this.asked = (this.asked || 0) + 1
      try {
        const snap = normalize(await call('session.snapshot'))
        if (seq < (this.applied || 0)) { done(); return }
        this.applied = seq
        this.snap = snap
        this.settle()
        this.emit('snapshot')
      } catch { /* the bridge says when the session is gone */ }
      done()
    }, 30))
    return this.pending
  }

  onEvent(ev) {
    switch (ev.kind) {
      case 'pane-state': {
        // Applied at once, for the dot beside the agent: the snapshot that
        // follows says the same.
        const p = this.pane(ev.pane)
        if (p) { p.state = ev.state; if (ev.agent) p.agent = ev.agent; this.emit('state') }
        this.refresh()
        break
      }
      case 'pane-clipboard':
        if (ev.data) { try { App.Copy(new TextDecoder().decode(Uint8Array.from(atob(ev.data), c => c.charCodeAt(0)))) } catch { } }
        break
      case 'notify':
        this.emit({ notify: ev })
        break
      case 'pane-exited':
        this.emit({ exited: ev.pane })
        this.refresh()
        break
      default:
        this.refresh()
    }
  }

  // settle keeps what is shown on something that exists: a space closed
  // elsewhere, a tab gone.
  settle() {
    const spaces = this.snap?.workspaces || []
    if (!spaces.some(w => w.id === this.workspace)) {
      this.workspace = this.snap?.active_workspace || spaces[0]?.id || 0
    }
    const ws = this.space()
    if (ws && !ws.tabs.some(t => t.id === this.tabs[ws.id])) {
      this.tabs[ws.id] = ws.active_tab || ws.tabs[0]?.id || 0
    }
    this.save()
  }

  save() {
    localStorage.setItem('tend.ws.workspace', this.workspace)
    localStorage.setItem('tend.ws.tabs', JSON.stringify(this.tabs))
  }

  spaces() { return this.snap?.workspaces || [] }
  space(id = this.workspace) { return this.spaces().find(w => w.id === id) }
  pane(id) { return this.snap?.panes?.find(p => p.id === id) }

  tab(ws = this.space()) {
    if (!ws) return null
    return ws.tabs.find(t => t.id === this.tabs[ws.id]) || ws.tabs[0] || null
  }

  show(workspace, tab) {
    this.workspace = workspace
    if (tab) this.tabs[workspace] = tab
    this.settle()
    this.emit('view')
  }

  // panesOf sorts a tab's panes by what they are for.
  panesOf(tab = this.tab()) {
    const out = { main: [], terminal: [], log: [], files: [], code: [] }
    for (const id of tab?.panes || []) {
      const p = this.pane(id)
      if (p) out[roleOf(p)].push(p)
    }
    return out
  }

  // agentsOf is what the agents of a space are doing, the busiest first:
  // the dot beside a space in the list.
  stateOf(ws) {
    const rank = { blocked: 4, working: 3, done: 2, idle: 1 }
    let best = ''
    for (const tab of ws.tabs) {
      for (const id of tab.panes) {
        const p = this.pane(id)
        if (!p?.agent) continue
        const s = p.done ? 'done' : p.state
        if ((rank[s] || 0) > (rank[best] || 0)) best = s
      }
    }
    return best
  }

  // dirOf is the folder a space is about: its own, or where its work is.
  // The agent's folder comes first, as tend's files panel follows the pane
  // beside it: a space's own folder is where it was made, and the owner's
  // spaces were made in a folder since gone, with their agents at work in
  // projects elsewhere — the tree showed an empty folder that was not the
  // project.
  dirOf(ws = this.space()) {
    if (!ws) return ''
    const { main, terminal } = this.panesOf(this.tab(ws))
    const agent = main.find(p => p.agent)
    return agent?.dir || main[0]?.dir || ws.dir || terminal[0]?.dir || ''
  }

  nameOf(ws) { return ws.name || baseName(ws.dir) || `space ${ws.id}` }
}
