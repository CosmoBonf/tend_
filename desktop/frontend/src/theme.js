import { setTermColors } from './paneterm.js'

// The window in the theme chosen on tend's settings screen ([ui.theme]):
// the palette's tokens, herdr's names, which the bridge reads from the same
// palettes tend's terminal draws with, put into the window's colours.
//
// What a palette does not have — the "terminal" theme's colours are the
// terminal's own, and a window has no terminal to defer to — stays as
// style.css has it, so those themes leave the window in its own look.

let shown = ''
// The editor is loaded when first needed (main.js getEditor), so it is
// handed the theme when it comes, and each one after.
let editorHook = null
let last = [{}, false]
export function themeEditor(fn) { editorHook = fn; fn(...last) }

const mix = (a, b, share) => `color-mix(in srgb, ${a} ${share}%, ${b})`

function luminance(hex) {
  const n = parseInt(hex.slice(1), 16)
  return (0.2126 * (n >> 16 & 255) + 0.7152 * (n >> 8 & 255) + 0.0722 * (n & 255)) / 255
}

export function applyPalette(p = {}) {
  const key = JSON.stringify(p)
  if (key === shown) return
  shown = key
  const panel = p.panel_bg
  const vars = {
    '--window': panel,
    '--panel': panel,
    '--panel-2': p.surface0,
    '--base': p.surface_dim || p.active_row_bg,
    '--raised': p.surface1,
    '--border': panel && mix(panel, '#000', 70),
    '--border-soft': p.surface0,
    '--text': p.text,
    '--text-2': p.subtext0,
    '--muted': p.overlay1,
    '--accent': p.accent,
    '--accent-2': p.blue || p.accent,
    '--accent-bg': p.accent && mix(p.accent, 'transparent', 22),
    '--red': p.red,
    '--red-soft': p.red,
    '--orange': p.peach,
    '--yellow': p.yellow,
    '--green': p.green,
  }
  const root = document.documentElement.style
  for (const [name, value] of Object.entries(vars)) {
    if (value) root.setProperty(name, value)
    else root.removeProperty(name)
  }
  const light = !!panel && luminance(panel) > 0.5
  root.setProperty('color-scheme', light ? 'light' : 'dark')
  document.documentElement.classList.toggle('light', light)
  setTermColors(p.surface_dim || p.active_row_bg ? {
    background: p.surface_dim || p.active_row_bg, foreground: p.text, cursor: p.text,
    cursorAccent: p.surface_dim || p.active_row_bg, selectionBackground: p.selection_bg,
  } : {})
  last = [p, light]
  editorHook?.(p, light)
}
