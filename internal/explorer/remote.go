package explorer

import (
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/term"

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
	Fetch(ctx context.Context, remote string, dir bool, dest string) (string, error)
	// Put copies local into the folder dest there, and returns the name
	// it was given.
	Put(ctx context.Context, local string, dir bool, dest string) (string, error)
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
	// back is the folder just left by "..", to put the cursor on.
	back string
}

// set shows dir's entries, the cursor at the top of a folder just entered
// and on the one just left when going up.
func (l *listing) set(dir string, entries []RemoteEntry, hidden bool) {
	moved := dir != l.path
	l.path, l.entries = dir, entries
	l.sort(hidden)
	if moved {
		l.cursor, l.top = 0, 0
		for i, e := range l.shown {
			if l.back != "" && e.Name == l.back {
				l.cursor = i
			}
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

	loading      bool
	hidden       bool
	status       string
	alert        bool
	cols, rows   int
	quit         bool
	lastClick    time.Time
	lastClickRow int
	// buttons are the bottom line's, where they were last drawn.
	buttons []remoteButton
	// generation is the folder being read; an answer for one left since
	// is dropped.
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
	r := &Remote{fs: fs, name: name, downloads: downloads, hidden: true, lastClickRow: -1}
	r.nearHome, _ = os.UserHomeDir()
	// What async work finds comes back to RunRemote's loop on results.
	r.results = make(chan func(*Remote), 16)
	r.async = func(work func() func(*Remote)) { go func() { r.results <- work() }() }
	r.home()
	return r
}

// Quit reports whether the browser was told to close.
func (r *Remote) Quit() bool { return r.quit }

const remoteTimeout = 30 * time.Second

func (r *Remote) say(text string, alert bool) { r.status, r.alert = text, alert }

func (r *Remote) home() {
	r.loading = true
	r.say("connecting…", false)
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
				r.say(err.Error(), true)
				return
			}
			r.say("", false)
			r.open(home)
		}
	})
}

// open reads a folder of the other machine and shows it.
func (r *Remote) open(dir string) {
	r.loading = true
	r.generation++
	gen := r.generation
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), remoteTimeout)
		defer cancel()
		entries, err := r.fs.List(ctx, dir)
		return func(r *Remote) {
			if gen != r.generation {
				return
			}
			r.loading = false
			if err != nil {
				// The folder stays where it was: one that cannot be read
				// is said, not shown empty.
				r.far.back = ""
				r.say(dir+": "+err.Error(), true)
				return
			}
			r.far.set(dir, entries, r.hidden)
			r.clamp()
		}
	})
}

func (r *Remote) reload() {
	if !r.loading && r.far.path != "" {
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
	if r.far.cursor >= len(r.far.shown) || r.loading {
		return
	}
	e := r.far.shown[r.far.cursor]
	switch {
	case e.Name == "..":
		r.up()
	case e.Dir:
		r.open(path.Join(r.far.path, e.Name))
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
	if r.far.path == "/" || r.far.path == "" || r.loading {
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

// download fetches the entry under the cursor, a folder whole.
func (r *Remote) download() {
	e, ok := r.far.selected()
	if !ok {
		return
	}
	remote := path.Join(r.far.path, e.Name)
	r.say("downloading "+e.Name+"…", false)
	r.async(func() func(*Remote) {
		// No timeout: a large file over a slow link takes what it takes.
		saved, err := r.fs.Fetch(context.Background(), remote, e.Dir, r.downloads)
		return func(r *Remote) {
			if err != nil {
				r.say(e.Name+" not downloaded: "+err.Error(), true)
				return
			}
			r.say("saved "+tildeHome(saved), false)
		}
	})
}

// --- sending -------------------------------------------------------------

// pick puts this machine's folders up, to choose what to send.
func (r *Remote) pick() {
	if r.far.path == "" {
		r.say("not connected yet", true)
		return
	}
	r.near = &listing{}
	r.openNear(r.nearHome, "")
	r.say("pick a file or a folder to send to "+r.far.path, false)
}

// openNear shows a folder of this machine, the cursor on back if it is
// there. Read here and now: the disk answers in no time, the other
// machine's round trips are what is run away from the loop.
func (r *Remote) openNear(dir, back string) {
	entries, err := localList(dir)
	if err != nil {
		r.say(err.Error(), true)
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
		r.sendPicked()
	}
}

// sendPicked sends what the cursor is on while picking: a file, or a
// folder whole. On "..", it is the folder shown that is sent.
func (r *Remote) sendPicked() {
	local := r.near.path
	if e, ok := r.near.selected(); ok {
		local = filepath.Join(r.near.path, e.Name)
	}
	r.nearHome = r.near.path
	r.near = nil
	r.send([]string{local})
}

func (r *Remote) cancelPick() {
	r.near = nil
	r.say("", false)
}

// send copies files and folders of this machine into the folder of the
// other one shown, one after another, saying how it went.
func (r *Remote) send(paths []string) {
	if r.far.path == "" {
		r.say("not connected yet", true)
		return
	}
	dest := r.far.path
	for _, local := range paths {
		info, err := os.Stat(local)
		if err != nil {
			r.say(err.Error(), true)
			continue
		}
		name := filepath.Base(local)
		r.say("sending "+name+"…", false)
		dir := info.IsDir()
		r.async(func() func(*Remote) {
			given, err := r.fs.Put(context.Background(), local, dir, dest)
			return func(r *Remote) {
				if err != nil {
					r.say(name+" not sent: "+err.Error(), true)
					return
				}
				r.say("sent "+name+" → "+path.Join(dest, given), false)
				if r.far.path == dest {
					r.reload()
				}
			}
		})
	}
}

// Paste takes what the terminal pasted. A file or folder dragged from the
// file manager and dropped on the panel arrives so — its path, quoted the
// way the terminal quotes it — and is sent to the folder shown. Anything
// else pasted is not a key, and is let go.
func (r *Remote) Paste(text string) {
	paths := droppedPaths(text)
	if len(paths) == 0 {
		r.say("drop a file or a folder here to send it", false)
		return
	}
	r.near = nil
	r.send(paths)
}

// droppedPaths reads the paths a drop pasted: one path as it is, or
// several, each quoted as a shell word ('a b', a\ b, "a b") or written as
// a file:// address, as terminals differ in. Only paths that exist here
// are kept.
func droppedPaths(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if isLocal(text) {
		return []string{text}
	}
	var out []string
	for _, w := range shellWords(text) {
		if strings.HasPrefix(w, "file://") {
			w = fileURLPath(w)
		}
		if isLocal(w) {
			out = append(out, w)
		}
	}
	return out
}

func isLocal(p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// shellWords splits text as sh would split words, with quotes and
// backslashes, and nothing expanded.
func shellWords(text string) []string {
	var words []string
	var cur strings.Builder
	in := false
	var quote rune
	esc := false
	for _, c := range text {
		switch {
		case esc:
			cur.WriteRune(c)
			esc = false
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case quote == '"':
			switch c {
			case '"':
				quote = 0
			case '\\':
				esc = true
			default:
				cur.WriteRune(c)
			}
		case c == '\\':
			esc, in = true, true
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(c)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}

// fileURLPath is the path of a file:// address, its %xx read.
func fileURLPath(u string) string {
	p := strings.TrimPrefix(u, "file://")
	if i := strings.IndexByte(p, '/'); i > 0 {
		p = p[i:] // file://host/path
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '%' && i+2 < len(p) && isHex(p[i+1]) && isHex(p[i+2]) {
			b.WriteByte(unhex(p[i+1])<<4 | unhex(p[i+2]))
			i += 2
			continue
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// tildeHome writes the home folder as ~, which is shorter on a narrow
// panel and says the same.
func tildeHome(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return p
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

// listRows is how many entries fit: the name and the folder above them,
// the message and the buttons below.
func (r *Remote) listRows() int { return max(r.rows-4, 1) }

func (r *Remote) clamp() { r.current().clamp(r.listRows()) }

// Key handles a key.
func (r *Remote) Key(k Key) {
	l := r.current()
	if l.move(k.Name, r.listRows()) {
		r.clamp()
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
	if r.near != nil {
		switch k.Name {
		case "s":
			r.sendPicked()
		case "esc", "q":
			r.cancelPick()
		}
	} else {
		switch k.Name {
		case "d":
			r.download()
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
// on it opens it, and the bottom line's buttons do what they say.
func (r *Remote) Mouse(ev Mouse) {
	l := r.current()
	if ev.Wheel != 0 {
		l.wheel(ev.Wheel, r.listRows())
		r.clamp()
		return
	}
	if !ev.Press || ev.Button != 0 {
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
	}
	r.clamp()
}

var (
	styleRemoteDir  = vt.Style{FG: vt.IndexedColor(4), Attrs: vt.AttrBold}
	styleRemoteLink = vt.Style{FG: vt.IndexedColor(6)}
	styleButton     = vt.Style{BG: vt.IndexedColor(8)}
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
	l := r.current()
	if r.near != nil {
		put(g, 1, 0, truncate("⇡ send to ⇄ "+r.name+" · from here:", r.cols-2), styleNear, r.cols)
	} else {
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
		if strings.HasPrefix(e.Name, ".") && e.Name != ".." {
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

	msg, msgStyle := r.status, styleDim
	if r.alert {
		msgStyle = styleErr
	}
	if msg == "" && r.loading {
		msg = "reading…"
	}
	put(g, 1, r.rows-2, truncate(msg, r.cols-2), msgStyle, r.cols)

	// The buttons, for the mouse; the keys do the same (README).
	r.buttons = r.buttons[:0]
	x := 1
	button := func(label string, action func()) {
		if x+len([]rune(label)) > r.cols {
			return
		}
		from := x
		x = put(g, x, r.rows-1, label, styleButton, r.cols)
		r.buttons = append(r.buttons, remoteButton{from: from, to: x, action: action})
		x++
	}
	hiddenLabel := " .* "
	if !r.hidden {
		hiddenLabel = " .  "
	}
	if r.near != nil {
		button(" ⇡ send ", r.sendPicked)
		button(" ✕ ", r.cancelPick)
		button(" ↑ ", r.up)
		button(" ~ ", r.goHome)
		button(hiddenLabel, r.toggleHidden)
		return
	}
	button(" ⇣ download ", r.download)
	button(" ⇡ send ", r.pick)
	button(" ↑ ", r.up)
	button(" ⟳ ", r.reload)
	button(" ~ ", r.home)
	button(hiddenLabel, r.toggleHidden)
}

// The browser's terminal modes are the tree's and bracketed paste, which
// is how a file dropped on the panel arrives: its path, marked as pasted
// rather than typed, so a "q" in it is not taken for the key that closes.
const (
	enterRemoteScreen = enterScreen + "\x1b[?2004h"
	leaveRemoteScreen = "\x1b[?2004l" + leaveScreen
)

// RunRemote runs the browser on the terminal until it is told to quit.
func RunRemote(r *Remote, in *os.File, out io.Writer) error {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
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
		case <-resized:
		}
		draw()
	}
	return nil
}
