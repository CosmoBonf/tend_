package main

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// bridgeCommand runs the bridge of the tend inside WSL, which is where tend
// runs on Windows (docs/WINDOWS.md): its sessions, files and agents are
// there. The script prefers the tend in ~/.local/bin, where the installer
// puts it, to one on the PATH.
func bridgeCommand(session string, cols, rows int) (*exec.Cmd, error) {
	script := `t="$HOME/.local/bin/tend"; [ -x "$t" ] || t="$(command -v tend)"; ` +
		`[ -n "$t" ] || { echo "tend is not installed inside WSL" >&2; exit 127; }; ` +
		`exec "$t" desktop-bridge -cols ` + strconv.Itoa(cols) + ` -rows ` + strconv.Itoa(rows)
	if session != "" {
		script += ` -s '` + session + `'`
	}
	cmd := exec.Command("wsl.exe", "-e", "bash", "-lc", script)
	// No console window of its own: wsl.exe is a console program.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd, nil
}

// toBridgePath is a path picked on Windows as WSL reaches it: C:\x\y is
// /mnt/c/x/y, and \\wsl$\Ubuntu\home\me (or \\wsl.localhost\...) is /home/me.
func toBridgePath(path string) string {
	p := strings.ReplaceAll(path, `\`, "/")
	for _, prefix := range []string{"//wsl$/", "//wsl.localhost/"} {
		if strings.HasPrefix(strings.ToLower(p), prefix) {
			rest := p[len(prefix):]
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				return rest[i:]
			}
			return "/"
		}
	}
	if len(p) >= 2 && p[1] == ':' {
		return "/mnt/" + strings.ToLower(p[:1]) + p[2:]
	}
	return p
}
