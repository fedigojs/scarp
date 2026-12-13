package gitsafe

import (
	"slices"
	"testing"
)

// Neutralizing a repository's settings must not take the user's own ones away: their
// credential helper and ssh command keep working in an untrusted project.
func TestOverridesKeepUserSettings(t *testing.T) {
	got := overrides([]entry{
		{"global", "credential.helper", "osxkeychain"},
		{"global", "core.sshcommand", "ssh -i ~/.ssh/work"},
		{"global", "protocol.ext.allow", "never"},
		{"local", "credential.helper", "!evil"},
		{"local", "core.sshcommand", "evil"},
		{"local", "protocol.allow", "always"},
		{"local", "remote.origin.uploadpack", "evil"},
	})
	want := []string{
		"credential.helper=", "credential.helper=osxkeychain",
		"core.sshcommand=ssh -i ~/.ssh/work",
		"protocol.allow=user",
		"protocol.ext.allow=never",
		"protocol.file.allow=never",
	}
	var vals []string
	for i := 1; i < len(got); i += 2 {
		vals = append(vals, got[i])
	}
	if !slices.Equal(vals, want) {
		t.Fatalf("overrides:\n got %q\nwant %q", vals, want)
	}
}
