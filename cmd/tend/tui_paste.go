package main

import (
	"bytes"

	"github.com/auth-com-br/tend/internal/proto"
)

// Pastes, as a terminal passes them on: the client's terminal marks a
// paste (bracketed paste, asked for in enterFullScreen), and the client
// hands its text to the pane in focus marked again only when the program
// there asked for bracketed paste itself — what it would get from a
// terminal of its own. A program that did not ask gets the text as typed,
// as every pane did before.
//
// The text goes through the same path as typing (handleTyped), so a
// prompt, a form or a menu that is up takes it as typed text, unmarked;
// only what reaches the pane is marked. A dropped file is the case this
// was made for: the terminal pastes its path, and the remote browser
// (explorer/remote.go) sends what is dropped on it to the other machine —
// unmarked, the path would arrive as keys, and a "q" in it would close it.

var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

// pasteHoldMax bounds a paste waited for: a terminal that never sends the
// end marker has its "paste" let go as typing rather than held forever.
const pasteHoldMax = 8 << 20

// handlePastes splits what came in into typing and pastes, in order,
// holding a paste whose end has not arrived yet.
func (t *tui) handlePastes(data []byte) error {
	if t.pasteHeld != nil {
		data = append(t.pasteHeld, data...)
		t.pasteHeld = nil
	}
	for len(data) > 0 {
		i := bytes.Index(data, pasteStart)
		if i < 0 {
			return t.handleTyped(data)
		}
		if i > 0 {
			if err := t.handleTyped(data[:i]); err != nil {
				return err
			}
		}
		rest := data[i+len(pasteStart):]
		j := bytes.Index(rest, pasteEnd)
		if j < 0 {
			if len(data)-i > pasteHoldMax {
				return t.handleTyped(rest)
			}
			t.pasteHeld = append([]byte(nil), data[i:]...)
			return nil
		}
		t.pasting = true
		err := t.handleTyped(rest[:j])
		t.pasting = false
		if err != nil {
			return err
		}
		data = rest[j+len(pasteEnd):]
	}
	return nil
}

// markPaste is a paste's text for the pane: between the markers when its
// program asked for them, and when the server says which did.
func (t *tui) markPaste(pane uint64, text []byte) []byte {
	if !t.serverHas(proto.FeatureBracketedPaste) {
		return text
	}
	t.mu.Lock()
	wants := false
	for _, p := range t.snap.Panes {
		if p.ID == pane {
			wants = p.BracketedPaste
		}
	}
	t.mu.Unlock()
	if !wants {
		return text
	}
	out := make([]byte, 0, len(text)+len(pasteStart)+len(pasteEnd))
	out = append(out, pasteStart...)
	out = append(out, text...)
	return append(out, pasteEnd...)
}
