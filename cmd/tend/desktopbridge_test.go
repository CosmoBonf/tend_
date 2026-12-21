//go:build unix

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/transport"
	"github.com/auth-com-br/tend/internal/vt"
)

// desktopPeer is the window's side of `tend desktop-bridge`, as the desktop
// app speaks it (desktop/bridge.go).
type desktopPeer struct {
	in     io.WriteCloser
	mu     sync.Mutex
	screen *vt.Screen
	events []map[string]any
	answer map[uint32]chan []byte
	exited chan string
}

func startDesktopBridge(t *testing.T, session string) *desktopPeer {
	t.Helper()
	runtimeDir := shortDir(t)
	t.Setenv("TEND_RUNTIME_DIR", runtimeDir)
	bin := buildBinary(t)
	cmd := exec.Command(bin, "desktop-bridge", "-s", session, "-cols", "100", "-rows", "30")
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
	p := &desktopPeer{in: in, screen: vt.NewScreen(100, 30, 0), answer: map[uint32]chan []byte{}, exited: make(chan string, 1)}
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
				_, _ = p.screen.Write(payload)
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
			Result map[string]any `json:"result"`
			Error  string         `json:"error"`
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
			t.Fatalf("waited for %s; the screen:\n%s", what, screenText(p.screen))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The window shows a session through the bridge: tend's own client on a pty,
// carried in frames. If it regresses, tend desktop opens on a blank terminal
// — or on another session than the one the terminal shows.
func TestTheDesktopBridgeDrawsTheSessionAsATerminalWould(t *testing.T) {
	p := startDesktopBridge(t, "dsk")
	p.waitFor(t, "the session drawn", func() bool { return strings.Contains(screenText(p.screen), "┌") })
	if path, err := transport.SocketPath("dsk"); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(path); err != nil {
		t.Fatalf("no session server was started for the window: %v", err)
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

// A file chosen in the files panel opens in the window when one shows the
// session: the panel finds it by its own automation socket. If it
// regresses, files open in a terminal editor in a tab beside the window's
// editor, and an agent's changes do not appear there.
func TestAFileChosenInThePanelOpensInTheWindow(t *testing.T) {
	p := startDesktopBridge(t, "dsk3")
	p.waitFor(t, "the session drawn", func() bool { return strings.Contains(screenText(p.screen), "┌") })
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
	opener := &explorer.SessionOpener{Socket: api, Pane: "1"}
	if err := opener.Open("/some/project/main.go", 12); err != nil {
		t.Fatalf("opening in the window: %v", err)
	}
	p.waitFor(t, "the file handed to the window", func() bool {
		for _, ev := range p.events {
			if ev["type"] == "open" && ev["path"] == "/some/project/main.go" && ev["line"] == float64(12) && ev["edit"] == true {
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
