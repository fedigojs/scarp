#!/bin/sh
# Usage: with-tool.sh <tool[,tool...]> <command> [args...]
#
# Runs a git hook command after making sure every listed tool is on PATH. GUI git clients
# often start hooks with a minimal PATH, so common install locations are added
# first; if the tool is still missing, print a clear hint instead of
# "command not found".
set -eu

tools=$1
shift

for dir in \
  /opt/homebrew/bin /usr/local/bin \
  "$HOME/go/bin" "$HOME/.local/bin" "$HOME/.volta/bin" \
  "$HOME/.asdf/shims" "$HOME/.local/share/mise/shims" "$HOME/.fnm/current/bin"; do
  [ -d "$dir" ] && PATH="$PATH:$dir"
done
if [ -d "$HOME/.nvm/versions/node" ]; then
  nvm_bin=$(ls -d "$HOME"/.nvm/versions/node/*/bin 2>/dev/null | sort -V | tail -n 1)
  [ -n "$nvm_bin" ] && PATH="$PATH:$nvm_bin"
fi
export PATH

old_ifs=$IFS
IFS=,
for tool in $tools; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "scarp hooks: '$tool' not found in PATH." >&2
    echo "  Install it (see CONTRIBUTING.md) or make it visible to your git client." >&2
    echo "  PATH=$PATH" >&2
    echo "  To bypass once: LEFTHOOK=0 git <command>" >&2
    exit 1
  fi
done
IFS=$old_ifs

exec "$@"
