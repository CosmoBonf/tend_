//go:build !unix

package explorer

import "os/exec"

// muxOptions: Windows' ssh cannot share a connection, so each listing
// logs in on its own.
func muxOptions() []string { return nil }

func detach(*exec.Cmd) {}
