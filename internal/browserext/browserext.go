// Package browserext is the browser tend opens: a Chromium-family browser
// in a profile of tend's own, with tend's extension loaded in it and the
// native messaging host the extension talks to tend through registered in
// that profile — so the browser comes up with the extension installed and
// working, and the user's own browser and profile are not touched.
//
// The extension is in extension/, built into the binary, and written out
// each time the browser is prepared, so it is always the one of the tend
// that opened it. Its manifest carries a fixed public key, which fixes its
// ID (ExtensionID) wherever it is written: the host's registration names the
// extension allowed to start it by that ID. The host is `tend browser
// bridge` (docs/BROWSER.md).
package browserext

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed extension
var files embed.FS

// ExtensionID is the extension's, fixed by the key in its manifest.
const ExtensionID = "kafdikfjfbpngnlobakdlnepmciniffa"

// HostName is the native messaging host the extension connects to.
const HostName = "dev.tend.browser"

// Profile is the browser's place on disk, under Root: the extension, the
// script that starts the host, and the browser's own data directory.
type Profile struct {
	Root      string
	Extension string
	Host      string
	UserData  string
}

// DefaultRoot is where the browser's profile lives: tend's data directory.
func DefaultRoot() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "tend", "browser"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "tend", "browser"), nil
}

// Prepare writes the extension, the host's start script — which runs tend,
// the binary at tendBin, as the bridge — and the host's registration in the
// profile's data directory, where a browser started with that directory
// looks for it. It is safe to run each time the browser is opened.
func Prepare(root, tendBin string) (Profile, error) {
	p := Profile{
		Root:      root,
		Extension: filepath.Join(root, "extension"),
		Host:      filepath.Join(root, "tend-browser-host"),
		UserData:  filepath.Join(root, "profile"),
	}
	if err := writeExtension(p.Extension); err != nil {
		return p, err
	}
	// A script, since a host's registration names a program and no
	// arguments: this one is `tend browser bridge`.
	script := "#!/bin/sh\nexec " + shellQuote(tendBin) + " browser bridge \"$@\"\n"
	if err := os.WriteFile(p.Host, []byte(script), 0o755); err != nil {
		return p, err
	}
	return p, registerHost(p.UserData, p.Host)
}

// registerHost writes the host's registration into a browser's data
// directory, where the browser looks when the extension asks for the host
// by name: NativeMessagingHosts, under the --user-data-dir it was started
// with, or under its own when it was started as the user starts it.
func registerHost(userData, host string) error {
	manifest, err := json.MarshalIndent(map[string]any{
		"name":            HostName,
		"description":     "tend: the session this browser was opened for",
		"path":            host,
		"type":            "stdio",
		"allowed_origins": []string{"chrome-extension://" + ExtensionID + "/"},
	}, "", "  ")
	if err != nil {
		return err
	}
	hosts := filepath.Join(userData, "NativeMessagingHosts")
	if err := os.MkdirAll(hosts, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(hosts, HostName+".json"), append(manifest, '\n'), 0o644)
}

// Own is tend's extension set up for the browser the user runs every day,
// in their own profile, with their logins and their other extensions.
//
// tend cannot put it there itself. What it does for its own profile —
// DevTools' Extensions.loadUnpacked over --remote-debugging-pipe — Chrome
// has refused on the default profile since version 136, so that a program
// cannot drive the profile that holds the user's logins. So the extension
// is written where it can be loaded once by hand (chrome://extensions,
// Developer mode, Load unpacked), and the host is registered in the
// browser's own data directory, where the extension finds it from then on.
// The extension's ID is fixed by its key, so the registration names it
// before it is loaded.
type Own struct {
	// Extension is the folder to load unpacked: rewritten by each install,
	// so installing again and reloading brings the extension up to date.
	Extension string
	// Host is the bridge's start script, which names the session: a
	// browser the user starts carries none of tend's environment.
	Host string
	// Registered is the browsers' data directories the host went into.
	Registered []string
}

// InstallOwn writes the extension and the host under root, and registers
// the host in each of dataDirs that exists — a browser never started has
// no directory yet, and one made for it would be a profile it never reads.
func InstallOwn(root, tendBin, session string, dataDirs []string) (Own, error) {
	dir := filepath.Join(root, ".own")
	o := Own{Extension: filepath.Join(dir, "extension"), Host: filepath.Join(dir, "tend-browser-host")}
	if err := writeExtension(o.Extension); err != nil {
		return o, err
	}
	script := "#!/bin/sh\nTEND_BROWSER_SESSION=" + shellQuote(session) + "\nexport TEND_BROWSER_SESSION\nexec " +
		shellQuote(tendBin) + " browser bridge \"$@\"\n"
	if err := os.WriteFile(o.Host, []byte(script), 0o755); err != nil {
		return o, err
	}
	for _, d := range dataDirs {
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			continue
		}
		if err := registerHost(d, o.Host); err != nil {
			return o, err
		}
		o.Registered = append(o.Registered, d)
	}
	return o, nil
}

// OwnDataDirs is where this machine's browsers keep their users' profiles,
// the candidates' browsers in their order.
func OwnDataDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return platformDataDirs(home)
}

// writeExtension replaces the extension on disk with the one built in.
func writeExtension(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return fs.WalkDir(files, "extension", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(dir, strings.TrimPrefix(path, "extension"))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		raw, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(out, raw, 0o644)
	})
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// candidates are the browsers tried, in order, when none is set. Google's
// Chrome stopped honouring --load-extension in 2025, and Brave with it, so
// they were left out at first — and on the owner's second machine, with
// only Chrome, the page opened in the desktop's browser without the
// extension. The extension is now also loaded the way Google left for this,
// DevTools' Extensions.loadUnpacked over --remote-debugging-pipe (see Args
// and `tend browser keep`), which Chrome 154, Edge and Chromium took on
// 2026-09-24, the bridge attaching from each. Brave 153 loaded it too, but
// never started the bridge — its native messaging hosts are looked for
// elsewhere — so it is not tried, and naming it gets the extension without
// its way to tend. They all load the extension the same way, through the
// keeper's DevTools pipe; Vivaldi and Chrome for Testing are in on their
// makers' word, untried.
var candidates = []string{
	"chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable",
	"vivaldi", "google-chrome-for-testing",
	"google-chrome", "google-chrome-stable",
}

// ErrNoBrowser is a machine with none of the browsers that can load the
// extension.
var ErrNoBrowser = errors.New("no browser that can load tend's extension (chromium, google-chrome, microsoft-edge)")

// Find is the browser to run: the program given, else the first candidate on
// the PATH.
func Find(program string, lookPath func(string) (string, error)) (string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if program != "" {
		path, err := lookPath(program)
		if err != nil {
			return "", fmt.Errorf("browser %q: %w", program, err)
		}
		return path, nil
	}
	for _, c := range candidates {
		if path, err := lookPath(c); err == nil {
			return path, nil
		}
	}
	// A Mac keeps its browsers in app bundles, none of them on the PATH:
	// with only the command names tried, a Mac with Chrome found no browser,
	// opened the desktop's own without the extension, and picking elements
	// for an agent never worked there. LookPath takes an absolute path and
	// answers whether it is an executable, which is the question.
	for _, path := range installedApps() {
		if found, err := lookPath(path); err == nil {
			return found, nil
		}
	}
	return "", ErrNoBrowser
}

// installedApps is where this machine's browsers live outside the PATH, in
// the candidates' order; a variable so a test can name them.
var installedApps = platformApps

// macApps are the candidates' app bundles on a Mac, in the same order and
// for the same reasons: each bundle's executable has the bundle's name.
var macApps = []string{"Chromium", "Microsoft Edge", "Vivaldi", "Google Chrome for Testing", "Google Chrome"}

// appPaths is each of macApps' executable, in /Applications and then in
// the user's own ~/Applications, where a browser installed without an
// administrator's password goes.
func appPaths(home string) []string {
	var out []string
	for _, app := range macApps {
		for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
			out = append(out, filepath.Join(dir, app+".app", "Contents", "MacOS", app))
		}
	}
	return out
}

// Args are the browser's arguments: the profile's data directory, the
// DevTools pipe the keeper loads the extension through, no first-run
// questions, and the page, if any. The extension is not also given on
// --load-extension: Chrome ignores that switch, and Chromium and Edge
// honour it, so they loaded the extension twice — the keeper's
// loadUnpacked then replaced the first, and the first bridge went with
// it. A command sent in that gap (the test's open, or prefix+B once
// status already showed a browser) never became a tab. The pipe is the
// keeper's alone; no port is opened, and the unsafe-extension-debugging
// switch reaches only it.
func Args(p Profile, url string) []string {
	args := []string{
		"--user-data-dir=" + p.UserData,
		"--remote-debugging-pipe",
		"--enable-unsafe-extension-debugging",
		"--no-first-run",
		"--no-default-browser-check",
	}
	if url != "" {
		args = append(args, url)
	}
	return args
}
