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
// other machine's folders, hidden ones too, to walk through and download
// from. The tree beside a local tab reads the disk it runs on, and in a
// connection's space that is the wrong machine — the owner asked for the
// one they are logged into instead, and for a way to take anything on it
// home.
//
// It is a small program of its own rather than the tree over another
// filesystem: the tree is built on git, a file watcher and an editor
// opened in place, none of which reaches across ssh, and every folder read
// is a round trip here, where the tree reads a hundred at once.

// RemoteEntry is one thing in a folder of the other machine.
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
	Fetch(ctx context.Context, remote string, dir bool, dest string) (string, error)
}

// Remote is the browser's state. Its methods are called from one
// goroutine, Run's; what reads the other machine runs away from it and
// comes back as a function to apply (async).
type Remote struct {
	fs        RemoteFS
	name      string
	downloads string

	path    string
	entries []RemoteEntry
	// shown is entries as listed: ".." first, folders, then files.
	shown        []RemoteEntry
	cursor, top  int
	loading      bool
	hidden       bool
	status       string
	alert        bool
	fetching     int
	cols, rows   int
	quit         bool
	lastClick    time.Time
	lastClickRow int
	// buttons are the bottom line's, where they were last drawn.
	buttons []remoteButton
	// generation is the folder being read; an answer for one left since
	// is dropped.
	generation int
	// back is the folder just left by "..", to put the cursor on.
	back string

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
	// What async work finds comes back to RunRemote's loop on results.
	r.results = make(chan func(*Remote), 16)
	r.async = func(work func() func(*Remote)) { go func() { r.results <- work() }() }
	r.home()
	return r
}

// Quit reports whether the browser was told to close.
func (r *Remote) Quit() bool { return r.quit }

const remoteTimeout = 30 * time.Second

func (r *Remote) home() {
	r.loading, r.status, r.alert = true, "connecting…", false
	r.generation++
	gen := r.generation
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), remoteTimeout)
		defer cancel()
		home, err := r.fs.Home(ctx)
		if err != nil {
			return func(r *Remote) {
				if gen == r.generation {
					r.loading, r.status, r.alert = false, err.Error(), true
				}
			}
		}
		return func(r *Remote) {
			if gen == r.generation {
				r.open(home)
			}
		}
	})
}

// open reads a folder and shows it.
func (r *Remote) open(dir string) {
	r.loading, r.status, r.alert = true, "", false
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
				r.status, r.alert = dir+": "+err.Error(), true
				return
			}
			moved := dir != r.path
			r.path, r.entries = dir, entries
			r.list()
			if moved {
				r.cursor, r.top = 0, 0
				if r.back != "" {
					for i, e := range r.shown {
						if e.Name == r.back {
							r.cursor = i
						}
					}
				}
			}
			r.back = ""
			r.clamp()
		}
	})
}

// list sorts what is shown: "..", the folders, the rest, each by name
// with case set aside, and the hidden ones only while they are shown.
func (r *Remote) list() {
	sel := ""
	if r.cursor < len(r.shown) {
		sel = r.shown[r.cursor].Name
	}
	r.shown = r.shown[:0]
	if r.path != "/" {
		r.shown = append(r.shown, RemoteEntry{Name: "..", Dir: true})
	}
	var rest []RemoteEntry
	for _, e := range r.entries {
		if !r.hidden && strings.HasPrefix(e.Name, ".") {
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
	r.shown = append(r.shown, rest...)
	for i, e := range r.shown {
		if e.Name == sel {
			r.cursor = i
		}
	}
}

// activate opens the entry under the cursor: a folder is gone into, a file
// downloaded.
func (r *Remote) activate() {
	if r.cursor >= len(r.shown) || r.loading {
		return
	}
	e := r.shown[r.cursor]
	switch {
	case e.Name == "..":
		r.up()
	case e.Dir:
		r.open(path.Join(r.path, e.Name))
	default:
		r.download()
	}
}

// up goes to the folder above.
func (r *Remote) up() {
	if r.path == "/" || r.path == "" || r.loading {
		return
	}
	r.back = path.Base(r.path)
	r.open(path.Dir(r.path))
}

// download fetches the entry under the cursor, a folder whole.
func (r *Remote) download() {
	if r.cursor >= len(r.shown) {
		return
	}
	e := r.shown[r.cursor]
	if e.Name == ".." {
		return
	}
	remote := path.Join(r.path, e.Name)
	r.fetching++
	r.status, r.alert = "downloading "+e.Name+"…", false
	r.async(func() func(*Remote) {
		// No timeout: a large file over a slow link takes what it takes.
		saved, err := r.fs.Fetch(context.Background(), remote, e.Dir, r.downloads)
		return func(r *Remote) {
			r.fetching--
			if err != nil {
				r.status, r.alert = e.Name+" not downloaded: "+err.Error(), true
				return
			}
			r.status, r.alert = "saved "+tildeHome(saved), false
		}
	})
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

func (r *Remote) toggleHidden() {
	r.hidden = !r.hidden
	r.list()
	r.clamp()
}

// listRows is how many entries fit: the name and the folder above them,
// the message and the buttons below.
func (r *Remote) listRows() int { return max(r.rows-4, 1) }

func (r *Remote) clamp() {
	r.cursor = min(max(r.cursor, 0), max(len(r.shown)-1, 0))
	rows := r.listRows()
	if r.cursor < r.top {
		r.top = r.cursor
	}
	if r.cursor >= r.top+rows {
		r.top = r.cursor - rows + 1
	}
	r.top = min(max(r.top, 0), max(len(r.shown)-rows, 0))
}

// Key handles a key.
func (r *Remote) Key(k Key) {
	switch k.Name {
	case "up", "k":
		r.cursor--
	case "down", "j":
		r.cursor++
	case "pgup":
		r.cursor -= r.listRows()
	case "pgdown":
		r.cursor += r.listRows()
	case "home", "g":
		r.cursor = 0
	case "end", "G":
		r.cursor = len(r.shown) - 1
	case "enter", "right", "l":
		r.activate()
	case "left", "h", "backspace":
		r.up()
	case "d":
		r.download()
	case "r":
		if !r.loading {
			r.open(r.path)
		}
	case "~":
		r.home()
	case ".":
		r.toggleHidden()
	case "q", "ctrl+c":
		r.quit = true
	}
	r.clamp()
}

// Mouse handles a click or the wheel: a click picks an entry, a second one
// on it opens it, and the bottom line's buttons do what they say.
func (r *Remote) Mouse(ev Mouse) {
	if ev.Wheel != 0 {
		r.top += 3 * ev.Wheel
		r.top = min(max(r.top, 0), max(len(r.shown)-r.listRows(), 0))
		r.cursor = min(max(r.cursor, r.top), r.top+r.listRows()-1)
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
	if row < 0 || row >= r.listRows() || r.top+row >= len(r.shown) {
		return
	}
	i := r.top + row
	now := time.Now()
	double := i == r.lastClickRow && now.Sub(r.lastClick) < doubleClick
	r.cursor, r.lastClickRow, r.lastClick = i, i, now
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
)

// Draw paints the browser into g.
func (r *Remote) Draw(g *vt.Grid) {
	r.cols, r.rows = g.Cols(), g.Rows()
	g.Clear(styleNormal)
	r.clamp()
	if r.cols < 4 || r.rows < 5 {
		return
	}
	put(g, 1, 0, truncate("⇄ "+r.name, r.cols-2), styleProject, r.cols)
	where := r.path
	if where == "" {
		where = "…"
	}
	put(g, 1, 1, truncateLeft(where, r.cols-2), styleDim, r.cols)

	for row := 0; row < r.listRows() && r.top+row < len(r.shown); row++ {
		i := r.top + row
		e := r.shown[i]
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
		if i == r.cursor {
			fill(g, y, 0, r.cols, styleSel)
			style.BG, style.Attrs = styleSel.BG, style.Attrs|vt.AttrBold
		}
		put(g, 1, y, mark+truncate(name, r.cols-4), style, r.cols)
	}
	if r.loading && len(r.shown) == 0 {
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

	// The buttons, for the mouse; each key is said in the help line of
	// tend's README.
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
	button(" ⇣ download ", r.download)
	button(" ↑ ", r.up)
	button(" ⟳ ", func() {
		if !r.loading {
			r.open(r.path)
		}
	})
	button(" ~ ", r.home)
	hiddenLabel := " .* "
	if !r.hidden {
		hiddenLabel = " .  "
	}
	button(hiddenLabel, r.toggleHidden)
}

// RunRemote runs the browser on the terminal until it is told to quit.
func RunRemote(r *Remote, in *os.File, out io.Writer) error {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
	_, _ = io.WriteString(out, enterScreen)
	defer io.WriteString(out, leaveScreen)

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
