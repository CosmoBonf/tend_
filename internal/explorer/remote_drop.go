package explorer

import (
	"os"
	"path/filepath"
	"strings"
)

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
