package explorer

import (
	"path/filepath"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/vt"
)

// A new file's or folder's name, and a new name, are typed in the tree, on
// the row where the entry is or will be, as VS Code's explorer has it; they
// were asked on the bottom line, away from where the eye was. A question
// that is not a name — delete? move where? — stays there.

// inlineEdit is a name being typed in the tree: for a new entry in dir, or
// for node, being renamed.
type inlineEdit struct {
	on     bool
	dir    string
	folder bool
	node   *Node
}

// inlineCursor is where the terminal's cursor goes while a name is typed in
// the tree, worked out as the row is drawn; ok is whether it was.
type inlineCursor struct {
	x, y int
	ok   bool
}

// inlineNew types a new entry's name in the tree, at the top of dir, which
// is opened so its row is among the others.
func (m *Model) inlineNew(dir string, folder bool) {
	if dir != m.tree.Root {
		n := m.tree.Reveal(filepath.ToSlash(m.relToRoot(dir)), m.git)
		if n == nil || !n.Dir {
			return // outside what the tree shows: asked on the bottom line
		}
		if !n.Expanded {
			m.tree.Toggle(n, m.git)
		}
		m.layout()
	}
	m.prompt.inline = inlineEdit{on: true, dir: dir, folder: folder}
}

// inlinePlace is where the name is typed: at is the row in the tree, with
// a new entry's row counted in, at the depth of what is in dir.
type inlinePlaceT struct {
	ok     bool
	at     int
	depth  int
	folder bool
	rename *Node
}

func (m *Model) inlinePlace() inlinePlaceT {
	e := m.prompt.inline
	if m.mode != modePrompt || !e.on {
		return inlinePlaceT{}
	}
	if e.node != nil {
		at := m.rowOf(e.node)
		return inlinePlaceT{ok: at >= 0, at: at, depth: e.node.Depth, folder: e.node.Dir, rename: e.node}
	}
	if e.dir == m.tree.Root {
		return inlinePlaceT{ok: true, at: 0, depth: 0, folder: e.folder}
	}
	for i, n := range m.fileRows {
		if n.Dir && m.tree.Path(n) == e.dir {
			return inlinePlaceT{ok: true, at: i + 1, depth: n.Depth + 1, folder: e.folder}
		}
	}
	return inlinePlaceT{}
}

// drawInlineRow draws the row a name is typed on: the entry's marker and
// icon, then the name in a box, its end in view.
func (m *Model) drawInlineRow(g *vt.Grid, y int, p inlinePlaceT) {
	x := 2 * p.depth
	marker := "  "
	if p.folder {
		marker = "▸ "
	}
	x = put(g, x, y, marker, styleDim, m.cols)
	probe := &Node{Name: m.prompt.text, Dir: p.folder, Depth: p.depth}
	if p.rename != nil {
		probe = &Node{Name: m.prompt.text, Rel: p.rename.Rel, Dir: p.rename.Dir, Link: p.rename.Link, Expanded: p.rename.Expanded, Depth: p.depth}
	}
	if icon, style := iconFor(probe, m.settings.Icons); icon != "" {
		x = put(g, x, y, icon, style, m.cols-3)
	}
	box := vt.Style{FG: pillFG, BG: pillBG}
	end := m.cols - 1
	fill(g, y, x, end, box)
	text := m.prompt.text
	room := end - x - 1
	for room > 0 && runewidth.StringWidth(text) > room {
		_, size := firstRune(text)
		text = text[size:]
	}
	cx := put(g, x, y, text, box, end)
	m.inlineCursor = inlineCursor{x: cx, y: y, ok: true}
}

func firstRune(s string) (rune, int) {
	for i, r := range s {
		if i > 0 {
			return r, i
		}
	}
	return 0, len(s)
}
