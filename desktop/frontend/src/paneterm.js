import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import '@xterm/xterm/css/xterm.css'
import { App, b64ToBytes } from './bridge.js'
import { call } from './session.js'

// One of tend's panes in a terminal of the window's: the agent on the right,
// a terminal at the bottom. tend's server sends the pane's screen whole each
// time (internal/server/serve.go sendScreen), starting at the top left, so
// drawing it is writing it; what is typed goes to that pane and nowhere
// else. The terminal keeps no scrollback of its own: tend keeps the pane's,
// and the wheel asks it for the lines above (pane.screen with an offset).

// The palette is Breeze Dark's, which tend's own colours sit well on.
export const theme = {
  background: '#1b1e20', foreground: '#eff0f1', cursor: '#eff0f1', cursorAccent: '#1b1e20',
  selectionBackground: 'rgba(61,174,233,0.35)',
  black: '#232627', red: '#ed1515', green: '#11d116', yellow: '#f67400', blue: '#1d99f3', magenta: '#9b59b6', cyan: '#1abc9c', white: '#fcfcfc',
  brightBlack: '#7f8c8d', brightRed: '#c0392b', brightGreen: '#1cdc9a', brightYellow: '#fdbc4b', brightBlue: '#3daee9', brightMagenta: '#8e44ad', brightCyan: '#16a085', brightWhite: '#ffffff',
}

// colours is the palette with the theme's over it (theme.js): the
// background, the text and the cursor follow tend's theme; the sixteen
// colours programs ask for stay these, as a terminal's own do under tend.
let colours = { ...theme }
export function setTermColors(over) {
  colours = { ...theme }
  for (const [k, v] of Object.entries(over)) if (v) colours[k] = v
  for (const p of all) p.term.options.theme = colours
}

let fontSize = Number(localStorage.getItem('tend.fontSize')) || 13
const all = new Set()

export class PaneTerm {
  constructor(pane, { onFocus } = {}) {
    this.pane = pane
    this.info = null
    this.offset = 0 // lines back through tend's scrollback; 0 is live
    this.host = document.createElement('div')
    this.host.className = 'paneterm'
    this.host.hidden = true
    this.term = new Terminal({
      allowProposedApi: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--mono'),
      fontSize,
      lineHeight: 1.0,
      cursorBlink: false,
      scrollback: 0,
      macOptionIsMeta: false,
      macOptionClickForcesSelection: true,
      theme: colours,
      linkHandler: { activate: (_e, uri) => App.OpenURL(uri), allowNonHttpProtocols: false },
    })
    this.fit = new FitAddon()
    this.term.loadAddon(this.fit)
    this.term.loadAddon(new Unicode11Addon())
    this.term.unicode.activeVersion = '11'
    this.opened = false

    const send = (d) => {
      if (this.offset) this.live()
      App.Input(this.pane, d)
    }
    this.term.onData(send)
    this.term.onBinary(send)
    this.term.textarea?.addEventListener('focus', () => onFocus?.(this))
    this.host.addEventListener('focusin', () => onFocus?.(this))
    // Copying a selection made here: a page's own copy does not see it.
    this.term.attachCustomKeyEventHandler((e) => {
      if (e.type === 'keydown' && (e.metaKey || e.ctrlKey) && e.key === 'c' && this.term.hasSelection()) {
        App.Copy(this.term.getSelection())
        return false
      }
      return true
    })
    this.term.attachCustomWheelEventHandler((e) => this.wheel(e))
    this.observer = new ResizeObserver(() => this.resize())
    this.observer.observe(this.host)
    all.add(this)
  }

  // mount puts the terminal in place the first time it is shown: xterm
  // measures its cells when it opens, and cannot in an element not laid out.
  mount(parent) {
    if (this.host.parentElement !== parent) parent.append(this.host)
    this.host.hidden = false
    if (!this.opened) {
      this.term.open(this.host)
      try { this.term.loadAddon(new WebglAddon()) } catch { /* the DOM renderer draws it, slower */ }
      this.opened = true
    }
    requestAnimationFrame(() => this.resize())
  }

  hide() { this.host.hidden = true }
  get shown() { return !this.host.hidden && this.opened }

  // write draws a screen tend sent, unless the person is reading back.
  write(b64) {
    if (this.offset) return
    this.last = b64
    if (this.opened) this.term.write(b64ToBytes(b64))
  }

  // setInfo follows what the pane's program asked of its terminal: mouse
  // reports, pastes marked as such, the arrow keys' form. A screen does not
  // carry them, the snapshot does.
  setInfo(info) {
    const before = this.info
    this.info = info
    if (!info) return
    const m = (on, n) => `\x1b[?${n}${on ? 'h' : 'l'}`
    let seq = ''
    const mouse = !!info.mouse, drag = !!info.mouse_drag, motion = !!info.mouse_motion
    if (!before || before.mouse !== info.mouse || before.mouse_drag !== info.mouse_drag || before.mouse_motion !== info.mouse_motion || before.mouse_sgr !== info.mouse_sgr) {
      seq += m(false, 1003) + m(false, 1002) + m(false, 1000)
      if (mouse) seq += m(true, motion ? 1003 : drag ? 1002 : 1000)
      seq += m(mouse && !!info.mouse_sgr, 1006)
    }
    if (!before || before.bracketed_paste !== info.bracketed_paste) seq += m(!!info.bracketed_paste, 2004)
    if (!before || before.app_cursor !== info.app_cursor) seq += m(!!info.app_cursor, 1)
    if (seq) this.term.write(seq)
  }

  // resize fits the terminal to its place and tells tend the pane's size,
  // which is the size its program draws at.
  resize() {
    if (!this.shown || !this.host.offsetWidth || !this.host.offsetHeight) return
    try { this.fit.fit() } catch { return }
    const { cols, rows } = this.term
    if (cols > 1 && rows > 1 && (cols !== this.cols || rows !== this.rows)) {
      this.cols = cols; this.rows = rows
      call('pane.resize', { pane: this.pane, cols, rows }).catch(() => {})
    }
  }

  // wheel: a program that takes the mouse gets it; one on the alternate
  // screen that does not is sent arrow keys (tend's WheelKeys); otherwise
  // the wheel reads back through tend's scrollback.
  wheel(e) {
    const info = this.info || {}
    if (info.mouse) return true
    const lines = Math.max(1, Math.round(Math.abs(e.deltaY) / 30)) * Math.sign(e.deltaY)
    if (!lines) return false
    if (info.wheel_keys) {
      const key = lines < 0 ? (info.app_cursor ? '\x1bOA' : '\x1b[A') : (info.app_cursor ? '\x1bOB' : '\x1b[B')
      App.Input(this.pane, key.repeat(Math.abs(lines)))
      return false
    }
    this.scrollTo(this.offset - lines * 3)
    return false
  }

  async scrollTo(offset) {
    offset = Math.max(0, offset)
    if (offset === this.offset) return
    try {
      const r = await call('pane.screen', { pane: this.pane, offset })
      this.offset = r.offset || 0 // left out when 0: nothing further back
      this.host.classList.toggle('reading', this.offset > 0)
      if (r.ansi) this.term.write(r.ansi)
      if (!this.offset && this.last) this.term.write(b64ToBytes(this.last))
    } catch { }
  }

  live() {
    this.offset = 0
    this.host.classList.remove('reading')
    if (this.last) this.term.write(b64ToBytes(this.last))
  }

  focus() { this.term.focus() }

  dispose() {
    all.delete(this)
    this.observer.disconnect()
    this.term.dispose()
    this.host.remove()
  }
}

// zoom changes the size of every pane's text, as the window's menu asks.
export function zoom(delta) {
  fontSize = delta === 0 ? 13 : Math.max(8, Math.min(28, fontSize + delta))
  localStorage.setItem('tend.fontSize', fontSize)
  for (const p of all) {
    p.term.options.fontSize = fontSize
    p.resize()
  }
}
