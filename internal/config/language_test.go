package config

import (
	"strings"
	"testing"
)

// The language is written by the settings screen and by hand, so the ways a
// person writes it are read, and one tend does not have is refused by name
// rather than shown as English without a word.
func TestTheLanguageOfTheInterface(t *testing.T) {
	for written, want := range map[string]string{"": "en", "en": "en", "pt-BR": "pt-BR", "pt_br": "pt-BR", "pt": "pt-BR"} {
		cfg, err := parse("[ui]\nlanguage = \""+written+"\"\n", "x")
		if err != nil {
			t.Fatalf("%q: %v", written, err)
		}
		if got := cfg.Language(); got != want {
			t.Errorf("%q is %q, want %q", written, got, want)
		}
	}
	if _, err := parse("[ui]\nlanguage = \"klingon\"\n", "x"); err == nil || !strings.Contains(err.Error(), "ui.language") {
		t.Errorf("a language there is not: %v", err)
	}
}
