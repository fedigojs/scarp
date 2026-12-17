#!/usr/bin/env bash
# Installs the portable Linux build for the current user (no root): the binary in
# ~/.local/bin, where Scarp's Update & Restart can replace it, plus the launcher entry.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
APP_ID="io.github.fedigojs.Scarp"
BIN="$HOME/.local/bin"
APPS="$HOME/.local/share/applications"
ICONS="$HOME/.local/share/icons/hicolor/128x128/apps"

mkdir -p "$BIN" "$APPS" "$ICONS"
install -m 0755 "$DIR/scarp" "$BIN/scarp"
cp "$DIR/scarp.png" "$ICONS/scarp.png"
sed "s|^Exec=/usr/bin/scarp|Exec=$BIN/scarp|" "$DIR/$APP_ID.desktop" > "$APPS/$APP_ID.desktop"
# Releases up to 1.13 installed the launcher as scarp.desktop: drop it, or Scarp shows twice.
rm -f "$APPS/scarp.desktop"
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APPS" || true
fi
echo "Installed Scarp to $BIN/scarp (Update & Restart keeps it up to date)."
case ":$PATH:" in
  *":$BIN:"*) ;;
  *) echo "Note: $BIN is not on your PATH; the launcher works, the 'scarp' command needs it." ;;
esac
