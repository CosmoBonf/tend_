package explorer

import (
	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// The tree's tools: new file, new folder, refresh, collapse all and the
// menu, as icons at the right of the project's name, where VS Code's
// explorer has them. They were buttons with words under the list, which a
// narrow panel cut to "+arq" and "exc", and which put delete one slip of
// the mouse from a click: moving and deleting are now in the menu (the
// "…", a right-click, m) and on their keys (M, delete), and the owner asked
// for the rest at the top. A pointer resting on one says what it does and
// its key, on the bottom line.

type tool int

const (
	toolNewFile tool = iota
	toolNewFolder
	toolRefresh
	toolCollapse
	toolMenu
)

// toolSpec is a tool in each icon theme: a Nerd Font's codicon (VS Code's
// own glyphs), an emoji, and plain text for a font that has neither.
type toolSpec struct {
	tool               tool
	nerd, emoji, plain string
	tip                string
}

var tools = []toolSpec{
	{toolNewFile, "\uea7f", "📄", "+f", "new file (n)"},
	{toolNewFolder, "\uea80", "📁", "+d", "new folder (N)"},
	{toolRefresh, "\ueb37", "🔄", "⟳", "refresh (r)"},
	{toolCollapse, "\ueac5", "⏫", "⊟", "collapse all (z)"},
	{toolMenu, "\uea7c", "⋯", "…", "more: rename, move, delete (m)"},
}

// placedTool is a tool where it is drawn: the one description the drawing,
// a click and a hover read.
type placedTool struct {
	from, to int
	glyph    string
	spec     toolSpec
}

// layoutTools places the tools on a row ending at column end, each a glyph
// with a column either side, and none that would start before begin.
func layoutTools(icons string, begin, end int) []placedTool {
	glyphs := make([]string, len(tools))
	width := 0
	for i, t := range tools {
		switch icons {
		case IconsNerd:
			glyphs[i] = t.nerd
		case IconsEmoji:
			glyphs[i] = t.emoji
		default:
			glyphs[i] = i18n.T(t.plain) // "+f" is "+a" in Portuguese
		}
		width += toolWidth(glyphs[i])
	}
	x := end - width
	if x < begin {
		return nil
	}
	placed := make([]placedTool, len(tools))
	for i, t := range tools {
		w := toolWidth(glyphs[i])
		placed[i] = placedTool{from: x, to: x + w, glyph: glyphs[i], spec: t}
		x += w
	}
	return placed
}

// toolWidth is a glyph with a column before it and, when it is one column
// wide, one after: a Nerd Font's glyph is one column to go-runewidth and
// often drawn a little wider, which that column takes. An emoji is two
// already, and five of them with two spaces each would not fit a narrow
// panel beside the project's name.
func toolWidth(glyph string) int {
	if w := runewidth.StringWidth(glyph); w > 1 {
		return w + 1
	}
	return runewidth.StringWidth(glyph) + 2
}

// drawTools draws the tools on row y, the hovered one lit.
func (m *Model) drawTools(g *vt.Grid, y int, placed []placedTool) {
	for _, p := range placed {
		style := vt.Style{FG: pillFG}
		if p.spec.tool == toolMenu {
			style = styleDim
		}
		if m.hover.row == y && m.hover.x >= p.from && m.hover.x < p.to {
			style = vt.Style{FG: toneMove, BG: pillBG, Attrs: vt.AttrBold}
			fill(g, y, p.from, p.to, vt.Style{BG: pillBG})
		}
		put(g, p.from+1, y, p.glyph, style, p.to)
	}
}

// toolAt is the tool at column x of the placed ones.
func toolAt(placed []placedTool, x int) (toolSpec, bool) {
	for _, p := range placed {
		if x >= p.from && x < p.to {
			return p.spec, true
		}
	}
	return toolSpec{}, false
}

// runTool does what a tool says, to the entry under the cursor.
func (m *Model) runTool(t tool) {
	n := m.selectedNode()
	switch t {
	case toolNewFile:
		m.runMenu(actNewFile, n)
	case toolNewFolder:
		m.runMenu(actNewFolder, n)
	case toolRefresh:
		m.Refresh()
		m.say(i18n.T("refreshed"), false)
	case toolCollapse:
		m.collapseAll()
	case toolMenu:
		m.openMenu(n)
	}
}

// collapseAll closes every folder of the tree, the cursor on the top-level
// one it was in.
func (m *Model) collapseAll() {
	n := m.selectedNode()
	for n != nil && n.Depth > 0 && n.Parent() != nil {
		n = n.Parent()
	}
	m.tree.CollapseAll()
	m.layout()
	if i := m.rowOf(n); i >= 0 {
		m.cursor[ViewFiles] = i
	}
	m.scroll[ViewFiles] = 0
	m.clamp()
}

// hoverPoint is where the pointer rests, in the panel's rows: what a tip
// is chosen from. row -1 is nowhere.
type hoverPoint struct{ row, x int }

// tip is what the thing under the pointer does, or "".
func (m *Model) tip() string {
	if m.hover.row < 0 || m.mode != modeList {
		return ""
	}
	if m.hover.row == m.toolsRow {
		if t, ok := toolAt(m.toolsPlaced, m.hover.x); ok {
			return i18n.T(t.tip)
		}
	}
	if m.bar && m.hover.row == 1 {
		views, gear := m.barLayout()
		if m.hover.x >= gear.from && m.hover.x < gear.to {
			return i18n.T("settings (,)")
		}
		for i, z := range views {
			if m.hover.x >= z.from && m.hover.x < z.to {
				return [3]string{i18n.T("files (1)"), i18n.T("search (2)"), i18n.T("changes (3)")}[i]
			}
		}
	}
	return ""
}
