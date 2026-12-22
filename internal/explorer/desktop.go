package explorer

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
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

// codeUnderDesktop makes the code pane the place of the window's editor,
// when the window took a file. The window lays its editor over that pane, so
// the pane is what gives the editor its place in the middle of the tab,
// between the files and the agent; without it there is no middle, and the
// editor would go to a column of the window's own, on the right. The pane
// draws nothing (Preview.AsPlace): the window's editor is the one editor of
// the file. Nothing comes of a failure here: the window has the file either
// way.
//
// named says the window shows this file in front, so the pane takes its
// name; a file an agent changed opens behind, and the name stays.
func (o *SessionOpener) codeUnderDesktop(path string, line int, dir string, named bool) {
	if !o.CodeOn() {
		return
	}
	panes, err := o.tabPanes()
	if err != nil {
		return
	}
	code := codePaneOf(panes)
	switch {
	case code.id == "":
		// Made a place from the start (view -place), so the file is never
		// drawn under the window's editor, not even for a frame.
		if _, err := o.openCodeAs(panes, path, line, dir, false, true); err == nil {
			o.codeShown = true
		}
	case strings.HasPrefix(code.title, CodeEditing):
		// A file being edited in a terminal editor there is left alone.
	default:
		// One that was showing a file stops drawing it, and is named after
		// the file the window shows, for the tab's border.
		_, _ = o.call("pane.send_text", map[string]any{"pane_id": code.id, "text": PlaceSequence()})
		if named {
			_, _ = o.call("pane.rename", map[string]any{"pane_id": code.id, "label": CodeName(path, false)})
		}
	}
}
