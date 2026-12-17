package main

import (
	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/proto"
)

// The bottom of the ide layout: a terminal under the code, which the status
// bar's "▴ terminal" opens and hides, and the live log (tui_log.go), which
// "⇄ log" beside it turns the same place into, and back — as the sidebar's
// list turns from the spaces to the ssh connections.
//
// Hidden is not closed. A server started in the terminal goes on running
// with the log in its place or with neither shown, as in an editor: the
// pane stays in the tab, and this client draws the tab without it. Which
// is shown is therefore this client's, and a client in the classic layout
// sees them all.

// bottomHidden is the choice of showing neither.
const bottomHidden = "hidden"

// bottomPanesLocked is the terminal and the log of a tab, drawn or not, or
// zero for one there is not.
func (t *tui) bottomPanesLocked(tab uint64) (terminal, log uint64) {
	in := t.panesOfTabLocked(tab)
	if opened := t.logPanes[tab]; in[opened] {
		log = opened
	}
	for _, p := range t.snap.Panes {
		switch {
		case !in[p.ID]:
		case p.Title == explorer.TerminalTitle:
			terminal = p.ID
		case log == 0 && explorer.IsLogTitle(p.Title):
			log = p.ID
		}
	}
	return terminal, log
}

// bottomShownLocked is which of the two a tab shows: explorer's title of
// it, or "". Until this client has chosen, what there is is shown.
func (t *tui) bottomShownLocked(tab uint64) string {
	terminal, log := t.bottomPanesLocked(tab)
	want := t.bottom[tab]
	switch {
	case want == bottomHidden:
		return ""
	case terminal != 0 && (want != explorer.LogTitle || log == 0):
		return explorer.TerminalTitle
	case log != 0:
		return explorer.LogTitle
	}
	return ""
}

// withoutHidden takes the bottom pane not shown out of a tab's layout.
func (t *tui) withoutHidden(tab uint64, layout proto.TabLayoutResult) proto.TabLayoutResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.config.IDELayout() {
		return layout
	}
	terminal, log := t.bottomPanesLocked(tab)
	shown := t.bottomShownLocked(tab)
	if terminal != 0 && shown != explorer.TerminalTitle {
		layout.Panes = absorb(layout.Panes, terminal)
	}
	if log != 0 && shown != explorer.LogTitle {
		layout.Panes = absorb(layout.Panes, log)
	}
	return layout
}

// absorb takes a pane out of a layout and gives its room to the panes along
// one of its sides: those beside it first, so the terminal and the log,
// which share a row, each have all of it when shown alone, and then those
// above or below. In a layout made by splitting there is always a side whose
// panes end exactly where it does; a pane with none, alone in its tab, stays.
func absorb(panes []proto.PaneRect, hidden uint64) []proto.PaneRect {
	var h proto.PaneRect
	for _, r := range panes {
		if r.Pane == hidden {
			h = r
		}
	}
	if h.Pane == 0 {
		return panes
	}
	type side struct {
		touches func(r proto.PaneRect) bool
		rows    bool // the side runs down the pane, so heights add up to it
		grow    func(r *proto.PaneRect)
	}
	for _, s := range []side{
		{func(r proto.PaneRect) bool { return r.X+r.Cols == h.X }, true, func(r *proto.PaneRect) { r.Cols += h.Cols }},
		{func(r proto.PaneRect) bool { return r.X == h.X+h.Cols }, true, func(r *proto.PaneRect) { r.X, r.Cols = h.X, r.Cols+h.Cols }},
		{func(r proto.PaneRect) bool { return r.Y+r.Rows == h.Y }, false, func(r *proto.PaneRect) { r.Rows += h.Rows }},
		{func(r proto.PaneRect) bool { return r.Y == h.Y+h.Rows }, false, func(r *proto.PaneRect) { r.Y, r.Rows = h.Y, r.Rows+h.Rows }},
	} {
		covered, want := 0, h.Cols
		if s.rows {
			want = h.Rows
		}
		within := func(r proto.PaneRect) bool {
			if s.rows {
				return s.touches(r) && r.Y >= h.Y && r.Y+r.Rows <= h.Y+h.Rows
			}
			return s.touches(r) && r.X >= h.X && r.X+r.Cols <= h.X+h.Cols
		}
		for _, r := range panes {
			if r.Pane != hidden && within(r) {
				if s.rows {
					covered += r.Rows
				} else {
					covered += r.Cols
				}
			}
		}
		if covered != want {
			continue
		}
		out := make([]proto.PaneRect, 0, len(panes)-1)
		for _, r := range panes {
			if r.Pane == hidden {
				continue
			}
			if within(r) {
				s.grow(&r)
			}
			out = append(out, r)
		}
		return out
	}
	return panes
}

// bottomButtonsLocked is what the status bar's buttons say: the one that
// opens and hides, and the one that turns it into the other.
func (t *tui) bottomButtonsLocked() (toggle, turn string) {
	switch t.bottomShownLocked(t.tab) {
	case explorer.TerminalTitle:
		return "▾ " + i18n.T(explorer.TerminalTitle), "⇄ " + i18n.T(explorer.LogTitle)
	case explorer.LogTitle:
		return "▾ " + i18n.T(explorer.LogTitle), "⇄ " + i18n.T(explorer.TerminalTitle)
	}
	return "▴ " + i18n.T(explorer.TerminalTitle), "⇄ " + i18n.T(explorer.LogTitle)
}

// toggleBottom is the status bar's "▴ terminal": it hides what is at the
// bottom, or brings back what was there.
func (t *tui) toggleBottom() error {
	t.mu.Lock()
	shown := t.bottomShownLocked(t.tab)
	if shown != "" {
		t.chooseBottomLocked(t.tab, bottomHidden)
	}
	t.mu.Unlock()
	if shown != "" {
		return t.refresh()
	}
	return t.showBottom(explorer.TerminalTitle)
}

// turnBottom is "⇄ log" and "⇄ terminal": the other one in the same place.
func (t *tui) turnBottom() error {
	t.mu.Lock()
	shown := t.bottomShownLocked(t.tab)
	t.mu.Unlock()
	if shown == explorer.LogTitle {
		return t.showBottom(explorer.TerminalTitle)
	}
	return t.showBottom(explorer.LogTitle)
}

func (t *tui) chooseBottomLocked(tab uint64, which string) {
	if t.bottom == nil {
		t.bottom = map[uint64]string{}
	}
	t.bottom[tab] = which
}

// showBottom shows the terminal or the log at the bottom of the tab,
// opening it when there is none. The terminal takes the keyboard, being for
// typing in; the log leaves it where it was.
func (t *tui) showBottom(which string) error {
	t.mu.Lock()
	if t.logToggling || t.tab == 0 {
		t.mu.Unlock()
		return nil // the last click is still being carried out
	}
	t.logToggling = true
	tab, focus := t.tab, t.focus
	terminal, log := t.bottomPanesLocked(tab)
	t.chooseBottomLocked(tab, which)
	pane, other := terminal, log
	spec := proto.PaneSpec{Command: t.paneShell(), Title: which}
	if which == explorer.LogTitle {
		pane, other = log, terminal
		spec.Command = logCommand
	}
	target, rows, work := t.bottomTargetLocked()
	// Where the work is, not where the pane split is: the code pane's
	// program was started in the project, and the log's in none.
	spec.DirOf = work
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.logToggling = false
		t.mu.Unlock()
	}()

	if pane == 0 {
		direction := "rows"
		if other != 0 {
			target, direction = other, "columns"
		}
		if target == 0 {
			return nil
		}
		created, err := t.client.SplitPane(target, direction, spec)
		if err != nil {
			if t.reportStaleServer(err) {
				return nil
			}
			return err
		}
		pane = created
		// Named, so a shell that titles its terminal does not rename it out
		// of being found.
		if err := t.client.RenamePane(created, which); err != nil {
			return err
		}
		if half := rows / 2; other == 0 && half > logRows {
			area := t.adjustArea()
			_ = t.client.AdjustSplit(created, "up", logRows-half, area.Cols, area.Rows)
		}
	}
	t.mu.Lock()
	if which == explorer.TerminalTitle {
		t.focus = pane
	} else if focus != 0 {
		t.focus = focus
	}
	t.mu.Unlock()
	return t.refresh()
}

// bottomTargetLocked is the pane the bottom goes under, how tall it is, and
// the pane whose directory a terminal starts in: under the code when it is
// shown, and otherwise under the agent or whatever the tab is for.
func (t *tui) bottomTargetLocked() (target uint64, rows int, work uint64) {
	info := paneInfo(&t.snap)
	score := -1
	for _, r := range t.rects {
		p := info[r.Pane]
		switch {
		case explorer.IsCodeTitle(p.Title):
			target, rows = r.Pane, r.Rows
			continue
		case p.Title == filesTitle, p.Title == explorer.TerminalTitle, explorer.IsLogTitle(p.Title):
			continue
		}
		s := 0
		if p.Agent != "" {
			s += 2
		}
		if r.Pane == t.focus {
			s++
		}
		if s > score {
			work, score = r.Pane, s
		}
	}
	if target == 0 {
		target = work
		for _, r := range t.rects {
			if r.Pane == target {
				rows = r.Rows
			}
		}
	}
	return target, rows, work
}
