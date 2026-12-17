//go:build unix

package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/vt"
)

// TestMain takes the trash away: a test that deletes must not fill the
// trash of whoever runs it.
func TestMain(m *testing.M) {
	trashCommand = func() []string { return nil }
	os.Exit(m.Run())
}

// fakeTrash is a trash that is a folder of the test's, and refuses while
// its folder is missing.
func fakeTrash(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "trash")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := trashCommand
	trashCommand = func() []string {
		return []string{"sh", "-c", `[ -d "$0" ] && mv "$1" "$0/"`, dir}
	}
	t.Cleanup(func() { trashCommand = old })
	return dir
}

// TestMoveToTakesAFileToTheFolderChosen: M lists the folders, going into
// one and the green button moves the file there, and the tree shows it in
// its new place. If it regresses, the panel cannot move a file, or moves it
// somewhere other than the button said.
func TestMoveToTakesAFileToTheFolderChosen(t *testing.T) {
	dir := repo(t)
	if err := os.MkdirAll(filepath.Join(dir, "src", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(dir, nil)
	selectNode(t, m, "kept.txt")
	keys(m, "M")
	if text := screen(m, 40, 16); !strings.Contains(text, "move where? kept.txt") || !strings.Contains(text, "move here") || strings.Contains(text, "brandnew.md") {
		t.Fatalf("the folders to choose from:\n%s", text)
	}
	// Where it is already is no move.
	keys(m, "s")
	if m.mode != modeMove || !strings.Contains(m.message, "there already") {
		t.Errorf("a move to its own folder said %q", m.message)
	}
	for i, e := range m.moving.list.shown {
		if e.Name == "src" {
			m.moving.list.cursor = i
		}
	}
	keys(m, "enter", "down")
	text := screen(m, 40, 16)
	if !strings.Contains(text, "move to deep/") {
		t.Fatalf("the button says where:\n%s", text)
	}
	m.Mouse(Mouse{X: 3, Y: 15, Press: true})
	if _, err := os.Stat(filepath.Join(dir, "src", "deep", "kept.txt")); err != nil {
		t.Fatalf("not moved: %v (%q)", err, m.message)
	}
	if n := m.selectedNode(); m.mode != modeList || n == nil || n.Rel != "src/deep/kept.txt" {
		t.Errorf("the tree should show it where it went: %+v", n)
	}
}

// TestAMoveNeverReplacesNorGoesInsideItself: a file of the same name where
// it goes stops the move with both files as they were, a folder is not
// offered itself, and esc moves nothing. If it regresses, a move destroys
// the file it lands on.
func TestAMoveNeverReplacesNorGoesInsideItself(t *testing.T) {
	dir := repo(t)
	write(t, dir, "src/kept.txt", "theirs")
	m := New(dir, nil)
	selectNode(t, m, "kept.txt")
	before, _ := os.ReadFile(filepath.Join(dir, "kept.txt"))
	keys(m, "M", "down")
	for m.moveTarget() != filepath.Join(m.tree.Root, "src") {
		was := m.moving.list.cursor
		keys(m, "down")
		if m.moving.list.cursor == was {
			t.Fatal("src is not offered")
		}
	}
	keys(m, "s")
	here, _ := os.ReadFile(filepath.Join(dir, "kept.txt"))
	there, _ := os.ReadFile(filepath.Join(dir, "src", "kept.txt"))
	if string(here) != string(before) || string(there) != "theirs" || !m.messageErr {
		t.Errorf("here %q, there %q, said %q", here, there, m.message)
	}
	keys(m, "esc")
	selectNode(t, m, "src")
	keys(m, "M")
	for _, e := range m.moving.list.shown {
		if e.Name == "src" {
			t.Error("src is offered as a place for src")
		}
	}
	keys(m, "esc")
	if m.mode != modeList || !exists(filepath.Join(dir, "src")) {
		t.Error("esc should leave everything as it was")
	}
}

// TestADeleteGoesToTheTrash: what is deleted can be brought back, and only
// goes for good when the trash refuses it and a second yes is typed. If it
// regresses, a wrong delete is a lost file.
func TestADeleteGoesToTheTrash(t *testing.T) {
	trash := fakeTrash(t)
	dir := repo(t)
	m := New(dir, nil)
	selectNode(t, m, "kept.txt")
	keys(m, "D")
	if text := strings.Join(strings.Fields(screen(m, 24, 16)), " "); !strings.Contains(text, "to the trash? type yes") {
		t.Errorf("the whole question fits a narrow panel:\n%s", text)
	}
	keys(m, "enter")
	if !exists(filepath.Join(dir, "kept.txt")) {
		t.Fatal("deleted without a yes")
	}
	keys(m, "D")
	typeText(m, "yes")
	keys(m, "enter")
	if exists(filepath.Join(dir, "kept.txt")) || !exists(filepath.Join(trash, "kept.txt")) {
		t.Fatalf("not in the trash (%q)", m.message)
	}

	if err := os.RemoveAll(trash); err != nil {
		t.Fatal(err)
	}
	selectNode(t, m, "src")
	keys(m, "D")
	typeText(m, "yes")
	keys(m, "enter")
	if !exists(filepath.Join(dir, "src")) || m.mode != modePrompt || !strings.Contains(m.prompt.label, "for good") {
		t.Fatalf("a trash that refuses should ask again: mode %v, %q", m.mode, m.prompt.label)
	}
	typeText(m, "yes")
	keys(m, "enter")
	if exists(filepath.Join(dir, "src")) {
		t.Error("the second yes deletes for good")
	}
}

// TestDeletingALinkLeavesWhatItPointsAt: the link goes and the folder it
// points at stays whole.
func TestDeletingALinkLeavesWhatItPointsAt(t *testing.T) {
	dir := repo(t)
	if err := os.Symlink("src", filepath.Join(dir, "alias")); err != nil {
		t.Skip(err)
	}
	m := New(dir, nil)
	selectNode(t, m, "alias")
	keys(m, "D")
	typeText(m, "yes")
	keys(m, "enter")
	if exists(filepath.Join(dir, "alias")) || !exists(filepath.Join(dir, "src", "changed.go")) {
		t.Errorf("the link should go and src stay (%q)", m.message)
	}
}

// TestTheFileButtonsAreAllThereAndDoWhatTheySay: under the tree, at any
// width a panel has, each button is drawn whole and a click on it starts
// what it says. If it regresses, making and deleting are back behind a
// right-click nobody finds.
func TestTheFileButtonsAreAllThereAndDoWhatTheySay(t *testing.T) {
	for _, cols := range []int{24, 26, 30, 32, 40, 60} {
		for _, icons := range []string{"", IconsNerd} {
			for _, b := range layoutOps(cols) {
				m := New(repo(t), nil)
				m.Configure(Settings{Icons: icons})
				selectNode(t, m, "kept.txt")
				lines := strings.Split(screen(m, cols, 16), "\n")
				y := -1
				for i, line := range lines {
					if strings.Contains(line, strings.TrimRight(b.label, " ")) {
						y = i
					}
				}
				if y < 0 {
					t.Fatalf("%d columns: no %q:\n%s", cols, b.label, strings.Join(lines, "\n"))
				}
				m.Mouse(Mouse{X: b.from, Y: y, Press: true})
				want := map[fileOp]mode{opNewFile: modePrompt, opNewFolder: modePrompt, opMove: modeMove, opDelete: modePrompt, opMenu: modeMenu}[b.op]
				if m.mode != want {
					t.Errorf("%d columns: %q gave mode %v, want %v", cols, b.label, m.mode, want)
				}
			}
			if n := len(layoutOps(cols)); n != len(opButtons) {
				t.Errorf("%d columns: %d buttons of %d", cols, n, len(opButtons))
			}
		}
	}
	for _, b := range layoutOps(40) {
		if b.to-b.from != runewidth.StringWidth(b.label) {
			t.Errorf("%q is not as wide as its click", b.label)
		}
	}
}

// remoteKeys types into the ssh panel.
func remoteKeys(r *Remote, names ...string) {
	for _, n := range names {
		k := Key{Name: n}
		if len([]rune(n)) == 1 {
			k.Rune = []rune(n)[0]
		}
		r.Key(k)
	}
}

func remoteSelect(t *testing.T, r *Remote, name string) {
	t.Helper()
	for i, e := range r.far.shown {
		if e.Name == name {
			r.far.cursor = i
			return
		}
	}
	t.Fatalf("%s not in %v", name, r.shownNames())
}

func remoteScreen(r *Remote, cols, rows int) string {
	g := vt.NewGrid(cols, rows, 0)
	r.Draw(g)
	var lines []string
	for y := 0; y < rows; y++ {
		lines = append(lines, g.Line(y).Text())
	}
	return strings.Join(lines, "\n")
}

// TestTheSSHPanelMakesRenamesMovesAndDeletes: the same on the other
// machine, each shown as soon as it answers, a delete only with a yes. If
// it regresses, the owner is back to typing mv and rm in the terminal, or a
// stray key deletes something of a server's, where there is no trash.
func TestTheSSHPanelMakesRenamesMovesAndDeletes(t *testing.T) {
	fs := &memFS{dirs: map[string][]RemoteEntry{
		"/home/cf":     {{Name: "app", Dir: true}, {Name: "a.txt"}},
		"/home/cf/app": {},
	}}
	r := newTestRemote(fs)
	last := func() string {
		if len(fs.did) == 0 {
			return ""
		}
		return fs.did[len(fs.did)-1]
	}

	remoteKeys(r, "N", "q", "d", "enter") // the panel's keys are letters here
	if last() != "create /home/cf/qd" {
		t.Fatalf("did %q (%q)", fs.did, r.status)
	}
	if e, ok := r.far.selected(); !ok || e.Name != "qd" || !e.Dir {
		t.Errorf("the new folder should be under the cursor: %+v", e)
	}

	remoteSelect(t, r, "a.txt")
	remoteKeys(r, "R", "ctrl+u", "b", "enter")
	if last() != "move /home/cf/a.txt /home/cf/b" {
		t.Fatalf("did %q", fs.did)
	}

	remoteKeys(r, "M")
	if text := remoteScreen(r, 30, 14); !strings.Contains(text, "move where? b") || !strings.Contains(text, "move here") {
		t.Errorf("choosing where:\n%s", text)
	}
	remoteKeys(r, "s") // where it is
	if r.moving == "" || !r.alert {
		t.Errorf("a move to its own folder said %q", r.status)
	}
	remoteSelect(t, r, "app")
	if text := remoteScreen(r, 30, 14); !strings.Contains(text, "move to app/") {
		t.Errorf("the button says where:\n%s", text)
	}
	r.Mouse(Mouse{X: 3, Y: 13, Press: true})
	if last() != "move /home/cf/b /home/cf/app/b" {
		t.Fatalf("did %q (%q)", fs.did, r.status)
	}
	if strings.Contains(strings.Join(r.shownNames(), " "), " b") {
		t.Errorf("b is still listed where it was: %v", r.shownNames())
	}

	// A folder is not put inside itself.
	remoteSelect(t, r, "app")
	remoteKeys(r, "M", "s")
	if last() != "move /home/cf/b /home/cf/app/b" || !strings.Contains(r.status, "inside itself") {
		t.Errorf("did %q, said %q", fs.did, r.status)
	}
	remoteKeys(r, "esc")

	did := len(fs.did)
	remoteKeys(r, "D", "enter")
	remoteKeys(r, "D", "esc")
	if len(fs.did) != did {
		t.Fatalf("deleted without a yes: %q", fs.did)
	}
	remoteKeys(r, "D")
	if text := strings.Join(strings.Fields(remoteScreen(r, 26, 14)), " "); !strings.Contains(text, "from box for good? type yes") {
		t.Errorf("the whole question, with the machine, in a narrow panel: %s", text)
	}
	remoteKeys(r, "y", "e", "s", "enter")
	if last() != "remove /home/cf/app" {
		t.Errorf("did %q", fs.did)
	}

	// On ".." there is nothing to delete.
	r.far.cursor = 0
	did = len(fs.did)
	remoteKeys(r, "D", "y", "e", "s", "enter")
	if len(fs.did) != did || r.question != nil {
		t.Errorf("the folder above was up for deletion: %q", fs.did[did:])
	}
}

// TestTheSSHPanelsButtonsAndMenu: each button under the list is there in a
// narrow column and does what it says, and a right-click is the menu of the
// entry under it.
func TestTheSSHPanelsButtonsAndMenu(t *testing.T) {
	for _, cols := range []int{24, 30, 44} {
		for _, b := range layoutOps(cols) {
			r := newTestRemote(&memFS{dirs: map[string][]RemoteEntry{"/home/cf": {{Name: "a.txt"}}}})
			remoteSelect(t, r, "a.txt")
			if text := remoteScreen(r, cols, 14); !strings.Contains(text, strings.TrimRight(b.label, " ")) {
				t.Fatalf("%d columns: no %q:\n%s", cols, b.label, text)
			}
			r.Mouse(Mouse{X: b.from, Y: 12, Press: true})
			ok := r.question != nil
			switch b.op {
			case opMove:
				ok = r.moving == "/home/cf/a.txt"
			case opMenu:
				ok = r.menu != nil
			}
			if !ok {
				t.Errorf("%d columns: %q did nothing", cols, b.label)
			}
		}
	}
	r := newTestRemote(&memFS{dirs: map[string][]RemoteEntry{"/home/cf": {{Name: "a.txt"}}}})
	remoteScreen(r, 30, 14)
	r.Mouse(Mouse{X: 4, Y: 3, Button: 2, Press: true})
	text := remoteScreen(r, 30, 14)
	if !strings.HasPrefix(text, " a.txt") || !strings.Contains(text, "Rename…") || !strings.Contains(text, "Delete") {
		t.Fatalf("the menu:\n%s", text)
	}
	for y, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "Rename…") {
			r.Mouse(Mouse{X: 4, Y: y, Press: true})
		}
	}
	if r.question == nil || r.question.text != "a.txt" {
		t.Error("a click on Rename… should ask the new name")
	}
}

// TestAFileMovedThereWhileEditedIsSavedWhereItWent: the next save of a file
// open in an editor goes to its new path, and one of a file deleted is said
// not to have gone, with where the text is. If it regresses, saves fail, or
// are lost without a word.
func TestAFileMovedThereWhileEditedIsSavedWhereItWent(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	fs := &memFS{
		dirs:  map[string][]RemoteEntry{"/home/cf": {{Name: "app", Dir: true}}, "/home/cf/app": {{Name: "a.conf"}}},
		files: map[string][]byte{"/home/cf/app/a.conf": []byte("one")},
	}
	r := newTestRemote(fs)
	var local string
	r.EditWith(func(l string) error { local = l; return nil })
	r.open("/home/cf/app")
	remoteSelect(t, r, "a.conf")
	remoteKeys(r, "e", "R", "ctrl+u", "b", "enter")
	touch(t, local, "two")
	r.checkEdits()
	if got := string(fs.files["/home/cf/app/b"]); got != "two" {
		t.Errorf("the save did not follow the file: %q, %v", got, r.status)
	}
	remoteSelect(t, r, "b")
	remoteKeys(r, "D", "y", "e", "s", "enter")
	touch(t, local, "three")
	r.checkEdits()
	if _, back := fs.files["/home/cf/app/b"]; back || !strings.Contains(r.status, local) {
		t.Errorf("a deleted file: back %v, said %q", back, r.status)
	}
}
