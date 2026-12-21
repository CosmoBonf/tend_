package explorer

import (
	"testing"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
)

// These are translated where they are drawn, out of sight of the search for
// i18n.T("...") in the code.
func TestEveryTableOfThePanelIsInPortugueseToo(t *testing.T) {
	texts := append([]string{}, helpLines...)
	texts = append(texts, headerNames[:]...)
	texts = append(texts, historyNames[:]...)
	for _, l := range stageLegend {
		texts = append(texts, l.text)
	}
	for _, t := range tools {
		texts = append(texts, t.tip, t.plain)
	}
	texts = append(texts, "settings (,)", "files (1)", "search (2)", "changes (3)", "enter ok, esc cancels",
		"/? enter moves, esc does not", "let go to move ", "let go to copy the paths")
	for _, b := range opButtons {
		for _, w := range b.words {
			if w != "" {
				texts = append(texts, w)
			}
		}
	}
	for _, p := range panelSettings {
		texts = append(texts, p.label)
		for _, o := range p.options {
			texts = append(texts, o.label)
		}
	}
	for _, text := range texts {
		if !i18n.Covered(text) {
			t.Errorf("%q has no Portuguese", text)
		}
	}
}

// The names on the header and the buttons under the list are longer in
// Portuguese: a click has to follow them, and no button may fall off the
// narrowest panel.
func TestThePanelsButtonsFollowTheLanguage(t *testing.T) {
	i18n.Set(i18n.Portuguese)
	t.Cleanup(func() { i18n.Set(i18n.English) })
	at := 1
	for i, name := range headerNames {
		w := runewidth.StringWidth(i18n.In("header", name))
		if got := headerViewAt(at + w - 1); got != View(i) {
			t.Errorf("a click on %q shows view %d", i18n.In("header", name), got)
		}
		at += w + 3
	}
	for cols := 24; cols < 60; cols++ {
		if n := len(layoutOps(cols)); n != len(opButtons) {
			t.Errorf("%d columns: %d buttons of %d", cols, n, len(opButtons))
		}
	}
}

// The question says "digite sim" in Portuguese, and the hand that learnt
// "yes" still types it. Anything else deletes nothing.
func TestDeletingForGoodTakesYesInEitherLanguage(t *testing.T) {
	for typed, want := range map[string]bool{"yes": true, " Sim ": true, "s": false, "y": false, "": false, "não": false} {
		if isYes(typed) != want {
			t.Errorf("%q is %v", typed, !want)
		}
	}
}
