package workspace

import "strings"

// ProjectGitSettings overrides Git settings for one project. A nil field means "same as for
// all projects", so a project follows later changes of the global value until it is given
// its own.
type ProjectGitSettings struct {
	AutoFetchMinutes   *int    `json:"autoFetchMinutes,omitempty"`
	BehindNotify       *bool   `json:"behindNotify,omitempty"`
	WatchedBranches    *string `json:"watchedBranches,omitempty"`
	CommitConvention   *string `json:"commitConvention,omitempty"`
	CommitRequireIssue *bool   `json:"commitRequireIssue,omitempty"`
	CommitIssuePattern *string `json:"commitIssuePattern,omitempty"`
	CleanupBases       *string `json:"cleanupBases,omitempty"`
	CleanupStaleDays   *int    `json:"cleanupStaleDays,omitempty"`
	CleanupExclude     *string `json:"cleanupExclude,omitempty"`
}

const maxProjectGitEntries = 200

func (p ProjectGitSettings) empty() bool {
	return p == ProjectGitSettings{}
}

// normalizeProjectGit drops invalid values (so the global one applies) and empty entries.
func normalizeProjectGit(in map[string]ProjectGitSettings) map[string]ProjectGitSettings {
	out := map[string]ProjectGitSettings{}
	for root, p := range in {
		if len(out) >= maxProjectGitEntries {
			break
		}
		if root == "" || len(root) > maxProjectRootLen || strings.ContainsAny(root, "\x00\r\n") {
			continue
		}
		if p.AutoFetchMinutes != nil && (*p.AutoFetchMinutes < 0 || *p.AutoFetchMinutes > 60) {
			p.AutoFetchMinutes = nil
		}
		if p.CleanupStaleDays != nil && (*p.CleanupStaleDays < 0 || *p.CleanupStaleDays > 3650) {
			p.CleanupStaleDays = nil
		}
		if p.CommitConvention != nil && *p.CommitConvention != "" && *p.CommitConvention != "warn" && *p.CommitConvention != "block" {
			p.CommitConvention = nil
		}
		for _, sp := range []**string{&p.WatchedBranches, &p.CommitIssuePattern, &p.CleanupBases, &p.CleanupExclude} {
			if *sp == nil {
				continue
			}
			v := strings.TrimSpace(**sp)
			if len(v) > maxWatchedBranchesLen || strings.ContainsAny(v, "\x00\r\n") {
				*sp = nil
				continue
			}
			*sp = &v
		}
		if !p.empty() {
			out[root] = p
		}
	}
	return out
}
