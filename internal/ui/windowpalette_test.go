package ui

import (
	"testing"

	"github.com/auth-com-br/tend/internal/config"
)

// TestTheWindowGetsTheThemesColoursAndKeepsItsOwnForTheTerminals: tend
// desktop colours its window from the theme chosen on the settings screen —
// catppuccin's accent, a [ui.theme.custom] override over it, auto_switch's
// light theme for a light window — and the "terminal" theme, whose colours
// are the terminal's, gives the window none. If it regresses, the window
// keeps one look whatever theme is picked, or is painted black where the
// terminal's own colours were meant.
func TestTheWindowGetsTheThemesColoursAndKeepsItsOwnForTheTerminals(t *testing.T) {
	if got := WindowPalette(config.Theme{Name: "catppuccin"}, false)["accent"]; got != "#89b4fa" {
		t.Errorf("catppuccin's accent = %q, want #89b4fa", got)
	}
	custom := config.Theme{Name: "catppuccin", Custom: config.CustomColors{All: map[string]string{"accent": "#ff0000"}}}
	if got := WindowPalette(custom, false)["accent"]; got != "#ff0000" {
		t.Errorf("an overridden accent = %q, want #ff0000", got)
	}
	auto := config.Theme{AutoSwitch: true}
	if dark, light := WindowPalette(auto, false)["panel_bg"], WindowPalette(auto, true)["panel_bg"]; dark == light || light != "#eff1f5" {
		t.Errorf("auto_switch gave %q dark and %q light; want latte's #eff1f5 for light", dark, light)
	}
	if got := WindowPalette(config.Theme{Name: "terminal"}, false); len(got) != 0 {
		t.Errorf("the terminal theme gave the window %v, want nothing", got)
	}
	if got := WindowPalette(config.Theme{}, false); len(got) != 0 {
		t.Errorf("no theme gave the window %v, want nothing", got)
	}
}
