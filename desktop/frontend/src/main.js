import './style.css'
import { App, on, request } from './bridge.js'
import { setLanguage, t, applyStatic, language } from './i18n.js'
import { $, splitter, toast } from './ui.js'
import { icons } from './icons.js'
import { Term } from './term.js'
import { startSpell, onSpellState, onSpellCount } from './spell.js'
import { reportErrors, selfTest } from './selftest.js'

reportErrors()

// The window: the session on the left as the terminal draws it, the editor
// on the right when a file is open, the inspector under both.

const platform = await App.Platform().catch(() => 'darwin')
document.body.classList.add(platform === 'darwin' ? 'mac' : platform)
setLanguage(localStorage.getItem('tend.lang') || (navigator.language?.startsWith('pt') ? 'pt-BR' : 'en'))

const workbench = $('#workbench')
const editorPane = $('#editor-pane')
const termPane = $('#term-pane')
const inspector = $('#inspector')
const splitEditor = $('#split-editor')
const splitInspector = $('#split-inspector')

$('#btn-terminal').innerHTML = icons.terminal + '<span></span>'
$('#btn-editor').innerHTML = icons.editor + '<span></span>'
$('#btn-inspector').innerHTML = icons.inspector + '<span></span>'
$('#btn-new-terminal').innerHTML = '<b class="plus">+</b>'
function labels() {
  $('#btn-terminal span').textContent = t('Terminal')
  $('#btn-editor span').textContent = t('Editor')
  $('#btn-inspector span').textContent = t('Inspector')
  $('#btn-new-terminal').title = t('New terminal')
  applyStatic()
}
labels()

// --- the session ------------------------------------------------------------------

const overlay = $('#term-overlay')
let lastState = ''
function drawConnection() {
  $('#st-conn').className = 'dot ' + (lastState === 'connected' ? 'ok' : 'bad')
  $('#st-session').textContent = lastState === 'connected' ? `${t('session')} ${term.session || 'default'} · ${t('connected')}` : t('disconnected')
}
// codeWaiting is who waits for tend to say where its code pane is.
let codeWaiting = []
// codeSoon waits, a moment at most, for the code pane: a file chosen in the
// panel reaches the window before the panel has made the pane, and the
// editor shown at once went to a column of its own, then jumped to the
// middle — a blink, the owner saw. With no code pane coming, the classic
// layout, it is shown when the moment is over.
function codeSoon(ms) {
  if (term.code) return Promise.resolve()
  return new Promise((done) => { codeWaiting.push(done); setTimeout(done, ms) })
}
const term = new Term($('#term'), {
  onCode: () => { if (term.code) codeWaiting.splice(0).forEach((done) => done()); placeEditor() },
  onBottom: (open) => $('#btn-terminal').classList.toggle('on', open),
  onLayout: () => positionEditor(),
  onTitle: (title) => { $('#title-text').textContent = title },
  onState: (state, info) => {
    lastState = state
    drawConnection()
    if (state === 'connected') { overlay.hidden = true; return }
    overlay.hidden = false
    if (state === 'exit') {
      $('#overlay-title').textContent = t('The session ended')
      $('#overlay-text').textContent = (term.stderr?.trim() ? term.stderr.trim() + '\n\n' : '') + t('tend closed in this window. The session goes on in its server: reopen it here.')
      $('#overlay-retry').textContent = t('Reopen')
    } else {
      $('#overlay-title').textContent = t('tend could not start')
      $('#overlay-text').textContent = String(info).replace(/^Error: /, '')
      $('#overlay-retry').textContent = t('Try again')
    }
  },
})
$('#overlay-retry').onclick = () => term.start(term.session)

// --- the editor, loaded on first use: Monaco is most of the page's weight ----

let editor = null
let editorLoading = null
async function getEditor() {
  if (editor) return editor
  editorLoading ??= import('./editor.js').then(({ Editor }) => {
    editor = new Editor({
      onShow: (any) => showEditor(any),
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

function showEditor(on) {
  // Put away, or with its last file closed, the editor takes tend's code
  // pane with it: under the window that pane is only the editor's place,
  // and left open it showed the file again in tend's own viewer — two
  // editors where there should be one (cmd/tend/tui_desktop.go).
  if (!on && !editorPane.hidden) App.Input('\x1b]7717;cmd;close-code\x1b\\')
  editorPane.hidden = !on
  if (!on) workbench.classList.remove('editor-only')
  $('#btn-editor').classList.toggle('on', on)
  placeEditor()
}

// placeEditor puts the editor where tend's code pane is, when tend has one
// in view: in the middle of the tab, the files to its left and the agent to
// its right, as the ide layout has it. With none it is a column of the
// window's own, beside the session. Placing it changes the terminal's width,
// tend lays the tab out again and says where the pane went: this runs again
// and settles, because the second answer is the first.
function placeEditor() {
  const code = !editorPane.hidden && !workbench.classList.contains('editor-only') && term.code
  const wasDocked = editorPane.classList.contains('docked')
  editorPane.classList.toggle('docked', !!code)
  splitEditor.hidden = editorPane.hidden || !!code
  if (!code) {
    editorPane.classList.remove('covered')
    requestAnimationFrame(() => { term.resize(); editor?.layout() })
    return
  }
  // Out of the way of a menu or dialog tend draws over its panes.
  editorPane.classList.toggle('covered', !!term.codeHidden)
  // Docking gives the terminal back the column the editor had, and the
  // terminal's resize places the editor.
  requestAnimationFrame(() => { if (!wasDocked) term.resize(); positionEditor() })
}

// positionEditor moves a docked editor onto its cells' pixels.
function positionEditor() {
  if (!editorPane.classList.contains('docked') || !term.code) return
  const box = term.cellBox(term.code, workbench)
  if (!box) return
  for (const k of ['left', 'top', 'width', 'height']) editorPane.style.setProperty('--d' + k, box[k] + 'px')
  editor?.layout()
}
window.addEventListener('resize', () => requestAnimationFrame(placeEditor))

function showInspector(on) {
  inspector.hidden = !on
  splitInspector.hidden = !on
  $('#btn-inspector').classList.toggle('on', on)
  localStorage.setItem('tend.inspector', on ? '1' : '')
  if (on) getInspector()
  requestAnimationFrame(() => { term.resize(); editor?.layout() })
}

let insp = null
async function getInspector() {
  if (insp) return insp
  const { Inspector } = await import('./inspector.js')
  insp = new Inspector(inspector, {
    openSource: async ({ url, line }) => {
      // A source that is a file opens in the editor; one served is fetched
      // by the page, not here.
      if (url.startsWith('file://')) (await getEditor()).open(decodeURI(url.slice(7)), { line })
    },
  })
  return insp
}

// Each button opens its part and closes it on the next click, and touches
// nothing else. The terminal is tend's own at the bottom of the tab, which
// the client opens and hides when the window asks it (an OSC on its input,
// cmd/tend/tui_desktop.go): the same as its status bar's "▴ terminal".
$('#btn-terminal').onclick = () => {
  App.Input('\x1b]7717;cmd;terminal\x1b\\')
  term.focus()
}
// "+" is one more terminal beside the others, as the status bar's "+".
$('#btn-new-terminal').onclick = () => {
  App.Input('\x1b]7717;cmd;new-terminal\x1b\\')
  term.focus()
}
$('#btn-editor').onclick = async () => {
  const ed = await getEditor()
  if (editorPane.hidden) { showEditor(true); if (!ed.tabs.length) ed.show(null) }
  else showEditor(false)
}
$('#btn-inspector').onclick = () => showInspector(inspector.hidden)

splitter(splitEditor, editorPane, { axis: 'x', key: 'tend.editorWidth', min: 260, invert: true, onMove: () => { term.resize(); editor?.layout() } })
// The splitter sizes the editor's own column; docked, its place is tend's.
splitter(splitInspector, inspector, { axis: 'y', key: 'tend.inspectorHeight', min: 120, invert: true, onMove: () => { term.resize(); editor?.layout() } })

// --- files the session hands over ------------------------------------------------

on('bridge', async (raw) => {
  const ev = JSON.parse(raw)
  if (ev.type !== 'open') return
  const ed = await getEditor()
  if (editorPane.hidden) await codeSoon(500)
  showEditor(true)
  // What the agent changed opens behind the file being read; what the
  // person chose comes to the front.
  await ed.open(ev.path, { line: ev.line, background: ev.changed && !!ed.active, changed: ev.changed })
  if (!ev.changed) { /* the files panel keeps the keyboard; a click on the editor takes it */ }
})

// --- the menu --------------------------------------------------------------------

on('menu', async (name) => {
  switch (name) {
    case 'terminal': $('#btn-terminal').click(); break
    case 'new-terminal': $('#btn-new-terminal').click(); break
    case 'editor': $('#btn-editor').click(); break
    case 'inspector': $('#btn-inspector').click(); break
    case 'zoom-in': case 'zoom-out': case 'zoom-reset': {
      const d = name === 'zoom-in' ? 1 : name === 'zoom-out' ? -1 : 0
      if (document.activeElement?.closest('#editor-pane')) editor?.zoom(d)
      else term.zoom(d)
      break
    }
    case 'open': {
      try {
        const path = await App.OpenFileDialog()
        if (path) { const ed = await getEditor(); showEditor(true); await ed.open(path) }
      } catch (err) { toast(String(err), 'error') }
      break
    }
    case 'save': editor?.save(); break
    case 'close-tab': if (document.activeElement?.closest('#editor-pane') || !document.activeElement?.closest('#term-pane')) editor?.close(); break
  }
})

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
    }
  } catch { }
}

if (localStorage.getItem('tend.inspector')) showInspector(true)
App.SetLanguage(language())
await term.start('')
readLanguage()
App.SelfTestDir().then(dir => dir && selfTest({ term, getEditor, showEditor, getInspector, showInspector, dir }))
setInterval(readLanguage, 15000)
