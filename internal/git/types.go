package git

// RepoStatus summarizes repository HEAD, branch tracking, and working tree changes.
type RepoStatus struct {
	IsRepo   bool         `json:"isRepo"`
	Root     string       `json:"root"`
	Branch   string       `json:"branch"`
	Upstream string       `json:"upstream"`
	HeadHash string       `json:"headHash"`
	Ahead    int          `json:"ahead"`
	Behind   int          `json:"behind"`
	Detached bool         `json:"detached"`
	State    string       `json:"state"` // "normal" | "merging" | "rebasing"
	Changes  []FileChange `json:"changes"`
	// HasRemote: at least one remote is configured (commits can be pushed somewhere).
	HasRemote bool `json:"hasRemote"`
}

// FileChange represents a single changed/untracked/conflicted path in git status.
type FileChange struct {
	Path        string `json:"path"`
	OrigPath    string `json:"origPath"`
	IndexStatus string `json:"indexStatus"` // M, A, D, R, C, U, ?, ""
	WorkStatus  string `json:"workStatus"`  // M, D, U, ?, ""
	Staged      string `json:"staged"`      // "none" | "partial" | "full"
	Untracked   bool   `json:"untracked"`
	Conflicted  bool   `json:"conflicted"`
}

// BranchInfo describes a local or remote Git branch with tracking & merge status.
type BranchInfo struct {
	Name           string `json:"name"`
	FullName       string `json:"fullName"`
	IsCurrent      bool   `json:"isCurrent"`
	IsRemote       bool   `json:"isRemote"`
	Upstream       string `json:"upstream"`
	Ahead          int    `json:"ahead"`
	Behind         int    `json:"behind"`
	Gone           bool   `json:"gone"`
	MergedIntoHead bool   `json:"mergedIntoHead"`
	AheadOfHead    int    `json:"aheadOfHead"`
	Hash           string `json:"hash"`
	Subject        string `json:"subject"`
	// CommitTime is the tip commit's committer date as Unix seconds (0 if unknown).
	CommitTime int64 `json:"commitTime"`
}

// TagInfo represents a Git tag in the repository.
type TagInfo struct {
	Name    string `json:"name"`
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	RelDate string `json:"relDate"`
}

// DiffHunk is a structured hunk from a unified diff with a ready-to-apply patch.
type DiffHunk struct {
	Index    int      `json:"index"`
	Header   string   `json:"header"`
	OldStart int      `json:"oldStart"`
	OldCount int      `json:"oldCount"`
	NewStart int      `json:"newStart"`
	NewCount int      `json:"newCount"`
	Patch    string   `json:"patch"`
	Lines    []string `json:"lines"`
}

// FileDiff holds full before/after file content for side-by-side MergeView plus structured hunks.
type FileDiff struct {
	Path       string     `json:"path"`
	Staged     bool       `json:"staged"`
	Language   string     `json:"language"`
	IsBinary   bool       `json:"isBinary"`
	OldContent string     `json:"oldContent"`
	NewContent string     `json:"newContent"`
	OldLabel   string     `json:"oldLabel"`
	NewLabel   string     `json:"newLabel"`
	Hunks      []DiffHunk `json:"hunks"`
}

// CommitRef is a branch or tag decoration attached to a commit.
type CommitRef struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // "head" | "local" | "remote" | "tag"
}

// GraphEdge describes a rail segment connecting row i to row i+1 in the commit graph.
type GraphEdge struct {
	FromLane int    `json:"fromLane"`
	ToLane   int    `json:"toLane"`
	ColorIdx int    `json:"colorIdx"`
	Kind     string `json:"kind"` // "straight" | "merge" | "merge-in" | "branch"
}

// CommitEntry represents one row in the Git Log with computed SVG graph geometry.
type CommitEntry struct {
	Hash             string      `json:"hash"`
	ShortHash        string      `json:"shortHash"`
	Parents          []string    `json:"parents"`
	Author           string      `json:"author"`
	Email            string      `json:"email"`
	DateISO          string      `json:"dateISO"`
	RelDate          string      `json:"relDate"`
	Subject          string      `json:"subject"`
	Refs             []CommitRef `json:"refs"`
	Lane             int         `json:"lane"`
	ColorIdx         int         `json:"colorIdx"`
	IncomingColorIdx int         `json:"incomingColorIdx"`
	MaxLanes         int         `json:"maxLanes"`
	HasIncoming      bool        `json:"hasIncoming"`
	IsHead           bool        `json:"isHead"`
	OnHead           bool        `json:"onHead"`
	Unpushed         bool        `json:"unpushed"`
	Incoming         bool        `json:"incoming"`
	Edges            []GraphEdge `json:"edges"`
}

// CommitFileChange summarizes a single file touched by a commit.
type CommitFileChange struct {
	Path      string `json:"path"`
	OrigPath  string `json:"origPath"`
	Status    string `json:"status"` // M, A, D, R, C
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// CommitDetail holds full commit metadata and its changed files list.
type CommitDetail struct {
	Hash      string             `json:"hash"`
	ShortHash string             `json:"shortHash"`
	Parents   []string           `json:"parents"`
	Author    string             `json:"author"`
	Email     string             `json:"email"`
	DateISO   string             `json:"dateISO"`
	RelDate   string             `json:"relDate"`
	Subject   string             `json:"subject"`
	Body      string             `json:"body"`
	Refs      []CommitRef        `json:"refs"`
	Files     []CommitFileChange `json:"files"`
}

// StashEntry represents one entry in `git stash list`.
type StashEntry struct {
	Index int    `json:"index"`
	Ref   string `json:"ref"`
	// Hash is the stash commit; it never changes, so the UI caches the file list by it.
	Hash string `json:"hash"`
	// Message is the raw reflog subject, e.g. "On main: wip" or "WIP on main: 1a2b3c4 subject".
	Message string `json:"message"`
	// Branch is the branch the stash was made on ("" when Git did not record one).
	Branch string `json:"branch"`
	// Title is the user's stash message; "" when the stash was saved without one.
	Title string `json:"title"`
	// Base is the subject of the commit the stash was made on top of (unnamed stashes only).
	Base    string `json:"base"`
	RelDate string `json:"relDate"`
	DateISO string `json:"dateISO"`
}

// RemoteInfo describes a configured Git remote.
type RemoteInfo struct {
	Name     string `json:"name"`
	FetchURL string `json:"fetchUrl"`
	PushURL  string `json:"pushUrl"`
}

// ReflogEntry represents a single HEAD movement recorded by `git reflog`.
type ReflogEntry struct {
	Hash      string `json:"hash"`
	ShortHash string `json:"shortHash"`
	Selector  string `json:"selector"` // e.g. "HEAD@{0}"
	Action    string `json:"action"`   // e.g. "commit", "rebase", "reset", "checkout"
	Message   string `json:"message"`
	RelDate   string `json:"relDate"`
	DateISO   string `json:"dateISO"`
}

// BranchCompareResult summarizes differences between two Git refs (baseRef vs targetRef).
type BranchCompareResult struct {
	BaseRef    string             `json:"baseRef"`
	TargetRef  string             `json:"targetRef"`
	TargetOnly []CommitEntry      `json:"targetOnly"` // commits in TargetRef not in BaseRef
	BaseOnly   []CommitEntry      `json:"baseOnly"`   // commits in BaseRef not in TargetRef
	Files      []CommitFileChange `json:"files"`      // changed files from BaseRef to TargetRef
}

// WebURLs holds derived web hosting links (GitHub, GitLab, Bitbucket) for a repo/commit/branch.
type WebURLs struct {
	Provider  string `json:"provider"` // "github" | "gitlab" | "bitbucket" | ""
	RepoURL   string `json:"repoUrl"`
	CommitURL string `json:"commitUrl"`
	PRURL     string `json:"prUrl"`
}
