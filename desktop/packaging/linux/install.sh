#!/bin/sh
# Installs tend desktop for this user: the program in ~/.local/lib/tend-desktop,
# a command in ~/.local/bin, and an entry in the desktop's menu with its icon.
# Run from the unpacked folder: sh install.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
lib="$HOME/.local/lib/tend-desktop"
mkdir -p "$lib" "$HOME/.local/bin" "$HOME/.local/share/applications" "$HOME/.local/share/icons/hicolor/512x512/apps"
cp "$here/tend-desktop" "$here/tend" "$lib/"
chmod 755 "$lib/tend-desktop" "$lib/tend"
ln -sf "$lib/tend-desktop" "$HOME/.local/bin/tend-desktop"
cp "$here/tend.png" "$HOME/.local/share/icons/hicolor/512x512/apps/tend-desktop.png"
sed "s#@EXEC@#$lib/tend-desktop#" "$here/tend-desktop.desktop" > "$HOME/.local/share/applications/tend-desktop.desktop"
update-desktop-database "$HOME/.local/share/applications" 2>/dev/null || true

# The window is drawn by WebKitGTK, which a desktop usually has; a server
# with no desktop may not.
if command -v ldconfig >/dev/null 2>&1 && ! ldconfig -p 2>/dev/null | grep -q 'libwebkit2gtk-4.1'; then
	echo "tend desktop needs WebKitGTK: sudo apt install libwebkit2gtk-4.1-0"
fi
# The tend installed is the one whose session the window shows; one older
# than the window has no bridge, and the window uses the tend it brought.
if [ ! -x "$HOME/.local/bin/tend" ]; then
	cp "$lib/tend" "$HOME/.local/bin/tend"
	echo "installed tend too: $HOME/.local/bin/tend"
fi
echo "installed: tend desktop is in your applications menu, or run tend-desktop"
