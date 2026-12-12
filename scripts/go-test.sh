#!/bin/sh
# Usage: go-test.sh [go test args...]
#
# Runs `go test` with the macOS deployment target set to the one Go itself builds
# for (13.0). Without it the cgo objects target the installed SDK, the external
# linker targets 11.0, and every test binary prints dozens of
# "built for newer 'macOS' version" linker warnings that hide real failures.
set -eu

if [ "$(uname -s)" = Darwin ]; then
  min=13.0
  export MACOSX_DEPLOYMENT_TARGET="$min"
  export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$min"
  export CGO_LDFLAGS="${CGO_LDFLAGS:-} -mmacosx-version-min=$min"
fi

exec go test "$@"
