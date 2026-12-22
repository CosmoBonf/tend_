# tend desktop

tend in a window of its own, for macOS, Linux and Windows. The session is the
one the terminal shows — every space, pane, agent and scrollback — and beside
it are what a terminal cannot draw:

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
 ├─ the page: xterm.js draws the session; Monaco, the viewers, the inspector
 ├─ Go: starts the bridge, speaks the DevTools protocol, the menu, dialogs
 └─ tend desktop-bridge   ← run where tend runs: here, or `wsl.exe` on Windows
     ├─ tend attach, on a pty: the ordinary client, its bytes carried in frames
     ├─ files read and written for the editor
     ├─ commands run for the Logs tab
     └─ the desktop socket: the files panel hands it the files to open
```

- **The bridge** (`cmd/tend/desktopbridge.go`) speaks frames over stdin and
  stdout: a kind byte, an id and a length, then the payload. Output and input
  are the terminal's bytes; requests are JSON. On Windows it is started
  through a login shell in WSL, so its first frame follows a mark and
  whatever a profile prints before it is not taken for one.
- **The editor in the middle.** In the ide layout the editor is laid over
  tend's code pane — the files to its left, the agent to its right — rather
  than in a column beside the whole session. The client says where that
  pane's inside is with a private OSC (`ESC ] 7717 ; code ; x,y,cols,rows`,
  `cmd/tend/tui_desktop.go`), only under the window; `hidden` while a menu
  or dialog of tend's is over the panes, empty when there is no code pane,
  and the editor goes back to a column of its own. A file the window takes
  makes the code pane, so the middle is there — as a place only: `tend view
  -place`, or the private `tend-place` sequence to one already open, draws
  nothing and is named after the file. It drew the file at first, and the
  owner saw tend's viewer blink through the editor whenever it moved: two
  editors of one file. The window waits a moment for the pane before it
  shows the editor, which otherwise came up in a column and jumped to the
  middle. The editor closing its last file, or put away, sends
  `7717 ; cmd ; close-code`: the client moves the terminal and the log back
  under the agent and closes the code pane.
- **The title bar's buttons** each open their part and close it on the next
  click. Terminal and "+" are tend's: the window sends
  `ESC ] 7717 ; cmd ; terminal ST` (or `new-terminal`) on the client's input,
  which takes it out before the keys are read and does what its status bar's
  "▴ terminal" and "+" do; the client says what the bottom shows
  (`7717 ; bottom ; terminal`), and the button is lit while it is open.
- **Files from the panel.** While a window shows a session the bridge listens
  on `desktop/<session>.sock` in the runtime directory. The files panel finds
  it from its own automation socket (`transport.DesktopSocketFor`) and hands
  over what is chosen, and in the ide layout what an agent changes; with no
  window, files open as before.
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
session drawn, a save and a refused one, a file handed over by the panel, a
command's lines. The window itself checks from a terminal:

```bash
TEND_RUNTIME_DIR=/tmp/td TEND_DESKTOP_SELFTEST=/path/to/sample/files \
  desktop/build/bin/tend.app/Contents/MacOS/tend-desktop 2>&1 | grep '^page:'
```

opens `code.go`, `notes.md`, `table.csv`, `query.sql`, `image.png`,
`doc.pdf`, `page.html` and `blob.bin` from that folder, saves one, runs a
command in the Logs tab, inspects a page at port 9333 if there is one, and
prints what each drew. Errors in the page always go to the window's stderr.

Checked so far: the self-test on macOS (WKWebView) and on Debian 12 arm64
(WebKitGTK, under Xvfb, with screenshots); the inspector against a real
Chrome. The Windows build compiles; it has not been run on Windows.
