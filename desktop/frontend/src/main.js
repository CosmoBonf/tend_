import './style.css'
import { App, on, request } from './bridge.js'
import { setLanguage, t, applyStatic, language } from './i18n.js'
import { $, el, splitter, toast, menu, prompt, confirm } from './ui.js'
import { icons } from './icons.js'
import { Session, call, baseName } from './session.js'
import { PaneTerm, zoom } from './paneterm.js'
import { Files } from './files.js'
import { RemoteFiles } from './remotefiles.js'
import { SSHView } from './sshview.js'
import { Transfer } from './transfer.js'
import { TOOLS } from './tools.js'
import { Settings } from './settings.js'
import { applyPalette, themeEditor } from './theme.js'
import { reposOf, accountOf, chosen as chosenRepo, branchText, branchMenu, onGitChange } from './gitstate.js'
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
    el('div', { class: 'act-sep' }),
    // tend's toolbar: each tool a tab of the middle, as its panel is a
    // window of tend's terminal.
    ...TOOLS.map(tool => el('button', {
      class: 'act' + (activeDoc === 'tool:' + tool.id ? ' on' : ''), title: t(tool.title), html: icons[tool.icon], 'data-tool': tool.id,
      onclick: () => openTool(tool.id),
    })),
    // At the foot, where VS Code keeps it: tend's settings screen.
    el('div', { class: 'grow' }),
    el('button', {
      class: 'act' + (activeDoc === 'tool:settings' ? ' on' : ''), title: t('Settings'), html: icons.gear, 'data-tool': 'settings',
      onclick: () => openTool('settings'),
    }),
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
  el('button', { class: 'tool', title: t('New...'), html: icons.plus, onclick: (e) => { const r = e.currentTarget.getBoundingClientRect(); newMenu(r.left, r.bottom) } }),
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

// --- the spaces, in their groups, each with tend's menu ---------------------------

// Folded groups are this window's, as they are each of tend's clients'.
const folded = new Set(JSON.parse(localStorage.getItem('tend.ws.folded') || '[]'))
const saveFolded = () => localStorage.setItem('tend.ws.folded', JSON.stringify([...folded]))
const groupInfo = (name) => (session.snap?.groups || []).find(g => g.name === name) || { name }
const groupNames = () => (session.snap?.groups || []).map(g => g.name).filter(g => g !== SSH_GROUP)

// drawSpaces lists the spaces in the session's order, each group where its
// first space is, as tend's sidebar does (spaceRowsFrom); a group with no
// space yet comes after them all.
function drawSpaces() {
  const host = $('#spaces')
  const rows = []
  const seen = new Set()
  const spaces = session.spaces().filter(ws => !isSSH(ws))
  const emitGroup = (g) => {
    seen.add(g)
    const members = spaces.filter(w => w.group === g)
    const isFolded = folded.has(g)
    const waiting = members.filter(w => session.stateOf(w) === 'blocked').length
    rows.push(el('div', {
      class: 'space-group' + (isFolded ? ' folded' : ''),
      onclick: () => { if (folded.has(g)) folded.delete(g); else folded.add(g); saveFolded(); drawSpaces() },
      oncontextmenu: (e) => { e.preventDefault(); groupMenu(g, e.clientX, e.clientY) },
    },
    el('span', {}, g),
    el('span', { class: 'grow' }),
    waiting ? el('span', { class: 'group-wait', title: t('waiting for you') }, String(waiting)) : null,
    el('button', { class: 'tool row-more', title: t('More'), html: icons.menu, onclick: (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); groupMenu(g, r.left, r.bottom) } })))
    if (!isFolded) for (const w of members) rows.push(spaceRow(w, true))
  }
  for (const ws of spaces) {
    if (!ws.group) { rows.push(spaceRow(ws, false)); continue }
    if (!seen.has(ws.group)) emitGroup(ws.group)
  }
  for (const g of groupNames()) if (!seen.has(g)) emitGroup(g)
  if (!rows.length) rows.push(el('div', { class: 'files-empty' }, t('No spaces yet')))
  host.replaceChildren(...rows)
}

function spaceRow(ws, grouped) {
  const state = session.stateOf(ws)
  return el('div', {
    class: 'space-row' + (ws.id === session.workspace ? ' selected' : '') + (grouped ? ' grouped' : ''),
    title: session.dirOf(ws),
    onclick: () => session.show(ws.id),
    oncontextmenu: (e) => { e.preventDefault(); spaceMenu(ws, e.clientX, e.clientY) },
  },
  el('span', { class: 'state-dot ' + (state || 'none'), title: state ? t(state) : '' }),
  el('span', { class: 'space-name' }, session.nameOf(ws)),
  // The project the agent is in, as tend's list shows each space's
  // agent under it: "space 5" alone did not say which project it was.
  el('span', { class: 'space-project' }, baseName(session.dirOf(ws))),
  ws.branch ? el('span', { class: 'space-branch' }, '⎇ ' + ws.branch) : null,
  el('button', { class: 'tool row-more', title: t('More'), html: icons.menu, onclick: (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); spaceMenu(ws, r.left, r.bottom) } }))
}

// The menus are tend's (internal/ui/menu.go SpaceMenu, GroupMenu, TabMenu,
// AgentMenu), item for item where the window can do the thing.
function spaceMenu(ws, x, y) {
  const groups = groupNames().filter(g => g !== ws.group)
  menu([
    { label: t('New space'), action: () => newSpaceIn(ws.group || '') },
    { label: t('New tab'), action: () => newTab(ws) },
    { label: t('New agent'), sub: agentItems(ws.group || '') },
    '-',
    { label: t('Rename...'), action: () => renameSpace(ws) },
    { label: t('New group...'), action: () => groupSpace(ws, null) },
    { label: t('Move to group'), disabled: !groups.length && !ws.group, sub: [
      ...groups.map(g => ({ label: g, action: () => groupSpace(ws, g) })),
      ws.group ? { label: t('Out of ') + ws.group, action: () => groupSpace(ws, '') } : null,
    ] },
    { label: t('New worktree...'), action: () => newWorktree(ws) },
    { label: t('Open worktree'), sub: worktreeItems(ws) },
    { label: t('Remove worktree'), action: async () => {
      if (!await confirm(t('Remove the worktree?'), `${session.nameOf(ws)}\n\n${t('Its folder is removed, and the space with it. git refuses when there are changes that would be lost.')}`, t('Remove'))) return
      request('worktree', { params: { op: 'remove', workspace: ws.id } }).then(() => session.refresh(), fail)
    } },
    { label: t('Move up'), action: () => moveSpace(ws, -1) },
    { label: t('Move down'), action: () => moveSpace(ws, 1) },
    '-',
    { label: t('Close space'), danger: true, action: async () => {
      if (await confirm(t('Close the space?'), `${session.nameOf(ws)}\n\n${t('What runs in it is stopped.')}`, t('Close space'))) closeSpace(ws.id)
    } },
  ], x, y)
}

// The space's worktrees, as tend's terminal makes them: through the
// server's automation, a branch named for you unless you name it.
async function newWorktree(ws) {
  try {
    const { branch } = await request('worktree', { params: { op: 'name' } })
    const name = await prompt(t('New worktree'), branch, t('Branch'))
    if (!name) return
    toast(t('making ') + name + '…')
    await request('worktree', { params: { op: 'create', workspace: ws.id, branch: name } })
    await session.refresh()
  } catch (err) { fail(err) }
}

// worktreeItems is the submenu of the repository's worktrees, read when
// the menu opens; an open one goes to its space.
function worktreeItems(ws) {
  return async () => {
    const list = await request('worktree', { params: { op: 'list', workspace: ws.id } }).catch(err => { fail(err); return [] })
    if (!list.length) return [{ label: t('No other worktrees'), disabled: true }]
    return list.map(w => ({
      label: (w.branch || baseName(w.path)) + (w.open ? ' · ' + t('open') : ''),
      action: () => request('worktree', { params: { op: 'open', workspace: ws.id, path: w.path } }).then(async (r) => {
        await session.refresh()
        const id = Number(String(r?.workspace?.workspace_id || r?.workspace_id || '').replace(/^w_/, ''))
        if (id) session.show(id)
      }, fail),
    }))
  }
}

function groupMenu(g, x, y) {
  const info = groupInfo(g)
  menu([
    { label: folded.has(g) ? t('Unfold') : t('Fold'), action: () => { if (folded.has(g)) folded.delete(g); else folded.add(g); saveFolded(); drawSpaces() } },
    { label: t('New space here'), action: () => newSpaceIn(g) },
    { label: t('New agent here'), sub: agentItems(g) },
    '-',
    { label: info.dir ? t('Folder: ') + info.dir : t('Set folder...'), action: async () => {
      const dir = await App.ChooseFolder().catch(() => '')
      if (dir) call('group.set_dir', { group: g, dir }).then(() => session.refresh(), fail)
    } },
    info.dir ? { label: t('Clear folder'), action: () => call('group.set_dir', { group: g, dir: '' }).then(() => session.refresh(), fail) } : null,
    { label: t('Rename group...'), action: async () => {
      const name = await prompt(t('Rename group'), g, t('Name'))
      if (name && name !== g) call('group.rename', { group: g, name }).then(() => session.refresh(), fail)
    } },
    { label: t('Delete group'), danger: true, action: async () => {
      if (await confirm(t('Delete the group?'), `${g}\n\n${t('Its spaces are kept, out of any group.')}`, t('Delete group'))) call('group.delete', { group: g }).then(() => session.refresh(), fail)
    } },
  ], x, y)
}

// newMenu is the "+" over the spaces: tend's NewSpaceMenu.
function newMenu(x, y) {
  menu([
    { label: t('New space...'), action: () => chooseNewSpace() },
    { label: t('New agent'), sub: agentItems('') },
    { label: t('New group...'), action: async () => {
      const name = await prompt(t('New group'), '', t('Name'))
      if (name) newSpaceIn(name, true)
    } },
  ], x, y)
}

// agentItems are the installed agents as a submenu, read when it opens:
// one installed since shows without restarting anything.
let agentChoices = null
function agentItems(group) {
  if (!agentChoices) {
    request('agents').then(list => { agentChoices = list }).catch(() => { agentChoices = [] })
    return [{ label: t('looking for the agents installed here…'), disabled: true }]
  }
  if (!agentChoices.length) return [{ label: t('no agent is installed here'), disabled: true }]
  return agentChoices.map(a => ({ label: a.label, action: () => startAgent(group, a) }))
}

async function renameSpace(ws) {
  const name = await prompt(t('Rename space'), ws.name || '', t('Name'))
  if (name && name !== ws.name) call('workspace.rename', { workspace: ws.id, name }).then(() => session.refresh(), fail)
}

// groupSpace puts a space in a group: a new one named here (g null), one
// there is, or none ('').
async function groupSpace(ws, g) {
  if (g === null) g = await prompt(t('New group'), '', t('Name'))
  if (g === null || g === undefined) return
  try { await call('workspace.group', { workspace: ws.id, group: g }); await session.refresh() } catch (err) { fail(err) }
}

async function moveSpace(ws, delta) {
  try { await call('workspace.move', { id: ws.id, delta }); await session.refresh() } catch (err) {
    if (!/nothing to move|already/i.test(String(err))) fail(err)
  }
}

// newSpaceIn makes a space in a group, in the group's folder, or one chosen
// when the group has none, as tend's newWorkspaceRunning does.
async function newSpaceIn(group, ask = false) {
  let dir = groupInfo(group).dir || ''
  if (!dir || ask) dir = (await App.ChooseFolder().catch(() => '')) || dir
  if (!dir && ask) return
  const id = await newSpace(dir, group)
  if (id && group) session.refresh()
}

async function newTab(ws) {
  try {
    const n = ws.tabs.length + 1
    const dirOf = session.panesOf(session.tab(ws)).main.find(p => p.agent) || session.panesOf(session.tab(ws)).main[0]
    const r = await call('tab.new', { workspace: ws.id, name: `tab ${n}`, pane: dirOf ? { dir_of: dirOf.id } : { dir: session.dirOf(ws) } })
    await session.refresh()
    session.show(ws.id, r.tab)
  } catch (err) { fail(err) }
}

// startAgent starts an agent in a space of its own in a group, as tend's
// "new agent here" does (startAgentInGroup): in the group's folder, or
// where the agent in view works.
async function startAgent(group, choice) {
  try {
    const spec = await request('agent-command', { id: choice.arg })
    const dir = groupInfo(group).dir || ''
    const beside = !dir ? session.panesOf().main.find(p => p.agent) || session.panesOf().main[0] : null
    const ws = await call('workspace.new', { name: spec.name, dir })
    try {
      if (group) await call('workspace.group', { workspace: ws.workspace, group })
      await call('tab.new', { workspace: ws.workspace, name: spec.name, pane: { command: spec.command, agent: spec.agent, dir, dir_of: beside?.id } })
    } catch (err) {
      await call('workspace.close', { workspace: ws.workspace }).catch(() => {})
      throw err
    }
    await session.refresh()
    session.show(ws.workspace)
  } catch (err) { fail(err) }
}

// tabMenu and paneMenu are on the agent's head: its tabs, and its panes.
function tabMenu(ws, tab, x, y) {
  menu([
    { label: t('New tab'), action: () => newTab(ws) },
    { label: t('Rename...'), action: async () => {
      const name = await prompt(t('Rename tab'), tab.name || '', t('Name'))
      if (name) call('tab.rename', { tab: tab.id, name }).then(() => session.refresh(), fail)
    } },
    { label: t('Move left'), action: () => call('tab.move', { id: tab.id, delta: -1 }).then(() => session.refresh(), () => {}) },
    { label: t('Move right'), action: () => call('tab.move', { id: tab.id, delta: 1 }).then(() => session.refresh(), () => {}) },
    '-',
    { label: t('Close tab'), danger: true, action: async () => {
      if (await confirm(t('Close the tab?'), tab.name || '', t('Close tab'))) call('tab.close', { tab: tab.id }).then(() => session.refresh(), fail)
    } },
  ], x, y)
}

function paneMenu(p, x, y) {
  menu([
    { label: t('Rename...'), action: async () => {
      const name = await prompt(t('Rename'), p.title || '', t('Name'))
      if (name) call('pane.rename', { pane: p.id, name }).then(() => session.refresh(), fail)
    } },
    { label: t('New terminal beside'), action: () => newTerminal() },
    '-',
    { label: t('Close pane'), danger: true, action: async () => {
      if (await confirm(t('Close the pane?'), labelOf(p), t('Close pane'))) closePane(p.id)
    } },
  ], x, y)
}

// --- the ssh connections: tend's own list, opened in tabs of the middle ---------

const SSH_GROUP = 'ssh'
const isSSH = (ws) => ws?.group === SSH_GROUP

const sshView = new SSHView($('#ssh'), $('#ssh-tools'), {
  connect: (c, again) => connectSSH(c, again),
  openFiles: (c) => openTransfer(c),
  isOpen: (c) => !!openOf(c),
  onChange: () => render(),
  fail: (err) => fail(err),
})
const loadSSH = () => sshView.load()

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
  if ($('#ssh-view').hidden) return
  const known = new Set(sshView.connections().map(c => openOf(c)?.ws.id).filter(Boolean))
  // An empty one named after a connection is that connection's, ended: it
  // is the connection's row already, and listing it again read as a second
  // SENDEXPRESS.
  const others = session.spaces().filter(ws => isSSH(ws) && !known.has(ws.id) &&
    !(ws.tabs.length === 0 && sshView.connections().some(c => c.name === ws.name)))
  sshView.setSpaces({
    others,
    closeSpace,
    // Another ssh space opens as a tab of the middle too.
    showSpace: (id) => {
      const ws = session.space(id)
      const pane = ws && session.pane(ws.tabs[0]?.panes[0])
      if (pane) openDoc({ kind: 'ssh', key: 'ssh:' + pane.id, pane: pane.id, name: session.nameOf(ws) })
      else session.show(id)
    },
    currentSpace: session.workspace,
  })
  sshView.draw()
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
  const list = sshView.connections()
  return list.find(c => openOf(c)?.ws.id === ws?.id) || list.find(c => c.name === ws?.name) || null
}

// connectSSH opens a connection in a tab of the middle. The connection
// lives in a space of its own in the ssh group, as tend's connectSSH keeps
// it — so the terminal's list finds it, and it outlives the window — but
// the window does not go to that space: the agent being worked with stays
// on the right, and ending the connection takes nothing else with it. The
// owner found the window jumping to the connection's space, and back on
// leaving, at odds with the agent's.
async function connectSSH(c, again = false) {
  const open = openOf(c)
  if (open && !again) { openDoc({ kind: 'ssh', key: 'ssh:' + open.pane.id, pane: open.pane.id, name: c.name, conn: c.id }); return }
  try {
    const { name, command } = await request('ssh-command', { id: c.id })
    const ws = await call('workspace.new', { name, dir: '' })
    let r
    try {
      await call('workspace.group', { workspace: ws.workspace, group: SSH_GROUP })
      r = await call('tab.new', { workspace: ws.workspace, name, pane: { command, title: name } })
      // Named after the connection, which ssh's own title then does not
      // replace: it is how the list finds the connection open.
      await call('pane.rename', { pane: r.pane, name })
    } catch (err) {
      await call('workspace.close', { workspace: ws.workspace }).catch(() => {})
      throw err
    }
    await session.refresh()
    openDoc({ kind: 'ssh', key: 'ssh:' + r.pane, pane: r.pane, name, conn: c.id })
    termFor(r.pane).focus()
  } catch (err) { fail(err) }
}

function openTransfer(c) {
  openDoc({ kind: 'files', key: 'files:' + c.id, conn: c.id, name: c.name })
}

// --- tend's tools, each a tab of the middle -------------------------------------

const toolViews = new Map() // key → the tool's view
// The settings are a tab as the tools are, kept out of the toolbar's list:
// they are not one of tend's tools but its settings screen.
const allTools = [...TOOLS, { id: 'settings', icon: 'gear', title: 'Settings', make: Settings }]

function openTool(id) {
  const key = 'tool:' + id
  // Choosing a tool asks it anew, as a panel reopened does.
  toolViews.get(key)?.reload()
  openDoc({ kind: 'tool', key, tool: id })
}

// toolDeps are what the tools ask of the window: the space shown, its
// agent, and how to open a pane or a file.
const toolDeps = {
  agentPane() {
    const ws = session.space()
    if (!ws) return null
    const tab = session.tab(ws)
    const here = session.panesOf(tab).main.find(p => p.agent)
    if (here) return here
    for (const tb of ws.tabs) for (const id of tb.panes) { const p = session.pane(id); if (p?.agent) return p }
    return null
  },
  anyPane() {
    const ws = session.space()
    return ws ? session.pane(ws.tabs.flatMap(tb => tb.panes)[0]) : null
  },
  currentDir() { return session.dirOf(session.space()) },
  openFile(path) { activeDoc = 'editor'; saveDocs(); openFile(path) },
  settingsChanged: () => readSettings(),
  showPane(id) {
    const ws = paneSpace(id)
    if (!ws) return
    session.show(ws.id, ws.tabs.find(tb => tb.panes.includes(id))?.id)
  },
  startAgent(a) { startAgent(session.space()?.group || '', { arg: a.id }) },
  // runInTab starts a program in a new tab of the space shown, or of a
  // space of its own when none is: where tend's terminal runs a resume or
  // an install.
  async runInTab(name, pane) {
    let ws = session.space()
    let made = false
    if (!ws) { const r = await call('workspace.new', { name, dir: pane.dir || '' }); ws = { id: r.workspace }; made = true }
    const spec = { command: pane.command, agent: pane.agent, title: pane.title }
    if (pane.dir) spec.dir = pane.dir
    else if (!made) spec.dir = session.dirOf(ws)
    const r = await call('tab.new', { workspace: ws.id, name, pane: spec })
    await session.refresh()
    session.show(ws.id, r.tab)
    termFor(r.pane)?.focus?.()
  },
}

// --- the tabs of the middle: the editor, ssh connections, transfers -------------

// docs are the middle's tabs besides the editor's, kept across launches.
let docs = JSON.parse(localStorage.getItem('tend.ws.docs') || '[]')
let activeDoc = localStorage.getItem('tend.ws.activeDoc') || 'editor'
const docBodies = new Map() // key → its element
const transfers = new Map() // key → Transfer
const saveDocs = () => {
  localStorage.setItem('tend.ws.docs', JSON.stringify(docs))
  localStorage.setItem('tend.ws.activeDoc', activeDoc)
}

function openDoc(d) {
  if (!docs.some(x => x.key === d.key)) docs.push(d)
  activeDoc = d.key
  saveDocs()
  render()
}

async function closeDoc(key) {
  const d = docs.find(x => x.key === key)
  if (!d) return
  if (d.kind === 'ssh') {
    const where = paneSpace(d.pane)
    if (where && !await confirm(t('Disconnect?'), d.name, t('Disconnect'))) return
    if (where) closeSpace(where.id)
  }
  dropDoc(key)
}

function dropDoc(key) {
  docs = docs.filter(x => x.key !== key)
  transfers.get(key)?.dispose()
  transfers.delete(key)
  toolViews.get(key)?.dispose()
  toolViews.delete(key)
  docBodies.get(key)?.remove()
  docBodies.delete(key)
  if (activeDoc === key) activeDoc = 'editor'
  saveDocs()
  render()
}

function paneSpace(pane) {
  return session.spaces().find(ws => ws.tabs.some(tb => tb.panes.includes(pane)))
}

function docBody(key) {
  let b = docBodies.get(key)
  if (!b) { b = el('div', { class: 'doc-body' }); $('#doc-pane').append(b); docBodies.set(key, b) }
  return b
}

// drawDocs draws the middle's tab strip and shows the tab chosen. It
// returns the ssh pane in view, for render to subscribe to.
function drawDocs() {
  // An ssh tab whose pane is gone — the connection ended, or was closed
  // in tend's terminal — goes with it.
  if (session.snap) for (const d of [...docs]) if (d.kind === 'ssh' && !session.pane(d.pane)) dropDoc(d.key)
  if (!docs.some(d => d.key === activeDoc)) activeDoc = 'editor'
  const strip = $('#doc-tabs')
  strip.hidden = !docs.length
  strip.replaceChildren(
    el('div', { class: 'dtab' + (activeDoc === 'editor' ? ' active' : ''), onclick: () => { activeDoc = 'editor'; saveDocs(); render() } },
      el('span', { html: icons.file }), el('span', {}, t('Editor'))),
    ...docs.map(d => {
      const tool = d.kind === 'tool' ? allTools.find(x => x.id === d.tool) : null
      return el('div', {
        class: 'dtab' + (activeDoc === d.key ? ' active' : ''),
        title: tool ? t(tool.title) : d.kind === 'files' ? t('Files (send and download)') : t('ssh connection'),
        onclick: () => { activeDoc = d.key; saveDocs(); render(); if (d.kind === 'ssh') termFor(d.pane).focus() },
        onauxclick: (e) => { if (e.button === 1) closeDoc(d.key) },
      },
      el('span', { html: tool ? icons[tool.icon] : d.kind === 'files' ? icons.download : icons.ssh }),
      el('span', {}, tool ? t(tool.title) : d.kind === 'files' ? `${d.name} · ${t('files')}` : d.name),
      el('span', { class: 'x', title: d.kind === 'ssh' ? t('Disconnect') : t('Close'), html: icons.close, onclick: (e) => { e.stopPropagation(); closeDoc(d.key) } }))
    }),
  )
  const onEditor = activeDoc === 'editor'
  $('#editor-pane').hidden = !onEditor
  $('#doc-pane').hidden = onEditor
  for (const [key, b] of docBodies) b.hidden = key !== activeDoc
  if (onEditor) return null
  const d = docs.find(x => x.key === activeDoc)
  const body = docBody(d.key)
  body.hidden = false
  if (d.kind === 'tool' && session.snap) {
    // A tool is about the space shown: made once there is a session to
    // ask — a tab restored at launch was otherwise made before, found no
    // folder, and kept saying so — and asked again when the space changes.
    const view = toolViews.get(d.key)
    if (!view) {
      const tool = allTools.find(x => x.id === d.tool)
      if (tool) { const v = new tool.make(body, toolDeps); v.space = session.workspace; toolViews.set(d.key, v) }
    } else if (view.space !== session.workspace) {
      view.space = session.workspace
      view.reload()
    }
  }
  if (d.kind === 'files' && !transfers.has(d.key)) {
    const c = sshView.find(d.conn)
    if (c) transfers.set(d.key, new Transfer(body, c))
    else body.replaceChildren(el('div', { class: 'empty' }, t('Loading the connections…')))
  }
  return d.kind === 'ssh' ? [session.pane(d.pane), body] : null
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
      oncontextmenu: (e) => { e.preventDefault(); tabMenu(ws, tb, e.clientX, e.clientY) },
    }, tb.name || `${t('tab')} ${i + 1}`))))
  }
  const state = stateOf(pick)
  head.replaceChildren(
    el('div', { class: 'agent-title', oncontextmenu: (e) => { e.preventDefault(); if (pick) paneMenu(pick, e.clientX, e.clientY) } },
      el('span', { class: 'state-dot ' + (state || 'none') }),
      el('span', { class: 'agent-name' }, labelOf(pick) || t('Agent')),
      state ? el('span', { class: 'agent-state ' + state }, t(stateWords[state] || state)) : null,
      mains.length > 1 ? el('span', { class: 'grow' }) : null,
      ...(mains.length > 1 ? mains.map(p => el('button', {
        class: 'chip small' + (p === pick ? ' on' : ''),
        onclick: () => { chosen.main[tab.id] = p.id; render() },
        oncontextmenu: (e) => { e.preventDefault(); e.stopPropagation(); paneMenu(p, e.clientX, e.clientY) },
      }, labelOf(p))) : []),
      ws ? el('button', { class: 'tool row-more always', title: t('More'), html: icons.menu, onclick: (e) => { const r = e.currentTarget.getBoundingClientRect(); ws && tabMenu(ws, tab, r.left, r.bottom) } }) : null),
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

  const doc = drawDocs()
  const visible = []
  if (doc?.[0]) visible.push(doc)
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
  drawGitStatus(ws)
  const st = stateOf(main)
  $('#st-agent').textContent = main?.agent ? `${labelOf(main)} · ${t(stateWords[st] || st)}` : ''
  $('#st-agent').className = 'st-agent ' + st
}

// The status bar's git: the branch of the repository picked in the space's
// folder, and the GitHub account work goes out as. Read through the bridge
// from the folder the window uses (the agent's), not the space's own
// branch: the server reads that from the space's folder, which for the
// owner's spaces was a folder since deleted, and a folder of projects has
// no one branch anyway. A click switches or makes a branch.
let gitShown = { dir: '', top: '' }
let gitAsk = 0
function drawGitStatus(ws) {
  const dir = ws && !isSSH(ws) ? session.dirOf(ws) : ''
  const seq = ++gitAsk
  if (!dir) { $('#st-branch').textContent = ''; $('#st-account').textContent = ''; return }
  reposOf(dir).then(({ repos }) => {
    if (seq !== gitAsk) return
    const r = chosenRepo(dir, repos)
    gitShown = { dir, top: r?.top || '' }
    const b = $('#st-branch')
    b.textContent = r ? (repos.length > 1 ? r.name + ' ' : '') + branchText(r) : ''
    b.title = r ? `${r.top}\n${t('Click to switch or make a branch')}` : ''
    if (!r) { $('#st-account').textContent = ''; return }
    accountOf(r.top).then(a => {
      if (seq !== gitAsk) return
      const el2 = $('#st-account')
      el2.textContent = a.login ? '@' + a.login : (a.problem ? t('GitHub: not signed in') : '')
      el2.title = [a.login ? `${a.host}: ${a.login}` : a.problem, a.name || a.email ? `${t('Commits as')} ${a.name || ''} <${a.email || ''}>` : ''].filter(Boolean).join('\n')
      el2.classList.toggle('bad', !a.login)
    }, () => {})
  }, () => { if (seq === gitAsk) $('#st-branch').textContent = '' })
}
$('#st-branch').addEventListener('click', (e) => { if (gitShown.top) branchMenu(gitShown.top, e.clientX, e.clientY - 4, fail) })
$('#st-account').addEventListener('click', () => openTool('git'))
onGitChange(() => drawGitStatus(session.space()))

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
async function newSpace(dir = '', group = '') {
  const n = session.spaces().length + 1
  try {
    const ws = await call('workspace.new', { name: dir ? baseName(dir) : `space ${n}`, dir })
    try {
      if (group) await call('workspace.group', { workspace: ws.workspace, group })
      await call('tab.new', { workspace: ws.workspace, name: 'tab 1', pane: { dir } })
    } catch (err) {
      await call('workspace.close', { workspace: ws.workspace }).catch(() => {})
      throw err
    }
    await session.refresh()
    session.show(ws.workspace)
    return ws.workspace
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
  // A connection left (q at "connect again") ends its pane: its space is
  // closed, as tend's sshPaneExited does, and its tab goes with it.
  if (why?.exited) {
    const d = docs.find(x => x.kind === 'ssh' && x.pane === why.exited)
    const ws = d && paneSpace(d.pane)
    if (ws && isSSH(ws)) closeSpace(ws.id)
    return
  }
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
    import('./editor.js').then(({ setEditorColors }) => themeEditor(setEditorColors))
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
    case 'settings': openTool('settings'); break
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

// --- language and theme, from tend's settings -----------------------------------

// readSettings takes the language and the theme from tend's settings file,
// read again each time: one changed on tend's settings screen, the
// window's, or in the file by hand reaches the window at its next look.
const lightScheme = matchMedia('(prefers-color-scheme: light)')
async function readSettings() {
  try {
    const s = await request('settings', { params: { light: lightScheme.matches } })
    applyPalette(s.palette || {})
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
lightScheme.addEventListener('change', readSettings)

if (localStorage.getItem('tend.inspector')) showInspector(true)
App.SetLanguage(language())
layout()
await start()
getEditor()
readSettings()
loadSSH()
App.SelfTestDir().then(dir => dir && selfTest({ session, terms, newTerminal, newSpace, toggleView, sshList: () => sshView.list, docs: () => docs, sshView, getEditor, getInspector, showInspector, dir }))
setInterval(readSettings, 15000)
// The tree follows what agents write, read again while the window is in
// front and the files are shown: a tree that has to be told is not trusted.
setInterval(() => { if (document.hasFocus() && shown.sidebar && shown.files) files.refresh() }, 4000)
// A connection saved in tend's terminal shows up in the window's list too.
window.addEventListener('focus', () => { if (shown.sidebar && shown.spaces && top === 'ssh') loadSSH() })
