package main

import "errors"

// runDesktopBridge has nothing to run on Windows: tend runs inside WSL there,
// and tend desktop on Windows starts the bridge of the tend in WSL.
func runDesktopBridge([]string) error {
	return errors.New("desktop-bridge runs where tend runs: on Windows, inside WSL")
}
