package httpclient

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"scarp/internal/runconfig"
)

const (
	defaultTimeout   = 60 * time.Second
	maxTimeout       = 10 * time.Minute
	maxResponseBytes = 8 << 20 // bodies beyond this are truncated in the viewer
	maxBodyFileBytes = 32 << 20
	maxRedirects     = 10
	envFileName      = "http-client.env.json"
	privateEnvName   = "http-client.private.env.json"
)

// ExecuteOptions identifies the request to send.
type ExecuteOptions struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	FilePath      string `json:"filePath"` // absolute path of the .http file (used for env/body files)
	Content       string `json:"content"`  // current editor content (may be unsaved)
	Index         int    `json:"index"`    // request index from Parse
	Env           string `json:"env"`      // environment name ("" = none)
	TimeoutSec    int    `json:"timeoutSec"`
}

// SentRequest is the request after variable substitution, for display and "copy as cURL".
type SentRequest struct {
	Method  string   `json:"method"`
	URL     string   `json:"url"`
	Headers []Header `json:"headers"`
	Body    string   `json:"body"`
}

// Response is what the HTTP Client panel shows.
type Response struct {
	Request      SentRequest `json:"request"`
	Status       int         `json:"status"`
	StatusText   string      `json:"statusText"`
	Proto        string      `json:"proto"`
	Headers      []Header    `json:"headers"`
	ContentType  string      `json:"contentType"`
	Body         string      `json:"body"`
	BodyEncoding string      `json:"bodyEncoding"` // "text" | "base64" | "none"
	Size         int64       `json:"size"`
	Truncated    bool        `json:"truncated"`
	DurationMs   int64       `json:"durationMs"`
	Redirects    []string    `json:"redirects"`
}

// Service is exposed to the frontend as HttpClientService.
type Service struct {
	mu       sync.Mutex
	inflight map[string]context.CancelFunc
	client   *http.Client // nil = build per request (tests may inject one)
}

// NewService creates the HTTP Client service.
func NewService() *Service {
	return &Service{inflight: map[string]context.CancelFunc{}}
}

// ParseRequests parses .http content for the request list in the panel.
func (s *Service) ParseRequests(content string) ParsedFile {
	return Parse(content)
}

// ListEnvironments returns the environment names defined in http-client(.private).env.json
// next to the .http file or in a parent directory up to the workspace root.
func (s *Service) ListEnvironments(workspaceRoot, filePath string) []string {
	envs, _ := loadEnvironments(workspaceRoot, filePath)
	names := make([]string, 0, len(envs))
	for name := range envs {
		if name != "$shared" {
			names = append(names, name)
		}
	}
	sortStrings(names)
	return names
}

// Cancel aborts an in-flight request started with Execute.
func (s *Service) Cancel(requestID string) {
	s.mu.Lock()
	cancel := s.inflight[requestID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Execute sends request opts.Index of the file. requestID lets the UI cancel it.
func (s *Service) Execute(requestID string, opts ExecuteOptions) (*Response, error) {
	parsed := Parse(opts.Content)
	if opts.Index < 0 || opts.Index >= len(parsed.Requests) {
		return nil, fmt.Errorf("request #%d not found in file", opts.Index+1)
	}
	req := parsed.Requests[opts.Index]

	local := isLocalPath(opts.WorkspaceRoot) && isLocalPath(opts.FilePath) && opts.FilePath != ""
	r := &resolver{fileVars: parsed.Variables, envVars: map[string]string{}, dotenv: map[string]string{}, now: time.Now}
	if local {
		envs, err := loadEnvironments(opts.WorkspaceRoot, opts.FilePath)
		if err != nil {
			return nil, err
		}
		for k, v := range envs["$shared"] {
			r.envVars[k] = v
		}
		if opts.Env != "" {
			env, ok := envs[opts.Env]
			if !ok {
				return nil, fmt.Errorf("environment %q is not defined in %s", opts.Env, envFileName)
			}
			for k, v := range env {
				r.envVars[k] = v
			}
		}
		if opts.WorkspaceRoot != "" {
			if m, err := runconfig.ParseEnvFile(filepath.Join(opts.WorkspaceRoot, ".env")); err == nil {
				r.dotenv = m
			}
		}
	}

	sent, body, err := s.buildRequest(req, r, opts, local)
	if err != nil {
		return nil, err
	}

	timeout := defaultTimeout
	if opts.TimeoutSec > 0 {
		timeout = min(time.Duration(opts.TimeoutSec)*time.Second, maxTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if requestID != "" {
		s.mu.Lock()
		s.inflight[requestID] = cancel
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.inflight, requestID)
			s.mu.Unlock()
		}()
	}

	httpReq, err := http.NewRequestWithContext(ctx, sent.Method, sent.URL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("invalid request: %w", err)
	}
	for _, h := range sent.Headers {
		if strings.EqualFold(h.Name, "Host") {
			httpReq.Host = h.Value
			continue
		}
		httpReq.Header.Add(h.Name, h.Value)
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "Scarp-HTTP-Client/1.0")
	}

	var redirects []string
	client := s.client
	if client == nil {
		client = &http.Client{Transport: http.DefaultTransport}
	}
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if req.NoRedirect {
			return http.ErrUseLastResponse
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		redirects = append(redirects, next.URL.String())
		return nil
	}

	start := time.Now()
	resp, err := c.Do(httpReq)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, errors.New("request cancelled")
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("request timed out after %s", timeout)
		}
		return nil, err
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	duration := time.Since(start)
	if readErr != nil && len(data) == 0 {
		return nil, fmt.Errorf("reading response: %w", readErr)
	}

	out := &Response{
		Request:     sent,
		Status:      resp.StatusCode,
		StatusText:  strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode))),
		Proto:       resp.Proto,
		ContentType: resp.Header.Get("Content-Type"),
		Size:        int64(len(data)),
		DurationMs:  duration.Milliseconds(),
		Redirects:   redirects,
		Headers:     []Header{},
	}
	if out.Redirects == nil {
		out.Redirects = []string{}
	}
	if len(data) > maxResponseBytes {
		data = data[:maxResponseBytes]
		out.Truncated = true
		out.Size = maxResponseBytes
	}
	if resp.ContentLength > out.Size {
		out.Size = resp.ContentLength
	}
	for name, values := range resp.Header {
		for _, v := range values {
			out.Headers = append(out.Headers, Header{Name: name, Value: v})
		}
	}
	sortHeaders(out.Headers)
	switch {
	case len(data) == 0:
		out.BodyEncoding = "none"
	case isTextual(out.ContentType, data):
		out.BodyEncoding = "text"
		out.Body = string(data)
	default:
		out.BodyEncoding = "base64"
		out.Body = base64.StdEncoding.EncodeToString(data)
	}
	return out, nil
}

func (s *Service) buildRequest(req Request, r *resolver, opts ExecuteOptions, local bool) (SentRequest, []byte, error) {
	sent := SentRequest{Method: req.Method, Headers: []Header{}}
	u, err := r.resolve(req.URL)
	if err != nil {
		return sent, nil, err
	}
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	parsedURL, err := url.Parse(u)
	if err != nil || parsedURL.Host == "" {
		return sent, nil, fmt.Errorf("invalid URL %q", u)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return sent, nil, fmt.Errorf("unsupported URL scheme %q (only http and https)", parsedURL.Scheme)
	}
	sent.URL = parsedURL.String()
	for _, h := range req.Headers {
		v, err := r.resolve(h.Value)
		if err != nil {
			return sent, nil, err
		}
		sent.Headers = append(sent.Headers, Header{Name: h.Name, Value: v})
	}

	var body []byte
	switch {
	case req.BodyFile != "":
		if !local {
			return sent, nil, errors.New("body files (< path) are only supported in local projects")
		}
		p, err := resolveBodyFile(opts.WorkspaceRoot, opts.FilePath, req.BodyFile)
		if err != nil {
			return sent, nil, err
		}
		st, err := os.Stat(p)
		if err != nil {
			return sent, nil, err
		}
		if st.Size() > maxBodyFileBytes {
			return sent, nil, fmt.Errorf("body file %s is larger than %d MB", req.BodyFile, maxBodyFileBytes>>20)
		}
		body, err = os.ReadFile(p)
		if err != nil {
			return sent, nil, err
		}
		sent.Body = fmt.Sprintf("< %s (%d bytes)", req.BodyFile, len(body))
	case req.Body != "":
		b, err := r.resolve(req.Body)
		if err != nil {
			return sent, nil, err
		}
		body = []byte(b)
		sent.Body = b
	}
	return sent, body, nil
}

func resolveBodyFile(workspaceRoot, filePath, rel string) (string, error) {
	p := rel
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(filePath), filepath.FromSlash(rel))
	}
	p = filepath.Clean(p)
	if workspaceRoot != "" {
		r, err := filepath.Rel(filepath.Clean(workspaceRoot), p)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("body file %s is outside the project", rel)
		}
	}
	return p, nil
}

func isLocalPath(p string) bool { return !strings.Contains(p, "://") }

// loadEnvironments finds the nearest http-client.env.json (walking up from the .http file to the
// workspace root) and merges http-client.private.env.json from the same directory over it.
func loadEnvironments(workspaceRoot, filePath string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	if filePath == "" || !isLocalPath(filePath) {
		return out, nil
	}
	root := filepath.Clean(workspaceRoot)
	dir := filepath.Dir(filepath.Clean(filePath))
	for {
		pub := filepath.Join(dir, envFileName)
		priv := filepath.Join(dir, privateEnvName)
		_, errPub := os.Stat(pub)
		_, errPriv := os.Stat(priv)
		if errPub == nil || errPriv == nil {
			for _, p := range []string{pub, priv} {
				if err := mergeEnvFile(out, p); err != nil {
					return out, err
				}
			}
			return out, nil
		}
		if dir == root || workspaceRoot == "" {
			return out, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return out, nil
		}
		if r, err := filepath.Rel(root, parent); err != nil || strings.HasPrefix(r, "..") {
			return out, nil
		}
		dir = parent
	}
}

func mergeEnvFile(into map[string]map[string]string, path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var raw map[string]map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	for env, vars := range raw {
		if into[env] == nil {
			into[env] = map[string]string{}
		}
		for k, v := range vars {
			switch t := v.(type) {
			case string:
				into[env][k] = t
			case nil:
				into[env][k] = ""
			default:
				b, _ := json.Marshal(t)
				into[env][k] = string(b)
			}
		}
	}
	return nil
}

func isTextual(contentType string, data []byte) bool {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch {
	case strings.HasPrefix(mt, "text/"),
		strings.Contains(mt, "json"),
		strings.Contains(mt, "xml"),
		strings.Contains(mt, "javascript"),
		strings.Contains(mt, "yaml"),
		strings.Contains(mt, "graphql"),
		mt == "application/x-www-form-urlencoded":
		return true
	case strings.HasPrefix(mt, "image/"), strings.HasPrefix(mt, "audio/"), strings.HasPrefix(mt, "video/"),
		mt == "application/octet-stream", mt == "application/pdf", mt == "application/zip":
		return false
	}
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}
