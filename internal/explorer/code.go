package explorer

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/auth-com-br/tend/internal/i18n"
)

// The code pane: in the "ide" layout ([ui] layout) a file is shown between
// the files and the agent, in the same tab, where an editor has its text,
// rather than in a tab of its own. It is `tend view -code`, the preview in a
// pane the panel points at one file after another; o or its button edits in
// it. Besides what is chosen in the panel, it shows what the agent beside
// it has just changed, at the change, so its work is read as it is done.
//
// herdr has none of this; it is tend's own, at the owner's request.

// CodeTitle starts the name of the code pane, and CodeEditing that name
// while the editor is open in it: the panel, which must not type a
// retarget into an editor, and the client, which puts the terminal under
// the code, both know the pane by it.
const (
	CodeTitle   = "code"
	CodeEditing = "code ✎"
)

// IsCodeTitle is whether a pane so named is the code pane.
func IsCodeTitle(title string) bool {
	return title == CodeTitle || strings.HasPrefix(title, CodeTitle+" · ") || strings.HasPrefix(title, CodeEditing)
}

// CodeName is what the code pane is called while it shows a file.
func CodeName(path string, editing bool) string {
	if path == "" {
		return CodeTitle // every tab closed
	}
	if editing {
		return CodeEditing + " · " + filepath.Base(path)
	}
	return CodeTitle + " · " + filepath.Base(path)
}

// The bottom pane's two faces, which the client opens (cmd/tend's
// tui_bottom.go). They are the tab's furniture, as the code pane is: none
// is the work the panel follows or the agent it sits beside.
const (
	TerminalTitle = "terminal"
	LogTitle      = "log"
)

// IsLogTitle is whether a pane is a log pane by its title: the button's, or
// one opened by hand before the button, which the owner's tab had as
// "claude · log" — not seeing it, the button offered to open a second.
func IsLogTitle(title string) bool {
	return title == LogTitle || strings.HasSuffix(title, "· "+LogTitle)
}

// ErrEditing is why the code pane shows no other file: there is one open
// in the editor there, and text not saved is not ours to close.
var ErrEditing = errors.New("a file is open in the editor: save and leave it first")

// Coder is an opener with a code pane to show the agent's changes in.
type Coder interface {
	// CodeOn is whether files go to the code pane now.
	CodeOn() bool
	// ShowChanged shows a file an agent changed, if one beside the panel is
	// at work, and says whether it did.
	ShowChanged(path string, line int, dir string) (bool, error)
}

// agentLinger is how long after an agent was last seen working a changed
// file is still taken for its work: a quick edit is over, and the agent
// idle, by the time the panel looks.
const agentLinger = 10 * time.Second

// tabPane is a pane of the panel's tab, as pane.list tells of it.
type tabPane struct {
	id, title, agent, state, cwd string
	focused                      bool
}

// tabPanes lists the other panes of the panel's tab.
func (o *SessionOpener) tabPanes() ([]tabPane, error) {
	if o.Socket == "" || o.Pane == "" {
		return nil, errors.New(i18n.T("not running in a tend pane"))
	}
	res, err := o.call("pane.list", map[string]any{})
	if err != nil {
		return nil, err
	}
	panes, _ := res["panes"].([]any)
	tab := ""
	for _, raw := range panes {
		if p, _ := raw.(map[string]any); p["pane_id"] == o.Pane {
			tab, _ = p["tab_id"].(string)
		}
	}
	if tab == "" {
		return nil, errors.New(i18n.T("this pane is in no tab the session lists"))
	}
	var out []tabPane
	for _, raw := range panes {
		p, _ := raw.(map[string]any)
		if p["tab_id"] != tab || p["pane_id"] == o.Pane {
			continue
		}
		var t tabPane
		t.id, _ = p["pane_id"].(string)
		t.title, _ = p["title"].(string)
		t.agent, _ = p["agent"].(string)
		t.state, _ = p["agent_state"].(string)
		t.cwd, _ = p["foreground_cwd"].(string)
		t.focused, _ = p["focused"].(bool)
		if t.agent != "" && t.state == "working" {
			o.agentAt = time.Now()
		}
		out = append(out, t)
	}
	return out, nil
}

// furniture is whether a pane is part of the layout rather than the work.
func (p tabPane) furniture() bool {
	return IsCodeTitle(p.title) || p.title == TerminalTitle || IsLogTitle(p.title)
}

// mainPane is the pane the code goes beside: the agent's, the one in focus
// of several, or with no agent the pane being worked in.
func mainPane(panes []tabPane) string {
	best, score := "", -1
	for _, p := range panes {
		if p.furniture() {
			continue
		}
		s := 0
		if p.agent != "" {
			s += 2
		}
		if p.focused {
			s++
		}
		if s > score {
			best, score = p.id, s
		}
	}
	return best
}

// CodeOn is whether files go to the code pane now.
func (o *SessionOpener) CodeOn() bool { return o.Code != nil && o.Code() }

// ShowChanged shows what an agent changed, leaving the focus where it is.
// Not in a tab whose agent is not at work: another tab's agent in the same
// project has a panel of its own to show it. Nor once the code pane was
// closed, until a file is chosen in the panel again.
func (o *SessionOpener) ShowChanged(path string, line int, dir string) (bool, error) {
	if !o.CodeOn() {
		return false, nil
	}
	panes, err := o.tabPanes()
	if err != nil {
		return false, err
	}
	if o.agentAt.IsZero() || time.Since(o.agentAt) > agentLinger {
		return false, nil
	}
	// tend desktop's window shows what the agent changed in a tab of its
	// editor, behind the one being read — in the middle of the tab, so the
	// code pane is made its place if there is none. Without it the editor
	// went to a column of its own on the right, where the agent belongs:
	// the owner found the places swapped whenever an agent changed a file
	// with no file chosen before, or after the editor had been closed.
	if o.toDesktop(path, line, false, true) {
		o.codeUnderDesktop(path, line, dir, false)
		return true, nil
	}
	code := codePaneOf(panes)
	if code.id == "" && o.codeShown {
		return false, nil
	}
	switch {
	case strings.HasPrefix(code.title, CodeEditing):
		return false, ErrEditing
	case code.id != "":
		// A page being read, the pane's focus says, is not taken from under
		// the reader: the file gets a tab behind it.
		back := code.focused && code.title != CodeTitle
		_, err := o.call("pane.send_text", map[string]any{"pane_id": code.id, "text": showSequence(path, line, back)})
		return true, err
	}
	return true, o.showCode(panes, path, line, dir, false)
}

func codePaneOf(panes []tabPane) tabPane {
	for _, p := range panes {
		if IsCodeTitle(p.title) {
			return p
		}
	}
	return tabPane{}
}

// chooseCode shows a file the user chose. edit opens it in the editor and
// goes there; otherwise the focus stays in the panel, so the next file is a
// key away.
func (o *SessionOpener) chooseCode(path string, line int, dir string, edit bool) error {
	panes, err := o.tabPanes()
	if err != nil {
		return err
	}
	code := codePaneOf(panes)
	if strings.HasPrefix(code.title, CodeEditing) {
		if edit {
			_, _ = o.call("pane.focus", map[string]any{"pane_id": code.id})
		}
		return ErrEditing
	}
	return o.showCode(panes, path, line, dir, edit)
}

// showCode points the code pane at a file, opening it when there is none.
func (o *SessionOpener) showCode(panes []tabPane, path string, line int, dir string, edit bool) error {
	pane := codePaneOf(panes).id
	if pane != "" {
		text := RetargetSequence(path, line)
		if edit {
			text = editSequence(path, line)
		}
		if _, err := o.call("pane.send_text", map[string]any{"pane_id": pane, "text": text}); err != nil {
			return err
		}
	} else {
		var err error
		if pane, err = o.openCode(panes, path, line, dir, edit); err != nil {
			return err
		}
	}
	o.codeShown = true
	if edit {
		_, err := o.call("pane.focus", map[string]any{"pane_id": pane})
		return err
	}
	return nil
}

// FurnitureShare is how much of the middle column the terminal and the log
// take under the code: about the twelve rows a bottom opened on its own has
// in a tab of forty. Half, which a move gives, made the middle of the tab
// half a terminal, and the code it is for half as tall.
const FurnitureShare = 0.3

// openCode makes the code pane: on the left of the agent's, with the
// terminal and the log, if they were open under the agent, moved under it.
func (o *SessionOpener) openCode(panes []tabPane, path string, line int, dir string, edit bool) (string, error) {
	return o.openCodeAs(panes, path, line, dir, edit, false)
}

// openCodeAs is openCode, the pane made a place for tend desktop's editor
// when place is set (Preview.AsPlace).
func (o *SessionOpener) openCodeAs(panes []tabPane, path string, line int, dir string, edit, place bool) (string, error) {
	view := `exec "${TEND_BIN_PATH:-tend}" view -code -edit="$3" -line "$2" "$1"`
	if place {
		view = `exec "${TEND_BIN_PATH:-tend}" view -code -place -line "$2" "$1"`
	}
	main := mainPane(panes)
	beside := main
	if main == "" {
		// Every other pane was closed: the code goes beside the files.
		beside = o.Pane
	}
	created, err := o.call("pane.split", map[string]any{
		"pane_id": beside, "direction": "right", "dir": dir, "close_on_exit": true,
		"command": []string{"/bin/sh", "-c", view,
			"tend-view", path, strconv.Itoa(line), strconv.FormatBool(edit)},
	})
	if err != nil {
		return "", err
	}
	made, _ := created["pane"].(map[string]any)
	code, _ := made["pane_id"].(string)
	if code == "" {
		return "", errors.New(i18n.T("the session did not say which pane it opened"))
	}
	// Named at once rather than when the program in it first does, so a
	// second file chosen meanwhile finds it.
	if _, err := o.call("pane.rename", map[string]any{"pane_id": code, "label": CodeName(path, edit)}); err != nil {
		return "", err
	}
	// A split puts the new pane on the right; the agent goes there.
	if main != "" {
		if _, err := o.call("pane.swap", map[string]any{"pane_id": code, "target_pane_id": main}); err != nil {
			return "", err
		}
	}
	under, direction, share := code, "down", FurnitureShare
	for _, p := range panes {
		if p.furniture() && !IsCodeTitle(p.title) {
			if _, err := o.call("pane.move", map[string]any{
				"pane_id": p.id, "target_pane_id": under, "direction": direction, "share": share,
			}); err != nil {
				return "", err
			}
			// The next goes beside this one, halving its width.
			under, direction, share = p.id, "right", 0
		}
	}
	return code, nil
}

// NameCode says, in the code pane's name, what file it shows and whether it
// is being edited. The program in the pane calls it.
func (o *SessionOpener) NameCode(path string, editing bool) {
	if o.Socket != "" && o.Pane != "" {
		_, _ = o.call("pane.rename", map[string]any{"pane_id": o.Pane, "label": CodeName(path, editing)})
	}
}

// FocusWork gives the keyboard to the agent beside the code pane, which
// has no more file to read. The program in the pane calls it.
func (o *SessionOpener) FocusWork() {
	panes, err := o.tabPanes()
	if err != nil {
		return
	}
	for i := range panes {
		if panes[i].title == "files" { // the panel that opened it, its filesTitle
			panes = append(panes[:i:i], panes[i+1:]...)
			break
		}
	}
	if main := mainPane(panes); main != "" {
		_, _ = o.call("pane.focus", map[string]any{"pane_id": main})
	}
}

// --- what changed -----------------------------------------------------------

// hunk is one change in a file: the first line it has there now, how many,
// and its text, which tells a new change from one seen before.
type hunk struct {
	line, count int
	text        string
}

// parseHunks reads `git diff -U0` into each file's hunks.
func parseHunks(diff string) map[string][]hunk {
	out := map[string][]hunk{}
	file, header := "", true
	for _, ln := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(ln, "diff --git "):
			file, header = "", true
		case header && strings.HasPrefix(ln, "+++ "):
			// git ends a name that has a space in it with a tab.
			file = strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(ln, "+++ "), "\t"), "b/")
		case strings.HasPrefix(ln, "@@ "):
			header = false
			fields := strings.Fields(ln)
			if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
				continue
			}
			at, n, counted := strings.Cut(fields[2][1:], ",")
			h := hunk{count: 1}
			h.line, _ = strconv.Atoi(at)
			if counted {
				h.count, _ = strconv.Atoi(n)
			}
			out[file] = append(out[file], h)
		case ln == "":
			// After the last line's newline. Kept, it made the last hunk of
			// a file another one once a hunk came after it.
		case !header && len(out[file]) > 0:
			last := &out[file][len(out[file])-1]
			last.text += ln + "\n"
		}
	}
	return out
}

// hunks is what differs from the last commit, in the paths given or in all.
func (g Git) hunks(paths ...string) map[string][]hunk {
	args := []string{"-c", "core.quotepath=off", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-U0", "HEAD", "--"}
	out, err := g.run(append(args, paths...)...)
	if err != nil {
		return nil // before the first commit there is no HEAD to differ from
	}
	return parseHunks(string(out))
}

// changeWatch is what the panel saw of the changed files last time.
type changeWatch struct {
	top   string
	at    time.Time
	times map[string]time.Time
	hunks map[string][]hunk
}

// maxWatched bounds how many changed files are looked at each time: past
// it, something was generated or unpacked, which nobody is reading.
const maxWatched = 2000

// watchChanges shows the file changed last since the panel last looked, if
// an agent beside it is at work. It runs on the refresh timer.
func (m *Model) watchChanges() {
	coder, ok := m.opener.(Coder)
	if !ok || !coder.CodeOn() {
		m.watched = nil
		return
	}
	if m.watched == nil {
		m.watched = map[string]*changeWatch{}
	}
	var newest time.Time
	var git Git
	var rel string
	for _, r := range m.repos {
		if r.status == nil || len(r.status.Changes) > maxWatched {
			continue
		}
		w, known := m.watched[r.git.Top]
		if !known {
			w = &changeWatch{top: r.git.Top, hunks: r.git.hunks()}
			m.watched[r.git.Top] = w
		}
		times := make(map[string]time.Time, len(r.status.Changes))
		for _, c := range r.status.Changes {
			if isDeleted(c) {
				continue
			}
			info, err := os.Stat(filepath.Join(r.git.Top, filepath.FromSlash(c.Path)))
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			at := info.ModTime()
			times[c.Path] = at
			if !known {
				continue
			}
			// A file new to the list counts only when it was written just
			// now: one unstaged, or no longer ignored, changed long ago.
			before, seen := w.times[c.Path]
			if seen && at.Equal(before) || !seen && at.Before(w.at.Add(-time.Second)) {
				continue
			}
			if at.After(newest) {
				newest, git, rel = at, r.git, c.Path
			}
		}
		w.times, w.at = times, time.Now()
	}
	if rel == "" {
		return
	}
	w := m.watched[git.Top]
	now := git.hunks(rel)[rel]
	line := newHunk(w.hunks[rel], now)
	if w.hunks == nil {
		w.hunks = map[string][]hunk{}
	}
	w.hunks[rel] = now
	path := filepath.Join(git.Top, filepath.FromSlash(rel))
	shown, err := coder.ShowChanged(path, line, m.tree.Root)
	switch {
	case shown && err == nil:
		m.say(i18n.T("changed: ")+rel, false)
	case errors.Is(err, ErrEditing):
		// Said and not shown: what is on screen is the user's.
		m.say(i18n.T("changed, not opened: ")+rel, false)
	case err != nil:
		m.fail(err)
	}
}

// newHunk is the line of the first change that was not there before, or of
// the first there is, or zero in a file git has nothing to compare with.
func newHunk(before, now []hunk) int {
	old := map[string]bool{}
	for _, h := range before {
		old[h.text] = true
	}
	for _, h := range now {
		if !old[h.text] {
			return max(h.line, 1)
		}
	}
	if len(now) > 0 {
		return max(now[0].line, 1)
	}
	return 0
}

// changedLines is which lines of a file differ from the last commit, for
// the code pane's margin; a removal marks the line it was after.
func changedLines(path string) map[int]bool {
	g := FindRepo(filepath.Dir(path))
	if g.Top == "" {
		return nil
	}
	lines := map[int]bool{}
	for _, hs := range g.hunks(path) {
		for _, h := range hs {
			for i := range max(h.count, 1) {
				lines[max(h.line, 1)+i] = true
			}
		}
	}
	return lines
}
