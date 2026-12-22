# Changelog

What changed in each release of tend, newest first. The same text is each
release's notes on GitHub and what "what's new" shows inside tend.

## v0.16.2 — 2026-12-21

tend desktop has one editor of a file, in the middle of the tab.

#### Fixed
- **One editor of a file, not two.** Under the window, the code pane in the middle of the tab — the place the window's editor is laid over — drew the file too, in tend's own viewer. It blinked through the window's editor whenever the editor moved, and stayed open after the editor had closed the file. The pane draws nothing under the window now, and it closes with the window's editor, the terminal going back under the agent.
- **An agent's change opens in the middle.** A file an agent changed, with none chosen before or after the editor was closed, opened in a column on the right, where the agent belongs. It opens in the middle, as a file chosen in the panel does.
- **The editor does not jump.** The first file opened came up in a column of its own and then moved to the middle; the window waits a moment for its place now.

After updating, `tend handoff` puts the session on the new server, keeping its programs; then open tend desktop again.

## v0.16.1 — 2026-12-21

A still session spends almost nothing, and opening a file keeps the middle of the tab for the code.

#### Changed
- **A still session wakes almost nothing.** With nothing happening, the client drew sixty times a second to find nothing new, and every files panel asked git every two seconds, changed or not. Now the client slows down after half a second of quiet, and a panel looks at the disk less often while nothing changes and nobody touches it; anything that happens brings the fast pace back at once. Measured on a Mac, wakeups a second went from 89 to 3 in the client, 23 to 1 in a files panel and 15 to 3 in the server. git is asked away from the panel's loop, so a key typed no longer waits behind it.

#### Fixed
- **Opening a file does not fill the middle with a terminal.** With a terminal open under the agent, choosing a file put the code in the middle and the terminal under it with half the column. The terminal keeps the height a bottom terminal has now, about a third. After updating, `tend handoff` puts the session on the new server, keeping its programs.
- **The build of every release finishes.** The macOS jobs waited for one of GitHub's Apple-silicon Macs that never came; they run on its Intel Macs now, and the release is attached even when one system fails.

## v0.16.0 — 2026-12-21

tend desktop, the window, for macOS, Linux and Windows; more terminals at the bottom; the files panel's tools at the top.

#### New
- **tend desktop.** tend in a window of its own, for macOS, Linux and Windows (through WSL there): the session as the terminal shows it, every space and pane, beside an editor — VS Code's — with a tab per file and a spelling checker for code that knows Portuguese and English and offers the right word; viewers for images, PDFs, markdown written as Typora shows it, CSV as a table, audio, video and HTML; and an inspector like a browser's, with the console, the network and the elements of a site or of an app built on Chromium, and a Logs tab for any other program. A file chosen in the files panel opens in the window, in the middle of the tab where the code pane is, with the files to its left and the agent to its right; the title bar's Terminal, "+" and Editor buttons each open their part and close it on the next click; saving never writes over what an agent changed meanwhile. See docs/DESKTOP.md.

- **More than one terminal at the bottom.** In the ide layout a "+" beside the status bar's "▴ terminal" opens one more terminal under the code, beside the others, as VS Code's panel does; each new one halves the widest, so they stay of a width. "▾ terminal" hides them all and brings them all back.

#### Changed
- **The files panel's tools are at the top, as in VS Code.** New file, new folder, refresh, collapse all and the menu are icons at the right of the project's name, and a pointer resting on one says what it does and its key. A new name is typed in the tree, on the row where the entry will be, and `F2` renames over the entry's own row. Moving and deleting left the row of buttons — delete was one slip of the mouse away — for the menu and their keys; a file dragged onto a folder moves there after enter. The ssh panel keeps its buttons under the list, rounded now and coloured: green to make, blue to move, red to delete.

## v0.15.0 — 2026-12-16

The first release of this repository, for macOS and Linux; on Windows, inside WSL.

#### Fixed
- **The install command in the guides installs this tend.** The README and the Windows guide gave the original project's installer, which installs a tend without what is here.
- **Removing a worktree with changes asks first, whatever language git speaks.** On a machine in Portuguese, git's refusal was shown as it came instead of the offer to remove it anyway.
- **Files of an ssh connection on a Mac.** The panel beside a connection showed `unix_listener: path … too long` instead of folders, so nothing could be downloaded, sent or edited: ssh was given a place for its shared connection too deep for a Mac. It goes in a shorter one now.
- **The send button is there in a narrow panel.** In the ide layout `⇡ send` did not fit and was left out; it comes second now, and the buttons shorten to their signs when there is no room for words.
- **An update never replaces this build with the original's.** `tend update` and the "update ready" notice looked at the releases of the project this one was forked from, which do not have what is here. They look at this repository's now.
- **Closing a file closes that file.** In the ide layout `ctrl+b x` pressed for a file ended the agent beside it, and with the last pane closed the files moved to the middle of the screen. The key now closes the file's tab, asks twice before it ends an agent, and the files stay where they are.
- **The list of ssh connections scrolls.** With more connections than fit, the wheel and the scrollbar did nothing and the last ones could not be reached.
- **A divider goes where you drag it.** Taking the line between two panes by the border of the right or the lower one moved it the opposite way.
- **The log opens twelve lines tall, as meant.** It opened taller than half of the pane it was under.
- **tend's browser works on a Mac.** The toolbar's Browser (`ctrl+b B`) looked for Chrome, Chromium or Edge only by command name, which a Mac does not have, so it opened your usual browser without tend's extension and picking elements for an agent (`Alt+Shift+T`) did nothing. It now finds them in Applications, and opens with the extension.
- **A line the pane wrapped is copied as one line.** Selecting text with the mouse put a line break wherever the pane had folded a long line, so a copied `claude --resume <id>` pasted as half an id and a stray command, and the conversation looked lost. A fold is now joined back, as any terminal copies it; lines that really end, and rectangles (`alt`+drag), are as before. Needs the new server: `tend handoff`.

#### New
- **tend in Portuguese.** `ctrl+b s`, first row: **language**, English or Português. The menus, panels, help, questions and the files panel change at once, and the choice is kept as `[ui] language = "pt-BR"`. The command line stays in English.
- **Create, rename, move and delete in the files panel, on an ssh connection too.** Buttons under the list do it (`n`, `N`, `M`, `R`, `D` on the keyboard). On this machine what is deleted goes to the trash; on the other machine it is for good, so it asks for a typed yes.
- **A package for Debian and Ubuntu.** `make deb` in a checkout makes a `.deb` for amd64 and arm64, installed with `sudo apt install ./tend_….deb` — in WSL on Windows too.
- **A layout like an editor's.** Set **layout** to **ide** on the settings screen (`ctrl+b s`), or `layout = "ide"` under `[ui]`: the files panel goes to the top of the left column, showing the files of the space you are in, and the spaces go under it in their groups, each with its agents and what they are doing. Drag the line between them to share the room. In the middle is the code: click a file and it opens there, beside the agent instead of in a tab, and **what the agent changes opens by itself**, at the line it changed, with every line not committed yet marked in green. `✎ edit` (or `o`, or a double click on the file) edits it right there; while you are reading there, what it changes gets a tab behind yours, and while you are editing nothing is touched. Each file has **a tab**, with its own `✕` (`tab` goes to the next, `q` closes), and with none open the middle stays, empty. **classic** puts it all back as it was.
- **A terminal at the bottom.** In the ide layout, `▴ terminal` on the status bar (or ``ctrl+b ` ``) opens a terminal under the code, in the project, and `⇄ log` beside it turns it into the live log and back. Hiding it stops nothing: a server started there goes on running.
- **tend's extension in your own browser.** `tend browser install` sets up tend's extension for the Chrome (or Chromium, Edge, Vivaldi) you use every day, with your logins and other extensions; load it once in chrome://extensions with Load unpacked, as it says, and add `profile = "own"` under `[browser]` in the settings. Pages from the toolbar's Browser then open there, and what you pick goes to the agents as before.
- **Edit a file of an ssh connection's machine without the lag.** In the panel of a connection's space, pick a file and click `✎ edit` (or `e`): it opens in your editor in a tab, on a copy here, so every key is instant even on a link of 200 ms or more, and each save is sent back on its own. The file keeps its owner and permissions and a link stays a link; one changed there since you opened it is never written over — the panel says where your text is. Text files up to 5 MB.
- **Send files and folders to an ssh connection's machine.** Drop a file or a folder from your file manager on the panel of a connection's space, or click `⇡ send` to pick one from this machine's folders; then choose the folder there it goes to — the button says where, `⇡ send to uploads/`. Folders go whole, and nothing there is replaced — a second copy is `name (2)`.
- **Every download and send shows how far it is.** Listed above the buttons with a bar and a percentage as it goes, `✕` to stop it, then `✓` or `✗` with why. One cut short leaves nothing that looks whole.
- **The ssh panel answers at once.** Clicks are no longer held while the other machine answers, a folder seen before shows at once while it is read again, the folder under the cursor is read before you open it, and the connection stays open ten minutes instead of two — after the first, a folder opened in under 20 ms over ssh to the same machine; over a VPN it is one round trip of the link.
- **Pastes are pastes.** tend now asks your terminal to mark what is pasted, and passes a paste on marked to a program that asked for that, as a terminal of its own would — an agent's prompt takes a pasted block as one paste rather than as typing. A program that did not ask gets the text as before. Needs the new server: `tend handoff`.
- **The files panel of an ssh connection is the other machine's.** A connection's space now opens beside a panel of the machine it logs into, not this one: its folders from the home you log in to, hidden ones too, to walk through with clicks or the arrows. `⇣ download` (or `d`) copies a file, or a whole folder, into your downloads folder, never over one already there. Through ssh with the connection's own login and one shared connection, so folders open at once after the first; nothing to install there.
- **Typing over `--remote` keeps up.** The ssh tend reaches another machine with now compresses — each pane's screen goes as its difference from the last, 47 KB/s from a working Claude down to under 1 KB/s — and marks its packets as typing rather than a download, which Wi-Fi had been sending last. A key's echo is sent back the moment the pane prints it instead of on the next frame. Both ends need this build: `tend handoff` on the machine with the session, and the new tend on the one you type on.
- **How to reach this session, on the status bar.** `⇄ cf@10.8.0.2` — this machine's VPN address, or its network's — sits beside `▴ log`; click it and `tend --remote cf@10.8.0.2` is copied, ready to paste on the laptop.
- **The live log, from a button.** `▴ log` on the status bar opens a short pane under the agent following `~/tend-dev.log`, where an agent writes the long commands it runs (tests, builds, CI) as they go; `▾ log` puts it away. Drag its border to make it taller or shorter. The focus stays on the agent.
- **SSH connections in the sidebar.** `⇄ ssh`, beside **menu** at the foot of the spaces list, shows your saved SSH connections instead, in groups; `⇄ dev` goes back. **new** makes a group — a folder, empty until you fill it — or a connection: host, port, user, and a password for a machine with no key. Listed by name alone; a first click picks one and a second opens it already logged in, in a space of its own (● while it is open); when the connection ends, enter connects again and `q` closes the space. Right-click to edit, move to another group, duplicate, copy the ssh command or delete; in the form, the groups there are are offered to click; or drag a connection onto a group. Kept in `ssh.toml` beside the settings, readable by you alone. The connections' spaces are left out of the spaces list, which is the work's; they are reached from the ssh list, which knows one is open even after tend is restarted.
- **Choose the editor on the settings screen.** The **editor** row lists the editors installed on the machine (micro, nano, vim, nvim, helix, emacs, kakoune, vi) after **automatic**, which is `$VISUAL`, then `$EDITOR`, then vi as before. A file opened from the files panel or the preview (`o`), and a pane's history (`ctrl+b e`), open in the one chosen, from the next one opened, with no restart. Kept as `editor` under `[files]`.
- **Side by side.** **new** at the foot of the sidebar, and a pane's menu, now offer **side by side...**: a window lists your saved ssh connections. Pick one and it comes beside the pane you are in (or below it), still logged in if it was open, opened there if it was not. The space it leaves, if it was alone there, closes. **send to new tab** on a pane's menu takes it into a tab of its own again. The ssh list keeps a connection marked open wherever its pane is, and when that connection ends, q closes its pane alone, not the space it was brought to. **new** in the spaces list is now a menu (new space, side by side...); `ctrl+b N` still makes a space at once. Needs the new server: `tend handoff` after installing.
- **Edit in the same tab.** `o` in a file's preview opens the editor right there, in the preview's tab, instead of a tab of its own; save and quit, and you are back in the preview, showing what you saved, with `o` to edit again and `q` to close.
- **Copy a file's path with the mouse.** In the files panel, press on a file or folder and drag: letting go copies its full path, from the folder down to the file, ready to paste to an agent. Drag over several rows to copy each one's path, a line apiece; the rows are highlighted as you go. A click without a drag still previews or opens, as before.
- **Create a branch from the files panel.** Click the branch at the foot of the panel (or `B`) and type a name no branch has: **+ create branch "name"** is offered at the end of the list, and Enter or a click makes it from what is checked out — uncommitted changes come along — and switches to it.
- **The files panel shows how far each change is from the remote.** Yellow is not added yet, green is added and waiting for a commit, blue `↑` is committed and not pushed — a commit used to vanish from the tree as if it were pushed — red is deleted and magenta a conflict. A folder takes the colour of what inside it is furthest behind, and `?` in the panel has the legend.
- **More than one account of an agent.** **new** → **new agent...** lists the agents installed and their accounts; **+ account for Claude Code...** names a new one and starts Claude on it, in a directory of its own (`~/.claude-work`, through `CLAUDE_CONFIG_DIR`), to log in once. Codex (`CODEX_HOME`) and the other agents with a config directory of their own work the same. Accounts are `[[accounts]]` in the settings; tend keeps only where each directory is.
- **CI beside the branch.** The files panel shows how the commit checked out stands on GitHub Actions — `CI ✓`, `✗`, `●` running — and a click (or `C`) lists the branch's runs, each opening into its jobs and steps, live while it runs, with a step's log at its first error, a rerun of what failed and the run on github.com. A run seen running says when it ends, on the desktop once. Fifteen panels on one repository ask GitHub once between them.
- **GitHub account...** on the sidebar's menu signs in to GitHub through the browser, or adds or switches accounts — the GitHub CLI's own login, which the issues, pull requests and CI use.
- **CI for the repository.** Every push runs the gate on Linux, and builds on macOS and Windows, on GitHub Actions.
- **The accounts in use, on the status bar.** Its right says the active GitHub login and the account Claude starts on — `git CosmoBonf · claude work` — and a click opens a menu to make another GitHub login active, or another account the one new agents and new terminals start on: for when one account runs out. Needs `tend handoff` once, for the server to give new terminals the account.
- **The mouse wheel the other way.** `mouse wheel: inverted` on the settings screen (`[ui] invert_wheel = true`) turns the wheel around everywhere — scrollback, the programs it goes to, the lists — for a system whose wheel or touchpad reaches the terminal reversed.
- **Which organization each Claude login is in, and renaming or removing an account.** The accounts menu says, beside each Claude login, the organization it is logged in to — personal, a company's Team, or not logged in — and has rename and remove for each account; remove asks for `yes` and deletes the account's folder, never the agent's own.

#### Fixed
- **A files panel that cannot start is not opened again and again.** With no `tend` on the PATH of the machine the session is on, the panel died as it started, before tend had seen it, and was docked again on every refresh — seventeen times in three seconds — leaving the client too busy to answer keys. A tab now counts the panel as had from the moment it is docked, and one that dies stays closed.
- **An agent started on an account had no PATH, HOME or TERM.** The account's directory was given as the pane's whole environment, so the real Claude could not start on it. It is set in the agent's own start now, over the environment every pane has.
- **Copying from the file preview.** The preview took the mouse for its wheel, so a drag selected nothing and a `.env`'s value could not be copied. A drag selects and copies now, without the line numbers, and `y` copies the whole file; `y` in the CI view copies a job's log.
- **No files panel beside an ssh connection.** A connection's space no longer gets the panel by itself: it listed this machine's files beside the other machine's shell, in the width a wide `lxc list` needed. `ctrl+b f` still opens one there.
- **Switching back to the first branch by name.** On `main`, `develop` dropped out of the files panel's branch list and `origin/develop` stood in for it; picking that failed with "a branch named 'develop' already exists". It is listed and switched to as the local branch it is.
- **An empty space says how to fill it.** Closing a space's last pane leaves the space, empty — and the screen was blank, with no key that acts on a pane doing anything, so tend looked frozen. It now says "empty space · ctrl+b c opens a terminal".
- **The sidebar's edge drags from either line.** The sidebar's right edge and the pane's border beside it look like one line, and only the first one dragged; now both do. And it widens to 60 columns, where it stopped at 36.
- **Agents started at a prompt are recognised on macOS.** tend could only see which program was running in a pane on Linux, so on a Mac typing `claude` in a shell left the sidebar showing a shell. It now asks macOS too — and an agent shipped as a script (codex, under node) is known by its own name.
- **On macOS, panes come back where they were, and the files panel follows the pane beside it.** The directory a pane's program is in could only be read on Linux; a restored pane started where it was first opened, and the panel stayed on its first project.
- **The Nerd Font icons can be found.** The icons on the files panel and the sidebar's tools are off until `[files] icons = "nerd"` is set, and the settings file tend writes did not mention it, so with a Nerd Font you saw letters and no hint why. The file now has a `[files]` section that says so. The settings screen (`ctrl+b s` → files icons) changes it too.

## v0.14.0 — 2026-10-01

#### New
- **MCP servers, for every agent, in one place.** `ctrl+b M` — or **menu → MCP servers** under the spaces list — shows the MCP servers of Claude Code, Codex, Gemini CLI, Cursor and OpenCode as one grid: a row per server, a column per agent, ✓ on, ○ off, · not set up. Switch a server on or off in any agent, copy it to another agent, **test it** (tend talks to it and says whether it answers, how fast, and how many tools it has — or why not), add one from a single line, and remove one. Right-click a server for every action in words; `?` explains it all. Each agent's file is edited safely (its own lock, a backup a day) and secrets never leave the machine the agents run on. `tend mcp list` and `tend mcp test` do the same from the command line.
- **All tools from the menu.** **menu → all tools...** lists everything tend has — agents, MCP servers, sessions, issues, errors, tickets and more — each with what it is for and its key.

## v0.13.0 — 2026-10-01

#### New
- **Start an agent from a group.** Right-click a group and choose **new agent here...**: tend lists the agents installed on your machine (Claude Code, Codex, Gemini, Antigravity, Cursor, …), and the one you pick starts in a new space of the group, **in the group's folder**. When the agent exits, the terminal stays as a shell in that folder.

#### Fixed
- **Qoder opened the editor instead of the CLI.** tend looked for the Qoder CLI under `qoder` too, which on Linux is the Qoder editor. It now looks only for `qodercli`.

## v0.12.0 — 2026-09-29

#### New
- **Groups stay until you delete them.** Closing or moving out the last space of a group no longer makes it disappear: an empty group stays in the sidebar and in "move to group...", and goes only with **delete group** on its menu (its spaces stay, out of any group). With a company chosen, an empty group is listed in the companies it has had spaces of.
- **A folder for each group.** Right-click a group and choose **set folder...**: a folder picker opens — click a folder to go in, `..` to go up, **use this folder** to take it; typing filters, and a path typed after `/` or `~` goes straight there. **new space here** then starts the space, and its terminal, in that folder. The menu shows the folder, and **clear folder** removes it.
- **Antigravity CLI** (`agy`) in the agent manager, with Google's installer, and among the agents work can be handed to ("continue in...", and `w`/`f` in the issues, errors and tickets panels).

#### Fixed
- **A refused request no longer closes tend.** Something the server refuses — a folder that does not exist, say — is shown on the status line, and tend carries on. It used to exit.

## v0.11.1 — 2026-09-28

#### New
- **A Matrix theme.** Green on black, as in the film: choose `matrix` on the settings screen, or `name = "matrix"` under `[ui.theme]`. The agents' states keep their own colours, so the one waiting for you still stands out.

#### Fixed
- **Mark done works with the mouse.** In the tickets panel, Mark done asks before it closes a ticket, and only `enter` answered: clicking the button again asked again. A second click now confirms it, and clicking anything else takes the question back.

## v0.11.0 — 2026-09-28

#### New
- **Scrollbars on the sidebar.** When the spaces or the agents don't fit, each list has a scrollbar down its right edge, the thumb showing how much is in view. Click the bar to jump there, or drag the thumb.

#### Fixed
- **A worktree stays in its company.** With a company chosen, opening a worktree — from the space menu, or `w` on an issue, error or ticket — made its space outside every company, and it showed only under "all spaces". It now goes into the companies of the space it was opened from, for every client and for scripts on the socket.
- **`make install` says when it is not what runs.** With a Go version manager that sets `GOBIN` (asdf does), the new build went there while an older `tend` earlier on `PATH` kept running. It now names both.

## v0.10.0 — 2026-09-27

#### New
- **What agents did, and what it cost.** tend keeps a record of every agent: when it started and stopped, the project and branch, what it was working on (an issue, an error, a ticket), the files that changed while it ran, and the tokens its conversation spent with an estimate of their cost (Claude Code and Codex). `tend activity` shows it as a table, CSV or JSON — per run, or totalled per project or per agent — and `-prs` adds the pull request each branch became.
- **Policies for agents.** `[policy]` in the settings: branches agents stay off (`protected_branches`), agents only in a worktree (`require_worktree`), and how many may run at once (`max_agents`). tend refuses to start an agent against them and says why; one started by hand is reported, not stopped.

## v0.9.0 — 2026-09-27

#### New
- **Tickets: Linear, Jira and ClickUp** (`ctrl+b T`, or 🎫 on the toolbar). Connect an account with a token from it — tested before it is kept, in your system keyring when there is one — and see the open tickets, yours and the done, with a search. Open one to read it with its comments; `c` comments, `x` marks it done in the tracker (Jira through its workflow, Linear to the team's completed state, ClickUp to the list's closed status), `f` hands it to your agent, `w` starts your agent on it in a worktree. Keep several accounts, and `ctrl+l` makes the project you are in open on its own.
- **Sponsor tend.** A way to support the project, in the README and in "about tend".

#### Fixed
- **tend's browser in Chromium and Edge** loaded its extension twice, and a page sent to it right away could be lost. It loads once now.

## v0.8.0 — 2026-09-26

#### New
- **Hand a task to another agent.** Right-click an agent's pane (or its row in the sidebar) and choose **continue in…**, or press `ctrl+g` on a conversation in Sessions: tend starts Codex, Claude, Cursor or Gemini where the work was, and puts a note of the task in the context — what was asked, the files changed, where it stopped, the uncommitted work — for you to look over and send. No model writes the note; it is read from the conversation.
- **GitLab.** The issues panel works for projects on gitlab.com or your company's GitLab: issues and merge requests, comments, closing, labels, assignees, merging, and starting work in a worktree. Public projects are read without signing in; `tend gitlab login` keeps a token for the rest.
- **Sentry.** The errors panel connects to Sentry (`https://sentry.io`) as it does to GlitchTip.
- **Memory tools.** The agent manager (`ctrl+b A`) offers ai-memory and Graphify under MEMORY, each with its documented install, and says when ai-memory is running.
- **Your agents' instructions.** The files panel's menu opens the global, project and folder instructions, and "Share instructions with every agent" makes `CLAUDE.md` read `AGENTS.md`, so one file serves them all.
- **Tokens in the system keyring.** A GlitchTip or GitLab token goes to GNOME Keyring or KWallet (through `secret-tool`) or the macOS Keychain when there is one, and the settings file only names it.

#### Also
- `make stats` shows how tend is taken up, from what GitHub shows publicly.
- Windows: a guide to running tend in WSL (docs/WINDOWS.md).

## v0.7.2 — 2026-09-26

#### New
- **Several GlitchTip servers.** The errors panel keeps as many servers as you report to. The gear (or `ctrl+k`) opens the servers box: add one, show one, or remove one — its token goes with it. With more than one, a line of server chips and `ctrl+g` move between them, and the last one shown is remembered.
- **Each project opens on its own errors.** In the errors panel, `ctrl+l` (or "link … here" on the title) ties the project you are in to the server and project shown. From then on, the panel opened anywhere in that project — a worktree of it too — shows those errors first, whatever you looked at last. `ctrl+l` again unties it.

#### Fixed
- **The installer checks what it downloads.** `curl … | sh` now compares the binary with the release's `SHA256SUMS`, as `tend update` always has, and installs nothing when they differ.

## v0.7.1 — 2026-09-25

#### tend has a new home
tend is now made by **Auth Tecnologia Ltda** (Belo Horizonte, Brazil) and lives at **[github.com/auth-com-br/tend](https://github.com/auth-com-br/tend)**, with its site at **tend.auth.com.br**. Nothing changes in how it works, and nothing needs doing: old links and clones are redirected, and this release is found by the tend you already have. From this release on, tend looks for its updates at the new address directly.

- About (first in the sidebar's menu) says who makes tend and where it lives now.
- Contributing asks for signed-off commits (`git commit -s`); see CONTRIBUTING.md. Security problems go to seguranca@auth.com.br, as SECURITY.md says.
- For Go users: the module is now `github.com/auth-com-br/tend`.

## v0.7.0 — 2026-09-25

#### New
- **Companies.** Working for several companies, each with its clients' projects? Click the mark at the right of the **spaces** heading (or prefix+O): make a company for each, tick which spaces it holds, and choose one — the sidebar then lists that company's spaces and their agents only, next/previous space stays inside it, and a space you make goes into it. **all spaces** brings everything back. A `!` beside the mark tells you an agent in a hidden space is waiting, so choosing a company never silences one. It only changes what you see: every space keeps running. The companies are kept with the session, and tend reopens on the one you last chose.

#### Fixed
- **The keys' help on a short terminal.** On a terminal about twenty rows high, the last keys of `ctrl+b ?` — detach among them — ran off the bottom of the box. The help now uses as many columns as it needs.

## v0.6.3 — 2026-09-25

#### New
- **Errors, from GlitchTip** (prefix+E, or 🐞 on the toolbar). Connect your GlitchTip server and an API token from the panel — the token is tested before it is kept, and stored readable by you alone — and see the errors your systems report, by project and status, with a search. Open one to read its stack, your own code's lines marked with the code itself, the request and what happened before. `f` hands it to the agent you are working with, typed in for you to look over; `w` starts an agent on it in a worktree of its own; `r` resolves it, `i` ignores it.
- **Close what is already fixed from the list.** `ctrl+x` resolves an error, or closes a GitHub issue (as completed, or `n` for not planned), without opening it; the lists have buttons for it too.
- **A ✕ on every panel.** Sessions, issues, errors, agents, context, about, release notes, the keys' help and the navigator close with a click on the ✕ at their top right, as esc closes them.

## v0.6.2 — 2026-09-25

#### New
- **A project of several repositories.** Open the issues panel (prefix+I) in a folder that holds several repositories, and it lists them all: every repository's issues and pull requests together, with a repository column. `ctrl+t`, or a click on the line at the top, narrows it to one. Work on an issue (`w`) starts in that issue's own repository, and a new issue (`ctrl+n`) goes to the repository you pick with `ctrl+t` in its box.
- **About tend.** The first item of the sidebar's menu opens a panel with the version, the server's version, the author, the site, the source and the licence. When an update left the server behind, it says so — the item gets a dot — with the `tend handoff` that brings it along. `ctrl+b ?` shows the version at its top too.

#### Fixed
- Against a server not yet moved to the new build, the issues panel only said "no GitHub remote". tend now notices the older server and says to run `tend handoff`.

## v0.6.1 — 2026-09-25

#### New
- **The last five pages, a click away.** The browser prompt (prefix+B, or 🌐 on the toolbar) lists the last five pages you opened: click one to open it again, or pick it with the arrows. They are kept across restarts.

#### Fixed
- **Google Chrome comes up with tend's extension.** Chrome stopped loading extensions given on its command line, so on a machine with only Chrome the page opened in your everyday Chrome without the extension. tend now starts the browser through a small keeper that loads the extension the way Google provides for this, over a private DevTools pipe (no port is opened). Checked with Chromium, Google Chrome 154 and Edge. Brave is still not supported.
- A long address typed in the browser prompt was cut at 64 characters, and one pasted over the prompt's `https://` came out `https://https://…`. The arrow keys no longer close the prompt.

## v0.6.0 — 2026-09-25

#### New
- **GitHub issues** (prefix+I, or Issues on the toolbar). The issues of the project you are in, through `gh` — nothing to log in to in tend. Filters on tab (open, assigned to me, created by me, closed), search as you type in GitHub's own syntax (`label:bug`), enter to read one with its comments. On a fork, upstream's issues first; `ctrl+t` switches to origin.
- **Work on an issue.** `c` comments, `x` closes (as completed or not planned) or reopens, `e`, `l` and `a` change its title, labels and assignees, and `ctrl+n` files a new one. `w` starts work: a worktree on `issue-<n>-<title>`, opened as a space, with your agent in it told to complete the issue — or, when the issue has one already, it goes there.
- **Pull requests.** `→` in the same panel lists them with their branch, checks and review. Open one to see what it changes, whether it merges, the checks that fail, its text and reviews; `m` merges it (squash, merge commit or rebase), `r` makes a draft ready, `w` goes to its worktree. An issue lists its pull requests, and `p` opens the first.
- **CONTRIBUTING.md** for anyone who wants to help.

#### Fixed
- The files panel's `git status` took the index lock, so your own `git add` or `commit` could fail with "index.lock: File exists" while it polled.
- Branch names made from titles keep accented letters: "começar" is `comecar`, not `come-ar`.

## v0.5.0 — 2026-09-24

#### New
- **Agent sessions** (prefix+S, or Sessions on the toolbar). Every Claude Code conversation on the machine, by the name it was given or the title Claude Code made for it, with its project, age and size. Type to search; `enter` resumes one in a new tab, in its directory — or goes to the pane it is already open in. `tab` marks, `ctrl+a` marks what is shown, `ctrl+o` marks what is 30 days old, `ctrl+d` deletes after asking. A conversation open in a pane is never deleted.
- **New tabs open where you are working.** A new tab, or a split, starts in the directory of the program in the pane you are on — the agent's project — instead of wherever tend was first started.
- **The browser sends to tend's context.** Send and Send all in the extension put what you picked, and the message over it, into the context; the context panel opens by itself, and `S` or **Send all** there sends everything to the agent.
- **Sounds you can hear.** With no sound file set, a finished agent plays the desktop's "complete" sound and one waiting for you its "message" sound. `[sound] done = "bell"` keeps the terminal bell.

#### Fixed
- Send all in the browser did nothing: it typed into whichever pane had focus. Against a server older than the extension, the browser now says to run `tend handoff`.
- Conversations held in a directory you cannot enter (as root, in `/root`) failed to resume with "permission denied"; they are marked, and `enter` copies the command that resumes them.
- The terminal bell was silent in GNOME Terminal, so a finished agent made no sound.

## v0.4.0 — 2026-09-24

#### New
- **Update notice and release notes.** A newer release is announced with a notice, "update ready" on the status bar and a dot on the sidebar's menu; the menu opens its notes, and `u` there installs it with `tend update -handoff`, in a tab of its own. `[update] version_check = false` turns the check off.
- **Sidebar toolbar.** Files, Agents, Context and Browser over the spaces, also on prefix+f, prefix+A, prefix+C and prefix+B.
- **Agent manager** (prefix+A). The agent CLIs tend knows — Claude Code, Codex, Gemini CLI, OpenCode, Copilot and more — which are installed, with their version, and the vendor's install command for the rest, run in a tab once you have seen it.
- **Context** (prefix+C). What tools captured for the agents — a page, an element, text, a file — with a note on each; copy one, or send it to the agent this tab works with, typed in for you to read over. `tend context add`, and "Add to context" in the files panel.
- **tend's browser** (prefix+B). Chromium or Edge in a profile of its own, with tend's extension already installed: pick elements on a page, write a note on each, and from the chat button copy them all or send them to the agent, one by one or together with a message.
- **Files panel** opens by itself in every tab (`[files] auto_open`), keeps up with a new build without being reopened, and previews files in a tab of their own.
- **Sidebar** width is dragged by its right edge; **tabs** are blocks with a gap between them.

#### Fixed
- Context sent to a pane not taking a paste (a shell) ran its lines as commands; what is typed now cannot act.
- A tab gone back to returns to the pane you left there.
- The client could crash on start when an event arrived before its connection was kept.

## v0.3.0 — 2026-09-23

(no notes)

## v0.2.0 — 2026-09-22

(no notes)

## v0.1.0 — 2026-09-21

(no notes)
