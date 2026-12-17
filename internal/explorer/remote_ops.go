package explorer

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// Making, renaming, moving and deleting on the other machine, from the
// panel of an ssh connection: what the tree does here (fileops.go), with
// the same buttons, keys and words. Two things differ. Each is a round trip
// and is waited for away from the loop, as everything there is; and there
// is no trash on a server, so a delete is for good and the question says so.

// createScript makes the file $1, or the folder with $2 = d. noclobber
// (set -C) has the shell refuse a file that is already there rather than
// empty it, with no moment between the looking and the making.
const createScript = `if [ -e "$1" ] || [ -L "$1" ]; then echo "already exists" >&2; exit 1; fi
if [ "$2" = d ]; then exec mkdir -- "$1"; fi
set -C
: > "$1"`

// Create makes an empty file, or a folder, never over something there.
func (s *SSH) Create(ctx context.Context, remote string, dir bool) error {
	kind := "f"
	if dir {
		kind = "d"
	}
	_, err := s.run(ctx, createScript, remote, kind)
	return err
}

// moveScript moves $1 to be $2. What is at $2 is refused first: mv would
// replace a file, and would put $1 inside a folder.
const moveScript = `if [ -e "$2" ] || [ -L "$2" ]; then echo "there is one there already" >&2; exit 1; fi
exec mv -- "$1" "$2"`

// Move renames a file or folder, in its folder or to another.
func (s *SSH) Move(ctx context.Context, from, to string) error {
	_, err := s.run(ctx, moveScript, from, to)
	return err
}

// removeScript deletes $1. -f has rm ask nothing, and also say nothing of
// a thing that is not there, which is checked so that it is said. A link is
// removed and what it points at left alone: rm does not follow one named
// without a slash at its end, and the paths here never have it.
const removeScript = `if [ ! -e "$1" ] && [ ! -L "$1" ]; then echo "it is not there any more" >&2; exit 1; fi
exec rm -rf -- "$1"`

// Remove deletes a file, or a folder with everything in it.
func (s *SSH) Remove(ctx context.Context, remote string) error {
	_, err := s.run(ctx, removeScript, remote)
	return err
}

// opTimeout is long because a delete of a large folder, or a move between
// two disks, takes what it takes; it is there for a machine gone quiet.
const opTimeout = 15 * time.Minute

// change does something to the other machine's files away from the loop,
// and then, or what went wrong, when it answers.
func (r *Remote) change(doing string, work func(context.Context) error, done func(*Remote)) {
	r.say(doing+"…", false)
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		err := work(ctx)
		return func(r *Remote) {
			if err != nil {
				// Why comes first: a narrow panel cuts the end.
				r.say(i18n.Reason(err.Error())+" ("+doing+")", true)
				// What is listed may be what is wrong: gone, or there since.
				r.reload()
				return
			}
			done(r)
		}
	})
}

// changed reads dir again, if it is the folder shown, with the cursor on
// the entry named on, and forgets what was read of it otherwise.
func (r *Remote) changed(dir, on string) {
	delete(r.cache, dir)
	if r.far.path == dir {
		r.far.back = on
		r.reload()
	}
}

// forget drops what was read of a folder that is not there any more, and
// of those under it: opening a new one of the same name would show it.
func (r *Remote) forget(dir string) {
	for p := range r.cache {
		if insideOf(p, dir, "/") {
			delete(r.cache, p)
		}
	}
}

// --- what is asked -----------------------------------------------------------

// question is a line being typed: a name, or the yes of a delete.
type question struct {
	label, text string
	done        func(text string)
}

func (r *Remote) ask(label, text string, done func(string)) {
	r.question = &question{label: label, text: text, done: done}
}

func (r *Remote) answer() {
	q := r.question
	r.question = nil
	q.done(q.text)
}

func (r *Remote) questionKey(k Key) {
	switch k.Name {
	case "enter":
		r.answer()
	case "esc", "ctrl+c":
		r.question = nil
	default:
		r.question.text = editLine(r.question.text, k)
	}
}

// runOp does what a button or its key says, to the entry under the cursor.
func (r *Remote) runOp(op fileOp) {
	if r.far.path == "" {
		r.say(i18n.T("not connected yet"), true)
		return
	}
	e, ok := r.far.selected()
	if !ok && (op == opMove || op == opDelete) {
		r.say(i18n.T("pick a file or a folder first"), false)
		return
	}
	switch op {
	case opNewFile:
		r.askNew(false)
	case opNewFolder:
		r.askNew(true)
	case opMove:
		r.moving = path.Join(r.far.path, e.Name)
		r.say("", false)
	case opDelete:
		r.askRemove(e)
	case opMenu:
		r.openMenu()
	}
}

// askNew asks the name of a file or folder to make in the folder shown.
func (r *Remote) askNew(dir bool) {
	kind, in := i18n.T("file"), r.far.path
	if dir {
		kind = i18n.T("folder")
	}
	r.ask(i18n.T("new ")+kind+i18n.T(" in ")+in, "", func(input string) {
		name, ok := validName(input)
		if !ok {
			r.say(i18n.T("a name, not a path"), true)
			return
		}
		r.change(i18n.T("making ")+name, func(ctx context.Context) error {
			return r.fs.Create(ctx, path.Join(in, name), dir)
		}, func(r *Remote) {
			r.say(i18n.T("made ")+name, false)
			r.changed(in, name)
		})
	})
}

func (r *Remote) askRename(e RemoteEntry) {
	in := r.far.path
	r.ask(i18n.T("rename ")+e.Name+i18n.T(" to"), e.Name, func(input string) {
		name, ok := validName(input)
		if !ok {
			r.say(i18n.T("a name, not a path"), true)
			return
		}
		if name == e.Name {
			return
		}
		from, to := path.Join(in, e.Name), path.Join(in, name)
		r.change(i18n.T("renaming ")+e.Name, func(ctx context.Context) error {
			return r.fs.Move(ctx, from, to)
		}, func(r *Remote) {
			r.say(i18n.T("renamed to ")+name, false)
			r.movedTo(from, to)
			r.changed(in, name)
		})
	})
}

// askRemove asks for a yes typed, naming the machine: it is for good, and
// beside a panel of this machine's files the two look alike.
func (r *Remote) askRemove(e RemoteEntry) {
	in, what := r.far.path, e.Name
	if e.Dir {
		what += i18n.T(" and everything in it")
	}
	r.ask(i18n.T("delete ")+what+i18n.T(" from ")+r.name+i18n.T(" for good? type yes"), "", func(input string) {
		if !isYes(input) {
			r.say(i18n.T("not deleted"), false)
			return
		}
		gone := path.Join(in, e.Name)
		r.change(i18n.T("deleting ")+e.Name, func(ctx context.Context) error {
			return r.fs.Remove(ctx, gone)
		}, func(r *Remote) {
			r.say(i18n.T("deleted ")+e.Name, false)
			r.forget(gone)
			for p, ed := range r.edits {
				if insideOf(p, gone, "/") {
					ed.gone = true
				}
			}
			r.changed(in, "")
		})
	})
}

// moveHere moves what was picked to the folder chosen.
func (r *Remote) moveHere() {
	if r.moving == "" || r.far.path == "" {
		return
	}
	from, dir := r.moving, r.sendTarget()
	name, at := path.Base(from), path.Dir(from)
	if problem := moveProblem(name, at, dir, insideOf(dir, from, "/")); problem != "" {
		r.say(problem, true)
		return
	}
	r.moving = ""
	to := path.Join(dir, name)
	r.change(i18n.T("moving ")+name, func(ctx context.Context) error {
		return r.fs.Move(ctx, from, to)
	}, func(r *Remote) {
		r.say(i18n.T("moved → ")+to, false)
		r.movedTo(from, to)
		r.changed(at, "")
		r.changed(dir, name)
	})
}

// movedTo keeps what the panel knew by the old path: the files open in an
// editor, whose next save goes to where the file is now.
func (r *Remote) movedTo(from, to string) {
	r.forget(from)
	for p, ed := range r.edits {
		if insideOf(p, from, "/") {
			delete(r.edits, p)
			ed.remote = to + strings.TrimPrefix(p, from)
			r.edits[ed.remote] = ed
		}
	}
}

// choosing reports whether the folders are up to choose where something
// goes, sent from here or moved there.
func (r *Remote) choosing() bool { return r.sending != nil || r.moving != "" }

// putHere is the green button while they are.
func (r *Remote) putHere() {
	if r.moving != "" {
		r.moveHere()
		return
	}
	r.sendHere()
}

// --- the menu ----------------------------------------------------------------

// remoteMenu is what can be done to an entry, over the list while it is up.
type remoteMenu struct {
	title  string
	items  []remoteMenuItem
	cursor int
}

type remoteMenuItem struct {
	label  string
	danger bool
	run    func()
}

// openMenu is the menu of the entry under the cursor, or on "..", of the
// folder shown.
func (r *Remote) openMenu() {
	menu := &remoteMenu{title: r.far.path, items: []remoteMenuItem{
		{label: i18n.T("New file…"), run: func() { r.runOp(opNewFile) }},
		{label: i18n.T("New folder…"), run: func() { r.runOp(opNewFolder) }},
	}}
	if e, ok := r.far.selected(); ok {
		menu.title = e.Name
		menu.items = append(menu.items, remoteMenuItem{label: i18n.T("Download"), run: r.download})
		if !e.Dir && r.openEditor != nil {
			menu.items = append(menu.items, remoteMenuItem{label: i18n.T("Edit"), run: r.edit})
		}
		menu.items = append(menu.items,
			remoteMenuItem{label: i18n.T("Rename…"), run: func() { r.askRename(e) }},
			remoteMenuItem{label: i18n.T("Move to…"), run: func() { r.runOp(opMove) }},
			remoteMenuItem{label: i18n.T("Delete"), danger: true, run: func() { r.runOp(opDelete) }},
		)
	}
	r.menu = menu
}

func (r *Remote) menuKey(k Key) {
	c := r.menu
	switch k.Name {
	case "esc", "q", "m", "ctrl+c":
		r.menu = nil
	case "up", "k":
		c.cursor = (c.cursor + len(c.items) - 1) % len(c.items)
	case "down", "j":
		c.cursor = (c.cursor + 1) % len(c.items)
	case "enter", "space":
		r.menu = nil
		c.items[c.cursor].run()
	}
}

func (r *Remote) menuMouse(ev Mouse) {
	if !ev.Press {
		return
	}
	c := r.menu
	r.menu = nil
	if i := ev.Y - 2; i >= 0 && i < len(c.items) && ev.Y < r.rows-1 {
		c.items[i].run()
	}
}

func (r *Remote) drawMenu(g *vt.Grid) {
	put(g, 1, 0, truncate(r.menu.title, r.cols-2), styleAccent, r.cols)
	for i, item := range r.menu.items {
		y := 2 + i
		if y >= r.rows-1 {
			break
		}
		style := styleNormal
		if item.danger {
			style = styleRed
		}
		if i == r.menu.cursor {
			fill(g, y, 0, r.cols, styleSel)
			style = styleSel
		}
		put(g, 2, y, truncate(item.label, r.cols-3), style, r.cols)
	}
	put(g, 1, r.rows-1, truncate(i18n.T("enter choose  esc"), r.cols-2), styleDim, r.cols)
}

// drawQuestion draws the question over the bottom of the list, what is
// typed on the message's line, and the two buttons that answer it.
func (r *Remote) drawQuestion(g *vt.Grid) {
	y := r.rows - 2
	drawQuestion(g, y, r.cols, r.question.label)
	fill(g, y, 0, r.cols, styleNormal)
	x := put(g, 1, y, "› ", styleAccent, r.cols)
	text := r.question.text
	if room := r.cols - x - 2; runewidth.StringWidth(text) > room {
		// The end of it, where the typing is.
		text = truncateLeft(text, room)
	}
	x = put(g, x, y, text, styleNormal, r.cols)
	put(g, x, y, " ", vt.Style{Attrs: vt.AttrReverse}, r.cols)
}
