//go:build unix

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/auth-com-br/tend/internal/api"
	"github.com/auth-com-br/tend/internal/explorer"
	sessionpkg "github.com/auth-com-br/tend/internal/session"
	"github.com/auth-com-br/tend/internal/worktree"
)

// The window's Git and CI views, asked of the files panel's own code
// (explorer/desktopapi.go) on the machine the projects are on: what the
// window shows is what the panel would.

type desktopGitAsk struct {
	Op      string `json:"op"`
	Dir     string `json:"dir"`
	Path    string `json:"path"`
	Staged  bool   `json:"staged"`
	Message string `json:"message"`
	Branch  string `json:"branch"`
	Remote  bool   `json:"remote"`
	New     bool   `json:"new"`
	Ref     string `json:"ref"`
	Slug    string `json:"slug"`
	Run     int64  `json:"run"`
	Job     int64  `json:"job"`
	Failed  bool   `json:"failed"`
}

func desktopGit(raw json.RawMessage) (any, error) {
	var a desktopGitAsk
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	switch a.Op {
	case "status":
		return explorer.GitViewOf(a.Dir)
	case "repos":
		root, repos := explorer.GitReposOf(a.Dir)
		return map[string]any{"root": root, "repos": repos}, nil
	case "account":
		return explorer.GitAccountOf(a.Dir), nil
	}
	g, st, err := explorer.DesktopGit(a.Dir)
	if err != nil {
		return nil, err
	}
	switch a.Op {
	case "diff":
		c, err := explorer.GitChange(st, a.Path)
		if err != nil {
			return nil, err
		}
		text, err := g.Diff(c, a.Staged)
		return map[string]any{"diff": text}, err
	case "stage":
		return nil, g.Stage(a.Path)
	case "stage-all":
		return nil, g.StageAll()
	case "unstage":
		return nil, g.Unstage(a.Path)
	case "discard":
		c, err := explorer.GitChange(st, a.Path)
		if err != nil {
			return nil, err
		}
		return nil, g.Discard(c)
	case "commit":
		if a.Message == "" {
			return nil, fmt.Errorf("a commit needs a message")
		}
		return nil, g.Commit(a.Message)
	case "branches":
		list, err := g.Branches()
		out := []map[string]any{}
		for _, b := range list {
			out = append(out, map[string]any{"name": b.Name, "remote": b.Remote, "current": b.Current})
		}
		return out, err
	case "switch":
		return nil, g.Switch(explorer.Branch{Name: a.Branch, Remote: a.Remote, New: a.New})
	case "sync":
		said, err := g.Sync(st)
		return map[string]any{"said": said}, err
	case "log":
		return explorer.GitHistory(g, a.Path)
	case "show":
		text, err := explorer.GitShowCommit(g, a.Ref)
		return map[string]any{"text": text}, err
	}
	return nil, fmt.Errorf("no git %q", a.Op)
}

func desktopCI(raw json.RawMessage) (any, error) {
	var a desktopGitAsk
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	switch a.Op {
	case "runs":
		return explorer.CIOf(a.Dir)
	case "jobs":
		return explorer.CIJobsOf(a.Slug, a.Run)
	case "rerun":
		return nil, explorer.CIRerun(a.Slug, a.Run, a.Failed)
	case "log":
		text, line, err := explorer.CILog(a.Slug, a.Job)
		return map[string]any{"text": text, "line": line}, err
	}
	return nil, fmt.Errorf("no ci %q", a.Op)
}

// desktopWorktree makes or removes the worktree a space is, through the
// automation socket as tend's terminal does (settingsui.go createWorktree,
// removeWorktree): one implementation of worktrees, the server's.
func (b *desktopBridge) desktopWorktree(raw json.RawMessage) (any, error) {
	var a struct {
		Op        string `json:"op"`
		Workspace uint64 `json:"workspace"`
		Branch    string `json:"branch"`
		Path      string `json:"path"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	id := api.WorkspaceID(sessionpkg.WorkspaceID(a.Workspace))
	switch a.Op {
	case "name":
		return map[string]string{"branch": worktree.GeneratedBranch(uint64(time.Now().UnixNano()))}, nil
	case "create":
		r, err := apiCall(b.name, api.MethodWorktreeCreate, map[string]any{"workspace_id": id, "branch": a.Branch}, true)
		return r, err
	case "list":
		r, err := apiCall(b.name, api.MethodWorktreeList, map[string]any{"workspace_id": id}, false)
		if err != nil {
			return nil, err
		}
		// What the terminal's list leaves out it leaves out here too: a
		// bare repository and a worktree whose folder is gone.
		out := []map[string]any{}
		list, _ := r["worktrees"].([]any)
		for _, raw := range list {
			wt, _ := raw.(map[string]any)
			if wt["is_bare"] == true || wt["is_prunable"] == true {
				continue
			}
			out = append(out, map[string]any{"branch": wt["branch"], "path": wt["path"], "open": text(wt["open_workspace_id"]) != ""})
		}
		return out, nil
	case "open":
		return apiCall(b.name, api.MethodWorktreeOpen, map[string]any{"workspace_id": id, "path": a.Path}, false)
	case "remove":
		_, err := apiCall(b.name, api.MethodWorktreeRemove, map[string]any{"workspace_id": id}, true)
		if err != nil && strings.Contains(err.Error(), "worktree_dirty") {
			return nil, fmt.Errorf("it has changes that would be lost; tend worktree remove -force %s", id)
		}
		return nil, err
	}
	return nil, fmt.Errorf("no worktree %q", a.Op)
}
