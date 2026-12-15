package ci

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"scarp/internal/git"
	"scarp/internal/gitsafe"
)

// EventLog carries streamed log lines of a followed step (see FollowStepLog).
const EventLog = "ci:log"

// LogEvent is a batch of new lines of a followed step. Done ends the stream; Error says why when
// it ended badly.
type LogEvent struct {
	StreamID string    `json:"streamId"`
	Lines    []LogLine `json:"lines"`
	Done     bool      `json:"done"`
	Error    string    `json:"error"`
}

// ProjectCI tells which CI server builds a project, or why none was found.
type ProjectCI struct {
	Found     bool   `json:"found"`
	Provider  string `json:"provider"` // "woodpecker" or "github"
	ServerURL string `json:"serverUrl"`
	RepoID    int64  `json:"repoId"`
	FullName  string `json:"fullName"`
	WebURL    string `json:"webUrl"`
	// Reason is why nothing was found: no server added, no origin remote, no server builds it.
	Reason string `json:"reason"`
	// Login is the server's user of the token ("Mine" in the list compares authors with it).
	Login string `json:"login"`
}

type projectEntry struct {
	info ProjectCI
	at   time.Time
}

// Service is the CI tool window's backend.
type Service struct {
	store *serverStore
	http  *http.Client
	// remoteOf reads a project's origin URL; a variable so tests need no repository.
	remoteOf func(root string) string
	emit     func(LogEvent)
	// githubAPI is GitHub's API base ("" leaves GitHub Actions out, as tests do) and
	// githubToken the project's GitHub account token ("" asks anonymously).
	githubAPI   string
	githubToken func(root string) string

	mu       sync.Mutex
	projects map[string]projectEntry
	streams  map[string]context.CancelFunc
	ghLogins map[string]string // token → its GitHub login
}

// A found server is remembered a while; a miss is asked again sooner, since the user may have
// just added the server or activated the repository on it.
const (
	projectFoundTTL = 10 * time.Minute
	projectMissTTL  = 2 * time.Minute
)

// NewService returns the service with servers kept in the user's config folder and tokens in
// the OS keychain.
func NewService() *Service {
	path := ""
	if dir, err := os.UserConfigDir(); err == nil {
		path = filepath.Join(dir, "scarp", "ci-servers.json")
	}
	s := newService(newServerStore(path, osKeyring{}))
	s.githubAPI = githubAPI
	s.githubToken = git.CIGitHubToken
	return s
}

func newService(st *serverStore) *Service {
	return &Service{
		store:    st,
		http:     &http.Client{Timeout: 0}, // per-request timeouts; streams stay open
		remoteOf: originURL,
		emit: func(ev LogEvent) {
			if app := application.Get(); app != nil {
				app.Event.Emit(EventLog, ev)
			}
		},
		projects:    map[string]projectEntry{},
		streams:     map[string]context.CancelFunc{},
		ghLogins:    map[string]string{},
		githubToken: func(string) string { return "" },
	}
}

func originURL(root string) string {
	args := append(gitsafe.Args(root), "-C", root, "remote", "get-url", "origin")
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ListServers returns the saved Woodpecker servers.
func (s *Service) ListServers() []Server { return s.store.list() }

// SaveServer checks token against the server and saves both (the token in the keychain). It
// replaces the token of a server already saved.
func (s *Service) SaveServer(serverURL, token string) (Server, error) {
	base, err := normalizeServerURL(serverURL)
	if err != nil {
		return Server{}, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return Server{}, errors.New("paste a personal access token (Woodpecker → User settings → Personal access token)")
	}
	login, err := (&client{base: base, token: token, http: s.http}).user(context.Background())
	if err != nil {
		return Server{}, fmt.Errorf("%s: %w", base, err)
	}
	srv := Server{URL: base, Login: login, HasToken: true}
	if err := s.store.upsert(srv, token); err != nil {
		return Server{}, err
	}
	s.forgetProjects()
	return srv, nil
}

// RemoveServer forgets a server and deletes its token from the keychain.
func (s *Service) RemoveServer(serverURL string) error {
	base, err := normalizeServerURL(serverURL)
	if err != nil {
		return err
	}
	if err := s.store.remove(base); err != nil {
		return err
	}
	s.forgetProjects()
	return nil
}

func (s *Service) forgetProjects() {
	s.mu.Lock()
	s.projects = map[string]projectEntry{}
	s.mu.Unlock()
}

// Project finds the server that builds the project at root: the first saved server that knows
// its origin repository.
func (s *Service) Project(root string) (ProjectCI, error) {
	s.mu.Lock()
	if e, ok := s.projects[root]; ok {
		ttl := projectMissTTL
		if e.info.Found {
			ttl = projectFoundTTL
		}
		if time.Since(e.at) < ttl {
			s.mu.Unlock()
			return e.info, nil
		}
	}
	s.mu.Unlock()

	info, err := s.findProject(root)
	if err != nil {
		return ProjectCI{}, err
	}
	s.mu.Lock()
	s.projects[root] = projectEntry{info: info, at: time.Now()}
	s.mu.Unlock()
	return info, nil
}

// findProject asks the saved Woodpecker servers first, then GitHub Actions for a repository on
// GitHub.
func (s *Service) findProject(root string) (ProjectCI, error) {
	remote := s.remoteOf(root)
	full := repoFullName(remote)
	if full == "" {
		return ProjectCI{Reason: "no-remote"}, nil
	}
	p, wpErr := s.findWoodpecker(full)
	if p.Found {
		return p, nil
	}
	if s.githubAPI != "" && remoteHost(remote) == "github.com" {
		gp, err := s.findGitHub(root, full)
		if gp.Found {
			return gp, nil
		}
		if err != nil && wpErr == nil {
			wpErr = err
		}
	}
	if wpErr != nil {
		return ProjectCI{}, wpErr
	}
	if len(s.store.list()) == 0 && (s.githubAPI == "" || remoteHost(remote) != "github.com") {
		return ProjectCI{FullName: full, Reason: "no-server"}, nil
	}
	return ProjectCI{FullName: full, Reason: "not-built"}, nil
}

func (s *Service) findGitHub(root, full string) (ProjectCI, error) {
	c := s.githubClient(root, full)
	ok, err := c.hasWorkflows(context.Background())
	if err != nil || !ok {
		return ProjectCI{}, err
	}
	return ProjectCI{
		Found: true, Provider: "github", ServerURL: githubWeb, FullName: full,
		WebURL: githubWeb + "/" + full + "/actions", Login: s.githubLogin(c),
	}, nil
}

func (s *Service) githubClient(root, full string) *ghClient {
	return &ghClient{base: s.githubAPI, token: s.githubToken(root), http: s.http, repo: full}
}

// githubLogin is the user of the project's GitHub token ("Mine" in the list), asked once.
func (s *Service) githubLogin(c *ghClient) string {
	if c.token == "" {
		return ""
	}
	s.mu.Lock()
	login, ok := s.ghLogins[c.token]
	s.mu.Unlock()
	if ok {
		return login
	}
	login, err := c.user(context.Background())
	if err != nil {
		return ""
	}
	s.mu.Lock()
	s.ghLogins[c.token] = login
	s.mu.Unlock()
	return login
}

func (s *Service) findWoodpecker(full string) (ProjectCI, error) {
	servers := s.store.list()
	var firstErr error
	for _, srv := range servers {
		token := s.store.token(srv.URL)
		if token == "" {
			continue
		}
		id, err := (&client{base: srv.URL, token: token, http: s.http}).lookupRepo(context.Background(), full)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", srv.URL, err)
			}
			continue
		}
		if id != 0 {
			return ProjectCI{
				Found: true, Provider: "woodpecker", ServerURL: srv.URL, RepoID: id, FullName: full, Login: srv.Login,
				WebURL: fmt.Sprintf("%s/repos/%d", srv.URL, id),
			}, nil
		}
	}
	return ProjectCI{}, firstErr
}

// clientFor returns the found project and a client for its server; gh is set instead of c
// for a project built by GitHub Actions.
func (s *Service) clientFor(root string) (p ProjectCI, c *client, gh *ghClient, err error) {
	p, err = s.Project(root)
	if err != nil {
		return p, nil, nil, err
	}
	if !p.Found {
		return p, nil, nil, errors.New("no CI server builds this project")
	}
	if p.Provider == "github" {
		return p, nil, s.githubClient(root, p.FullName), nil
	}
	token := s.store.token(p.ServerURL)
	if token == "" {
		return p, nil, nil, errors.New("the token for " + p.ServerURL + " is missing from the keychain; add the server again in Settings")
	}
	return p, &client{base: p.ServerURL, token: token, http: s.http}, nil, nil
}

// Pipelines lists a page (30) of the project's pipelines, newest first, narrowed by filter.
func (s *Service) Pipelines(root string, filter PipelineFilter, page int) ([]Pipeline, error) {
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return nil, err
	}
	if gh != nil {
		return gh.runs(context.Background(), filter, page)
	}
	list, err := c.pipelines(context.Background(), p.RepoID, filter, page)
	if err != nil {
		return nil, err
	}
	out := make([]Pipeline, 0, len(list))
	for _, pl := range list {
		out = append(out, pl.toPipeline(p.WebURL))
	}
	return out, nil
}

// Pipeline returns one pipeline with its workflows and steps.
func (s *Service) Pipeline(root string, number int64) (*Pipeline, error) {
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return nil, err
	}
	if gh != nil {
		return gh.run(context.Background(), number)
	}
	pl, err := c.pipeline(context.Background(), p.RepoID, number)
	if err != nil {
		return nil, err
	}
	out := pl.toPipeline(p.WebURL)
	return &out, nil
}

// StepLog returns the whole log of a step as it is now.
func (s *Service) StepLog(root string, number, stepID int64) ([]LogLine, error) {
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return nil, err
	}
	if gh != nil {
		return gh.stepLog(context.Background(), stepID)
	}
	return c.stepLog(context.Background(), p.RepoID, number, stepID)
}

// FollowStepLog streams the log of a running step: EventLog events with the stream id carry
// new lines (the server sends the lines so far first) until the step ends or StopFollow.
func (s *Service) FollowStepLog(root string, number, stepID int64) (string, error) {
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return "", err
	}
	if gh != nil {
		return "", errGitHubLogPending
	}
	idb := make([]byte, 8)
	_, _ = rand.Read(idb)
	id := hex.EncodeToString(idb)
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.streams[id] = cancel
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.streams, id)
			s.mu.Unlock()
			cancel()
		}()
		err := followLog(ctx, c, fmt.Sprintf("/stream/logs/%d/%d/%d", p.RepoID, number, stepID), func(lines []LogLine) {
			s.emit(LogEvent{StreamID: id, Lines: lines})
		})
		ev := LogEvent{StreamID: id, Lines: []LogLine{}, Done: true}
		if err != nil && ctx.Err() == nil {
			ev.Error = err.Error()
		}
		if ctx.Err() == nil {
			s.emit(ev)
		}
	}()
	return id, nil
}

// StopFollow ends a stream started by FollowStepLog.
func (s *Service) StopFollow(streamID string) {
	s.mu.Lock()
	cancel := s.streams[streamID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// logBatchInterval groups streamed lines: a fast build prints thousands of lines a second, and
// one event per line would keep the frontend redrawing.
const logBatchInterval = 100 * time.Millisecond

// followLog reads the server-sent events of a log stream and hands the lines on in batches. It
// returns nil when the server ends the stream (the step finished).
func followLog(ctx context.Context, c *client, path string, deliver func([]LogLine)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &apiError{Status: resp.StatusCode}
	}

	lines := make(chan LogLine, 1024)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			data, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
			if !ok {
				continue
			}
			data = bytes.TrimSpace(data)
			if string(data) == "eof" { // Woodpecker's end of the step's log
				return
			}
			if len(data) == 0 || data[0] != '{' {
				continue
			}
			var e wpLogEntry
			if json.Unmarshal(data, &e) != nil {
				continue
			}
			select {
			case lines <- e.line():
			case <-ctx.Done():
				return
			}
		}
		if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
			readErr <- err
		}
	}()

	tick := time.NewTicker(logBatchInterval)
	defer tick.Stop()
	var batch []LogLine
	flush := func() {
		if len(batch) > 0 {
			deliver(batch)
			batch = nil
		}
	}
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				flush()
				select {
				case err := <-readErr:
					return err
				default:
					return nil
				}
			}
			batch = append(batch, l)
		case <-tick.C:
			flush()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
