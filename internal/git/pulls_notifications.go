package git

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// PullRequestActivityItem is a compact snapshot of one open PR used for background notifications.
type PullRequestActivityItem struct {
	Number             int      `json:"number"`
	Title              string   `json:"title"`
	Author             string   `json:"author"`
	URL                string   `json:"url"`
	Draft              bool     `json:"draft"`
	UpdatedAt          string   `json:"updatedAt"`
	CommentCount       int      `json:"commentCount"`
	LatestReviewState  string   `json:"latestReviewState"`
	LatestReviewAuthor string   `json:"latestReviewAuthor"`
	LatestReviewAt     string   `json:"latestReviewAt"`
	CheckState         string   `json:"checkState"` // SUCCESS | FAILURE | PENDING | ""
	FailingChecks      []string `json:"failingChecks"`
}

// PullRequestActivitySnapshot holds the current user's PR notification state for one repo.
type PullRequestActivitySnapshot struct {
	Viewer          string                    `json:"viewer"`
	Repo            string                    `json:"repo"`
	ReviewRequested []PullRequestActivityItem `json:"reviewRequested"`
	Authored        []PullRequestActivityItem `json:"authored"`
	CheckedAt       string                    `json:"checkedAt"`
}

const prActivityQuery = `query($reviewQuery: String!, $authoredQuery: String!) {
  viewer { login }
  reviewRequested: search(query: $reviewQuery, type: ISSUE, first: 25) {
    nodes {
      ... on PullRequest {
        number
        title
        url
        isDraft
        updatedAt
        author { login }
      }
    }
  }
  authored: search(query: $authoredQuery, type: ISSUE, first: 25) {
    nodes {
      ... on PullRequest {
        number
        title
        url
        isDraft
        updatedAt
        author { login }
        comments { totalCount }
        reviewThreads(first: 50) {
          nodes {
            comments { totalCount }
          }
        }
        reviews(last: 10) {
          nodes {
            state
            submittedAt
            author { login }
          }
        }
        commits(last: 1) {
          nodes {
            commit {
              statusCheckRollup {
                state
                contexts(first: 50) {
                  nodes {
                    ... on CheckRun { name status conclusion }
                    ... on StatusContext { context state }
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`

// GetPullRequestActivity fetches open PRs waiting for the user's review plus activity on the
// user's own open PRs (comments, latest reviews, failing checks) in a single GraphQL request.
func (s *Service) GetPullRequestActivity(repoRoot string) (*PullRequestActivitySnapshot, error) {
	gh, err := s.github(repoRoot)
	if nothingToLookUp(err) {
		// Polled every few minutes: not on GitHub or no account is not an error worth logging.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slug := fmt.Sprintf("%s/%s", gh.owner, gh.repo)
	ctx, cancel := gh.ctx()
	defer cancel()

	var resp struct {
		Viewer struct {
			Login string `json:"login"`
		} `json:"viewer"`
		ReviewRequested struct {
			Nodes []struct {
				Number    int    `json:"number"`
				Title     string `json:"title"`
				URL       string `json:"url"`
				IsDraft   bool   `json:"isDraft"`
				UpdatedAt string `json:"updatedAt"`
				Author    *struct {
					Login string `json:"login"`
				} `json:"author"`
			} `json:"nodes"`
		} `json:"reviewRequested"`
		Authored struct {
			Nodes []struct {
				Number    int    `json:"number"`
				Title     string `json:"title"`
				URL       string `json:"url"`
				IsDraft   bool   `json:"isDraft"`
				UpdatedAt string `json:"updatedAt"`
				Author    *struct {
					Login string `json:"login"`
				} `json:"author"`
				Comments struct {
					TotalCount int `json:"totalCount"`
				} `json:"comments"`
				ReviewThreads struct {
					Nodes []struct {
						Comments struct {
							TotalCount int `json:"totalCount"`
						} `json:"comments"`
					} `json:"nodes"`
				} `json:"reviewThreads"`
				Reviews struct {
					Nodes []struct {
						State       string `json:"state"`
						SubmittedAt string `json:"submittedAt"`
						Author      *struct {
							Login string `json:"login"`
						} `json:"author"`
					} `json:"nodes"`
				} `json:"reviews"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								State    string `json:"state"`
								Contexts struct {
									Nodes []struct {
										Name       string `json:"name"`
										Status     string `json:"status"`
										Conclusion string `json:"conclusion"`
										Context    string `json:"context"`
										State      string `json:"state"`
									} `json:"nodes"`
								} `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"nodes"`
		} `json:"authored"`
	}

	err = githubGraphQL(ctx, prActivityQuery, map[string]any{
		"reviewQuery":   fmt.Sprintf("repo:%s is:pr is:open review-requested:@me", slug),
		"authoredQuery": fmt.Sprintf("repo:%s is:pr is:open author:@me", slug),
	}, &resp)
	if err != nil {
		return nil, err
	}

	snap := &PullRequestActivitySnapshot{
		Viewer:          resp.Viewer.Login,
		Repo:            slug,
		ReviewRequested: []PullRequestActivityItem{},
		Authored:        []PullRequestActivityItem{},
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}

	for _, n := range resp.ReviewRequested.Nodes {
		if n.Number == 0 {
			continue
		}
		author := ""
		if n.Author != nil {
			author = n.Author.Login
		}
		snap.ReviewRequested = append(snap.ReviewRequested, PullRequestActivityItem{
			Number:        n.Number,
			Title:         n.Title,
			Author:        author,
			URL:           n.URL,
			Draft:         n.IsDraft,
			UpdatedAt:     n.UpdatedAt,
			FailingChecks: []string{},
		})
	}

	for _, n := range resp.Authored.Nodes {
		if n.Number == 0 {
			continue
		}
		author := ""
		if n.Author != nil {
			author = n.Author.Login
		}
		totalComments := n.Comments.TotalCount
		for _, t := range n.ReviewThreads.Nodes {
			totalComments += t.Comments.TotalCount
		}

		// Pick the latest non-pending review from someone other than the viewer (or latest overall).
		var latestState, latestAuthor, latestAt string
		for _, r := range n.Reviews.Nodes {
			if r.SubmittedAt == "" || r.State == "PENDING" {
				continue
			}
			rAuthor := ""
			if r.Author != nil {
				rAuthor = r.Author.Login
			}
			if strings.EqualFold(rAuthor, snap.Viewer) {
				continue
			}
			if r.SubmittedAt >= latestAt {
				latestState = r.State
				latestAuthor = rAuthor
				latestAt = r.SubmittedAt
			}
		}

		checkState := ""
		failing := []string{}
		if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			rollup := n.Commits.Nodes[0].Commit.StatusCheckRollup
			checkState = rollup.State
			seen := map[string]bool{}
			for _, c := range rollup.Contexts.Nodes {
				if c.Name != "" {
					conc := strings.ToUpper(c.Conclusion)
					if conc == "FAILURE" || conc == "TIMED_OUT" || conc == "ACTION_REQUIRED" {
						if !seen[c.Name] {
							seen[c.Name] = true
							failing = append(failing, c.Name)
						}
					}
				} else if c.Context != "" {
					st := strings.ToUpper(c.State)
					if st == "FAILURE" || st == "ERROR" {
						if !seen[c.Context] {
							seen[c.Context] = true
							failing = append(failing, c.Context)
						}
					}
				}
			}
			sort.Strings(failing)
		}

		snap.Authored = append(snap.Authored, PullRequestActivityItem{
			Number:             n.Number,
			Title:              n.Title,
			Author:             author,
			URL:                n.URL,
			Draft:              n.IsDraft,
			UpdatedAt:          n.UpdatedAt,
			CommentCount:       totalComments,
			LatestReviewState:  latestState,
			LatestReviewAuthor: latestAuthor,
			LatestReviewAt:     latestAt,
			CheckState:         checkState,
			FailingChecks:      failing,
		})
	}

	return snap, nil
}
