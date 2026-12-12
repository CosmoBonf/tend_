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
