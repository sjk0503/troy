#!/usr/bin/env sh
# Installs the troy command for the current user on macOS or Linux. No root needed.
#
#   Scripts/install.sh [path/to/troy]     install that binary (default: the one next to this
#                                         script, then ./build/troy, then a build from this
#                                         checkout, then the latest release from GitHub)
#   Scripts/install.sh --uninstall        remove what this script installed (never your data)
#
# Environment:
#   PREFIX_BIN   where the command goes, default ~/.local/bin
#   TROY_REPO    GitHub repository to download from, default sjk0503/troy
set -eu

PREFIX_BIN="${PREFIX_BIN:-$HOME/.local/bin}"
TROY_REPO="${TROY_REPO:-sjk0503/troy}"
HERE="$(cd "$(dirname "$0")" && pwd)"
OS="$(uname -s)"

launcher_path() {
    case "$OS" in
        Darwin) echo "$HOME/Applications/Troy.app" ;;
        *) echo "${XDG_DATA_HOME:-$HOME/.local/share}/applications/troy.desktop" ;;
    esac
}

if [ "${1:-}" = "--uninstall" ]; then
    if [ -e "$PREFIX_BIN/troy" ] || [ -L "$PREFIX_BIN/troy" ]; then
        rm -f "$PREFIX_BIN/troy"
        echo "Removed $PREFIX_BIN/troy"
    fi
    launcher="$(launcher_path)"
    # Only a launcher this script made is removed: it carries a marker file or line.
    if [ "$OS" = "Darwin" ] && [ -f "$launcher/Contents/Resources/made-by-troy-install" ]; then
        rm -rf "$launcher"
        echo "Removed $launcher"
    elif [ "$OS" != "Darwin" ] && [ -f "$launcher" ] && grep -q "^X-Troy-Install=1$" "$launcher"; then
        rm -f "$launcher"
        echo "Removed $launcher"
    fi
    # What "Open at login" in the icon's menu (troy app --login on) added, when troy wrote it.
    case "$OS" in
        Darwin) login="$HOME/Library/LaunchAgents/dev.troy.app.plist"; mark="Written by troy: Open at login." ;;
        *) login="${XDG_CONFIG_HOME:-$HOME/.config}/autostart/troy.desktop"; mark="X-Troy-Login-Item=1" ;;
    esac
    if [ -f "$login" ] && grep -qF "$mark" "$login"; then
        # A launch agent that launchd loaded at login is unloaded too, which ends that troy app.
        [ "$OS" != "Darwin" ] || launchctl bootout "gui/$(id -u)/dev.troy.app" >/dev/null 2>&1 || true
        rm -f "$login"
        echo "Removed $login"
    fi
    case "$OS" in
        Darwin) data="$HOME/Library/Application Support/Troy" ;;
        *) data="${XDG_DATA_HOME:-$HOME/.local/share}/troy" ;;
    esac
    echo "Your data was not touched. Unless TROY_DB says otherwise it is in: $data"
    exit 0
fi

fail() {
    echo "install: $1" >&2
    exit 1
}

# Find the binary to install.
SOURCE="${1:-}"
CLEANUP=""
if [ -z "$SOURCE" ]; then
    if [ -x "$HERE/troy" ]; then
        SOURCE="$HERE/troy"
    elif [ -x "$HERE/../build/troy" ]; then
        SOURCE="$HERE/../build/troy"
    elif [ -f "$HERE/../go.mod" ] && command -v go >/dev/null 2>&1; then
        echo "==> Building troy from this checkout"
        (cd "$HERE/.." && go build -trimpath -o build/troy ./cmd/troy)
        SOURCE="$HERE/../build/troy"
    else
        case "$OS" in
            Darwin) os=darwin ;;
            Linux) os=linux ;;
            *) fail "unsupported system $OS. On Windows use Scripts/install.ps1." ;;
        esac
        case "$(uname -m)" in
            x86_64 | amd64) arch=amd64 ;;
            arm64 | aarch64) arch=arm64 ;;
            *) fail "unsupported processor $(uname -m)." ;;
        esac
        command -v curl >/dev/null 2>&1 || fail "curl is needed to download a release."
        echo "==> Looking up the latest release of $TROY_REPO"
        tag="$(curl -fsSL "https://api.github.com/repos/$TROY_REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)"
        [ -n "$tag" ] || fail "no release found for $TROY_REPO. Build from source instead: git clone, then make install."
        name="troy-${tag#v}-$os-$arch"
        work="$(mktemp -d)"
        CLEANUP="$work"
        echo "==> Downloading $name.tar.gz"
        curl -fsSL -o "$work/$name.tar.gz" "https://github.com/$TROY_REPO/releases/download/$tag/$name.tar.gz"
        curl -fsSL -o "$work/SHA256SUMS" "https://github.com/$TROY_REPO/releases/download/$tag/SHA256SUMS"
        want="$(grep " $name.tar.gz\$" "$work/SHA256SUMS" | cut -d ' ' -f 1)"
        if command -v sha256sum >/dev/null 2>&1; then
            got="$(sha256sum "$work/$name.tar.gz" | cut -d ' ' -f 1)"
        else
            got="$(shasum -a 256 "$work/$name.tar.gz" | cut -d ' ' -f 1)"
        fi
        [ -n "$want" ] && [ "$want" = "$got" ] || fail "the download does not match its checksum."
        tar -C "$work" -xzf "$work/$name.tar.gz"
        SOURCE="$work/$name/troy"
    fi
fi
[ -f "$SOURCE" ] || fail "$SOURCE is not a file."

mkdir -p "$PREFIX_BIN"
# Written next to the target and renamed over it: an earlier install may be a symbolic link into
# an old Troy.app, and copying onto a link would overwrite the file it points at.
cp "$SOURCE" "$PREFIX_BIN/.troy.new"
chmod 755 "$PREFIX_BIN/.troy.new"
# A browser marks what it downloads, unpacking passes the mark on, and cp keeps it. macOS kills
# a marked binary that is not notarized the moment it starts, so the copy is cleared: running
# this script is the decision to trust the archive.
if [ "$OS" = "Darwin" ]; then
    xattr -d com.apple.quarantine "$PREFIX_BIN/.troy.new" 2>/dev/null || true
fi
mv -f "$PREFIX_BIN/.troy.new" "$PREFIX_BIN/troy"
[ -z "$CLEANUP" ] || rm -rf "$CLEANUP"

# A launcher, so Troy can be opened like any other app. It runs `troy app`, which keeps Troy's
# icon in the menu bar (or the system tray) and opens the app.
launcher="$(launcher_path)"
if [ "$OS" = "Darwin" ]; then
    if [ ! -e "$launcher" ] || [ -f "$launcher/Contents/Resources/made-by-troy-install" ]; then
        rm -rf "$launcher"
        mkdir -p "$launcher/Contents/MacOS" "$launcher/Contents/Resources"
        cat > "$launcher/Contents/MacOS/Troy" <<EOF
#!/bin/sh
exec "$PREFIX_BIN/troy" app --detach
EOF
        chmod 755 "$launcher/Contents/MacOS/Troy"
        # The icon is next to this script in a release archive and in Resources in a checkout.
        for icon in "$HERE/Troy.icns" "$HERE/../Resources/Troy.icns"; do
            if [ -f "$icon" ]; then
                cp "$icon" "$launcher/Contents/Resources/Troy.icns"
                break
            fi
        done
        : > "$launcher/Contents/Resources/made-by-troy-install"
        xattr -dr com.apple.quarantine "$launcher" 2>/dev/null || true
        cat > "$launcher/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Troy</string>
  <key>CFBundleDisplayName</key><string>Troy</string>
  <key>CFBundleIdentifier</key><string>dev.troy.launcher</string>
  <key>CFBundleExecutable</key><string>Troy</string>
  <key>CFBundleIconFile</key><string>Troy</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$("$PREFIX_BIN/troy" version 2>/dev/null | sed 's/^troy //')</string>
  <key>LSUIElement</key><true/>
</dict>
</plist>
EOF
    fi
else
    mkdir -p "$(dirname "$launcher")"
    if [ ! -e "$launcher" ] || grep -q "^X-Troy-Install=1$" "$launcher"; then
        cat > "$launcher" <<EOF
[Desktop Entry]
Type=Application
Name=Troy
Comment=Coordination for parallel coding agent sessions
Exec="$PREFIX_BIN/troy" app --detach
Terminal=false
Categories=Development;
X-Troy-Install=1
EOF
    fi
fi

echo ""
echo "Installed $PREFIX_BIN/troy ($("$PREFIX_BIN/troy" version 2>/dev/null || echo "troy"))"
[ -e "$launcher" ] && echo "Launcher  $launcher"
echo ""
echo "Next:"
echo "  troy connect      set up your AI client (Claude Code, Codex, ...)"
echo "  troy app          open the app, with Troy's icon in the menu bar or system tray"
echo "  troy ui           open the app in your browser only"
case ":$PATH:" in
    *":$PREFIX_BIN:"*) ;;
    *)
        echo ""
        echo "Warning: $PREFIX_BIN is not on your PATH."
        echo "Add it, for example: export PATH=\"$PREFIX_BIN:\$PATH\""
        ;;
esac
if [ "$OS" = "Darwin" ] && [ -d "/Applications/Troy.app/Contents/Helpers" ]; then
    echo ""
    echo "Note: the earlier native app is still in /Applications/Troy.app. It reads the same data."
    echo "Quit it and move it to the Trash when you no longer want it."
fi
