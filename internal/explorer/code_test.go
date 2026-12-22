package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auth-com-br/tend/internal/vt"
)

// TestTheChangeShownIsTheNewOne: of a file's changes, the one not there the
// last time is where the code pane goes. If it regresses, every edit of an
// agent shows the top of the file's first change, whatever it just did.
func TestTheChangeShownIsTheNewOne(t *testing.T) {
	before := parseHunks("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -3 +3 @@\n-a\n+b\n")["x"]
	after := parseHunks("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -3 +3 @@\n-a\n+b\n@@ -40,0 +41,2 @@ func f\n+one\n+++ two\n")
	if len(after) != 1 || len(after["x"]) != 2 || after["x"][1].count != 2 {
		t.Fatalf("hunks = %+v", after)
	}
	if got := newHunk(before, after["x"]); got != 41 {
		t.Errorf("the new change is at %d, want 41", got)
	}
	if got := newHunk(nil, after["x"]); got != 3 {
		t.Errorf("with nothing seen before, %d, want the first, 3", got)
	}
	if got := newHunk(nil, nil); got != 0 {
		t.Errorf("a file git has no change of: %d, want 0", got)
	}
}

// TestTheCodeGoesBesideTheAgent: the terminal, the log and the code itself
// are never what the code is put beside, and an agent is before a shell.
func TestTheCodeGoesBesideTheAgent(t *testing.T) {
	panes := []tabPane{
		{id: "p_1", title: "sh", focused: true}, {id: "p_2", title: "x", agent: "claude"},
		{id: "p_3", title: TerminalTitle, agent: "codex", focused: true}, {id: "p_4", title: "claude · log"},
		{id: "p_5", title: CodeName("/a/b.go", true)},
	}
	if got := mainPane(panes); got != "p_2" {
		t.Errorf("beside %s, want the agent's p_2", got)
	}
	if got := mainPane(panes[2:]); got != "" {
		t.Errorf("beside %s, with only furniture in the tab", got)
	}
	if IsCodeTitle("codex") || IsCodeTitle("code review") || !IsCodeTitle("code ✎ · a.go") {
		t.Error("the code pane is taken for another, or another for it")
	}
}

// TestTheFirstFileIsShownAroundItsLine: the file the code pane opens with is
// read before its size is known, and still has lines above the one asked
// for. If it regresses, an agent's first change is shown with no context.
func TestTheFirstFileIsShownAroundItsLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewPreview(path, 50, nil)
	p.Draw(vt.NewGrid(60, 32, 0))
	if p.top != 39 {
		t.Errorf("the first line shown is %d, want 40 for line 50 a third of the way down", p.top+1)
	}
}

// codePane is a code pane on files of a directory, with what it was named.
func codePane(t *testing.T, cols int, names ...string) (*Preview, string, *string) {
	t.Helper()
	dir, named := t.TempDir(), new(string)
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("text of "+name+"\n", 90)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := NewPreview(filepath.Join(dir, names[0]), 0, nil)
	p.AsCode(func(path string, editing bool) { *named = CodeName(path, editing) })
	previewText(p, cols, 20)
	return p, dir, named
}

func tell(t *testing.T, p *Preview, sequence string) {
	t.Helper()
	events, rest := Parse([]byte(sequence))
	if len(events) != 1 || len(rest) != 0 {
		t.Fatalf("%q is %v, with %q left", sequence, events, rest)
	}
	p.retarget(events[0].(Retarget))
}

// TestATabKeepsItsPlace: going to another file and back finds the first
// where it was being read; a file the agent changes while one is read gets a
// tab and leaves the page alone; and the last tab closed leaves the pane
// open and gives the keyboard back. If it regresses, every look at another
// file loses the line one was on, or the pane goes and the screen moves.
func TestATabKeepsItsPlace(t *testing.T) {
	p, dir, named := codePane(t, 80, "a.txt", "b.txt", "c.txt")
	emptied := false
	p.Emptied(func() { emptied = true })
	p.scroll(30)
	tell(t, p, RetargetSequence(filepath.Join(dir, "b.txt"), 0))
	if p.top != 0 || *named != "code · b.txt" {
		t.Fatalf("b at %d, pane %q", p.top, *named)
	}
	p.Key(Key{Name: "tab"})
	if p.top != 30 || *named != "code · a.txt" {
		t.Errorf("back on a at %d, pane %q, want 30", p.top, *named)
	}
	tell(t, p, showSequence(filepath.Join(dir, "c.txt"), 50, true))
	if text := previewText(p, 80, 20); p.top != 30 || !strings.Contains(text, "• c.txt ✕") || !strings.Contains(text, "text of a.txt") {
		t.Errorf("a change behind the page read:\n%s", text)
	}
	tell(t, p, showSequence(filepath.Join(dir, "c.txt"), 50, false))
	if text := previewText(p, 80, 20); !strings.Contains(text, " 50 text of c.txt") || strings.Contains(text, "•") {
		t.Errorf("the change in front:\n%s", text)
	}
	for range 3 {
		if emptied {
			t.Fatal("empty with tabs left")
		}
		tell(t, p, CloseSequence())
	}
	if text := previewText(p, 80, 20); !emptied || p.Quit() || *named != CodeTitle || !strings.Contains(text, "no file open") {
		t.Errorf("after the last: emptied %v, quit %v, pane %q\n%s", emptied, p.Quit(), *named, text)
	}
	p.Tick()
	p.Key(Key{Name: "q"})
	p.Mouse(Mouse{X: 5, Y: 0, Press: true})
	p.Mouse(Mouse{X: 5, Y: 5, Press: true})
	tell(t, p, CloseSequence())
	tell(t, p, RetargetSequence(filepath.Join(dir, "a.txt"), 0))
	if len(p.pages) != 1 || *named != "code · a.txt" {
		t.Errorf("a file in the empty pane: %d tabs, pane %q", len(p.pages), *named)
	}
}

// TestTabsThatDoNotFit: the one shown is always among those drawn, the marks
// at the ends go to the rest, two files of one name are told apart, and an
// agent's many files make way for each other and never for the user's. If it
// regresses, a file is open that cannot be seen or closed.
func TestTabsThatDoNotFit(t *testing.T) {
	names := []string{"mine.txt", "a/same.go", "b/same.go"}
	for _, r := range "cdefghijklmnopqrst" {
		names = append(names, "agent-"+string(r)+".txt")
	}
	p, dir, _ := codePane(t, 50, names...)
	for _, n := range names[1:3] {
		tell(t, p, RetargetSequence(filepath.Join(dir, n), 0))
	}
	if text := previewText(p, 50, 20); !strings.Contains(text, " b/same.go ✕") {
		t.Errorf("two of a name:\n%s", text)
	}
	for _, n := range names[3:] {
		tell(t, p, showSequence(filepath.Join(dir, n), 1, false))
	}
	if len(p.pages) != maxPages || filepath.Base(p.pages[0].path) != "mine.txt" || filepath.Base(p.path) != "agent-t.txt" {
		t.Fatalf("%d tabs, the first %s, showing %s", len(p.pages), p.pages[0].path, p.path)
	}
	for at := len(p.pages) - 1; at > 0; at-- {
		zones, before, _ := p.tabZones()
		seen := false
		for _, z := range zones {
			seen = seen || z.page == p.page
			if z.to > 50 {
				t.Fatalf("a tab past the edge: %+v", z)
			}
		}
		if !seen || p.page != at {
			t.Fatalf("showing %d of %d, drawn %+v", p.page, at, zones)
		}
		if before {
			p.goPage(zones[0].page)
			p.Mouse(Mouse{X: 0, Y: 0, Press: true})
			at = p.page + 1
		} else {
			p.goPage(at - 1)
		}
	}
	p.goPage(0)
	zones, _, after := p.tabZones()
	if !after {
		t.Fatal("nothing said to be past the right edge")
	}
	p.Mouse(Mouse{X: zones[len(zones)-1].to + 1, Y: 0, Press: true})
	if p.page != len(zones) {
		t.Errorf("the mark at the right went to %d, want %d", p.page, len(zones))
	}
}

// TestTheCodePaneUnderTheWindowDrawsNothing: under tend desktop the code
// pane is only the place the window's editor is laid over. If it draws the
// file, the file is shown twice — the owner saw tend's viewer blink under
// the window's editor each time it moved — and once the window has gone, a
// file chosen must be drawn again.
func TestTheCodePaneUnderTheWindowDrawsNothing(t *testing.T) {
	p, dir, _ := codePane(t, 80, "a.txt", "b.txt")
	if !strings.Contains(previewText(p, 80, 20), "text of a.txt") {
		t.Fatal("the code pane must show its file to begin with")
	}
	tell(t, p, PlaceSequence())
	if text := previewText(p, 80, 20); strings.TrimSpace(text) != "" {
		t.Errorf("a place must draw nothing, drew:\n%s", text)
	}
	before := p.top
	p.Key(Key{Name: "pgdown"})
	if p.top != before || p.Quit() {
		t.Error("keys must do nothing to a place")
	}
	tell(t, p, RetargetSequence(filepath.Join(dir, "b.txt"), 0))
	if !strings.Contains(previewText(p, 80, 20), "text of b.txt") {
		t.Error("told to show a file, the place is the code pane again")
	}

	q, _, _ := codePane(t, 80, "c.txt")
	q.AsPlace()
	if text := previewText(q, 80, 20); strings.TrimSpace(text) != "" {
		t.Errorf("one made a place must draw nothing from the start, drew:\n%s", text)
	}
}
