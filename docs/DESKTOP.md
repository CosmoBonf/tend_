# tend desktop

tend in a window of its own, for macOS, Linux and Windows, laid out as VS
Code is: the spaces and the files on the left, the editor in the middle, the
agent on the right, the terminals at the bottom. The session is the one the
terminal shows — the same spaces, the same agents, still running when the
window closes — and the window adds what a terminal cannot draw:

- **an editor**, VS Code's own (Monaco), a tab per file, with a **spelling
  checker for code**: the words of comments and strings, and the parts of
  names (`getUserName` is get, User, Name), are looked up in Brazilian
  Portuguese and English at once; a word neither knows is underlined, and the
  light bulb (`⌘.` / `Ctrl+.`) offers what it could be or adds it to your
  dictionary;
- **viewers**: images, PDFs, markdown as Typora shows it (written in place),
  CSV and TSV as a table that sorts, audio and video, an HTML page drawn, and
  the first bytes of anything else; each but the PDF and the binary has its
  source a click away;
- **an inspector**, as a browser's *Inspect*: the console of a page or of an
  app built on Chromium (with a prompt that runs in the page), its network
  requests with their headers and bodies, its elements with their box and
  style — and a **Logs** tab that runs any program's command and colours its
  errors and warnings.

## Install

From a release (`v0.16.0` and later):

| | |
|---|---|
| Mac | unzip `tend-desktop-mac.zip`, move **tend** to Applications. The first time, right-click it and choose **Open**: it is signed for no Apple account, so macOS asks once. |
| Linux | `tar xzf tend-desktop-linux-amd64.tar.gz` (`arm64` on ARM), then `sh tend-desktop-linux-amd64/install.sh`. It appears in the applications menu as **tend**. Needs WebKitGTK 4.1, which a desktop has (`sudo apt install libwebkit2gtk-4.1-0` otherwise). |
| Windows | tend runs inside WSL ([WINDOWS.md](WINDOWS.md)); install it there, at this version or later. Then run `tend-desktop-windows-amd64.exe`: the window shows the session of the tend in WSL, and opens its files. Needs WebView2, which Windows 10 and 11 have. |

The window uses the tend installed — `~/.local/bin/tend`, or the one on the
PATH — when it has the bridge (`tend desktop-bridge`, from v0.16.0); the Mac
app and the Linux package also carry one, used when the installed tend is
older. Either way the session is the one already running: nothing is
restarted, and closing the window leaves it running, as detaching does.

## What goes where

```
tend desktop (Wails: Go + the system's web view)
 ├─ the page: the layout, an xterm.js per pane shown, Monaco, the viewers,
 │            the inspector
 ├─ Go: starts the bridge, speaks the DevTools protocol, the menu, dialogs
 └─ tend desktop-bridge   ← run where tend runs: here, or `wsl.exe` on Windows
     ├─ a client of the session's server, as tend's own is
     ├─ files read and written for the editor
     ├─ commands run for the Logs tab
     └─ the desktop socket: a files panel hands it what an agent changed
```

- **The window is a client of the session**, as tend's terminal client is,
  and not a terminal running it. The bridge (`cmd/tend/desktopbridge.go`)
  connects to the session's server and passes the page's calls through —
  `session.snapshot`, `pane.subscribe`, `pane.resize`, `pane.split` — and
  the server's events back. Each pane the window shows is a terminal of the
  page's own (`paneterm.js`), sent the pane's screen whole, as the server
  sends every client; what is typed there goes to that pane. The window
  subscribes to the panes in view and no others, so an agent drawing in
  another space costs it nothing.

  It drew tend's whole client at first, on a pty, with its editor laid over
  tend's code pane. Two layouts of one screen never quite agreed: switching
  spaces blanked the agent and swapped its place with the code's, the
  editor reopened on the right, the dividers could not be dragged, and
  tend's own viewer showed through the editor. The layout is now the
  window's alone.
- **What goes where** is read from what tend names its panes
  (`session.js` `roleOf`): a pane titled `terminal`, or the log, goes to the
  bottom; tend's files panel and code pane are not shown, the window having
  its own; anything else — an agent, a shell — is the work, on the right.
  Which space and tab are shown, and the sizes of the parts, are the
  window's own and remembered, as each client's are.
- **A pane has one size.** The window sizes the panes it shows to its
  terminals, and tend's terminal client, open on the same session, to its
  layout; the last to resize wins. Coming back to the window gives them its
  sizes again.
- **The frames** over stdin and stdout are a kind byte, an id and a length,
  then the payload; a pane's screen and its input carry the pane's id, and
  requests are JSON. On Windows the bridge is started through a login shell
  in WSL, so its first frame follows a mark and whatever a profile prints
  before it is not taken for one. `tend desktop-bridge -protocol` says which
  frames it speaks; a window does not run a tend that speaks others.
- **The title bar's buttons** each open their part and close it on the next
  click: the side bar, the terminals at the bottom (opened with none, it
  opens one), the agent, the inspector. "+" opens a terminal: a pane of the
  tab, beside the agent, named `terminal` so it goes to the bottom.
- **What an agent changed** opens in the window's editor, behind the file
  being read. A files panel of tend's, while a window shows the session,
  hands it over through `desktop/<session>.sock` in the runtime directory
  (found from the panel's automation socket, `transport.DesktopSocketFor`).
  A file someone chooses in a panel is the terminal's and opens there: when
  both took it, the owner had two editors of one file, and closing one left
  the other.
- **The side bar** has the spaces, the ssh connections and the files. The
  spaces list leaves the `ssh` group out, as tend's does: those are reached
  from the SSH list, which is tend's own (`ssh.toml`, read through the
  bridge's `ssh` request — without the passwords, which the page never
  holds; the pane's ssh asks tend for one, as in the terminal). A click picks
  a connection and a second connects, in a space of its own in the `ssh`
  group. The files are the folder the space's agent works in — a space's own
  folder is where it was made, and may be gone — and, for an ssh space, the
  other machine's, read and copied as tend's remote files panel does
  (`explorer.SSH`). A copy outlasts the page's wait for an answer, so the
  bridge answers with its number and says how it goes in `transfer` events.
- **The menus** are tend's (`internal/ui/menu.go`), on a right click and
  on the "⋯" of each row: a space's (new space, new tab, new agent, rename,
  group, move, close), a group's (fold, new space or agent here, its
  folder, rename, delete), a tab's and a pane's. A group's "new agent" is
  tend's: the bridge lists the agents installed on the server's machine and
  hands back the command tend's own menu would run (`agentPaneCommand`).
- **An ssh connection opens in a tab of the middle**, beside the editor,
  not in the agent's column. It lives in a space of its own in the `ssh`
  group, so tend's terminal finds it and it outlives the window, but the
  window does not go to that space: the agent being worked with stays on
  the right. The owner found the window jumping to the connection's space,
  and back on leaving, at odds with the agent's. Leaving (q at "connect
  again") ends the pane, and the window closes its space and its tab, as
  tend's `sshPaneExited` does.
- **The SSH list is a connection manager**, as Ásbrú's: folders made first
  and filled after, a filter, and a menu to add, edit, copy, move and
  delete, writing tend's `ssh.toml` through the bridge (`ssh-save`,
  `ssh-edit`). The edit form is the only place a host or user is shown; the
  password is write-only — empty keeps the saved one, which the page never
  holds.
- **The transfer panel** is WinSCP's layout: this computer on the left, the
  server on the right, files dragged from one to the other or sent with the
  arrows (F5), and a queue with each copy's progress. The server side is
  `explorer.SSH`, as the remote files panel's: listing, `Fetch`, `Put`,
  and its new folder, rename and delete (`ssh-op`).
- **tend's toolbar is the activity bar's lower half**: Agents, Conversations,
  GitHub, CI, Git, Errors, Tickets, Browser and Context, each a tab of the
  middle (`tools.js`). Each asks what tend's own panel asks, so the window
  and the terminal never disagree about a project: the server's methods
  (`agents.catalog`, `agent_sessions.*`, `github.*`, `context.*`,
  `browser.open`), the files panel's git and CI code through the bridge
  (`git`, `ci`, from `explorer/desktopapi.go`), and the trackers' clients
  (`errors`, `tickets`) with the accounts tend's settings keep and their
  tokens from the system keyring. Connecting a new error server or tracker
  account is left to the terminal's panels, which check the token and write
  the keyring; the window lists what is connected. "To the agent" is tend's:
  the text goes into the context and is typed into the agent's pane from
  there, inert, for the person to read and send. A conversation is resumed
  in a new tab with the command tend's list runs (`resume-command`), and an
  agent installed in one (`install-command`).
- **The branch is read from the folder the window uses**, the agent's,
  not taken from the snapshot: the server reads a space's branch from the
  space's own folder, which for the owner's spaces was one since deleted,
  so the window showed no branch at all. And a project is often a folder
  of repositories (an api and a front side by side), which has no one
  branch: as the files panel does (`explorer/repos.go`), the window lists
  every repository under it with its branch (`git` op `repos`), the Git and
  CI views act on the one picked, and the status bar shows that one's
  branch — clicked, it switches or makes a branch. Beside it is the GitHub
  account `gh` is signed in as for the origin's host, and the Git view says
  who commits are signed as (`git` op `account`).
- **Settings are tend's settings screen**, a tab opened by the gear at the
  foot of the activity bar or File → Settings… (cmd+,). The bridge answers
  with the screen's own rows (`settings` op `list`, from `settingsui.go`)
  and writes a choice with the same `config.Set` (`set`), so there is one
  list and one file. The language and the theme are the window's too: the
  bridge sends the theme's palette (`ui.WindowPalette`, the palettes tend
  draws with, auto_switch resolved for the window's light or dark), and
  the window, its terminals and its editor take it. A theme whose colours
  are the terminal's own ("terminal", or none) leaves the window's look.
  The rest says it is the terminal's, which takes a change at its next
  reload (ctrl+b R): tend's terminal does not watch the file.
- **Worktrees** are in the space's menu, as in tend's: new (with a branch
  name offered), open, and remove, through the server's automation
  (`worktree`), the one implementation of them.
- **Saving** sends the modification time the file was read at; a file changed
  on disk since — by an agent — is not written over, and the window asks.
  Times travel as strings: JavaScript holds 53 bits, and a time in
  nanoseconds rounded there made every save a conflict.
- **The inspector** speaks the Chrome DevTools Protocol from Go, not from the
  page: Chrome refuses a WebSocket from an origin it was not told to allow.
  **Open browser** starts Chrome, Edge, Brave or Chromium with a debugging
  port, in a profile of its own (Chrome serves no port for the profile one
  browses with). An Electron app is inspected with
  `--remote-debugging-port=9223`; a WebView2 one with
  `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9223`.
- **Spelling** is hunspell — LibreOffice's — compiled to WebAssembly
  (`hunspell-asm`), with the `dictionary-pt` and `dictionary-en` dictionaries,
  in a worker. nspell, the pure-JavaScript one, cannot load the Portuguese
  dictionary at all ("Too many properties to enumerate").
- **Language**: the window reads `[ui] language` through the bridge, every
  fifteen seconds, so changing it on tend's settings screen changes the
  window's words too.

## Build

Needs Go, Node and Wails (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`);
on Linux also `libgtk-3-dev libwebkit2gtk-4.1-dev`.

```bash
sh desktop/package.sh mac       # on a Mac: dist/desktop/tend-desktop-mac.zip
sh desktop/package.sh linux     # on Linux: dist/desktop/tend-desktop-linux-<arch>.tar.gz
sh desktop/package.sh windows   # anywhere: dist/desktop/tend-desktop-windows-amd64.exe
```

`cd desktop && wails dev` runs it with the page reloading as it changes.
A release builds all of them (`.github/workflows/desktop.yml`) and attaches
them to the release of the tag.

`desktop/` is a Go module of its own, so that Wails, cgo and the web view stay
out of tend's: `make check` does not build it. Its Go dependency is Wails
(with what Wails brings, `gorilla/websocket` among it, used for the
inspector). The page's are in `desktop/frontend/package.json`: xterm.js
(the terminal), monaco-editor (the editor), pdfjs-dist, @milkdown/crepe (the
markdown document), papaparse (tables), hunspell-asm with dictionary-pt and
dictionary-en (spelling), and vite to bundle them.

## Checking it

`cmd/tend/desktopbridge_test.go` drives the bridge as the window does: the
session's first space made and a pane typed into, only the panes shown
sent, a save and a refused one, an agent's change handed over and a chosen
file not, a command's lines. The window itself checks from a terminal:

```bash
TEND_RUNTIME_DIR=/tmp/td TEND_DESKTOP_SELFTEST=/path/to/sample/files \
  desktop/build/bin/tend.app/Contents/MacOS/tend-desktop 2>&1 | grep '^page:'
```

makes a space if the session has none, opens a terminal at the bottom and
types in it, goes to another space and back and checks the agent is still
drawn on the right, drags the agent's divider, then opens `code.go`, `notes.md`, `table.csv`, `query.sql`, `image.png`,
`doc.pdf`, `page.html` and `blob.bin` from that folder, saves one, runs a
command in the Logs tab, inspects a page at port 9333 if there is one, and
prints what each drew. Errors in the page always go to the window's stderr.

Checked so far: the self-test on macOS (WKWebView); the window of the first
layout also on Debian 12 arm64 (WebKitGTK, under Xvfb, with screenshots),
not yet the one laid out as VS Code is; the inspector against a real
Chrome. The Windows build compiles; it has not been run on Windows.
