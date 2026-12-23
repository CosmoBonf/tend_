import { request } from './bridge.js'
import { menu, prompt, t, toast } from './ui.js'

// What the window knows of the git of a space's folder: its repositories,
// each with its branch, the one picked, and who the work goes out as.
//
// A space's folder is often no repository but a folder of them — the
// owner's projects are each an api and a front side by side — so there is
// no one branch for a space. As the files panel does (explorer/repos.go),
// the window lists every repository there and acts on the one picked; the
// status bar shows that one's branch.

const repoCache = new Map() // dir → { at, value: Promise<{root, repos}> }
const accountCache = new Map() // top → { at, value: Promise<account> }
const listeners = new Set()

export function onGitChange(fn) { listeners.add(fn); return () => listeners.delete(fn) }
// changed forgets what was read and tells whoever shows it: after a
// switch, a commit, a new branch.
export function gitChanged() {
  repoCache.clear()
  for (const fn of listeners) fn()
}

function cached(map, key, ttl, ask) {
  const hit = map.get(key)
  if (hit && Date.now() - hit.at < ttl) return hit.value
  const value = ask().catch(err => { map.delete(key); throw err })
  map.set(key, { at: Date.now(), value })
  return value
}

export function reposOf(dir) {
  if (!dir) return Promise.resolve({ root: '', repos: [] })
  return cached(repoCache, dir, 15000, () => request('git', { params: { op: 'repos', dir } }))
}

export function accountOf(top) {
  return cached(accountCache, top, 5 * 60000, () => request('git', { params: { op: 'account', dir: top } }))
}

// chosen is the repository picked for a folder: remembered, else the only
// one, else the first.
export function chosen(dir, repos) {
  const want = localStorage.getItem('tend.ws.repo:' + dir)
  return repos.find(r => r.top === want) || repos[0] || null
}
export function choose(dir, top) {
  localStorage.setItem('tend.ws.repo:' + dir, top)
  for (const fn of listeners) fn()
}

export function branchText(r) {
  if (!r) return ''
  return '⎇ ' + (r.branch || t('(no branch)')) + (r.ahead ? ` ↑${r.ahead}` : '') + (r.behind ? ` ↓${r.behind}` : '')
}

// branchMenu is the branches of a repository to switch to, and a new one,
// as the files panel's branch picker offers them.
export async function branchMenu(top, x, y, fail = (err) => toast(String(err), 'error')) {
  let list
  try { list = await request('git', { params: { op: 'branches', dir: top } }) } catch (err) { fail(err); return }
  const go = (params, doing) => {
    if (doing) toast(doing)
    request('git', { params: { dir: top, op: 'switch', ...params } }).then(() => { gitChanged(); toast(t('On ') + params.branch) }, fail)
  }
  const local = list.filter(b => !b.remote)
  const remote = list.filter(b => b.remote)
  menu([
    { label: t('New branch...'), action: () => newBranch(top, fail) },
    '-',
    ...local.map(b => ({ label: (b.current ? '● ' : '   ') + b.name, disabled: b.current, action: () => go({ branch: b.name }) })),
    remote.length ? '-' : null,
    remote.length ? { label: t('Remote branches'), sub: remote.map(b => ({ label: b.name, action: () => go({ branch: b.name, remote: true }) })) } : null,
  ].filter(Boolean), x, y)
}

export async function newBranch(top, fail = (err) => toast(String(err), 'error')) {
  const name = await prompt(t('New branch'), '', t('Name'))
  if (!name) return
  try {
    await request('git', { params: { dir: top, op: 'switch', branch: name.trim(), new: true } })
    gitChanged()
    toast(t('On ') + name.trim())
  } catch (err) { fail(err) }
}
