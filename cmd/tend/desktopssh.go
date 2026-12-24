//go:build unix

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"slices"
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
				// Into the folder the transfer panel shows, or the
				// downloads folder, as the remote panel saves.
				dest := req.Dest
				if dest == "" {
					dest = explorer.DownloadDir()
				}
				where, err = m.Fetch(context.Background(), p, isDir(req, p), dest, progress)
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

// desktopSSHForm is a connection as the window's form sends it. The
// password is write-only: the page never has the saved one, so an empty
// password keeps what is saved (KeepFrom, for a copy, the one it copies),
// and Clear takes it away.
type desktopSSHForm struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	KeepFrom string `json:"keep_from"`
	Clear    bool   `json:"clear"`
}

// desktopSSHUpdate reads the connections, changes them and writes them
// back, as tend's SSH list does with each change (tui_ssh.go).
func desktopSSHUpdate(change func(*sshconn.Store) (any, error)) (any, error) {
	path, err := sshconn.Path()
	if err != nil {
		return nil, err
	}
	store, err := sshconn.Load(path)
	if err != nil {
		return nil, err
	}
	out, err := change(&store)
	if err != nil {
		return nil, err
	}
	if err := sshconn.Save(path, store); err != nil {
		return nil, err
	}
	return out, nil
}

func desktopSSHSave(raw json.RawMessage) (any, error) {
	var f desktopSSHForm
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	port, err := sshconn.ParsePort(f.Port)
	if err != nil {
		return nil, err
	}
	return desktopSSHUpdate(func(s *sshconn.Store) (any, error) {
		c := sshconn.Connection{ID: f.ID, Name: f.Name, Group: f.Group, Host: f.Host, Port: port, User: f.User, Password: f.Password}
		keep := f.KeepFrom
		if keep == "" {
			keep = f.ID
		}
		if old, ok := s.Find(keep); ok && c.Password == "" && !f.Clear {
			c.Password = old.Password
		}
		c, err := sshconn.Normalize(c)
		if err != nil {
			return nil, err
		}
		if c.Group != "" && !slices.Contains(s.Groups(), c.Group) {
			_ = s.AddGroup(c.Group)
		}
		c = s.Put(c)
		return map[string]any{"id": c.ID}, nil
	})
}

// desktopSSHEdit is the list's other changes: delete a connection, move it
// to a group, and make, rename or delete a group.
func desktopSSHEdit(raw json.RawMessage) (any, error) {
	var e struct {
		Op    string `json:"op"`
		ID    string `json:"id"`
		Group string `json:"group"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	return desktopSSHUpdate(func(s *sshconn.Store) (any, error) {
		switch e.Op {
		case "delete":
			s.Remove(e.ID)
		case "move":
			c, ok := s.Find(e.ID)
			if !ok {
				return nil, fmt.Errorf("no saved connection %q", e.ID)
			}
			if e.Group != "" && !slices.Contains(s.Groups(), e.Group) {
				if err := s.AddGroup(e.Group); err != nil {
					return nil, err
				}
			}
			c.Group = e.Group
			s.Put(c)
		case "group-add":
			return nil, s.AddGroup(e.Name)
		case "group-rename":
			return nil, s.RenameGroup(e.Group, e.Name)
		case "group-delete":
			s.RemoveGroup(e.Group)
		default:
			return nil, fmt.Errorf("no change %q", e.Op)
		}
		return nil, nil
	})
}

// desktopSSHDetails is a connection as the edit form shows it: all but the
// password, which is only said to be there.
func desktopSSHDetails(id string) (any, error) {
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
	port := ""
	if c.Port != 0 {
		port = fmt.Sprint(c.Port)
	}
	return map[string]any{"id": c.ID, "name": c.Name, "group": c.Group, "host": c.Host, "port": port, "user": c.User, "password": c.Password != "", "command": c.Command()}, nil
}

// isDir is whether a fetched path is a folder: Dirs names them, one per
// path, and IsDir says it for a single one.
func isDir(req desktopRequest, p string) bool {
	if req.Dirs != nil {
		return slices.Contains(req.Dirs, p)
	}
	return req.IsDir
}

// desktopSSHOp changes the other machine's files as the remote panel's menu
// does (explorer/remote_ops.go): a new folder or file, a rename, a delete.
func desktopSSHOp(req desktopRequest) (any, error) {
	m, err := desktopSSHMachine(req.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), desktopSSHWait)
	defer cancel()
	switch req.Command {
	case "mkdir":
		return nil, m.Create(ctx, req.Path, true)
	case "mkfile":
		return nil, m.Create(ctx, req.Path, false)
	case "rename":
		return nil, m.Move(ctx, req.Path, req.Dest)
	case "delete":
		return nil, m.Remove(ctx, req.Path)
	}
	return nil, fmt.Errorf("no change %q", req.Command)
}
