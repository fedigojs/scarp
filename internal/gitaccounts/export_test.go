package gitaccounts

import "testing"

// Helpers for the package's external tests (integration with internal/git).

// IsolateGit keeps the user's global git config out of a test.
func IsolateGit(t *testing.T) { isolateGit(t) }

// UseTestShared makes Shared() return a fresh service with a temp store and in-memory secrets
// for the duration of the test.
func UseTestShared(t *testing.T) *Service {
	t.Helper()
	sharedOnce.Do(func() {})
	old := shared
	s, _ := newTestService(t)
	shared = s
	t.Cleanup(func() { shared = old })
	return s
}
