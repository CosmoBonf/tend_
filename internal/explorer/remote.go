package explorer

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/term"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// The remote browser is the files panel of an ssh connection's space: the
// other machine's folders, hidden ones too, to walk through, download from
// and send to. The tree beside a local tab reads the disk it runs on, and
// in a connection's space that is the wrong machine — the owner asked for
// the one they are logged into instead, and for a way to take anything on
// it home and to put anything of theirs there, without a command.
//
// It is a small program of its own rather than the tree over another
// filesystem: the tree is built on git, a file watcher and an editor
// opened in place, none of which reaches across ssh, and every folder read
// is a round trip here, where the tree reads a hundred at once.
//
// What makes it feel quick, after the owner found it slow: nothing waits
// for the other machine before the next click is taken; a folder seen once
// is shown at once when gone back to, and read again behind it; and the
// folder the cursor rests on is read before it is opened.

// RemoteEntry is one thing in a folder, of either machine.
type RemoteEntry struct {
	Name string
	Dir  bool
	// Link is a link to something that is not a folder, or to nothing.
	Link bool
}

// RemoteFS is the other machine (SSH, or a stand-in in tests).
type RemoteFS interface {
	Home(ctx context.Context) (string, error)
	List(ctx context.Context, dir string) ([]RemoteEntry, error)
	// Fetch copies remote into the folder dest here.
	Fetch(ctx context.Context, remote string, dir bool, dest string, progress Progress) (string, error)
	// Put copies local into the folder dest there, and returns the name
	// it was given.
	Put(ctx context.Context, local string, dir bool, dest string, progress Progress) (string, error)
	// ReadFile is a file's bytes, refused when it is over limit.
	ReadFile(ctx context.Context, remote string, limit int64) ([]byte, error)
	// WriteFile replaces a file's bytes with data, provided it still holds
	// was: what somebody else wrote there meanwhile is never written over
	// (ErrChangedThere).
	WriteFile(ctx context.Context, remote string, data, was []byte) error
	// Create makes an empty file or a folder, and Move renames one to a
	// path; neither over something already there. Remove deletes for good,
	// a folder with all that is in it.
	Create(ctx context.Context, remote string, dir bool) error
	Move(ctx context.Context, from, to string) error
	Remove(ctx context.Context, remote string) error
}

// listing is a folder as the browser shows it: the folder, what is in it,
// and the cursor. The other machine's is one, and this machine's, while a
// file to send is being picked, the other.
type listing struct {
	path    string
	entries []RemoteEntry
	// shown is entries as listed: ".." first, folders, then files.
	shown       []RemoteEntry
	cursor, top int
	// back is the entry to put the cursor on at the next set: the folder
	// just left by "..", or what was just made or renamed.
	back string
}

// set shows dir's entries, the cursor at the top of a folder just entered,
// on the one just left when going up, and where it was otherwise.
func (l *listing) set(dir string, entries []RemoteEntry, hidden bool) {
	moved := dir != l.path
	l.path, l.entries = dir, entries
	l.sort(hidden)
	if moved {
		l.cursor, l.top = 0, 0
	}
	for i, e := range l.shown {
		if l.back != "" && e.Name == l.back {
			l.cursor = i
		}
	}
	l.back = ""
}

// sort orders what is shown: "..", the folders, the rest, each by name
// with case set aside, and the hidden ones only while they are shown.
func (l *listing) sort(hidden bool) {
	sel := ""
	if l.cursor < len(l.shown) {
		sel = l.shown[l.cursor].Name
	}
	l.shown = l.shown[:0]
	if l.path != "/" {
		l.shown = append(l.shown, RemoteEntry{Name: "..", Dir: true})
	}
	var rest []RemoteEntry
	for _, e := range l.entries {
		if !hidden && strings.HasPrefix(e.Name, ".") {
			continue
		}
		rest = append(rest, e)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if rest[i].Dir != rest[j].Dir {
			return rest[i].Dir
		}
		a, b := strings.ToLower(rest[i].Name), strings.ToLower(rest[j].Name)
		if a != b {
			return a < b
		}
		return rest[i].Name < rest[j].Name
	})
	l.shown = append(l.shown, rest...)
	for i, e := range l.shown {
		if e.Name == sel {
			l.cursor = i
		}
	}
}

func (l *listing) clamp(rows int) {
	l.cursor = min(max(l.cursor, 0), max(len(l.shown)-1, 0))
	if l.cursor < l.top {
		l.top = l.cursor
	}
	if l.cursor >= l.top+rows {
		l.top = l.cursor - rows + 1
	}
	l.top = min(max(l.top, 0), max(len(l.shown)-rows, 0))
}

// selected is the entry under the cursor, if it is one ("..", is not).
func (l *listing) selected() (RemoteEntry, bool) {
	if l.cursor >= len(l.shown) || l.shown[l.cursor].Name == ".." {
		return RemoteEntry{}, false
	}
	return l.shown[l.cursor], true
}

// move handles the keys that move the cursor, and reports whether k was
// one of them.
func (l *listing) move(k string, rows int) bool {
	switch k {
	case "up", "k":
		l.cursor--
	case "down", "j":
		l.cursor++
	case "pgup":
		l.cursor -= rows
	case "pgdown":
		l.cursor += rows
	case "home", "g":
		l.cursor = 0
	case "end", "G":
		l.cursor = len(l.shown) - 1
	default:
		return false
	}
	return true
}

// wheel scrolls by three rows, keeping the cursor on screen.
func (l *listing) wheel(by, rows int) {
	l.top = min(max(l.top+3*by, 0), max(len(l.shown)-rows, 0))
	l.cursor = min(max(l.cursor, l.top), l.top+rows-1)
}

// transfer is one download or one send, as the list under the folder
// shows it: a percentage and a bar while it goes, ✓ or ✗ when it is over.
// done and total are written by the copy, away from the loop, and read
// by Draw.
type transfer struct {
	up          bool
	name        string
	done, total atomic.Int64
	started     time.Time
	// over, failed and note are the loop's: set when the copy returns.
	over, failed bool
	note         string
	err          error
	cancel       context.CancelFunc
}

// Remote is the browser's state. Its methods are called from one
// goroutine, RunRemote's; what reads the other machine runs away from it
// and comes back as a function to apply (async).
type Remote struct {
	fs        RemoteFS
	name      string
	downloads string

	far listing
	// near is this machine's folders while a file or folder to send is
	// being picked (⇡ send), nil otherwise.
	near *listing
	// nearHome is where the picking starts: the home folder the first
	// time, the folder last sent from after.
	nearHome string
	// sending is what was picked or dropped to send, while the folder of
	// the other machine it goes to is chosen; nil otherwise.
	sending []string
	// moving is the path there of what is being moved, while the folder it
	// goes to is chosen; "" otherwise. question is a line being typed, and
	// menu the menu, each nil when not up (remote_ops.go).
	moving   string
	question *question
	menu     *remoteMenu

	// cache is each folder of the other machine as last read, shown at
	// once when opened again while it is read anew; reading is the folders
	// being read for it.
	cache   map[string][]RemoteEntry
	reading map[string]bool
	// unreadable is the folders whose reading failed, which are not read
	// ahead again: a folder that cannot be read would be read forever.
	unreadable map[string]bool

	transfers []*transfer

	// edits are the files of the other machine open in an editor here,
	// by their path there (remote_edit.go); editDir holds their copies,
	// and openEditor opens one in a tab.
	edits      map[string]*edit
	editDir    string
	openEditor func(local string) error

	loading      bool
	hidden       bool
	status       string
	alert        bool
	cols, rows   int
	quit         bool
	lastClick    time.Time
	lastClickRow int
	// buttons are the bottom line's, and rows the transfers', where they
	// were last drawn.
	buttons      []remoteButton
	transferRows map[int]*transfer
	// generation is the folder being opened; an answer for one left since
	// is kept for the cache and not shown.
	generation int

	async   func(work func() func(*Remote))
	results chan func(*Remote)
}

type remoteButton struct {
	from, to int
	action   func()
}

// NewRemote is the browser of fs, named name on screen, saving to
// downloads. It starts in the folder the connection logs in to.
func NewRemote(fs RemoteFS, name, downloads string) *Remote {
	r := newRemote(fs, name, downloads)
	// What async work finds comes back to RunRemote's loop on results.
	r.results = make(chan func(*Remote), 64)
	r.async = func(work func() func(*Remote)) { go func() { r.results <- work() }() }
	r.home()
	return r
}

func newRemote(fs RemoteFS, name, downloads string) *Remote {
	r := &Remote{fs: fs, name: name, downloads: downloads, hidden: true, lastClickRow: -1,
		cache: map[string][]RemoteEntry{}, reading: map[string]bool{}, unreadable: map[string]bool{}}
	r.nearHome, _ = os.UserHomeDir()
	return r
}

// EditWith opens files to edit in a tab, through open. Without it the
// panel downloads and sends, and edits nothing.
func (r *Remote) EditWith(open func(local string) error) { r.openEditor = open }

// Quit reports whether the browser was told to close.
func (r *Remote) Quit() bool { return r.quit }

const remoteTimeout = 30 * time.Second

func (r *Remote) say(text string, alert bool) { r.status, r.alert = text, alert }

func (r *Remote) home() {
	r.loading = true
	r.say(i18n.T("connecting…"), false)
	r.generation++
	gen := r.generation
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), remoteTimeout)
		defer cancel()
		home, err := r.fs.Home(ctx)
		return func(r *Remote) {
			if gen != r.generation {
				return
			}
			if err != nil {
				r.loading = false
				r.say(i18n.Reason(err.Error()), true)
				return
			}
			r.say("", false)
			r.open(home)
		}
	})
}

// open shows a folder of the other machine: at once, as it was last read,
// when it has been, and as it is when the reading comes back.
func (r *Remote) open(dir string) {
	r.generation++
	gen := r.generation
	if entries, ok := r.cache[dir]; ok {
		r.far.set(dir, entries, r.hidden)
		r.loading = false
		r.clamp()
	} else {
		r.loading = true
	}
	r.read(dir, func(r *Remote, entries []RemoteEntry, err error) {
		if gen != r.generation {
			return
		}
		r.loading = false
		if err != nil {
			// The folder stays where it was: one that cannot be read
			// is said, not shown empty.
			r.far.back = ""
			r.say(dir+": "+i18n.Reason(err.Error()), true)
			return
		}
		r.far.set(dir, entries, r.hidden)
		r.clamp()
		r.prefetch()
	})
}

// read lists a folder away from the loop, keeps it in the cache, and hands
// it to then.
func (r *Remote) read(dir string, then func(*Remote, []RemoteEntry, error)) {
	r.reading[dir] = true
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), remoteTimeout)
		defer cancel()
		entries, err := r.fs.List(ctx, dir)
		return func(r *Remote) {
			delete(r.reading, dir)
			if err == nil {
				r.cache[dir] = entries
				delete(r.unreadable, dir)
			} else {
				r.unreadable[dir] = true
			}
			if then != nil {
				then(r, entries, err)
			}
		}
	})
}

// prefetch reads the folder the cursor is on, if it has not been, so that
// opening it shows it at once. One at a time: the cursor run down a long
// list should not start a listing for every folder it passes.
func (r *Remote) prefetch() {
	if r.near != nil || len(r.reading) > 0 {
		return
	}
	e, ok := r.far.selected()
	if !ok || !e.Dir {
		return
	}
	dir := path.Join(r.far.path, e.Name)
	if _, cached := r.cache[dir]; cached || r.unreadable[dir] {
		return
	}
	r.read(dir, func(r *Remote, _ []RemoteEntry, _ error) { r.prefetch() })
}

func (r *Remote) reload() {
	if r.far.path != "" {
		r.open(r.far.path)
	}
}

// activate opens the entry under the cursor: a folder is gone into, a file
// downloaded — or, while picking, sent.
func (r *Remote) activate() {
	if r.near != nil {
		r.activateNear()
		return
	}
	if r.far.cursor >= len(r.far.shown) || r.far.path == "" {
		return
	}
	e := r.far.shown[r.far.cursor]
	switch {
	case e.Name == "..":
		r.up()
	case e.Dir:
		r.open(path.Join(r.far.path, e.Name))
	case r.choosing():
		// A file is no place to send to: the folder it is in is.
	default:
		r.download()
	}
}

// up goes to the folder above.
func (r *Remote) up() {
	if r.near != nil {
		r.openNear(filepath.Dir(r.near.path), filepath.Base(r.near.path))
		return
	}
	if r.far.path == "/" || r.far.path == "" {
		return
	}
	r.far.back = path.Base(r.far.path)
	r.open(path.Dir(r.far.path))
}

func (r *Remote) goHome() {
	if r.near != nil {
		home, _ := os.UserHomeDir()
		r.openNear(home, "")
		return
	}
	r.home()
}

// startTransfer adds one to the list and runs copy away from the loop.
func (r *Remote) startTransfer(up bool, name string, copy func(ctx context.Context, progress Progress) (string, error), done func(*Remote, *transfer, string)) {
	r.startTransferThen(up, name, copy, done, nil)
}

// startTransferThen is startTransfer with ended told when it is over,
// whether it went or not. Given here rather than set on the transfer
// after: the copy may be over before this returns.
func (r *Remote) startTransferThen(up bool, name string, copy func(ctx context.Context, progress Progress) (string, error), done func(*Remote, *transfer, string), ended func(*Remote, *transfer)) {
	ctx, cancel := context.WithCancel(context.Background())
	tr := &transfer{up: up, name: name, started: time.Now(), cancel: cancel}
	r.transfers = append(r.transfers, tr)
	r.async(func() func(*Remote) {
		// No timeout: a large file over a slow link takes what it takes.
		result, err := copy(ctx, func(d, total int64) {
			tr.done.Store(d)
			tr.total.Store(total)
		})
		cancel()
		return func(r *Remote) {
			tr.over = true
			if err != nil {
				tr.failed, tr.note, tr.err = true, i18n.Reason(err.Error()), err
				r.say(name+": "+i18n.Reason(err.Error()), true)
			} else {
				done(r, tr, result)
			}
			if ended != nil {
				ended(r, tr)
			}
			r.pruneTransfers()
		}
	})
}

// keptTransfers is how many that are over stay listed, newest first.
const keptTransfers = 3

func (r *Remote) pruneTransfers() {
	over := 0
	for i := len(r.transfers) - 1; i >= 0; i-- {
		if r.transfers[i].over {
			over++
			if over > keptTransfers {
				r.transfers = append(r.transfers[:i], r.transfers[i+1:]...)
			}
		}
	}
}

// Running reports whether a copy is going, which RunRemote redraws for.
func (r *Remote) Running() bool {
	for _, tr := range r.transfers {
		if !tr.over {
			return true
		}
	}
	return false
}

// download fetches the entry under the cursor, a folder whole.
func (r *Remote) download() {
	if r.choosing() {
		return
	}
	e, ok := r.far.selected()
	if !ok {
		return
	}
	remote := path.Join(r.far.path, e.Name)
	r.say("", false)
	r.startTransfer(false, e.Name, func(ctx context.Context, p Progress) (string, error) {
		return r.fs.Fetch(ctx, remote, e.Dir, r.downloads, p)
	}, func(r *Remote, tr *transfer, saved string) {
		tr.note = tildeHome(saved)
		r.say(i18n.T("saved ")+tildeHome(saved), false)
	})
}

// --- sending -------------------------------------------------------------

// pick puts this machine's folders up, to choose what to send.
func (r *Remote) pick() {
	if r.far.path == "" {
		r.say(i18n.T("not connected yet"), true)
		return
	}
	r.near = &listing{}
	r.openNear(r.nearHome, "")
	r.say(i18n.T("pick what to send"), false)
}

// openNear shows a folder of this machine, the cursor on back if it is
// there. Read here and now: the disk answers in no time, the other
// machine's round trips are what is run away from the loop.
func (r *Remote) openNear(dir, back string) {
	entries, err := localList(dir)
	if err != nil {
		r.say(i18n.Reason(err.Error()), true)
		return
	}
	r.near.back = back
	r.near.set(dir, entries, r.hidden)
	r.clamp()
}

// localList is what is in a folder of this machine, as listScript says it
// of the other one.
func localList(dir string) ([]RemoteEntry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]RemoteEntry, 0, len(items))
	for _, it := range items {
		e := RemoteEntry{Name: it.Name(), Dir: it.IsDir()}
		if it.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(dir, it.Name())); err == nil && info.IsDir() {
				e.Dir = true
			} else if err != nil || !info.Mode().IsRegular() {
				e.Link = true
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func (r *Remote) activateNear() {
	if r.near.cursor >= len(r.near.shown) {
		return
	}
	e := r.near.shown[r.near.cursor]
	switch {
	case e.Name == "..":
		r.up()
	case e.Dir:
		r.openNear(filepath.Join(r.near.path, e.Name), "")
	default:
		r.choosePicked()
	}
}

// choosePicked takes what the cursor is on while picking — a file, or a
// folder whole; on "..", the folder shown — and goes on to where it goes.
func (r *Remote) choosePicked() {
	local := r.near.path
	if e, ok := r.near.selected(); ok {
		local = filepath.Join(r.near.path, e.Name)
	}
	r.nearHome = r.near.path
	r.near = nil
	r.chooseDestination([]string{local})
}

// chooseDestination shows the other machine's folders to pick the one
// paths go to. The owner's ask: what is sent goes where they choose, not
// wherever the panel happened to be.
func (r *Remote) chooseDestination(paths []string) {
	r.sending, r.moving, r.question, r.menu = paths, "", nil, nil
	r.say("", false)
}

// sendTarget is the folder of the other machine a send would go to now:
// the folder under the cursor, or the one shown when the cursor is on
// "..", a file, or nothing.
func (r *Remote) sendTarget() string {
	if e, ok := r.far.selected(); ok && e.Dir {
		return path.Join(r.far.path, e.Name)
	}
	return r.far.path
}

// sendHere sends what was picked or dropped to the folder chosen.
func (r *Remote) sendHere() {
	if r.sending == nil || r.far.path == "" {
		return
	}
	paths, dest := r.sending, r.sendTarget()
	r.sending = nil
	r.send(paths, dest)
}

func (r *Remote) cancelSend() {
	r.near, r.sending, r.moving = nil, nil, ""
	r.say("", false)
}

// send copies files and folders of this machine into the folder dest of
// the other one, each a transfer of its own.
func (r *Remote) send(paths []string, dest string) {
	for _, local := range paths {
		info, err := os.Stat(local)
		if err != nil {
			r.say(i18n.Reason(err.Error()), true)
			continue
		}
		name, dir := filepath.Base(local), info.IsDir()
		r.startTransfer(true, name, func(ctx context.Context, p Progress) (string, error) {
			return r.fs.Put(ctx, local, dir, dest, p)
		}, func(r *Remote, tr *transfer, given string) {
			tr.note = path.Join(dest, given)
			r.say(i18n.T("sent → ")+path.Join(dest, given), false)
			delete(r.cache, dest)
			if r.far.path == dest {
				r.reload()
			}
		})
	}
}

// Paste takes what the terminal pasted. A file or folder dragged from the
// file manager and dropped on the panel arrives so — its path, quoted the
// way the terminal quotes it — and goes on to the choice of where it goes.
// Anything else pasted is not a key, and is let go.
func (r *Remote) Paste(text string) {
	if r.question != nil {
		// A name pasted into the question is typing, not a drop.
		r.question.text += strings.Map(func(c rune) rune {
			if c < ' ' || c == 0x7f {
				return -1
			}
			return c
		}, text)
		return
	}
	paths := droppedPaths(text)
	if len(paths) == 0 {
		r.say(i18n.T("drop a file or a folder here to send it"), false)
		return
	}
	if r.far.path == "" {
		r.say(i18n.T("not connected yet"), true)
		return
	}
	r.near = nil
	r.chooseDestination(paths)
}

// sendingLabel names what is being sent: the one, or how many.
func (r *Remote) sendingLabel() string {
	if len(r.sending) == 1 {
		return filepath.Base(r.sending[0])
	}
	return strconv.Itoa(len(r.sending)) + i18n.T(" items")
}

// --- keys, mouse, drawing --------------------------------------------------

// current is the listing in view.
func (r *Remote) current() *listing {
	if r.near != nil {
		return r.near
	}
	return &r.far
}

func (r *Remote) toggleHidden() {
	r.hidden = !r.hidden
	r.far.sort(r.hidden)
	if r.near != nil {
		r.near.sort(r.hidden)
	}
	r.clamp()
}

// shownTransfers is how many transfers are listed: all of them, but never
// so many that fewer than three entries of the folder are left.
func (r *Remote) shownTransfers() int {
	return min(len(r.transfers), max(r.rows-7-r.opsRows(), 0))
}

// listRows is how many entries fit: the name and the folder above them,
// the transfers, the message and the buttons below.
func (r *Remote) listRows() int { return max(r.rows-4-r.opsRows()-r.shownTransfers(), 1) }

// opsRows is the line of buttons that make, move and delete, over the
// copies' line: there while the folders are just being looked at, in a
// panel tall enough to spare it.
func (r *Remote) opsRows() int {
	if r.near != nil || r.choosing() || r.rows < 9 {
		return 0
	}
	return 1
}

func (r *Remote) clamp() { r.current().clamp(r.listRows()) }

// Key handles a key.
func (r *Remote) Key(k Key) {
	switch {
	case r.question != nil:
		r.questionKey(k)
		return
	case r.menu != nil:
		r.menuKey(k)
		return
	}
	l := r.current()
	if l.move(k.Name, r.listRows()) {
		r.clamp()
		r.prefetch()
		return
	}
	switch k.Name {
	case "enter", "right", "l":
		r.activate()
	case "left", "h", "backspace":
		r.up()
	case "~":
		r.goHome()
	case ".":
		r.toggleHidden()
	}
	switch {
	case r.near != nil:
		switch k.Name {
		case "s":
			r.choosePicked()
		case "esc", "q":
			r.cancelSend()
		}
	case r.choosing():
		switch k.Name {
		case "s":
			r.putHere()
		case "esc", "q":
			r.cancelSend()
		case "r":
			r.reload()
		}
	default:
		if op, ok := opKey(k.Name); ok {
			r.runOp(op)
			return
		}
		switch k.Name {
		case "m":
			r.openMenu()
		case "R":
			if e, ok := r.far.selected(); ok {
				r.askRename(e)
			}
		case "d":
			r.download()
		case "e":
			r.edit()
		case "u", "s":
			r.pick()
		case "r":
			r.reload()
		case "q", "ctrl+c":
			r.quit = true
		}
	}
	r.clamp()
}

// Mouse handles a click or the wheel: a click picks an entry, a second one
// on it opens it, and the bottom line's buttons do what they say. A click
// on a transfer going on asks to stop it at its ✕; on one that is over, it
// puts it away.
func (r *Remote) Mouse(ev Mouse) {
	switch {
	case r.menu != nil:
		r.menuMouse(ev)
		return
	case r.question != nil && (ev.Y != r.rows-1 || ev.Wheel != 0):
		return
	}
	l := r.current()
	if ev.Wheel != 0 {
		l.wheel(ev.Wheel, r.listRows())
		r.clamp()
		return
	}
	if ev.Press && ev.Button == 2 && r.opsRows() > 0 && r.far.path != "" {
		// A right-click is the menu, on the entry under it or, below the
		// last, on the folder shown.
		row := ev.Y - 2
		if row < 0 || row >= r.listRows() {
			return
		}
		if l.top+row < len(l.shown) {
			l.cursor = l.top + row
			r.openMenu()
			return
		}
		was := l.cursor
		l.cursor = len(l.shown) // nothing under it
		r.openMenu()
		l.cursor = was
		return
	}
	if !ev.Press || ev.Button != 0 {
		return
	}
	if r.question == nil && r.opsRows() > 0 && ev.Y == r.rows-2 {
		if op, ok := opAt(ev.X, r.cols); ok {
			r.runOp(op)
		}
		return
	}
	if ev.Y == r.rows-1 {
		for _, b := range r.buttons {
			if ev.X >= b.from && ev.X < b.to {
				b.action()
				r.clamp()
				return
			}
		}
		return
	}
	if tr, ok := r.transferRows[ev.Y]; ok {
		switch {
		case !tr.over && ev.X >= r.cols-3:
			tr.cancel()
		case tr.over:
			for i, t := range r.transfers {
				if t == tr {
					r.transfers = append(r.transfers[:i], r.transfers[i+1:]...)
					break
				}
			}
			r.clamp()
		}
		return
	}
	row := ev.Y - 2
	if row < 0 || row >= r.listRows() || l.top+row >= len(l.shown) {
		return
	}
	i := l.top + row
	now := time.Now()
	double := i == r.lastClickRow && now.Sub(r.lastClick) < doubleClick
	l.cursor, r.lastClickRow, r.lastClick = i, i, now
	if double {
		r.lastClickRow = -1
		r.activate()
	} else {
		r.prefetch()
	}
	r.clamp()
}

var (
	styleRemoteDir  = vt.Style{FG: vt.IndexedColor(4), Attrs: vt.AttrBold}
	styleRemoteLink = vt.Style{FG: vt.IndexedColor(6)}
	styleButton     = vt.Style{FG: pillFG, BG: pillBG} // as the file buttons (fileops.go)
	styleButtonGo   = vt.Style{BG: vt.IndexedColor(2), FG: vt.IndexedColor(0), Attrs: vt.AttrBold}
	// styleNear is the heading while this machine's folders are up, so
	// which machine is shown is never a guess.
	styleNear = vt.Style{FG: vt.IndexedColor(3), Attrs: vt.AttrBold}
)

// Draw paints the browser into g.
func (r *Remote) Draw(g *vt.Grid) {
	r.cols, r.rows = g.Cols(), g.Rows()
	g.Clear(styleNormal)
	r.clamp()
	if r.cols < 4 || r.rows < 5 {
		return
	}
	if r.menu != nil {
		r.drawMenu(g)
		return
	}
	l := r.current()
	switch {
	case r.near != nil:
		put(g, 1, 0, truncate(i18n.T("⇡ send what? (this machine)"), r.cols-2), styleNear, r.cols)
	case r.sending != nil:
		put(g, 1, 0, truncate("⇡ "+r.sendingLabel()+i18n.T(" → where?"), r.cols-2), styleNear, r.cols)
	case r.moving != "":
		put(g, 1, 0, truncate(i18n.T("move where? ")+path.Base(r.moving), r.cols-2), styleNear, r.cols)
	default:
		put(g, 1, 0, truncate("⇄ "+r.name, r.cols-2), styleProject, r.cols)
	}
	where := l.path
	if where == "" {
		where = "…"
	}
	put(g, 1, 1, truncateLeft(where, r.cols-2), styleDim, r.cols)

	for row := 0; row < r.listRows() && l.top+row < len(l.shown); row++ {
		i := l.top + row
		e := l.shown[i]
		y := row + 2
		style, mark, name := styleNormal, "  ", e.Name
		switch {
		case e.Dir:
			style, mark, name = styleRemoteDir, "▸ ", e.Name+"/"
		case e.Link:
			style = styleRemoteLink
		}
		if strings.HasPrefix(e.Name, ".") && e.Name != ".." || r.choosing() && !e.Dir {
			style.Attrs |= vt.AttrDim
		}
		if i == l.cursor {
			fill(g, y, 0, r.cols, styleSel)
			style.BG, style.Attrs = styleSel.BG, style.Attrs|vt.AttrBold
		}
		put(g, 1, y, mark+truncate(name, r.cols-4), style, r.cols)
	}
	if r.loading && len(l.shown) == 0 && r.near == nil {
		put(g, 1, 2, "…", styleDim, r.cols)
	}

	r.drawTransfers(g)

	msg, msgStyle := r.status, styleDim
	if r.alert {
		msgStyle = styleErr
	}
	if msg == "" && r.loading {
		msg = i18n.T("reading…")
	}
	put(g, 1, r.rows-2-r.opsRows(), truncate(msg, r.cols-2), msgStyle, r.cols)
	if r.question != nil {
		r.drawQuestion(g)
	} else if r.opsRows() > 0 {
		drawOps(g, r.rows-2, r.cols)
	}
	r.drawButtons(g)
}

// drawTransfers lists the copies above the message line: each one's name,
// how far it is with a bar and a percentage, and ✕ to stop it; ✓ or ✗
// when it is over.
func (r *Remote) drawTransfers(g *vt.Grid) {
	r.transferRows = map[int]*transfer{}
	n := r.shownTransfers()
	from := len(r.transfers) - n
	for i := 0; i < n; i++ {
		tr := r.transfers[from+i]
		y := r.rows - 2 - r.opsRows() - n + i
		r.transferRows[y] = tr
		arrow := "⇣ "
		if tr.up {
			arrow = "⇡ "
		}
		switch {
		case tr.over && tr.failed:
			x := put(g, 1, y, "✗ ", styleRed, r.cols)
			put(g, x, y, truncate(tr.name+": "+tr.note, r.cols-x-1), styleRed, r.cols)
		case tr.over:
			x := put(g, 1, y, "✓ ", styleGreen, r.cols)
			put(g, x, y, truncate(tr.name, r.cols-x-1), styleNormal, r.cols)
		default:
			done, total := tr.done.Load(), tr.total.Load()
			pct := 0
			if total > 0 {
				// A folder's size is du's guess, and the copy is not over
				// until it says so: never 100% before the ✓.
				pct = min(int(done*100/total), 99)
			}
			tail := fmt.Sprintf(" %3d%% ✕", pct)
			barW := min(10, max(r.cols-2-len(arrow)-8-len([]rune(tail)), 0))
			nameW := r.cols - 2 - 2 - barW - len([]rune(tail)) - 1
			x := put(g, 1, y, arrow, styleAccent, r.cols)
			x = put(g, x, y, truncate(tr.name, nameW), styleNormal, r.cols)
			x = max(x+1, r.cols-1-barW-len([]rune(tail)))
			filled := barW * pct / 100
			put(g, x, y, strings.Repeat("█", filled), styleGreen, r.cols)
			put(g, x+filled, y, strings.Repeat("░", barW-filled), styleDim, r.cols)
			put(g, x+barW, y, tail, styleNormal, r.cols)
		}
	}
}

// drawButtons draws the bottom line's buttons, for the mouse; the keys do
// the same (README).
func (r *Remote) drawButtons(g *vt.Grid) {
	r.buttons = r.buttons[:0]
	x := 1
	button := func(label string, style vt.Style, action func()) {
		if x+len([]rune(label)) > r.cols {
			return
		}
		from := x
		x = put(g, x, r.rows-1, label, style, r.cols)
		r.buttons = append(r.buttons, remoteButton{from: from, to: x, action: action})
		x++
	}
	hiddenLabel := " .* "
	if !r.hidden {
		hiddenLabel = " .  "
	}
	switch {
	case r.question != nil:
		button(i18n.T(" ✓ ok "), styleButtonGo, r.answer)
		button(i18n.T(" ✕ cancel "), styleButton, func() { r.question = nil })
	case r.near != nil:
		button(i18n.T(" ▸ next "), styleButtonGo, r.choosePicked)
		button(" ✕ ", styleButton, r.cancelSend)
		button(" ↑ ", styleButton, r.up)
		button(" ~ ", styleButton, r.goHome)
		button(hiddenLabel, styleButton, r.toggleHidden)
	case r.sending != nil:
		target := path.Base(r.sendTarget())
		if r.sendTarget() == r.far.path {
			target = i18n.T("here")
		} else {
			target += "/"
		}
		label := i18n.T(" ⇡ send to ") + target + " "
		if len([]rune(label)) > r.cols-8 {
			label = i18n.T(" ⇡ send ") + truncate(target, max(r.cols-17, 3)) + " "
		}
		button(label, styleButtonGo, r.sendHere)
		button(" ✕ ", styleButton, r.cancelSend)
		button(" ↑ ", styleButton, r.up)
	case r.moving != "":
		button(moveButton(path.Base(r.sendTarget()), r.sendTarget() == r.far.path, r.cols), styleButtonGo, r.moveHere)
		button(" ✕ ", styleButton, r.cancelSend)
		button(" ↑ ", styleButton, r.up)
	default:
		// The two copies first, and signs alone where words do not fit: a
		// button with no room is left out, and in the ide layout's narrow
		// column the one left out was send, so there was no way to send
		// anything with the mouse, nor a sign that it could be done.
		download, send, edit := i18n.T(" ⇣ download "), i18n.T(" ⇡ send "), i18n.T(" ✎ edit ")
		if r.cols < 31 {
			edit = " ✎ "
		}
		if r.cols < 26 {
			download, send = " ⇣ ", " ⇡ "
		}
		button(download, styleButton, r.download)
		button(send, styleButton, r.pick)
		if r.openEditor != nil {
			button(edit, styleButton, r.edit)
		}
		button(" ↑ ", styleButton, r.up)
		button(" ⟳ ", styleButton, r.reload)
		button(" ~ ", styleButton, r.home)
		button(hiddenLabel, styleButton, r.toggleHidden)
	}
}

// The browser's terminal modes are the tree's and bracketed paste, which
// is how a file dropped on the panel arrives: its path, marked as pasted
// rather than typed, so a "q" in it is not taken for the key that closes.
const (
	enterRemoteScreen = enterScreen + "\x1b[?2004h"
	leaveRemoteScreen = "\x1b[?2004l" + leaveScreen
)

// progressEvery is how often the bars move while a copy goes.
const progressEvery = 150 * time.Millisecond

// RunRemote runs the browser on the terminal until it is told to quit.
func RunRemote(r *Remote, in *os.File, out io.Writer) error {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
	// The copies being edited go with the panel: one may hold a .env.
	defer r.closeEdits()
	_, _ = io.WriteString(out, enterRemoteScreen)
	defer io.WriteString(out, leaveRemoteScreen)

	input := make(chan []byte, 16)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := in.Read(buf)
			if n > 0 {
				input <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(input)
				return
			}
		}
	}()
	resized := make(chan struct{}, 1)
	stop := notifyResize(resized)
	defer stop()
	tick := time.NewTicker(progressEvery)
	defer tick.Stop()

	painter := vt.NewPainter()
	var grid *vt.Grid
	var pending []byte
	draw := func() {
		cols, rows, err := term.GetSize(fd)
		if err != nil || cols <= 0 || rows <= 0 {
			cols, rows = 30, 20
		}
		if grid == nil || grid.Cols() != cols || grid.Rows() != rows {
			grid = vt.NewGrid(cols, rows, 0)
			painter.Invalidate()
		}
		r.Draw(grid)
		_, _ = out.Write(painter.Paint(grid, 0, 0, false))
	}
	draw()
	for !r.quit {
		select {
		case apply := <-r.results:
			apply(r)
		case data, ok := <-input:
			if !ok {
				return nil
			}
			events, rest := Parse(append(pending, data...))
			pending = rest
			for _, ev := range events {
				switch e := ev.(type) {
				case Paste:
					r.Paste(e.Text)
				case Key:
					r.Key(e)
				case Mouse:
					r.Mouse(e)
				}
			}
		case <-tick.C:
			// A save in the editor is noticed here, a stat per open file.
			saved := r.Editing() && r.checkEdits()
			if !saved && !r.Running() {
				continue
			}
		case <-resized:
		}
		draw()
	}
	// Copies still going are stopped: their pieces are cleaned up as each
	// one returns, here and there, rather than left as files that look
	// whole.
	for _, tr := range r.transfers {
		if !tr.over {
			tr.cancel()
		}
	}
	deadline := time.After(3 * time.Second)
	for r.Running() {
		select {
		case apply := <-r.results:
			apply(r)
		case <-deadline:
			return nil
		}
	}
	return nil
}
