package explorer

import (
	"bufio"
	"encoding/json"
	"net"
	"time"

	"github.com/auth-com-br/tend/internal/transport"
)

// desktopTimeout bounds asking tend desktop's window: a window that does not
// answer at once is not there, and the file opens as it would without one.
const desktopTimeout = 300 * time.Millisecond

// toDesktop hands a file to tend desktop's window when one shows this
// session, and says whether it took it. The window has an editor and viewers
// of its own — images, PDFs, markdown — so a file chosen in the panel opens
// there rather than in a terminal editor in a tab. With no window, nothing
// changes.
func (o *SessionOpener) toDesktop(path string, line int, edit, changed bool) bool {
	sock := transport.DesktopSocketFor(o.Socket)
	if sock == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", sock, desktopTimeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	raw, _ := json.Marshal(map[string]any{"open": path, "line": line, "edit": edit, "changed": changed})
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return false
	}
	reply, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return false
	}
	var answer struct {
		OK bool `json:"ok"`
	}
	return json.Unmarshal(reply, &answer) == nil && answer.OK
}

// codeUnderDesktop shows the file in the code pane too, for reading only,
// when the window took it. The window lays its editor over that pane, so the
// pane is what gives the editor its place in the middle of the tab, between
// the files and the agent; without it there is no middle, and the editor
// would go to a column of the window's own. Reading, not editing: what is
// written is the window's, and a terminal editor holding the same file would
// save an old copy over it. Nothing comes of a failure here: the window has
// the file either way.
func (o *SessionOpener) codeUnderDesktop(path string, line int, dir string) {
	if o.CodeOn() {
		_ = o.chooseCode(path, line, dir, false)
	}
}
