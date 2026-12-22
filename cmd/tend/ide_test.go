//go:build unix

package main

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/pty"
	"github.com/auth-com-br/tend/internal/transport"
	"github.com/auth-com-br/tend/internal/vt"
)

// ideSession starts a client in the ide layout.
func ideSession(t *testing.T, extra string) *attached {
	t.Helper()
	t.Setenv("PATH", filepath.Dir(buildBinary(t))+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := filepath.Join(t.TempDir(), "config.toml")
	text := "[ui]\nlayout = \"ide\"\n" + extra + "\n[files]\nauto_open = false\n"
	if err := os.WriteFile(cfg, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	withConfig(t, cfg)
	return startSession(t, 120, 40)
}

const idePanel = "files │ search │ changes"

// panelAside is whether the files are at the top of the left column with
// the spaces under them.
func panelAside(s string) bool {
	files, spaces := -1, -1
	for i, line := range strings.Split(s, "\n") {
		if at := strings.Index(line, idePanel); files < 0 && at >= 0 && at < 12 {
			files = i
		}
		if strings.HasPrefix(line, " spaces") {
			spaces = i
		}
	}
	return files >= 0 && spaces > files && !strings.Contains(s, "\n agents")
}

// TestTheIDELayoutHasTheFilesOverTheSpaces: the panel is drawn at the top of
// the sidebar with the spaces under it, the shell has all the room beside
// them, and the panel answers the mouse where it is drawn. If it regresses,
// the files are back beside the panes or the clicks land where they were.
func TestTheIDELayoutHasTheFilesOverTheSpaces(t *testing.T) {
	project := gitProject(t)
	a := ideSession(t, "")
	a.waitForScreen(t, "a pane and one list", func(s string) bool {
		return strings.Contains(s, "┌") && strings.Contains(s, " spaces") && !strings.Contains(s, "\n agents")
	})
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project",
		func(s string) bool { return strings.Contains(s, "│in-project") })
	a.send(t, "\x02f")
	a.waitForScreen(t, "the files over the spaces", func(s string) bool {
		return panelAside(s) && strings.Contains(s, "▸ src")
	})

	// The shell's border starts beside the sidebar and reaches the far edge.
	// The sidebar is the files' 32 columns here.
	top := []rune(a.lines()[1])
	if len(top) < 120 || top[32] != '┌' || top[119] != '┐' {
		t.Errorf("the shell should fill the room beside the sidebar:\n%s", a.text())
	}

	// The client draws the panel a moment before the session tells it that
	// the panel takes the mouse, and a click in between selects text
	// instead. Nobody is that quick; under load this test was, once.
	for range 5 {
		row := a.lineContaining(t, "▸ src")
		a.clickAt(t, columnOfString(a.lines()[row-1], "▸ src")+2, row)
		for range 20 {
			if strings.Contains(a.text(), "changed.go") {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if strings.Contains(a.text(), "changed.go") {
			break
		}
	}
	a.waitForScreen(t, "src opened by a click", func(s string) bool { return strings.Contains(s, "changed.go") })

	// The sidebar hidden takes the files with it, and prefix+f brings both
	// back rather than docking a second panel.
	a.send(t, "\x02a")
	a.waitForScreen(t, "both hidden", func(s string) bool {
		return !strings.Contains(s, " spaces") && !strings.Contains(s, idePanel)
	})
	a.send(t, "\x02f")
	a.waitForScreen(t, "both back", panelAside)
	if n := strings.Count(a.text(), idePanel); n != 1 {
		t.Errorf("%d files panels, want one:\n%s", n, a.text())
	}
}

// TestDraggingTheLineUnderTheFilesResizesThem: the line between the files
// and the spaces is the panel's bottom edge, so moving it moves both. If it
// regresses, the panel covers the spaces or leaves a gap.
func TestDraggingTheLineUnderTheFilesResizesThem(t *testing.T) {
	a := ideSession(t, "")
	a.waitForScreen(t, "a pane", func(s string) bool { return strings.Contains(s, "┌") })
	a.send(t, "\x02f")
	a.waitForScreen(t, "the files over the spaces", panelAside)

	line := a.lineContaining(t, " spaces") - 1
	a.send(t, "\x1b[<0;5;"+itoa(line)+"M\x1b[<32;5;"+itoa(line-6)+"M\x1b[<0;5;"+itoa(line-6)+"m")
	a.waitForScreen(t, "the spaces six lines up, under the panel's border", func(s string) bool {
		lines := strings.Split(s, "\n")
		return strings.HasPrefix(lines[line-6], " spaces") && strings.HasPrefix(lines[line-8], "└") && panelAside(s)
	})
}

// TestTheRoomTheFilesLeaveIsAllGiven: whatever shape a tab has, taking the
// panel out of it leaves the others' widths adding up to the area, from
// either edge, and a panel that is not down an edge is left alone.
func TestTheRoomTheFilesLeaveIsAllGiven(t *testing.T) {
	left := []proto.PaneRect{{Pane: 1, Cols: 30, Rows: 20}, {Pane: 2, X: 30, Cols: 70, Rows: 20}}
	if rest, shift, ok := withoutPanel(left, 1, 100, 20); !ok || rest != 70 || shift != 30 {
		t.Errorf("docked left: %d %d %v", rest, shift, ok)
	}
	if rest, shift, ok := withoutPanel(left, 2, 100, 20); !ok || rest != 30 || shift != 0 {
		t.Errorf("docked right: %d %d %v", rest, shift, ok)
	}
	under := []proto.PaneRect{{Pane: 1, Cols: 100, Rows: 10}, {Pane: 2, Y: 10, Cols: 100, Rows: 10}}
	if _, _, ok := withoutPanel(under, 1, 100, 20); ok {
		t.Error("a panel over another pane is not down an edge")
	}
	if _, _, ok := withoutPanel(left[:1], 1, 30, 20); ok {
		t.Error("a panel alone in its tab has nothing to leave room to")
	}
}

// TestAgentsAreUnderTheirSpaceInTheIDELayout: with no list of their own, an
// agent is a line under its space, group and all, and goes away with the
// group folded. If it regresses, nothing says which agent a space has.
func TestAgentsAreUnderTheirSpaceInTheIDELayout(t *testing.T) {
	var cfg config.Config
	cfg.UI.Layout = "ide"
	u := &tui{config: cfg, folded: map[string]bool{}}
	u.snap = proto.SessionSnapshot{
		Workspaces: []proto.WorkspaceInfo{
			{ID: 1, Name: "api", Group: "acme", Tabs: []proto.TabInfo{{ID: 1, Name: "one", Panes: []uint64{1, 2}}}},
			{ID: 2, Name: "site", Group: "acme", Tabs: []proto.TabInfo{{ID: 2, Name: "a", Panes: []uint64{3}}, {ID: 3, Name: "b", Panes: []uint64{4}}}},
		},
		Panes: []proto.PaneInfo{
			{ID: 1, Agent: "claude", State: "working", Running: true},
			{ID: 2},
			{ID: 3, Agent: "claude", State: "blocked", Running: true},
			{ID: 4, Agent: "codex", State: "idle", Running: true},
		},
	}
	labels := func() string {
		var out []string
		for _, r := range u.spaceRowsLocked() {
			out = append(out, strings.Repeat(">", r.Depth)+r.Label)
		}
		return strings.Join(out, "|")
	}
	want := "acme|>api|>>claude · working|>site|>>a · claude · blocked|>>b · codex · idle"
	if got := labels(); got != want {
		t.Errorf("rows\n got %s\nwant %s", got, want)
	}
	u.folded["acme"] = true
	if got := labels(); got != "acme" {
		t.Errorf("folded: %s", got)
	}
}

// realIDE is the ide layout in a real session: the server a client starts,
// its automation socket and the panel it runs. It returns the client and a
// way to run this build's tend against the session.
func realIDE(t *testing.T, name, settings string, env ...string) (*attached, func(args ...string) string) {
	t.Helper()
	// A test run inside a tend pane must not reach that pane's session.
	for _, v := range []string{"TEND_SOCKET_PATH", "TEND_PANE_ID", "TEND_BIN_PATH", "TEND_ENV"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	runtimeDir, err := os.MkdirTemp("", "ti")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtimeDir) })
	t.Setenv("TEND_RUNTIME_DIR", runtimeDir)
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[ui]\nlayout = \"ide\"\n"+settings), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := buildBinary(t)
	full := append(append(os.Environ(), "TEND_RUNTIME_DIR="+runtimeDir, "SHELL=/bin/sh", "TEND_CONFIG="+cfg), env...)
	p, err := pty.Start(bin, []string{"attach", "-s", name}, pty.Options{Size: pty.Size{Cols: 160, Rows: 45}, Env: full})
	if err != nil {
		t.Fatal(err)
	}
	a := &attached{pty: p, screen: vt.NewScreen(160, 45, 100)}
	go func() { _, _ = io.Copy(a, p) }()
	t.Cleanup(func() {
		_ = p.Close()
		stopSession(t, name)
	})
	return a, func(args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = full
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tend %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
}

// TestAClickOnASpaceShowsItsFiles is the ide layout in a real session, the
// server a client starts and the panel it runs: two spaces in two projects,
// and a click on either in the list puts its files over the list. If it
// regresses, the files shown are another project's.
func TestAClickOnASpaceShowsItsFiles(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(one, "only-in-one.txt"): "1\n", filepath.Join(two, "only-in-two.txt"): "2\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := realIDE(t, "ide", "")
	// The files open by themselves, in their place, and follow the shell.
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+one+" && echo in-one\n", "the first project", func(s string) bool { return strings.Contains(s, "│in-one") })
	a.waitForScreen(t, "the first project's files", func(s string) bool { return strings.Contains(s, "  only-in-one.txt") })

	a.send(t, "\x02N")
	a.waitForScreen(t, "a second space", func(s string) bool { return strings.Contains(s, "space 2") && panelAside(s) })
	a.sendUntil(t, "cd "+two+" && echo in-two\n", "the second project", func(s string) bool { return strings.Contains(s, "│in-two") })
	a.waitForScreen(t, "the second project's files", func(s string) bool {
		return strings.Contains(s, "  only-in-two.txt") && !strings.Contains(s, "only-in-one")
	})

	a.clickAt(t, 6, a.lineContaining(t, "· main"))
	a.waitForScreen(t, "the first space's files", func(s string) bool {
		return panelAside(s) && strings.Contains(s, "  only-in-one.txt") && !strings.Contains(s, "only-in-two")
	})
	a.clickAt(t, 6, a.lineContaining(t, "· space 2"))
	a.waitForScreen(t, "the second space's files", func(s string) bool {
		return panelAside(s) && strings.Contains(s, "  only-in-two.txt") && !strings.Contains(s, "only-in-one")
	})
}

// columnIn is the column a string starts at on the first line that has it,
// or -1.
func columnIn(s, want string) int {
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, want) {
			return columnOfString(line, want)
		}
	}
	return -1
}

// TestTheCodeIsBetweenTheFilesAndTheAgent is the second step of the ide
// layout in a real session: a file clicked in the panel shows between the
// panel and the agent, with the panel still there; the next one takes its
// place; what the agent beside it changes shows by itself, at the change;
// and while a file is being edited, nothing takes its place. If it
// regresses, files are back in tabs of their own, the agent's work has to be
// looked for, or an editor is typed into by the panel.
func TestTheCodeIsBetweenTheFilesAndTheAgent(t *testing.T) {
	project := gitProject(t)
	var long strings.Builder
	for i := 1; i <= 200; i++ {
		long.WriteString("line " + itoa(i) + "\n")
	}
	target := filepath.Join(project, "long.txt")
	if err := os.WriteFile(target, []byte(long.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "long.txt"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "long"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	editor := filepath.Join(t.TempDir(), "ed")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\necho EDITOR-OPEN\nread x\necho \"typed:$x\" >> "+filepath.Join(project, "typed")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, tend := realIDE(t, "code", "[files]\neditor = \""+editor+"\"\n")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })

	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	between := func(s, file string) bool {
		code, shell := columnIn(s, "code · "+file), columnIn(s, "in-project")
		return panelAside(s) && code > 30 && code < 50 && shell > code+30
	}
	a.waitForScreen(t, "the file between the panel and the shell", func(s string) bool {
		return between(s, "kept.txt") && strings.Contains(s, "1 one")
	})
	a.clickAt(t, 8, a.lineContaining(t, "  brandnew.md"))
	a.waitForScreen(t, "the next file in its place", func(s string) bool {
		return between(s, "brandnew.md") && !strings.Contains(s, "code · kept.txt") && strings.Count(s, "✎ edit") == 1
	})

	// An agent at work in the shell's pane changes a line far down.
	working := func() {
		tend("api", "-s", "code", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"working"}`)
	}
	change := func(old, new string) {
		t.Helper()
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(strings.Replace(string(data), old+"\n", new+"\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	working()
	change("line 150", "the agent wrote this")
	a.waitForScreen(t, "the agent's change, by itself", func(s string) bool {
		return between(s, "long.txt") && strings.Contains(s, "150▎the agent wrote this") && strings.Contains(s, "149 line 149")
	})
	change("line 20", "and then this")
	a.waitForScreen(t, "the newer change, not the first in the file", func(s string) bool {
		return strings.Contains(s, "20▎and then this") && !strings.Contains(s, "the agent wrote this")
	})

	// The line between the code and the agent, taken by the agent's border,
	// goes with the pointer.
	edge := columnIn(a.text(), "┌ 1 ")
	if edge < 0 {
		t.Fatalf("no agent's pane:\n%s", a.text())
	}
	a.send(t, "\x1b[<0;"+itoa(edge+1)+";20M\x1b[<32;"+itoa(edge+11)+";20M\x1b[<0;"+itoa(edge+11)+";20m")
	a.waitForScreen(t, "the code ten columns wider", func(s string) bool {
		at := columnIn(s, "┌ 1 ")
		// And drawn again at that width by the program in it, whose button
		// is clicked next: until then it is where it was.
		return at >= edge+9 && at <= edge+11 && strings.Contains(s, "✎ edit ││")
	})

	// Edited: the button opens the editor in the same place, and neither the
	// agent nor a click takes it away.
	row := a.lineContaining(t, "✎ edit")
	a.clickAt(t, columnOfString(a.lines()[row-1], "✎ edit")+2, row)
	a.waitForScreen(t, "the editor", func(s string) bool {
		return strings.Contains(s, "EDITOR-OPEN") && strings.Contains(s, "code ✎ · long.txt")
	})
	working()
	if err := os.WriteFile(filepath.Join(project, "kept.txt"), []byte("changed by the agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.waitForScreen(t, "the change said", func(s string) bool { return strings.Contains(s, "changed, not opened") })
	a.clickAt(t, 8, a.lineContaining(t, "  brandnew.md"))
	a.waitForScreen(t, "the click refused", func(s string) bool { return strings.Contains(s, "a file is open") })
	if !strings.Contains(a.text(), "EDITOR-OPEN") {
		t.Fatalf("the editor was taken away:\n%s", a.text())
	}
	a.clickAt(t, 60, 20)
	a.send(t, "mine\n")
	a.waitForScreen(t, "the file again after the editor", func(s string) bool {
		return strings.Contains(s, "✎ edit") && !strings.Contains(s, "code ✎")
	})
	if got, _ := os.ReadFile(filepath.Join(project, "typed")); string(got) != "typed:mine\n" {
		t.Errorf("the editor was typed %q, want only what the user typed", got)
	}
}

// TestTheTerminalAndTheLogShareTheBottom is the third step: the status bar's
// button opens a terminal under the code, the one beside it turns it into
// the log and back, and hiding it leaves what runs in it running. If it
// regresses, the terminal is somewhere else, or a server started in it dies
// when the log is looked at.
func TestTheTerminalAndTheLogShareTheBottom(t *testing.T) {
	project := gitProject(t)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "tend-dev.log"), []byte("ok  all green\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := realIDE(t, "bottom", "", "HOME="+home)
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "the code", func(s string) bool { return strings.Contains(s, "code · kept.txt") })

	bar := func() string { return a.lines()[len(a.lines())-1] }
	press := func(label string) {
		t.Helper()
		a.waitForScreen(t, label+" on the bar", func(string) bool { return strings.Contains(bar(), label) })
		a.clickAt(t, columnOfString(bar(), label)+2, len(a.lines()))
	}
	row := func(s, want string) int {
		for i, line := range strings.Split(s, "\n") {
			if strings.Contains(line, want) {
				return i
			}
		}
		return -1
	}
	press("▴ terminal")
	a.waitForScreen(t, "a terminal under the code, beside the shell", func(s string) bool {
		at := row(s, " terminal ─")
		return at > 25 && at < 40 && columnIn(s, " terminal ─") == columnIn(s, " code ·") && strings.Contains(bar(), "▾ terminal")
	})
	// It has the keyboard, and is in the project.
	a.sendUntil(t, "X=kept-alive; ls\n", "the terminal typed in", func(s string) bool {
		return strings.Contains(s, "brandnew.md\tkept.txt") || strings.Count(s, "kept.txt") > 2
	})

	press("⇄ log")
	a.waitForScreen(t, "the log in its place", func(s string) bool {
		return strings.Contains(s, "ok  all green") && !strings.Contains(s, " terminal ─") && row(s, " log ─") > 25 && strings.Contains(bar(), "⇄ terminal")
	})
	press("⇄ terminal")
	a.waitForScreen(t, "the terminal back", func(s string) bool {
		return strings.Contains(s, " terminal ─") && !strings.Contains(s, "ok  all green")
	})
	press("▾ terminal")
	a.waitForScreen(t, "neither", func(s string) bool {
		return !strings.Contains(s, " terminal ─") && !strings.Contains(s, " log ─") && strings.Contains(bar(), "▴ terminal")
	})
	// By the keyboard, and the same shell as before.
	a.send(t, "\x02`")
	a.waitForScreen(t, "the terminal again", func(s string) bool { return strings.Contains(s, " terminal ─") })
	a.sendUntil(t, "echo still-$X\n", "the shell that was hidden", func(s string) bool { return strings.Contains(s, "still-kept-alive") })
}

// TestAHiddenPanesRoomGoesToItsNeighbours: whichever way a tab was split,
// the panes left still cover it exactly. If it regresses, hiding the
// terminal leaves a hole or puts one pane over another.
func TestAHiddenPanesRoomGoesToItsNeighbours(t *testing.T) {
	r := func(id uint64, x, y, c, h int) proto.PaneRect {
		return proto.PaneRect{Pane: id, X: x, Y: y, Cols: c, Rows: h}
	}
	for name, panes := range map[string][]proto.PaneRect{
		"under the code":         {r(1, 0, 0, 50, 30), r(9, 0, 30, 50, 10), r(3, 50, 0, 50, 40)},
		"beside the log":         {r(1, 0, 0, 50, 30), r(9, 0, 30, 25, 10), r(2, 25, 30, 25, 10), r(3, 50, 0, 50, 40)},
		"after the log":          {r(1, 0, 0, 50, 30), r(2, 0, 30, 25, 10), r(9, 25, 30, 25, 10), r(3, 50, 0, 50, 40)},
		"the code was closed":    {r(9, 0, 0, 50, 40), r(3, 50, 0, 50, 40)},
		"beside two":             {r(9, 0, 0, 50, 40), r(3, 50, 0, 50, 15), r(4, 50, 15, 50, 25)},
		"under two side by side": {r(1, 0, 0, 30, 30), r(2, 30, 0, 70, 30), r(9, 0, 30, 100, 10)},
	} {
		got := absorb(panes, 9)
		cells := map[[2]int]int{}
		for _, p := range got {
			if p.Pane == 9 {
				t.Errorf("%s: the hidden pane is still there", name)
			}
			for y := p.Y; y < p.Y+p.Rows; y++ {
				for x := p.X; x < p.X+p.Cols; x++ {
					cells[[2]int{x, y}]++
				}
			}
		}
		for y := range 40 {
			for x := range 100 {
				if cells[[2]int{x, y}] != 1 {
					t.Fatalf("%s: cell %d,%d is covered %d times: %v", name, x, y, cells[[2]int{x, y}], got)
				}
			}
		}
	}
	if alone := []proto.PaneRect{r(9, 0, 0, 100, 40)}; len(absorb(alone, 9)) != 1 {
		t.Error("the only pane of a tab was hidden")
	}
}

// TestFilesHaveTabsAndTheMiddleStays: each file opened has a tab over the
// code, gone to by a click on it or on the file again; its ✕, and the close
// key with the focus still on the agent, close that tab alone; and with none
// left the middle is empty, the files and the agent where they were. An
// editor is not closed from outside, and the key asks before it ends an
// agent. If it regresses, closing a file moves the screen around or ends the
// agent, as it did to the owner.
func TestFilesHaveTabsAndTheMiddleStays(t *testing.T) {
	project := gitProject(t)
	editor := filepath.Join(t.TempDir(), "ed")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\necho EDITOR-OPEN\nread x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, tend := realIDE(t, "tabs", "[files]\neditor = \""+editor+"\"\n")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })

	// shown is the screen with one file in front, tabs for the others, and
	// the files and the agent on their sides of it.
	shown := func(front string, tabs ...string) func(string) bool {
		return func(s string) bool {
			row := ""
			for _, line := range strings.Split(s, "\n") {
				if strings.Contains(line, "✎ edit") {
					row = line
				}
			}
			for _, tab := range tabs {
				if !strings.Contains(row, " "+tab+" ✕ │") {
					return false
				}
			}
			return strings.Count(row, "✕") == len(tabs) && strings.Contains(s, "code · "+front+" ") &&
				panelAside(s) && strings.Contains(s, "│in-project")
		}
	}
	empty := func(s string) bool {
		at := columnIn(s, "┌ 1 ")
		return strings.Contains(s, "no file open") && panelAside(s) && at > 60 && strings.Contains(s, "│in-project")
	}
	// Pressed until it takes: for a moment after a pane is drawn the client
	// has not heard yet that it wants the mouse, and only a test is as quick.
	press := func(label string, off int, what string, cond func(string) bool) {
		t.Helper()
		for range 5 {
			if row := a.lineContaining(t, label); row > 0 {
				a.clickAt(t, columnOfString(a.lines()[row-1], label)+off, row)
			}
			for range 20 {
				if cond(a.text()) {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		a.waitForScreen(t, what, cond)
	}

	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "the first file", shown("kept.txt", "kept.txt"))
	a.clickAt(t, 8, a.lineContaining(t, "  brandnew.md"))
	a.waitForScreen(t, "a tab for the second", shown("brandnew.md", "kept.txt", "brandnew.md"))
	press(" kept.txt ✕", 3, "the first by its tab", shown("kept.txt", "kept.txt", "brandnew.md"))
	time.Sleep(500 * time.Millisecond) // or it is a double click, which edits
	a.clickAt(t, 8, a.lineContaining(t, "  brandnew.md"))
	a.waitForScreen(t, "no second tab for a file that has one", shown("brandnew.md", "kept.txt", "brandnew.md"))

	// The one behind, by its ✕.
	press(" kept.txt ✕", 11, "only that tab closed", shown("brandnew.md", "brandnew.md"))

	// By the key, from the agent's pane.
	a.clickAt(t, 120, 20)
	a.send(t, "echo fo''cused\n")
	a.waitForScreen(t, "the focus on the agent", func(s string) bool { return strings.Contains(s, "│focused") })
	a.send(t, "\x02x")
	a.waitForScreen(t, "the middle empty, and everything where it was", empty)

	// Once too many, with an agent in the pane: asked about, not done.
	tend("api", "-s", "tabs", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"idle"}`)
	a.waitForScreen(t, "the agent known", func(s string) bool { return strings.Contains(s, "claude · ") })
	a.send(t, "\x02x")
	a.waitForScreen(t, "asked first", func(s string) bool { return strings.Contains(s, "press again to close it") && empty(s) })

	// The empty middle takes the next file, and an editor there stays.
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "a file again", shown("kept.txt", "kept.txt"))
	press("✎ edit", 2, "the editor", func(s string) bool { return strings.Contains(s, "EDITOR-OPEN") })
	a.clickAt(t, 120, 20)
	a.send(t, "\x02x")
	a.waitForScreen(t, "the editor left open", func(s string) bool {
		return strings.Contains(s, "save and leave it first") && strings.Contains(s, "EDITOR-OPEN") && strings.Contains(s, "│in-project")
	})
}

// TestTheFilesStayAsideAlone: with every other pane of the tab closed the
// files are still over the spaces, the middle empty, and a file clicked
// opens there. If it regresses, closing the last pane of work moves the
// files to the middle of the screen, which the owner reported.
func TestTheFilesStayAsideAlone(t *testing.T) {
	project := gitProject(t)
	a, _ := realIDE(t, "alone", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	a.send(t, "\x02x")
	a.waitForScreen(t, "the files alone, where they were", func(s string) bool {
		return panelAside(s) && !strings.Contains(s, "in-project") && strings.Contains(s, "opens a terminal")
	})
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "the file in the middle", func(s string) bool {
		return panelAside(s) && strings.Contains(s, "code · kept.txt") && strings.Contains(s, "1 one")
	})
}

// TestThePlusOpensMoreTerminalsSideBySide: the "+" beside the status bar's
// terminal button opens one more terminal at the bottom, beside the other,
// as VS Code's panel does; the button hides and shows them all, and tend
// desktop's title bar asks for the same through its OSC. If it regresses,
// there is only ever one terminal under the code, or the window's Terminal
// button does nothing.
func TestThePlusOpensMoreTerminalsSideBySide(t *testing.T) {
	project := gitProject(t)
	a, _ := realIDE(t, "plus", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "the code", func(s string) bool { return strings.Contains(s, "code · kept.txt") })

	bar := func() string { return a.lines()[len(a.lines())-1] }
	press := func(label string) {
		t.Helper()
		a.waitForScreen(t, label+" on the bar", func(string) bool { return strings.Contains(bar(), label) })
		a.clickAt(t, columnOfString(bar(), label)+2, len(a.lines()))
	}
	terminals := func(s string) int {
		most := 0
		for _, line := range strings.Split(s, "\n") {
			most = max(most, strings.Count(line, " terminal ─"))
		}
		return most
	}
	press(" + ")
	a.waitForScreen(t, "the first terminal", func(s string) bool { return terminals(s) == 1 && strings.Contains(bar(), "▾ terminal") })
	a.sendUntil(t, "echo first-one\n", "typed in the first", func(s string) bool { return strings.Contains(s, "first-one") })
	press(" + ")
	a.waitForScreen(t, "two terminals side by side", func(s string) bool { return terminals(s) == 2 })
	// The new one has the keyboard, and the first is still there.
	a.sendUntil(t, "echo second-one\n", "typed in the second", func(s string) bool {
		return strings.Contains(s, "second-one") && strings.Contains(s, "first-one")
	})
	press(" + ")
	a.waitForScreen(t, "three", func(s string) bool { return terminals(s) == 3 })

	press("▾ terminal")
	a.waitForScreen(t, "all of them hidden", func(s string) bool { return terminals(s) == 0 && strings.Contains(bar(), "▴ terminal") })
	// As tend desktop's Terminal button asks for it.
	a.send(t, "\x1b]7717;cmd;terminal\x1b\\")
	a.waitForScreen(t, "all three back", func(s string) bool { return terminals(s) == 3 && strings.Contains(s, "second-one") })
	a.send(t, "\x1b]7717;cmd;terminal\x1b\\")
	a.waitForScreen(t, "hidden by the window", func(s string) bool { return terminals(s) == 0 })
	a.send(t, "\x1b]7717;cmd;new-terminal\x1b\\")
	a.waitForScreen(t, "a fourth, and the rest back", func(s string) bool { return terminals(s) == 4 })
	// Each of a width: the new one halves the widest, not the last.
	for _, line := range a.lines() {
		if strings.Count(line, " terminal ─") == 4 {
			for _, part := range strings.Split(line, "┐┌")[1:] {
				if w := len([]rune(part)); w < 10 {
					t.Errorf("a terminal %d columns wide: %q", w, line)
				}
			}
		}
	}
}

// TestATipComesUpOverTheFilesPanelsTools: in the real client, the pointer
// resting on a tool at the top of the files panel, with no button held,
// brings its tip up on the panel's bottom line. If it regresses, the
// motion never reaches the panel and the icons say nothing of what they do.
func TestATipComesUpOverTheFilesPanelsTools(t *testing.T) {
	project := gitProject(t)
	a, _ := realIDE(t, "tips", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	// With icons off the tools are on the panel's bottom row, in plain
	// text: "+f +d ⟳ ⊟ …", the "…" the menu.
	row := a.lineContaining(t, "+f +d")
	col := columnOfString(a.lines()[row-1], "…") + 1
	for i := 0; i < 20 && !strings.Contains(strings.Join(a.lines(), "\n"), "more: rename"); i++ {
		a.send(t, "\x1b[<35;"+itoa(col)+";"+itoa(row)+"M")
		time.Sleep(100 * time.Millisecond)
	}
	a.waitForScreen(t, "the menu's tip", func(s string) bool { return strings.Contains(s, "more: rename") })
	a.clickAt(t, col, row)
	a.waitForScreen(t, "the menu", func(s string) bool { return strings.Contains(s, "Rename…") && strings.Contains(s, "Delete") })
}

// TestATerminalOpenBeforeTheCodeStaysSmallUnderIt: a terminal opened under
// the agent, then a file chosen in the panel. The code pane comes between
// the files and the agent and the terminal goes under it — with the share
// of the column a bottom has, not half of it. If it regresses, the middle
// of the tab, which is for the code, is half a terminal, and opening a file
// looks like opening a terminal.
func TestATerminalOpenBeforeTheCodeStaysSmallUnderIt(t *testing.T) {
	project := gitProject(t)
	a, tend := realIDE(t, "under", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	tend("api", "-s", "under", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"idle"}`)

	a.clickAt(t, columnIn(a.text(), "▴ terminal")+2, a.lineContaining(t, "▴ terminal"))
	a.waitForScreen(t, "the terminal under the agent", func(s string) bool { return columnIn(s, " terminal ─") > 30 })
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))

	rows := func(s, title string) (top, bottom int) {
		top, bottom = -1, -1
		col := -1
		for i, line := range strings.Split(s, "\n") {
			if c := columnOfString(line, "┌ "); top < 0 && strings.Contains(line, title) {
				top, col = i, columnOfString(line, title)
				_ = c
				continue
			}
			if top >= 0 && bottom < 0 && col >= 0 && strings.Contains(line, "└") && columnOfString(line, "└") < col && columnOfString(line, "└") > col-8 {
				bottom = i
			}
		}
		return top, bottom
	}
	a.waitForScreen(t, "the code over a small terminal, the agent beside", func(s string) bool {
		codeTop, codeBottom := rows(s, "code · kept.txt")
		termTop, termBottom := rows(s, " terminal ─")
		if codeTop < 0 || codeBottom < 0 || termTop < 0 || termBottom < 0 || termTop < codeBottom {
			return false
		}
		return codeBottom-codeTop > 2*(termBottom-termTop) && columnIn(s, "claude") > columnIn(s, "code · kept.txt")
	})
}

// TestTheWindowsEditorClosedTakesTheCodePaneWithIt: under tend desktop the
// code pane is only the place the window's editor is laid over. When the
// editor closes its last file, the window asks, and the code pane closes
// with the terminal going back under the agent. If it regresses, the file
// stays open a second time in tend's own viewer after the window's editor
// closed it — two editors of one file — or the terminal fills the middle.
func TestTheWindowsEditorClosedTakesTheCodePaneWithIt(t *testing.T) {
	project := gitProject(t)
	a, tend := realIDE(t, "closecode", "", "TEND_DESKTOP=1")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	tend("api", "-s", "closecode", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"idle"}`)
	a.clickAt(t, columnIn(a.text(), "▴ terminal")+2, a.lineContaining(t, "▴ terminal"))
	a.waitForScreen(t, "the terminal under the agent", func(s string) bool { return columnIn(s, " terminal ─") > 30 })
	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "the code between the files and the agent", func(s string) bool {
		return columnIn(s, "code · kept.txt") > 30 && columnIn(s, "┌ 1 claude") > columnIn(s, "code · kept.txt")+20
	})

	a.send(t, "\x1b]7717;cmd;close-code\x1b\\")
	a.waitForScreen(t, "no code pane, the terminal under the agent again", func(s string) bool {
		agent, term := columnIn(s, "┌ 1 claude"), columnIn(s, "┌ 3 terminal")
		return !strings.Contains(s, "code · kept.txt") && agent > 30 && term-agent < 3 && agent-term < 3 &&
			lineIn(s, "┌ 3 terminal") > lineIn(s, "┌ 1 claude")
	})
}

// lineIn is the row of the first line of s containing want, or -1.
func lineIn(s, want string) int {
	for i, line := range strings.Split(s, "\n") {
		if strings.Contains(line, want) {
			return i
		}
	}
	return -1
}

// fakeWindow answers for tend desktop's window on a session's desktop
// socket, taking every file it is handed.
func fakeWindow(t *testing.T, runtimeDir, session string) {
	t.Helper()
	sock := transport.DesktopSocketFor(filepath.Join(runtimeDir, "api", session+".sock"))
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = bufio.NewReader(c).ReadString('\n')
				_, _ = c.Write([]byte("{\"ok\":true}\n"))
			}()
		}
	}()
}

// TestUnderTheWindowTheCodePaneIsAnEmptyPlace: with tend desktop's window
// showing the session, a file chosen opens in the window's editor, and the
// code pane between the files and the agent is only its place — named after
// the file, drawing nothing. If it regresses, tend's viewer draws the file
// under the window's editor and blinks through it whenever the editor
// moves: two editors of one file.
func TestUnderTheWindowTheCodePaneIsAnEmptyPlace(t *testing.T) {
	project := gitProject(t)
	a, tend := realIDE(t, "place", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	tend("api", "-s", "place", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"idle"}`)
	fakeWindow(t, os.Getenv("TEND_RUNTIME_DIR"), "place")

	a.clickAt(t, 8, a.lineContaining(t, "  kept.txt"))
	a.waitForScreen(t, "an empty place between the files and the agent", func(s string) bool {
		return columnIn(s, "code · kept.txt") > 30 && columnIn(s, "┌ 1 claude") > columnIn(s, "code · kept.txt")+20
	})
	// Long enough for a viewer to have drawn the file, were one drawing it.
	time.Sleep(500 * time.Millisecond)
	if s := a.text(); strings.Contains(s, "1 one") || strings.Contains(s, "q close") {
		t.Fatalf("the place drew the file:\n%s", s)
	}
	a.clickAt(t, 8, a.lineContaining(t, "  brandnew.md"))
	a.waitForScreen(t, "the place named after the next file", func(s string) bool {
		return strings.Contains(s, "code · brandnew.md") && !strings.Contains(s, "# new")
	})
}

// TestUnderTheWindowAnAgentsChangeOpensInTheMiddle: with tend desktop's
// window showing the session and no file chosen yet, an agent at work
// changes one. The window opens it, and the code pane is made its place
// between the files and the agent. If it regresses, the window's editor
// goes to a column on the right, where the agent belongs — the owner found
// the places swapped.
func TestUnderTheWindowAnAgentsChangeOpensInTheMiddle(t *testing.T) {
	project := gitProject(t)
	a, tend := realIDE(t, "agentmid", "")
	a.waitForScreen(t, "the files over the spaces", panelAside)
	a.sendUntil(t, "cd "+project+" && echo in-project\n", "the shell in the project", func(s string) bool { return strings.Contains(s, "│in-project") })
	a.waitForScreen(t, "the project's files", func(s string) bool { return strings.Contains(s, "  kept.txt") })
	fakeWindow(t, os.Getenv("TEND_RUNTIME_DIR"), "agentmid")

	tend("api", "-s", "agentmid", "pane.report_agent", `{"pane_id":"p_1","source":"test","agent":"claude","state":"working"}`)
	if err := os.WriteFile(filepath.Join(project, "kept.txt"), []byte("one\nthe agent wrote this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.waitForScreen(t, "the change's place between the files and the agent", func(s string) bool {
		return columnIn(s, "┌ 3 code") > 30 && columnIn(s, "┌ 1 claude") > columnIn(s, "┌ 3 code")+20
	})
	if s := a.text(); strings.Contains(s, "the agent wrote this") {
		t.Fatalf("the place drew the file the window shows:\n%s", s)
	}
}
