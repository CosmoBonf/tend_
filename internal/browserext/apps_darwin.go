package browserext

import (
	"os"
	"path/filepath"
)

// platformApps is a Mac's browsers in their app bundles.
func platformApps() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return appPaths(home)
}

// platformDataDirs is where a Mac's browsers keep their profiles.
func platformDataDirs(home string) []string {
	base := filepath.Join(home, "Library", "Application Support")
	return []string{
		filepath.Join(base, "Chromium"),
		filepath.Join(base, "Microsoft Edge"),
		filepath.Join(base, "Vivaldi"),
		filepath.Join(base, "Google", "Chrome for Testing"),
		filepath.Join(base, "Google", "Chrome"),
	}
}
