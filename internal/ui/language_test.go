package ui

import (
	"strings"
	"testing"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// inPortuguese is a test's screen in Portuguese, put back after it.
func inPortuguese(t *testing.T) {
	t.Helper()
	i18n.Set(i18n.Portuguese)
	t.Cleanup(func() { i18n.Set(i18n.English) })
}

// These are written down before there is a language and translated where they
// are drawn, so the search for i18n.T("...") does not see them.
func TestEveryTableOfTextsIsInPortugueseToo(t *testing.T) {
	var texts []string
	for _, k := range Keys {
		texts = append(texts, k.Help)
	}
	for _, g := range Gestures {
		texts = append(texts, g.Gesture, g.Help)
	}
	texts = append(texts, MCPLegend, companiesClose)
	texts = append(texts, MCPHelp...)
	texts = append(texts, CompanyButtons...)
	texts = append(texts, CompanySpaceButtons...)
	texts = append(texts, contextButtonLabels[:]...)
	texts = append(texts, sessionsButtons[:]...)
	texts = append(texts, issueModes[:]...)
	texts = append(texts, sshFieldLabels[:]...)
	for _, text := range texts {
		if !i18n.Covered(text) {
			t.Errorf("%q has no Portuguese", text)
		}
	}
}

// The buttons are longer in Portuguese. Placed by the English widths, a
// click lands on the one beside the one under the pointer.
func TestAPanelsButtonsAreWhereTheyAreDrawnInPortuguese(t *testing.T) {
	inPortuguese(t)
	theme := DefaultTheme()
	const cols, rows = 120, 40
	rowText := func(g *vt.Grid, r Rect) string {
		var b strings.Builder
		for x := r.X; x < r.X+r.Cols; x++ {
			b.WriteRune(g.Line(r.Y).Cell(x).R)
		}
		return b.String()
	}
	check := func(panel string, g *vt.Grid, r Rect, label string) {
		t.Helper()
		if got, want := rowText(g, r), i18n.T(label); got != want {
			t.Errorf("%s: %q is drawn where %q is clicked", panel, got, want)
		}
		if i18n.T(label) == label {
			t.Errorf("%s: %q is in English", panel, label)
		}
	}

	g := vt.NewGrid(cols, rows, 0)
	companies := &CompaniesView{}
	drawCompanies(g, companies, theme)
	for i, r := range CompaniesLayout(companies, cols, rows).Buttons {
		check("companies", g, r, CompanyButtons[i])
	}
	g = vt.NewGrid(cols, rows, 0)
	sessions := &SessionsView{}
	drawSessions(g, sessions, theme)
	at := SessionsLayout(cols, rows)
	for i, r := range []Rect{at.Resume, at.Delete, at.Close} {
		check("sessions", g, r, sessionsButtons[i])
	}
	g = vt.NewGrid(cols, rows, 0)
	context := &ContextView{}
	drawContextPanel(g, context, theme)
	for i, r := range ContextLayout(context, cols, rows).Buttons {
		check("context", g, r, contextButtonLabels[i])
	}
}

// A space called "files" is somebody's name for it, not tend's word.
func TestNamesAreNotTranslated(t *testing.T) {
	inPortuguese(t)
	menu := SSHMenu("id", "files", false, 0, 0)
	if menu.Title != "files" {
		t.Errorf("a connection called files is titled %q", menu.Title)
	}
	if menu.Items[0].Label != "conectar" {
		t.Errorf("its first item is %q", menu.Items[0].Label)
	}
}
