package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/auth-com-br/tend/internal/api"
	"github.com/auth-com-br/tend/internal/browserext"
	"github.com/auth-com-br/tend/internal/config"
)

// `tend browser`, the session's browsers from a shell (server/browser.go):
// status names the ones attached, open and select tell them what to do, and
// attach makes this terminal one — it prints each command it is sent, one
// JSON line each — which is what the bridge a browser extension talks
// through will do, and how that road is tried before there is an extension.
func runBrowser(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: tend browser status|open <url>|select on|off|attach|install|launch [url]|bridge")
	}
	if args[0] == "keep" {
		// Before the flags: what follows is the browser's own, which
		// tend's parser would refuse.
		return browserKeep(args[1:])
	}
	fs := flag.NewFlagSet("browser "+args[0], flag.ExitOnError)
	name := sessionFlag(fs)
	label := fs.String("name", "terminal", "attach: what to call this browser in status")
	if err := fs.Parse(hoistFlags(args[1:], map[string]bool{"s": true, "name": true})); err != nil {
		return err
	}
	switch args[0] {
	case "status":
		out, err := apiCall(*name, api.MethodBrowserStatus, nil, false)
		if err != nil {
			return err
		}
		browsers, _ := out["browsers"].([]any)
		if len(browsers) == 0 {
			fmt.Println("no browser attached")
		}
		for _, b := range browsers {
			fmt.Println(b)
		}
		return nil
	case "open":
		if fs.NArg() != 1 {
			return errors.New("usage: tend browser open <url>")
		}
		_, err := apiCall(*name, api.MethodBrowserOpen, map[string]any{"url": fs.Arg(0)}, false)
		return err
	case "select":
		on := fs.Arg(0)
		if on != "on" && on != "off" {
			return errors.New("usage: tend browser select on|off")
		}
		_, err := apiCall(*name, api.MethodBrowserSelect, map[string]any{"on": on == "on"}, false)
		return err
	case "attach":
		return browserAttach(*name, *label)
	case "bridge":
		return runBrowserBridge()
	case "install":
		return browserInstall(*name)
	case "launch":
		cfg, _ := config.LoadLenient()
		used, err := launchTendBrowser(*name, remoteHost, cfg.Browser.Program, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "%s opened %s with tend's extension, for session %q\n", tag(), used, *name)
		return nil
	}
	return fmt.Errorf("tend browser: %q is not status, open, select, attach, install, launch or bridge", args[0])
}

// browserAttach holds a browser.attach stream open and prints what comes.
func browserAttach(session, label string) error {
	conn, err := dialAPI(session)
	if err != nil {
		return err
	}
	defer conn.Close()
	req, _ := json.Marshal(map[string]any{"id": "attach", "method": api.MethodBrowserAttach,
		"params": map[string]any{"name": label}})
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return err
	}
	r := bufio.NewReader(conn)
	first, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.Contains(first, "browser_attached") {
		return fmt.Errorf("attach: %s", strings.TrimSpace(first))
	}
	fmt.Fprintf(os.Stderr, "%s attached as %q; commands follow, one a line\n", tag(), label)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil
		}
		fmt.Print(line)
	}
}

// browserInstall is `tend browser install`: tend's extension for the
// browser the user runs every day (browserext.Own). It writes what can be
// written and says the one step Chrome keeps for a person: loading the
// extension.
func browserInstall(session string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	root, err := browserext.DefaultRoot()
	if err != nil {
		return err
	}
	if session == "" {
		session = "default"
	}
	own, err := browserext.InstallOwn(root, self, session, browserext.OwnDataDirs())
	if err != nil {
		return err
	}
	fmt.Print(ownInstallSteps(own, session))
	if len(own.Registered) == 0 {
		return errors.New("no Chrome, Chromium, Edge or Vivaldi profile found here: start the browser once, then run this again")
	}
	return nil
}

// ownInstallSteps is what browserInstall tells the user: where it put the
// extension, which browsers will find tend, and what is left to them.
func ownInstallSteps(own browserext.Own, session string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tend's extension is in\n\n  %s\n\n", own.Extension)
	if len(own.Registered) > 0 {
		b.WriteString("Registered for session \"" + session + "\" in:\n")
		for _, d := range own.Registered {
			fmt.Fprintf(&b, "  %s\n", d)
		}
		b.WriteString("\n")
	}
	b.WriteString("Once, in your browser:\n" +
		"  1. open chrome://extensions (edge://extensions in Edge)\n" +
		"  2. turn on Developer mode, top right\n" +
		"  3. Load unpacked, and pick the folder above\n\n" +
		"Then, so tend opens pages there and not in a browser of its own, add to the settings:\n\n" +
		"  [browser]\n  profile = \"own\"\n\n" +
		"After updating tend, run this again and press the extension's reload arrow.\n")
	return b.String()
}
