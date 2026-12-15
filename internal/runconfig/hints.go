package runconfig

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Hint explains a failed run in plain words and suggests what to do next.
type Hint struct {
	Message string `json:"message"`
	// Action is what the hint's button does: "convert-python" (open the configuration
	// converted to a Python one), "edit" (open the configuration), "port-in-use" (show who
	// holds Port and offer to stop it), or "" (no button).
	Action string `json:"action"`
	// Port is the busy port of a "port-in-use" hint.
	Port int `json:"port,omitempty"`
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

type hintRule struct {
	re *regexp.Regexp
	// hint gets the match, the configuration and the whole (escape-free) output.
	hint func(m []string, c RunConfig, text string) *Hint
}

var hintRules = []hintRule{
	{
		// uv refuses projects whose pyproject.toml only holds tool settings.
		regexp.MustCompile("No `project` table found in"),
		func(_ []string, c RunConfig, _ string) *Hint {
			if c.isPython() {
				return nil
			}
			return &Hint{
				Message: "uv can't run this project: its pyproject.toml has no [project] table. " +
					"Run it as a Python configuration with the project's virtualenv instead.",
				Action: "convert-python",
			}
		},
	},
	{
		regexp.MustCompile(`ModuleNotFoundError: No module named '([^']+)'`),
		func(m []string, c RunConfig, _ string) *Hint {
			msg := "Python could not import '" + m[1] + "'. "
			if c.isPython() {
				msg += "Check that the configuration's interpreter is the project's virtualenv and that its packages are installed."
				return &Hint{Message: msg, Action: "edit"}
			}
			return &Hint{
				Message: msg + "The command probably runs a Python without the project's packages. " +
					"A Python configuration uses the project's virtualenv automatically.",
				Action: "convert-python",
			}
		},
	},
	{
		regexp.MustCompile(`can't open file '([^']+)': \[Errno 2\]`),
		func(m []string, _ RunConfig, _ string) *Hint {
			return &Hint{Message: "Python could not find " + m[1] + ". Check the script and the working directory.", Action: "edit"}
		},
	},
	{
		regexp.MustCompile(`(?:command not found: (\S+))|(?:(?:^|\s)([^\s:]+): command not found)`),
		func(m []string, _ RunConfig, _ string) *Hint {
			name := strings.Trim(m[1]+m[2], "\"'")
			return &Hint{Message: "'" + name + "' is not installed or not on PATH in your login shell.", Action: "edit"}
		},
	},
	{
		regexp.MustCompile(`(?i)(?:That port is already in use|Address already in use|EADDRINUSE|port is already allocated|Port \d+ (?:is|was) (?:already )?in use)`),
		func(_ []string, _ RunConfig, text string) *Hint { return portInUseHint(text) },
	},
}

// portInUseHint explains an "address already in use" failure, naming the port when the
// output tells it.
func portInUseHint(text string) *Hint {
	port := BusyPort(text)
	if port == 0 {
		return &Hint{Message: "The port is already in use. Another copy of the app may still be running; stop it or use a different port."}
	}
	return &Hint{
		Message: fmt.Sprintf("Port %d is already in use. Another copy of the app may still be running; stop it or use a different port.", port),
		Action:  "port-in-use",
		Port:    port,
	}
}

// busyPortPatterns find the port in the "address in use" errors of common runtimes; the
// first group is the port.
var busyPortPatterns = []*regexp.Regexp{
	// Go: listen tcp :8080: bind: address already in use / listen tcp [::1]:8080: bind: ...
	regexp.MustCompile(`(?i)listen tcp[46]? [^\s]*?:(\d{1,5}): bind: address already in use`),
	// Node: Error: listen EADDRINUSE: address already in use :::3000 / 127.0.0.1:3000
	regexp.MustCompile(`(?i)EADDRINUSE:? address already in use (?:\S*:)?(\d{1,5})\b`),
	// Docker: Bind for 0.0.0.0:8080 failed: port is already allocated
	regexp.MustCompile(`(?i)Bind for [^\s]*:(\d{1,5}) failed: port is already allocated`),
	// Docker Desktop: ports are not available: exposing port TCP 0.0.0.0:5432 -> ...
	// and: failed to bind host port for 0.0.0.0:5432:172.17.0.2:5432/tcp: address already in use
	regexp.MustCompile(`(?i)(?:exposing port TCP|bind host port for) [^\s]*?:(\d{1,5})\b`),
	// Python (uvicorn, asyncio): error while attempting to bind on address ('127.0.0.1', 8000)
	regexp.MustCompile(`(?i)bind on address \('[^']*', (\d{1,5})\)`),
	// Werkzeug/Flask, Spring Boot, Vite: Port 5000 is in use / Port 8080 was already in use
	regexp.MustCompile(`(?i)\bPort (\d{1,5}) (?:is|was) (?:already )?in use`),
	// Ruby (Puma): Address already in use - bind(2) for "0.0.0.0" port 3000
	regexp.MustCompile(`(?i)bind\(2\) for "[^"]*" port (\d{1,5})`),
}

// BusyPort returns the port an "address already in use" error names (the last one in the
// text: the error that stopped the run), or 0 when no known message names one.
func BusyPort(text string) int {
	text = ansiEscape.ReplaceAllString(text, "")
	best, bestAt := 0, -1
	for _, re := range busyPortPatterns {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if m[0] < bestAt {
				continue
			}
			p, err := strconv.Atoi(text[m[2]:m[3]])
			if err != nil || p <= 0 || p > 65535 {
				continue
			}
			best, bestAt = p, m[0]
		}
	}
	return best
}

// Explain returns a hint for the output tail of a failed run of c, or nil when the failure is
// not one Scarp recognizes. Later lines win: the last recognized error is usually the cause.
func Explain(c RunConfig, output string) *Hint {
	text := ansiEscape.ReplaceAllString(output, "")
	best, bestAt := (*Hint)(nil), -1
	for _, r := range hintRules {
		locs := r.re.FindAllStringSubmatchIndex(text, -1)
		if len(locs) == 0 {
			continue
		}
		loc := locs[len(locs)-1]
		if loc[0] < bestAt {
			continue
		}
		m := make([]string, len(loc)/2)
		for i := range m {
			if loc[2*i] >= 0 {
				m[i] = text[loc[2*i]:loc[2*i+1]]
			}
		}
		if h := r.hint(m, c, text); h != nil {
			best, bestAt = h, loc[0]
		}
	}
	return best
}
