import './style.css'
import { App, on, request } from './bridge.js'
import { setLanguage, t, applyStatic, language } from './i18n.js'
import { $, el, splitter, toast } from './ui.js'
import { icons } from './icons.js'
import { Session, call, baseName } from './session.js'
import { PaneTerm, zoom } from './paneterm.js'
import { Files } from './files.js'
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
  activity.replaceChildren(
    el('button', { class: 'act' + (shown.sidebar && shown.spaces ? ' on' : ''), title: t('Spaces'), html: icons.spaces, onclick: () => toggleView('spaces') }),
    el('button', { class: 'act' + (shown.sidebar && shown.files ? ' on' : ''), title: t('Files'), html: icons.files, onclick: () => toggleView('files') }),
  )
}
// toggleView shows a view of the side bar, or puts it away when it is the
// one in front; the side bar goes when it has none.
function toggleView(view) {
  if (!shown.sidebar) { shown[view] = true; setShown('sidebar', true); return }
  setShown(view, !shown[view])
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
$('#files-tools').append(
  el('button', { class: 'tool', title: t('Refresh'), html: icons.refresh, onclick: () => files.refresh() }),
  el('button', { class: 'tool', title: t('Collapse all'), html: icons.collapse, onclick: () => files.collapseAll() }),
)

function drawSpaces() {
  const host = $('#spaces')
  const rows = []
  let group = null
  const spaces = [...session.spaces()].sort((a, b) => (a.group || '').localeCompare(b.group || ''))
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
    ws.branch ? el('span', { class: 'space-branch' }, '⎇ ' + ws.branch) : null))
  }
  if (!rows.length) rows.push(el('div', { class: 'files-empty' }, t('No spaces yet')))
  host.replaceChildren(...rows)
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
  $('#agent-empty').textContent = t('Nothing runs in this tab.')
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

  files.show(session.dirOf(ws))
  $('#files-title').textContent = (baseName(session.dirOf(ws)) || t('Files')).toUpperCase()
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
  $('#spaces-view').hidden = !shown.spaces
  $('#files-view').hidden = !shown.files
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
App.SelfTestDir().then(dir => dir && selfTest({ session, terms, newTerminal, newSpace, getEditor, getInspector, showInspector, dir }))
setInterval(readLanguage, 15000)
// The tree follows what agents write, read again while the window is in
// front and the files are shown: a tree that has to be told is not trusted.
setInterval(() => { if (document.hasFocus() && shown.sidebar && shown.files) files.refresh() }, 4000)
