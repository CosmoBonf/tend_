#!/bin/sh
# Builds tend desktop and packs it for installing, into ../dist/desktop:
#
#   sh package.sh mac       tend.app, with tend inside it, zipped (on a Mac)
#   sh package.sh linux     the program, tend and an installer (on Linux,
#                           with libgtk-3-dev and libwebkit2gtk-4.1-dev)
#   sh package.sh windows   tend-desktop.exe (anywhere: it needs no C compiler)
#
# Wails (go install github.com/wailsapp/wails/v2/cmd/wails@latest), Go and
# Node are needed; see docs/DESKTOP.md.
set -eu
cd "$(dirname "$0")"
target=${1:-}
version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
out=../dist/desktop
mkdir -p "$out"
ldflags="-X main.version=$version"
tend_build() { dest=$(cd "$(dirname "$3")" && pwd)/$(basename "$3"); (cd .. && CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-X main.version=$version" -o "$dest" ./cmd/tend); }

case "$target" in
mac)
	wails build -clean -trimpath -ldflags "$ldflags" -platform darwin/universal
	# The tend the window falls back on when the one installed is older.
	tend_build darwin arm64 build/bin/tend-arm64
	tend_build darwin amd64 build/bin/tend-amd64
	lipo -create -output build/bin/tend.app/Contents/MacOS/tend build/bin/tend-arm64 build/bin/tend-amd64
	rm build/bin/tend-arm64 build/bin/tend-amd64
	# Signed for this machine alone (no Apple account): opened the first
	# time with a right click, Open.
	codesign --force --deep -s - build/bin/tend.app
	(cd build/bin && ditto -c -k --keepParent tend.app "../../$out/tend-desktop-mac.zip")
	# Not left behind: Spotlight and Launchpad find an app wherever it is,
	# and this one beside the installed one showed as a second tend.
	rm -rf build/bin/tend.app
	;;
linux)
	arch=$(go env GOARCH)
	(cd frontend && npm install --no-audit --no-fund >/dev/null && npm run build >/dev/null)
	go build -tags "desktop,production,webkit2_41" -trimpath -ldflags "-s -w $ldflags" -o build/bin/tend-desktop .
	dir="build/bin/tend-desktop-linux-$arch"
	rm -rf "$dir" && mkdir -p "$dir"
	cp build/bin/tend-desktop packaging/linux/install.sh packaging/linux/tend-desktop.desktop "$dir/"
	cp build/appicon.png "$dir/tend.png"
	tend_build linux "$arch" "$dir/tend"
	tar -C build/bin -czf "$out/tend-desktop-linux-$arch.tar.gz" "tend-desktop-linux-$arch"
	;;
windows)
	wails build -clean -trimpath -ldflags "$ldflags" -platform windows/amd64 -o tend-desktop.exe
	cp build/bin/tend-desktop.exe "$out/tend-desktop-windows-amd64.exe"
	;;
*)
	echo "usage: sh package.sh mac|linux|windows" >&2
	exit 2
	;;
esac
ls -la "$out"
