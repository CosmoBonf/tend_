//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// bridgeCommand runs the bridge of the tend on this machine.
func bridgeCommand(session string) (*exec.Cmd, error) {
	env := loginEnv()
	tend := findTend(env)
	if tend == "" {
		return nil, errors.New("tend is not installed: no tend with desktop-bridge in ~/.local/bin, on the PATH, or inside this app")
	}
	args := []string{"desktop-bridge"}
	if session != "" {
		args = append(args, "-s", session)
	}
	cmd := exec.Command(tend, args...)
	cmd.Env = env
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	return cmd, nil
}

// findTend is the tend to run: the one the person installed, which is the
// one their session's server is, when it knows desktop-bridge; else the one
// this app carries beside itself.
func findTend(env []string) string {
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "tend"))
	}
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir != "" {
			candidates = append(candidates, filepath.Join(dir, "tend"))
		}
	}
	candidates = append(candidates, "/opt/homebrew/bin/tend", "/usr/local/bin/tend", "/usr/bin/tend")
	if self, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(self), "tend"))
	}
	seen := map[string]bool{}
	for _, c := range candidates {
		if seen[c] {
			continue
		}
		seen[c] = true
		if info, err := os.Stat(c); err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		if knowsDesktop(c) {
			return c
		}
	}
	return ""
}

// knowsDesktop is whether a tend has the bridge this window speaks to: one
// from before the bridge says "unknown command", and one of the first
// desktop, which drew tend's whole client, does not know -protocol. Either
// exits 2, and the tend this app carries is used instead.
func knowsDesktop(tend string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, tend, "desktop-bridge", "-protocol").Output()
	return err == nil && strings.TrimSpace(string(out)) == desktopProtocol
}

var (
	envOnce sync.Once
	envList []string
)

// loginEnv is the environment of the person's login shell. A window opened
// from the Dock or a desktop's menu is given almost none — on a Mac, a PATH
// of /usr/bin:/bin — so a server started from it could not find claude, git
// from Homebrew, or tend itself. The shell is asked once, interactively too,
// since PATH is often set in ~/.zshrc.
func loginEnv() []string {
	envOnce.Do(func() {
		envList = os.Environ()
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/zsh"
			if _, err := os.Stat(shell); err != nil {
				shell = "/bin/sh"
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		const mark = "__TEND_DESKTOP_ENV__"
		cmd := exec.CommandContext(ctx, shell, "-ilc", "printf '\\n"+mark+"\\n'; env -0")
		cmd.Stdin = nil
		out, err := cmd.Output()
		if err != nil && len(out) == 0 {
			return
		}
		i := bytes.LastIndex(out, []byte(mark+"\n"))
		if i < 0 {
			return
		}
		var env []string
		for _, kv := range bytes.Split(out[i+len(mark)+1:], []byte{0}) {
			s := string(kv)
			if k, _, ok := strings.Cut(s, "="); ok && k != "" && k != "_" && k != "SHLVL" && k != "PWD" && k != "OLDPWD" {
				env = append(env, s)
			}
		}
		if envValue(env, "PATH") != "" {
			envList = env
		}
	})
	return envList
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

// toBridgePath is a path as the bridge reads it: here, the same.
func toBridgePath(path string) string { return path }
