#!/usr/bin/env bash
# Checks a macOS release the way users' Macs see it: the signed app, the app the updater
# unpacks from the zip, and the app a first install copies out of the dmg. With --notarized it
# also requires the hardened runtime, stapled tickets and Gatekeeper's "Notarized Developer ID"
# verdict for the app and the dmg.
#
# Usage: build/darwin/verify.sh --adhoc|--notarized <Scarp.app> <updater.zip> <installer.dmg>
#
# EXPECTED_TEAM_ID, when set, is the Team ID every Developer ID signature must carry.
set -euo pipefail

mode="${1:?usage: verify.sh --adhoc|--notarized <app> <zip> <dmg>}"
case "$mode" in
--adhoc) notarized=false ;;
--notarized) notarized=true ;;
*)
	echo "verify.sh: unknown mode $mode" >&2
	exit 2
	;;
esac
app="${2:?missing app}"
zip="${3:?missing zip}"
dmg="${4:?missing dmg}"

work="$(mktemp -d)"
mnt="$work/dmg"
cleanup() {
	hdiutil detach -quiet "$mnt" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

fail() {
	echo "::error title=Release check failed::$*"
	exit 1
}

# gatekeeper <type> <path> [spctl options]: spctl must accept the file as notarized.
gatekeeper() {
	local type="$1" path="$2" out
	shift 2
	if ! out="$(spctl -a -vv -t "$type" "$@" "$path" 2>&1)"; then
		echo "$out"
		fail "Gatekeeper rejects $path"
	fi
	echo "$out"
	case "$out" in
	*"source=Notarized Developer ID"*) ;;
	*)
		if spctl --status 2>&1 | grep -q disabled; then
			echo "::warning::Gatekeeper assessments are off on this runner, so spctl accepted $path without judging it; the stapler check stands."
		else
			fail "Gatekeeper accepts $path, but not as notarized Developer ID"
		fi
		;;
	esac
}

# check_app <label> <path to Scarp.app>
check_app() {
	local label="$1" bundle="$2" info
	echo "== $label: $bundle"
	codesign --verify --deep --strict --verbose=2 "$bundle"
	info="$(codesign -dv --verbose=2 "$bundle" 2>&1)"
	grep -E '^(Identifier=|Format=|CodeDirectory |Authority=|Timestamp=|TeamIdentifier=|Runtime Version=)' <<<"$info" || true
	grep -Eq '^CodeDirectory .*flags=0x[0-9a-f]+\([^)]*runtime' <<<"$info" ||
		fail "$label: the hardened runtime is off"
	if ! $notarized; then
		return 0
	fi
	grep -q '^Authority=Developer ID Application: ' <<<"$info" ||
		fail "$label: not signed with a Developer ID Application certificate"
	if [ -n "${EXPECTED_TEAM_ID:-}" ]; then
		grep -qx "TeamIdentifier=$EXPECTED_TEAM_ID" <<<"$info" ||
			fail "$label: signed by another team than $EXPECTED_TEAM_ID"
	fi
	xcrun stapler validate "$bundle"
	gatekeeper exec "$bundle"
}

check_app "Signed app" "$app"

# The updater unpacks the zip with ditto and checks the bundle with codesign: do the same.
mkdir -p "$work/zip"
ditto -x -k "$zip" "$work/zip"
check_app "Updater zip" "$work/zip/Scarp.app"

if $notarized; then
	echo "== Installer dmg: $dmg"
	codesign --verify --strict --verbose=2 "$dmg"
	xcrun stapler validate "$dmg"
	gatekeeper open "$dmg" --context context:primary-signature
fi

mkdir -p "$mnt"
hdiutil attach -quiet -nobrowse -readonly -noautoopen -mountpoint "$mnt" "$dmg"
check_app "App in the dmg" "$mnt/Scarp.app"

echo "All checks passed."
