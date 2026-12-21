// The spelling checker: the real hunspell — LibreOffice's — compiled to
// WebAssembly, with the Brazilian Portuguese and English dictionaries. A
// word either knows is right: code is written in both. It runs in a worker
// so a long file is checked without holding the editor.
import { loadModule } from 'hunspell-asm'

let checkers = []
let ready = null
const known = new Map()

async function init(dicts) {
  const factory = await loadModule()
  for (const d of dicts) {
    const [aff, dic] = await Promise.all([fetch(d.aff), fetch(d.dic)].map(p => p.then(r => r.arrayBuffer())))
    const affPath = factory.mountBuffer(new Uint8Array(aff), d.name + '.aff')
    const dicPath = factory.mountBuffer(new Uint8Array(dic), d.name + '.dic')
    checkers.push({ name: d.name, h: factory.create(affPath, dicPath) })
  }
}

function correct(word) {
  let v = known.get(word)
  if (v === undefined) {
    v = checkers.some(c => c.h.spell(word))
    if (known.size > 50000) known.clear()
    known.set(word, v)
  }
  return v
}

self.onmessage = async (e) => {
  const m = e.data
  if (m.type === 'init') {
    ready = init(m.dicts)
    try { await ready; self.postMessage({ type: 'ready' }) } catch (err) { self.postMessage({ type: 'failed', error: String(err?.message || err) + ' | ' + String(err?.stack || '') }) }
    return
  }
  await ready
  if (m.type === 'check') {
    self.postMessage({ type: 'checked', id: m.id, bad: m.words.filter(w => !correct(w)) })
  } else if (m.type === 'suggest') {
    // The dictionary of the word's language first: one with an accent is
    // Portuguese.
    const order = /[à-ÿ]/i.test(m.word) ? [...checkers] : [...checkers].reverse()
    const seen = new Set()
    const out = []
    for (const c of order) for (const s of c.h.suggest(m.word)) if (!seen.has(s)) { seen.add(s); out.push(s) }
    self.postMessage({ type: 'suggested', id: m.id, list: out.slice(0, 8) })
  } else if (m.type === 'add') {
    for (const c of checkers) c.h.addWord(m.word)
    known.set(m.word, true)
  }
}
