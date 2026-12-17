package updater

// BackendFingerprint is stamped at release build time via
// -ldflags "-X scarp/internal/updater.BackendFingerprint=<hex>" (computed by cmd/backend-fingerprint,
// see internal/buildfp).
// It is a hash of everything that goes into the Go binary but not the frontend. Two releases with
// the same value differ only in their frontend, so the newer one can be applied to a running app
// by swapping the UI files and reloading the window. Empty in local and dev builds: those never
// take a frontend-only update.
var BackendFingerprint = ""
