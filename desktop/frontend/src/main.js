import './style.css'
import { App, on, request } from './bridge.js'
import { setLanguage, t, applyStatic, language } from './i18n.js'
import { $, el, splitter, toast } from './ui.js'
import { icons } from './icons.js'
import { Session, call, baseName } from './session.js'
import { PaneTerm, zoom } from './paneterm.js'
import { Files } from './files.js'
import { RemoteFiles } from './remotefiles.js'
import { startSpell, onSpellState, onSpellCount } from './spell.js'
import { reportErrors, selfTest } from './selftest.js'

reportErrors()

// The window, laid out as VS Code is: the spaces and the files on the left,
// the editor in the middle, the agent on the right, the terminals at the
// bottom of the middle. Each of tend's panes the window shows is a terminal
// of its own (paneterm.js), placed by the window: the layout is the
// window's, the session is tend's. The window drew tend's whole client at
// first, with the editor laid over the code pane, and the two layouts never
// quite agreed — switching spaces blanked the agent and swapped its place
// with the code's.

const platform = await App.Platform().catch(() => 'darwin')
document.body.classList.add(platform === 'darwin' ? 'mac' : platform)
setLanguage(localStorage.getItem('tend.lang') || (navigator.language?.startsWith('pt') ? 'pt-BR' : 'en'))

const workbench = $('#workbench')
const inspector = $('#inspector')

// --- what is shown, the window's own and remembered ----------------------------

// The window's own choices are kept under tend.ws.*: the window of the
// first layout kept others under the same names with other meanings — its
// tend.agent hid the agent's column — and an update read them as these.
const shown = {
  sidebar: localStorage.getItem('tend.ws.sidebar') !== '0',
  panel: localStorage.getItem('tend.ws.panel') !== '0',
  agent: localStorage.getItem('tend.ws.agent') !== '0',
  spaces: localStorage.getItem('tend.ws.spacesView') !== '0',
  files: localStorage.getItem('tend.ws.filesView') !== '0',
}
// The list on top of the side bar is the spaces or the ssh connections, as
// in tend's terminal, where the SSH list takes the spaces list's place
// (cmd/tend/tui_ssh.go); the files stay under either.
let top = localStorage.getItem('tend.ws.top') === 'ssh' ? 'ssh' : 'spaces'
function setTop(view) { top = view; localStorage.setItem('tend.ws.top', view) }
function setShown(key, on) {
  shown[key] = on
  localStorage.setItem({ sidebar: 'tend.ws.sidebar', panel: 'tend.ws.panel', agent: 'tend.ws.agent', spaces: 'tend.ws.spacesView', files: 'tend.ws.filesView' }[key], on ? '1' : '0')
  layout()
}
// Which of a tab's main panes is on the right, and which terminal at the
// bottom: the window's, per tab.
const chosen = { main: {}, bottom: {} }

$('#btn-sidebar').innerHTML = icons.sidebar + '<span></span>'
$('#btn-terminal').innerHTML = icons.panel + '<span></span>'
$('#btn-agent').innerHTML = icons.agent + '<span></span>'
$('#btn-inspector').innerHTML = icons.inspector + '<span></span>'
$('#btn-new-terminal').innerHTML = '<b class="plus">+</b>'
function labels() {
  $('#btn-sidebar span').textContent = t('Files')
  $('#btn-terminal span').textContent = t('Terminal')
  $('#btn-agent span').textContent = t('Agent')
  $('#btn-inspector span').textContent = t('Inspector')
  $('#btn-new-terminal').title = t('New terminal')
  applyStatic()
}
labels()

// --- the activity bar and the side bar -------------------------------------------

const activity = $('#activity')
function drawActivity() {
  const topOn = (view) => shown.sidebar && shown.spaces && top === view
  activity.replaceChildren(
    el('button', { class: 'act' + (topOn('spaces') ? ' on' : ''), title: t('Spaces'), html: icons.spaces, onclick: () => toggleView('spaces') }),
    el('button', { class: 'act' + (topOn('ssh') ? ' on' : ''), title: t('SSH'), html: icons.ssh, onclick: () => toggleView('ssh') }),
    el('button', { class: 'act' + (shown.sidebar && shown.files ? ' on' : ''), title: t('Files'), html: icons.files, onclick: () => toggleView('files') }),
  )
}
// toggleView shows a view of the side bar, or puts it away when it is the
// one in front; the side bar goes when it has none. Spaces and SSH are the
// same place on top: choosing one puts the other away.
function toggleView(view) {
  if (view === 'spaces' || view === 'ssh') {
    const front = shown.sidebar && shown.spaces && top === view
    setTop(view)
    if (view === 'ssh') loadSSH()
    if (!shown.sidebar) { shown.spaces = true; setShown('sidebar', true); return }
    setShown('spaces', !front)
  } else {
    if (!shown.sidebar) { shown.files = true; setShown('sidebar', true); return }
    setShown('files', !shown.files)
  }
  if (!shown.spaces && !shown.files) setShown('sidebar', false)
}

// fail says what went wrong, to the person and to the window's log, where a
// check run from a terminal reads it.
function fail(err) {
  toast(String(err), 'error')
  App.Log('error: ' + (err?.stack || err))
}

const session = new Session()

const files = new Files($('#files'), { onOpen: (path) => openFile(path) })
$('#spaces-tools').append(
  el('button', { class: 'tool', title: t('New space'), html: icons.plus, onclick: () => chooseNewSpace() }),
)
const remote = new RemoteFiles($('#rfiles'), {
  status: (text, kind = '') => {
    const sub = $('#files-sub')
    sub.textContent = text
    sub.title = text
    sub.className = 'files-sub' + (kind ? ' ' + kind : '')
  },
})
const uploadButton = el('button', { class: 'tool', title: t('Send files to the folder picked'), html: icons.upload, onclick: () => remote.upload() })
$('#files-tools').append(
  uploadButton,
  el('button', { class: 'tool', title: t('Refresh'), html: icons.refresh, onclick: () => (isSSH(session.space()) ? remote.refresh() : files.refresh()) }),
  el('button', { class: 'tool', title: t('Collapse all'), html: icons.collapse, onclick: () => files.collapseAll() }),
)

function drawSpaces() {
  const host = $('#spaces')
  const rows = []
  let group = null
  // The connections' spaces are reached from the SSH list, as in tend's
  // terminal (spaceRowsFrom): the spaces list is the work's.
  const spaces = session.spaces().filter(ws => !isSSH(ws)).sort((a, b) => (a.group || '').localeCompare(b.group || ''))
  for (const ws of spaces) {
    if ((ws.group || '') !== group) {
      group = ws.group || ''
      if (group) rows.push(el('div', { class: 'space-group' }, group))
    }
    const state = session.stateOf(ws)
    rows.push(el('div', {
      class: 'space-row' + (ws.id === session.workspace ? ' selected' : '') + (group ? ' grouped' : ''),
      title: session.dirOf(ws),
      onclick: () => session.show(ws.id),
    },
    el('span', { class: 'state-dot ' + (state || 'none'), title: state ? t(state) : '' }),
    el('span', { class: 'space-name' }, session.nameOf(ws)),
    // The project the agent is in, as tend's list shows each space's
    // agent under it: "space 5" alone did not say which project it was.
    el('span', { class: 'space-project' }, baseName(session.dirOf(ws))),
    ws.branch ? el('span', { class: 'space-branch' }, '⎇ ' + ws.branch) : null))
  }
  if (!rows.length) rows.push(el('div', { class: 'files-empty' }, t('No spaces yet')))
  host.replaceChildren(...rows)
}

// --- the ssh connections: tend's own list, opened from here ---------------------

const SSH_GROUP = 'ssh'
const isSSH = (ws) => ws?.group === SSH_GROUP
let sshList = { connections: [], groups: [] }
let picked = ''

async function loadSSH() {
  try { sshList = await request('ssh') } catch (err) { fail(err) }
  // render, not drawSSH alone: an ssh space shown finds its connection, and
  // its files, in this list.
  render()
}

// openOf is where a connection is open: the pane named after it, or the
// space it was opened in, as tend's sshOpenLocked finds it.
function openOf(c) {
  for (const ws of session.spaces()) {
    for (const tab of ws.tabs) {
      for (const id of tab.panes) {
        const p = session.pane(id)
        if (p?.named && p.title === c.name) return { ws, pane: p }
      }
    }
  }
  const ws = session.spaces().find(w => isSSH(w) && w.name === c.name && w.tabs[0]?.panes.length)
  return ws ? { ws, pane: session.pane(ws.tabs[0].panes[0]) } : null
}

function drawSSH() {
  const host = $('#ssh')
  if (!host || $('#ssh-view').hidden) return
  const rows = []
  const byGroup = new Map([['', []], ...sshList.groups.map(g => [g, []])])
  for (const c of sshList.connections) (byGroup.get(c.group || '') || byGroup.set(c.group, []).get(c.group)).push(c)
  const known = new Set()
  for (const [group, list] of byGroup) {
    if (group) rows.push(el('div', { class: 'space-group' }, group))
    for (const c of list) {
      const open = openOf(c)
      if (open) known.add(open.ws.id)
      rows.push(el('div', {
        class: 'space-row ssh-row' + (group ? ' grouped' : '') + (open && open.ws.id === session.workspace ? ' selected' : '') + (picked === c.id ? ' picked' : ''),
        // Who and where a connection logs in is not written in the list:
        // the window is shown to others, and those are the server's keys.
        title: open ? '' : t('click again to connect'),
        onclick: () => {
          if (open) { session.show(open.ws.id); return }
          // Only a click on the connection already picked connects, as in
          // the terminal: a single click, easily made by mistake, logs in
          // nowhere.
          if (picked !== c.id) { picked = c.id; drawSSH(); return }
          picked = ''
          connectSSH(c)
        },
      },
      el('span', { class: 'state-dot ' + (open ? 'idle' : 'none'), title: open ? t('connected') : '' }),
      el('span', { class: 'space-name' }, c.name)))
    }
  }
  // Spaces of the ssh group no saved connection names: opened by hand, or
  // left empty by a connection that ended.
  // An empty one named after a connection is that connection's, ended: it
  // is the connection's row already, and listing it again read as a second
  // SENDEXPRESS.
  const others = session.spaces().filter(ws => isSSH(ws) && !known.has(ws.id) &&
    !(ws.tabs.length === 0 && sshList.connections.some(c => c.name === ws.name)))
  if (others.length) {
    rows.push(el('div', { class: 'space-group' }, t('Other ssh spaces')))
    for (const ws of others) {
      rows.push(el('div', {
        class: 'space-row grouped' + (ws.id === session.workspace ? ' selected' : ''),
        onclick: () => session.show(ws.id),
      },
      el('span', { class: 'state-dot ' + (ws.tabs.length ? 'idle' : 'none') }),
      el('span', { class: 'space-name' }, session.nameOf(ws)),
      el('button', { class: 'tool', title: t('Close space'), html: icons.close, onclick: (e) => { e.stopPropagation(); closeSpace(ws.id) } })))
    }
  }
  if (!rows.length) rows.push(el('div', { class: 'files-empty' }, t('No saved connections. Add one in tend in the terminal (the SSH list).')))
  host.replaceChildren(...rows)
}

// closeSpace closes a space; one already gone — closed by a click before,
// or by tend when its connection ended — is what was asked, not an error.
const closing = new Set()
async function closeSpace(id) {
  if (closing.has(id)) return
  closing.add(id)
  try {
    await call('workspace.close', { workspace: id })
  } catch (err) {
    if (!/no such workspace/.test(String(err))) fail(err)
  } finally {
    closing.delete(id)
    session.refresh()
  }
}

// sshOf is the saved connection an ssh space is, by the pane named after
// it or by the space's name.
function sshOf(ws) {
  return sshList.connections.find(c => openOf(c)?.ws.id === ws?.id) || sshList.connections.find(c => c.name === ws?.name) || null
}

// connectSSH opens a connection in a space of its own, named after it and
// kept in the ssh group, as tend's connectSSH does.
async function connectSSH(c) {
  try {
    const { name, command } = await request('ssh-command', { id: c.id })
    const ws = await call('workspace.new', { name, dir: '' })
    try {
      await call('workspace.group', { workspace: ws.workspace, group: SSH_GROUP })
      const r = await call('tab.new', { workspace: ws.workspace, name, pane: { command, title: name } })
      // Named after the connection, which ssh's own title then does not
      // replace: it is how the list finds the connection open.
      await call('pane.rename', { pane: r.pane, name })
    } catch (err) {
      await call('workspace.close', { workspace: ws.workspace }).catch(() => {})
      throw err
    }
    await session.refresh()
    session.show(ws.workspace)
  } catch (err) { fail(err) }
}

// --- the panes: the agent on the right, the terminals at the bottom -----------

const terms = new Map() // pane id → PaneTerm
let subscribed = ''

// The pane typed in is the focused one, for tend as for its programs: an
// agent that finishes in the pane being looked at is not "done" for
// anybody (internal/server, pane.focus).
let focused = 0
function focusPane(pane) {
  if (pane === focused) return
  call('pane.focus', { pane, lost: focused || undefined }).catch(() => {})
  focused = pane
}

function termFor(pane) {
  let pt = terms.get(pane)
  if (!pt) {
    pt = new PaneTerm(pane, {
      onFocus: (p) => focusPane(p.pane),
    })
    terms.set(pane, pt)
  }
  return pt
}

on('panes', (screens) => {
  for (const [id, b64] of Object.entries(screens)) terms.get(Number(id))?.write(b64)
})

const stateWords = { working: 'working', blocked: 'waiting for you', idle: 'idle', done: 'done', unknown: '' }
function stateOf(p) { return p?.agent ? (p.done ? 'done' : p.state || 'unknown') : '' }

function labelOf(p) {
  if (!p) return ''
  if (p.agent) return p.display || p.agent
  return (p.title && p.title !== 'terminal' ? p.title : '') || baseName(p.dir) || `${t('pane')} ${p.id}`
}

function drawAgent(tab, panes) {
  const head = $('#agent-head'), body = $('#agent-body')
  const ws = session.space()
  const mains = panes.main
  let pick = mains.find(p => p.id === chosen.main[tab?.id]) || mains.find(p => p.agent) || mains[0]
  const chips = []
  if (ws && ws.tabs.length > 1) {
    chips.push(el('div', { class: 'tab-chips' }, ...ws.tabs.map((tb, i) => el('button', {
      class: 'chip' + (tb.id === tab?.id ? ' on' : ''),
      onclick: () => session.show(ws.id, tb.id),
    }, tb.name || `${t('tab')} ${i + 1}`))))
  }
  const state = stateOf(pick)
  head.replaceChildren(
    el('div', { class: 'agent-title' },
      el('span', { class: 'state-dot ' + (state || 'none') }),
      el('span', { class: 'agent-name' }, labelOf(pick) || t('Agent')),
      state ? el('span', { class: 'agent-state ' + state }, t(stateWords[state] || state)) : null,
      mains.length > 1 ? el('span', { class: 'grow' }) : null,
      ...(mains.length > 1 ? mains.map(p => el('button', {
        class: 'chip small' + (p === pick ? ' on' : ''),
        onclick: () => { chosen.main[tab.id] = p.id; render() },
      }, labelOf(p))) : [])),
    ...chips)
  $('#agent-empty').hidden = !!pick
  // An ssh space's panes are on the other machine: tend's terminal shows
  // them, the window not yet.
  $('#agent-empty').textContent = ws && !ws.tabs.length
    ? t('This space is on another machine, over ssh: open it in tend in the terminal.')
    : t('Nothing runs in this tab.')
  return pick
}

function drawPanel(tab, panes) {
  const bottom = [...panes.terminal, ...panes.log]
  let pick = bottom.find(p => p.id === chosen.bottom[tab?.id]) || bottom[0]
  const n = { terminal: 0 }
  const tabsEl = $('#panel-tabs')
  tabsEl.replaceChildren(
    ...bottom.map(p => {
      const log = panes.log.includes(p)
      const name = log ? t('Log') : `${t('Terminal')} ${++n.terminal}`
      return el('div', {
        class: 'ptab' + (p === pick ? ' active' : ''),
        onclick: () => { chosen.bottom[tab.id] = p.id; render(); termFor(p.id).focus() },
      },
      el('span', { html: log ? icons.file : icons.terminal }),
      el('span', {}, name),
      el('span', { class: 'x', title: t('Close'), html: icons.close, onclick: (e) => { e.stopPropagation(); closePane(p.id) } }))
    }),
    el('span', { class: 'grow' }),
    el('button', { class: 'tool', title: t('New terminal'), html: icons.plus, onclick: () => newTerminal() }),
    el('button', { class: 'tool', title: t('Hide'), html: icons.close, onclick: () => setShown('panel', false) }),
  )
  $('#panel-empty').hidden = !!pick
  $('#panel-empty').textContent = t('No terminal in this tab. + opens one.')
  return pick
}

// render puts what the session has where the window shows it, and asks tend
// for the screens of the panes in view and no others.
function render() {
  drawActivity()
  drawSpaces()
  drawSSH()
  const ws = session.space()
  const tab = session.tab(ws)
  const panes = session.panesOf(tab)
  const main = drawAgent(tab, panes)
  const bottom = drawPanel(tab, panes)

  const visible = []
  if (shown.agent && main) visible.push([main, $('#agent-body')])
  if (shown.panel && bottom) visible.push([bottom, $('#panel-body')])
  const ids = new Set(visible.map(([p]) => p.id))
  for (const [id, pt] of terms) {
    if (!session.pane(id)) { pt.dispose(); terms.delete(id); continue }
    if (!ids.has(id)) pt.hide()
  }
  for (const [p, parent] of visible) {
    const pt = termFor(p.id)
    pt.setInfo(p)
    pt.mount(parent)
  }
  const want = [...ids].sort((a, b) => a - b).join(',')
  if (want !== subscribed) {
    subscribed = want
    call('pane.subscribe', { panes: [...ids] }).catch(() => { subscribed = '' })
  }

  // Whose files these are, said in the heading: the tree follows the space
  // shown, and a tree with only a folder's name did not say which space.
  // An ssh space's files are the other machine's, through its connection.
  const ssh = isSSH(ws)
  $('#files').hidden = ssh
  $('#rfiles').hidden = !ssh
  uploadButton.hidden = !ssh
  $('#files-title').textContent = (ws ? `${t('Files')} · ${session.nameOf(ws)}` : t('Files')).toUpperCase()
  if (ssh) {
    remote.show(sshOf(ws))
  } else {
    const dir = session.dirOf(ws)
    files.show(dir)
    $('#files-sub').textContent = dir
    $('#files-sub').title = dir
    $('#files-sub').className = 'files-sub'
  }
  $('#title-text').textContent = ws ? `${session.nameOf(ws)} — ${session.dirOf(ws)}` : ''
  $('#st-branch').textContent = ws?.branch ? '⎇ ' + ws.branch : ''
  const st = stateOf(main)
  $('#st-agent').textContent = main?.agent ? `${labelOf(main)} · ${t(stateWords[st] || st)}` : ''
  $('#st-agent').className = 'st-agent ' + st
}

function layout() {
  workbench.classList.toggle('no-sidebar', !shown.sidebar)
  workbench.classList.toggle('no-panel', !shown.panel)
  workbench.classList.toggle('no-agent', !shown.agent)
  $('#spaces-view').hidden = !(shown.spaces && top === 'spaces')
  $('#ssh-view').hidden = !(shown.spaces && top === 'ssh')
  $('#files-view').hidden = !shown.files
  $('#sidebar').classList.toggle('top-only', shown.spaces && !shown.files)
  $('#sidebar').classList.toggle('files-only', !shown.spaces && shown.files)
  $('#btn-sidebar').classList.toggle('on', shown.sidebar)
  $('#btn-terminal').classList.toggle('on', shown.panel)
  $('#btn-agent').classList.toggle('on', shown.agent)
  render()
  requestAnimationFrame(() => { for (const pt of terms.values()) pt.resize(); editor?.layout() })
}

// mainOf is the pane new terminals start beside: the agent's, where the
// work is.
function mainOf() {
  const panes = session.panesOf()
  return panes.main.find(p => p.agent) || panes.main[0] || panes.terminal[0] || panes.log[0]
}

async function newTerminal() {
  const target = mainOf()
  if (!target) { toast(t('No pane in this tab to open a terminal beside.'), 'error'); return }
  try {
    const r = await call('pane.split', { target: target.id, direction: 'rows', pane: { title: 'terminal', dir_of: target.id } })
    // Named, so a shell that titles its terminal does not rename it out of
    // being one.
    await call('pane.rename', { pane: r.pane, name: 'terminal' })
    chosen.bottom[session.tab()?.id] = r.pane
    if (!shown.panel) setShown('panel', true)
    await session.refresh()
    termFor(r.pane).focus()
  } catch (err) { fail(err) }
}

// newSpace makes a space with a shell in it, in a folder, as tend's own
// "new space" does (cmd/tend/tui_nav.go newWorkspaceRunning): a first tab
// that does not start takes the space with it.
async function newSpace(dir = '') {
  const n = session.spaces().length + 1
  try {
    const ws = await call('workspace.new', { name: dir ? baseName(dir) : `space ${n}`, dir })
    try {
      await call('tab.new', { workspace: ws.workspace, name: 'tab 1', pane: { dir } })
    } catch (err) {
      await call('workspace.close', { workspace: ws.workspace }).catch(() => {})
      throw err
    }
    await session.refresh()
    session.show(ws.workspace)
  } catch (err) { fail(err) }
}

async function chooseNewSpace() {
  const dir = await App.ChooseFolder().catch(() => '')
  if (dir) newSpace(dir)
}

async function closePane(id) {
  try { await call('pane.close', { pane: id }) } catch (err) { fail(err) }
}

session.onChange((why) => {
  if (why?.notify) { toast([why.notify.title, why.notify.body].filter(Boolean).join(' — ')); return }
  render()
})

// --- the editor, loaded on first use: Monaco is most of the page's weight ----

let editor = null
let editorLoading = null
async function getEditor() {
  if (editor) return editor
  editorLoading ??= import('./editor.js').then(({ Editor }) => {
    editor = new Editor({
      onShow: () => {},
      onStatus: ({ pos, lang, enc }) => {
        $('#st-pos').textContent = pos
        $('#st-lang').textContent = lang
        $('#st-enc').textContent = enc
      },
    })
    startSpell()
    return editor
  })
  return editorLoading
}

async function openFile(path, opts = {}) {
  const ed = await getEditor()
  await ed.open(path, opts)
}

// What an agent changed opens by itself, behind the file being read. A
// files panel of tend's in the session hands it to the window
// (desktopbridge.go serveDesktop).
on('bridge', async (raw) => {
  const ev = JSON.parse(raw)
  if (ev.type === 'open' && ev.changed) {
    const ed = await getEditor()
    await ed.open(ev.path, { line: ev.line, background: !!ed.active, changed: true })
    files.refresh()
  }
  if (ev.type === 'lost') showOverlay('lost')
  if (ev.type === 'reconnected') { hideOverlay(); subscribed = ''; session.refresh() }
})

// --- the inspector, at the bottom of the window --------------------------------

function showInspector(on) {
  inspector.hidden = !on
  $('#split-inspector').hidden = !on
  $('#btn-inspector').classList.toggle('on', on)
  localStorage.setItem('tend.inspector', on ? '1' : '')
  if (on) getInspector()
  requestAnimationFrame(() => { for (const pt of terms.values()) pt.resize(); editor?.layout() })
}

let insp = null
async function getInspector() {
  if (insp) return insp
  const { Inspector } = await import('./inspector.js')
  insp = new Inspector(inspector, {
    openSource: async ({ url, line }) => {
      if (url.startsWith('file://')) openFile(decodeURI(url.slice(7)), { line })
    },
  })
  return insp
}

// --- the title bar's buttons: each opens its part and closes it ---------------

$('#btn-sidebar').onclick = () => setShown('sidebar', !shown.sidebar)
$('#btn-terminal').onclick = () => {
  const open = !shown.panel
  setShown('panel', open)
  // Opened with no terminal in the tab, it opens one, as VS Code's does.
  if (open && !session.panesOf().terminal.length) newTerminal()
}
$('#btn-new-terminal').onclick = () => newTerminal()
$('#btn-agent').onclick = () => setShown('agent', !shown.agent)
$('#btn-inspector').onclick = () => showInspector(inspector.hidden)

// A pane has one size, and tend's terminal client, open on the same session,
// sizes it to its own layout. Coming back to the window gives the panes it
// shows the window's sizes again.
window.addEventListener('focus', () => {
  for (const pt of terms.values()) { pt.cols = 0; pt.resize() }
  if (focused) call('pane.focus', { pane: focused, window: true }).catch(() => {})
})
window.addEventListener('blur', () => {
  if (focused) call('pane.focus', { pane: focused, window: false }).catch(() => {})
})

const resizeAll = () => { for (const pt of terms.values()) pt.resize(); editor?.layout() }
// The divider between the list on top and the files moves the list's
// height, for whichever of the spaces or ssh is on top.
{
  const side = $('#sidebar')
  const setTopHeight = (h) => { for (const v of [$('#spaces-view'), $('#ssh-view')]) v.style.flex = `0 0 ${h}px` }
  const saved = Number(localStorage.getItem('tend.ws.topHeight'))
  if (saved > 0) setTopHeight(saved)
  const bar = $('#split-files')
  bar.addEventListener('pointerdown', (e) => {
    e.preventDefault()
    // A pointer the page does not know (one a check made up) cannot be
    // captured; the drag still works without.
    try { bar.setPointerCapture(e.pointerId) } catch { }
    bar.classList.add('drag')
    const top0 = side.getBoundingClientRect().top
    let h = 0
    const move = (ev) => {
      h = Math.round(Math.max(60, Math.min(side.clientHeight - 90, ev.clientY - top0)))
      setTopHeight(h)
    }
    const up = () => {
      bar.classList.remove('drag')
      bar.removeEventListener('pointermove', move)
      bar.removeEventListener('pointerup', up)
      if (h) localStorage.setItem('tend.ws.topHeight', h)
    }
    bar.addEventListener('pointermove', move)
    bar.addEventListener('pointerup', up)
  })
}
splitter($('#split-side'), $('#sidebar'), { axis: 'x', key: 'tend.ws.sideWidth', min: 160, onMove: resizeAll })
splitter($('#split-agent'), $('#agent-pane'), { axis: 'x', key: 'tend.ws.agentWidth', min: 260, invert: true, onMove: resizeAll })
splitter($('#split-panel'), $('#panel'), { axis: 'y', key: 'tend.ws.panelHeight', min: 80, invert: true, onMove: resizeAll })
splitter($('#split-inspector'), inspector, { axis: 'y', key: 'tend.inspectorHeight', min: 120, invert: true, onMove: resizeAll })

// --- the menu --------------------------------------------------------------------

on('menu', async (name) => {
  switch (name) {
    case 'terminal': $('#btn-terminal').click(); break
    case 'new-terminal': newTerminal(); break
    case 'editor': (await getEditor()).ed?.focus(); break
    case 'inspector': $('#btn-inspector').click(); break
    case 'zoom-in': case 'zoom-out': case 'zoom-reset': {
      const d = name === 'zoom-in' ? 1 : name === 'zoom-out' ? -1 : 0
      if (document.activeElement?.closest('#editor-pane')) editor?.zoom(d)
      else zoom(d)
      break
    }
    case 'open': {
      try {
        const path = await App.OpenFileDialog()
        if (path) openFile(path)
      } catch (err) { fail(err) }
      break
    }
    case 'save': editor?.save(); break
    case 'close-tab': if (document.activeElement?.closest('#editor-pane') || !document.activeElement?.closest('.paneterm')) editor?.close(); break
  }
})

// --- connection --------------------------------------------------------------------

const overlay = $('#session-overlay')
let connected = false
function drawConnection() {
  $('#st-conn').className = 'dot ' + (connected ? 'ok' : 'bad')
  $('#st-session').textContent = connected ? `${t('session')} default · ${t('connected')}` : t('disconnected')
}
function showOverlay(kind, info) {
  connected = false
  drawConnection()
  overlay.hidden = false
  if (kind === 'lost') {
    $('#overlay-title').textContent = t('Reconnecting…')
    $('#overlay-text').textContent = t('tend\'s server went away for a moment — an update, most likely. The window comes back by itself.')
    $('#overlay-retry').hidden = true
    return
  }
  $('#overlay-retry').hidden = false
  if (kind === 'exit') {
    $('#overlay-title').textContent = t('The session ended')
    $('#overlay-text').textContent = (stderr.trim() ? stderr.trim() + '\n\n' : '') + t('The window lost the session. It goes on in its server: reopen it here.')
    $('#overlay-retry').textContent = t('Reopen')
  } else {
    $('#overlay-title').textContent = t('tend could not start')
    $('#overlay-text').textContent = String(info).replace(/^Error: /, '')
    $('#overlay-retry').textContent = t('Try again')
  }
}
function hideOverlay() { overlay.hidden = true; connected = true; drawConnection() }

let stderr = ''
on('bridge-stderr', (line) => { stderr = (stderr + line + '\n').slice(-4000) })
on('exit', () => showOverlay('exit'))

async function start() {
  stderr = ''
  subscribed = ''
  try {
    await App.Start('')
    hideOverlay()
    await session.refresh()
    // A session with nothing in it — the first launch — gets a space, as
    // tend's own client gives it one.
    if (session.snap && !session.spaces().length) await newSpace()
  } catch (err) {
    App.Log('start: ' + err)
    showOverlay('error', err)
  }
}
$('#overlay-retry').onclick = () => start()

// --- status bar ------------------------------------------------------------------

onSpellState((s) => {
  $('#st-spell').textContent = s === 'loading' ? `${t('Spelling')}: ${t('loading dictionaries…')}` : s === 'off' ? t('spelling off') : ''
})
onSpellCount((model, n) => {
  if (editor?.active?.model === model) $('#st-spell').textContent = n ? `✎ ${t('Spelling')}: ${n}` : `✓ ${t('Spelling')}`
})

// --- language, from tend's settings ----------------------------------------------

async function readLanguage() {
  try {
    const s = await request('settings')
    if (s.language && s.language !== language()) {
      setLanguage(s.language)
      localStorage.setItem('tend.lang', s.language)
      App.SetLanguage(s.language)
      labels()
      drawConnection()
      insp?.build()
      render()
    }
  } catch { }
}

if (localStorage.getItem('tend.inspector')) showInspector(true)
App.SetLanguage(language())
layout()
await start()
getEditor()
readLanguage()
loadSSH()
App.SelfTestDir().then(dir => dir && selfTest({ session, terms, newTerminal, newSpace, toggleView, sshList: () => sshList, getEditor, getInspector, showInspector, dir }))
setInterval(readLanguage, 15000)
// The tree follows what agents write, read again while the window is in
// front and the files are shown: a tree that has to be told is not trusted.
setInterval(() => { if (document.hasFocus() && shown.sidebar && shown.files) files.refresh() }, 4000)
// A connection saved in tend's terminal shows up in the window's list too.
window.addEventListener('focus', () => { if (shown.sidebar && shown.spaces && top === 'ssh') loadSSH() })
