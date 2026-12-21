package explorer

import (
	"context"
	"io"
	"os"
	"time"

	"golang.org/x/term"

	"github.com/auth-com-br/tend/internal/vt"
)

// refreshEvery is how often the panel reads the disk and git again. Often
// enough that a file an agent just wrote shows up while you look; seldom
// enough that `git status` on a large repository is not running constantly.
const refreshEvery = 2 * time.Second

// A panel no one has touched, whose tree and git have not changed, looks
// again less and less often, up to refreshIdleMax; a change seen, or a key
// or click, puts it back to refreshEvery. Every look is two or three git
// processes, and a session has a panel for each space, shown or not: six
// panels looked twenty-seven times a minute each with nothing changing.
// What an agent changes is still seen within refreshIdleMax, and then every
// refreshEvery while it goes on.
const (
	refreshIdleMax = 6 * time.Second
	refreshIdleFor = 30 * time.Second
)

// The loop's own poll, for searches, pushes and the CI falling due: fast
// while something is under way or was just asked for, and slow otherwise —
// twenty wakeups a second each panel, idle, were most of what it cost.
const (
	pollBusy = 50 * time.Millisecond
	pollIdle = 500 * time.Millisecond
	busyFor  = 2 * time.Second
)

// Terminal modes the panel sets and puts back: the alternate screen, so the
// pane's history is left as it was; mouse clicks, the wheel and drags (a
// drag over the tree copies paths, so clicks alone are not enough), in SGR's
// encoding, which has no column limit; the cursor hidden.
const (
	enterScreen  = "\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?25l"
	leaveScreen  = "\x1b[?1006l\x1b[?1002l\x1b[?25h\x1b[?1049l"
	anyMotionOn  = "\x1b[?1003h"
	anyMotionOff = "\x1b[?1003l"
)

// Run runs the explorer on the terminal until it is told to quit.
func Run(m *Model, in *os.File, out io.Writer) error {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
	// The tree's panel also follows the pointer with no button held
	// (mode 1003), for the tools' tips (tools.go); the other programs that
	// use enterScreen have no use for it.
	_, _ = io.WriteString(out, enterScreen+anyMotionOn)
	defer io.WriteString(out, anyMotionOff+leaveScreen)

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
	tick := time.NewTicker(refreshEvery)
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
		x, y, visible := m.Draw(grid)
		_, _ = out.Write(painter.Paint(grid, x, y, visible))
	}

	// A search runs away from this loop, so typing is never held up by
	// git grep; a new one cancels the last, whose answer is stale anyway.
	results := make(chan SearchResult, 1)
	// A push or a pull the same way, so a slow remote holds nothing up.
	jobs := make(chan func(*Model), 1)
	// The CI's own, so reading the runs never holds a push up, nor waits
	// behind one.
	ciJobs := make(chan func(*Model), 1)
	cancel := func() {}
	defer func() { cancel() }()
	poll := time.NewTicker(pollBusy)
	defer poll.Stop()
	pollEvery, refreshNow := pollBusy, refreshEvery
	lastActive := time.Now()
	lastLook := m.fingerprint()
	// git is asked away from the loop (Model.TickStart), one look at a time.
	looks := make(chan look, 1)
	looking := false
	// pace sets both tickers from what is going on.
	pace := func() {
		want := pollIdle
		if time.Since(lastActive) < busyFor || m.jobRunning || m.job != nil || m.csearch.pending() {
			want = pollBusy
		}
		if want != pollEvery {
			pollEvery = want
			poll.Reset(want)
		}
	}
	active := func() {
		lastActive = time.Now()
		if refreshNow != refreshEvery {
			refreshNow = refreshEvery
			tick.Reset(refreshNow)
		}
	}

	draw()
	for !m.Quit() {
		pace()
		select {
		case <-poll.C:
			if job, ok := m.JobDue(); ok {
				go func() { jobs <- job() }()
			}
			if job, ok := m.CIDue(time.Now()); ok {
				go func() { ciJobs <- job() }()
			}
			req, ok := m.SearchDue(time.Now())
			if !ok {
				if m.jobRunning {
					break // the spinner is drawn; nothing else changed
				}
				continue
			}
			cancel()
			ctx, stop := context.WithCancel(context.Background())
			cancel = stop
			go func() {
				r := RunSearch(ctx, req)
				if ctx.Err() == nil {
					results <- r
				}
			}()
		case r := <-results:
			m.ApplySearch(r)
		case apply := <-jobs:
			m.ApplyJob(apply)
		case apply := <-ciJobs:
			m.ApplyCI(apply)
		case data, ok := <-input:
			if !ok {
				return nil
			}
			active()
			events, rest := Parse(append(pending, data...))
			pending = rest
			for _, ev := range events {
				switch e := ev.(type) {
				case Key:
					m.Key(e)
				case Mouse:
					m.Mouse(e)
				}
			}
		case <-resized:
		case <-tick.C:
			// A new build installed: hand over to it (upgrade.go). The
			// deferred restores put the terminal back before the caller
			// starts it.
			if m.upgradeDue() {
				return ErrUpgrade
			}
			if m.mode == modeList && !looking {
				job := m.TickStart()
				looking = true
				go func() { looks <- job() }()
			}
		case l := <-looks:
			looking = false
			// Not while a diff or a file is up: reading it again would move
			// what is being read.
			if m.mode != modeList {
				continue
			}
			m.TickEnd(l)
			seen := m.fingerprint()
			switch {
			case seen != lastLook || time.Since(lastActive) < refreshIdleFor:
				refreshNow = refreshEvery
			default:
				refreshNow = min(refreshNow*2, refreshIdleMax)
			}
			lastLook = seen
			tick.Reset(refreshNow)
		}
		draw()
	}
	return nil
}
