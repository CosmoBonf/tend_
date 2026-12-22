package explorer

import (
	"path/filepath"
	"strconv"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// The code pane's tabs. Each file shown there keeps a tab on its first row,
// as in an editor, and the pane stays when the last is closed, empty: the
// owner closed a file and the rest of the screen moved into its place.
//
// One program holds them all, rather than a pane to a file: the session
// would see a dozen panes come and go, each with a place in the layout.

// page is a file open in a tab, with where it was being read while another
// is shown.
type page struct {
	path      string
	mark      int
	top, left int
	raw       bool
	// auto is a page the agent's change opened and nobody has gone to;
	// those make way when there are too many. fresh is one opened or
	// changed behind the page being read.
	auto, fresh bool
}

// maxPages is how many tabs there are before the agent's own, oldest first,
// make way for its next: one at work for an afternoon touches hundreds.
const maxPages = 12

// CloseSequence is what to type into the code pane to close the tab shown.
func CloseSequence() string { return "\x1b]tend-close;0;\x07" }

// PlaceSequence tells the code pane it is the place tend desktop's editor
// is laid over, to draw nothing (Preview.AsPlace).
func PlaceSequence() string { return "\x1b]tend-place;0;\x07" }

// showSequence shows the code pane a file the agent changed: in front, or
// with back only as a tab, leaving what is being read where it is.
func showSequence(path string, line int, back bool) string {
	verb := "show"
	if back {
		verb = "back"
	}
	return "\x1b]tend-" + verb + ";" + strconv.Itoa(line) + ";" + path + "\x07"
}

// retarget carries out what the pane was told by the panel or the client.
func (p *Preview) retarget(r Retarget) {
	// Under the window it is a place and shows nothing; told to show a
	// file — the window gone, and the panel opening as it does without
	// one — it is the code pane again.
	if r.Verb == "place" {
		p.place = true
		return
	}
	p.place = false
	if p.name == nil {
		if r.Verb == "view" || r.Verb == "edit" {
			p.load(r.Path, r.Line)
		}
	} else {
		switch r.Verb {
		case "close":
			p.closePage(p.page)
			return
		case "back":
			if len(p.pages) > 0 {
				p.addPage(r, true)
				return
			}
			fallthrough
		default:
			p.keepPlace()
			p.showPage(p.addPage(r, r.Verb != "view" && r.Verb != "edit"))
		}
	}
	if r.Verb == "edit" {
		p.Edit()
	}
}

// addPage is the tab a file has, made if there is none.
func (p *Preview) addPage(r Retarget, auto bool) int {
	for i := range p.pages {
		if pg := &p.pages[i]; pg.path == r.Path {
			if r.Line > 0 {
				pg.mark, pg.top = r.Line, -1
			}
			pg.auto = pg.auto && auto
			pg.fresh = i != p.page
			return i
		}
	}
	for i := 0; len(p.pages) >= maxPages && i < len(p.pages); i++ {
		if i != p.page && p.pages[i].auto {
			p.pages = append(p.pages[:i:i], p.pages[i+1:]...)
			if p.page > i {
				p.page--
			}
			break
		}
	}
	p.pages = append(p.pages, page{path: r.Path, mark: r.Line, top: -1, auto: auto, fresh: true})
	return len(p.pages) - 1
}

// keepPlace puts away where the page shown is being read.
func (p *Preview) keepPlace() {
	if p.page < len(p.pages) {
		pg := &p.pages[p.page]
		pg.mark, pg.top, pg.left, pg.raw = p.mark, p.top, p.left, p.raw
	}
}

// showPage puts a tab in front, where it was left.
func (p *Preview) showPage(i int) {
	p.page = i
	pg := &p.pages[i]
	pg.fresh = false
	p.raw = pg.raw
	p.load(pg.path, pg.mark)
	if pg.top >= 0 {
		p.top, p.left, p.unplaced = pg.top, pg.left, false
	}
	p.name(p.path, false)
}

// goPage goes to a tab the user chose, which is then theirs.
func (p *Preview) goPage(i int) {
	if i < 0 || i >= len(p.pages) {
		return
	}
	p.pages[i].auto = false
	if i != p.page {
		p.keepPlace()
		p.showPage(i)
	}
}

// closePage closes a tab, showing the one after it, or before it for the
// last. With none left the pane is empty, and the keyboard is given back.
func (p *Preview) closePage(i int) {
	if i < 0 || i >= len(p.pages) {
		return
	}
	p.keepPlace()
	p.pages = append(p.pages[:i:i], p.pages[i+1:]...)
	switch {
	case len(p.pages) == 0:
		p.page, p.raw = 0, false
		p.load("", 0)
		p.name("", false)
		if p.emptied != nil {
			p.emptied()
		}
	case i < p.page:
		p.page--
	case i == p.page:
		p.showPage(min(i, len(p.pages)-1))
	}
}

// Emptied sets what to do when the last tab is closed.
func (p *Preview) Emptied(f func()) { p.emptied = f }

// tabZone is where a tab is on the first row; its ✕ is at shut and the
// column after it.
type tabZone struct {
	page, from, to, shut int
	label                string
}

// tabZones lays the tabs out, as many as fit with the one shown among them.
// before and after say there are more to either side. It is what is drawn
// and what a click is looked up in.
func (p *Preview) tabZones() (zones []tabZone, before, after bool) {
	room := p.cols - 2 // a mark at each end
	if p.canEdit() {
		room -= runewidth.StringWidth(editLabel())
	}
	labels, widths := make([]string, len(p.pages)), make([]int, len(p.pages))
	for i, pg := range p.pages {
		labels[i] = truncate(p.pageName(i), max(room-5, 1))
		if pg.fresh {
			labels[i] = truncate("• "+p.pageName(i), max(room-5, 1))
		}
		widths[i] = runewidth.StringWidth(labels[i]) + 5 // " name ✕ │"
	}
	first, used := 0, 0
	for i := 0; i <= p.page && i < len(widths); i++ {
		used += widths[i]
	}
	for first < p.page && used > room {
		used -= widths[first]
		first++
	}
	x := 1
	for i := first; i < len(p.pages); i++ {
		if i > p.page && x-1+widths[i] > room {
			return zones, first > 0, true
		}
		zones = append(zones, tabZone{page: i, from: x, to: x + widths[i] - 1, shut: x + widths[i] - 3, label: labels[i]})
		x += widths[i]
	}
	return zones, first > 0, false
}

// pageName is a tab's name: the file's, with its directory when another of
// the same name is open.
func (p *Preview) pageName(i int) string {
	path := p.pages[i].path
	name := filepath.Base(path)
	for j, other := range p.pages {
		if j != i && filepath.Base(other.path) == name {
			return filepath.Base(filepath.Dir(path)) + "/" + name
		}
	}
	return name
}

func (p *Preview) canEdit() bool {
	return p.path != "" && !p.image && p.err == nil
}

// tabPress is a press on the first row.
func (p *Preview) tabPress(ev Mouse) {
	if p.canEdit() && ev.Button == 0 && ev.X >= p.cols-runewidth.StringWidth(editLabel()) {
		p.Key(Key{Name: "o"})
		return
	}
	zones, before, after := p.tabZones()
	if len(zones) == 0 {
		return
	}
	last := zones[len(zones)-1]
	switch {
	case before && ev.X == 0:
		p.goPage(zones[0].page - 1)
		return
	case after && ev.X > last.to:
		p.goPage(last.page + 1)
		return
	}
	for _, z := range zones {
		if ev.X < z.from || ev.X >= z.to {
			continue
		}
		if ev.Button == 1 || ev.Button == 0 && ev.X >= z.shut-1 {
			p.closePage(z.page)
		} else if ev.Button == 0 {
			p.goPage(z.page)
		}
		return
	}
}

// drawTabs paints the first row.
func (p *Preview) drawTabs(g *vt.Grid) {
	zones, before, after := p.tabZones()
	if before {
		put(g, 0, 0, "‹", styleBold, 1)
	}
	end := 1
	for _, z := range zones {
		style := styleDim
		switch {
		case z.page == p.page:
			style = vt.Style{Attrs: vt.AttrBold | vt.AttrReverse}
		case p.pages[z.page].fresh:
			style = styleGreen
		}
		put(g, z.from, 0, " "+z.label+" ✕ ", style, z.to)
		put(g, z.to, 0, "│", styleDim, p.cols)
		end = z.to + 1
	}
	if after {
		put(g, end, 0, "›", styleBold, p.cols)
	}
	if p.canEdit() {
		put(g, p.cols-runewidth.StringWidth(editLabel()), 0, editLabel(), styleGreen, p.cols)
	}
}

// drawNothing is the pane with no file open.
func (p *Preview) drawNothing(g *vt.Grid) {
	for i, text := range []string{i18n.T("no file open"), i18n.T("click one in files to read it here")} {
		x := max((p.cols-runewidth.StringWidth(text))/2, 1)
		put(g, x, p.rows/2-1+i, truncate(text, p.cols-2), styleDim, p.cols)
	}
}
