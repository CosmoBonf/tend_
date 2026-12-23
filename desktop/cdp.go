package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The inspector speaks the Chrome DevTools Protocol, which is what a
// browser's own "Inspect" speaks: Chrome, Edge, Brave and Chromium serve it
// when started with --remote-debugging-port, and so does an app built on
// them — Electron, a WebView2 window on Windows, a Tauri app there.
//
// It is spoken from here rather than from the page: Chrome refuses a
// WebSocket from a page whose origin it was not told to allow, and the
// window's page has an origin no debugging port would be told of.

type cdpTarget struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
	WS    string `json:"webSocketDebuggerUrl"`
}

type cdpConn struct {
	ws      *websocket.Conn
	wmu     sync.Mutex
	seq     atomic.Int64
	pmu     sync.Mutex
	pending map[int64]chan cdpReply
	closed  chan struct{}
	once    sync.Once
}

type cdpReply struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// CdpTargets lists what can be inspected at a debugging port: pages, and
// the windows of an app.
func (a *App) CdpTargets(port int) ([]cdpTarget, error) {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/json/list")
	if err != nil {
		return nil, fmt.Errorf(a.say("nothing answers at port %d", "nada responde na porta %d"), port)
	}
	defer resp.Body.Close()
	var list []cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	out := list[:0]
	for _, t := range list {
		if t.WS != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// CdpAttach inspects one target; what it reports arrives as "cdp" events.
func (a *App) CdpAttach(ws string) error {
	a.CdpDetach()
	conn, _, err := websocket.DefaultDialer.Dial(ws, nil)
	if err != nil {
		return err
	}
	conn.SetReadLimit(256 << 20)
	c := &cdpConn{ws: conn, pending: map[int64]chan cdpReply{}, closed: make(chan struct{})}
	a.mu.Lock()
	a.cdp = c
	a.mu.Unlock()
	go func() {
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var r cdpReply
			if json.Unmarshal(raw, &r) != nil {
				continue
			}
			if r.Method != "" {
				wruntime.EventsEmit(a.ctx, "cdp", string(raw))
				continue
			}
			c.pmu.Lock()
			ch := c.pending[r.ID]
			delete(c.pending, r.ID)
			c.pmu.Unlock()
			if ch != nil {
				ch <- r
			}
		}
		c.close()
		wruntime.EventsEmit(a.ctx, "cdp-closed", nil)
	}()
	return nil
}

// CdpSend sends one command to the target inspected and returns its result.
func (a *App) CdpSend(method string, params json.RawMessage) (json.RawMessage, error) {
	a.mu.Lock()
	c := a.cdp
	a.mu.Unlock()
	if c == nil {
		return nil, errors.New(a.say("nothing is being inspected", "nada está sendo inspecionado"))
	}
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	id := c.seq.Add(1)
	ch := make(chan cdpReply, 1)
	c.pmu.Lock()
	c.pending[id] = ch
	c.pmu.Unlock()
	msg, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	c.wmu.Lock()
	err := c.ws.WriteMessage(websocket.TextMessage, msg)
	c.wmu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return nil, errors.New(r.Error.Message)
		}
		return r.Result, nil
	case <-c.closed:
		return nil, errors.New(a.say("the inspected page went away", "a página inspecionada fechou"))
	case <-time.After(30 * time.Second):
		return nil, errors.New(a.say("no answer", "sem resposta"))
	}
}

// CdpDetach stops inspecting.
func (a *App) CdpDetach() {
	a.mu.Lock()
	c := a.cdp
	a.cdp = nil
	a.mu.Unlock()
	if c != nil {
		c.close()
	}
}

func (c *cdpConn) close() {
	c.once.Do(func() {
		close(c.closed)
		_ = c.ws.Close()
	})
}

// LaunchBrowser opens a Chromium-family browser ready to be inspected, in a
// profile of its own: Chrome no longer serves a debugging port for the
// profile a person browses with, so that a page cannot be read through it.
func (a *App) LaunchBrowser(port int, url string) error {
	path := findBrowser()
	if path == "" {
		return errors.New(a.say("no Chrome, Edge, Brave or Chromium found", "nenhum Chrome, Edge, Brave ou Chromium encontrado"))
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	profile := filepath.Join(dir, "tend-desktop", "inspect-profile")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return err
	}
	args := []string{
		"--remote-debugging-port=" + strconv.Itoa(port),
		"--user-data-dir=" + profile,
		"--no-first-run", "--no-default-browser-check",
	}
	if url != "" {
		args = append(args, url)
	}
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func findBrowser() string {
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser", "Vivaldi"} {
			candidates = append(candidates, "/Applications/"+app+".app/Contents/MacOS/"+app)
			if home, err := os.UserHomeDir(); err == nil {
				candidates = append(candidates, filepath.Join(home, "Applications", app+".app", "Contents", "MacOS", app))
			}
		}
	case "windows":
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
			if base == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"))
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

// OpenFileDialog asks for a file to open, as the path the bridge reads it
// by: on Windows the files are inside WSL, and one picked on a Windows drive
// is reached there through /mnt.
func (a *App) OpenFileDialog() (string, error) {
	path, err := wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{Title: a.say("Open file", "Abrir arquivo")})
	if err != nil || path == "" {
		return "", err
	}
	return toBridgePath(path), nil
}

// ChooseFolder asks for the folder a new space works in, as the bridge
// reads it.
// ChooseFiles asks for files to send to another machine.
func (a *App) ChooseFiles() ([]string, error) {
	paths, err := wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{Title: a.say("Files to send", "Arquivos para enviar")})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, toBridgePath(p))
	}
	return out, nil
}

func (a *App) ChooseFolder() (string, error) {
	path, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: a.say("Folder of the new space", "Pasta do novo espaço"), CanCreateDirectories: true})
	if err != nil || path == "" {
		return "", err
	}
	return toBridgePath(path), nil
}
