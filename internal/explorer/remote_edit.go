package explorer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/auth-com-br/tend/internal/i18n"
)

// Editing a file of the other machine, from the panel of an ssh connection.
//
// The owner's connections are 100 to 400 ms away, and typing in an editor
// over ssh waits that long for every key. So the file is brought here, the
// editor opens on the copy in a tab of this machine where every key is
// instant, and each save is sent back on its own: the link's slowness is
// paid once per save rather than once per key.
//
// The copy is in a folder of the user's alone and is removed when the panel
// closes: a file opened this way may be a .env.

// editLimit is the biggest file edited this way. Bigger is a log or a dump,
// which wants downloading, not an editor holding it whole.
const editLimit = 5 << 20

// edit is a file of the other machine open in an editor here.
type edit struct {
	remote, local string
	// was is the file as the other machine last had it from here: what a
	// save checks is still there before writing over it.
	was []byte
	// seen is the copy's modification time when it was last read to send,
	// or written when opened; a different one is a save in the editor.
	seen time.Time
	// saving is a save on its way; stuck stops sending after the other
	// machine's file changed under it, which the owner has to settle.
	saving, stuck bool
	// gone is the file deleted there from this panel (remote_ops.go).
	gone bool
}

// edit opens the file under the cursor in an editor here, from a copy, and
// sends it back each time the editor saves it.
func (r *Remote) edit() {
	if r.choosing() || r.near != nil {
		return
	}
	e, ok := r.far.selected()
	if !ok || e.Name == ".." {
		return
	}
	if e.Dir {
		r.say(i18n.T("a folder: enter opens it"), false)
		return
	}
	if r.openEditor == nil {
		r.say(i18n.T("nowhere to open an editor: not in a tend pane"), true)
		return
	}
	remote := path.Join(r.far.path, e.Name)
	if ed, ok := r.edits[remote]; ok && !ed.gone {
		// Open already: back to its tab, rather than a second copy that
		// would race the first to the other machine.
		if err := r.openEditor(ed.local); err != nil {
			r.say(i18n.Reason(err.Error()), true)
		}
		return
	}
	r.say(i18n.T("opening ")+e.Name+"…", false)
	r.async(func() func(*Remote) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		data, err := r.fs.ReadFile(ctx, remote, editLimit)
		return func(r *Remote) {
			if err != nil {
				r.say(e.Name+": "+i18n.Reason(err.Error()), true)
				return
			}
			r.startEdit(remote, data)
		}
	})
}

// startEdit writes the copy and opens the editor on it.
func (r *Remote) startEdit(remote string, data []byte) {
	name := path.Base(remote)
	if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
		r.say(name+i18n.T(": not text — download it instead"), true)
		return
	}
	if r.editDir == "" {
		dir, err := os.MkdirTemp("", "tend-edit-")
		if err != nil {
			r.say(i18n.Reason(err.Error()), true)
			return
		}
		r.editDir = dir
	}
	// A folder per file, so two files of the same name from different
	// folders there each keep their name, which is what the editor's tab
	// and its syntax colouring go by.
	dir, err := os.MkdirTemp(r.editDir, "")
	if err != nil {
		r.say(i18n.Reason(err.Error()), true)
		return
	}
	local := filepath.Join(dir, name)
	if err := os.WriteFile(local, data, 0o600); err != nil {
		r.say(i18n.Reason(err.Error()), true)
		return
	}
	info, err := os.Stat(local)
	if err != nil {
		r.say(i18n.Reason(err.Error()), true)
		return
	}
	if r.edits == nil {
		r.edits = map[string]*edit{}
	}
	r.edits[remote] = &edit{remote: remote, local: local, was: data, seen: info.ModTime()}
	if err := r.openEditor(local); err != nil {
		r.say(i18n.Reason(err.Error()), true)
		return
	}
	r.say(i18n.T("editing ")+name+i18n.T(": each save goes to ")+r.name, false)
}

// Editing reports whether a file is open in an editor, which RunRemote
// looks at the copies for.
func (r *Remote) Editing() bool { return len(r.edits) > 0 }

// checkEdits sends each copy the editor saved since it was last looked at.
// A stat per open file, on this machine's disk, is cheap enough to do on
// every tick. It reports whether a save started.
func (r *Remote) checkEdits() bool {
	started := false
	for _, ed := range r.edits {
		if ed.saving || ed.stuck {
			continue
		}
		info, err := os.Stat(ed.local)
		if err != nil || info.ModTime().Equal(ed.seen) {
			continue
		}
		// An editor that writes in steps (truncate, then write) could be
		// caught between them; the next save, or this one's mtime moving
		// again, sends it whole.
		data, err := os.ReadFile(ed.local)
		if err != nil {
			continue
		}
		ed.seen = info.ModTime()
		if ed.gone {
			// Its editor is still open, and what is typed goes nowhere.
			r.say(path.Base(ed.remote)+i18n.T(" was deleted on ")+r.name+i18n.T(", not saved — your text is in ")+ed.local, true)
			started = true
			continue
		}
		if bytes.Equal(data, ed.was) {
			continue
		}
		r.save(ed, data)
		started = true
	}
	return started
}

// save sends one save of a copy to the other machine, listed with the
// downloads and sends.
func (r *Remote) save(ed *edit, data []byte) {
	ed.saving = true
	name := path.Base(ed.remote)
	// The path as it is now: the file may be moved while this is on its way.
	was, remote := ed.was, ed.remote
	r.startTransferThen(true, name, func(ctx context.Context, p Progress) (string, error) {
		err := r.fs.WriteFile(ctx, remote, data, was)
		if err == nil && p != nil {
			p(int64(len(data)), int64(len(data)))
		}
		return "", err
	}, func(r *Remote, tr *transfer, _ string) {
		ed.was = data
		tr.note = i18n.T("saved")
		r.say(i18n.T("saved ")+name+i18n.T(" on ")+r.name, false)
	}, func(r *Remote, tr *transfer) { r.saveEnded(ed, tr) })
}

// saveEnded lets the next save of a copy go. One refused because the file
// there changed stops the sending and says where the edited copy is, so
// nothing typed is lost and nothing there is written over; one that failed
// otherwise (the link dropped) is tried again at the next save, which
// sends what the copy holds then.
func (r *Remote) saveEnded(ed *edit, tr *transfer) {
	ed.saving = false
	switch {
	case !tr.failed:
	case errors.Is(tr.err, ErrChangedThere):
		ed.stuck = true
		r.say(path.Base(ed.remote)+i18n.T(" changed on ")+r.name+i18n.T(" since it was opened, not saved — your text is in ")+ed.local, true)
	default:
		ed.seen = time.Time{}
	}
}

// closeEdits removes the copies, which may hold a .env, when the panel
// goes. An editor still open on one keeps its text in its buffer; its
// next save has nowhere to go, which is why the panel closes only with
// its connection.
func (r *Remote) closeEdits() {
	if r.editDir != "" {
		_ = os.RemoveAll(r.editDir)
		r.editDir = ""
	}
	r.edits = nil
}
