#!/bin/sh
# Usage: go-test.sh [go test args...]
#
# Runs `go test` isolated from any outer git and, on macOS, with the deployment
# target set to the one Go itself builds for (13.0). Without it the cgo objects target the installed SDK, the external
# linker targets 11.0, and every test binary prints dozens of
# "built for newer 'macOS' version" linker warnings that hide real failures.
set -eu

# A push started as `git -c user.name=... push` (Scarp does this for a project bound to a Git
# account) hands those options to the pre-push hook in GIT_CONFIG_PARAMETERS, and every git
# the tests run would inherit them, overriding the test repositories' own config. Tests must
# see only their own repositories, so drop what an outer git passes down.
unset GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE \
  GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX \
  GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_AUTHOR_DATE \
  GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL GIT_COMMITTER_DATE \
  SCARP_GIT_USERNAME SCARP_GIT_TOKEN

if [ "$(uname -s)" = Darwin ]; then
  min=13.0
  export MACOSX_DEPLOYMENT_TARGET="$min"
  export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$min"
  export CGO_LDFLAGS="${CGO_LDFLAGS:-} -mmacosx-version-min=$min"
fi

exec go test "$@"
