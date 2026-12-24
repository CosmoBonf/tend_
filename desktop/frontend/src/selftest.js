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

export async function selfTest({ session, terms, newTerminal, newSpace, toggleView, sshList, docs, sshView, getEditor, getInspector, showInspector, dir }) {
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

  // The SSH list: tend's saved connections; a double click connects in a
  // tab of the middle, and the space shown stays the agent's.
  toggleView('ssh')
  const sshRows = () => [...document.querySelectorAll('#ssh .ssh-row')]
  await until(() => sshRows().length)
  const homeSpace = session.workspace
  const spacesBefore = session.spaces().length
  const row = sshRows()[0]
  if (row) {
    row.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))
    await until(() => session.spaces().length > spacesBefore && docs().some(d => d.kind === 'ssh'))
    const ws = session.spaces().find(w => w.group === 'ssh')
    const sshTab = document.querySelector('#doc-tabs .dtab.active')
    const sshTerm = [...terms.values()].find(pt => pt.shown && pt.host.closest('#doc-pane'))
    const agentStill = [...terms.values()].find(pt => pt.shown && pt.host.closest('#agent-pane'))
    log(`ssh: rows=${sshRows().length} opened=${!!ws} space=${ws?.name} stayed=${session.workspace === homeSpace} tab="${sshTab?.textContent}" termInMiddle=${!!sshTerm} agentOnTheRight=${!!agentStill} listed=${!!document.querySelector('#ssh .ssh-row .state-dot.idle')} target="${row.textContent}"`)
    // Files of the connection, in a transfer tab: this computer and the server.
    sshView.cb.openFiles(sshView.connections()[0])
    await until(() => document.querySelectorAll('.transfer .tx-side').length === 2 && document.querySelector('.tx-side .tx-row'), 6000)
    const sides = document.querySelectorAll('.transfer .tx-side')
    log(`transfer: sides=${sides.length} localRows=${sides[0]?.querySelectorAll('.tx-row').length} localPath="${sides[0]?.querySelector('.tx-path')?.value}" remoteStatus="${document.querySelector('.tx-status')?.textContent.slice(0, 50)}"`)
    // Leaving the connection: its tab and its space go, nothing else.
    for (const d of docs().filter(d => d.kind === 'ssh')) {
      const x = [...document.querySelectorAll('#doc-tabs .dtab')].find(e => e.textContent.includes(d.name))?.querySelector('.x')
      x?.click()
      await wait(300)
      document.querySelector('.modal .primary')?.click()
    }
    await until(() => !session.spaces().some(w => w.group === 'ssh'))
    log(`disconnect: spaceGone=${!session.spaces().some(w => w.group === 'ssh')} sshTabs=${docs().filter(d => d.kind === 'ssh').length} stayed=${session.workspace === homeSpace}`)
    for (const d of docs()) [...document.querySelectorAll('#doc-tabs .dtab')].find(e => e.textContent.includes(d.name))?.querySelector('.x')?.click()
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
  // The space's menu, as tend's: renamed through it.
  {
    const r = document.querySelector('#spaces .space-row.selected') || document.querySelector('#spaces .space-row')
    r.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, clientX: 60, clientY: 80 }))
    await wait(100)
    const items = [...document.querySelectorAll('.ctx-menu .ctx-item')].map(e => e.textContent)
    ;[...document.querySelectorAll('.ctx-menu .ctx-item')].find(e => /Renomear|Rename/.test(e.textContent))?.click()
    await wait(100)
    const input = document.querySelector('.modal input.field')
    if (input) { input.value = 'renamed by the menu'; document.querySelector('.modal .primary').click() }
    await until(() => session.space()?.name === 'renamed by the menu', 3000)
    log(`space menu: items=${items.length} [${items.join('|')}] renamed=${session.space()?.name === 'renamed by the menu'}`)
  }

  // tend's tools: each opens as a tab of the middle and shows what tend's
  // panel would — or says, in its status line, why it cannot.
  // In a space of the sample's folder, a git repository with a change.
  {
    const id = await newSpace(dir)
    if (id) { session.show(id); await until(() => session.dirOf() === dir, 5000) }
    log(`tools space: dir=${session.dirOf()}`)
  }
  for (const id of ['agents', 'sessions', 'git', 'ci', 'github', 'errors', 'tickets', 'context', 'browser']) {
    document.querySelector(`#activity [data-tool="${id}"]`)?.click()
    const body = () => [...document.querySelectorAll('#doc-pane .doc-body')].find(b => !b.hidden)
    const settled = () => { const b = body(); return b && (b.querySelector('.tool-list .tool-row, .tool-list .files-empty, .tool-list .tool-md') || b.querySelector('.tool-status')?.textContent.trim()) && !/…$/.test(b.querySelector('.tool-status')?.textContent || '') }
    await until(settled, id === 'agents' || id === 'ci' || id === 'github' ? 20000 : 8000)
    const b = body()
    const rows = b ? b.querySelectorAll('.tool-row').length : -1
    log(`tool ${id}: shown=${!!b?.querySelector('.tool-pane')} tab=${docs().some(d => d.key === 'tool:' + id)} rows=${rows} status=${JSON.stringify(b?.querySelector('.tool-status')?.textContent || '')} list=${JSON.stringify(b?.querySelector('.tool-list')?.textContent?.slice(0, 100) || '')}`)
  }
  // git through the window: a change listed, its diff shown.
  {
    document.querySelector('#activity [data-tool="git"]')?.click()
    const b = [...document.querySelectorAll('#doc-pane .doc-body')].find(x => !x.hidden)
    const row = [...b.querySelectorAll('.tool-row')].find(r => r.textContent.includes('notes.md'))
    row?.click()
    const diffed = await until(() => b.querySelector('.tool-pre.diff .add'), 5000)
    log(`git: branch=${JSON.stringify(b.querySelector('.git-branch')?.textContent)} changed=${!!row} diff=${!!diffed}`)
    // Staged through the window, then committed: nothing left changed.
    row?.querySelector('button.tool')?.click()
    const staged = await until(() => [...b.querySelectorAll('.tool-row')].some(r => r.textContent.includes('notes.md') && r.querySelector('button[title="Tirar do stage"], button[title="Unstage"]')), 5000)
    const msg = b.querySelector('.git-commit textarea')
    if (msg) { msg.value = 'from the window'; b.querySelector('.git-commit .primary').click() }
    const committed = await until(() => !b.querySelector('.tool-list').textContent.includes('notes.md'), 5000)
    log(`git: staged=${!!staged} committed=${!!committed}`)
    // The status bar names the branch, and a new branch made from the
    // Git view is the one checked out after.
    const st = await until(() => /⎇ main/.test(document.getElementById('st-branch').textContent), 5000)
    const nb = [...b.querySelectorAll('.tool-bar button')].find(x => /New branch|Novo branch/.test(x.textContent))
    nb?.click()
    await wait(150)
    const input = document.querySelector('.modal input.field')
    if (input) { input.value = 'feature-from-window'; document.querySelector('.modal .primary').click() }
    const switched = await until(() => /feature-from-window/.test(document.getElementById('st-branch').textContent) && /feature-from-window/.test(b.querySelector('.git-branch')?.textContent || ''), 8000)
    log(`git: statusBar=${!!st} newBranch=${!!switched} bar=${JSON.stringify(document.getElementById('st-branch').textContent)} who=${JSON.stringify(b.querySelector('.git-who')?.textContent || '')}`)
  }
  // tend's settings screen as a tab: its rows, and a theme picked there
  // colouring the window, then put back.
  {
    document.querySelector('#activity [data-tool="settings"]')?.click()
    const rows = await until(() => document.querySelectorAll('.set-row').length > 5 && document.querySelectorAll('.set-row'), 6000)
    const theme = document.querySelector('.set-row[data-setting="ui.theme.name"] select')
    const accent = () => document.documentElement.style.getPropertyValue('--accent')
    let themed = false, back = false
    if (theme) {
      theme.value = '"dracula"'; theme.dispatchEvent(new Event('change'))
      themed = !!await until(() => accent() !== '' && accent(), 6000)
      const again = await until(() => document.querySelector('.set-row[data-setting="ui.theme.name"] select'), 4000)
      again.value = '""'; again.dispatchEvent(new Event('change'))
      back = !!await until(() => accent() === '', 6000)
    }
    log(`settings: rows=${rows?.length} language=${!!document.querySelector('.set-row[data-setting="ui.language"]')} themed=${themed} back=${back}`)
  }
  document.querySelector('#doc-tabs .dtab')?.click()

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
