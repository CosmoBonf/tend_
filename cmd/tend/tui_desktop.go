package main

import (
	"fmt"
	"os"

	"github.com/auth-com-br/tend/internal/explorer"
	"github.com/auth-com-br/tend/internal/ui"
)

// desktopCodeOSC is the private OSC number this client tells tend desktop's
// window where the code pane is with. The window lays its editor over that
// pane's cells, so in the ide layout the editor is where the code is — the
// files on the left, the agent on the right — and not in a column of the
// window's own beside the whole session, which the owner found the wrong
// place. A terminal ignores an OSC it does not know, and the sequence is
// only written under the window (TEND_DESKTOP, which the bridge sets).
const desktopCodeOSC = 7717

// inDesktop is whether this client runs inside tend desktop's window.
var inDesktop = os.Getenv("TEND_DESKTOP") == "1"

// desktopCodeSeq is what to write after a frame for the window to know where
// the code pane's inside is, or "" when that has not changed since the last
// one said. With no code pane in view the place is empty, and the editor
// goes back to a column of the window's own; with something of tend's drawn
// over the panes it is "hidden", and the editor steps out of the way of the
// menu or dialog without moving.
func (t *tui) desktopCodeSeq(frame ui.Frame) string {
	if !inDesktop {
		return ""
	}
	var out string
	// What the bottom shows, for the window's Terminal button to be lit
	// while the terminal is open.
	if bottom := "-" + t.bottomShownLocked(t.tab); bottom != t.desktopBottom {
		t.desktopBottom = bottom
		out += fmt.Sprintf("\x1b]%d;bottom;%s\x1b\\", desktopCodeOSC, bottom[1:])
	}
	if place := desktopCodePlace(frame); place != t.desktopCode {
		t.desktopCode = place
		out += fmt.Sprintf("\x1b]%d;code;%s\x1b\\", desktopCodeOSC, place)
	}
	return out
}

// desktopCodePlace is the code pane's inside as "x,y,cols,rows", zero-based
// cells of the whole screen; "hidden" when something is drawn over it, and
// "" when there is none.
func desktopCodePlace(frame ui.Frame) string {
	if covered(frame) {
		return "hidden"
	}
	for _, p := range frame.Panes {
		if !explorer.IsCodeTitle(p.Title) {
			continue
		}
		in := ui.PaneInner(p.Rect)
		if in.Cols < 10 || in.Rows < 3 {
			return ""
		}
		return fmt.Sprintf("%d,%d,%d,%d", in.X, in.Y, in.Cols, in.Rows)
	}
	return ""
}

// covered is whether anything of tend's is drawn over the panes, where the
// window's editor would hide it. A toast is left out: it is small, goes by
// itself, and hiding the editor for one would make it blink.
func covered(f ui.Frame) bool {
	return len(f.Overlay) > 0 || f.Menu != nil || f.ReleaseNotes != nil || f.About != nil ||
		f.AgentManager != nil || f.MCPManager != nil || f.Sessions != nil || f.Companies != nil ||
		f.Tickets != nil || f.Issues != nil || f.Errors != nil || f.Context != nil ||
		f.SSHForm != nil || f.Navigator != nil || f.WorktreeOpen != nil || f.SideBySide != nil ||
		f.FolderPick != nil
}

// runDesktopCommands does what tend desktop's window asked: its title bar's
// Terminal button opens and hides the terminal at the bottom, as the status
// bar's button does, and its "+" adds one. On the input's goroutine, where
// a key or a click would have done the same.
func (t *tui) runDesktopCommands() error {
	cmds := t.desktopCommands
	t.desktopCommands = nil
	for _, c := range cmds {
		var err error
		switch c {
		case "terminal":
			if t.config.IDELayout() {
				err = t.toggleBottom()
			} else {
				err = t.toggleLog()
			}
		case "new-terminal":
			err = t.newTerminal()
		case "close-code":
			err = t.closeCodeForDesktop()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// closeCodeForDesktop closes the code pane of the tab in view, when the
// window's editor has closed its last file or been put away. Under the
// window the code pane is only the place the editor is laid over; left
// open, it showed the file a second time, in tend's own viewer, once the
// editor was gone — two editors of one file, the owner said, where the
// window should have its own and the terminal its own. The terminal and
// the log under it go back under the agent first, with a bottom's share:
// closed with them under it, they would fill the middle of the tab.
func (t *tui) closeCodeForDesktop() error {
	t.mu.Lock()
	in := t.panesOfTabLocked(t.tab)
	var code, main uint64
	var under []uint64
	for _, p := range t.snap.Panes {
		switch {
		case !in[p.ID]:
		case explorer.IsCodeTitle(p.Title):
			code = p.ID
		case p.Title == explorer.TerminalTitle || explorer.IsLogTitle(p.Title):
			under = append(under, p.ID)
		case p.Agent != "" && main == 0:
			main = p.ID
		}
	}
	t.mu.Unlock()
	if code == 0 {
		return nil
	}
	if main != 0 {
		beside, down, share := main, true, explorer.FurnitureShare
		for _, p := range under {
			if err := t.client.MovePaneShare(p, beside, down, share); err != nil {
				return err
			}
			beside, down, share = p, false, 0
		}
	}
	if err := t.client.ClosePane(code); err != nil {
		return err
	}
	return t.refresh()
}
