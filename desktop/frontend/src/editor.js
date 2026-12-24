import * as monaco from 'monaco-editor'
import editorWorker from 'monaco-editor/editor/editor.worker?worker'
import jsonWorker from 'monaco-editor/language/json/json.worker?worker'
import cssWorker from 'monaco-editor/language/css/css.worker?worker'
import htmlWorker from 'monaco-editor/language/html/html.worker?worker'
import tsWorker from 'monaco-editor/language/typescript/ts.worker?worker'
import { request, b64ToBytes, bytesToB64, App } from './bridge.js'
import { el, ask, toast, t, isMac } from './ui.js'
import { watchModel } from './spell.js'
import * as V from './viewers.js'

// The editor beside the session: VS Code's own (Monaco), a tab per file,
// and for what is not code a viewer — images, PDFs, markdown as Typora
// shows it, tables. Files are read and written through tend's bridge, so on
// Windows they are the ones inside WSL, where the agents work.

self.MonacoEnvironment = {
  getWorker(_id, label) {
    if (label === 'json') return new jsonWorker()
    if (label === 'css' || label === 'scss' || label === 'less') return new cssWorker()
    if (label === 'html' || label === 'handlebars' || label === 'razor') return new htmlWorker()
    if (label === 'typescript' || label === 'javascript') return new tsWorker()
    return new editorWorker()
  },
}

const darkTheme = {
  base: 'vs-dark', inherit: true,
  rules: [
    { token: 'comment', foreground: '7f8c8d', fontStyle: 'italic' },
    { token: 'keyword', foreground: '3daee9' },
    { token: 'string', foreground: 'f0a35e' },
    { token: 'number', foreground: 'a6e22e' },
    { token: 'type', foreground: '1abc9c' },
  ],
  colors: {
    'editor.background': '#1b1e20',
    'editor.foreground': '#eff0f1',
    'editor.lineHighlightBackground': '#23272a',
    'editor.lineHighlightBorder': '#00000000',
    'editorLineNumber.foreground': '#555b61',
    'editorLineNumber.activeForeground': '#bdc3c7',
    'editor.selectionBackground': '#2f5f7a',
    'editor.inactiveSelectionBackground': '#2a3f4c',
    'editorCursor.foreground': '#3daee9',
    'editorIndentGuide.background1': '#2b2f33',
    'editorWidget.background': '#2a2e32',
    'editorWidget.border': '#14171a',
    'editorSuggestWidget.background': '#2a2e32',
    'editorSuggestWidget.selectedBackground': '#2f5f7a',
    'editorHoverWidget.background': '#2a2e32',
    'editorInfo.foreground': '#27ae60',
    'editorGutter.background': '#1b1e20',
    'scrollbarSlider.background': '#4a505680',
    'scrollbarSlider.hoverBackground': '#5d646b90',
    'minimap.background': '#1b1e20',
  },
}
monaco.editor.defineTheme('tend-dark', darkTheme)

// setEditorColors puts tend's theme (theme.js) into the editor: its
// background, text, cursor and selection, over Monaco's light or dark base
// as the theme is; the syntax colours stay Monaco's, which are made for it.
export function setEditorColors(p, light) {
  if (!p.text) { monaco.editor.defineTheme('tend-dark', darkTheme); monaco.editor.setTheme('tend-dark'); return }
  const bg = p.surface_dim || p.active_row_bg || p.panel_bg
  const colors = {
    'editor.background': bg, 'editorGutter.background': bg, 'minimap.background': bg,
    'editor.foreground': p.text,
    'editorLineNumber.foreground': p.overlay0 || p.overlay1, 'editorLineNumber.activeForeground': p.subtext0 || p.text,
    'editor.lineHighlightBackground': p.active_row_bg || bg, 'editor.lineHighlightBorder': '#00000000',
    'editor.selectionBackground': p.selection_bg || p.surface1, 'editor.inactiveSelectionBackground': p.surface0 || p.surface1,
    'editorCursor.foreground': p.accent, 'editorIndentGuide.background1': p.surface0,
    'editorWidget.background': p.panel_bg, 'editorSuggestWidget.background': p.panel_bg,
    'editorSuggestWidget.selectedBackground': p.selection_bg, 'editorHoverWidget.background': p.panel_bg,
  }
  for (const k of Object.keys(colors)) if (!colors[k]) delete colors[k]
  monaco.editor.defineTheme('tend-dark', { base: light ? 'vs' : 'vs-dark', inherit: true, rules: light ? [] : darkTheme.rules, colors })
  monaco.editor.setTheme('tend-dark')
}

// languageFor finds Monaco's language for a file by its name or extension.
function languageFor(path) {
  const name = path.split(/[\\/]/).pop()
  const lower = name.toLowerCase()
  for (const l of monaco.languages.getLanguages()) {
    if (l.filenames?.some(f => f.toLowerCase() === lower)) return l.id
  }
  const special = { makefile: 'shell', 'go.mod': 'go', 'go.sum': 'plaintext', '.env': 'ini', dockerfile: 'dockerfile', 'cmakelists.txt': 'plaintext' }
  if (special[lower]) return special[lower]
  if (lower.startsWith('.env')) return 'ini'
  if (lower.startsWith('dockerfile')) return 'dockerfile'
  const e = '.' + V.ext(name)
  for (const l of monaco.languages.getLanguages()) {
    if (l.extensions?.includes(e)) return l.id
  }
  const extra = { '.toml': 'ini', '.svelte': 'html', '.vue': 'html', '.astro': 'html', '.tsv': 'plaintext', '.csv': 'plaintext', '.log': 'plaintext', '.zsh': 'shell', '.fish': 'shell' }
  return extra[e] || 'plaintext'
}

const baseName = (p) => p.split(/[\\/]/).pop()

export class Editor {
  constructor({ onShow, onStatus }) {
    this.tabs = []
    this.active = null
    this.onShow = onShow
    this.onStatus = onStatus
    this.tabbar = document.getElementById('tabs')
    this.toolbar = document.getElementById('editor-toolbar')
    this.viewer = document.getElementById('viewer')
    this.monacoHost = document.getElementById('monaco')
    this.empty = document.getElementById('editor-empty')
    this.fontSize = Number(localStorage.getItem('tend.editorFont')) || 13
    this.ed = monaco.editor.create(this.monacoHost, {
      theme: 'tend-dark',
      automaticLayout: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--mono'),
      fontSize: this.fontSize,
      fontLigatures: true,
      minimap: { enabled: true, renderCharacters: false },
      smoothScrolling: true,
      cursorSmoothCaretAnimation: 'on',
      renderWhitespace: 'selection',
      bracketPairColorization: { enabled: true },
      guides: { bracketPairs: 'active' },
      scrollBeyondLastLine: false,
      stickyScroll: { enabled: true },
      lightbulb: { enabled: 'on' },
      padding: { top: 6 },
    })
    this.ed.onDidChangeCursorPosition(() => this.status())
    this.ed.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => this.save())
    this.empty.innerHTML = `<div><div style="font-size:15px;color:var(--text-2);margin-bottom:6px">${t('No file open')}</div>${isMac() ? t('Choose a file on the left, or open one with ⌘O.') : t('Choose a file on the left, or open one with Ctrl+O.')}</div>`
    setInterval(() => this.poll(), 2000)
  }

  find(path) { return this.tabs.find(x => x.path === path) }

  // open shows a file: the tab it has, or a new one. A file an agent changed
  // opens behind the tab being read, and one already open is reread.
  async open(path, { line = 0, background = false, changed = false } = {}) {
    let tab = this.find(path)
    if (tab) {
      if (changed && !tab.dirty) await this.reload(tab)
      if (!background) this.activate(tab)
      if (line > 0 && tab.model) this.reveal(tab, line)
      tab.changed = changed && background && tab !== this.active
      this.drawTabs()
      return tab
    }
    tab = { path, name: baseName(path), kind: V.kindOf(path), mode: 'view', dirty: false, changed: changed && background }
    try {
      await this.load(tab)
    } catch (err) {
      toast(`${t('Could not open')} ${tab.name}: ${err}`, 'error')
      return null
    }
    this.tabs.push(tab)
    if (!background || !this.active) this.activate(tab)
    else this.drawTabs()
    if (line > 0 && tab.model) this.reveal(tab, line)
    this.onShow?.(true)
    return tab
  }

  async load(tab) {
    const r = await request('read', { path: tab.path })
    const bytes = b64ToBytes(r.data)
    tab.mtime = r.mtime
    tab.size = r.size
    tab.bytes = bytes
    if (V.textKinds.has(tab.kind) || V.isSvg(tab.path)) {
      if (tab.kind === 'code' && V.isBinary(bytes)) { tab.kind = 'binary'; return }
      const text = new TextDecoder('utf-8').decode(bytes)
      tab.crlf = text.includes('\r\n')
      if (tab.model && !tab.model.isDisposed()) {
        if (tab.model.getValue() !== text) {
          tab.model.pushEditOperations([], [{ range: tab.model.getFullModelRange(), text }], () => null)
        }
      } else {
        tab.model = monaco.editor.createModel(text, languageFor(tab.path), monaco.Uri.file(tab.path))
        tab.model.onDidChangeContent(() => {
          const dirty = tab.model.getAlternativeVersionId() !== tab.savedVersion
          if (dirty !== tab.dirty) { tab.dirty = dirty; this.drawTabs(); this.dirtyChanged() }
        })
        watchModel(tab.model)
      }
      tab.savedVersion = tab.model.getAlternativeVersionId()
      tab.dirty = false
    }
  }

  async reload(tab) {
    const state = tab === this.active && tab.model ? this.ed.saveViewState() : null
    await this.load(tab)
    if (tab === this.active) {
      this.show(tab)
      if (state) this.ed.restoreViewState(state)
    }
    this.drawTabs()
  }

  reveal(tab, line) {
    if (tab !== this.active || !tab.model) return
    if (tab.kind !== 'code' && tab.mode !== 'source') { tab.mode = 'source'; this.show(tab) }
    this.ed.revealLineInCenter(line)
    this.ed.setPosition({ lineNumber: line, column: 1 })
  }

  activate(tab) {
    if (this.active && this.active.model && this.active === this.shownCode) this.active.viewState = this.ed.saveViewState()
    this.active = tab
    tab.changed = false
    this.show(tab)
    this.drawTabs()
  }

  // show draws the active tab: in Monaco, or in its viewer.
  async show(tab) {
    try { this.viewerHandle?.dispose?.() } catch { }
    this.viewerHandle = null
    this.viewer.replaceChildren()
    this.toolbar.replaceChildren()
    this.empty.hidden = !!tab
    if (!tab) { this.monacoHost.hidden = true; this.viewer.hidden = true; this.status(); return }

    const bar = el('div', { style: 'display:flex;align-items:center;gap:6px' })
    this.toolbar.append(el('span', { class: 'path', title: tab.path }, tab.path), bar)
    if (V.hasSource(tab.kind) && (tab.kind !== 'image' || V.isSvg(tab.path))) {
      const label = { markdown: t('Document'), table: t('Table'), html: t('Preview'), image: t('Preview') }[tab.kind]
      const seg = el('div', { class: 'segmented' },
        el('button', { class: tab.mode === 'view' ? 'on' : '', onclick: () => this.setMode(tab, 'view') }, label),
        el('button', { class: tab.mode === 'source' ? 'on' : '', onclick: () => this.setMode(tab, 'source') }, t('Source')))
      bar.append(seg)
    }
    const code = tab.kind === 'code' || tab.mode === 'source' || (tab.kind === 'html' && tab.mode !== 'view')
    if (tab.model) bar.append(V.btn('save', t('Save'), () => this.save(tab)))

    if (code && tab.model) {
      this.viewer.hidden = true
      this.monacoHost.hidden = false
      this.ed.setModel(tab.model)
      this.shownCode = tab
      if (tab.viewState) this.ed.restoreViewState(tab.viewState)
      this.ed.layout()
      this.ed.focus()
      this.status()
      return
    }
    this.monacoHost.hidden = true
    this.viewer.hidden = false
    this.shownCode = null
    try {
      const host = this.viewer
      const view = el('div', { style: 'display:flex;align-items:center;gap:6px' })
      bar.prepend(view)
      switch (tab.kind) {
        case 'image': this.viewerHandle = V.imageView(host, tab, tab.bytes, view); break
        case 'pdf': this.viewerHandle = await V.pdfView(host, tab, tab.bytes, view); break
        case 'markdown':
          this.viewerHandle = await V.markdownView(host, tab, tab.model.getValue(), (md) => {
            // What is typed in the document goes into the source, so saving
            // and the source view are one text.
            tab.fromDoc = true
            tab.model.pushEditOperations([], [{ range: tab.model.getFullModelRange(), text: md }], () => null)
            tab.fromDoc = false
          })
          break
        case 'table': this.viewerHandle = V.tableView(host, tab, tab.model.getValue(), view); break
        case 'media': this.viewerHandle = V.mediaView(host, tab, tab.bytes); break
        case 'html': this.viewerHandle = V.htmlView(host, tab, tab.model.getValue()); break
        default: this.viewerHandle = V.hexView(host, tab, tab.bytes)
      }
    } catch (err) {
      this.viewer.append(el('div', { class: 'insp-hint' }, `${t('Could not open')} ${tab.name}: ${err}`))
    }
    this.status()
  }

  setMode(tab, mode) {
    if (tab.mode === mode) return
    tab.mode = mode
    this.show(tab)
  }

  drawTabs() {
    this.tabbar.replaceChildren(...this.tabs.map(tab => {
      const close = el('span', { class: 'close', title: t('Close') }, el('span', {}, '×'))
      close.addEventListener('click', (e) => { e.stopPropagation(); this.close(tab) })
      const node = el('div', {
        class: 'tab' + (tab === this.active ? ' active' : '') + (tab.dirty ? ' dirty' : ''), title: tab.path,
        onmousedown: (e) => { if (e.button === 1) { e.preventDefault(); this.close(tab) } },
        onclick: () => this.activate(tab),
      }, el('span', { class: 'label' }, tab.name), tab.changed ? el('span', { class: 'badge' }, '●') : null, close)
      return node
    }))
    this.tabbar.querySelector('.tab.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }

  async close(tab = this.active) {
    if (!tab) return
    if (tab.dirty) {
      const choice = await ask(tab.name, `${tab.name} ${t('has changes not saved. Close it anyway?')}`, [t('Cancel'), t('Don\'t save'), t('Save')])
      if (!choice || choice === t('Cancel')) return
      if (choice === t('Save') && !(await this.save(tab))) return
    }
    const i = this.tabs.indexOf(tab)
    this.tabs.splice(i, 1)
    tab.model?.dispose()
    if (this.active === tab) {
      this.active = null
      const next = this.tabs[i] || this.tabs[i - 1]
      if (next) this.activate(next)
      else { this.show(null); this.onShow?.(false) }
    }
    this.drawTabs()
    this.dirtyChanged()
  }

  // save writes the file back unless it changed on disk since it was read:
  // then the person chooses.
  async save(tab = this.active) {
    if (!tab?.model) return false
    if (tab.kind === 'markdown' && tab.mode === 'view' && this.viewerHandle?.value) {
      const md = this.viewerHandle.value()
      if (md !== tab.model.getValue()) tab.model.pushEditOperations([], [{ range: tab.model.getFullModelRange(), text: md }], () => null)
    }
    let text = tab.model.getValue()
    if (tab.crlf) text = text.replace(/\r?\n/g, '\r\n')
    const data = bytesToB64(new TextEncoder().encode(text))
    try {
      let r = await request('write', { path: tab.path, data, since: tab.mtime || '' })
      if (r.conflict) {
        const choice = await ask(t('Changed on disk'), `${tab.name} ${t('was changed on disk since you opened it — by an agent, most likely. Overwrite it with yours, or reload what is there?')}`, [t('Cancel'), t('Reload'), t('Overwrite')])
        if (choice === t('Reload')) { await this.reload(tab); return false }
        if (choice !== t('Overwrite')) return false
        r = await request('write', { path: tab.path, data, since: '' })
      }
      tab.mtime = r.mtime
      tab.savedVersion = tab.model.getAlternativeVersionId()
      tab.dirty = false
      this.drawTabs()
      this.dirtyChanged()
      toast(`${t('Saved')}: ${tab.name}`)
      return true
    } catch (err) {
      toast(`${t('Could not save')} ${tab.name}: ${err}`, 'error')
      return false
    }
  }

  dirtyChanged() { App.SetDirty(this.tabs.some(x => x.dirty)) }

  // poll rereads a file changed on disk — an agent at work — while it has no
  // changes of yours; one that has is left alone, and saving it asks.
  async poll() {
    if (this.polling || !this.tabs.length) return
    this.polling = true
    try {
      for (const tab of [...this.tabs]) {
        if (tab.dirty) continue
        try {
          const s = await request('stat', { path: tab.path })
          if (s.mtime !== tab.mtime) await this.reload(tab)
        } catch { /* gone, or tend is: the tab stays as it was */ }
      }
    } finally { this.polling = false }
  }

  status() {
    const tab = this.active
    const pos = tab && this.shownCode === tab ? this.ed.getPosition() : null
    this.onStatus?.({
      pos: pos ? `${t('Ln')} ${pos.lineNumber}, ${t('Col')} ${pos.column}` : '',
      lang: tab ? (tab.model && this.shownCode === tab ? tab.model.getLanguageId() : tab.kind) : '',
      enc: tab?.model ? `UTF-8 · ${tab.crlf ? 'CRLF' : 'LF'}` : '',
      tab,
    })
  }

  zoom(delta) {
    this.fontSize = delta === 0 ? 13 : Math.max(8, Math.min(28, this.fontSize + delta))
    localStorage.setItem('tend.editorFont', this.fontSize)
    this.ed.updateOptions({ fontSize: this.fontSize })
  }

  layout() { this.ed.layout() }
}
