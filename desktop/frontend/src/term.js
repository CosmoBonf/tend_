import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import '@xterm/xterm/css/xterm.css'
import { App, on, b64ToBytes } from './bridge.js'
import { t } from './i18n.js'

// The session, drawn as a terminal draws it: the window runs tend's own
// client through the bridge, so what is here is what the terminal shows —
// every space, pane and scrollback the session has.

// The palette is Breeze Dark's, which tend's own colours sit well on.
const theme = {
  background: '#1b1e20', foreground: '#eff0f1', cursor: '#eff0f1', cursorAccent: '#1b1e20',
  selectionBackground: 'rgba(61,174,233,0.35)',
  black: '#232627', red: '#ed1515', green: '#11d116', yellow: '#f67400', blue: '#1d99f3', magenta: '#9b59b6', cyan: '#1abc9c', white: '#fcfcfc',
  brightBlack: '#7f8c8d', brightRed: '#c0392b', brightGreen: '#1cdc9a', brightYellow: '#fdbc4b', brightBlue: '#3daee9', brightMagenta: '#8e44ad', brightCyan: '#16a085', brightWhite: '#ffffff',
}

export class Term {
  constructor(host, { onTitle, onState, onCode, onLayout, onBottom }) {
    this.host = host
    this.onState = onState
    this.onLayout = onLayout
    this.fontSize = Number(localStorage.getItem('tend.fontSize')) || 13
    this.term = new Terminal({
      allowProposedApi: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--mono'),
      fontSize: this.fontSize,
      lineHeight: 1.0,
      cursorBlink: false,
      scrollback: 0, // tend keeps the scrollback, as a pane's, and scrolls it itself
      macOptionIsMeta: false,
      macOptionClickForcesSelection: true,
      theme,
      linkHandler: { activate: (_e, uri) => App.OpenURL(uri), allowNonHttpProtocols: false },
    })
    this.fit = new FitAddon()
    this.term.loadAddon(this.fit)
    this.term.loadAddon(new Unicode11Addon())
    this.term.unicode.activeVersion = '11'
    this.term.open(host)
    try { this.term.loadAddon(new WebglAddon()) } catch { /* the DOM renderer draws it, slower */ }

    // What tend copies arrives as OSC 52; a page may not write the
    // clipboard unasked, so the window does it.
    this.term.parser.registerOscHandler(52, (data) => {
      const i = data.indexOf(';')
      const b64 = i >= 0 ? data.slice(i + 1) : data
      if (b64 && b64 !== '?') {
        try { App.Copy(new TextDecoder().decode(b64ToBytes(b64))) } catch { }
      }
      return true
    })
    // tend says where its code pane is (cmd/tend/tui_desktop.go): the
    // editor is laid over it, in the middle of the tab, rather than beside
    // the whole session.
    this.term.parser.registerOscHandler(7717, (data) => {
      const [what, place] = data.split(';')
      if (what === 'bottom') onBottom?.(place === 'terminal')
      if (what === 'code') {
        if (place === 'hidden') {
          this.codeHidden = true
        } else {
          const n = (place || '').split(',').map(Number)
          this.code = n.length === 4 && n.every(Number.isFinite) ? { x: n[0], y: n[1], cols: n[2], rows: n[3] } : null
          this.codeHidden = false
        }
        onCode?.()
      }
      return true
    })
    this.term.onTitleChange(title => onTitle?.(title))
    this.term.onData(d => App.Input(d))
    this.term.onBinary(d => App.Input(d))

    on('term', (b64) => this.term.write(b64ToBytes(b64)))
    on('exit', (code) => { this.connected = false; this.onState?.('exit', code) })
    on('bridge-stderr', (line) => { this.stderr = ((this.stderr || '') + line + '\n').slice(-4000) })

    new ResizeObserver(() => this.resize()).observe(host)
  }

  async start(session = '') {
    this.stderr = ''
    this.session = session
    this.resize(true)
    const { cols, rows } = this.term
    this.term.reset()
    try {
      await App.Start(session, cols, rows)
      this.connected = true
      this.onState?.('connected')
      this.term.focus()
    } catch (err) {
      this.connected = false
      this.onState?.('error', String(err))
    }
  }

  resize(quiet) {
    if (!this.host.offsetWidth || !this.host.offsetHeight) return
    try { this.fit.fit() } catch { return }
    // The cells may have changed size with the same count of them, and
    // what is laid over cells has to follow.
    this.onLayout?.()
    const { cols, rows } = this.term
    if (cols !== this.cols || rows !== this.rows) {
      this.cols = cols; this.rows = rows
      if (!quiet && this.connected) App.Resize(cols, rows)
    }
  }

  zoom(delta) {
    this.fontSize = delta === 0 ? 13 : Math.max(8, Math.min(28, this.fontSize + delta))
    localStorage.setItem('tend.fontSize', this.fontSize)
    this.term.options.fontSize = this.fontSize
    this.resize()
  }

  focus() { this.term.focus() }

  // cellBox is where a rectangle of cells is in pixels, relative to el.
  cellBox({ x, y, cols, rows }, el) {
    const screen = this.host.querySelector('.xterm-screen')
    const dims = this.term._core?._renderService?.dimensions?.css?.cell
    if (!screen || !dims?.width) return null
    const s = screen.getBoundingClientRect(), o = el.getBoundingClientRect()
    return {
      left: s.left - o.left + x * dims.width,
      top: s.top - o.top + y * dims.height,
      width: cols * dims.width,
      height: rows * dims.height,
    }
  }
}
