//go:build unix

package explorer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAFileThereIsWrittenInPlaceKeepingItsModeAndItsLink: a save over ssh
// replaces the file's bytes and nothing else — its mode stays, and a link
// stays a link to the file it pointed at, as a site under
// /etc/nginx/sites-enabled is. If it regresses, a save turns a script
// non-executable, or replaces a link with a copy that the program reading
// the real file never sees.
func TestAFileThereIsWrittenInPlaceKeepingItsModeAndItsLink(t *testing.T) {
	s := fakeSSH(t)
	far := t.TempDir()
	real := filepath.Join(far, "available", "site.conf")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("listen 80;\n"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(far, "site.conf")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	data, err := s.ReadFile(ctx, link, editLimit)
	if err != nil || string(data) != "listen 80;\n" {
		t.Fatalf("read %q, %v", data, err)
	}
	if err := s.WriteFile(ctx, link, []byte("listen 443;\n"), data); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(real); string(got) != "listen 443;\n" {
		t.Errorf("the file the link points at holds %q", got)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no longer a link: %v", err)
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o750 {
		t.Errorf("the mode became %v", info.Mode().Perm())
	}
}

// TestASaveNeverWritesOverAChangeMadeThere: a file changed on the other
// machine after it was opened here is not written over, and a file too big
// to hold is refused rather than read. If it regresses, an edit here
// silently undoes what a program or a colleague wrote there meanwhile.
func TestASaveNeverWritesOverAChangeMadeThere(t *testing.T) {
	s := fakeSSH(t)
	file := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(file, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	opened, err := s.ReadFile(ctx, file, editLimit)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("A=1\nB=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteFile(ctx, file, []byte("A=9\n"), opened); !errors.Is(err, ErrChangedThere) {
		t.Errorf("a save over a change made there: %v", err)
	}
	if got, _ := os.ReadFile(file); string(got) != "A=1\nB=2\n" {
		t.Errorf("the change made there was lost: %q", got)
	}
	if _, err := s.ReadFile(ctx, file, 3); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("a file over the limit: %v", err)
	}
}

// TestASaveCutShortLeavesTheFileThereAsItWas: the far side writes over the
// file only once every byte said has come; ssh cut off ends cat's input as
// if the text were over. If it regresses, a dropped link while saving
// leaves a config cut in half.
func TestASaveCutShortLeavesTheFileThereAsItWas(t *testing.T) {
	s := fakeSSH(t)
	file := filepath.Join(t.TempDir(), "app.conf")
	if err := os.WriteFile(file, []byte("whole\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := s.command(context.Background(), writeFileScript, file, "1000")
	cmd.Stdin = strings.NewReader("only this much")
	if err := cmd.Run(); err == nil {
		t.Error("a save cut short was taken for a whole one")
	}
	if got, _ := os.ReadFile(file); string(got) != "whole\n" {
		t.Errorf("the file became %q", got)
	}
}

// touch writes a copy as an editor's save would, its time moved on so the
// save is seen even where the disk keeps times coarsely.
func touch(t *testing.T, file, text string) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	later := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
}

// TestEditingAFileThereOpensACopyHereAndEachSaveGoesBack: e on a file of
// the other machine opens the editor on a copy of it here, only the user's;
// every save in the editor is sent back; a change made there meanwhile
// stops the sending and says where the text is; the copies go with the
// panel. If it regresses, the owner is back to typing in an editor over a
// link of 200 ms a key — what this was built to spare them.
func TestEditingAFileThereOpensACopyHereAndEachSaveGoesBack(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	fs := &memFS{
		dirs:  map[string][]RemoteEntry{"/home/cf": {{Name: "app", Dir: true}, {Name: "nginx.conf"}, {Name: "logo.png"}}},
		files: map[string][]byte{"/home/cf/nginx.conf": []byte("listen 80;\n"), "/home/cf/logo.png": []byte("\x89PNG\x00\x00")},
	}
	r := newTestRemote(fs)
	var opened []string
	r.EditWith(func(local string) error { opened = append(opened, local); return nil })

	// .. app logo.png nginx.conf: a folder is not edited.
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "e"})
	if len(opened) != 0 || !strings.Contains(r.status, "folder") {
		t.Errorf("e on a folder: opened %q, said %q", opened, r.status)
	}
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "e"})
	if len(opened) != 0 || !strings.Contains(r.status, "not text") {
		t.Errorf("e on an image: opened %q, said %q", opened, r.status)
	}

	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "e"})
	if len(opened) != 1 || filepath.Base(opened[0]) != "nginx.conf" {
		t.Fatalf("e on nginx.conf opened %q (%q)", opened, r.status)
	}
	local := opened[0]
	if got, _ := os.ReadFile(local); string(got) != "listen 80;\n" {
		t.Errorf("the copy holds %q", got)
	}
	if info, _ := os.Stat(local); info.Mode().Perm() != 0o600 {
		t.Errorf("the copy is %v, not the user's alone", info.Mode().Perm())
	}
	if info, _ := os.Stat(r.editDir); info.Mode().Perm() != 0o700 {
		t.Errorf("the copies' folder is %v", info.Mode().Perm())
	}

	// Nothing saved, nothing sent.
	if r.checkEdits() {
		t.Error("a copy nobody saved was sent")
	}
	touch(t, local, "listen 443;\n")
	if !r.checkEdits() {
		t.Fatal("a save in the editor was not noticed")
	}
	if got := string(fs.files["/home/cf/nginx.conf"]); got != "listen 443;\n" {
		t.Errorf("the other machine holds %q", got)
	}
	if !strings.Contains(r.status, "saved nginx.conf") {
		t.Errorf("the save was not said: %q", r.status)
	}
	touch(t, local, "listen 8443;\n")
	r.checkEdits()
	if got := string(fs.files["/home/cf/nginx.conf"]); got != "listen 8443;\n" {
		t.Errorf("the second save: the other machine holds %q", got)
	}

	// e again goes back to the editor open on it, not a second copy.
	r.Key(Key{Name: "e"})
	if len(opened) != 2 || opened[1] != local {
		t.Errorf("e on a file being edited opened %q", opened)
	}

	// Somebody writes it there; the next save here stops and says so.
	fs.files["/home/cf/nginx.conf"] = []byte("theirs\n")
	touch(t, local, "mine\n")
	r.checkEdits()
	if got := string(fs.files["/home/cf/nginx.conf"]); got != "theirs\n" {
		t.Errorf("their change was written over: %q", got)
	}
	if !r.alert || !strings.Contains(r.status, "changed on box") || !strings.Contains(r.status, local) {
		t.Errorf("the refused save was not said with where the text is: %q", r.status)
	}
	touch(t, local, "mine again\n")
	if r.checkEdits() {
		t.Error("a copy stopped by a change there went on being sent")
	}

	dir := r.editDir
	r.closeEdits()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the copies outlived the panel: %v", err)
	}
}

// TestASaveThatFailsIsSentAgainAtTheNext: a save the link dropped is not
// given up on; the next save sends what the copy holds then. If it
// regresses, one bad moment of the VPN leaves every later save unsent.
func TestASaveThatFailsIsSentAgainAtTheNext(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	fs := &memFS{
		dirs:  map[string][]RemoteEntry{"/home/cf": {{Name: "a.txt"}}},
		files: map[string][]byte{"/home/cf/a.txt": []byte("one\n")},
	}
	r := newTestRemote(fs)
	var local string
	r.EditWith(func(l string) error { local = l; return nil })
	r.Key(Key{Name: "down"})
	r.Key(Key{Name: "e"})

	r.fs = &dropFS{memFS: fs}
	touch(t, local, "two\n")
	r.checkEdits()
	if !r.alert || string(fs.files["/home/cf/a.txt"]) != "one\n" {
		t.Fatalf("the dropped save: said %q, there %q", r.status, fs.files["/home/cf/a.txt"])
	}
	r.fs = fs
	touch(t, local, "three\n")
	r.checkEdits()
	if got := string(fs.files["/home/cf/a.txt"]); got != "three\n" {
		t.Errorf("after the link came back the other machine holds %q", got)
	}
}

type dropFS struct{ *memFS }

func (d *dropFS) WriteFile(context.Context, string, []byte, []byte) error {
	return errors.New("Connection reset by peer")
}
