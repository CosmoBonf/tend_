//go:build unix

package main

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/ui"
)

// tend's settings screen (settingsui.go) for tend desktop's window: the same
// rows, the same choices, written to the same file by the same config.Set.
// The window lists what this answers rather than a list of its own, so a
// setting added to the screen is in the window too, and a choice made in
// one is what the other reads.

type desktopSettingsAsk struct {
	Op string `json:"op"`
	// Light is whether the window is in a light appearance, for a theme
	// with auto_switch on, as the terminal's background is for tend's.
	Light bool `json:"light"`
	// ID and Value name the row and the choice set: ID is section.key, or
	// the hooks row's label; Value the choice as written in the file.
	ID    string `json:"id"`
	Value string `json:"value"`
}

// desktopSettingRow is one row as the window shows it.
type desktopSettingRow struct {
	ID      string              `json:"id"`
	Label   string              `json:"label"`
	Group   string              `json:"group"`
	Current string              `json:"current"`
	Choices []desktopSettingOpt `json:"choices"`
}

type desktopSettingOpt struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// desktopSettingRows is the screen's rows as openSettings puts them
// together, for a client on this machine: the window always is.
func desktopSettingRows(cfg config.Config) []settingRow {
	rows := append([]settingRow(nil), settingRows...)
	at := slices.IndexFunc(rows, func(r settingRow) bool { return r.key == "width" && r.section == "files" }) + 1
	rows = slices.Insert(rows, at, editorRows(false, cfg.Files.Editor)...)
	return append(rows, integrationRows(false)...)
}

func settingID(r settingRow) string {
	if r.section == "" {
		return r.label
	}
	return r.section + "." + r.key
}

// settingGroup is where a row is in the window: the language and the theme
// are the window's too; the hooks are the agents'; the rest is how tend's
// terminal looks and behaves, which the window shows apart so nobody
// expects a sidebar setting to move the window's.
func settingGroup(r settingRow) string {
	switch {
	case r.apply != nil:
		return "agents"
	case r.key == "language" || r.section == "ui.theme":
		return "both"
	case r.section == "notify" || r.section == "sound" || r.section == "server":
		return "session"
	}
	return "terminal"
}

func desktopSettings(raw json.RawMessage) (any, error) {
	var a desktopSettingsAsk
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	// Read again each time: a setting changed on tend's settings screen,
	// or in the file by hand, reaches the window at its next look.
	cfg, _ := config.LoadLenient()
	switch a.Op {
	case "":
		return map[string]any{
			"language": cfg.Language(),
			"theme":    cfg.UI.Theme.Name,
			"palette":  ui.WindowPalette(cfg.UI.Theme, a.Light),
		}, nil
	case "list":
		// The labels in the language set, as tend's screen shows them.
		i18n.Set(cfg.Language())
		var out []desktopSettingRow
		for _, r := range desktopSettingRows(cfg) {
			row := desktopSettingRow{ID: settingID(r), Label: i18n.T(r.label), Group: settingGroup(r), Current: r.value(cfg)}
			for _, c := range r.choices {
				row.Choices = append(row.Choices, desktopSettingOpt{Label: i18n.T(c.label), Value: c.toml})
			}
			out = append(out, row)
		}
		path, _ := config.Path()
		return map[string]any{"rows": out, "path": path}, nil
	case "set":
		i18n.Set(cfg.Language())
		for _, r := range desktopSettingRows(cfg) {
			if settingID(r) != a.ID {
				continue
			}
			at := slices.IndexFunc(r.choices, func(c settingChoice) bool { return c.toml == a.Value })
			if at < 0 {
				return nil, fmt.Errorf("%s cannot be %s", r.label, a.Value)
			}
			if r.apply != nil {
				said, err := r.apply(r.choices[at])
				return map[string]any{"said": said}, err
			}
			if err := config.Set(r.section, r.key, a.Value); err != nil {
				return nil, err
			}
			return map[string]any{"said": i18n.T(r.label) + ": " + i18n.T(r.choices[at].label)}, nil
		}
		return nil, fmt.Errorf("no setting %s", a.ID)
	}
	return nil, fmt.Errorf("settings: no %q", a.Op)
}
