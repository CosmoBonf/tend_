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

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/pty"
	"github.com/auth-com-br/tend/internal/transport"
)

// The desktop bridge is what tend desktop's window runs to show a session.
// It runs where tend runs — on this machine, or inside WSL for a window on
// Windows — and talks to the window over stdin and stdout, so that the same
// bridge serves every platform without the window needing a terminal of its
// own: on Windows there is none for a program in WSL.
//
// The window gets tend exactly as a terminal gets it: the bridge starts the
// ordinary client (`tend attach`) on a pty and carries its bytes, so every
// space, pane and scrollback the session has is there, and nothing of the
// client is written twice. Besides the terminal it reads and writes files for
// the window's editor, runs commands whose output the window's log shows,
// and listens on the desktop socket for files the panes want opened.
//
// A frame is a kind byte, a request id and a length, both big-endian uint32,
// then the payload:
//
//	window → bridge: 'i' input, 'r' resize ("cols rows"), 'q' request (JSON)
//	bridge → window: 'o' output, 'a' answer (JSON), 'e' event (JSON),
//	                 'x' the client ended (its exit code)
//
// The first frame is preceded by desktopMagic: on Windows the bridge is
// started through a login shell in WSL, and a profile that prints something
// must not be taken for a frame.
const desktopMagic = "\x00tend-desktop-1\n"

const (
	frameInput   = 'i'
	frameResize  = 'r'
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

type desktopBridge struct {
	mu  sync.Mutex // one frame at a time on stdout
	out io.Writer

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

func runDesktopBridge(args []string) error {
	fs := flag.NewFlagSet("desktop-bridge", flag.ExitOnError)
	name := fs.String("s", transport.DefaultSessionName, "session name")
	cols := fs.Int("cols", 120, "the window's width in cells")
	rows := fs.Int("rows", 40, "the window's height in cells")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(),
			"usage: tend desktop-bridge [-s session]\n\n"+
				"what tend desktop's window runs to show a session: the client on a\n"+
				"pty, carried over stdin and stdout with the window's files and logs.\n"+
				"not meant to be run by hand.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	b := &desktopBridge{out: os.Stdout, procs: map[string]*exec.Cmd{}}
	if _, err := os.Stdout.WriteString(desktopMagic); err != nil {
		return err
	}

	env := append(os.Environ(),
		"TERM=xterm-256color", "COLORTERM=truecolor",
		// The client is told it is drawn in the window, for what a terminal
		// does differently from it.
		"TEND_DESKTOP=1")
	client, err := pty.Start(self, []string{"attach", "-s", *name},
		pty.Options{Env: env, Size: pty.Size{Cols: uint16(*cols), Rows: uint16(*rows)}})
	if err != nil {
		return err
	}

	if path, err := transport.DesktopSocketPath(*name); err == nil {
		if ln, err := listenDesktop(path); err == nil {
			defer func() { ln.Close(); os.Remove(path) }()
			go b.serveDesktop(ln)
		}
	}

	go b.readWindow(os.Stdin, client)

	buf := make([]byte, 64<<10)
	for {
		n, err := client.Read(buf)
		if n > 0 {
			b.send(frameOutput, 0, buf[:n])
		}
		if err != nil {
			if errors.Is(err, pty.ErrPaused) {
				continue
			}
			break
		}
	}
	code := 0
	if err := client.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	b.stopAll()
	b.send(frameExit, 0, []byte(strconv.Itoa(code)))
	return nil
}

// readWindow takes the window's frames until it goes away, which ends the
// client as closing a terminal would: the session goes on in its server.
func (b *desktopBridge) readWindow(r io.Reader, client *pty.Pty) {
	in := bufio.NewReaderSize(r, 64<<10)
	var head [9]byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			break
		}
		id := binary.BigEndian.Uint32(head[1:5])
		size := binary.BigEndian.Uint32(head[5:9])
		if size > maxDesktopFile*2 {
			break
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(in, payload); err != nil {
			break
		}
		switch head[0] {
		case frameInput:
			_, _ = client.Write(payload)
		case frameResize:
			var c, r uint16
			if _, err := fmt.Sscanf(string(payload), "%d %d", &c, &r); err == nil {
				_ = client.Resize(pty.Size{Cols: c, Rows: r})
			}
		case frameRequest:
			go b.answer(id, payload)
		}
	}
	_ = client.Signal(syscall.SIGHUP)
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
			b.event(map[string]any{"type": "open", "path": req.Open, "line": req.Line, "edit": req.Edit, "changed": req.Changed})
			_, _ = conn.Write([]byte("{\"ok\":true}\n"))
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
			list = append(list, map[string]any{"name": e.Name(), "dir": e.IsDir()})
		}
		return list, nil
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
