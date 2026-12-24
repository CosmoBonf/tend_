import { App, request } from './bridge.js'
import { el, t, menu, prompt, confirm, toast, humanSize } from './ui.js'
import { icons } from './icons.js'
import { call } from './session.js'
import { reposOf, accountOf, chosen, choose, branchMenu, newBranch, onGitChange, gitChanged } from './gitstate.js'

// The tools of tend's toolbar (internal/ui/toolbar.go), each a tab of the
// window's middle: the agents, the conversations, GitHub, the CI, git, the
// errors, the tickets, the browser and the context. Each asks what tend's
// own panel asks — the server's methods, or the files panel's and the
// trackers' code through the bridge — so the window and the terminal say
// the same about a project.
//
// "To the agent" is tend's too: the text goes into the context and is
// typed into the agent's pane from there, inert, for the person to read
// over and send (tui_errors.go fixError). Nothing is submitted for them.

const ago = (secs) => {
  if (!secs) return ''
  const s = Math.max(0, Date.now() / 1000 - secs)
  if (s < 60) return t('now')
  if (s < 3600) return Math.floor(s / 60) + ' min'
  if (s < 86400) return Math.floor(s / 3600) + ' h'
  return Math.floor(s / 86400) + ' d'
}
const since = (iso) => iso ? ago(Date.parse(iso) / 1000) : ''

function bar(...children) { return el('div', { class: 'tool-bar' }, ...children) }
function seg(options, value, onpick) {
  return el('div', { class: 'segmented small' }, ...options.map(([v, label]) =>
    el('button', { class: v === value ? 'on' : '', onclick: () => onpick(v) }, label)))
}
function searchBox(placeholder, value, oninput) {
  let timer = 0
  const input = el('input', { class: 'tool-search', placeholder, spellcheck: 'false' })
  input.value = value || ''
  input.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(() => oninput(input.value.trim()), 350) })
  return input
}
function pre(text, cls = '') { return el('pre', { class: 'tool-pre ' + cls }, text) }
function empty(text) { return el('div', { class: 'files-empty' }, text) }
function md(text) { return el('div', { class: 'tool-md' }, text || '') }

// Tool is one tab: a list on the left and what is picked on the right.
class Tool {
  constructor(body, deps) {
    this.body = body
    this.d = deps
    this.head = el('div', { class: 'tool-head' })
    this.list = el('div', { class: 'tool-list' })
    this.detail = el('div', { class: 'tool-detail' })
    this.line = el('div', { class: 'tool-status' })
    body.replaceChildren(el('div', { class: 'tool-pane' }, this.head, el('div', { class: 'tool-split' }, this.list, this.detail), this.line))
    this.detail.replaceChildren(empty(t('Pick something on the left.')))
  }
  say(text, bad = false) { this.line.textContent = text || ''; this.line.classList.toggle('bad', !!bad) }
  reload() { this.load?.() }
  async guard(work, doing) {
    if (doing) this.say(doing)
    try { const r = await work(); if (doing) this.say(''); return r } catch (err) { this.say(String(err).replace(/^Error: /, ''), true) }
  }
  // toAgent hands text to the agent of the space shown, as tend's panels
  // do: into the context, then typed into its pane, not submitted.
  async toAgent(source, title, url, text) {
    const pane = this.d.agentPane()
    if (!pane) { this.say(t('No agent in the space shown to hand it to.'), true); return }
    await this.guard(async () => {
      const item = await call('context.add', { kind: 'text', source, title, url, text })
      await call('context.send', { pane: pane.id, ids: [item.id] })
      toast(t('Typed into ') + (pane.display || pane.agent || pane.title) + t(': read it over and send it.'))
    })
  }
  dispose() {}
}

// --- agents ----------------------------------------------------------------

class Agents extends Tool {
  constructor(body, deps) { super(body, deps); this.load() }
  async load() {
    this.head.replaceChildren(bar(el('b', {}, t('Agents')), el('span', { class: 'grow' }),
      el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    const res = await this.guard(() => call('agents.catalog'), t('looking for the agents installed here…'))
    if (!res) return
    const agents = res.agents.filter(a => a.kind !== 'memory')
    const memory = res.agents.filter(a => a.kind === 'memory')
    const row = (a) => el('div', { class: 'tool-row' + (a.installed ? '' : ' off') },
      el('span', { class: 'state-dot ' + (a.installed ? 'done' : 'none') }),
      el('div', { class: 'tool-main' }, el('b', {}, a.name), el('span', { class: 'muted' }, a.installed ? (a.version || t('installed')) + (a.path ? ' · ' + a.path : '') : (a.description || ''))),
      a.installed
        ? el('button', { class: 'plain', onclick: () => this.d.startAgent(a) }, t('Start'))
        : a.install_command
          ? el('button', { class: 'primary', title: a.install_command, onclick: () => this.install(a) }, t('Install'))
          : el('span', { class: 'muted' }, a.missing ? t('needs ') + a.missing : ''))
    this.list.replaceChildren(...agents.map(row), memory.length ? el('div', { class: 'space-group' }, t('Memory')) : null, ...memory.map(row))
    this.detail.replaceChildren(el('div', { class: 'tool-md' }, t('Install runs the command in a tab of the space shown, where you watch it and answer it; it goes on as a shell, so the agent just installed can be run there.')))
  }
  async install(a) {
    if (!await confirm(t('Install ') + a.name + '?', a.install_command, t('Install'))) return
    await this.guard(async () => {
      const spec = await request('install-command', { id: a.id })
      await this.d.runInTab(spec.name, { command: spec.command, title: spec.name })
    })
  }
}

// --- sessions: the agents' conversations -------------------------------------

class Sessions extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.query = ''
    this.picked = new Set()
    this.head.replaceChildren(bar(el('b', {}, t('Conversations')), searchBox(t('Search the conversations'), '', (q) => { this.query = q.toLowerCase(); this.draw() }),
      el('span', { class: 'grow' }),
      el('button', { class: 'plain', onclick: () => this.deletePicked() }, t('Delete picked')),
      el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    this.load()
  }
  async load() {
    const res = await this.guard(() => call('agent_sessions.list'), t('reading the conversations…'))
    this.items = res?.sessions || []
    this.draw()
  }
  draw() {
    const shown = (this.items || []).filter(s => !this.query || (s.title || '').toLowerCase().includes(this.query) || (s.dir || '').toLowerCase().includes(this.query))
    this.list.replaceChildren(...shown.map(s => el('div', {
      class: 'tool-row' + (this.cur === s.id ? ' selected' : ''),
      onclick: () => { this.cur = s.id; this.draw(); this.show(s) },
      ondblclick: () => this.resume(s),
    },
    el('input', { type: 'checkbox', checked: this.picked.has(s.id) || null, disabled: s.pane ? true : null, title: s.pane ? t('open in a pane: not deleted') : '', onclick: (e) => { e.stopPropagation(); if (e.target.checked) this.picked.add(s.id); else this.picked.delete(s.id) } }),
    el('span', { class: 'state-dot ' + (s.pane ? 'working' : 'none'), title: s.pane ? t('open in a pane') : '' }),
    el('div', { class: 'tool-main' }, el('b', {}, s.title || s.id), el('span', { class: 'muted' }, `${s.agent} · ${s.dir || ''} · ${s.prompts} ${t('prompts')} · ${humanSize(s.size)}`)),
    el('span', { class: 'muted' }, ago(s.modified)))))
    if (!shown.length) this.list.append(empty(t('No conversations')))
  }
  show(s) {
    this.detail.replaceChildren(
      el('h3', {}, s.title || s.id),
      el('div', { class: 'tool-kv' }, el('span', {}, t('Agent')), el('span', {}, s.agent), el('span', {}, t('Folder')), el('span', {}, s.dir || ''), el('span', {}, t('Last written')), el('span', {}, new Date(s.modified * 1000).toLocaleString()), el('span', {}, 'id'), el('span', {}, s.id)),
      s.unreachable ? el('p', { class: 'bad' }, t('cannot resume here: ') + s.unreachable) : null,
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.resume(s) }, s.pane ? t('Go to it') : t('Resume')),
        s.pane ? null : el('button', { class: 'plain', onclick: () => this.remove([s.id]) }, t('Delete'))))
  }
  async resume(s) {
    if (s.pane) { this.d.showPane(s.pane); return }
    const r = await this.guard(() => request('resume-command', { params: { agent: s.agent, id: s.id, dir: s.dir } }))
    if (!r) return
    if (s.unreachable) { App.Copy(r.typed); this.say(t('cannot resume here: ') + s.unreachable + t(' — copied what resumes it where it can.'), true); return }
    let name = s.title || s.agent
    if (name.length > 24) name = name.slice(0, 23) + '…'
    await this.guard(() => this.d.runInTab(name, { command: r.command, dir: s.dir, agent: s.agent }))
  }
  deletePicked() { if (this.picked.size) this.remove([...this.picked]) }
  async remove(ids) {
    if (!await confirm(t('Delete the conversations?'), `${ids.length} ${t('conversations')}\n\n${t('This cannot be undone.')}`, t('Delete'))) return
    const r = await this.guard(() => call('agent_sessions.delete', { ids }))
    if (r?.kept && Object.keys(r.kept).length) this.say(Object.entries(r.kept).map(([id, why]) => `${id}: ${why}`).join(' · '), true)
    this.picked.clear()
    this.load()
  }
}

// --- GitHub: issues and pull requests ------------------------------------------

class GitHub extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.kind = 'issues'
    this.filter = 0
    this.query = ''
    this.load()
  }
  drawHead() {
    const filters = this.kind === 'issues'
      ? [[0, t('Open')], [1, t('Assigned to me')], [2, t('Created by me')], [3, t('Closed')]]
      : [[0, t('Open')], [1, t('Mine')], [2, t('To review')], [3, t('Closed')]]
    this.head.replaceChildren(bar(
      seg([['issues', 'Issues'], ['prs', 'Pull requests']], this.kind, (k) => { this.kind = k; this.filter = 0; this.load() }),
      seg(filters, this.filter, (f) => { this.filter = f; this.load() }),
      searchBox(t('Search GitHub'), this.query, (q) => { this.query = q; this.load() }),
      el('span', { class: 'grow' }),
      el('span', { class: 'muted' }, this.repo || ''),
      this.kind === 'issues' ? el('button', { class: 'plain', onclick: () => this.create() }, t('New issue')) : null,
      el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
  }
  async load() {
    this.drawHead()
    const pane = this.d.agentPane() || this.d.anyPane()
    if (!pane) { this.list.replaceChildren(empty(t('No pane in the space shown: GitHub is asked about the project a pane works in.'))); return }
    const res = await this.guard(() => call(this.kind === 'issues' ? 'github.issues' : 'github.prs', { pane: pane.id, filter: this.filter, query: this.query }), t('asking GitHub…'))
    if (!res) return
    this.repo = res.repo
    this.drawHead()
    const items = (this.kind === 'issues' ? res.issues : res.prs) || []
    this.list.replaceChildren(...items.map(i => el('div', {
      class: 'tool-row' + (this.cur === i.number ? ' selected' : ''),
      onclick: () => { this.cur = i.number; this.load2(i) },
    },
    el('span', { class: 'gh-state ' + (i.draft ? 'draft' : i.state?.toLowerCase()) }, i.state === 'OPEN' || i.state === 'open' ? '●' : '✓'),
    el('div', { class: 'tool-main' }, el('b', {}, `#${i.number} ${i.title}`),
      el('span', { class: 'muted' }, [i.author, ...(i.labels || [])].filter(Boolean).join(' · ') + (this.kind === 'prs' ? ` · ${i.head} → ${i.base}` + (i.fail ? ` · ✗${i.fail}` : '') + (i.pending ? ` · ●${i.pending}` : '') + (i.pass ? ` · ✓${i.pass}` : '') : ` · 💬 ${i.comments}`)),
    ),
    el('span', { class: 'muted' }, ago(i.updated)))))
    if (!items.length) this.list.append(empty(t('Nothing here')))
  }
  async load2(i) {
    for (const r of this.list.children) r.classList.remove('selected')
    const repo = i.repo || this.repo
    const res = await this.guard(() => call(this.kind === 'issues' ? 'github.issue' : 'github.pr', { repo, number: i.number }), t('reading…'))
    if (!res) return
    const text = `#${res.number} ${res.title}\n${res.url}\n\n${res.body || ''}`
    const comment = el('textarea', { class: 'tool-input', rows: 3, placeholder: t('Write a comment') })
    const open = /open/i.test(res.state)
    this.detail.replaceChildren(
      el('h3', {}, `#${res.number} ${res.title}`),
      el('div', { class: 'muted' }, `${res.state} · ${res.author || ''}` + (this.kind === 'prs' ? ` · ${res.head} → ${res.base} · +${res.additions} −${res.deletions} · ${res.files} ${t('files')}` : '')),
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.toAgent('github', `#${res.number} ${res.title}`, res.url, text) }, t('To the agent')),
        el('button', { class: 'plain', onclick: () => App.OpenURL(res.url) }, t('Open on GitHub')),
        this.kind === 'issues' ? el('button', { class: 'plain', onclick: () => this.setState(repo, res, open ? 'closed' : 'open') }, open ? t('Close issue') : t('Reopen')) : null,
        this.kind === 'prs' && open ? el('button', { class: 'plain', onclick: () => this.prAction(repo, res, res.draft ? 'ready' : 'merge') }, res.draft ? t('Ready for review') : t('Merge')) : null,
        this.kind === 'prs' ? el('button', { class: 'plain', onclick: () => this.prAction(repo, res, open ? 'close' : 'reopen') }, open ? t('Close') : t('Reopen')) : null),
      this.kind === 'prs' && res.checks?.length ? el('div', { class: 'tool-checks' }, ...res.checks.map(c => el('div', {}, `${c.state === 'SUCCESS' || c.state === 'success' ? '✓' : c.state === 'FAILURE' || c.state === 'failure' ? '✗' : '●'} ${c.name}`))) : null,
      md(res.body || t('(no description)')),
      ...(res.thread || []).map(c => el('div', { class: 'tool-comment' }, el('div', { class: 'muted' }, `${c.author} · ${ago(c.created)}`), md(c.body))),
      comment,
      el('div', { class: 'row' }, el('button', { class: 'plain', onclick: async () => {
        if (!comment.value.trim()) return
        const ok = await this.guard(() => call(this.kind === 'issues' ? 'github.issue.comment' : 'github.pr.action', this.kind === 'issues' ? { repo, number: res.number, body: comment.value } : { repo, number: res.number, action: 'comment', body: comment.value }), t('sending…'))
        if (ok !== undefined) this.load2(i)
      } }, t('Comment'))))
  }
  async prAction(repo, res, action) {
    if ((action === 'merge' || action === 'close') && !await confirm(action === 'merge' ? t('Merge the pull request?') : t('Close the pull request?'), `#${res.number} ${res.title}`, action === 'merge' ? t('Merge') : t('Close'))) return
    await this.guard(() => call('github.pr.action', { repo, number: res.number, action, method: action === 'merge' ? 'squash' : undefined }), t('asking GitHub…'))
    this.load()
  }
  async setState(repo, res, state) {
    await this.guard(() => call('github.issue.state', { repo, number: res.number, state }))
    this.load()
  }
  async create() {
    const title = await prompt(t('New issue'), '', t('Title'))
    if (!title) return
    const r = await this.guard(() => call('github.issue.create', { repo: this.repo, title, body: '' }), t('creating…'))
    if (r) { toast(`#${r.number}`); this.load() }
  }
}

// --- the CI: GitHub Actions' runs of the branch ---------------------------------

const ciMark = (status, conclusion) => status !== 'completed' ? ['●', 'working'] : conclusion === 'success' ? ['✓', 'done'] : conclusion === 'skipped' || conclusion === 'cancelled' ? ['–', 'none'] : ['✗', 'blocked']

class CI extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.open = new Set()
    this.jobs = new Map()
    this.off = onGitChange(() => { if (this.body.isConnected) this.load() })
    this.load()
    this.timer = setInterval(() => { if (document.hasFocus() && this.body.isConnected && !this.body.hidden && this.running) this.load(true) }, 10000)
  }
  async load(quiet) {
    // The CI of the repository picked, as the Git view's: a folder of
    // projects has one CI a repository.
    //
    // Only the last load is drawn: a space left behind answers late —
    // a repository on GitHub is slower than one that is not — and was
    // drawn over the space switched to.
    const gen = this.gen = (this.gen || 0) + 1
    const folder = this.d.currentDir()
    const found = await reposOf(folder).catch(() => null)
    if (gen !== this.gen) return
    const repos = found?.repos || []
    const picked = chosen(folder, repos)
    const dir = picked?.top || folder
    const pick = repos.length > 1
      ? el('select', { class: 'field small', onchange: (e) => choose(folder, e.target.value) },
        ...repos.map(x => { const o = el('option', { value: x.top }, `${x.name} · ${x.branch || '?'}`); if (x.top === dir) o.selected = true; return o }))
      : null
    this.head.replaceChildren(bar(el('b', {}, 'CI'), pick, el('span', { class: 'muted' }, this.view ? `${this.view.slug} · ${this.view.branch}` : dir), el('span', { class: 'grow' }),
      el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    if (!dir) { this.list.replaceChildren(empty(t('No folder for this space'))); return }
    const v = await this.guard(() => request('ci', { params: { op: 'runs', dir } }), quiet ? '' : t('asking GitHub…'))
    if (!v || gen !== this.gen) return
    this.view = v
    this.running = v.runs.some(r => r.status !== 'completed')
    this.head.querySelector('.muted').textContent = `${v.slug} · ${v.branch}`
    const rows = []
    for (const r of v.runs) {
      const [mark, cls] = ciMark(r.status, r.conclusion)
      rows.push(el('div', { class: 'tool-row', onclick: () => this.toggle(r) },
        el('span', { class: 'ci-mark ' + cls }, mark),
        el('div', { class: 'tool-main' }, el('b', {}, `${r.workflowName} · ${r.displayTitle}`), el('span', { class: 'muted' }, `${r.event} · ${(r.headSha || '').slice(0, 7)}${r.headSha === v.head ? ' · ' + t('this commit') : ''}`)),
        el('span', { class: 'muted' }, since(r.createdAt)),
        el('button', { class: 'tool', title: t('More'), html: icons.menu, onclick: (e) => { e.stopPropagation(); menu([
          { label: r.conclusion === 'failure' ? t('Run the failed jobs again') : t('Run again'), action: () => this.rerun(r) },
          { label: t('Open on GitHub'), action: () => App.OpenURL(r.url) },
        ], e.clientX, e.clientY) } })))
      if (this.open.has(r.databaseId)) for (const j of this.jobs.get(r.databaseId) || []) {
        const [jm, jc] = ciMark(j.status, j.conclusion)
        rows.push(el('div', { class: 'tool-row sub', onclick: () => this.showJob(r, j) },
          el('span', { class: 'ci-mark ' + jc }, jm), el('div', { class: 'tool-main' }, el('span', {}, j.name)), el('span', { class: 'muted' }, since(j.completedAt || j.startedAt))))
      }
    }
    this.list.replaceChildren(...rows)
    if (!rows.length) this.list.append(empty(t('No runs of this branch')))
  }
  async toggle(r) {
    if (this.open.has(r.databaseId)) { this.open.delete(r.databaseId); this.load(true); return }
    const jobs = await this.guard(() => request('ci', { params: { op: 'jobs', slug: this.view.slug, run: r.databaseId } }), t('reading the jobs…'))
    if (!jobs) return
    this.jobs.set(r.databaseId, jobs)
    this.open.add(r.databaseId)
    this.load(true)
  }
  async showJob(r, j) {
    const steps = el('div', { class: 'tool-checks' }, ...(j.steps || []).map(s => { const [m] = ciMark(s.status, s.conclusion); return el('div', {}, `${m} ${s.number}. ${s.name}`) }))
    this.detail.replaceChildren(el('h3', {}, j.name), el('div', { class: 'muted' }, `${r.workflowName} · ${j.conclusion || j.status}`),
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.log(j, 'agent') }, t('Log to the agent')),
        el('button', { class: 'plain', onclick: () => this.log(j, 'show') }, t('Show the log')),
        el('button', { class: 'plain', onclick: () => this.log(j, 'copy') }, t('Copy the log')),
        el('button', { class: 'plain', onclick: () => App.OpenURL(j.url) }, t('Open on GitHub'))),
      steps)
  }
  async log(j, what) {
    if (j.status !== 'completed') { this.say(t('the log is GitHub\'s once the job ends'), true); return }
    const r = await this.guard(() => request('ci', { params: { op: 'log', slug: this.view.slug, job: j.databaseId } }), t('reading the log of ') + j.name + '…')
    if (!r) return
    if (what === 'copy') { App.Copy(r.text); toast(t('copied the log')); return }
    if (what === 'agent') {
      const lines = r.text.split('\n')
      const from = Math.max(0, (r.line || lines.length) - 60)
      this.toAgent('ci', j.name, j.url, `${t('This CI job failed')}: ${j.name}\n${j.url}\n\n` + lines.slice(from, from + 120).join('\n'))
      return
    }
    const p = pre(r.text, 'log')
    this.detail.append(p)
    if (r.line) requestAnimationFrame(() => { p.scrollTop = Math.max(0, (r.line - 5) * 16) })
  }
  async rerun(r) {
    await this.guard(() => request('ci', { params: { op: 'rerun', slug: this.view.slug, run: r.databaseId, failed: r.conclusion === 'failure' } }), t('asking GitHub to run it again…'))
    this.load()
  }
  dispose() { clearInterval(this.timer); this.off() }
}

// --- git: changes, commit, branch, history --------------------------------------

class GitTool extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.off = onGitChange(() => { if (this.body.isConnected) this.load() })
    this.load()
  }
  // ask asks git of the repository picked: in a folder of projects, the
  // one chosen at the top.
  ask(params) { return request('git', { params: { dir: this.top, ...params } }) }
  async load() {
    // Only the last load is drawn, as the CI's: a slow answer for the
    // space left behind does not land on the one switched to.
    const gen = this.gen = (this.gen || 0) + 1
    const dir = this.d.currentDir()
    const found = await this.guard(() => reposOf(dir))
    if (!found || gen !== this.gen) return
    this.repos = found.repos
    const r = chosen(dir, this.repos)
    if (!r) {
      this.head.replaceChildren(bar(el('b', {}, 'Git'), el('span', { class: 'muted' }, dir)))
      this.list.replaceChildren(empty(t('No git repository in this folder, nor in the folders under it.')))
      this.detail.replaceChildren()
      return
    }
    this.top = r.top
    const v = await this.guard(() => this.ask({ op: 'status' }))
    if (gen !== this.gen) return
    this.v = v
    // The repositories of the folder, each with its branch: which one the
    // rest of the view is about.
    const pick = this.repos.length > 1
      ? el('select', { class: 'field small', title: t('Repository'), onchange: (e) => choose(dir, e.target.value) },
        ...this.repos.map(x => { const o = el('option', { value: x.top }, `${x.name} · ${x.branch || '?'}${x.changes ? ' · ' + x.changes + '✎' : ''}`); if (x.top === r.top) o.selected = true; return o }))
      : el('span', { class: 'git-repo' }, r.name)
    const branch = el('button', { class: 'git-branch', title: t('Switch branch'), onclick: (e) => { const b = e.currentTarget.getBoundingClientRect(); branchMenu(this.top, b.left, b.bottom, (err) => this.say(String(err), true)) } },
      (v?.branch || t('(no branch)')) + ' ▾')
    const who = el('div', { class: 'git-who muted' }, t('reading who you are…'))
    this.head.replaceChildren(
      bar(el('b', {}, 'Git'), pick, el('span', { class: 'muted' }, '⎇'), branch,
        v ? el('span', { class: 'muted' }, (v.ahead ? `↑${v.ahead} ` : '') + (v.behind ? `↓${v.behind} ` : '') + (v.upstream ? v.upstream : t('not published'))) : null,
        el('button', { class: 'plain', onclick: () => newBranch(this.top, (err) => this.say(String(err), true)) }, '+ ' + t('New branch')),
        el('span', { class: 'grow' }),
        el('button', { class: 'plain', onclick: () => this.history() }, t('History')),
        el('button', { class: 'plain', title: t('Pull and push the branch'), onclick: () => this.sync() }, t('Sync')),
        el('button', { class: 'plain', onclick: () => { gitChanged() } }, t('Refresh'))),
      who)
    accountOf(this.top).then(a => {
      who.replaceChildren(
        el('span', {}, t('Commits as') + ' '), el('b', {}, a.name || t('(no user.name)')), a.email ? ` <${a.email}>` : '',
        el('span', {}, '  ·  ' + (a.host || 'GitHub') + ': '),
        a.login ? el('b', {}, a.login) : el('span', { class: 'bad' }, a.problem || t('not signed in')),
        a.others?.length ? el('span', {}, `  (${t('also')}: ${a.others.join(', ')} — gh auth switch)`) : '')
    }, () => { who.textContent = '' })
    if (!v) return
    const staged = v.changes.filter(c => c.staged)
    const changed = v.changes.filter(c => c.unstaged || c.untracked || c.conflict)
    const row = (c, isStaged) => el('div', { class: 'tool-row', onclick: () => this.diff(c, isStaged) },
      el('span', { class: 'git-letter ' + (c.conflict ? 'conflict' : c.untracked ? 'new' : '') }, c.conflict ? '!' : c.untracked ? 'U' : (isStaged ? c.index : c.work)),
      el('div', { class: 'tool-main' }, el('span', {}, c.path)),
      isStaged
        ? el('button', { class: 'tool', title: t('Unstage'), onclick: (e) => { e.stopPropagation(); this.op({ op: 'unstage', path: c.path }) } }, '−')
        : el('button', { class: 'tool', title: t('Stage'), onclick: (e) => { e.stopPropagation(); this.op({ op: 'stage', path: c.path }) } }, '+'),
      !isStaged && !c.untracked ? el('button', { class: 'tool', title: t('Discard the change'), onclick: async (e) => { e.stopPropagation(); if (await confirm(t('Discard the change?'), c.path, t('Discard'))) this.op({ op: 'discard', path: c.path }) } }, '↺') : null)
    const msg = el('textarea', { class: 'tool-input', rows: 2, placeholder: t('Commit message') + ` (${v.branch || ''})` })
    this.list.replaceChildren(
      el('div', { class: 'git-commit' }, msg, el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: async () => {
          if (!msg.value.trim()) { this.say(t('a commit needs a message'), true); return }
          if (!staged.length) await this.op({ op: 'stage-all' }, true)
          await this.op({ op: 'commit', message: msg.value.trim() })
        } }, (staged.length ? t('Commit') : t('Commit all')) + ` → ${v.branch || ''}`))),
      el('div', { class: 'space-group' }, `${t('Staged')} (${staged.length})`), ...staged.map(c => row(c, true)),
      el('div', { class: 'space-group' }, `${t('Changes')} (${changed.length})`,
        el('span', { class: 'grow' }), changed.length ? el('button', { class: 'tool', title: t('Stage all'), onclick: () => this.op({ op: 'stage-all' }) }, '+') : null),
      ...changed.map(c => row(c, false)))
    if (!v.changes.length) this.list.append(empty(t('Nothing changed')))
  }
  async op(params, quiet) {
    const r = await this.guard(() => this.ask(params))
    if (!quiet) gitChanged()
    return r
  }
  async diff(c, staged) {
    const r = await this.guard(() => this.ask({ op: 'diff', path: c.path, staged }))
    if (!r) return
    this.detail.replaceChildren(el('div', { class: 'row' }, el('b', {}, c.path), el('span', { class: 'grow' }),
      el('button', { class: 'plain', onclick: () => this.d.openFile(this.v.top + '/' + c.path) }, t('Open'))), diffView(r.diff))
  }
  async sync() {
    const r = await this.guard(() => this.ask({ op: 'sync' }), t('syncing…'))
    if (r) this.say(r.said)
    gitChanged()
  }
  async history() {
    const list = await this.guard(() => this.ask({ op: 'log' }))
    if (!list) return
    this.detail.replaceChildren(el('h3', {}, t('History')), ...list.map(e => el('div', { class: 'tool-row', onclick: async () => {
      const r = await this.guard(() => this.ask({ op: 'show', ref: e.ref }))
      if (r) this.detail.replaceChildren(el('div', { class: 'row' }, el('button', { class: 'plain', onclick: () => this.history() }, '← ' + t('History'))), diffView(r.text))
    } }, el('code', {}, e.ref), el('div', { class: 'tool-main' }, el('span', {}, e.subject)), el('span', { class: 'muted' }, e.meta))))
  }
  dispose() { this.off() }
}

function diffView(text) {
  return el('pre', { class: 'tool-pre diff' }, ...String(text || '').split('\n').map(l =>
    el('div', { class: l.startsWith('+') && !l.startsWith('+++') ? 'add' : l.startsWith('-') && !l.startsWith('---') ? 'del' : l.startsWith('@@') ? 'hunk' : '' }, l || ' ')))
}

// --- errors: GlitchTip ------------------------------------------------------------

class Errors extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.status = 'unresolved'
    this.query = ''
    this.init()
  }
  reload() { this.init() }
  async init() {
    const s = await this.guard(() => request('errors', { params: { op: 'sources' } }))
    this.sources = s?.sources || []
    this.source = s?.chosen && this.sources.includes(s.chosen) ? s.chosen : this.sources[0]
    if (!this.sources.length) {
      this.list.replaceChildren(empty(t('No error server is connected. Connect one in tend\'s Errors panel, in the terminal: the window uses the same.')))
      return
    }
    this.load()
  }
  async load() {
    const sel = el('select', { class: 'field small', onchange: () => { this.source = sel.value; this.load() } }, ...this.sources.map(n => { const o = el('option', { value: n }, n); if (n === this.source) o.selected = true; return o }))
    this.head.replaceChildren(bar(el('b', {}, t('Errors')), sel,
      seg([['unresolved', t('Unresolved')], ['resolved', t('Resolved')], ['ignored', t('Ignored')]], this.status, (s) => { this.status = s; this.load() }),
      searchBox(t('Search the errors'), this.query, (q) => { this.query = q; this.load() }),
      el('span', { class: 'grow' }), el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    const list = await this.guard(() => request('errors', { params: { op: 'issues', source: this.source, status: this.status, query: this.query } }), t('asking the server…'))
    if (!list) return
    this.list.replaceChildren(...list.map(i => el('div', { class: 'tool-row', onclick: () => this.show(i) },
      el('span', { class: 'err-level ' + i.Level }, i.Level === 'fatal' ? '☠' : i.Level === 'warning' ? '!' : '✗'),
      el('div', { class: 'tool-main' }, el('b', {}, i.Title), el('span', { class: 'muted' }, `${i.ShortID} · ${i.Org}/${i.Project} · ${i.Culprit || ''}`)),
      el('span', { class: 'muted' }, `×${i.Count} · ${since(i.LastSeen)}`))))
    if (!list.length) this.list.append(empty(t('No errors here')))
  }
  async show(i) {
    const r = await this.guard(() => request('errors', { params: { op: 'latest', source: this.source, org: i.Org, issue: i.ID, body: JSON.stringify(i) } }), t('reading the error…'))
    if (!r) return
    this.detail.replaceChildren(el('h3', {}, i.Title), el('div', { class: 'muted' }, `${i.ShortID} · ${i.Level} · ×${i.Count} · ${i.Users} ${t('users')}`),
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.toAgent('glitchtip', `${i.ShortID} ${i.Title}`, i.URL, r.prompt) }, t('To the agent')),
        el('button', { class: 'plain', onclick: () => this.setStatus(i, 'resolved') }, t('Resolve')),
        el('button', { class: 'plain', onclick: () => this.setStatus(i, 'ignored') }, t('Ignore')),
        el('button', { class: 'plain', onclick: () => App.OpenURL(i.URL) }, t('Open the page'))),
      pre(r.prompt))
  }
  async setStatus(i, status) {
    await this.guard(() => request('errors', { params: { op: 'status', source: this.source, org: i.Org, issue: i.ID, status } }))
    this.detail.replaceChildren(empty(t('Done.')))
    this.load()
  }
}

// --- tickets: Linear, Jira, ClickUp, the Issue Gateway ---------------------------

class Tickets extends Tool {
  constructor(body, deps) {
    super(body, deps)
    this.filter = 0
    this.query = ''
    this.scope = ''
    this.init()
  }
  reload() { this.init() }
  async init() {
    const s = await this.guard(() => request('tickets', { params: { op: 'sources' } }))
    this.sources = s?.sources || []
    this.source = (this.sources.find(x => x.name === s?.chosen) || this.sources[0])?.name
    if (!this.sources.length) {
      this.list.replaceChildren(empty(t('No tracker account is connected. Connect one in tend\'s Tickets panel, in the terminal: the window uses the same.')))
      return
    }
    this.scopes = await this.guard(() => request('tickets', { params: { op: 'scopes', source: this.source } })) || []
    this.load()
  }
  async load() {
    const src = el('select', { class: 'field small', onchange: async () => { this.source = src.value; this.scope = ''; this.scopes = await this.guard(() => request('tickets', { params: { op: 'scopes', source: this.source } })) || []; this.load() } },
      ...this.sources.map(x => { const o = el('option', { value: x.name }, `${x.name} (${x.kind})`); if (x.name === this.source) o.selected = true; return o }))
    const scope = el('select', { class: 'field small', onchange: () => { this.scope = scope.value; this.load() } },
      el('option', { value: '' }, t('All')), ...(this.scopes || []).map(x => { const o = el('option', { value: x.ID }, x.Name); if (x.ID === this.scope) o.selected = true; return o }))
    this.head.replaceChildren(bar(el('b', {}, t('Tickets')), src, scope,
      seg([[0, t('Open')], [1, t('Mine')], [2, t('Closed')]], this.filter, (f) => { this.filter = f; this.load() }),
      searchBox(t('Search the tickets'), this.query, (q) => { this.query = q; this.load() }),
      el('span', { class: 'grow' }), el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    const list = await this.guard(() => request('tickets', { params: { op: 'list', source: this.source, scope: this.scope, filter: this.filter, query: this.query } }), t('asking the tracker…'))
    if (!list) return
    this.list.replaceChildren(...list.map(x => el('div', { class: 'tool-row', onclick: () => this.show(x) },
      el('span', { class: 'state-dot ' + (x.Done ? 'done' : 'idle') }),
      el('div', { class: 'tool-main' }, el('b', {}, `${x.Key} ${x.Title}`), el('span', { class: 'muted' }, [x.State, x.Assignee, x.Scope].filter(Boolean).join(' · '))),
      el('span', { class: 'muted' }, since(x.Updated)))))
    if (!list.length) this.list.append(empty(t('No tickets here')))
  }
  async show(x) {
    const r = await this.guard(() => request('tickets', { params: { op: 'get', source: this.source, ref: x.Ref } }), t('reading…'))
    if (!r) return
    const d = r.detail
    const comment = el('textarea', { class: 'tool-input', rows: 3, placeholder: t('Write a comment') })
    this.detail.replaceChildren(el('h3', {}, `${d.Key} ${d.Title}`), el('div', { class: 'muted' }, [d.State, d.Assignee, d.Scope].filter(Boolean).join(' · ')),
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.toAgent('tickets', `${d.Key} ${d.Title}`, d.URL, r.prompt) }, t('To the agent')),
        d.Done ? null : el('button', { class: 'plain', onclick: async () => { if (await confirm(t('Mark it done?'), `${d.Key} ${d.Title}`, t('Done'))) { await this.guard(() => request('tickets', { params: { op: 'close', source: this.source, ref: d.Ref } })); this.load() } } }, t('Mark done')),
        el('button', { class: 'plain', onclick: () => App.OpenURL(d.URL) }, t('Open the page'))),
      md(d.Body || t('(no description)')),
      ...(d.Comments || []).map(c => el('div', { class: 'tool-comment' }, el('div', { class: 'muted' }, `${c.Author} · ${since(c.Created)}`), md(c.Body))),
      comment,
      el('div', { class: 'row' }, el('button', { class: 'plain', onclick: async () => {
        if (!comment.value.trim()) return
        await this.guard(() => request('tickets', { params: { op: 'comment', source: this.source, ref: d.Ref, body: comment.value } }), t('sending…'))
        this.show(x)
      } }, t('Comment'))))
  }
}

// --- the context: what was captured for the agents ------------------------------

class Context extends Tool {
  constructor(body, deps) { super(body, deps); this.load() }
  async load() {
    this.head.replaceChildren(bar(el('b', {}, t('Context')), el('span', { class: 'muted' }, t('what tools captured, to hand to an agent')), el('span', { class: 'grow' }),
      el('button', { class: 'plain', onclick: () => this.sendAll() }, t('All to the agent')),
      el('button', { class: 'plain', onclick: async () => { if (await confirm(t('Clear the context?'), '', t('Clear'))) { await this.guard(() => call('context.clear')); this.load() } } }, t('Clear')),
      el('button', { class: 'plain', onclick: () => this.load() }, t('Refresh'))))
    const res = await this.guard(() => call('context.list'))
    const items = res?.items || []
    this.list.replaceChildren(...items.map(i => el('div', { class: 'tool-row', onclick: () => this.show(i) },
      el('span', { class: 'muted' }, i.kind),
      el('div', { class: 'tool-main' }, el('b', {}, i.title || i.selector || i.path || i.url || i.kind), el('span', { class: 'muted' }, [i.source, i.note].filter(Boolean).join(' · '))),
      el('span', { class: 'muted' }, ago(i.created)))))
    if (!items.length) this.list.append(empty(t('Nothing captured yet: the files panel\'s "Add to context", tend context add, or the browser extension put things here.')))
  }
  show(i) {
    this.detail.replaceChildren(el('h3', {}, i.title || i.kind),
      el('div', { class: 'row' },
        el('button', { class: 'primary', onclick: () => this.send([i.id]) }, t('To the agent')),
        el('button', { class: 'plain', onclick: () => { App.Copy(i.text || i.url || i.path || ''); toast(t('copied')) } }, t('Copy')),
        el('button', { class: 'plain', onclick: async () => { await this.guard(() => call('context.remove', { ids: [i.id] })); this.detail.replaceChildren(); this.load() } }, t('Remove'))),
      i.url ? el('div', { class: 'muted' }, i.url) : null, i.note ? md(i.note) : null, i.text ? pre(i.text) : null)
  }
  async send(ids) {
    const pane = this.d.agentPane()
    if (!pane) { this.say(t('No agent in the space shown to hand it to.'), true); return }
    await this.guard(() => call('context.send', { pane: pane.id, ids }))
    toast(t('Typed into the agent: read it over and send it.'))
  }
  sendAll() { this.send([]) }
}

// --- the browser: a page for the attached browsers --------------------------------

class Browser extends Tool {
  constructor(body, deps) {
    super(body, deps)
    const url = el('input', { class: 'tool-search wide', placeholder: 'https://', spellcheck: 'false' })
    const go = async () => {
      let u = url.value.trim()
      if (!u) return
      if (!/^[a-z]+:\/\//i.test(u)) u = 'https://' + u
      const r = await this.guard(() => call('browser.open', { url: u }))
      if (r && !r.browsers) { App.OpenURL(u); this.say(t('No browser is attached to tend: opened in the default one.')) } else if (r) this.say(t('Opened in ') + r.browsers + t(' attached browser(s).'))
    }
    url.addEventListener('keydown', (e) => { if (e.key === 'Enter') go() })
    this.head.replaceChildren(bar(el('b', {}, t('Browser')), url, el('button', { class: 'primary', onclick: go }, t('Open'))))
    this.list.replaceChildren(el('div', { class: 'tool-md' }, t('A page opens in the browsers attached to tend (tend browser), whose captures come back to the Context; with none attached it opens in the default browser.')))
  }
}

// The tools, in the toolbar's order.
export const TOOLS = [
  { id: 'agents', icon: 'agent', title: 'Agents', make: Agents },
  { id: 'sessions', icon: 'history', title: 'Conversations', make: Sessions },
  { id: 'github', icon: 'github', title: 'GitHub', make: GitHub },
  { id: 'ci', icon: 'ci', title: 'CI', make: CI },
  { id: 'git', icon: 'git', title: 'Git', make: GitTool },
  { id: 'errors', icon: 'bug', title: 'Errors', make: Errors },
  { id: 'tickets', icon: 'ticket', title: 'Tickets', make: Tickets },
  { id: 'browser', icon: 'globe', title: 'Browser', make: Browser },
  { id: 'context', icon: 'clipboard', title: 'Context', make: Context },
]
