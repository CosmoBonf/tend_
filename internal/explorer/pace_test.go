package explorer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestALookSeesAnAgentWritingAgainToAFileAlreadyChanged: the panel looks at
// the disk less often while nothing changes, and "nothing changes" is this
// sum. If writing again to a file git already calls changed left it the
// same, an agent at work on one file would not keep the panel looking every
// two seconds, and what it wrote would show up to six seconds late.
func TestALookSeesAnAgentWritingAgainToAFileAlreadyChanged(t *testing.T) {
	dir := repo(t)
	m := New(dir, nil)
	m.Resize(60, 20)
	m.Refresh()
	before := m.fingerprint()
	m.Refresh()
	if m.fingerprint() != before {
		t.Fatal("two looks at a disk that did not change must sum the same")
	}

	path := filepath.Join(dir, "src", "changed.go")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	m.Refresh()
	if m.fingerprint() == before {
		t.Error("a changed file written again must change the sum")
	}

	after := m.fingerprint()
	write(t, dir, "another.txt", "x")
	m.Refresh()
	if m.fingerprint() == after {
		t.Error("a new file must change the sum")
	}
}

// TestALookAtRepositoriesNoLongerShownIsDropped: git is asked away from the
// panel's loop, and the panel may follow a pane elsewhere before it answers.
// Taking that answer would show one repository's changes over another's
// tree until the next look.
func TestALookAtRepositoriesNoLongerShownIsDropped(t *testing.T) {
	m := New(repo(t), nil)
	m.Resize(60, 20)
	stale := m.lookJob()()
	m.repos[0].git.Top = t.TempDir()
	if m.applyLook(stale) {
		t.Error("a look at another repository must be dropped")
	}
	m.repos[0].git.Top = stale.tops[0]
	if !m.applyLook(stale) {
		t.Error("a look at the repository shown must be taken")
	}
}
