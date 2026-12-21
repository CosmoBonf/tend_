import { App } from './bridge.js'

// Reports the page's errors to the window's log, and with TEND_DESKTOP_SELFTEST
// set, opens files of every kind and reports what each one drew: a window
// can be checked from a terminal, without anyone looking at it.
export function reportErrors() {
  window.addEventListener('error', (e) => App.Log(`error: ${e.message} at ${e.filename}:${e.lineno}`))
  window.addEventListener('unhandledrejection', (e) => App.Log(`rejection: ${e.reason?.stack || e.reason}`))
  const err = console.error.bind(console)
  console.error = (...a) => { App.Log('console.error: ' + a.map(String).join(' ')); err(...a) }
}

export async function selfTest({ term, getEditor, showEditor, getInspector, showInspector, dir }) {
  const log = (s) => App.Log('selftest: ' + s)
  const wait = (ms) => new Promise(r => setTimeout(r, ms))
  await wait(3000)
  const screen = () => { const b = term.term.buffer.active; const out = []; for (let i = 0; i < term.term.rows; i++) out.push(b.getLine(b.viewportY + i)?.translateToString(true) ?? ''); return out.join('\n') }
  log(`terminal ${term.term.cols}x${term.term.rows} connected=${term.connected}\n${screen()}`)
  // Typing reaches the session: a key to put away tend's welcome if it is
  // up, then a command in the shell.
  if (/continuar|continue/.test(screen())) { App.Input('\r'); await wait(800) }
  App.Input('echo tend-desktop-$((40+2))\r')
  await wait(2000)
  log(`typing: ${screen().includes('tend-desktop-42') ? 'reached the shell' : 'NOT reached:\n' + screen()}`)
  // The title bar's buttons: Terminal opens tend's terminal at the bottom
  // and closes it, "+" adds one beside it, Editor opens and closes itself.
  const count = () => Math.max(0, ...screen().split('\n').map(l => l.split(' terminal ─').length - 1))
  const btn = (id) => document.getElementById(id)
  const before = count()
  btn('btn-terminal').click(); await wait(1500)
  const opened = count(), lit = btn('btn-terminal').classList.contains('on')
  btn('btn-new-terminal').click(); await wait(1500)
  const more = count()
  btn('btn-terminal').click(); await wait(1500)
  const closed = count(), unlit = !btn('btn-terminal').classList.contains('on')
  btn('btn-editor').click(); await wait(1500)
  const edOpen = !document.getElementById('editor-pane').hidden && !document.getElementById('term-pane').offsetParent === false
  btn('btn-editor').click(); await wait(500)
  const edClosed = document.getElementById('editor-pane').hidden && !!document.getElementById('term-pane').offsetParent
  log(`buttons: terminals before=${before} opened=${opened} lit=${lit} plus=${more} closed=${closed} unlit=${unlit} editorOpen=${edOpen} editorClosedTerminalStays=${edClosed}`)
  // Docking: a file opened from outside (the panel's code, run by the
  // check) puts the editor over tend's code pane. Only when asked: it
  // waits for that file.
  const { request } = await import('./bridge.js')
  if (await request('stat', { path: dir + '/dock-wait' }).then(() => true, () => false)) {
    log('dock: waiting')
    const pane = document.getElementById('editor-pane')
    for (let i = 0; i < 80 && !(pane.classList.contains('docked') && term.code); i++) await wait(500)
    await wait(1500)
    const r = pane.getBoundingClientRect(), tr = document.getElementById('term').getBoundingClientRect()
    log(`dock: docked=${pane.classList.contains('docked')} code=${JSON.stringify(term.code)} term=${term.term.cols}x${term.term.rows} termpx=${Math.round(tr.width)} editor=${Math.round(r.left)},${Math.round(r.top)} ${Math.round(r.width)}x${Math.round(r.height)}\n${screen()}`)
  }
  const ed = await getEditor()
  showEditor(true)
  for (const f of ['code.go', 'notes.md', 'table.csv', 'query.sql', 'image.png', 'doc.pdf', 'page.html', 'blob.bin']) {
    const tab = await ed.open(dir + '/' + f)
    await wait(f === 'code.go' || f === 'notes.md' ? 4000 : 1500)
    const v = document.getElementById('viewer')
    const markers = tab?.model ? (await import('monaco-editor')).editor.getModelMarkers({ resource: tab.model.uri, owner: 'spell' }).map(m => tab.model.getValueInRange(m)) : []
    log(`${f}: kind=${tab?.kind} viewer=${!v.hidden} monaco=${!document.getElementById('monaco').hidden} imgs=${v.querySelectorAll('img').length} canvases=${v.querySelectorAll('canvas').length} rows=${v.querySelectorAll('tr').length} prose=${v.querySelectorAll('.ProseMirror').length} iframe=${v.querySelectorAll('iframe').length} spell=[${markers.join(',')}] text=${JSON.stringify(v.innerText.slice(0, 120))}`)
  }
  // Saving: an edit written, then one refused because the file changed on
  // disk under it.
  const code = ed.find(dir + '/code.go')
  ed.activate(code)
  code.model.setValue(code.model.getValue() + '// saved by the window\n')
  log(`save: dirty=${code.dirty} ok=${await ed.save(code)} dirtyAfter=${code.dirty}`)

  showInspector(true)
  const insp = await getInspector()
  log(`inspector tabs=${insp.tabsEl.innerText.replace(/\n/g, '|')} spellState=${document.getElementById('st-spell').textContent}`)
  insp.port = 9333
  await insp.refreshTargets()
  const page = insp.targets.find(x => x.url.includes('inspect.html'))
  log(`targets=${insp.targets.length} page=${!!page}`)
  if (page) {
    await insp.attach(page.id)
    await App.CdpSend('Page.reload', {})
    await wait(4000)
    log(`console: ${insp.entries.map(e => e.level + ':' + insp.text(e)).join(' / ')}`)
    log(`network: ${[...insp.requests.values()].map(r => (r.status ?? r.failed) + ' ' + r.url.split('/').pop()).join(' / ')}`)
    insp.tab = 'elements'; insp.drawTabs(); insp.drawBody(); await wait(1500)
    log(`elements: ${insp.treeEl?.innerText.split('\n').slice(0, 6).join(' | ')}`)
    insp.tab = 'console'; insp.drawTabs(); insp.drawBody(); await wait(300)
    log(`console rows drawn=${insp.consoleEl?.children.length} errorsBadge=${insp.tabsEl.querySelector('.count')?.textContent}`)
  }
  insp.tab = 'logs'; insp.drawBody()
  insp.proc.id = 'selftest'
  await (await import('./bridge.js')).request('run', { id: 'selftest', command: 'echo "server listening on :3000"; echo "ERROR: boom" 1>&2; echo "WARN slow query"; echo plain', dir: dir })
  await wait(2500)
  ed.activate(ed.find(dir + '/code.go'))
  log(`logs: ${insp.proc.lines.map(l => l.cls.trim() + '=' + l.text).join(' / ')}`)
  log('done')
}
