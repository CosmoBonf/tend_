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

export async function selfTest({ session, terms, newTerminal, newSpace, toggleView, sshList, getEditor, getInspector, showInspector, dir }) {
  const log = (s) => App.Log('selftest: ' + s)
  const wait = (ms) => new Promise(r => setTimeout(r, ms))
  const until = async (ok, ms = 8000) => { for (let i = 0; i < ms / 100 && !ok(); i++) await wait(100); return ok() }
  const screenOf = (pt) => { const b = pt.term.buffer.active; const out = []; for (let i = 0; i < pt.term.rows; i++) out.push(b.getLine(b.viewportY + i)?.translateToString(true) ?? ''); return out.join('\n') }
  const shownTerm = (sel) => [...terms.values()].find(pt => pt.shown && pt.host.closest(sel))
  await until(() => session.snap && shownTerm('#agent-pane'))
  const agent = shownTerm('#agent-pane')
  const w = (id) => document.getElementById(id)?.offsetWidth
  log(`layout: window=${innerWidth}x${innerHeight} classes=${document.getElementById('workbench').className} side=${w('sidebar')} center=${w('center')} agent=${w('agent-pane')} stored=${['tend.ws.agent', 'tend.ws.agentWidth', 'tend.ws.sideWidth'].map(k => k + '=' + localStorage.getItem(k)).join(' ')}`)
  log(`session: spaces=${session.spaces().length} space=${session.workspace} agent=${agent?.pane} ${agent?.term.cols}x${agent?.term.rows}`)
  // A terminal at the bottom, typed into: what is typed reaches its pane.
  const before = session.panesOf().terminal.length
  await newTerminal()
  await until(() => session.panesOf().terminal.length > before)
  const bottom = shownTerm('#panel')
  await until(() => /[$%#>] *$/m.test(screenOf(bottom)), 5000)
  App.Input(bottom.pane, 'echo tend-desktop-$((40+2))\r')
  const typed = await until(() => screenOf(bottom).includes('tend-desktop-42'))
  log(`terminal: opened=${session.panesOf().terminal.length > before} pane=${bottom?.pane} typed=${typed ? 'reached the shell' : 'NOT reached:\n' + screenOf(bottom)}`)
  // Another space and back: the agent's screen is still drawn, and in its
  // place on the right.
  const home = session.workspace
  if (session.spaces().length < 2) { await newSpace(dir); session.show(home); await wait(500) }
  const spaces = session.spaces()
  if (spaces.length > 1) {
    const other = spaces.find(w => w.id !== home)
    session.show(other.id); await wait(800)
    session.show(home); await wait(800)
    const again = shownTerm('#agent-pane')
    log(`spaces: count=${spaces.length} back=${session.workspace === home} agentDrawn=${!!again && screenOf(again).trim().length > 0} agentOnTheRight=${!!again?.host.closest('#agent-pane')} sameTerm=${again === agent}`)
  }
  // A dragged divider moves the agent's edge, and the pane is told its size.
  const bar = document.getElementById('split-agent'), pane = document.getElementById('agent-pane')
  const w0 = pane.offsetWidth, cols0 = agent?.term.cols
  const r = bar.getBoundingClientRect(), x = r.left + 2, y = r.top + 40
  bar.dispatchEvent(new PointerEvent('pointerdown', { clientX: x, clientY: y, pointerId: 1, bubbles: true }))
  bar.dispatchEvent(new PointerEvent('pointermove', { clientX: x - 120, clientY: y, pointerId: 1, bubbles: true }))
  bar.dispatchEvent(new PointerEvent('pointerup', { clientX: x - 120, clientY: y, pointerId: 1, bubbles: true }))
  await wait(500)
  log(`divider: width ${w0}→${pane.offsetWidth} cols ${cols0}→${agent?.term.cols}`)
  await (await import('./session.js')).call('pane.close', { pane: bottom.pane }).catch(() => {})

  // The SSH list: tend's saved connections, a second click connects, the
  // connection's space is in the ssh group and not in the spaces list.
  toggleView('ssh')
  const sshRows = () => [...document.querySelectorAll('#ssh .ssh-row')]
  await until(() => sshRows().length)
  const homeSpace = session.workspace
  const spacesBefore = session.spaces().length
  const row = sshRows()[0]
  if (row) {
    row.click(); row.click()
    await until(() => session.spaces().length > spacesBefore)
    const ws = session.spaces().find(w => w.group === 'ssh')
    await until(() => document.querySelector('#ssh .ssh-row.selected'))
    const inSpaces = [...document.querySelectorAll('#spaces .space-name')].some(e => e.textContent === ws?.name)
    log(`ssh: rows=${sshRows().length} connections=${sshList().connections.length} opened=${!!ws} space=${ws?.name} shown=${session.workspace === ws?.id} rowSelected=${!!document.querySelector('#ssh .ssh-row.selected')} inSpacesList=${inSpaces} sidebarSpacesHidden=${document.getElementById('spaces-view').hidden} remoteFiles=${!document.getElementById('rfiles').hidden} localFilesHidden=${document.getElementById('files').hidden} sub="${document.getElementById('files-sub').textContent.slice(0, 60)}" target="${document.querySelector('#ssh .ssh-row')?.textContent}"`)
    if (ws) await (await import('./session.js')).call('workspace.close', { workspace: ws.id }).catch(() => {})
  } else log(`ssh: rows=0 connections=${sshList().connections.length}`)
  toggleView('spaces')
  session.show(homeSpace); await wait(300)
  // The divider between the spaces and the files moves.
  {
    const bar = document.getElementById('split-files'), top = document.getElementById('spaces-view')
    const h0 = top.offsetHeight, r = bar.getBoundingClientRect(), y = r.top + 2
    bar.dispatchEvent(new PointerEvent('pointerdown', { clientX: r.left + 20, clientY: y, pointerId: 2, bubbles: true }))
    bar.dispatchEvent(new PointerEvent('pointermove', { clientX: r.left + 20, clientY: y + 80, pointerId: 2, bubbles: true }))
    bar.dispatchEvent(new PointerEvent('pointerup', { clientX: r.left + 20, clientY: y + 80, pointerId: 2, bubbles: true }))
    await wait(200)
    log(`files divider: spaces ${h0}→${top.offsetHeight} files=${document.getElementById('files-view').offsetHeight} title="${document.getElementById('files-title').textContent}"`)
  }

  const ed = await getEditor()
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
