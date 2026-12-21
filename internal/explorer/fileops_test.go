//go:build unix

package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// TestTheTreesToolsAreAllThereAndDoWhatTheySay: the tools — new file, new
// folder, refresh, collapse all and the menu — are all drawn at any width a
// panel has, at the right of the project's name with icons on and at the
// bottom without, and a click on each does what it says; move and delete
// are not among them. If it regresses, making a file is back behind a
// right-click nobody finds, or delete is one slip of the mouse away.
func TestTheTreesToolsAreAllThereAndDoWhatTheySay(t *testing.T) {
	for _, cols := range []int{24, 30, 40, 60} {
		for _, icons := range []string{"", IconsNerd, IconsEmoji} {
			for _, spec := range tools {
				m := New(repo(t), nil)
				m.Configure(Settings{Icons: icons})
				selectNode(t, m, "src")
				m.tree.Toggle(m.selectedNode(), m.git)
				m.layout()
				_ = screen(m, cols, 16)
				placed := m.toolsPlaced
				if len(placed) != len(tools) {
					t.Fatalf("%d columns, icons %q: %d tools of %d", cols, icons, len(placed), len(tools))
				}
				var at placedTool
				for _, p := range placed {
					if p.spec.tool == spec.tool {
						at = p
					}
				}
				// A pointer resting on it says what it does.
				m.Mouse(Mouse{X: at.from + 1, Y: m.toolsRow, Drag: true, Button: 3})
				if !strings.Contains(screen(m, cols, 16), spec.tip[:8]) {
					t.Errorf("%d columns, icons %q: no tip %q:\n%s", cols, icons, spec.tip, screen(m, cols, 16))
				}
				m.Mouse(Mouse{X: at.from + 1, Y: m.toolsRow, Press: true})
				switch spec.tool {
				case toolNewFile, toolNewFolder:
					if m.mode != modePrompt || !m.prompt.inline.on || m.prompt.inline.folder != (spec.tool == toolNewFolder) {
						t.Errorf("%d columns: %v gave mode %v, inline %+v", cols, spec.tool, m.mode, m.prompt.inline)
					}
				case toolRefresh:
					if m.mode != modeList || m.message == "" {
						t.Errorf("%d columns: refresh said %q", cols, m.message)
					}
				case toolCollapse:
					for _, n := range m.fileRows {
						if n.Expanded {
							t.Errorf("%d columns: %s still open after collapse all", cols, n.Rel)
						}
					}
				case toolMenu:
					if m.mode != modeMenu {
						t.Errorf("%d columns: the menu gave mode %v", cols, m.mode)
					}
				}
			}
		}
	}
}

// TestANewNameIsTypedInTheTree: a new file's name is typed on a row of its
// own under the folder it goes in, opened for it, with the cursor there; a
// rename is typed over the entry's own row, F2 as in VS Code. If it
// regresses, the name is asked on the bottom line, away from where the eye
// is.
func TestANewNameIsTypedInTheTree(t *testing.T) {
	dir := repo(t)
	m := New(dir, nil)
	selectNode(t, m, "src")
	m.runTool(toolNewFile)
	for _, r := range "made.go" {
		m.Key(Key{Name: string(r), Rune: r})
	}
	lines := strings.Split(screen(m, 40, 16), "\n")
	src, typed := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "src") && src < 0 {
			src = i
		}
		if strings.Contains(l, "made.go") {
			typed = i
		}
	}
	if typed != src+1 || !strings.HasPrefix(lines[typed], "    made.go") {
		t.Fatalf("the name is not typed under src:\n%s", strings.Join(lines, "\n"))
	}
	if x, y, visible := m.Draw(vt.NewGrid(40, 16, 0)); !visible || y != typed || x != 4+len("made.go") {
		t.Errorf("the cursor is at %d,%d (%v), want the end of the name on row %d", x, y, visible, typed)
	}
	m.Key(Key{Name: "enter"})
	if _, err := os.Stat(filepath.Join(dir, "src", "made.go")); err != nil {
		t.Fatalf("not made: %v", err)
	}

	selectNode(t, m, "kept.txt")
	m.Key(Key{Name: "f2"})
	if m.mode != modePrompt || m.prompt.inline.node == nil || m.prompt.text != "kept.txt" {
		t.Fatalf("F2 does not rename in the tree: mode %v, %+v", m.mode, m.prompt)
	}
	for range "txt" {
		m.Key(Key{Name: "backspace"})
	}
	for _, r := range "md" {
		m.Key(Key{Name: string(r), Rune: r})
	}
	// The tree, not the bottom line, which says what is being renamed.
	lines = strings.Split(screen(m, 40, 16), "\n")
	if tree := strings.Join(lines[:15], "\n"); !strings.Contains(tree, "kept.md") || strings.Contains(tree, "kept.txt") {
		t.Errorf("the new name is not typed over the old:\n%s", strings.Join(lines, "\n"))
	}
	m.Key(Key{Name: "enter"})
	if _, err := os.Stat(filepath.Join(dir, "kept.md")); err != nil {
		t.Errorf("not renamed: %v", err)
	}
}

// TestDroppingAnEntryOnAFolderMovesItAfterAsking: a drag from a file that
// ends on a folder asks, and enter moves the file there; esc leaves it. A
// drag that ends on a file still copies the paths. If it regresses, a drag
// cannot move, or moves without asking.
func TestDroppingAnEntryOnAFolderMovesItAfterAsking(t *testing.T) {
	dir := repo(t)
	m := New(dir, nil)
	_ = screen(m, 40, 16)
	row := func(name string) int {
		for i, n := range m.fileRows {
			if n.Name == name {
				return i - m.scroll[ViewFiles] + 2
			}
		}
		t.Fatalf("no %s", name)
		return -1
	}
	drag := func(from, to string) {
		m.Mouse(Mouse{X: 4, Y: row(from), Press: true})
		m.Mouse(Mouse{X: 4, Y: row(to), Drag: true})
		if hint, ok := m.dragHint(); !ok || hint == "" {
			t.Errorf("no hint while dragging %s to %s", from, to)
		}
		m.Mouse(Mouse{X: 4, Y: row(to), Release: true})
	}
	drag("kept.txt", "src")
	if m.mode != modePrompt || !strings.Contains(m.prompt.label, "src") {
		t.Fatalf("no question on the drop: mode %v, %q", m.mode, m.prompt.label)
	}
	m.Key(Key{Name: "esc"})
	if _, err := os.Stat(filepath.Join(dir, "kept.txt")); err != nil {
		t.Fatalf("esc moved it: %v", err)
	}
	drag("kept.txt", "src")
	m.Key(Key{Name: "enter"})
	if _, err := os.Stat(filepath.Join(dir, "src", "kept.txt")); err != nil {
		t.Errorf("enter did not move it: %v", err)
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
