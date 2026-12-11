// Package httpclient implements Scarp's HTTP Client: it parses .http / .rest request files
// (the format popularised by JetBrains HTTP Client and VS Code REST Client) and executes the
// requests from the Go side, so they are not subject to WebView CORS rules.
package httpclient

import (
	"regexp"
	"strings"
)

// Header is one request or response header line.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Request is one request block of an .http file, before variable substitution.
type Request struct {
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	Method      string   `json:"method"`
	URL         string   `json:"url"`
	Headers     []Header `json:"headers"`
	Body        string   `json:"body"`
	BodyFile    string   `json:"bodyFile"`    // "< ./file.json" body include, relative to the .http file
	StartLine   int      `json:"startLine"`   // 1-based, first line of the block (separator excluded)
	RequestLine int      `json:"requestLine"` // 1-based line of "METHOD URL"
	EndLine     int      `json:"endLine"`     // 1-based, last line of the block
	NoRedirect  bool     `json:"noRedirect"`
}

// ParsedFile is the result of parsing an .http file.
type ParsedFile struct {
	Requests  []Request         `json:"requests"`
	Variables map[string]string `json:"variables"` // "@name = value" definitions, in file order (last wins)
}

var (
	separatorRe   = regexp.MustCompile(`^###`)
	fileVarRe     = regexp.MustCompile(`^@([A-Za-z_][\w.-]*)\s*=\s*(.*)$`)
	requestLineRe = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT)\s+(\S.*?)(?:\s+HTTP/[\d.]+)?\s*$`)
	bareURLRe     = regexp.MustCompile(`^(?:https?://|\{\{)\S*$`)
	headerRe      = regexp.MustCompile(`^([A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]+)\s*:\s*(.*)$`)
	nameTagRe     = regexp.MustCompile(`^(?:#|//)\s*@name\s+(\S+)`)
	noRedirectRe  = regexp.MustCompile(`^(?:#|//)\s*@no-redirect\b`)
)

func isComment(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//")
}

// Parse splits an .http file into request blocks. It never fails: malformed blocks without a
// request line are skipped, so the panel can show whatever is valid while the user types.
func Parse(content string) ParsedFile {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	out := ParsedFile{Requests: []Request{}, Variables: map[string]string{}}

	type block struct {
		start, end int // 0-based inclusive
		title      string
	}
	var blocks []block
	cur := block{start: 0}
	for i, line := range lines {
		if separatorRe.MatchString(line) {
			if i > cur.start || cur.title != "" {
				cur.end = i - 1
				blocks = append(blocks, cur)
			}
			cur = block{start: i + 1, title: strings.TrimSpace(strings.TrimLeft(line, "#"))}
			continue
		}
	}
	cur.end = len(lines) - 1
	blocks = append(blocks, cur)

	for _, b := range blocks {
		if b.start > b.end {
			continue
		}
		req := Request{Name: b.title, StartLine: b.start + 1, EndLine: b.end + 1}
		state := 0 // 0 = before request line, 1 = headers, 2 = body
		var body []string
		for i := b.start; i <= b.end; i++ {
			line := lines[i]
			trimmed := strings.TrimSpace(line)
			switch state {
			case 0:
				if trimmed == "" {
					continue
				}
				if m := nameTagRe.FindStringSubmatch(trimmed); m != nil {
					req.Name = m[1]
					continue
				}
				if noRedirectRe.MatchString(trimmed) {
					req.NoRedirect = true
					continue
				}
				if isComment(trimmed) {
					continue
				}
				if m := fileVarRe.FindStringSubmatch(trimmed); m != nil {
					out.Variables[m[1]] = strings.TrimSpace(m[2])
					continue
				}
				if m := requestLineRe.FindStringSubmatch(trimmed); m != nil {
					req.Method, req.URL = m[1], strings.TrimSpace(m[2])
				} else if bareURLRe.MatchString(trimmed) {
					req.Method, req.URL = "GET", trimmed
				} else {
					continue
				}
				req.RequestLine = i + 1
				state = 1
			case 1:
				// Indented continuation lines extend the URL ("  ?page=2", "  &limit=10").
				if len(req.Headers) == 0 && trimmed != "" && (line[0] == ' ' || line[0] == '\t') &&
					(strings.HasPrefix(trimmed, "?") || strings.HasPrefix(trimmed, "&") || strings.HasPrefix(trimmed, "/")) {
					req.URL += trimmed
					continue
				}
				if trimmed == "" {
					state = 2
					continue
				}
				if isComment(trimmed) {
					continue
				}
				if m := headerRe.FindStringSubmatch(trimmed); m != nil {
					req.Headers = append(req.Headers, Header{Name: m[1], Value: strings.TrimSpace(m[2])})
					continue
				}
				// Not a header: treat the rest as body (tolerates a missing blank line).
				state = 2
				body = append(body, line)
			case 2:
				body = append(body, line)
			}
		}
		if req.Method == "" {
			continue
		}
		// Drop response-handler scripts ("> {% ... %}" or "> handler.js") and output redirects
		// (">> file") which Scarp does not run, plus trailing blank lines.
		for len(body) > 0 {
			last := strings.TrimSpace(body[len(body)-1])
			if last == "" || strings.HasPrefix(last, ">") || strings.HasPrefix(last, "%}") {
				body = body[:len(body)-1]
				continue
			}
			break
		}
		if idx := indexOfHandler(body); idx >= 0 {
			body = body[:idx]
		}
		if len(body) == 1 && strings.HasPrefix(strings.TrimSpace(body[0]), "< ") {
			req.BodyFile = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body[0]), "<"))
		} else {
			req.Body = strings.Join(body, "\n")
		}
		req.Index = len(out.Requests)
		out.Requests = append(out.Requests, req)
	}
	return out
}

// indexOfHandler finds the first line that starts a "> {%" response handler block.
func indexOfHandler(body []string) int {
	for i, l := range body {
		if strings.HasPrefix(strings.TrimSpace(l), "> {%") {
			return i
		}
	}
	return -1
}
