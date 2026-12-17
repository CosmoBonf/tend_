//go:build unix

package explorer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheScriptsOnTheOtherMachineNeverReplaceAnything runs the real scripts
// through a real sh, with names that quoting gets wrong: making and moving
// refuse what is there, a link is removed without what it points at, and a
// failure is said. If it regresses, a move on a server destroys a file.
func TestTheScriptsOnTheOtherMachineNeverReplaceAnything(t *testing.T) {
	s, ctx := fakeSSH(t), context.Background()
	dir := filepath.Join(t.TempDir(), "it's here")
	in := func(name string) string { return filepath.Join(dir, name) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || strings.TrimSpace(err.Error()) == "" || strings.HasPrefix(err.Error(), "exit status") {
			t.Errorf("%s: %v, want it refused in words", what, err)
		}
	}
	must(s.Create(ctx, dir, true))
	must(s.Create(ctx, in("-rf $HOME *"), false))
	must(s.Create(ctx, in("sub dir"), true))
	must(os.WriteFile(in("full"), []byte("text"), 0o644))
	refused("making over a file", s.Create(ctx, in("full"), false))
	refused("making over a folder", s.Create(ctx, in("sub dir"), true))
	refused("moving over a file", s.Move(ctx, in("-rf $HOME *"), in("full")))
	refused("moving over a folder", s.Move(ctx, in("full"), in("sub dir")))
	refused("making where there is no folder", s.Create(ctx, in("no/where"), false))
	if data, _ := os.ReadFile(in("full")); string(data) != "text" {
		t.Fatalf("full holds %q", data)
	}

	must(s.Move(ctx, in("full"), in("sub dir/full")))
	must(os.Symlink("sub dir", in("link")))
	must(s.Remove(ctx, in("link")))
	if data, _ := os.ReadFile(in("sub dir/full")); string(data) != "text" || exists(in("link")) {
		t.Errorf("removing the link: the file holds %q, the link is there %v", data, exists(in("link")))
	}
	must(s.Remove(ctx, in("-rf $HOME *")))
	must(s.Remove(ctx, in("sub dir")))
	left, _ := os.ReadDir(dir)
	if len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	refused("removing what is gone", s.Remove(ctx, in("sub dir")))
}
