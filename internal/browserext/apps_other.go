//go:build !darwin

package browserext

import "path/filepath"

// platformApps is nothing outside a Mac: there the browsers are on the PATH.
func platformApps() []string { return nil }

// platformDataDirs is where the browsers keep their profiles on Linux,
// under ~/.config. Windows registers hosts in the registry, and tend on
// Windows runs under WSL, where this is the Linux of it.
func platformDataDirs(home string) []string {
	base := filepath.Join(home, ".config")
	return []string{
		filepath.Join(base, "chromium"),
		filepath.Join(base, "microsoft-edge"),
		filepath.Join(base, "vivaldi"),
		filepath.Join(base, "google-chrome-for-testing"),
		filepath.Join(base, "google-chrome"),
	}
}
