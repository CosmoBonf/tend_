package main

import (
	"errors"
	"flag"
	"github.com/auth-com-br/tend/internal/i18n"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/auth-com-br/tend/internal/api"
	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/server"
	"github.com/auth-com-br/tend/internal/sshconn"
)

// runFiles is the file explorer. prefix+f docks it on the left of a tab in
// a pane of its own, running on the session's machine; run by hand it is
// the same program, and opens files in the session it finds in its
// environment.
func runFiles(args []string) error {
	fs := flag.NewFlagSet("files", flag.ExitOnError)
	editor := fs.String("editor", "", "command to edit files with (default: $VISUAL, $EDITOR, vi)")
	still := fs.Bool("still", false, "stay in the directory given rather than follow the pane beside the panel")
	sshName := fs.String("ssh", "", "browse the other machine of an ssh connection by this name; ssh's arguments follow --")
	sshAskpass := fs.String("ssh-askpass", "", "the saved connection whose password tend gives ssh")
	fs.Usage = func() {
		fs.Output().Write([]byte("usage: tend files [-editor cmd] [directory]\n\n" +
			"A tree of the project with what git says about each file, the\n" +
			"changes with their diffs, and a search for any file by name.\n" +
			"prefix+f opens it docked on the left of the current tab.\n\n"))
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("files draws on a terminal, and stdin is not one")
	}
	if *sshName != "" {
		return runRemoteFiles(*sshName, *sshAskpass, fs.Args())
	}
	dir := fs.Arg(0)
	// Started by a panel handing over to a new build: its state comes along
	// (explorer/upgrade.go), and the directory it had followed to wins.
	carried, resumed := explorer.DecodeState(os.Getenv(filesStateEnv))
	_ = os.Unsetenv(filesStateEnv)
	if resumed {
		if info, err := os.Stat(carried.Root); err == nil && info.IsDir() {
			dir = carried.Root
		}
	}
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return err
		}
	}
	// -editor fixes the editor; without it, it is looked up at each open,
	// so one chosen on the settings screen is used by a panel already open.
	opener := &explorer.SessionOpener{
		Socket: os.Getenv(api.EnvSocketPath),
		Pane:   os.Getenv(api.EnvPaneID),
		Editor: *editor,
		Choose: server.Editor,
	}
	// Read with the settings below, so the layout chosen on the settings
	// screen is used by a panel already open.
	ide := false
	opener.Code = func() bool { return ide }
	m := explorer.New(dir, opener)
	m.FollowPanes(opener)
	// Leniently: this panel may be older than the tend that wrote the file,
	// and a setting it does not know is no reason to lose the ones it does.
	// A file it cannot read at all is said, not silently replaced by the
	// defaults — which is how icons set on the settings screen went missing.
	var settingsErr error
	settings := func() explorer.Settings {
		cfg, err := config.LoadLenient()
		settingsErr = err
		ide = cfg.IDELayout()
		i18n.Set(cfg.UI.Language)
		dock := "right"
		if cfg.FilesOnLeft() {
			dock = "left"
		}
		return explorer.Settings{
			Icons: cfg.Files.Icons, Hidden: cfg.Files.Hidden, Follow: cfg.FilesFollow() && !*still,
			Dock: dock, Width: cfg.FilesWidth(), AutoOpen: cfg.FilesAutoOpen(),
		}
	}
	m.Configure(settings())
	// The gear's settings write the same [files] the settings screen does.
	m.SetSettingsWriter(func(key, value string) error { return config.Set("files", key, value) })
	if settingsErr != nil {
		m.Warn("settings: " + settingsErr.Error())
	}
	// Read again when the file changes, so a choice made on the settings
	// screen shows in a panel already open.
	path, _ := config.Path()
	var seen time.Time
	if info, err := os.Stat(path); err == nil {
		seen = info.ModTime()
	}
	m.WatchSettings(func() (explorer.Settings, bool) {
		info, err := os.Stat(path)
		if err != nil || info.ModTime().Equal(seen) {
			return explorer.Settings{}, false
		}
		seen = info.ModTime()
		s := settings()
		if settingsErr != nil {
			m.Warn("settings: " + settingsErr.Error())
		}
		return s, true
	})
	if resumed {
		m.Restore(carried)
	}
	// A new build installed while the panel is open replaces it in place,
	// so the panel shows what was installed without being closed and opened
	// again (explorer/upgrade.go).
	bin := watchBinary()
	if bin != nil {
		m.WatchBinary(bin.changed)
	}
	for {
		err := explorer.Run(m, os.Stdin, os.Stdout)
		if !errors.Is(err, explorer.ErrUpgrade) || bin == nil {
			return err
		}
		env := append(withoutEnv(os.Environ(), filesStateEnv), filesStateEnv+"="+explorer.EncodeState(m.State()))
		err = reexec(bin.path, os.Args, env)
		// Still here: the new build could not be started. Say so and go on
		// with this one, watching no more — trying again every two seconds
		// would only fail every two seconds.
		m.WatchBinary(nil)
		m.Warn("could not start the new build: " + err.Error())
	}
}

// filesStateEnv carries a panel's state into the build that replaces it.
const filesStateEnv = "TEND_FILES_STATE"

// withoutEnv is an environment without one variable.
func withoutEnv(env []string, name string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return out
}

// runRemoteFiles is the panel of an ssh connection's space: the other
// machine's folders, through ssh with the arguments the connection's pane
// logs in with (sshconn.Connection.Args), and downloads saved here.
func runRemoteFiles(name, askpass string, sshArgs []string) error {
	if len(sshArgs) == 0 {
		return errors.New("files -ssh: ssh's arguments go after --")
	}
	bin, err := os.Executable()
	if err != nil {
		bin = "tend"
	}
	r := explorer.NewRemote(&explorer.SSH{
		Args: sshArgs, AskpassID: askpass, AskpassEnv: sshconn.AskpassEnv, Bin: bin,
	}, name, explorer.DownloadDir())
	// A file of the other machine is edited here, in a tab of this
	// session, with the editor the local panel uses: every key instant,
	// rather than a round trip of the link each (explorer/remote_edit.go).
	opener := &explorer.SessionOpener{
		Socket: os.Getenv(api.EnvSocketPath),
		Pane:   os.Getenv(api.EnvPaneID),
		Choose: server.Editor,
	}
	if opener.Socket != "" && opener.Pane != "" {
		r.EditWith(func(local string) error { return opener.Open(local, 0) })
	}
	return explorer.RunRemote(r, os.Stdin, os.Stdout)
}
