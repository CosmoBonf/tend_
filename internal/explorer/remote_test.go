//go:build unix

package explorer

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/auth-com-br/tend/internal/vt"
)

// fakeSSH puts an ssh on the PATH that runs the command it is given here,
// as sshd's login shell would on the far side: the quoting of the scripts
// and their arguments is what is tested, through a real sh.
func fakeSSH(t *testing.T) *SSH {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return &SSH{Args: []string{"--", "box"}}
}

// TestTheOtherMachinesFolderIsListedHiddenEntriesAndAll: the panel of an
// ssh connection lists everything in a folder — the hidden entries the
// owner asked for, names with spaces, quotes and newlines, a link to a
// folder as a folder. If it regresses, .env and .ssh go missing, or a name
// ls would have mangled shows as two.
func TestTheOtherMachinesFolderIsListedHiddenEntriesAndAll(t *testing.T) {
	s := fakeSSH(t)
	dir := filepath.Join(t.TempDir(), "it's here")
	for _, d := range []string{dir, filepath.Join(dir, ".config"), filepath.Join(dir, "src")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".env", "a b.txt", "new\nline", "..odd"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("src", filepath.Join(dir, "to-src")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}

	entries, err := s.List(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		kind := "f"
		switch {
		case e.Dir:
			kind = "d"
		case e.Link:
			kind = "l"
		}
		got = append(got, kind+":"+e.Name)
	}
	sort.Strings(got)
	want := []string{"d:.config", "d:src", "d:to-src", "f:..odd", "f:.env", "f:a b.txt", "f:new\nline", "l:dangling"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("listed %q, want %q", got, want)
	}

	if _, err := s.List(context.Background(), filepath.Join(dir, "missing")); err == nil {
		t.Error("a folder that is not there was listed without a word")
	}
}

// TestADownloadNeverReplacesAFileAndAFolderComesWhole: a file downloaded
// twice is kept twice, the second as "name (2).ext", and a folder arrives
// with what is in it, hidden files and subfolders too. If it regresses, a
// download overwrites the one before it, or a folder comes empty.
func TestADownloadNeverReplacesAFileAndAFolderComesWhole(t *testing.T) {
	s := fakeSSH(t)
	far, here := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(far, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(far, "project")
	if err := os.MkdirAll(filepath.Join(project, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".env": "SECRET=1", "sub/main.go": "package main"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	first, err := s.Fetch(ctx, filepath.Join(far, "notes.txt"), false, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Fetch(ctx, filepath.Join(far, "notes.txt"), false, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(first) != "notes.txt" || filepath.Base(second) != "notes (2).txt" {
		t.Errorf("saved as %q and %q", first, second)
	}
	if data, _ := os.ReadFile(second); string(data) != "hello" {
		t.Errorf("the file came as %q", data)
	}

	folder, err := s.Fetch(ctx, project, true, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".env": "SECRET=1", "sub/main.go": "package main"} {
		if data, err := os.ReadFile(filepath.Join(folder, name)); err != nil || string(data) != text {
			t.Errorf("%s in the folder: %q, %v", name, data, err)
		}
	}

	if _, err := s.Fetch(ctx, filepath.Join(far, "gone.txt"), false, here, nil); err == nil {
		t.Error("a file that is not there was downloaded")
	}
	leftovers, _ := filepath.Glob(filepath.Join(here, "*.part"))
	if _, err := os.Stat(filepath.Join(here, "gone.txt")); err == nil || len(leftovers) > 0 {
		t.Errorf("a failed download left something behind: %v", leftovers)
	}
}

// TestAFolderFromTheOtherMachineCannotWriteOutsideItself: a tar whose
// entry climbs out with ../ is refused, not followed. If it regresses, a
// machine one logs into can write anywhere in one's home by being
// downloaded from.
func TestAFolderFromTheOtherMachineCannotWriteOutsideItself(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range []string{"project/", "project/../../evil"} {
		h := &tar.Header{Name: name, Mode: 0o644, Typeflag: tar.TypeReg}
		if strings.HasSuffix(name, "/") {
			h.Typeflag = tar.TypeDir
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	into := filepath.Join(t.TempDir(), "out", "project")
	if err := os.MkdirAll(filepath.Dir(into), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := untar(&buf, into, "project"); err == nil {
		t.Error("an entry outside the folder was unpacked")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(into), "..", "evil")); err == nil {
		t.Error("evil was written")
	}
}

// memFS is a machine in memory, answering at once.
type memFS struct {
	dirs    map[string][]RemoteEntry
	fetched []string
	sent    []string
	listed  []string
	// files are the files' bytes, for editing.
	files map[string][]byte
	// did is what was made, moved and removed.
	did []string
}

func (m *memFS) ReadFile(_ context.Context, remote string, limit int64) ([]byte, error) {
	data, ok := m.files[remote]
	if !ok {
		return nil, errors.New("not a file")
	}
	if int64(len(data)) > limit {
		return nil, errors.New("too big to edit here")
	}
	return append([]byte(nil), data...), nil
}

func (m *memFS) WriteFile(_ context.Context, remote string, data, was []byte) error {
	if !bytes.Equal(m.files[remote], was) {
		return ErrChangedThere
	}
	m.files[remote] = append([]byte(nil), data...)
	return nil
}

func (m *memFS) Home(context.Context) (string, error) { return "/home/cf", nil }

func (m *memFS) List(_ context.Context, dir string) ([]RemoteEntry, error) {
	m.listed = append(m.listed, dir)
	e, ok := m.dirs[dir]
	if !ok {
		return nil, errors.New("Permission denied")
	}
	return e, nil
}

func (m *memFS) Fetch(_ context.Context, remote string, dir bool, dest string, p Progress) (string, error) {
	m.fetched = append(m.fetched, remote)
	if p != nil {
		p(50, 100)
	}
	return filepath.Join(dest, filepath.Base(remote)), nil
}

func (m *memFS) Put(_ context.Context, local string, dir bool, dest string, _ Progress) (string, error) {
	kind := "file"
	if dir {
		kind = "dir"
	}
	m.sent = append(m.sent, kind+":"+local+"→"+dest)
	return filepath.Base(local), nil
}

func (m *memFS) Create(_ context.Context, remote string, dir bool) error {
	m.did = append(m.did, "create "+remote)
	in := path.Dir(remote)
	m.dirs[in] = append(m.dirs[in], RemoteEntry{Name: path.Base(remote), Dir: dir})
	return nil
}

func (m *memFS) Move(_ context.Context, from, to string) error {
	m.did = append(m.did, "move "+from+" "+to)
	e := m.take(from)
	e.Name = path.Base(to)
	m.dirs[path.Dir(to)] = append(m.dirs[path.Dir(to)], e)
	if data, ok := m.files[from]; ok {
		delete(m.files, from)
		m.files[to] = data
	}
	return nil
}

func (m *memFS) Remove(_ context.Context, remote string) error {
	m.did = append(m.did, "remove "+remote)
	m.take(remote)
	delete(m.files, remote)
	return nil
}

// take is an entry of its folder, out of it.
func (m *memFS) take(remote string) RemoteEntry {
	in := path.Dir(remote)
	for i, e := range m.dirs[in] {
		if e.Name == path.Base(remote) {
			m.dirs[in] = append(append([]RemoteEntry{}, m.dirs[in][:i]...), m.dirs[in][i+1:]...)
			return e
		}
	}
	return RemoteEntry{}
}

// newTestRemote is a browser whose work for the other machine runs at
// once, in the caller.
func newTestRemote(fs RemoteFS) *Remote {
	r := newRemote(fs, "box", "/tmp/dl")
	r.cols, r.rows = 40, 20
	r.async = func(work func() func(*Remote)) { work()(r) }
	r.home()
	return r
}

// queuedRemote is a browser whose work waits until settle runs it: the
// other machine slow to answer, as over a VPN.
func queuedRemote(fs RemoteFS) (*Remote, func()) {
	r := newRemote(fs, "box", "/tmp/dl")
	r.cols, r.rows = 40, 20
	var queue []func() func(*Remote)
	r.async = func(work func() func(*Remote)) { queue = append(queue, work) }
	settle := func() {
		for len(queue) > 0 {
			work := queue[0]
			queue = queue[1:]
			work()(r)
		}
	}
	r.home()
	settle()
	return r, settle
}

func (r *Remote) shownNames() []string {
	var names []string
	for _, e := range r.far.shown {
		names = append(names, e.Name)
	}
	return names
}

// TestTheRemoteBrowserWalksFoldersAndDownloadsWhatIsPicked: it opens in
// the folder the connection logs in to, folders first and the hidden ones
// with them; enter goes into a folder and downloads a file; ".." comes back
// to the folder left, with the cursor on it; a folder that cannot be read
// is said and the list stays. If it regresses, the panel shows nothing of
// the machine, or downloads the wrong file.
func TestTheRemoteBrowserWalksFoldersAndDownloadsWhatIsPicked(t *testing.T) {
	fs := &memFS{dirs: map[string][]RemoteEntry{
		"/home/cf": {
			{Name: "zeta.txt"}, {Name: "Alpha", Dir: true}, {Name: ".ssh", Dir: true},
			{Name: ".bashrc"}, {Name: "root-only", Dir: true},
		},
		"/home/cf/Alpha": {{Name: "report.pdf"}},
		"/home":          {{Name: "cf", Dir: true}},
	}}
	r := newTestRemote(fs)
	if r.far.path != "/home/cf" {
		t.Fatalf("opened in %q", r.far.path)
	}
	if got := strings.Join(r.shownNames(), " "); got != ".. .ssh Alpha root-only .bashrc zeta.txt" {
		t.Errorf("listed %q", got)
	}

	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "enter"})
	if r.far.path != "/home/cf/Alpha" {
		t.Fatalf("enter on Alpha went to %q", r.far.path)
	}
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "enter"})
	if len(fs.fetched) != 1 || fs.fetched[0] != "/home/cf/Alpha/report.pdf" {
		t.Errorf("downloaded %q", fs.fetched)
	}
	if !strings.Contains(r.status, "saved") {
		t.Errorf("the download was not said: %q", r.status)
	}

	r.Key(Key{Name: "backspace"})
	if r.far.path != "/home/cf" || r.far.shown[r.far.cursor].Name != "Alpha" {
		t.Errorf("back in %q on %q", r.far.path, r.far.shown[r.far.cursor].Name)
	}

	r.Key(Key{Name: "down"}) // root-only
	r.Key(Key{Name: "enter"})
	if r.far.path != "/home/cf" || !r.alert || !strings.Contains(r.status, "Permission denied") {
		t.Errorf("a folder that cannot be read: in %q, %q", r.far.path, r.status)
	}

	r.Key(Key{Name: "."})
	if got := strings.Join(r.shownNames(), " "); got != ".. Alpha root-only zeta.txt" {
		t.Errorf("with the hidden ones put away: %q", got)
	}
}

// TestTheDownloadButtonAndADoubleClickDownload: the mouse does what the
// keys do — the bottom line's download button fetches the entry picked,
// a double click opens a folder. If it regresses, the owner, who works
// with the mouse, has no way to download.
func TestTheDownloadButtonAndADoubleClickDownload(t *testing.T) {
	fs := &memFS{dirs: map[string][]RemoteEntry{
		"/home/cf":      {{Name: "logs", Dir: true}, {Name: "db.sql"}},
		"/home/cf/logs": {},
	}}
	r := newTestRemote(fs)
	g := vt.NewGrid(40, 12, 0)
	r.Draw(g)
	// Rows from 2: "..", logs, db.sql.
	r.Mouse(Mouse{X: 3, Y: 4, Press: true})
	r.Draw(g)
	if r.far.shown[r.far.cursor].Name != "db.sql" {
		t.Fatalf("a click picked %q", r.far.shown[r.far.cursor].Name)
	}
	bottom := g.Line(11).Text()
	if !strings.Contains(bottom, "download") {
		t.Fatalf("no download button: %q", bottom)
	}
	// In columns, not bytes: the arrow before it is three bytes wide.
	x := utf8.RuneCountInString(bottom[:strings.Index(bottom, "download")])
	r.Mouse(Mouse{X: x, Y: 11, Press: true})
	if len(fs.fetched) != 1 || fs.fetched[0] != "/home/cf/db.sql" {
		t.Errorf("the button downloaded %q", fs.fetched)
	}

	r.Mouse(Mouse{X: 3, Y: 3, Press: true})
	r.Mouse(Mouse{X: 3, Y: 3, Press: true})
	if r.far.path != "/home/cf/logs" {
		t.Errorf("a double click on logs went to %q", r.far.path)
	}
}

// TestANarrowPanelKeepsTheSendButton: in a column as narrow as the ide
// layout's, download, send and edit are all there to click, as signs where
// the words do not fit. If it regresses, send is the one dropped, and a
// machine's panel looks as if it could only download.
func TestANarrowPanelKeepsTheSendButton(t *testing.T) {
	for _, cols := range []int{16, 22, 25, 26, 28, 30, 31, 40, 80} {
		fs := &memFS{dirs: map[string][]RemoteEntry{"/home/cf": {{Name: "db.sql"}}}}
		r := newTestRemote(fs)
		r.EditWith(func(string) error { return nil })
		g := vt.NewGrid(cols, 12, 0)
		r.Draw(g)
		bottom := g.Line(11).Text()
		for _, sign := range []string{"⇣", "⇡", "✎"} {
			if !strings.Contains(bottom, sign) {
				t.Errorf("%d columns: no %s in %q", cols, sign, bottom)
			}
		}
		before, _, _ := strings.Cut(bottom, "⇡")
		r.Mouse(Mouse{X: utf8.RuneCountInString(before), Y: 11, Press: true})
		if r.near == nil {
			t.Errorf("%d columns: the send button did not open this machine's folders", cols)
		}
	}
}

// TestTheDownloadsFolderIsTheDesktopsOwn: the folder xdg-user-dirs names
// for downloads, which a system in another language may call otherwise.
func TestTheDownloadsFolderIsTheDesktopsOwn(t *testing.T) {
	data := "# comment\nXDG_DESKTOP_DIR=\"$HOME/Área de Trabalho\"\nXDG_DOWNLOAD_DIR=\"$HOME/Transferências\"\n"
	if got := userDirsDownload(data, "/home/cf"); got != "/home/cf/Transferências" {
		t.Errorf("got %q", got)
	}
	if got := userDirsDownload("XDG_MUSIC_DIR=\"$HOME/Music\"\n", "/home/cf"); got != "" {
		t.Errorf("got %q with no downloads folder named", got)
	}
}

// TestAFileOrAFolderIsSentToTheOtherMachineWithoutReplacingAnything: a
// file sent twice is there twice, the second as "name (2).ext"; a folder
// arrives with its hidden files and subfolders, and a second one beside
// it as "name (2)". If it regresses, sending replaces what was on the
// other machine, or a folder arrives empty.
func TestAFileOrAFolderIsSentToTheOtherMachineWithoutReplacingAnything(t *testing.T) {
	s := fakeSSH(t)
	here, far := t.TempDir(), t.TempDir()
	file := filepath.Join(here, "notes.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(here, "my project")
	if err := os.MkdirAll(filepath.Join(project, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{".env": "SECRET=1", "sub/main.go": "package main"}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	for _, want := range []string{"notes.txt", "notes (2).txt"} {
		got, err := s.Put(ctx, file, false, far, nil)
		if err != nil || got != want {
			t.Fatalf("sent as %q, %v; want %q", got, err, want)
		}
		if data, _ := os.ReadFile(filepath.Join(far, want)); string(data) != "hello" {
			t.Errorf("%s came as %q", want, data)
		}
	}
	for _, want := range []string{"my project", "my project (2)"} {
		got, err := s.Put(ctx, project, true, far, nil)
		if err != nil || got != want {
			t.Fatalf("sent as %q, %v; want %q", got, err, want)
		}
		for name, text := range files {
			if data, err := os.ReadFile(filepath.Join(far, want, name)); err != nil || string(data) != text {
				t.Errorf("%s/%s: %q, %v", want, name, data, err)
			}
		}
	}
	if _, err := s.Put(ctx, file, false, filepath.Join(far, "missing"), nil); err == nil {
		t.Error("sent into a folder that is not there")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(far, "*.part")); len(leftovers) > 0 {
		t.Errorf("left behind: %v", leftovers)
	}
}

// TestAFileDroppedOnThePanelIsSentWhereverTheTerminalQuotesIt: a drop is
// the path pasted, and terminals write it differently — as it is, in
// single quotes, with backslashes, as a file:// address, several at once.
// If it regresses, a drop from one terminal or another sends nothing.
func TestAFileDroppedOnThePanelIsSentWhereverTheTerminalQuotesIt(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a b.txt"), filepath.Join(dir, "it's.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		text string
		want []string
	}{
		{a, []string{a}},
		{"'" + a + "' ", []string{a}},
		{strings.ReplaceAll(a, " ", `\ `), []string{a}},
		{"file://" + strings.ReplaceAll(a, " ", "%20") + "\r\n", []string{a}},
		{"'" + a + "' '" + strings.ReplaceAll(b, "'", `'\''`) + "'", []string{a, b}},
		{"just some text", nil},
		{filepath.Join(dir, "gone.txt"), nil},
	} {
		if got := droppedPaths(c.text); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: got %q, want %q", c.text, got, c.want)
		}
	}

	events, rest := Parse([]byte("\x1b[200~'" + a + "' q\x1b[201~j"))
	if len(rest) != 0 || len(events) != 2 {
		t.Fatalf("events %#v, rest %q", events, rest)
	}
	if p, ok := events[0].(Paste); !ok || !strings.Contains(p.Text, "a b.txt") {
		t.Errorf("the paste came as %#v", events[0])
	}
	if _, rest := Parse([]byte("\x1b[200~/half")); string(rest) != "\x1b[200~/half" {
		t.Errorf("a paste not over yet was not waited for: %q", rest)
	}

	fs := &memFS{dirs: map[string][]RemoteEntry{"/home/cf": {}}}
	r := newTestRemote(fs)
	r.Paste("'" + a + "'")
	if len(fs.sent) != 0 || r.sending == nil {
		t.Fatalf("a drop sent at once, before its folder was chosen: %q", fs.sent)
	}
	r.Key(Key{Name: "s"})
	if len(fs.sent) != 1 || fs.sent[0] != "file:"+a+"→/home/cf" {
		t.Errorf("a drop sent %q", fs.sent)
	}
	if r.Quit() {
		t.Error("a q in a drop closed the panel")
	}
}

// TestSendPicksAFileOrAFolderOfThisMachine: ⇡ send lists this machine's
// folders, hidden ones too; enter goes into a folder and sends a file,
// "s" sends the folder under the cursor whole, and esc goes back to the
// other machine's without sending. If it regresses, there is no way to
// send without a terminal.
func TestSendPicksAFileOrAFolderOfThisMachine(t *testing.T) {
	here := t.TempDir()
	for _, d := range []string{"docs", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(here, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(here, "docs", "plan.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fs := &memFS{dirs: map[string][]RemoteEntry{"/srv": {}}}
	r := newTestRemote(fs)
	r.far.set("/srv", nil, true)
	r.nearHome = here

	r.Key(Key{Name: "u"})
	if r.near == nil || r.near.path != here {
		t.Fatalf("send did not list this machine's %s", here)
	}
	var names []string
	for _, e := range r.near.shown {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, " "); got != ".. .hidden docs" {
		t.Errorf("listed %q", got)
	}
	r.Key(Key{Name: "esc"})
	if r.near != nil || len(fs.sent) != 0 {
		t.Fatalf("esc: picking %v, sent %q", r.near != nil, fs.sent)
	}

	r.Key(Key{Name: "u"})
	r.Key(Key{Name: "G"}) // docs
	r.Key(Key{Name: "s"}) // next: where
	if r.near != nil || r.sending == nil {
		t.Fatal("what to send was picked and where was not asked")
	}
	r.Key(Key{Name: "s"}) // here
	r.Key(Key{Name: "u"}) // again, from where it was left
	r.Key(Key{Name: "G"})
	r.Key(Key{Name: "enter"})
	r.Key(Key{Name: "G"}) // plan.md
	r.Key(Key{Name: "enter"})
	r.Key(Key{Name: "s"})
	want := []string{"dir:" + filepath.Join(here, "docs") + "→/srv", "file:" + filepath.Join(here, "docs", "plan.md") + "→/srv"}
	if strings.Join(fs.sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", fs.sent, want)
	}
	if r.near != nil {
		t.Error("still picking after sending")
	}
}

// TestWhatIsSentGoesToTheFolderChosen: after picking what to send, the
// other machine's folders are up to choose where; the button says the
// folder it will go to — the one the cursor is on, or the one shown — and
// files there are no place to send to. Esc sends nothing. If it regresses,
// a send lands wherever the panel happened to be, as the owner found.
func TestWhatIsSentGoesToTheFolderChosen(t *testing.T) {
	here := t.TempDir()
	file := filepath.Join(here, "report.pdf")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fs := &memFS{dirs: map[string][]RemoteEntry{
		"/home/cf":         {{Name: "uploads", Dir: true}, {Name: "notes.txt"}},
		"/home/cf/uploads": {},
	}}
	r := newTestRemote(fs)
	g := vt.NewGrid(40, 20, 0)

	r.Paste(file)
	r.Draw(g)
	if !strings.Contains(g.Line(0).Text(), "report.pdf → where") {
		t.Errorf("the heading does not ask where: %q", g.Line(0).Text())
	}
	r.Key(Key{Name: "down"}) // uploads
	r.Draw(g)
	if !strings.Contains(g.Line(19).Text(), "send to uploads/") {
		t.Errorf("the button does not name the folder: %q", g.Line(19).Text())
	}
	r.Key(Key{Name: "down"}) // notes.txt
	r.Key(Key{Name: "enter"})
	if len(fs.fetched) != 0 || r.sending == nil {
		t.Fatal("enter on a file while choosing where downloaded it")
	}
	r.Draw(g)
	if !strings.Contains(g.Line(19).Text(), "send to here") {
		t.Errorf("on a file, the button should send to the folder shown: %q", g.Line(19).Text())
	}
	r.Key(Key{Name: "up"})
	bottom := g.Line(19).Text()
	r.Draw(g)
	bottom = g.Line(19).Text()
	x := utf8.RuneCountInString(bottom[:strings.Index(bottom, "send to")])
	r.Mouse(Mouse{X: x, Y: 19, Press: true})
	if len(fs.sent) != 1 || fs.sent[0] != "file:"+file+"→/home/cf/uploads" {
		t.Errorf("sent %q", fs.sent)
	}

	r.Paste(file)
	r.Key(Key{Name: "esc"})
	if len(fs.sent) != 1 || r.sending != nil {
		t.Errorf("esc: sent %q, still choosing %v", fs.sent, r.sending != nil)
	}
}

// TestEachCopyIsListedWithHowFarItIs: a download or a send going on is
// listed with a bar and its percentage, never 100% before it is over; then
// ✓, or ✗ with why. If it regresses, a large file goes with no word of how
// far it is, which is what the owner asked for.
func TestEachCopyIsListedWithHowFarItIs(t *testing.T) {
	fs := &memFS{dirs: map[string][]RemoteEntry{"/home/cf": {{Name: "big.iso"}, {Name: "gone.bin"}}}}
	r, settle := queuedRemote(fs)
	g := vt.NewGrid(40, 20, 0)

	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "d"})
	r.transfers[0].done.Store(42)
	r.transfers[0].total.Store(100)
	r.Draw(g)
	row := g.Line(16).Text()
	if !strings.Contains(row, "⇣ big.iso") || !strings.Contains(row, "42%") || !strings.Contains(row, "█") {
		t.Errorf("a download going on: %q", row)
	}
	r.transfers[0].done.Store(100)
	r.Draw(g)
	if row := g.Line(16).Text(); strings.Contains(row, "100%") {
		t.Errorf("100%% before it was over: %q", row)
	}
	settle()
	r.Draw(g)
	if row := g.Line(16).Text(); !strings.Contains(row, "✓ big.iso") {
		t.Errorf("a download that is over: %q", row)
	}

	failing := &failFS{memFS: fs}
	r.fs = failing
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "d"})
	settle()
	r.Draw(g)
	if row := g.Line(16).Text(); !strings.Contains(row, "✗ gone.bin") || !strings.Contains(row, "No such file") {
		t.Errorf("a download that failed: %q", row)
	}
	if r.Running() {
		t.Error("still running after both came back")
	}
}

type failFS struct{ *memFS }

func (f *failFS) Fetch(context.Context, string, bool, string, Progress) (string, error) {
	return "", errors.New("No such file")
}

// TestTheBrowserNeverWaitsForTheOtherMachine: a folder opened while the
// last one is still being read opens; one seen before shows at once, with
// no "reading", while it is read again behind; the folder the cursor rests
// on is read before it is opened. If it regresses, clicks are dropped
// while the other machine answers, and every folder waits a round trip —
// the slowness the owner felt over the VPN.
func TestTheBrowserNeverWaitsForTheOtherMachine(t *testing.T) {
	fs := &memFS{dirs: map[string][]RemoteEntry{
		"/home/cf":   {{Name: "a", Dir: true}, {Name: "b", Dir: true}},
		"/home/cf/a": {{Name: "in-a"}},
		"/home/cf/b": {{Name: "in-b"}},
	}}
	r, settle := queuedRemote(fs)
	if r.far.path != "/home/cf" {
		t.Fatalf("in %q", r.far.path)
	}
	// The cursor rests on a: read before it is asked for.
	r.Key(Key{Name: "down"})
	settle()
	if _, ok := r.cache["/home/cf/a"]; !ok {
		t.Errorf("the folder under the cursor was not read ahead: %q", fs.listed)
	}
	r.Key(Key{Name: "enter"})
	if r.far.path != "/home/cf/a" || r.loading {
		t.Errorf("a, read ahead, did not show at once: in %q, loading %v", r.far.path, r.loading)
	}
	settle()

	// Up, and into b, before the other machine has answered either.
	r.Key(Key{Name: "backspace"})
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "enter"})
	settle()
	if r.far.path != "/home/cf/b" {
		t.Errorf("a folder opened while another was being read went to %q", r.far.path)
	}
}

// TestACopyCutShortIsNeverTakenForAWholeOne: the far side keeps a file
// sent only when every byte said came; ssh cut off ends cat's input as if
// the file were over. If it regresses, a send interrupted leaves a short
// file on the other machine under the real name.
func TestACopyCutShortIsNeverTakenForAWholeOne(t *testing.T) {
	s := fakeSSH(t)
	far := t.TempDir()
	cmd := s.command(context.Background(), putFileScript, far, "half.bin", "1000")
	cmd.Stdin = strings.NewReader("only this much")
	if err := cmd.Run(); err == nil {
		t.Error("a file short of its size was kept")
	}
	if entries, _ := os.ReadDir(far); len(entries) != 0 {
		t.Errorf("left on the other machine: %v", entries)
	}
}

// TestProgressIsToldUpToTheWhole: the copy tells how far it is as it
// goes, up to the size the far side gave, both ways.
func TestProgressIsToldUpToTheWhole(t *testing.T) {
	s := fakeSSH(t)
	far, here := t.TempDir(), t.TempDir()
	data := strings.Repeat("x", 300_000)
	if err := os.WriteFile(filepath.Join(far, "big.bin"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	var last, total int64
	if _, err := s.Fetch(context.Background(), filepath.Join(far, "big.bin"), false, here, func(d, t int64) { last, total = d, t }); err != nil {
		t.Fatal(err)
	}
	if last != 300_000 || total != 300_000 {
		t.Errorf("download told %d of %d", last, total)
	}
	last, total = 0, 0
	if _, err := s.Put(context.Background(), filepath.Join(here, "big.bin"), false, far, func(d, t int64) { last, total = d, t }); err != nil {
		t.Fatal(err)
	}
	if last != 300_000 || total != 300_000 {
		t.Errorf("send told %d of %d", last, total)
	}
	if err := os.MkdirAll(filepath.Join(here, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(here, "dir", "f"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	last, total = 0, 0
	if _, err := s.Put(context.Background(), filepath.Join(here, "dir"), true, far, func(d, t int64) { last, total = d, t }); err != nil {
		t.Fatal(err)
	}
	if last != 300_000 || total != 300_000 {
		t.Errorf("a folder sent told %d of %d", last, total)
	}
}
