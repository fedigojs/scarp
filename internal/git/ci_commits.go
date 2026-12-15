package git

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// GetCIStatus covers the recent commits of the recent branches. The Git Log can show any commit,
// so GetCIStatusForCommits answers for exactly the rows on screen: the frontend sends their
// hashes once scrolling stops, and only the ones not cached go to GitHub, up to 100 a request.

const (
	commitsPerRequest = 100
	commitsPerCall    = 300
	// A finished result does not change, unless the commit is built again; a run in progress or
	// waiting does. A commit GitHub has no CI for may be pushed or built later.
	ciFinishedTTL = 30 * time.Minute
	ciOpenTTL     = 10 * time.Second
	ciNoneTTL     = 2 * time.Minute
	ciCommitCap   = 20000
)

type commitCIEntry struct {
	info *CICheckInfo // nil: GitHub has no CI for this commit
	at   time.Time
}

func (e commitCIEntry) fresh(now time.Time) bool {
	ttl := ciNoneTTL
	if e.info != nil {
		switch e.info.Status {
		case "pending", "approval":
			ttl = ciOpenTTL
		default:
			ttl = ciFinishedTTL
		}
	}
	return now.Sub(e.at) < ttl
}

var commitCICache = struct {
	sync.Mutex
	m map[string]commitCIEntry // "owner/repo@sha"
}{m: map[string]commitCIEntry{}}

// GetCIStatusForCommits returns CI badges for the given commits, keyed by full hash. A commit
// without CI on GitHub is left out. It answers only with outside statuses switched on (it needs
// the GraphQL rollup and so a token); otherwise the map is empty and GetCIStatus covers Actions.
func (s *Service) GetCIStatusForCommits(repoRoot string, hashes []string) (map[string]CICheckInfo, error) {
	out := map[string]CICheckInfo{}
	if !currentPreferences().CIOutsideStatuses || len(hashes) == 0 {
		return out, nil
	}
	owner, repo, ok := ciRepoOf(repoRoot)
	if !ok {
		return out, nil
	}
	token := resolveGitHubToken(repoRoot)
	if token == "" {
		return out, nil
	}
	return commitsCI(ciAPIBase, owner, repo, token, hashes, time.Now())
}

// ciRepoOf is the GitHub owner and name of origin.
func ciRepoOf(repoRoot string) (string, string, bool) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", "", false
	}
	remoteURL, _, err := runGit(repoRoot, "", "remote", "get-url", "origin")
	if err != nil {
		return "", "", false
	}
	owner, repo := parseGitHubRemote(strings.TrimSpace(remoteURL))
	return owner, repo, owner != "" && repo != ""
}

func isFullHash(h string) bool {
	if len(h) != 40 {
		return false
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func commitsCI(apiBase, owner, repo, token string, hashes []string, now time.Time) (map[string]CICheckInfo, error) {
	slug := owner + "/" + repo
	out := map[string]CICheckInfo{}
	var missing []string
	seen := map[string]bool{}

	commitCICache.Lock()
	for _, h := range hashes {
		if !isFullHash(h) || seen[h] {
			continue
		}
		seen[h] = true
		if e, ok := commitCICache.m[slug+"@"+h]; ok && e.fresh(now) {
			if e.info != nil {
				out[h] = *e.info
			}
			continue
		}
		if len(missing) < commitsPerCall {
			missing = append(missing, h)
		}
	}
	limited := now.Before(ciRateLimitedUntil)
	commitCICache.Unlock()
	if limited || len(missing) == 0 {
		return out, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var firstErr error
	for start := 0; start < len(missing); start += commitsPerRequest {
		chunk := missing[start:min(start+commitsPerRequest, len(missing))]
		got, err := fetchCommitsCI(ctx, apiBase, owner, repo, token, chunk, now)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			break
		}
		commitCICache.Lock()
		if len(commitCICache.m)+len(chunk) > ciCommitCap {
			commitCICache.m = map[string]commitCIEntry{}
		}
		for _, h := range chunk {
			entry := commitCIEntry{at: now}
			if info, ok := got[h]; ok {
				entry.info = &info
				out[h] = info
			}
			commitCICache.m[slug+"@"+h] = entry
		}
		commitCICache.Unlock()
	}
	// What was answered is shown even when a later chunk failed.
	if len(out) == 0 && firstErr != nil {
		return out, firstErr
	}
	return out, nil
}

// commitsQuery asks for each commit under an alias (c0, c1…), its hash passed as a variable.
func commitsQuery(hashes []string) (string, map[string]any) {
	var decl, sel strings.Builder
	vars := map[string]any{}
	for i, h := range hashes {
		fmt.Fprintf(&decl, ", $o%d: GitObjectID!", i)
		fmt.Fprintf(&sel, "    c%d: object(oid: $o%d) { ...CICommit }\n", i, i)
		vars[fmt.Sprintf("o%d", i)] = h
	}
	q := "query($owner: String!, $name: String!, $contexts: Int!" + decl.String() + ") {\n" +
		"  repository(owner: $owner, name: $name) {\n" + sel.String() + "  }\n}\n" + rollupCommitFragment
	return q, vars
}

func fetchCommitsCI(ctx context.Context, apiBase, owner, repo, token string, hashes []string, now time.Time) (map[string]CICheckInfo, error) {
	query, vars := commitsQuery(hashes)
	vars["owner"], vars["name"], vars["contexts"] = owner, repo, rollupContexts
	repoData, err := postCIGraphQL(ctx, apiBase, token, query, vars)
	if err != nil {
		return nil, err
	}
	itemsOf := map[string][]ciItem{}
	var order []string
	for i := range hashes {
		raw := repoData[fmt.Sprintf("c%d", i)]
		if len(raw) == 0 {
			continue
		}
		var c rollupCommit
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		if items, ok := rollupCommitItems(c, now); ok {
			itemsOf[c.OID] = items
			order = append(order, c.OID)
		}
	}
	settleAll(ctx, apiBase, owner, repo, token, order, itemsOf)
	res := make(map[string]CICheckInfo, len(itemsOf))
	for sha, items := range itemsOf {
		res[sha] = collapseCIItems(items)
	}
	return res, nil
}

// CIGitHubToken is the GitHub token CI requests of the project at root use: its account's, or
// "" (anonymous) when it has none. It never asks the user anything.
func CIGitHubToken(root string) string { return resolveGitHubToken(root) }
