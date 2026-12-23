package main

import (
	"context"
	"fmt"
	"os"
	"path"
	"sync/atomic"
	"time"

	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/sshconn"
)

// The window's ssh: the connections kept for tend's SSH list, and the other
// machine's files, read and copied the way tend's remote files panel does
// (explorer/remote_ssh.go) — through ssh itself, with the connection's own
// arguments and saved password, so what logs the pane in lets the window in.
// desktopSSH is a saved connection as the window lists it. The password is
// not in it: the page has no use for one — the pane's ssh asks tend for it
// (sshaskpass.go) — and what the page holds is one inspector away.
type desktopSSH struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group,omitempty"`
	Target   string `json:"target"`
	Password bool   `json:"password,omitempty"`
}

// desktopSSHList is the connections kept for tend's SSH list
// (cmd/tend/tui_ssh.go), read again each time: one added in the terminal
// is in the window's list the next time it looks.
func desktopSSHList() (any, error) {
	path, err := sshconn.Path()
	if err != nil {
		return nil, err
	}
	store, err := sshconn.Load(path)
	if err != nil {
		return nil, err
	}
	list := make([]desktopSSH, 0, len(store.Connections))
	for _, c := range store.Connections {
		list = append(list, desktopSSH{ID: c.ID, Name: c.Name, Group: c.Group, Target: c.Target(), Password: c.Password != ""})
	}
	groups := store.Groups()
	if groups == nil {
		groups = []string{}
	}
	return map[string]any{"connections": list, "groups": groups}, nil
}

// desktopSSHCommand is what a pane runs to be the connection, as tend's own
// connectSSH starts it: the window opens the space and the tab itself.
func desktopSSHCommand(id string) (any, error) {
	path, err := sshconn.Path()
	if err != nil {
		return nil, err
	}
	store, err := sshconn.Load(path)
	if err != nil {
		return nil, err
	}
	c, ok := store.Find(id)
	if !ok {
		return nil, fmt.Errorf("no saved connection %q", id)
	}
	return map[string]any{"name": c.Name, "command": c.PaneCommand()}, nil
}

// desktopSSHMachine is the other machine of a saved connection, as the
// remote files panel reads it (runRemoteFiles).
func desktopSSHMachine(id string) (*explorer.SSH, error) {
	path, err := sshconn.Path()
	if err != nil {
		return nil, err
	}
	store, err := sshconn.Load(path)
	if err != nil {
		return nil, err
	}
	c, ok := store.Find(id)
	if !ok {
		return nil, fmt.Errorf("no saved connection %q", id)
	}
	bin, err := os.Executable()
	if err != nil {
		bin = "tend"
	}
	m := &explorer.SSH{Args: c.Args(), AskpassEnv: sshconn.AskpassEnv, Bin: bin}
	if c.Password != "" {
		m.AskpassID = c.ID
	}
	return m, nil
}

// desktopSSHWait is how long a listing may take: the first one logs in.
const desktopSSHWait = 45 * time.Second

func desktopSSHHome(id string) (any, error) {
	m, err := desktopSSHMachine(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), desktopSSHWait)
	defer cancel()
	home, err := m.Home(ctx)
	return map[string]any{"home": home}, err
}

type desktopRemoteEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Link bool   `json:"link,omitempty"`
}

func desktopSSHListDir(id, dir string) (any, error) {
	m, err := desktopSSHMachine(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), desktopSSHWait)
	defer cancel()
	entries, err := m.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]desktopRemoteEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, desktopRemoteEntry{Name: e.Name, Dir: e.Dir, Link: e.Link})
	}
	return out, nil
}

var desktopTransfers atomic.Uint64

// sshTransfer starts a copy and answers at once with its number: a copy
// outlasts the window's wait for an answer. How it goes comes as events —
// "transfer" with the bytes done, then "transfer-end" with where each
// thing went, or what went wrong.
//
// up sends the local Paths into the remote folder Dest; down fetches the
// remote Paths[0] into the downloads folder, as the remote panel does.
func (b *desktopBridge) sshTransfer(req desktopRequest, up bool) (any, error) {
	m, err := desktopSSHMachine(req.ID)
	if err != nil {
		return nil, err
	}
	if len(req.Paths) == 0 {
		return nil, fmt.Errorf("nothing to copy")
	}
	tid := desktopTransfers.Add(1)
	go func() {
		var done []string
		var failed error
		for _, p := range req.Paths {
			name := path.Base(p)
			last := time.Time{}
			progress := func(n, total int64) {
				// A few a second: each is a frame and a redraw.
				if now := time.Now(); now.Sub(last) > 150*time.Millisecond {
					last = now
					b.event(map[string]any{"type": "transfer", "transfer": tid, "name": name, "done": n, "total": total, "up": up})
				}
			}
			var where string
			var err error
			if up {
				info, serr := os.Stat(p)
				if serr != nil {
					failed = serr
					break
				}
				where, err = m.Put(context.Background(), p, info.IsDir(), req.Dest, progress)
			} else {
				where, err = m.Fetch(context.Background(), p, req.IsDir, explorer.DownloadDir(), progress)
			}
			if err != nil {
				failed = fmt.Errorf("%s: %w", name, err)
				break
			}
			done = append(done, where)
		}
		end := map[string]any{"type": "transfer-end", "transfer": tid, "up": up, "done": done}
		if failed != nil {
			end["error"] = failed.Error()
		}
		b.event(end)
	}()
	return map[string]any{"transfer": tid}, nil
}
