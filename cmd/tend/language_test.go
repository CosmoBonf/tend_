//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/i18n"
)

// The settings screen and the toolbar hold their words in tables, translated
// where they are drawn.
func TestTheSettingsAndTheToolbarAreInPortugueseToo(t *testing.T) {
	texts := []string{onboardingContinue}
	for _, label := range toolLabels {
		texts = append(texts, label)
	}
	for _, row := range settingRows {
		texts = append(texts, row.label)
		if row.key == "name" || row.key == "language" {
			continue // a theme's name, and a language's, are the same in both
		}
		for _, c := range row.choices {
			texts = append(texts, c.label)
		}
	}
	for _, text := range texts {
		if !i18n.Covered(text) {
			t.Errorf("%q has no Portuguese", text)
		}
	}
}

// The language is the first row, with each language in its own words: it is
// how somebody who cannot read the rest gets out of it.
func TestTheLanguageIsTheFirstSetting(t *testing.T) {
	row := settingRows[0]
	if row.key != "language" || len(row.choices) != len(i18n.Languages) {
		t.Fatalf("the first setting is %q with %d choices", row.key, len(row.choices))
	}
	var cfg config.Config
	if got := row.value(cfg); got != row.choices[0].toml {
		t.Errorf("with nothing written the language is %s, and the first choice is %s", got, row.choices[0].toml)
	}
}

// Choosing Portuguese on the settings screen turns the whole screen over at
// once, the files panel in its own process included, is written to the file,
// and goes back the same way. A space's name stays as it was written.
func TestChoosingPortugueseInTheSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "tend.toml")
	if err := os.WriteFile(configPath, []byte("# mine\n[ui]\nsidebar = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withConfig(t, configPath)
	// The panel is this build's, not whatever tend is installed here.
	tend := buildBinary(t)
	t.Setenv("TEND_BIN_PATH", tend)
	t.Setenv("PATH", filepath.Dir(tend)+string(os.PathListSeparator)+os.Getenv("PATH"))
	a := startSessionIn(t, 130, 30, t.TempDir())
	a.waitForScreen(t, "the files panel in English", func(s string) bool {
		return strings.Contains(s, "spaces") && strings.Contains(s, "files │ search")
	})

	a.send(t, "\x02s")
	a.waitForScreen(t, "the language row", func(s string) bool { return strings.Contains(s, "▸ language") })
	a.send(t, "l")
	a.waitForScreen(t, "the settings in Portuguese", func(s string) bool {
		return strings.Contains(s, "▸ idioma") && strings.Contains(s, "[Português]") && strings.Contains(s, "configurações")
	})
	written, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), `language = "pt-BR"`) || !strings.Contains(string(written), "# mine") {
		t.Errorf("the file is:\n%s", written)
	}
	a.send(t, "q")
	a.waitForScreen(t, "the sidebar and the files panel in Portuguese", func(s string) bool {
		return strings.Contains(s, "espaços") && strings.Contains(s, "arquivos │ buscar") && strings.Contains(s, "main")
	})

	a.send(t, "\x02s")
	a.waitForScreen(t, "the language row again", func(s string) bool { return strings.Contains(s, "▸ idioma") })
	a.send(t, "h")
	a.waitForScreen(t, "the settings in English again", func(s string) bool {
		return strings.Contains(s, "▸ language") && strings.Contains(s, "[English]")
	})
}

// With Portuguese in the file the client starts in it, rather than only
// turning to it when the settings are next read.
func TestAClientStartsInTheLanguageOfItsSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "tend.toml")
	if err := os.WriteFile(configPath, []byte("onboarding = false\n[ui]\nlanguage = \"pt-BR\"\n[files]\nauto_open = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withConfig(t, configPath)
	a := startSessionIn(t, 130, 40, t.TempDir())
	a.waitForScreen(t, "the sidebar in Portuguese", func(s string) bool { return strings.Contains(s, "espaços") })
	a.send(t, "\x02?")
	a.waitForScreen(t, "the help in Portuguese", func(s string) bool { return strings.Contains(s, "dividir ao lado") })
}
