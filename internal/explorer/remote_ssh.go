package explorer

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// SSH is the other machine of an ssh connection, as the remote browser
// reads it: through ssh itself, with the same arguments the connection's
// pane logs in with, so a host, a key or a password that logs the pane in
// lets the panel in too, and nothing has to be installed on the far side —
// only sh, cat and tar, which any machine one logs into has.
//
// Each listing is one ssh command. ssh's connection sharing (sshmux_unix.go)
// keeps one connection open for all of them, so after the first login a
// folder opens in a round trip, not a handshake.
type SSH struct {
	// Args are ssh's arguments after "ssh", ending in "--" and the host
	// (sshconn.Connection.Args).
	Args []string
	// AskpassID is the connection whose saved password tend gives ssh, or
	// empty for a connection without one.
	AskpassID string
	// AskpassEnv is the variable naming it to tend (sshconn.AskpassEnv),
	// and Bin the tend ssh runs to ask.
	AskpassEnv, Bin string
}

// command is ssh running a script of sh on the other machine with args.
// ssh hands the far side one string, which its login shell reads, so the
// script and each argument are quoted for it; sh then runs the script
// whatever that shell is.
func (s *SSH) command(ctx context.Context, script string, args ...string) *exec.Cmd {
	remote := []string{"sh", "-c", quoteSh(script), "tend"}
	for _, a := range args {
		remote = append(remote, quoteSh(a))
	}
	argv := append([]string{}, muxOptions()...)
	// The panel has no terminal to ask anything on: its own is the
	// panel's, and a question there would be typed over by the list. A
	// machine never seen is trusted on first sight, as a connection with a
	// password already is (sshconn.Args); a key that changed is refused.
	argv = append(argv, "-o", "StrictHostKeyChecking=accept-new", "-o", "LogLevel=ERROR")
	if s.AskpassID == "" {
		argv = append(argv, "-o", "BatchMode=yes")
	}
	argv = append(argv, s.Args...)
	argv = append(argv, strings.Join(remote, " "))
	cmd := exec.CommandContext(ctx, "ssh", argv...)
	cmd.Env = os.Environ()
	if s.AskpassID != "" {
		cmd.Env = append(cmd.Env, "SSH_ASKPASS="+s.Bin, "SSH_ASKPASS_REQUIRE=force", s.AskpassEnv+"="+s.AskpassID)
	}
	// Not the panel's terminal: ssh would read the keys typed into it.
	cmd.Stdin = nil
	detach(cmd)
	return cmd
}

// run runs a script and returns what it printed, or what went wrong in
// ssh's words.
func (s *SSH) run(ctx context.Context, script string, args ...string) ([]byte, error) {
	cmd := s.command(ctx, script, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, sshError(err, stderr.String())
	}
	return out, nil
}

// sshError is ssh's complaint, its last line, rather than "exit status 255".
func sshError(err error, stderr string) error {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return errors.New(last)
	}
	return err
}

// Home is the folder the connection logs in to.
func (s *SSH) Home(ctx context.Context) (string, error) {
	out, err := s.run(ctx, `cd && pwd`)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// listScript lists a folder, hidden entries and all, one entry to a NUL —
// the one character a name cannot have — as its kind, a slash and its
// name. Globs rather than ls, whose output a name with a newline breaks
// and whose flags differ from machine to machine: `.[!.]*` and `..?*` are
// the hidden ones, `*` the rest, and a pattern that matched nothing is
// left as itself, which does not exist. A link is followed to say whether
// it is a folder, which is what opening it does.
const listScript = `cd -- "$1" || exit 1
for f in .[!.]* ..?* *; do
	if [ -d "$f" ]; then t=d
	elif [ -L "$f" ]; then t=l
	elif [ -e "$f" ]; then t=f
	else continue
	fi
	printf '%s/%s\0' "$t" "$f"
done`

// List is what is in a folder.
func (s *SSH) List(ctx context.Context, dir string) ([]RemoteEntry, error) {
	out, err := s.run(ctx, listScript, dir)
	if err != nil {
		return nil, err
	}
	return parseListing(out), nil
}

// parseListing reads listScript's output.
func parseListing(out []byte) []RemoteEntry {
	var entries []RemoteEntry
	for _, item := range bytes.Split(out, []byte{0}) {
		kind, name, ok := strings.Cut(string(item), "/")
		if !ok || name == "" {
			continue
		}
		entries = append(entries, RemoteEntry{Name: name, Dir: kind == "d", Link: kind == "l"})
	}
	return entries
}

// Fetch copies a file or a folder from the other machine into the folder
// dest, under a name nothing there has yet, and returns where it went. A
// file comes as cat sends it; a folder as tar packs it, and is unpacked
// here. It is written under a name of its own until it is all there, so
// a download cut short leaves no file that looks whole.
func (s *SSH) Fetch(ctx context.Context, remote string, dir bool, dest string) (string, error) {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	target := freeName(dest, path.Base(remote))
	part := target + ".part"
	var cmd *exec.Cmd
	if dir {
		cmd = s.command(ctx, `cd -- "$1" && exec tar -cf - -- "$2"`, path.Dir(remote), path.Base(remote))
	} else {
		cmd = s.command(ctx, `exec cat -- "$1"`, remote)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	if dir {
		err = untar(pipe, part, path.Base(remote))
	} else {
		err = saveStream(pipe, part)
	}
	// Drained, so ssh is not left blocked on a write when the copy failed.
	_, _ = io.Copy(io.Discard, pipe)
	if werr := cmd.Wait(); err == nil && werr != nil {
		err = sshError(werr, stderr.String())
	}
	if err != nil {
		_ = os.RemoveAll(part)
		return "", err
	}
	return target, os.Rename(part, target)
}

// putFileScript writes what comes in on stdin to a file of the folder $1
// named $2 — or "name (2).ext" and on when that is taken, as freeName does
// here — under .part until it is all there, and says the name it took.
const putFileScript = `cd -- "$1" || exit 1
case $2 in
?*.*) stem=${2%.*} ext=.${2##*.} ;;
*) stem=$2 ext= ;;
esac
n=$2 i=2
while [ -e "$n" ] || [ -e "$n.part" ]; do n="$stem ($i)$ext"; i=$((i+1)); done
if cat > "$n.part" && mv -- "$n.part" "$n"; then printf '%s' "$n"; else rm -f -- "$n.part"; exit 1; fi`

// putDirScript unpacks the tar that comes in on stdin into a new folder of
// $1 named $2, or "name (2)" and on. The tar is tend's own (packDir), so
// unpacking it there needs no care about what is in it.
const putDirScript = `cd -- "$1" || exit 1
n=$2 i=2
while [ -e "$n" ] || [ -e "$n.part" ]; do n="$2 ($i)"; i=$((i+1)); done
mkdir -- "$n.part" || exit 1
if tar -xf - -C "$n.part" && mv -- "$n.part" "$n"; then printf '%s' "$n"; else rm -rf -- "$n.part"; exit 1; fi`

// Put copies a file or a folder of this machine into the folder dest of
// the other, never over something there, and returns the name it took.
func (s *SSH) Put(ctx context.Context, local string, dir bool, dest string) (string, error) {
	name := filepath.Base(local)
	var cmd *exec.Cmd
	var packErr chan error
	var pr *io.PipeReader
	if dir {
		cmd = s.command(ctx, putDirScript, dest, name)
		var pw *io.PipeWriter
		pr, pw = io.Pipe()
		cmd.Stdin = pr
		packErr = make(chan error, 1)
		go func() {
			err := packDir(pw, local)
			pw.CloseWithError(err)
			packErr <- err
		}()
	} else {
		f, err := os.Open(local)
		if err != nil {
			return "", err
		}
		defer f.Close()
		cmd = s.command(ctx, putFileScript, dest, name)
		cmd.Stdin = f
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if packErr != nil {
		// ssh gone before it read it all — refused, or the far side
		// failed: the packing is stopped rather than left blocked on a
		// write nobody reads.
		pr.CloseWithError(io.ErrClosedPipe)
		// A tar there may stop reading at the archive's end marker, before
		// the padding after it: a closed pipe after a success is that.
		if perr := <-packErr; perr != nil && err == nil && !errors.Is(perr, io.ErrClosedPipe) {
			err = perr
		}
	}
	if err != nil {
		return "", sshError(err, stderr.String())
	}
	return string(out), nil
}

// packDir writes a folder's folders and files as a tar, named from inside
// it: links and devices are left out, as untar leaves them out here.
func packDir(w io.Writer, root string) error {
	tw := tar.NewWriter(w)
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil
		}
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			h.Name += "/"
		}
		// Whose it is here means nothing there.
		h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		f.Close()
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

func saveStream(r io.Reader, name string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, bufio.NewReader(r))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// untar unpacks a folder tar sent, whose entries all start with its name,
// into into. Folders and files only: a link or a device from another
// machine is not something to create here, and an entry that would land
// outside into — "../" in a name, which a tar from a machine one does not
// control can carry — is refused, not followed.
func untar(r io.Reader, into, name string) error {
	if err := os.Mkdir(into, 0o755); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		rel := path.Clean(h.Name)
		if rel == name || rel == "." {
			continue
		}
		rel = strings.TrimPrefix(rel, name+"/")
		if path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") {
			return fmt.Errorf("refused %q: it is outside the folder", h.Name)
		}
		to := filepath.Join(into, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

// freeName is dir/name, or "name (2)" and on when that is taken, keeping
// the extension last: a download never replaces a file already there.
func freeName(dir, name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem, ext = name, ""
	}
	try := filepath.Join(dir, name)
	for n := 2; exists(try) || exists(try+".part"); n++ {
		try = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
	}
	return try
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// DownloadDir is where downloads go: the desktop's own downloads folder,
// as xdg-user-dirs names it (a system in Portuguese may call it something
// else), or ~/Downloads.
func DownloadDir() string {
	home, _ := os.UserHomeDir()
	if d := os.Getenv("XDG_DOWNLOAD_DIR"); d != "" {
		return d
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	if data, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs")); err == nil {
		if d := userDirsDownload(string(data), home); d != "" {
			return d
		}
	}
	return filepath.Join(home, "Downloads")
}

// userDirsDownload reads XDG_DOWNLOAD_DIR="$HOME/..." out of user-dirs.dirs.
func userDirsDownload(data, home string) string {
	for _, line := range strings.Split(data, "\n") {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_DOWNLOAD_DIR=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"`)
		v = strings.Replace(v, "$HOME", home, 1)
		if filepath.IsAbs(v) {
			return v
		}
	}
	return ""
}

// quoteSh quotes s for a POSIX shell.
func quoteSh(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
