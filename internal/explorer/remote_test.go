//go:build unix

package explorer

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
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
	first, err := s.Fetch(ctx, filepath.Join(far, "notes.txt"), false, here)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Fetch(ctx, filepath.Join(far, "notes.txt"), false, here)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(first) != "notes.txt" || filepath.Base(second) != "notes (2).txt" {
		t.Errorf("saved as %q and %q", first, second)
	}
	if data, _ := os.ReadFile(second); string(data) != "hello" {
		t.Errorf("the file came as %q", data)
	}

	folder, err := s.Fetch(ctx, project, true, here)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".env": "SECRET=1", "sub/main.go": "package main"} {
		if data, err := os.ReadFile(filepath.Join(folder, name)); err != nil || string(data) != text {
			t.Errorf("%s in the folder: %q, %v", name, data, err)
		}
	}

	if _, err := s.Fetch(ctx, filepath.Join(far, "gone.txt"), false, here); err == nil {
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
}

func (m *memFS) Home(context.Context) (string, error) { return "/home/cf", nil }

func (m *memFS) List(_ context.Context, dir string) ([]RemoteEntry, error) {
	e, ok := m.dirs[dir]
	if !ok {
		return nil, errors.New("Permission denied")
	}
	return e, nil
}

func (m *memFS) Fetch(_ context.Context, remote string, dir bool, dest string) (string, error) {
	m.fetched = append(m.fetched, remote)
	return filepath.Join(dest, filepath.Base(remote)), nil
}

func newTestRemote(fs RemoteFS) *Remote {
	r := &Remote{fs: fs, name: "box", downloads: "/tmp/dl", hidden: true, lastClickRow: -1, cols: 40, rows: 20}
	r.async = func(work func() func(*Remote)) { work()(r) }
	r.home()
	return r
}

func (r *Remote) shownNames() []string {
	var names []string
	for _, e := range r.shown {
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
	if r.path != "/home/cf" {
		t.Fatalf("opened in %q", r.path)
	}
	if got := strings.Join(r.shownNames(), " "); got != ".. .ssh Alpha root-only .bashrc zeta.txt" {
		t.Errorf("listed %q", got)
	}

	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "enter"})
	if r.path != "/home/cf/Alpha" {
		t.Fatalf("enter on Alpha went to %q", r.path)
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
	if r.path != "/home/cf" || r.shown[r.cursor].Name != "Alpha" {
		t.Errorf("back in %q on %q", r.path, r.shown[r.cursor].Name)
	}

	r.Key(Key{Name: "down"}) // root-only
	r.Key(Key{Name: "enter"})
	if r.path != "/home/cf" || !r.alert || !strings.Contains(r.status, "Permission denied") {
		t.Errorf("a folder that cannot be read: in %q, %q", r.path, r.status)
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
	if r.shown[r.cursor].Name != "db.sql" {
		t.Fatalf("a click picked %q", r.shown[r.cursor].Name)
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
	if r.path != "/home/cf/logs" {
		t.Errorf("a double click on logs went to %q", r.path)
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
