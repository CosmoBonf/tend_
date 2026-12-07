package browserext

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheProfileHasTheExtensionAndItsHost: preparing writes the extension,
// a start script for the bridge that runs the tend given, and the host's
// registration in the browser's data directory, naming the extension by the
// ID its manifest's key gives it. If it regresses, the browser starts with
// an extension that cannot reach tend — its host missing, or registered for
// another extension's ID.
func TestTheProfileHasTheExtensionAndItsHost(t *testing.T) {
	root := t.TempDir()
	p, err := Prepare(root, "/opt/it's/tend")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "background.js", "content.js"} {
		if _, err := os.Stat(filepath.Join(p.Extension, name)); err != nil {
			t.Errorf("extension/%s: %v", name, err)
		}
	}
	script, _ := os.ReadFile(p.Host)
	if info, _ := os.Stat(p.Host); info == nil || info.Mode()&0o111 == 0 || !strings.Contains(string(script), `'/opt/it'\''s/tend' browser bridge`) {
		t.Errorf("the host script runs the bridge: %q", script)
	}
	raw, err := os.ReadFile(filepath.Join(p.UserData, "NativeMessagingHosts", HostName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var host struct {
		Name    string   `json:"name"`
		Path    string   `json:"path"`
		Type    string   `json:"type"`
		Origins []string `json:"allowed_origins"`
	}
	if err := json.Unmarshal(raw, &host); err != nil {
		t.Fatal(err)
	}
	if host.Name != HostName || host.Path != p.Host || host.Type != "stdio" || len(host.Origins) != 1 || host.Origins[0] != "chrome-extension://"+ExtensionID+"/" {
		t.Errorf("registration: %+v", host)
	}

	// The ID Chromium gives an extension with a key: the first half of the
	// key's SHA-256, each hex digit as a letter from a.
	var manifest struct {
		Key string `json:"key"`
	}
	mraw, _ := os.ReadFile(filepath.Join(p.Extension, "manifest.json"))
	if err := json.Unmarshal(mraw, &manifest); err != nil {
		t.Fatal(err)
	}
	der, err := base64.StdEncoding.DecodeString(manifest.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	id := []byte(hex.EncodeToString(sum[:])[:32])
	for i, c := range id {
		if c >= 'a' {
			id[i] = 'a' + 10 + c - 'a'
		} else {
			id[i] = 'a' + c - '0'
		}
	}
	if string(id) != ExtensionID {
		t.Errorf("the manifest's key makes the ID %s, not %s", id, ExtensionID)
	}

	if _, err := Prepare(root, "/usr/bin/tend"); err != nil {
		t.Errorf("preparing again: %v", err)
	}
}

// TestTheBrowserFoundIsOneThatLoadsTheExtension: the browser named is the
// one run; otherwise the first of those that load the extension through the
// DevTools pipe the arguments ask for, Google's Chrome among them; never
// Brave, whose bridge never starts.
// If it regresses, a machine with only Chrome opens the desktop's browser
// without the extension, as the owner's second machine did.
func TestTheBrowserFoundIsOneThatLoadsTheExtension(t *testing.T) {
	have := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, h := range names {
				if h == n {
					return "/usr/bin/" + n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	if got, _ := Find("", have("google-chrome", "microsoft-edge", "chromium")); got != "/usr/bin/chromium" {
		t.Errorf("chromium first: %s", got)
	}
	if got, _ := Find("", have("google-chrome", "microsoft-edge")); got != "/usr/bin/microsoft-edge" {
		t.Errorf("then edge: %s", got)
	}
	if got, _ := Find("", have("google-chrome", "brave-browser")); got != "/usr/bin/google-chrome" {
		t.Errorf("chrome, when there is only it and brave: %s", got)
	}
	if _, err := Find("", have("brave-browser")); !errors.Is(err, ErrNoBrowser) {
		t.Errorf("brave alone: %v", err)
	}
	if _, err := Find("", have("firefox")); !errors.Is(err, ErrNoBrowser) {
		t.Errorf("none of them: %v", err)
	}
	if got, _ := Find("brave-browser", have("brave-browser")); got != "/usr/bin/brave-browser" {
		t.Errorf("the one named: %s", got)
	}
	args := strings.Join(Args(Profile{UserData: "/p", Extension: "/e"}, "https://x.test"), " ")
	if args != "--user-data-dir=/p --remote-debugging-pipe --enable-unsafe-extension-debugging --no-first-run --no-default-browser-check https://x.test" {
		t.Errorf("args: %s", args)
	}
}

// TestAMacsChromeIsFoundInItsAppBundle: on a Mac the browsers are app
// bundles that put nothing on the PATH, and one there — in /Applications or
// in the user's own ~/Applications — is found, in the candidates' order;
// a browser on the PATH still comes first.
// If it regresses, a Mac with Chrome opens pages in the desktop's browser
// without tend's extension, and picking elements for an agent does nothing
// there — the owner's Mac mini, until this.
func TestAMacsChromeIsFoundInItsAppBundle(t *testing.T) {
	defer func(old func() []string) { installedApps = old }(installedApps)
	installedApps = func() []string { return appPaths("/Users/me") }
	have := func(paths ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, p := range paths {
				if p == n {
					return n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	chrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	if got, err := Find("", have(chrome)); err != nil || got != chrome {
		t.Errorf("Chrome in /Applications: %q, %v", got, err)
	}
	edge := "/Users/me/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"
	if got, _ := Find("", have(chrome, edge)); got != edge {
		t.Errorf("Edge before Chrome, as on the PATH, from ~/Applications too: %q", got)
	}
	if got, _ := Find("", have(chrome, "chromium")); got != "chromium" {
		t.Errorf("a browser on the PATH first: %q", got)
	}
	if _, err := Find("", have("/Applications/Brave Browser.app/Contents/MacOS/Brave Browser")); !errors.Is(err, ErrNoBrowser) {
		t.Errorf("Brave's bundle is not one of them: %v", err)
	}
}

// TestTheExtensionIsSetUpForTheUsersOwnBrowser: installing for the user's
// own browser writes the extension to load by hand, a bridge script that
// names the session — a browser the user starts carries none of tend's
// environment — and the host's registration in each browser's own data
// directory that exists, and in no other.
// If it regresses, the extension loaded in the user's Chrome shows "!" and
// never reaches tend, or a profile directory is made for a browser that is
// not installed.
func TestTheExtensionIsSetUpForTheUsersOwnBrowser(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	chrome, edge := filepath.Join(home, "chrome"), filepath.Join(home, "edge")
	if err := os.MkdirAll(chrome, 0o755); err != nil {
		t.Fatal(err)
	}
	own, err := InstallOwn(root, "/opt/tend", "work's", []string{edge, chrome})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(own.Extension, "manifest.json")); err != nil {
		t.Errorf("the extension to load: %v", err)
	}
	script, _ := os.ReadFile(own.Host)
	if info, _ := os.Stat(own.Host); info == nil || info.Mode()&0o111 == 0 ||
		!strings.Contains(string(script), `TEND_BROWSER_SESSION='work'\''s'`) ||
		!strings.Contains(string(script), `'/opt/tend' browser bridge`) {
		t.Errorf("the host script names the session and runs the bridge: %q", script)
	}
	if len(own.Registered) != 1 || own.Registered[0] != chrome {
		t.Errorf("registered in %v, want only %s", own.Registered, chrome)
	}
	raw, err := os.ReadFile(filepath.Join(chrome, "NativeMessagingHosts", HostName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var host struct {
		Path    string   `json:"path"`
		Origins []string `json:"allowed_origins"`
	}
	if err := json.Unmarshal(raw, &host); err != nil {
		t.Fatal(err)
	}
	if host.Path != own.Host || len(host.Origins) != 1 || host.Origins[0] != "chrome-extension://"+ExtensionID+"/" {
		t.Errorf("registration: %+v", host)
	}
	if _, err := os.Stat(edge); err == nil {
		t.Error("a directory was made for a browser that is not here")
	}
}
