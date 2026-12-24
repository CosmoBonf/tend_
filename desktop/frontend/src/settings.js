import { request } from './bridge.js'
import { el, t, toast } from './ui.js'

// tend's settings screen (prefix+s, cmd/tend/settingsui.go) as a tab of the
// window. The rows are the screen's, asked of the bridge, and a choice is
// written to tend's settings file as the screen writes it: there is one
// list and one file, so the window and the terminal cannot disagree about
// what is set.
//
// The language and the theme are the window's too and take effect at once;
// the rest is how tend's terminal looks and behaves, and says so.

const GROUPS = [
  ['both', 'This window and the terminal'],
  ['terminal', 'tend in the terminal'],
  ['session', 'Notifications and the session'],
  ['agents', 'Agent hooks'],
]

export class Settings {
  constructor(body, deps) {
    this.body = body
    this.d = deps
    this.load()
  }
  reload() { this.load() }
  dispose() {}

  async load() {
    let got
    try { got = await request('settings', { params: { op: 'list' } }) } catch (err) {
      this.body.replaceChildren(el('div', { class: 'files-empty' }, String(err)))
      return
    }
    const groups = GROUPS.map(([id, title]) => {
      const rows = got.rows.filter(r => r.group === id)
      if (!rows.length) return null
      return el('section', { class: 'set-group' },
        el('h3', {}, t(title)),
        id === 'terminal' ? el('p', { class: 'set-note' }, t('Seen in tend in the terminal at its next reload: menu → reload config, or ctrl+b R.')) : null,
        ...rows.map(r => this.row(r)))
    })
    this.body.replaceChildren(el('div', { class: 'tool-pane set-pane' },
      el('div', { class: 'set-scroll' },
        el('h2', {}, t('Settings')),
        ...groups,
        el('div', { class: 'set-foot' },
          el('span', {}, t('Written to ') + got.path),
          el('button', { class: 'btn', onclick: () => this.d.openFile(got.path) }, t('Open the file')))))
    )
  }

  row(r) {
    const pick = async (value) => {
      if (value === r.current) return
      try {
        const res = await request('settings', { params: { op: 'set', id: r.id, value } })
        if (res?.said) toast(res.said)
      } catch (err) { toast(String(err).replace(/^Error: /, ''), 'error') }
      await this.d.settingsChanged()
      this.load()
    }
    let control
    if (r.choices.length <= 4) {
      control = el('div', { class: 'segmented small' }, ...r.choices.map(c =>
        el('button', { class: c.value === r.current ? 'on' : '', onclick: () => pick(c.value) }, c.label)))
    } else {
      control = el('select', { class: 'set-select', onchange: (e) => pick(e.target.value) },
        ...r.choices.map(c => el('option', { value: c.value, selected: c.value === r.current ? '' : null }, c.label)))
      control.value = r.current
    }
    return el('div', { class: 'set-row', 'data-setting': r.id }, el('label', {}, r.label), control)
  }
}
