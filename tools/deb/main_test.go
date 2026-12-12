package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestAPackageHoldsTheProgram reads a package back as dpkg does: the three
// members in their order, on even bytes, with the program executable and
// every directory above it. If it regresses, apt refuses the file or
// installs a tend that cannot be run.
func TestAPackageHoldsTheProgram(t *testing.T) {
	pkg, err := build("arm64", "1.2.3", time.Unix(1700000000, 0), []byte("odd"), []byte("license"))
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := bytes.CutPrefix(pkg, []byte("!<arch>\n"))
	if !ok {
		t.Fatal("not an ar archive")
	}
	var names []string
	members := map[string][]byte{}
	for len(rest) > 0 {
		head := string(rest[:60])
		size, err := strconv.Atoi(strings.TrimSpace(head[48:58]))
		if err != nil || head[58:] != "`\n" {
			t.Fatalf("member header %q", head)
		}
		name := strings.TrimSpace(head[:16])
		names = append(names, name)
		members[name] = rest[60 : 60+size]
		rest = rest[60+size+size%2:]
	}
	if got := strings.Join(names, " "); got != "debian-binary control.tar.gz data.tar.gz" {
		t.Fatalf("members %s", got)
	}
	list := func(name string) (out []string, text string) {
		zip, err := gzip.NewReader(bytes.NewReader(members[name]))
		if err != nil {
			t.Fatal(err)
		}
		for tr := tar.NewReader(zip); ; {
			h, err := tr.Next()
			if err == io.EOF {
				return out, text
			}
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(tr)
			text += string(data)
			out = append(out, fmt.Sprintf("%s %o", h.Name, h.Mode))
		}
	}
	files, _ := list("data.tar.gz")
	if got, want := strings.Join(files, ", "), "./ 755, ./usr/ 755, ./usr/bin/ 755, ./usr/bin/tend 755, ./usr/share/ 755, ./usr/share/doc/ 755, ./usr/share/doc/tend/ 755, ./usr/share/doc/tend/copyright 644"; got != want {
		t.Errorf("files %s\nwant  %s", got, want)
	}
	if _, control := list("control.tar.gz"); !strings.Contains(control, "Version: 1.2.3\nArchitecture: arm64\n") {
		t.Errorf("control:\n%s", control)
	}
}

// TestALaterBuildIsALaterVersion: apt refuses to go back, so a build made
// after another has to sort after it, whatever its commit's hash is.
func TestALaterBuildIsALaterVersion(t *testing.T) {
	at := time.Date(2026, 12, 12, 16, 55, 0, 0, time.UTC)
	for version, want := range map[string]string{
		"v0.4.0":            "0.4.0",
		"8948fb8":           "0~20261212165500.8948fb8",
		"8948fb8-dirty":     "0~20261212165500.8948fb8.dirty",
		"v0.4.0-2-g8948fb8": "0.4.0+2.g8948fb8",
	} {
		if got := packageVersion(version, at); got != want {
			t.Errorf("%s is %s, want %s", version, got, want)
		}
	}
}
