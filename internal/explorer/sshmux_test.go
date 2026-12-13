//go:build unix

package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheSharedConnectionsSocketFitsOnAMac: a Mac's temporary folder is too
// deep for the socket ssh shares a connection through, and ssh then refuses
// to connect at all. If it regresses, the files panel of every ssh
// connection on a Mac shows an error instead of folders, and nothing can be
// sent or downloaded — while the terminal beside it logs in as always.
func TestTheSharedConnectionsSocketFitsOnAMac(t *testing.T) {
	deep := filepath.Join(t.TempDir(), strings.Repeat("d", 60))
	if err := os.Mkdir(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := muxDir(deep)
	if dir == "" {
		t.Fatal("no folder for the socket")
	}
	// What ssh binds: the name, then a dot and 16 characters of its own.
	bound := filepath.Join(dir, strings.Repeat("c", 40)) + "." + strings.Repeat("x", 16)
	if len(bound) > 103 {
		t.Errorf("the socket's path is %d bytes, over a Mac's 103: %s", len(bound), bound)
	}
}

// TestASharedConnectionIsNotLeftWhereOthersReach: a folder with the right
// name that others can enter is not used. If it regresses, another user of
// the machine who makes it first in /tmp gets the logged-in connection.
func TestASharedConnectionIsNotLeftWhereOthersReach(t *testing.T) {
	temp, err := os.MkdirTemp("/tmp", "tm")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(temp)
	dir := muxDir(temp)
	if dir == "" || filepath.Dir(dir) != temp {
		t.Fatalf("the folder is %q, want one in %s", dir, temp)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if got := muxDir(temp); got != "" {
		t.Errorf("a folder open to everybody was used: %s", got)
	}
}
