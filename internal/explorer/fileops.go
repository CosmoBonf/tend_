package explorer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// Making, moving and deleting, as both panels offer them: the tree of this
// machine and the browser of an ssh connection's (remote_ops.go). The menu
// had all but moving from the start, and the owner asked for it anyway: a
// menu behind a right-click was not somewhere they had looked. So they are
// buttons under the list too, the same ones on both panels.

// opButton is one of those buttons: a mark in its colour, and its word,
// shorter and shorter. The first is the word alone, drawn after the mark;
// the others are the whole of what is shown, the mark among it or not.
type opButton struct {
	mark  string
	words [4]string
	tone  vt.Color
	op    fileOp
}

type fileOp int

const (
	opNewFile fileOp = iota
	opNewFolder
	opMove
	opDelete
	opMenu
)

// The colours are Breeze's, as tend desktop's window and its terminal are:
// green for what makes, blue for what moves, red for what deletes. In RGB
// rather than the terminal's numbered colours, which drew the buttons as
// grey blocks the owner found hard on the eye.
var (
	toneMake   = vt.RGBColor(0x2e, 0xcc, 0x71)
	toneMove   = vt.RGBColor(0x3d, 0xae, 0xe9)
	toneDelete = vt.RGBColor(0xed, 0x55, 0x65)
	toneMenu   = vt.RGBColor(0xbd, 0xc3, 0xc7)
	pillBG     = vt.RGBColor(0x31, 0x36, 0x3b)
	pillFG     = vt.RGBColor(0xef, 0xf0, 0xf1)
)

var opButtons = []opButton{
	{"+", [4]string{"file", "+file", "+file", "+f"}, toneMake, opNewFile},
	{"+", [4]string{"folder", "+folder", "+dir", "+d"}, toneMake, opNewFolder},
	{"→", [4]string{"move", "→move", "mv", "mv"}, toneMove, opMove},
	{"✕", [4]string{"delete", "✕del", "del", "del"}, toneDelete, opDelete},
	{"…", [4]string{"", "…", "…", "…"}, toneMenu, opMenu},
}

// Half blocks in the pill's colour round its ends off: every font has them,
// where the rounded caps of a powerline font would be boxes in most.
const (
	capLeft  = "▐"
	capRight = "▌"
)

// placedButton is a button where it is drawn, the one description the
// drawing and a click read. label is all of what is drawn, caps included;
// the mark and the word are its parts, drawn in their own colours.
type placedButton struct {
	from, to int
	label    string
	caps     bool
	mark     string
	word     string
	tone     vt.Color
	op       fileOp
}

// layoutOps places the buttons on a line of cols columns: a rounded button
// with a mark and a word when they all fit, then rounded ones with shorter
// words, then the shortest words alone.
func layoutOps(cols int) []placedButton {
	var placed []placedButton
	for size := 0; size < len(opButtons[0].words); size++ {
		placed = placed[:0]
		x := 1
		for i, b := range opButtons {
			pb := placedButton{caps: size < 3, tone: b.tone, op: b.op}
			switch {
			case size == 0 && b.words[0] != "":
				pb.mark, pb.word = b.mark, " "+i18n.T(b.words[0])
			case size == 0:
				pb.mark = b.mark
			default:
				pb.word = i18n.T(b.words[size])
				// The mark keeps its colour where the shorter words have it.
				if rest, ok := strings.CutPrefix(pb.word, b.mark); ok && rest != "" {
					pb.mark, pb.word = b.mark, rest
				}
			}
			pb.label = pb.mark + pb.word
			switch {
			case pb.caps:
				pb.label = capLeft + pb.label + capRight
			case i == len(opButtons)-1:
				// The narrowest panel has not a column more: the last one
				// goes without its right edge.
				pb.label = " " + pb.label
			default:
				pb.label = " " + pb.label + " "
			}
			w := runewidth.StringWidth(pb.label)
			if x+w > cols {
				break
			}
			pb.from, pb.to = x, x+w
			placed = append(placed, pb)
			x += w + 1
		}
		if len(placed) == len(opButtons) {
			break
		}
	}
	return placed
}

// drawOps draws them on row y and returns the column after the last.
func drawOps(g *vt.Grid, y, cols int) int {
	x := 1
	cap := vt.Style{FG: pillBG}
	for _, b := range layoutOps(cols) {
		x = b.from
		if b.caps {
			x = put(g, x, y, capLeft, cap, cols)
		} else {
			x = put(g, x, y, " ", vt.Style{BG: pillBG}, cols)
		}
		x = put(g, x, y, b.mark, vt.Style{FG: b.tone, BG: pillBG, Attrs: vt.AttrBold}, cols)
		wordStyle := vt.Style{FG: pillFG, BG: pillBG}
		if b.mark == "" {
			wordStyle = vt.Style{FG: b.tone, BG: pillBG, Attrs: vt.AttrBold}
		}
		x = put(g, x, y, b.word, wordStyle, cols)
		if b.caps {
			x = put(g, x, y, capRight, cap, cols)
		} else if x < b.to {
			x = put(g, x, y, " ", vt.Style{BG: pillBG}, cols)
		}
	}
	return x
}

// opAt is the button at column x.
func opAt(x, cols int) (fileOp, bool) {
	for _, b := range layoutOps(cols) {
		if x >= b.from && x < b.to {
			return b.op, true
		}
	}
	return 0, false
}

// opKey is the key that does the same.
func opKey(name string) (fileOp, bool) {
	switch name {
	case "n":
		return opNewFile, true
	case "N":
		return opNewFolder, true
	case "M":
		return opMove, true
	case "D", "delete":
		return opDelete, true
	}
	return 0, false
}

// drawQuestion draws a question in the rows that end just above y, over as
// many as it takes. A panel is often narrower than "delete src and
// everything in it for good? type yes", and cut at its edge the part lost
// was how to answer.
func drawQuestion(g *vt.Grid, y, cols int, text string) {
	lines := wrapWords(text, cols-2)
	for i, line := range lines {
		at := y - len(lines) + i
		if at < 0 {
			continue
		}
		fill(g, at, 0, cols, styleNormal)
		put(g, 1, at, truncate(line, cols-2), styleAccent, cols)
	}
}

// editLine is a key typed into a line of text.
func editLine(text string, k Key) string {
	switch k.Name {
	case "backspace":
		return dropLastRune(text)
	case "ctrl+u":
		return ""
	case "ctrl+w":
		return dropLastWord(text)
	}
	if k.Rune != 0 {
		return text + string(k.Rune)
	}
	return text
}

// --- the trash ---------------------------------------------------------------

// trashCommand is the program that moves a path to the desktop's trash: the
// one macOS has had since 14, or GLib's on a Linux desktop. Nil when this
// machine has neither, where deleting is for good and says so. A variable
// so that the tests put nothing in the trash of whoever runs them.
var trashCommand = func() []string {
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/trash"); err == nil {
			return []string{"/usr/bin/trash"}
		}
		return nil
	}
	if path, err := exec.LookPath("gio"); err == nil {
		return []string{path, "trash"}
	}
	return nil
}

func moveToTrash(command []string, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	argv := append(append([]string{}, command[1:]...), path)
	if err := exec.CommandContext(ctx, command[0], argv...).Run(); err != nil {
		return err
	}
	if exists(path) {
		return errors.New(i18n.T("it is still there"))
	}
	return nil
}

// askDelete asks before deleting, and waits for "yes" typed rather than a
// key pressed twice: a folder takes everything under it. It goes to the
// trash where there is one; a disk without one — a share, a stick — is a
// question of its own, never a file gone for good where the trash was what
// was agreed to.
func (m *Model) askDelete(target *Node) {
	what := target.Name
	if target.Dir {
		what += i18n.T(" and everything in it")
	}
	path := m.tree.Path(target)
	command := trashCommand()
	if command == nil {
		m.askDeleteForGood(i18n.T("delete ")+what+i18n.T(" for good? type yes"), path)
		return
	}
	m.ask(i18n.T("move ")+what+i18n.T(" to the trash? type yes"), "", func(m *Model, input string) {
		if !isYes(input) {
			m.say(i18n.T("not deleted"), false)
			return
		}
		if err := moveToTrash(command, path); err != nil {
			m.Refresh()
			if exists(path) {
				m.askDeleteForGood(i18n.T("the trash would not take it. delete ")+what+i18n.T(" for good? type yes"), path)
			}
			return
		}
		m.Refresh()
		m.say(i18n.T("in the trash: ")+filepath.Base(path), false)
	})
}

func (m *Model) askDeleteForGood(question, path string) {
	m.ask(question, "", func(m *Model, input string) {
		if !isYes(input) {
			m.say(i18n.T("not deleted"), false)
			return
		}
		// RemoveAll on a link takes the link, not what it points at.
		err := os.RemoveAll(path)
		m.Refresh()
		if err != nil {
			m.fail(err)
			return
		}
		m.say(i18n.T("deleted ")+filepath.Base(path), false)
	})
}

func isYes(input string) bool { return i18n.Yes(input) }

// --- moving ------------------------------------------------------------------

// mover is the choice of a folder to move something to. The folders are
// listed one at a time, as the ssh panel lists them to choose where a file
// is sent, rather than in the tree: where a thing goes may be outside the
// project, which the tree does not show.
type mover struct {
	from    string
	list    listing
	buttons []remoteButton

	lastClick time.Time
	lastRow   int
}

func (m *Model) startMove(target *Node) {
	m.moving = mover{from: m.tree.Path(target), lastRow: -1}
	m.mode = modeMove
	m.message = ""
	m.moveOpen(filepath.Dir(m.moving.from), "")
}

// moveOpen lists the folders of dir, the cursor on back.
func (m *Model) moveOpen(dir, back string) {
	entries, err := localList(dir)
	if err != nil {
		m.fail(err)
		return
	}
	folders := entries[:0]
	for _, e := range entries {
		// Not itself: there is no moving a folder into it.
		if e.Dir && filepath.Join(dir, e.Name) != m.moving.from {
			folders = append(folders, e)
		}
	}
	m.message = ""
	m.moving.list.back = back
	m.moving.list.set(dir, folders, !m.tree.Hidden)
	m.moving.lastRow = -1
}

func (m *Model) moveUp() {
	if dir := m.moving.list.path; filepath.Dir(dir) != dir {
		m.moveOpen(filepath.Dir(dir), filepath.Base(dir))
	}
}

func (m *Model) moveEnter() {
	l := &m.moving.list
	if e, ok := l.selected(); ok {
		m.moveOpen(filepath.Join(l.path, e.Name), "")
	} else {
		m.moveUp()
	}
}

func (m *Model) moveCancel() {
	m.mode = modeList
	m.say(i18n.T("not moved"), false)
}

// moveTarget is where it would go now: the folder under the cursor, or the
// one shown with the cursor on "..".
func (m *Model) moveTarget() string {
	l := &m.moving.list
	if e, ok := l.selected(); ok {
		return filepath.Join(l.path, e.Name)
	}
	return l.path
}

func (m *Model) moveHere() {
	if m.moveTo(m.moving.from, m.moveTarget()) {
		m.mode = modeList
	}
}

// moveTo moves a file or folder into dir, and says so; false when it did
// not, having said why. The chooser's green button and a drop on a folder
// of the tree both end here.
func (m *Model) moveTo(from, dir string) bool {
	name := filepath.Base(from)
	if problem := moveProblem(name, filepath.Dir(from), dir, insideOf(dir, from, string(filepath.Separator))); problem != "" {
		m.say(problem, true)
		return false
	}
	to := filepath.Join(dir, name)
	// A rename replaces a file already there without a word.
	if exists(to) {
		m.say(i18n.T("there is a ")+name+i18n.T(" there already: not moved"), true)
		return false
	}
	if err := os.Rename(from, to); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			err = errors.New(i18n.T("that folder is on another disk: not moved"))
		}
		m.fail(err)
		return false
	}
	m.mode = modeList
	m.Refresh()
	if insideOf(to, m.tree.Root, string(filepath.Separator)) {
		m.reveal(filepath.ToSlash(m.relToRoot(to)))
	}
	m.say(i18n.T("moved ")+name+i18n.T(" to ")+m.moveLabel(dir), false)
	return true
}

// moveLabel is a folder as the panel names it: from the project when it is
// in it, whole when it is not.
func (m *Model) moveLabel(dir string) string {
	if insideOf(dir, m.tree.Root, string(filepath.Separator)) {
		return m.relToRootOrDot(dir)
	}
	return tildeHome(dir)
}

// moveProblem is why something cannot go to dir, or "".
func moveProblem(name, at, dir string, within bool) string {
	switch {
	case dir == at:
		return name + i18n.T(" is there already: pick another folder")
	case within:
		return i18n.T("a folder cannot go inside itself")
	}
	return ""
}

// insideOf reports whether path is dir or under it.
func insideOf(path, dir, sep string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, sep)+sep)
}

// moveRows is how many folders fit between the heading and the footer.
func (m *Model) moveRows() int { return max(m.rows-4, 1) }

func (m *Model) moveKey(k Key) {
	l := &m.moving.list
	if l.move(k.Name, m.moveRows()) {
		m.message = ""
		l.clamp(m.moveRows())
		return
	}
	switch k.Name {
	case "enter", "right", "l":
		m.moveEnter()
	case "left", "h", "backspace":
		m.moveUp()
	case "s", "M":
		m.moveHere()
	case "esc", "q", "ctrl+c":
		m.moveCancel()
	}
}

func (m *Model) moveMouse(ev Mouse) {
	mv := &m.moving
	l := &mv.list
	if ev.Wheel != 0 {
		l.wheel(ev.Wheel, m.moveRows())
		l.clamp(m.moveRows())
		return
	}
	if !ev.Press || ev.Button != 0 {
		return
	}
	if ev.Y == m.rows-1 {
		for _, b := range mv.buttons {
			if ev.X >= b.from && ev.X < b.to {
				b.action()
				return
			}
		}
		return
	}
	i := l.top + ev.Y - 2
	if ev.Y < 2 || ev.Y >= 2+m.moveRows() || i >= len(l.shown) {
		return
	}
	m.message = ""
	now := m.now()
	double := i == mv.lastRow && now.Sub(mv.lastClick) < doubleClick
	l.cursor, mv.lastRow, mv.lastClick = i, i, now
	if double {
		m.moveEnter()
	}
}

func (m *Model) drawMove(g *vt.Grid) {
	mv := &m.moving
	l := &mv.list
	l.clamp(m.moveRows())
	put(g, 1, 0, truncate(i18n.T("move where? ")+filepath.Base(mv.from), m.cols-2), styleNear, m.cols)
	put(g, 1, 1, truncateLeft(tildeHome(l.path), m.cols-2), styleDim, m.cols)
	for row := 0; row < m.moveRows() && l.top+row < len(l.shown); row++ {
		e, y := l.shown[l.top+row], row+2
		style := styleRemoteDir
		if l.top+row == l.cursor {
			fill(g, y, 0, m.cols, styleSel)
			style.BG, style.Attrs = styleSel.BG, style.Attrs|vt.AttrBold
		}
		put(g, 1, y, "▸ "+truncate(e.Name+"/", m.cols-4), style, m.cols)
	}
	style := styleDim
	if m.messageErr {
		style = styleErr
	}
	put(g, 1, m.rows-2, truncate(m.message, m.cols-2), style, m.cols)

	mv.buttons = mv.buttons[:0]
	x := 1
	button := func(label string, style vt.Style, action func()) {
		w := runewidth.StringWidth(label)
		if x+w > m.cols {
			return
		}
		put(g, x, m.rows-1, label, style, m.cols)
		mv.buttons = append(mv.buttons, remoteButton{from: x, to: x + w, action: action})
		x += w + 1
	}
	button(moveButton(filepath.Base(m.moveTarget()), m.moveTarget() == l.path, m.cols), styleButtonGo, m.moveHere)
	button(" ✕ ", styleButton, m.moveCancel)
	button(" ↑ ", styleButton, m.moveUp)
}

// moveButton says where the green button moves to, leaving room for the
// two small buttons after it.
func moveButton(name string, here bool, cols int) string {
	if here {
		return i18n.T(" move here ")
	}
	label := i18n.T(" move to ") + name + "/ "
	if runewidth.StringWidth(label) > cols-9 {
		label = " → " + truncate(name+"/", max(cols-13, 3)) + " "
	}
	return label
}

// runOp does what a button or its key says, to the entry under the cursor.
func (m *Model) runOp(op fileOp) {
	n := m.selectedNode()
	switch op {
	case opNewFile:
		m.runMenu(actNewFile, n)
	case opNewFolder:
		m.runMenu(actNewFolder, n)
	case opMenu:
		m.openMenu(n)
	case opMove:
		if n != nil {
			m.runMenu(actMove, n)
		}
	case opDelete:
		if n != nil {
			m.runMenu(actDelete, n)
		}
	}
}
