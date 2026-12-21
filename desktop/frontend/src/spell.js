import * as monaco from 'monaco-editor'
import enAff from '../node_modules/dictionary-en/index.aff?url'
import enDic from '../node_modules/dictionary-en/index.dic?url'
import ptAff from '../node_modules/dictionary-pt/index.aff?url'
import ptDic from '../node_modules/dictionary-pt/index.dic?url'
import SpellWorker from './spell-worker.js?worker'
import { t } from './i18n.js'

// Spelling in code, as VS Code's spell checker does it: the words of
// comments and strings, and the parts of names (getUserName is get, User,
// Name), are looked up; keywords, numbers, links and paths are not. A word
// not known is underlined, and the light bulb offers what it could be, or to
// add it to your dictionary.

// Words every program is full of that no dictionary has.
const CODE_WORDS = new Set(`
api apis app apps args argv async await auth bool boolean buf bytes cfg char chars cli cmd config configs const ctx css csv
db dbs dev devs dir dirs dom dto dtos env enum enums eof err errs esm eval exe fetch fn func funcs goroutine goroutines gzip
href html http https idx img impl init inline int ints iter json jsx jwt kwargs len lib libs localhost lookup lookups
md middleware mime mkdir msg msgs mutex namespace nav nil npm num nums obj objs oauth param params pid png ptr pwd px
readme refactor regex regexp repo repos req res rgb rpc runtime sdk sql src stderr stdin stdout str stringify struct structs
svg sync tcp tmp toml tsx txt ui uid uint uri url urls usr utf util utils uuid vals var vars vite webpack websocket wiki xml
yaml yml zsh bash sudo cron cwd gpu cpu ssh ssl tls dns ip ipv json5 eslint prettier tsconfig keyof typeof instanceof
nullable unix posix ascii unicode ansi tty pty stdio println printf sprintf fmt os vm vms webhook webhooks frontend backend
postgres mysql sqlite redis mongo graphql grpc protobuf tend herdr claude codex wails monaco xterm hunspell spellcheck
`.trim().split(/\s+/))

const STORE = 'tend.words'
const mine = new Set(JSON.parse(localStorage.getItem(STORE) || '[]'))

let worker = null
let readyState = 'loading'
let seq = 0
const waiting = new Map()
const listeners = []

export function onSpellState(fn) { listeners.push(fn); fn(readyState) }
function setState(s) { readyState = s; listeners.forEach(f => f(s)) }

export function startSpell() {
  if (worker) return
  worker = new SpellWorker()
  worker.onerror = (e) => { setState('off'); console.error('spelling worker:', e.message || e) }
  worker.onmessage = (e) => {
    const m = e.data
    if (m.type === 'ready') setState('ready')
    else if (m.type === 'failed') { setState('off'); console.error('spelling:', m.error) }
    else { waiting.get(m.id)?.(m); waiting.delete(m.id) }
  }
  const abs = (u) => new URL(u, location.href).href
  worker.postMessage({ type: 'init', dicts: [
    { name: 'pt', aff: abs(ptAff), dic: abs(ptDic) },
    { name: 'en', aff: abs(enAff), dic: abs(enDic) },
  ] })
  for (const w of mine) worker.postMessage({ type: 'add', word: w })
  registerActions()
}

function call(msg) {
  return new Promise(resolve => { const id = ++seq; waiting.set(id, resolve); worker.postMessage({ ...msg, id }) })
}

// --- finding the words ------------------------------------------------------

const WORD = /\p{L}+(?:['’]\p{L}+)*/gu
const SKIP = /(?:https?|ftp|file):\/\/\S+|[\w.+-]+@[\w-]+\.[\w.]+|(?:\.{0,2}\/)?(?:[\w.-]+\/)+[\w.-]*|\b[\w-]+\.(?:js|ts|go|py|rs|md|json|css|html|sql|sh|toml|yaml|yml|txt|csv)\b|\\[nrt]|%[sdvqwxf]|&\w+;|#[0-9a-fA-F]{3,8}\b/g

// Parts of a name: camelCase, PascalCase, ACRONYMWord, snake_case, kebab-case.
function nameParts(name) {
  return name.split(/[_\-$]+/).flatMap(p => p.replace(/([a-zà-ÿ])([A-ZÀ-Þ])/g, '$1 $2').replace(/([A-ZÀ-Þ]+)([A-ZÀ-Þ][a-zà-ÿ])/g, '$1 $2').split(' '))
}

function worth(w) {
  if (w.length < 3) return false
  if (w === w.toUpperCase()) return false // an acronym, a constant
  const low = w.toLowerCase()
  if (CODE_WORDS.has(low) || mine.has(w) || mine.has(low)) return false
  return true
}

// words lists every word to check in a model, with where it is.
function words(model) {
  const lang = model.getLanguageId()
  const text = model.getValue()
  const out = []
  const scan = (lineNo, startCol, str, split) => {
    const clean = str.replace(SKIP, m => ' '.repeat(m.length))
    for (const m of clean.matchAll(WORD)) {
      if (split) {
        let off = 0
        for (const part of nameParts(m[0])) {
          const at = m[0].indexOf(part, off)
          off = at + part.length
          if (worth(part)) out.push({ word: part, line: lineNo, col: startCol + m.index + at })
        }
      } else if (worth(m[0])) {
        out.push({ word: m[0], line: lineNo, col: startCol + m.index })
      }
    }
  }
  const lines = text.split('\n')
  if (lines.length > 30000) return out
  if (lang === 'plaintext' || lang === 'markdown') {
    lines.forEach((l, i) => scan(i + 1, 1, l, false))
    return out
  }
  const tokens = monaco.editor.tokenize(text, lang)
  tokens.forEach((lineTokens, i) => {
    const line = lines[i] || ''
    lineTokens.forEach((tok, j) => {
      const end = j + 1 < lineTokens.length ? lineTokens[j + 1].offset : line.length
      const piece = line.slice(tok.offset, end)
      const type = tok.type
      if (/comment|string/.test(type)) scan(i + 1, tok.offset + 1, piece, true)
      else if (/^(identifier|type\.identifier|type|variable|attribute\.name)(\.|$)/.test(type) || type === '' || type === 'source') scan(i + 1, tok.offset + 1, piece, true)
    })
  })
  return out
}

// --- checking a model --------------------------------------------------------

const timers = new WeakMap()
let counter = () => {}
export function onSpellCount(fn) { counter = fn }

export function watchModel(model) {
  const run = async () => {
    if (readyState !== 'ready' || model.isDisposed()) return
    const found = words(model)
    const unique = [...new Set(found.map(f => f.word))]
    const { bad } = await call({ type: 'check', words: unique })
    if (model.isDisposed()) return
    const badSet = new Set(bad)
    const markers = found.filter(f => badSet.has(f.word)).map(f => ({
      severity: monaco.MarkerSeverity.Info,
      message: `“${f.word}” ${t('is not in the dictionary')}`,
      source: t('spelling'),
      code: 'spell',
      startLineNumber: f.line, startColumn: f.col, endLineNumber: f.line, endColumn: f.col + f.word.length,
    }))
    monaco.editor.setModelMarkers(model, 'spell', markers)
    counter(model, markers.length)
  }
  const schedule = () => { clearTimeout(timers.get(model)); timers.set(model, setTimeout(run, 450)) }
  model._tendSpell = schedule
  model.onDidChangeContent(schedule)
  model.onDidChangeLanguage?.(schedule)
  onSpellState(s => s === 'ready' && schedule())
}

export function recheckAll() {
  for (const m of monaco.editor.getModels()) m._tendSpell?.()
}

let registered = false
function registerActions() {
  if (registered) return
  registered = true
  monaco.editor.registerCommand('tend.addWord', (_accessor, word) => {
    mine.add(word)
    localStorage.setItem(STORE, JSON.stringify([...mine]))
    worker.postMessage({ type: 'add', word })
    for (const m of monaco.editor.getModels()) {
      const left = monaco.editor.getModelMarkers({ resource: m.uri, owner: 'spell' }).filter(x => m.getValueInRange(x) !== word)
      monaco.editor.setModelMarkers(m, 'spell', left)
      counter(m, left.length)
    }
  })
  monaco.languages.registerCodeActionProvider('*', {
    async provideCodeActions(model, _range, context) {
      const actions = []
      for (const marker of context.markers.filter(m => m.code === 'spell')) {
        const word = model.getValueInRange(marker)
        const { list } = await call({ type: 'suggest', word })
        for (const s of list.slice(0, 6)) {
          actions.push({
            title: `${t('Change to')} “${s}”`, kind: 'quickfix', diagnostics: [marker], isPreferred: actions.length === 0,
            edit: { edits: [{ resource: model.uri, versionId: model.getVersionId(), textEdit: { range: marker, text: s } }] },
          })
        }
        actions.push({ title: `${t('Add to dictionary')}: “${word}”`, kind: 'quickfix', diagnostics: [marker], command: { id: 'tend.addWord', title: t('Add to dictionary'), arguments: [word] } })
      }
      return { actions, dispose() {} }
    },
  })
}
