package main

import (
	"strings"
	"time"

	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/session"
	"github.com/auth-com-br/tend/internal/ui"
)

// The "ide" layout ([ui] layout = "ide"): tend's own, after VS Code, at the
// owner's request. The files panel sits at the top of the sidebar, where
// the spaces are in the classic layout, and the spaces under it, where the
// agents are, each with its agents beneath it.
//
// The session knows nothing of it. The panel is the pane docked on the
// tab's edge that it always was, so a client in the classic layout on the
// same session sees the tab as ever; this one draws that pane elsewhere and
// gives the room it had to the others. That is also why it needs nothing of
// the server, and a server from before it will do.

// tabLayout is where a tab's panes go in area, and the files panel's pane
// when it is drawn in the sidebar rather than in the area, or zero. The
// panel's rectangle is relative to the area as the rest are, which puts it
// at a negative column.
func (t *tui) tabLayout(tab uint64, area ui.Rect) (proto.TabLayoutResult, uint64, error) {
	t.mu.Lock()
	panel := t.filesOfTabLocked(tab)
	ide := t.config.IDELayout() && panel != 0
	cols := max(t.asideCols, area.Cols)
	t.mu.Unlock()

	if ide {
		// The panel takes a share of whatever width the tab is laid out at,
		// so the tab is laid out wider, until what is left beside the panel
		// is the area. Each column more gives the panel or the rest one, so
		// asking again with what was missing arrives; the width it arrived
		// at is kept, and is right the first time until something changes.
		for range 12 {
			layout, err := t.client.TabLayout(tab, cols, area.Rows)
			if err != nil {
				return layout, 0, err
			}
			rest, shift, ok := withoutPanel(layout.Panes, panel, cols, area.Rows)
			if !ok {
				break
			}
			if rest != area.Cols {
				cols = max(cols+area.Cols-rest, area.Cols)
				continue
			}
			return t.placeAside(tab, layout, panel, cols, shift, area), panel, nil
		}
	}
	layout, err := t.client.TabLayout(tab, area.Cols, area.Rows)
	if err != nil {
		return layout, 0, err
	}
	if ide {
		// Alone in the tab, or with a pane moved over or under it: its room
		// goes to whoever is next to it, or stays empty. It used to be
		// drawn in the tab then, so closing the last pane of work moved the
		// files into the middle of the screen.
		if len(layout.Panes) > 1 {
			layout.Panes = absorb(layout.Panes, panel)
		}
		return t.placeAside(tab, layout, panel, 0, 0, area), panel, nil
	}
	t.mu.Lock()
	t.asideCols = 0
	t.mu.Unlock()
	return t.withoutHidden(tab, layout), 0, nil
}

// withoutPanel is how many columns a layout leaves beside the panel, and
// how far left the rest move when it is taken out. It is not ok when the
// panel is not down one edge of the tab, as after a pane was moved beside
// it, or is alone there.
func withoutPanel(panes []proto.PaneRect, panel uint64, cols, rows int) (rest, shift int, ok bool) {
	if len(panes) < 2 {
		return 0, 0, false
	}
	for _, r := range panes {
		if r.Pane != panel {
			continue
		}
		if r.Rows != rows || r.X != 0 && r.X+r.Cols != cols {
			return 0, 0, false
		}
		if r.X == 0 {
			shift = r.Cols
		}
		return cols - r.Cols, shift, true
	}
	return 0, 0, false
}

// placeAside moves the panel out of a layout and into the sidebar. With the
// sidebar hidden, or too short for it, the panel is out of sight with it.
func (t *tui) placeAside(tab uint64, layout proto.TabLayoutResult, panel uint64, cols, shift int, area ui.Rect) proto.TabLayoutResult {
	var out proto.TabLayoutResult
	for _, r := range layout.Panes {
		if r.Pane != panel {
			r.X -= shift
			out.Panes = append(out.Panes, r)
		}
	}
	out = t.withoutHidden(tab, out)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asideCols = cols
	at := ui.SidebarPanelRect(ui.Frame{
		Sidebar: t.sidebar, SidebarWidth: t.sidebarWidthLocked(), SidebarSplit: t.sidebarSplit,
		Toolbar: t.toolbarLocked(), OneList: true, FilesAside: true,
	}, t.cols, t.rows)
	if at.Rows > 0 {
		// Last, so the pane focused when nothing else says is one of work.
		out.Panes = append(out.Panes, proto.PaneRect{
			Pane: panel, X: at.X - area.X, Y: at.Y - area.Y, Cols: at.Cols, Rows: at.Rows,
		})
	}
	return out
}

// filesOfTabLocked is the files panel's pane in a tab as the session has
// it, drawn or not, or zero.
func (t *tui) filesOfTabLocked(tab uint64) uint64 {
	in := t.panesOfTabLocked(tab)
	for _, p := range t.snap.Panes {
		if in[p.ID] && p.Title == filesTitle {
			return p.ID
		}
	}
	return 0
}

// panesOfTabLocked is a tab's panes as the session has them.
func (t *tui) panesOfTabLocked(tab uint64) map[uint64]bool {
	in := map[uint64]bool{}
	for _, w := range t.snap.Workspaces {
		for _, tb := range w.Tabs {
			if tb.ID == tab {
				for _, id := range tb.Panes {
					in[id] = true
				}
			}
		}
	}
	return in
}

// filesOnRightLocked is the edge a new panel is docked on. The ide layout
// takes it off either, but left is where a client without it, or the
// panel's neighbour by the keyboard, would look for it.
func (t *tui) filesOnRightLocked() bool {
	return !t.config.IDELayout() && !t.config.FilesOnLeft()
}

// adjustArea is the size a divider is moved at: the one the tab was laid
// out at, which is wider than the area while the panel is out of it.
// Measured against the area, a divider would run ahead of the pointer.
func (t *tui) adjustArea() ui.Rect {
	t.mu.Lock()
	defer t.mu.Unlock()
	area := t.layoutAreaLocked()
	if t.filesAside != 0 && t.asideCols > 0 {
		area.Cols = t.asideCols
	}
	return area
}

// spaceAgentRows is the agents running in a space, a line each under it: in
// the ide layout they have no list of their own. The space's own mark says
// the most urgent thing in it; these say whose it is.
func (t *tui) spaceAgentRows(src spaceSource, w proto.WorkspaceInfo, depth int) []ui.SidebarRow {
	if !t.config.IDELayout() {
		return nil
	}
	info := paneInfo(src.snap)
	var rows []ui.SidebarRow
	var tabs []string
	for _, tab := range w.Tabs {
		for _, id := range tab.Panes {
			p := info[id]
			if p.Agent == "" {
				continue
			}
			label := p.Agent
			if state := displayState(p); p.Running && state != "" {
				label += " · " + state
			}
			rows = append(rows, ui.SidebarRow{
				Kind: ui.SidebarAgent, Label: label, Depth: depth,
				Symbols: t.config.UI.StatusIndicators == "symbols",
				Pane:    id, Tab: tab.ID, Workspace: w.ID,
				State: displayState(p), Running: p.Running,
				Machine: src.machine, Stale: src.stale,
			})
			tabs = append(tabs, orDash(tab.Name))
		}
	}
	if len(rows) > 1 {
		// Which of them is which, and which is the one in view. Alone, its
		// space's band says it.
		for i := range rows {
			rows[i].Label = tabs[i] + " · " + rows[i].Label
			rows[i].Active = src.machine == "" && rows[i].Pane == t.focus
		}
	}
	return rows
}

// swapsIntoAside is whether swapping a pane to a side would swap it with
// the files panel while that is in the sidebar: the server knows it only as
// the pane on the tab's edge, and would put the work in its narrow place.
func (t *tui) swapsIntoAside(side string, focus uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.filesAside == 0 {
		return false
	}
	if focus == t.filesAside {
		return true
	}
	rects := make([]session.PaneRect, 0, len(t.rects))
	for _, r := range t.rects {
		if r.Pane != t.filesAside {
			rects = append(rects, session.PaneRect{
				Pane: session.PaneID(r.Pane),
				Rect: session.Rect{X: r.X, Y: r.Y, W: r.Cols, H: r.Rows},
			})
		}
	}
	for _, s := range []session.Side{session.Left, session.Right, session.Up, session.Down} {
		if s.String() == side {
			_, ok := session.Neighbor(rects, session.PaneID(focus), s)
			return !ok
		}
	}
	return false
}

// closeAgain is how long the second press has to come to close an agent.
const closeAgain = 4 * time.Second

// closePage is "close pane" in the ide layout, when it is not simply the
// pane that goes; it reports whether it saw to it. The code opens by itself
// and leaves the focus with the agent, so the key meant for the file on
// screen ended the agent, and the next press the space. A file's tab goes
// first, from the agent's pane or the code's, and the pane stays, as an
// editor's does; an editor is never closed from outside, since what was
// typed there would be lost; and the key asks twice for an agent, or one
// press too many on the tabs would still end it.
func (t *tui) closePage(pane uint64, byKey bool) (bool, error) {
	t.mu.Lock()
	if !t.config.IDELayout() {
		t.mu.Unlock()
		return false, nil
	}
	info := paneInfo(&t.snap)
	at := info[pane]
	page := uint64(0)
	switch {
	case explorer.IsCodeTitle(at.Title):
		page = pane
	case byKey && at.Title != filesTitle && at.Title != explorer.TerminalTitle && !explorer.IsLogTitle(at.Title):
		for _, r := range t.rects {
			if title := info[r.Pane].Title; explorer.IsCodeTitle(title) && title != explorer.CodeTitle {
				page = r.Pane
			}
		}
	}
	title := info[page].Title
	asked := t.closeAsked == pane && time.Since(t.closeAskedAt) < closeAgain
	if page == 0 && byKey && at.Agent != "" && at.Running && !asked {
		t.closeAsked, t.closeAskedAt = pane, time.Now()
		t.mu.Unlock()
		t.setMessage(i18n.T("this closes ")+at.Agent+i18n.T(": press again to close it"), true)
		return true, nil
	}
	t.mu.Unlock()
	switch {
	case page == 0:
		return false, nil
	case strings.HasPrefix(title, explorer.CodeEditing):
		t.setMessage(i18n.T("a file is open in the editor: save and leave it first"), true)
		t.focusPane(page)
		return true, nil
	case title != explorer.CodeTitle:
		return true, t.client.SendInput(page, []byte(explorer.CloseSequence()))
	case byKey:
		t.setMessage(i18n.T("no file open here: right-click, close pane gives its room away"), false)
		return true, nil
	}
	return false, nil
}
