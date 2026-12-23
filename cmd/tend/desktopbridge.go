//go:build unix

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/auth-com-br/tend/internal/client"
	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/transport"
)

// The desktop bridge is what tend desktop's window runs to show a session.
// It runs where tend runs — on this machine, or inside WSL for a window on
// Windows — and talks to the window over stdin and stdout, so that the same
// bridge serves every platform without the window needing a terminal of its
// own: on Windows there is none for a program in WSL.
//
// The window is a client of the session as tend's own is, not a terminal
// showing tend's client: the bridge connects to the session's server and
// carries its calls, its events and the screens of the panes the window
// shows, each pane on its own. The window lays them out itself, as VS Code
// does — the files on the left, the editor in the middle, the agent on the
// right, terminals at the bottom. It drew tend's whole client first, with the
// editor laid over the code pane, and the two layouts never quite agreed:
// switching spaces blanked the agent and swapped the places of the code and
// the agent (the owner's report). Besides the session the bridge reads and
// writes files for the window's editor and runs commands for its log.
//
// A frame is a kind byte, a request id and a length, both big-endian uint32,
// then the payload:
//
//	window → bridge: 'i' input (the id is the pane), 'q' request (JSON)
//	bridge → window: 'o' a pane's screen (the id is the pane), 'a' answer
//	                 (JSON), 'e' event (JSON), 'x' the session is gone
//
// The first frame is preceded by desktopMagic: on Windows the bridge is
// started through a login shell in WSL, and a profile that prints something
// must not be taken for a frame.
const desktopMagic = "\x00tend-desktop-" + desktopProtocol + "\n"

// desktopProtocol is the version of what the bridge and the window say to
// each other; desktop-bridge -protocol prints it.
const desktopProtocol = "2"

const (
	frameInput   = 'i'
	frameRequest = 'q'
	frameOutput  = 'o'
	frameAnswer  = 'a'
	frameEvent   = 'e'
	frameExit    = 'x'
)

// maxDesktopFile is the largest file the window's editor and viewers are
// given: a PDF or an image is read whole, and a log of gigabytes is not a
// file to open in an editor.
const maxDesktopFile = 64 << 20

// desktopReconnect is how long the bridge tries to reach the session again
// when its server goes away: a handoff or a restart takes a moment, and the
// window should come back by itself rather than say the session ended.
const desktopReconnect = 30 * time.Second

type desktopBridge struct {
	mu  sync.Mutex // one frame at a time on stdout
	out io.Writer

	name string
	// cmu guards client, which is replaced when the session's server is.
	cmu    sync.Mutex
	client *client.Client
	lost   chan struct{}

	procMu sync.Mutex
	procs  map[string]*exec.Cmd
}

func (b *desktopBridge) send(kind byte, id uint32, payload []byte) {
	var head [9]byte
	head[0] = kind
	binary.BigEndian.PutUint32(head[1:5], id)
	binary.BigEndian.PutUint32(head[5:9], uint32(len(payload)))
	b.mu.Lock()
	defer b.mu.Unlock()
	_, _ = b.out.Write(head[:])
	_, _ = b.out.Write(payload)
}

func (b *desktopBridge) event(v any) {
	raw, err := json.Marshal(v)
	if err == nil {
		b.send(frameEvent, 0, raw)
	}
}

// The bridge is the session's client.Handler: what the server sends is
// passed on to the window as it comes.

func (b *desktopBridge) Event(ev proto.Event) { b.event(map[string]any{"type": "tend", "event": ev}) }

// PaneOutput passes a pane's screen on; the window draws it in that pane's
// terminal. The screen is whole each time (the server's sendScreen), so one
// the window skips leaves nothing wrong behind.
func (b *desktopBridge) PaneOutput(pane uint64, data []byte) {
	b.send(frameOutput, uint32(pane), data)
}

func (b *desktopBridge) Disconnected() {
	select {
	case b.lost <- struct{}{}:
	default:
	}
}

func (b *desktopBridge) current() (*client.Client, error) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.client == nil {
		return nil, errors.New("not connected to the session")
	}
	return b.client, nil
}

func runDesktopBridge(args []string) error {
	fs := flag.NewFlagSet("desktop-bridge", flag.ExitOnError)
	name := fs.String("s", transport.DefaultSessionName, "session name")
	// Taken and not used: the window of the first desktop named its size,
	// and one of those may start this bridge.
	_ = fs.Int("cols", 0, "not used")
	_ = fs.Int("rows", 0, "not used")
	protocol := fs.Bool("protocol", false, "print the protocol the bridge speaks, and exit")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(),
			"usage: tend desktop-bridge [-s session]\n\n"+
				"what tend desktop's window runs to show a session: a client of the\n"+
				"session, carried over stdin and stdout with the window's files and\n"+
				"logs. not meant to be run by hand.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *protocol {
		// How a window tells this bridge from one of the first desktop,
		// which drew tend's whole client and spoke another protocol: that
		// one does not know the flag and exits 2.
		fmt.Println(desktopProtocol)
		return nil
	}
	b := &desktopBridge{out: os.Stdout, name: *name, procs: map[string]*exec.Cmd{}, lost: make(chan struct{}, 1)}
	c, err := openSessionOn("", *name, b)
	if err != nil {
		return err
	}
	b.client = c
	if _, err := os.Stdout.WriteString(desktopMagic); err != nil {
		return err
	}

	if path, err := transport.DesktopSocketPath(*name); err == nil {
		if ln, err := listenDesktop(path); err == nil {
			defer func() { ln.Close(); os.Remove(path) }()
			go b.serveDesktop(ln)
		}
	}

	windowGone := make(chan struct{})
	go func() {
		b.readWindow(os.Stdin)
		close(windowGone)
	}()

	code := 0
	for done := false; !done; {
		select {
		case <-windowGone:
			done = true
		case <-b.lost:
			if !b.reconnect(windowGone) {
				code, done = 1, true
			}
		}
	}
	b.cmu.Lock()
	if b.client != nil {
		_ = b.client.Close()
	}
	b.cmu.Unlock()
	b.stopAll()
	b.send(frameExit, 0, []byte(strconv.Itoa(code)))
	return nil
}

// reconnect reaches the session again after its server went away, and says
// so to the window, which asks for what it shows again. False when the
// session did not come back, or the window went.
func (b *desktopBridge) reconnect(windowGone <-chan struct{}) bool {
	b.cmu.Lock()
	b.client = nil
	b.cmu.Unlock()
	b.event(map[string]any{"type": "lost"})
	deadline := time.Now().Add(desktopReconnect)
	for time.Now().Before(deadline) {
		select {
		case <-windowGone:
			return false
		case <-time.After(250 * time.Millisecond):
		}
		// Not openSessionOn: a server that is gone for good is not started
		// again behind the person's back, the way their asking for a
		// session would.
		path, err := transport.SocketPath(b.name)
		if err != nil {
			return false
		}
		c, err := client.Dial(path, b)
		if err != nil {
			continue
		}
		b.cmu.Lock()
		b.client = c
		b.cmu.Unlock()
		b.event(map[string]any{"type": "reconnected"})
		return true
	}
	return false
}

// readWindow takes the window's frames until it goes away.
func (b *desktopBridge) readWindow(r io.Reader) {
	in := bufio.NewReaderSize(r, 64<<10)
	var head [9]byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return
		}
		id := binary.BigEndian.Uint32(head[1:5])
		size := binary.BigEndian.Uint32(head[5:9])
		if size > maxDesktopFile*2 {
			return
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(in, payload); err != nil {
			return
		}
		switch head[0] {
		case frameInput:
			if c, err := b.current(); err == nil && id != 0 {
				_ = c.SendInput(uint64(id), payload)
			}
		case frameRequest:
			go b.answer(id, payload)
		}
	}
}

// listenDesktop listens on the desktop socket, in a directory only this user
// can enter: what arrives there is opened in an editor. One left by a window
// that crashed is taken over; one a window still answers on is not.
func listenDesktop(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if conn, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
		conn.Close()
		return nil, errors.New("another window shows this session")
	}
	_ = os.Remove(path)
	return net.Listen("unix", path)
}

// desktopOpen is what the files panel sends: a file to show, at a line, to
// edit or to read, or one an agent has just changed.
type desktopOpen struct {
	Open    string `json:"open"`
	Line    int    `json:"line,omitempty"`
	Edit    bool   `json:"edit,omitempty"`
	Changed bool   `json:"changed,omitempty"`
}

// serveDesktop takes what a files panel in the session hands to a window.
// A file chosen in a panel is not the window's: a panel is tend's, seen in a
// terminal, and the file opens there — the answer says the window did not
// take it. The window is the window and the terminal the terminal, the owner
// asked, after a file chosen in one opened in both. What an agent changed is
// shown in the window too, where it opens by itself in the editor.
func (b *desktopBridge) serveDesktop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			line, err := bufio.NewReader(conn).ReadBytes('\n')
			if err != nil {
				return
			}
			var req desktopOpen
			if json.Unmarshal(line, &req) != nil || req.Open == "" {
				_, _ = conn.Write([]byte("{\"error\":\"what to open?\"}\n"))
				return
			}
			if req.Changed {
				b.event(map[string]any{"type": "open", "path": req.Open, "line": req.Line, "changed": true})
			}
			_, _ = conn.Write([]byte("{\"ok\":false}\n"))
		}()
	}
}

type desktopRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Data   string `json:"data"`
	// Since is the modification time the window read the file at, in
	// nanoseconds: a file changed on disk since is not written over. A
	// string, as every time here is: JavaScript's numbers hold 53 bits, and
	// a time in nanoseconds rounded there never matched the file's, so every
	// save was taken for a conflict.
	Since   string `json:"since"`
	ID      string `json:"id"`
	Command string `json:"command"`
	Dir     string `json:"dir"`
	// Call and Params are a call to the session's server, passed through
	// as they are: the window asks for the snapshot, subscribes to panes,
	// splits and closes them, as tend's own client does.
	Call   string          `json:"call"`
	Params json.RawMessage `json:"params"`
	// Paths, IsDir and Dest are a copy over ssh: what is sent, whether the
	// thing fetched is a folder, and the folder it goes into.
	Paths []string `json:"paths"`
	IsDir bool     `json:"is_dir"`
	Dirs  []string `json:"dirs"`
	Dest  string   `json:"dest"`
}

func (b *desktopBridge) answer(id uint32, payload []byte) {
	var req desktopRequest
	result, err := any(nil), json.Unmarshal(payload, &req)
	if err == nil {
		result, err = b.handle(req)
	}
	reply := map[string]any{"result": result}
	if err != nil {
		reply = map[string]any{"error": err.Error()}
	}
	raw, _ := json.Marshal(reply)
	b.send(frameAnswer, id, raw)
}

func (b *desktopBridge) handle(req desktopRequest) (any, error) {
	switch req.Method {
	case "call":
		c, err := b.current()
		if err != nil {
			return nil, err
		}
		var params any
		if len(req.Params) > 0 && string(req.Params) != "null" {
			params = req.Params
		}
		var result json.RawMessage
		if err := c.Call(req.Call, params, &result); err != nil {
			return nil, err
		}
		if len(result) == 0 {
			result = json.RawMessage("null")
		}
		return result, nil
	case "ssh":
		return desktopSSHList()
	case "ssh-command":
		return desktopSSHCommand(req.ID)
	case "errors":
		return desktopErrors(req.Params)
	case "tickets":
		return desktopTickets(req.Params)
	case "worktree":
		return b.desktopWorktree(req.Params)
	case "git":
		return desktopGit(req.Params)
	case "ci":
		return desktopCI(req.Params)
	case "resume-command":
		return desktopResume(req.Params)
	case "install-command":
		return b.desktopInstall(req.ID)
	case "agents":
		return b.desktopAgents()
	case "agent-command":
		return b.desktopAgentCommand(req.ID)
	case "ssh-save":
		return desktopSSHSave(req.Params)
	case "ssh-edit":
		return desktopSSHEdit(req.Params)
	case "ssh-details":
		return desktopSSHDetails(req.ID)
	case "ssh-home":
		return desktopSSHHome(req.ID)
	case "ssh-list":
		return desktopSSHListDir(req.ID, req.Path)
	case "ssh-op":
		return desktopSSHOp(req)
	case "ssh-get":
		return b.sshTransfer(req, false)
	case "ssh-put":
		return b.sshTransfer(req, true)
	case "home":
		home, err := os.UserHomeDir()
		return map[string]any{"home": home, "os": "unix"}, err
	case "settings":
		// Read again each time: the language changed on tend's settings
		// screen reaches the window's own words too.
		cfg, _ := config.LoadLenient()
		return map[string]any{"language": cfg.Language()}, nil
	case "stat":
		info, err := os.Stat(req.Path)
		if err != nil {
			return nil, err
		}
		return fileInfo(info), nil
	case "read":
		info, err := os.Stat(req.Path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%s is a folder", req.Path)
		}
		if info.Size() > maxDesktopFile {
			return nil, fmt.Errorf("%s is %d MB, more than the %d MB a window opens", req.Path, info.Size()>>20, maxDesktopFile>>20)
		}
		data, err := os.ReadFile(req.Path)
		if err != nil {
			return nil, err
		}
		out := fileInfo(info)
		out["data"] = base64.StdEncoding.EncodeToString(data)
		return out, nil
	case "write":
		return writeDesktopFile(req)
	case "list":
		entries, err := os.ReadDir(req.Path)
		if err != nil {
			return nil, err
		}
		list := []map[string]any{}
		for _, e := range entries {
			item := map[string]any{"name": e.Name(), "dir": e.IsDir()}
			// The size and the time, for the transfer panel's columns: one
			// stat each, which ReadDir has mostly done already.
			if info, err := e.Info(); err == nil && !e.IsDir() {
				item["size"] = info.Size()
				item["mtime"] = info.ModTime().Unix()
			}
			list = append(list, item)
		}
		return list, nil
	case "mkdir":
		// Never over something there: Mkdir refuses a name taken.
		return nil, os.Mkdir(req.Path, 0o755)
	case "run":
		return nil, b.run(req)
	case "stop":
		b.stop(req.ID)
		return nil, nil
	}
	return nil, fmt.Errorf("unknown request %q", req.Method)
}

func mtime(info os.FileInfo) string { return strconv.FormatInt(info.ModTime().UnixNano(), 10) }

func fileInfo(info os.FileInfo) map[string]any {
	return map[string]any{"size": info.Size(), "mtime": mtime(info), "dir": info.IsDir()}
}

// writeDesktopFile saves what the window's editor holds. A file changed on
// disk since the editor read it — by an agent, most often — is not written
// over: the window is told, and the person chooses. It is written beside
// itself and renamed into place, so a save cut short never leaves half a
// file, and keeps its permissions.
func writeDesktopFile(req desktopRequest) (any, error) {
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		return nil, err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(req.Path); err == nil {
		if req.Since != "" && req.Since != "0" && mtime(info) != req.Since {
			return map[string]any{"conflict": true, "mtime": mtime(info)}, nil
		}
		mode = info.Mode().Perm()
	}
	// A link is written through, so it stays a link.
	target := req.Path
	if resolved, err := filepath.EvalSymlinks(req.Path); err == nil {
		target = resolved
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".tend-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	return fileInfo(info), nil
}

// run starts a command whose output the window's log shows line by line,
// in a process group of its own so that stopping it stops what it started.
func (b *desktopBridge) run(req desktopRequest) error {
	if req.ID == "" || strings.TrimSpace(req.Command) == "" {
		return errors.New("a command and an id are needed")
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell, "-lc", req.Command)
	cmd.Dir = req.Dir
	cmd.Env = append(os.Environ(), "FORCE_COLOR=0", "NO_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	b.procMu.Lock()
	if old := b.procs[req.ID]; old != nil && old.Process != nil {
		_ = syscall.Kill(-old.Process.Pid, syscall.SIGTERM)
	}
	b.procs[req.ID] = cmd
	b.procMu.Unlock()

	var wg sync.WaitGroup
	pump := func(r io.Reader, stream string) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			b.event(map[string]any{"type": "proc", "id": req.ID, "stream": stream, "line": sc.Text()})
		}
	}
	wg.Add(2)
	go pump(stdout, "stdout")
	go pump(stderr, "stderr")
	go func() {
		wg.Wait()
		err := cmd.Wait()
		code := 0
		if err != nil {
			code = -1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			}
		}
		b.procMu.Lock()
		if b.procs[req.ID] == cmd {
			delete(b.procs, req.ID)
		}
		b.procMu.Unlock()
		b.event(map[string]any{"type": "proc-exit", "id": req.ID, "code": code})
	}()
	return nil
}

func (b *desktopBridge) stop(id string) {
	b.procMu.Lock()
	cmd := b.procs[id]
	b.procMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

func (b *desktopBridge) stopAll() {
	b.procMu.Lock()
	ids := make([]string, 0, len(b.procs))
	for id := range b.procs {
		ids = append(ids, id)
	}
	b.procMu.Unlock()
	for _, id := range ids {
		b.stop(id)
	}
}
