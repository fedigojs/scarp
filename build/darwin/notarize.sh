#!/usr/bin/env bash
# Submits a file to Apple's notary service, waits for the verdict and fails unless it is
# Accepted, then staples the ticket to <staple-target> when one is given. An .app is
# submitted as a zip but stapled as the bundle itself; a dmg is both.
#
# Usage: build/darwin/notarize.sh <file.zip|file.dmg|file.pkg> [<staple-target>]
#
# Credentials (an App Store Connect team API key):
#   NOTARY_KEY_PATH       path to the AuthKey_XXXXXXXXXX.p8 file
#   APPLE_NOTARY_KEY_ID   its key ID
#   APPLE_NOTARY_ISSUER   the issuer ID (UUID) shown above the team keys
set -euo pipefail

file="${1:?usage: notarize.sh <file> [<staple-target>]}"
staple="${2:-}"
: "${NOTARY_KEY_PATH:?NOTARY_KEY_PATH is not set}"
: "${APPLE_NOTARY_KEY_ID:?APPLE_NOTARY_KEY_ID is not set}"
: "${APPLE_NOTARY_ISSUER:?APPLE_NOTARY_ISSUER is not set}"

auth=(--key "$NOTARY_KEY_PATH" --key-id "$APPLE_NOTARY_KEY_ID" --issuer "$APPLE_NOTARY_ISSUER")
result="$(mktemp)"
trap 'rm -f "$result"' EXIT

echo "Submitting $(basename "$file") for notarization..."
# A rejected submission makes notarytool exit non-zero; the JSON still says why.
xcrun notarytool submit "$file" "${auth[@]}" --wait --timeout 1h --output-format json >"$result" || true
cat "$result"
echo

id="$(plutil -extract id raw -o - "$result" 2>/dev/null || true)"
status="$(plutil -extract status raw -o - "$result" 2>/dev/null || true)"

if [ "$status" != "Accepted" ]; then
	if [ -n "$id" ]; then
		echo "Notary log for submission $id:"
		xcrun notarytool log "$id" "${auth[@]}" || true
	fi
	echo "::error title=Notarization failed::$(basename "$file"): status '${status:-no answer}'${id:+, submission $id}. The output above says why."
	exit 1
fi

# An accepted submission can still carry warnings worth reading before they become errors.
echo "::group::Notary log for $(basename "$file") ($id)"
xcrun notarytool log "$id" "${auth[@]}" || true
echo "::endgroup::"
echo "Notarized: $(basename "$file") ($id)"

if [ -z "$staple" ]; then
	exit 0
fi
# The ticket can take a moment to reach Apple's CDN after the verdict.
for attempt in 1 2 3 4 5; do
	if xcrun stapler staple "$staple"; then
		exit 0
	fi
	if [ "$attempt" -lt 5 ]; then
		echo "Stapling $(basename "$staple") failed (attempt $attempt of 5), retrying in 20s..."
		sleep 20
	fi
done
echo "::error title=Stapling failed::$(basename "$staple") was notarized ($id) but the ticket could not be stapled."
exit 1
