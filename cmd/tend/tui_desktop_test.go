package main

import (
	"testing"

	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/ui"
)

// TestTheDesktopWindowIsToldWhereTheCodePaneIs: under tend desktop the
// client says where the inside of the code pane is, so the window lays its
// editor over it, between the files and the agent; it says "hidden" while a
// dialog is drawn over the panes, and nothing at all when the place has not
// changed. If it regresses, the editor opens in a column at the window's
// right, beside the whole session, or covers tend's own menus.
func TestTheDesktopWindowIsToldWhereTheCodePaneIs(t *testing.T) {
	was := inDesktop
	inDesktop = true
	t.Cleanup(func() { inDesktop = was })

	frame := ui.Frame{Panes: []ui.Pane{
		{ID: 1, Title: "agent", Rect: ui.Rect{X: 70, Y: 1, Cols: 40, Rows: 30}},
		{ID: 2, Title: explorer.CodeTitle + " · main.go", Rect: ui.Rect{X: 30, Y: 1, Cols: 40, Rows: 30}},
	}}
	tu := &tui{}
	// The first frame says what the bottom shows too: nothing, here.
	if got, want := tu.desktopCodeSeq(frame), "\x1b]7717;bottom;\x1b\\\x1b]7717;code;31,2,38,28\x1b\\"; got != want {
		t.Fatalf("the code pane's inside: %q, want %q", got, want)
	}
	if got := tu.desktopCodeSeq(frame); got != "" {
		t.Errorf("said again with nothing changed: %q", got)
	}
	frame.Overlay = []string{"settings"}
	if got, want := tu.desktopCodeSeq(frame), "\x1b]7717;code;hidden\x1b\\"; got != want {
		t.Errorf("under a dialog: %q, want %q", got, want)
	}
	frame.Overlay = nil
	frame.Panes = frame.Panes[:1]
	if got, want := tu.desktopCodeSeq(frame), "\x1b]7717;code;\x1b\\"; got != want {
		t.Errorf("with no code pane: %q, want %q", got, want)
	}

	inDesktop = false
	tu = &tui{}
	if got := tu.desktopCodeSeq(frame); got != "" {
		t.Errorf("written in a plain terminal: %q", got)
	}
}
