// Command deb wraps a linux build of tend in a Debian package, for Ubuntu and
// Debian, and for the Ubuntu that WSL runs on Windows.
//
//	go run ./tools/deb -binary dist/tend-linux-amd64 -arch amd64 -version 8948fb8 -date 1765558000 -out dist
//
// A .deb is three files in an ar archive, two of them tarballs, so it is
// written here rather than with dpkg-deb: the owner builds on a Mac, which has
// none.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/auth-com-br/tend/internal/update"
)

func main() {
	binary := flag.String("binary", "", "the linux build to package")
	arch := flag.String("arch", "", "its architecture, as Debian and Go both name it: amd64, arm64")
	version := flag.String("version", "", "what `git describe` says: a release's tag, or a commit")
	date := flag.Int64("date", 0, "the commit's time, in seconds since 1970")
	out := flag.String("out", "dist", "the directory the package goes in")
	flag.Parse()
	path, err := run(*binary, *arch, *version, time.Unix(*date, 0).UTC(), *out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deb:", err)
		os.Exit(1)
	}
	fmt.Println(path)
}

func run(binary, arch, version string, date time.Time, out string) (string, error) {
	if arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("-arch %q is not one tend is built for (amd64, arm64)", arch)
	}
	if version == "" {
		return "", fmt.Errorf("-version is required")
	}
	program, err := os.ReadFile(binary)
	if err != nil {
		return "", err
	}
	// The license asks for both to go with every copy.
	var copyright []byte
	for _, name := range []string{"NOTICE", "LICENSE"} {
		text, err := os.ReadFile(name)
		if err != nil {
			return "", fmt.Errorf("run from the top of the repository: %w", err)
		}
		copyright = append(append(copyright, text...), '\n')
	}
	debVersion := packageVersion(version, date)
	pkg, err := build(arch, debVersion, date, program, copyright)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(out, "tend_"+debVersion+"_"+arch+".deb")
	return path, os.WriteFile(path, pkg, 0o644)
}

// sinceRelease is `git describe` some commits after a release's tag.
var sinceRelease = regexp.MustCompile(`^(v\d.*)-(\d+)-(g[0-9a-f]+(?:-dirty)?)$`)

// packageVersion is a version apt can order. A release is its number. A
// commit's hash says nothing about which came first, and apt takes a lower
// version for a downgrade, so a build between releases goes by its commit's
// time; "0~" puts every one of them before any release. Where git names the
// release a commit came after, it sorts after that one, by how many commits.
func packageVersion(version string, date time.Time) string {
	if _, ok := update.ParseVersion(version); ok {
		return strings.ReplaceAll(strings.TrimPrefix(version, "v"), "-", "~")
	}
	if m := sinceRelease.FindStringSubmatch(version); m != nil {
		return packageVersion(m[1], date) + "+" + m[2] + "." + strings.ReplaceAll(m[3], "-", ".")
	}
	return "0~" + date.Format("20060102150405") + "." + strings.ReplaceAll(version, "-", ".")
}

type file struct {
	name string
	mode int64
	data []byte
}

func build(arch, version string, date time.Time, program, copyright []byte) ([]byte, error) {
	files := []file{
		{"usr/bin/tend", 0o755, program},
		{"usr/share/doc/tend/copyright", 0o644, copyright},
	}
	size, sums := 0, ""
	for _, f := range files {
		size += (len(f.data) + 1023) / 1024
		sums += fmt.Sprintf("%x  %s\n", md5.Sum(f.data), f.name)
	}
	// No Depends: the binary is static. git is what the files panel reads a
	// project with, and tend runs without it.
	control := fmt.Sprintf(`Package: tend
Version: %s
Architecture: %s
Maintainer: tend <https://github.com/auth-com-br/tend>
Installed-Size: %d
Recommends: git
Section: utils
Priority: optional
Homepage: https://tend.auth.com.br
Description: terminal runtime for AI coding agents
 Runs AI coding agents side by side in panes that outlive the terminal, and
 says which of them is working, waiting or done.
`, version, arch, size)

	meta, err := tarball(date, []file{{"control", 0o644, []byte(control)}, {"md5sums", 0o644, []byte(sums)}})
	if err != nil {
		return nil, err
	}
	data, err := tarball(date, files)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString("!<arch>\n")
	// The order is the format's: dpkg refuses a package that does not begin
	// with debian-binary.
	for _, m := range []file{
		{"debian-binary", 0, []byte("2.0\n")}, {"control.tar.gz", 0, meta}, {"data.tar.gz", 0, data},
	} {
		fmt.Fprintf(&out, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, date.Unix(), 0, 0, "100644", len(m.data))
		out.Write(m.data)
		if len(m.data)%2 == 1 {
			out.WriteByte('\n') // members start on even bytes
		}
	}
	return out.Bytes(), nil
}

// tarball packs files owned by root, with the directories above each: dpkg
// makes only those it is told of.
func tarball(date time.Time, files []file) ([]byte, error) {
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	tw := tar.NewWriter(zip)
	made := map[string]bool{}
	dir := func(name string) error {
		if made[name] {
			return nil
		}
		made[name] = true
		return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0o755, ModTime: date, Uname: "root", Gname: "root", Format: tar.FormatGNU})
	}
	for _, f := range files {
		if err := dir("./"); err != nil {
			return nil, err
		}
		for i, c := range f.name {
			if c == '/' {
				if err := dir("./" + f.name[:i+1]); err != nil {
					return nil, err
				}
			}
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + f.name, Mode: f.mode, Size: int64(len(f.data)), ModTime: date, Uname: "root", Gname: "root", Format: tar.FormatGNU}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zip.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
