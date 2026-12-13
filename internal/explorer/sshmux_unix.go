//go:build unix

package explorer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// muxOptions share one ssh connection between the remote browser's
// commands: the first one logs in and stays behind as the master, and each
// listing after it opens a channel on that connection — a round trip, where
// a login is several, and a password asked once rather than at every
// folder. The master goes ten minutes after the last command: a panel left
// open while one reads something else finds its connection still there,
// rather than logging in again on the next click, which is what made it
// feel slow; a panel closed leaves none open for longer than that.
//
// The socket is in a folder only this user can enter, named by ssh's %C,
// a hash of the host, port and user. With no folder for it there is no
// sharing, and each command logs in by itself: slower, and working.
func muxOptions() []string {
	dir := muxDir(os.TempDir())
	if dir == "" {
		return nil
	}
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(dir, "%C"),
		"-o", "ControlPersist=600",
	}
}

// maxMuxDir is the longest folder a shared connection's socket fits in. A
// socket's path has 103 bytes on a Mac (Linux has four more), and ssh makes
// the socket under a longer name than its own before moving it there: a
// slash, %C's 40 characters, a dot and 16 more.
const maxMuxDir = 103 - (1 + 40 + 1 + 16)

// muxDir is the folder for the sockets: in the temporary folder, or in /tmp
// when that one is too deep. A Mac's always is — /var/folders/ and fifty
// characters of its own — and ssh does not go on without the socket there,
// it gives up ("too long for Unix domain socket"): on a Mac the panel of an
// ssh connection never listed a folder, nor sent or downloaded a file.
//
// /tmp is everybody's, and the name can be guessed, so the folder is used
// only if it is really this user's and closed to others: whoever else made
// it first would hold the logged-in connection. Empty when there is none.
func muxDir(temp string) string {
	name := "tend-ssh-" + strconv.Itoa(os.Getuid())
	dir := filepath.Join(temp, name)
	if len(dir) > maxMuxDir {
		dir = filepath.Join("/tmp", name)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return ""
	}
	return dir
}

// detach starts ssh in a session of its own, with no terminal: the
// panel's is the only one around, and anything ssh asked on it would land
// in the middle of the list and read the keys meant for it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
