//go:build unix

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/sshconn"
	"github.com/auth-com-br/tend/internal/transport"
	"github.com/auth-com-br/tend/internal/vt"
)

// desktopPeer is the window's side of `tend desktop-bridge`, as the desktop
// app speaks it (desktop/bridge.go).
type desktopPeer struct {
	in io.WriteCloser
	mu sync.Mutex
	// screens are the panes' screens the bridge carried, each as the window
	// draws it.
	screens map[uint32]*vt.Screen
	events  []map[string]any
	answer  map[uint32]chan []byte
	exited  chan string
}

func startDesktopBridge(t *testing.T, session string) *desktopPeer {
	t.Helper()
	runtimeDir := shortDir(t)
	t.Setenv("TEND_RUNTIME_DIR", runtimeDir)
	bin := buildBinary(t)
	cmd := exec.Command(bin, "desktop-bridge", "-s", session)
	cmd.Env = append(os.Environ(), "TEND_RUNTIME_DIR="+runtimeDir, "SHELL=/bin/sh")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &desktopPeer{in: in, screens: map[uint32]*vt.Screen{}, answer: map[uint32]chan []byte{}, exited: make(chan string, 1)}
	t.Cleanup(func() {
		_ = in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
		stopSession(t, session)
	})
	r := bufio.NewReader(out)
	magic := make([]byte, len(desktopMagic))
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != desktopMagic {
		t.Fatalf("the bridge did not start with its mark: %q, %v", magic, err)
	}
	go func() {
		var head [9]byte
		for {
			if _, err := io.ReadFull(r, head[:]); err != nil {
				return
			}
			payload := make([]byte, binary.BigEndian.Uint32(head[5:9]))
			if _, err := io.ReadFull(r, payload); err != nil {
				return
			}
			id := binary.BigEndian.Uint32(head[1:5])
			p.mu.Lock()
			switch head[0] {
			case frameOutput:
				if p.screens[id] == nil {
					p.screens[id] = vt.NewScreen(100, 30, 0)
				}
				_, _ = p.screens[id].Write(payload)
			case frameEvent:
				var ev map[string]any
				_ = json.Unmarshal(payload, &ev)
				p.events = append(p.events, ev)
			case frameAnswer:
				if ch := p.answer[id]; ch != nil {
					ch <- payload
				}
			case frameExit:
				p.exited <- string(payload)
			}
			p.mu.Unlock()
		}
	}()
	return p
}

func screenText(s *vt.Screen) string {
	g := s.Grid()
	out := make([]string, g.Rows())
	for y := range out {
		out[y] = g.Line(y).Text()
	}
	return strings.Join(out, "\n")
}

func (p *desktopPeer) send(kind byte, id uint32, payload []byte) error {
	var head [9]byte
	head[0] = kind
	binary.BigEndian.PutUint32(head[1:5], id)
	binary.BigEndian.PutUint32(head[5:9], uint32(len(payload)))
	if _, err := p.in.Write(head[:]); err != nil {
		return err
	}
	_, err := p.in.Write(payload)
	return err
}

var desktopSeq uint32

func (p *desktopPeer) ask(t *testing.T, req map[string]any) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(p.askRaw(t, req), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// call asks the session's server through the bridge, as the window does.
func (p *desktopPeer) call(t *testing.T, method string, params, result any) {
	t.Helper()
	raw := p.askRaw(t, map[string]any{"method": "call", "call": method, "params": params})
	if result != nil {
		if err := json.Unmarshal(raw, result); err != nil {
			t.Fatalf("%s: %v in %s", method, err, raw)
		}
	}
}

func (p *desktopPeer) askRaw(t *testing.T, req map[string]any) json.RawMessage {
	t.Helper()
	desktopSeq++
	id := desktopSeq
	ch := make(chan []byte, 1)
	p.mu.Lock()
	p.answer[id] = ch
	p.mu.Unlock()
	raw, _ := json.Marshal(req)
	if err := p.send(frameRequest, id, raw); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-ch:
		var a struct {
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		}
		if err := json.Unmarshal(reply, &a); err != nil {
			t.Fatal(err)
		}
		if a.Error != "" {
			t.Fatalf("%v: %s", req["method"], a.Error)
		}
		return a.Result
	case <-time.After(10 * time.Second):
		t.Fatalf("no answer to %v", req["method"])
	}
	return nil
}

func (p *desktopPeer) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		p.mu.Lock()
		done := ok()
		p.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			p.mu.Lock()
			defer p.mu.Unlock()
			var screens []string
			for id, s := range p.screens {
				screens = append(screens, fmt.Sprintf("pane %d:\n%s", id, screenText(s)))
			}
			t.Fatalf("waited for %s; the screens:\n%s", what, strings.Join(screens, "\n"))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// screenOf is a pane's screen as the window has it, "" before any.
func (p *desktopPeer) screenOf(pane uint64) string {
	if s := p.screens[uint32(pane)]; s != nil {
		return screenText(s)
	}
	return ""
}

// firstPane makes the session's first space, as the window does on a first
// launch, and returns its pane.
func (p *desktopPeer) firstPane(t *testing.T) uint64 {
	t.Helper()
	var ws struct{ Workspace uint64 }
	p.call(t, "workspace.new", map[string]any{"name": "space 1"}, &ws)
	var tab struct{ Tab, Pane uint64 }
	p.call(t, "tab.new", map[string]any{"workspace": ws.Workspace, "name": "tab 1", "pane": map[string]any{}}, &tab)
	return tab.Pane
}

// The window is a client of the session: it reads the session's spaces,
// asks for the screens of the panes it shows, and what is typed in one
// reaches that pane. If it regresses, tend desktop opens on blank terminals,
// or what is typed in the agent's goes to another pane.
func TestTheDesktopWindowIsAClientOfTheSession(t *testing.T) {
	p := startDesktopBridge(t, "dsk")
	if path, err := transport.SocketPath("dsk"); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(path); err != nil {
		t.Fatalf("no session server was started for the window: %v", err)
	}
	pane := p.firstPane(t)
	var snap proto.SessionSnapshot
	p.call(t, "session.snapshot", nil, &snap)
	if len(snap.Workspaces) != 1 || len(snap.Workspaces[0].Tabs) != 1 || snap.Workspaces[0].Tabs[0].Panes[0] != pane {
		t.Fatalf("the snapshot does not hold the space the window made: %+v", snap.Workspaces)
	}
	p.call(t, "pane.resize", map[string]any{"pane": pane, "cols": 100, "rows": 30}, nil)
	p.call(t, "pane.subscribe", map[string]any{"panes": []uint64{pane}}, nil)
	if err := p.send(frameInput, uint32(pane), []byte("echo from-the-window-$((6*7))\r")); err != nil {
		t.Fatal(err)
	}
	p.waitFor(t, "what was typed, run in the pane", func() bool { return strings.Contains(p.screenOf(pane), "from-the-window-42") })
}

// A pane the window does not show sends it nothing: an agent drawing in
// another space costs the window no work. If it regresses, every pane of
// every space streams into the window, as tend's whole client once did.
func TestTheDesktopWindowGetsOnlyThePanesItShows(t *testing.T) {
	p := startDesktopBridge(t, "dsk5")
	shown := p.firstPane(t)
	var split struct{ Pane uint64 }
	p.call(t, "pane.split", map[string]any{"target": shown, "direction": "rows", "pane": map[string]any{"title": "terminal"}}, &split)
	// Each at its size, as the window's terminals tell it: a pane no client
	// has sized has none to draw in.
	for _, pane := range []uint64{shown, split.Pane} {
		p.call(t, "pane.resize", map[string]any{"pane": pane, "cols": 100, "rows": 30}, nil)
	}
	p.call(t, "pane.subscribe", map[string]any{"panes": []uint64{shown}}, nil)
	_ = p.send(frameInput, uint32(split.Pane), []byte("echo hidden-$((1+1))\r"))
	_ = p.send(frameInput, uint32(shown), []byte("echo shown-$((1+1))\r"))
	p.waitFor(t, "the shown pane's screen", func() bool { return strings.Contains(p.screenOf(shown), "shown-2") })
	time.Sleep(300 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.screens[uint32(split.Pane)] != nil {
		t.Fatalf("the window was sent a pane it does not show:\n%s", p.screenOf(split.Pane))
	}
}

// The editor reads and writes files through the bridge, and a file changed
// on disk since it was read — by an agent — is not written over. If it
// regresses, saving in the window throws away what an agent just wrote; or,
// as happened when the time was a number JavaScript rounds, every save is
// refused as a conflict.
func TestTheDesktopBridgeSavesAndRefusesToWriteOverAChange(t *testing.T) {
	p := startDesktopBridge(t, "dsk2")
	dir := shortDir(t)
	path := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(path, []byte("first\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	read := p.ask(t, map[string]any{"method": "read", "path": path})
	if data, _ := base64.StdEncoding.DecodeString(read["data"].(string)); string(data) != "first\n" {
		t.Fatalf("read %q", data)
	}
	since, ok := read["mtime"].(string)
	if !ok || since == "" {
		t.Fatalf("mtime is %#v; it must be a string the page cannot round", read["mtime"])
	}

	saved := p.ask(t, map[string]any{"method": "write", "path": path, "since": since, "data": base64.StdEncoding.EncodeToString([]byte("second\n"))})
	if saved["conflict"] == true {
		t.Fatal("a save of the file as it was read was refused as a conflict")
	}
	if got, _ := os.ReadFile(path); string(got) != "second\n" {
		t.Fatalf("saved %q", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("the save changed the file's permissions to %v", info.Mode().Perm())
	}

	// An agent writes to it now; the window still holds what it read before.
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(path, []byte("the agent's\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	stale := p.ask(t, map[string]any{"method": "write", "path": path, "since": saved["mtime"], "data": base64.StdEncoding.EncodeToString([]byte("mine\n"))})
	if stale["conflict"] != true {
		t.Fatal("a save over a file changed on disk was not refused")
	}
	if got, _ := os.ReadFile(path); string(got) != "the agent's\n" {
		t.Fatalf("the agent's change was written over: %q", got)
	}
}

// The files panels of the session find the window by its socket, and what
// an agent changed opens in the window's editor; a file someone chooses in a
// panel of the terminal's opens there, in the terminal. If it regresses,
// the window and the terminal fight over the same files — two editors at
// once, as tend 0.16 had.
func TestAnAgentsChangeOpensInTheWindowAndAChoiceStaysInTheTerminal(t *testing.T) {
	p := startDesktopBridge(t, "dsk3")
	api, err := transport.APISocketPath("dsk3")
	if err != nil {
		t.Fatal(err)
	}
	sock := transport.DesktopSocketFor(api)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if conn, err := net.Dial("unix", sock); err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the window's socket is not at %s, where a pane looks for it", sock)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// What a panel sends (internal/explorer/desktop.go toDesktop): a file
	// chosen, and a file an agent changed.
	ask := func(req map[string]any) bool {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		raw, _ := json.Marshal(req)
		_, _ = conn.Write(append(raw, '\n'))
		reply, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var a struct{ OK bool }
		_ = json.Unmarshal(reply, &a)
		return a.OK
	}
	if ask(map[string]any{"open": "/some/project/chosen.go", "line": 3, "edit": true}) {
		t.Fatal("a file chosen in a panel of the terminal's was taken by the window")
	}
	ask(map[string]any{"open": "/some/project/main.go", "line": 12, "changed": true})
	p.waitFor(t, "the change handed to the window", func() bool {
		for _, ev := range p.events {
			if ev["type"] == "open" && ev["path"] == "/some/project/main.go" && ev["line"] == float64(12) && ev["changed"] == true {
				return true
			}
		}
		return false
	})
}

// A command run for the window's Logs tab reports each line, which stream
// it came on, and how it ended. If it regresses, the Logs tab stays empty or
// never says the program stopped.
func TestTheDesktopBridgeRunsACommandForTheLogs(t *testing.T) {
	p := startDesktopBridge(t, "dsk4")
	p.ask(t, map[string]any{"method": "run", "id": "a", "command": "echo out; echo err 1>&2; exit 3", "dir": shortDir(t)})
	p.waitFor(t, "the command's lines and its end", func() bool {
		var out, errs, exit bool
		for _, ev := range p.events {
			switch {
			case ev["type"] == "proc" && ev["stream"] == "stdout" && ev["line"] == "out":
				out = true
			case ev["type"] == "proc" && ev["stream"] == "stderr" && ev["line"] == "err":
				errs = true
			case ev["type"] == "proc-exit" && ev["code"] == float64(3):
				exit = true
			}
		}
		return out && errs && exit
	})
}

// TestTheWindowListsTheSavedSSHConnectionsWithoutTheirPasswords: the
// window's SSH list is the one kept in the terminal, so a connection saved
// there can be opened from the window, and the password saved with it never
// reaches the page, where the inspector would show it.
func TestTheWindowListsTheSavedSSHConnectionsWithoutTheirPasswords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.toml")
	store := sshconn.Store{GroupNames: []string{"work"}}
	saved := store.Put(sshconn.Connection{Name: "box", Group: "work", Host: "10.0.0.9", User: "me", Password: "s3cret-pass"})
	if err := sshconn.Save(path, store); err != nil {
		t.Fatal(err)
	}
	t.Setenv(sshconn.PathEnv, path)
	p := startDesktopBridge(t, "dsk5")

	raw := p.askRaw(t, map[string]any{"method": "ssh"})
	if strings.Contains(string(raw), "s3cret-pass") {
		t.Fatalf("the password reached the window: %s", raw)
	}
	var list struct {
		Connections []desktopSSH `json:"connections"`
		Groups      []string     `json:"groups"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	want := desktopSSH{ID: saved.ID, Name: "box", Group: "work", Target: "me@10.0.0.9", Password: true}
	if len(list.Connections) != 1 || list.Connections[0] != want || len(list.Groups) != 1 || list.Groups[0] != "work" {
		t.Fatalf("the list = %s, want %+v in group work", raw, want)
	}

	var cmd struct {
		Name    string   `json:"name"`
		Command []string `json:"command"`
	}
	if err := json.Unmarshal(p.askRaw(t, map[string]any{"method": "ssh-command", "id": saved.ID}), &cmd); err != nil {
		t.Fatal(err)
	}
	if cmd.Name != "box" || !slices.Equal(cmd.Command, saved.PaneCommand()) {
		t.Fatalf("the command = %v, want %v", cmd.Command, saved.PaneCommand())
	}
	if strings.Contains(strings.Join(cmd.Command, " "), "s3cret-pass") {
		t.Fatalf("the password is in the pane's command: %v", cmd.Command)
	}
}

// TestTheWindowSendsAndFetchesFilesOverSSH: the window browses the other
// machine of a saved connection and copies files both ways, as tend's
// remote files panel does. If it regresses, an ssh space in the window has
// no files, and nothing can be sent to the server or brought back.
//
// ssh here is a stand-in that runs the far side's command on this machine,
// as the remote panel's own tests do (explorer/remote_test.go): the scripts
// and their quoting are tested through a real sh, the network is not.
func TestTheWindowSendsAndFetchesFilesOverSSH(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// go keeps its caches under HOME, and the bridge is built after HOME
	// moves: they are named where they are.
	for _, v := range []string{"GOPATH", "GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", v).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(v, strings.TrimSpace(string(out)))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	far := t.TempDir()
	if err := os.WriteFile(filepath.Join(far, "on the server.txt"), []byte("from far away"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ssh.toml")
	store := sshconn.Store{}
	c := store.Put(sshconn.Connection{Name: "box", Host: "box"})
	if err := sshconn.Save(path, store); err != nil {
		t.Fatal(err)
	}
	t.Setenv(sshconn.PathEnv, path)
	p := startDesktopBridge(t, "dsk6")

	var list []desktopRemoteEntry
	if err := json.Unmarshal(p.askRaw(t, map[string]any{"method": "ssh-list", "id": c.ID, "path": far}), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "on the server.txt" || list[0].Dir {
		t.Fatalf("the far folder lists %+v", list)
	}

	ended := func(up bool) map[string]any {
		var end map[string]any
		p.waitFor(t, "the copy's end", func() bool {
			for _, ev := range p.events {
				if ev["type"] == "transfer-end" && ev["up"] == up {
					end = ev
					return true
				}
			}
			return false
		})
		if end["error"] != nil {
			t.Fatalf("the copy failed: %v", end["error"])
		}
		return end
	}

	p.ask(t, map[string]any{"method": "ssh-get", "id": c.ID, "paths": []string{filepath.Join(far, "on the server.txt")}})
	end := ended(false)
	got, _ := end["done"].([]any)
	if len(got) != 1 {
		t.Fatalf("the download went to %v", end["done"])
	}
	if data, err := os.ReadFile(got[0].(string)); err != nil || string(data) != "from far away" {
		t.Fatalf("the download holds %q, %v", data, err)
	}
	if !strings.HasPrefix(got[0].(string), home) {
		t.Fatalf("the download went to %s, not the downloads folder under %s", got[0], home)
	}

	local := filepath.Join(t.TempDir(), "from here.txt")
	if err := os.WriteFile(local, []byte("sent"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.ask(t, map[string]any{"method": "ssh-put", "id": c.ID, "paths": []string{local}, "dest": far})
	ended(true)
	if data, err := os.ReadFile(filepath.Join(far, "from here.txt")); err != nil || string(data) != "sent" {
		t.Fatalf("the server got %q, %v", data, err)
	}

	// The transfer panel fetches into the folder it shows, and changes the
	// other machine's files as the remote panel's menu does.
	here := t.TempDir()
	p.mu.Lock()
	p.events = nil
	p.mu.Unlock()
	p.ask(t, map[string]any{"method": "ssh-get", "id": c.ID, "paths": []string{filepath.Join(far, "from here.txt")}, "dest": here})
	ended(false)
	if data, err := os.ReadFile(filepath.Join(here, "from here.txt")); err != nil || string(data) != "sent" {
		t.Fatalf("fetched into the folder shown: %q, %v", data, err)
	}
	p.ask(t, map[string]any{"method": "ssh-op", "id": c.ID, "command": "mkdir", "path": filepath.Join(far, "new folder")})
	p.ask(t, map[string]any{"method": "ssh-op", "id": c.ID, "command": "rename", "path": filepath.Join(far, "from here.txt"), "dest": filepath.Join(far, "new folder", "moved.txt")})
	if _, err := os.Stat(filepath.Join(far, "new folder", "moved.txt")); err != nil {
		t.Fatalf("the rename into the new folder: %v", err)
	}
	p.ask(t, map[string]any{"method": "ssh-op", "id": c.ID, "command": "delete", "path": filepath.Join(far, "new folder")})
	if _, err := os.Stat(filepath.Join(far, "new folder")); !os.IsNotExist(err) {
		t.Fatalf("the folder deleted is still there: %v", err)
	}
}

// TestTheWindowKeepsTheSSHConnectionsAsTheTerminalDoes: the window's
// connection manager adds, edits, copies, moves and deletes connections and
// their groups in tend's own file, and a password typed once stays saved
// though the window never sees it again. If it regresses, an edit made in
// the window wipes the password, or the terminal's list disagrees with it.
func TestTheWindowKeepsTheSSHConnectionsAsTheTerminalDoes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.toml")
	t.Setenv(sshconn.PathEnv, path)
	p := startDesktopBridge(t, "dsk7")
	load := func() sshconn.Store {
		s, err := sshconn.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	var made struct{ ID string }
	raw := p.askRaw(t, map[string]any{"method": "ssh-save", "params": map[string]any{"name": "web", "group": "prod", "host": "deploy@10.0.0.5", "port": "2222", "password": "pw1"}})
	if err := json.Unmarshal(raw, &made); err != nil {
		t.Fatal(err)
	}
	c, ok := load().Find(made.ID)
	if !ok || c.User != "deploy" || c.Host != "10.0.0.5" || c.Port != 2222 || c.Password != "pw1" || c.Group != "prod" {
		t.Fatalf("saved %+v", c)
	}
	if g := load().Groups(); len(g) != 1 || g[0] != "prod" {
		t.Fatalf("groups %v, want the connection's group made", g)
	}

	// Edited with the password left empty: the saved one stays.
	p.ask(t, map[string]any{"method": "ssh-save", "params": map[string]any{"id": made.ID, "name": "web2", "group": "prod", "host": "10.0.0.6", "user": "deploy"}})
	if c, _ := load().Find(made.ID); c.Name != "web2" || c.Host != "10.0.0.6" || c.Password != "pw1" || c.Port != 0 {
		t.Fatalf("edited %+v, want the password kept", c)
	}
	// A copy takes the password of the one it copies.
	var copied struct{ ID string }
	_ = json.Unmarshal(p.askRaw(t, map[string]any{"method": "ssh-save", "params": map[string]any{"name": "web3", "host": "10.0.0.7", "keep_from": made.ID}}), &copied)
	if c, _ := load().Find(copied.ID); copied.ID == made.ID || c.Password != "pw1" {
		t.Fatalf("the copy is %+v", c)
	}
	if strings.Contains(string(p.askRaw(t, map[string]any{"method": "ssh-details", "id": made.ID})), "pw1") {
		t.Fatal("the edit form was sent the password")
	}

	p.ask(t, map[string]any{"method": "ssh-edit", "params": map[string]any{"op": "move", "id": copied.ID, "group": "staging"}})
	p.ask(t, map[string]any{"method": "ssh-edit", "params": map[string]any{"op": "group-rename", "group": "prod", "name": "live"}})
	s := load()
	if c, _ := s.Find(made.ID); c.Group != "live" {
		t.Fatalf("renaming the group left %+v", c)
	}
	if c, _ := s.Find(copied.ID); c.Group != "staging" {
		t.Fatalf("moving left %+v", c)
	}
	p.ask(t, map[string]any{"method": "ssh-edit", "params": map[string]any{"op": "group-delete", "group": "live"}})
	p.ask(t, map[string]any{"method": "ssh-edit", "params": map[string]any{"op": "delete", "id": copied.ID}})
	s = load()
	if c, ok := s.Find(made.ID); !ok || c.Group != "" {
		t.Fatalf("deleting the group lost or kept %+v", c)
	}
	if _, ok := s.Find(copied.ID); ok || slices.Contains(s.Groups(), "live") {
		t.Fatalf("deleted ones are still there: %+v", s)
	}
}

// TestTheWindowsGitViewDoesWhatTheFilesPanelDoes: the window's Git view
// lists a repository's changes, shows a diff, stages, commits and lists the
// branches through the files panel's own code. If it regresses, the window
// says something about a repository the panel does not.
func TestTheWindowsGitViewDoesWhatTheFilesPanelDoes(t *testing.T) {
	// The window commits through the bridge, which git signs with whoever
	// the machine says; a CI machine says nobody, and git refuses.
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "t")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "t@t")
	}
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-q", "-m", "first")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := startDesktopBridge(t, "dsk8")
	ask := func(params map[string]any) json.RawMessage {
		return p.askRaw(t, map[string]any{"method": "git", "params": params})
	}
	var v struct {
		Branch  string `json:"branch"`
		Changes []struct {
			Path     string `json:"path"`
			Staged   bool   `json:"staged"`
			Unstaged bool   `json:"unstaged"`
		} `json:"changes"`
	}
	_ = json.Unmarshal(ask(map[string]any{"op": "status", "dir": repo}), &v)
	if v.Branch != "main" || len(v.Changes) != 1 || v.Changes[0].Path != "a.txt" || !v.Changes[0].Unstaged {
		t.Fatalf("status = %+v", v)
	}
	var d struct{ Diff string }
	_ = json.Unmarshal(ask(map[string]any{"op": "diff", "dir": repo, "path": "a.txt"}), &d)
	if !strings.Contains(d.Diff, "-one") || !strings.Contains(d.Diff, "+two") {
		t.Fatalf("diff = %q", d.Diff)
	}
	ask(map[string]any{"op": "stage", "dir": repo, "path": "a.txt"})
	_ = json.Unmarshal(ask(map[string]any{"op": "status", "dir": repo}), &v)
	if len(v.Changes) != 1 || !v.Changes[0].Staged {
		t.Fatalf("after staging, %+v", v)
	}
	ask(map[string]any{"op": "commit", "dir": repo, "message": "second"})
	_ = json.Unmarshal(ask(map[string]any{"op": "status", "dir": repo}), &v)
	if len(v.Changes) != 0 {
		t.Fatalf("after the commit, %+v", v)
	}
	var log []struct{ Subject string }
	_ = json.Unmarshal(ask(map[string]any{"op": "log", "dir": repo}), &log)
	if len(log) != 2 || log[0].Subject != "second" {
		t.Fatalf("log = %+v", log)
	}
	ask(map[string]any{"op": "switch", "dir": repo, "branch": "feature", "new": true})
	var branches []struct {
		Name    string
		Current bool
	}
	_ = json.Unmarshal(ask(map[string]any{"op": "branches", "dir": repo}), &branches)
	current := ""
	for _, b := range branches {
		if b.Current {
			current = b.Name
		}
	}
	if len(branches) != 2 || current != "feature" {
		t.Fatalf("branches = %+v", branches)
	}

	// A repository not on GitHub has no CI, and says so.
	raw, _ := json.Marshal(map[string]any{"method": "ci", "params": map[string]any{"op": "runs", "dir": repo}})
	desktopSeq++
	id := desktopSeq
	ch := make(chan []byte, 1)
	p.mu.Lock()
	p.answer[id] = ch
	p.mu.Unlock()
	if err := p.send(frameRequest, id, raw); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-ch:
		if !strings.Contains(string(reply), "error") {
			t.Fatalf("the CI of a repository with no GitHub answered %s", reply)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no answer about the CI")
	}

	// Resuming a conversation runs the agent's own resume.
	var r struct {
		Command []string `json:"command"`
		Typed   string   `json:"typed"`
	}
	_ = json.Unmarshal(p.askRaw(t, map[string]any{"method": "resume-command", "params": map[string]any{"agent": "claude", "id": "abc-123", "dir": "/tmp/x"}}), &r)
	if len(r.Command) == 0 || !strings.Contains(strings.Join(r.Command, " "), "abc-123") || !strings.HasPrefix(r.Typed, "cd ") {
		t.Fatalf("resume = %+v", r)
	}
}

// TestTheWindowReadsTheMonitorTheTerminalIsConnectedTo: the window's Errors
// view lists a GlitchTip server's errors with the token tend's settings
// keep, reads one's latest event with the prompt that hands it to an
// agent, and marks it resolved. If it regresses, the window shows nothing
// of a server the terminal panel is connected to.
func TestTheWindowReadsTheMonitorTheTerminalIsConnectedTo(t *testing.T) {
	var resolved []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch p := r.URL.Path; {
		case p == "/api/0/organizations/":
			_, _ = io.WriteString(w, `[{"slug":"shop","name":"Shop"}]`)
		case p == "/api/0/organizations/shop/projects/":
			_, _ = io.WriteString(w, `[{"slug":"api","name":"api","platform":"node"}]`)
		case p == "/api/0/organizations/shop/issues/":
			_, _ = io.WriteString(w, `[{"id":"75","shortId":"API-26","title":"KnexTimeoutError: pool full","level":"error","status":"unresolved","count":"3","lastSeen":"2026-08-09T12:00:00Z","project":{"slug":"api"}}]`)
		case p == "/api/0/issues/75/events/latest/":
			_, _ = io.WriteString(w, `{"eventID":"e1","title":"KnexTimeoutError","platform":"node","entries":[{"type":"exception","data":{"values":[{"type":"KnexTimeoutError","value":"pool full","stacktrace":{"frames":[{"absPath":"/app/src/Score.js","lineNo":144,"function":"complement","inApp":true}]}}]}}]}`)
		case p == "/api/0/issues/75/" && r.Method == http.MethodPut:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			resolved = append(resolved, body["status"])
			_, _ = io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	settings := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(settings, []byte("[errors.sources.shop]\nurl = \""+srv.URL+"\"\ntoken = \"good\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEND_CONFIG", settings)
	p := startDesktopBridge(t, "dsk9")
	ask := func(params map[string]any) json.RawMessage {
		return p.askRaw(t, map[string]any{"method": "errors", "params": params})
	}
	var sources struct{ Sources []string }
	_ = json.Unmarshal(ask(map[string]any{"op": "sources"}), &sources)
	if len(sources.Sources) != 1 || sources.Sources[0] != "shop" {
		t.Fatalf("sources = %+v", sources)
	}
	var issues []struct{ ID, ShortID, Org, Title string }
	_ = json.Unmarshal(ask(map[string]any{"op": "issues", "source": "shop"}), &issues)
	if len(issues) != 1 || issues[0].ShortID != "API-26" || issues[0].Org != "shop" {
		t.Fatalf("issues = %+v", issues)
	}
	issue, _ := json.Marshal(issues[0])
	var latest struct{ Prompt string }
	_ = json.Unmarshal(ask(map[string]any{"op": "latest", "source": "shop", "org": "shop", "issue": "75", "body": string(issue)}), &latest)
	if !strings.Contains(latest.Prompt, "Score.js") {
		t.Fatalf("the prompt for an agent = %q", latest.Prompt)
	}
	ask(map[string]any{"op": "status", "source": "shop", "org": "shop", "issue": "75", "status": "resolved"})
	if len(resolved) != 1 || resolved[0] != "resolved" {
		t.Fatalf("resolved = %v", resolved)
	}
}

// TestTheWindowMakesAndRemovesASpacesWorktree: the space's menu makes a
// worktree of its repository, lists it, and removes it, through the same
// automation the terminal's menu uses. If it regresses, the window's
// worktree items do nothing, or something other than the terminal's.
func TestTheWindowMakesAndRemovesASpacesWorktree(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	p := startDesktopBridge(t, "dsk10")
	var ws struct {
		Workspace uint64 `json:"workspace"`
	}
	p.call(t, "workspace.new", map[string]any{"name": "repo", "dir": repo}, &ws)
	ask := func(params map[string]any) json.RawMessage {
		params["workspace"] = ws.Workspace
		return p.askRaw(t, map[string]any{"method": "worktree", "params": params})
	}
	var name struct{ Branch string }
	_ = json.Unmarshal(ask(map[string]any{"op": "name"}), &name)
	if name.Branch == "" {
		t.Fatal("no branch name offered")
	}
	ask(map[string]any{"op": "create", "branch": name.Branch})
	var list []struct {
		Branch string
		Path   string
		Open   bool
	}
	_ = json.Unmarshal(ask(map[string]any{"op": "list"}), &list)
	var made string
	for _, w := range list {
		if w.Branch == name.Branch {
			made = w.Path
			if !w.Open {
				t.Errorf("the worktree made is not open in a space: %+v", w)
			}
		}
	}
	if made == "" {
		t.Fatalf("the worktree %s is not listed: %+v", name.Branch, list)
	}
	var snap struct {
		Workspaces []struct {
			ID  uint64 `json:"id"`
			Dir string `json:"dir"`
		} `json:"workspaces"`
	}
	p.call(t, "session.snapshot", map[string]any{}, &snap)
	var wtSpace uint64
	for _, w := range snap.Workspaces {
		if w.ID != ws.Workspace {
			wtSpace = w.ID
		}
	}
	if wtSpace == 0 {
		t.Fatalf("no space for the worktree: %+v", snap)
	}
	p.askRaw(t, map[string]any{"method": "worktree", "params": map[string]any{"op": "remove", "workspace": wtSpace}})
	if _, err := os.Stat(made); !os.IsNotExist(err) {
		t.Fatalf("the worktree's folder is still there: %v", err)
	}
}

// TestTheWindowsSettingsAreTheTerminalsAndWriteTheSameFile: the window lists
// the rows of tend's settings screen, changes one into the settings file as
// the screen does, and then reads the language and the theme's colours from
// it. If it regresses, the window's settings are a second list that drifts
// from the terminal's, or a choice made there is not what tend reads.
func TestTheWindowsSettingsAreTheTerminalsAndWriteTheSameFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the hooks rows look at the agents' settings here
	// The rows are labelled in the language set, which is the process's;
	// put back, or every test after this one reads Portuguese.
	t.Cleanup(func() { i18n.Set(i18n.English) })
	settings := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(settings, []byte("[ui]\nlanguage = \"en\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEND_CONFIG", settings)
	ask := func(params map[string]any) map[string]any {
		raw, _ := json.Marshal(params)
		got, err := desktopSettings(raw)
		if err != nil {
			t.Fatalf("%v: %v", params, err)
		}
		out, _ := json.Marshal(got)
		var m map[string]any
		_ = json.Unmarshal(out, &m)
		return m
	}
	list := ask(map[string]any{"op": "list"})
	rows, _ := list["rows"].([]any)
	if len(rows) < len(settingRows) {
		t.Fatalf("the window lists %d rows, the screen has %d", len(rows), len(settingRows))
	}
	if first, _ := rows[0].(map[string]any); first["id"] != "ui.language" || first["group"] != "both" {
		t.Fatalf("the first row = %v, want the language, for the window too", first)
	}
	ask(map[string]any{"op": "set", "id": "ui.theme.name", "value": `"dracula"`})
	ask(map[string]any{"op": "set", "id": "ui.language", "value": `"pt-BR"`})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Theme.Name != "dracula" || cfg.Language() != "pt-BR" {
		t.Fatalf("the file has theme %q and language %q", cfg.UI.Theme.Name, cfg.Language())
	}
	now := ask(map[string]any{})
	palette, _ := now["palette"].(map[string]any)
	if now["language"] != "pt-BR" || palette["accent"] == nil {
		t.Fatalf("the window reads %v", now)
	}
	if _, err := desktopSettings(json.RawMessage(`{"op":"set","id":"ui.theme.name","value":"\"no-such\""}`)); err == nil {
		t.Fatal("a choice the row does not have was written")
	}
}
