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

// toDesktop hands what an agent changed to tend desktop's window when one
// shows this session, and says whether it took it. A file someone chooses
// in a panel is not handed over: the panel is the terminal's, and opens it
// in the terminal — when both did, the window's editor and the terminal's
// showed one file twice, and closing one left the other. With no window,
// nothing changes.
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
