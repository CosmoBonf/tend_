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
// a hash of the host, port and user, which keeps the path short enough for
// a socket wherever the temporary folder is.
func muxOptions() []string {
	dir := filepath.Join(os.TempDir(), "tend-ssh-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(dir, "%C"),
		"-o", "ControlPersist=600",
	}
}

// detach starts ssh in a session of its own, with no terminal: the
// panel's is the only one around, and anything ssh asked on it would land
// in the middle of the list and read the keys meant for it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
