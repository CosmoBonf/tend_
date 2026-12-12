//go:build unix

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/pty"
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

	row := a.lineContaining(t, "▸ src")
	a.clickAt(t, columnOfString(a.lines()[row-1], "▸ src")+2, row)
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
	runtimeDir, err := os.MkdirTemp("", "ti")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtimeDir) })
	t.Setenv("TEND_RUNTIME_DIR", runtimeDir)
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[ui]\nlayout = \"ide\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := pty.Start(buildBinary(t), []string{"attach", "-s", "ide"}, pty.Options{
		Size: pty.Size{Cols: 120, Rows: 40},
		Env:  append(os.Environ(), "TEND_RUNTIME_DIR="+runtimeDir, "SHELL=/bin/sh", "TEND_CONFIG="+cfg),
	})
	if err != nil {
		t.Fatal(err)
	}
	a := &attached{pty: p, screen: vt.NewScreen(120, 40, 100)}
	go func() { _, _ = io.Copy(a, p) }()
	t.Cleanup(func() {
		_ = p.Close()
		stopSession(t, "ide")
	})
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
