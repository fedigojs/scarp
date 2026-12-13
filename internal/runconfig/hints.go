package runconfig

import (
	"regexp"
	"strings"
)

// Hint explains a failed run in plain words and suggests what to do next.
type Hint struct {
	Message string `json:"message"`
	// Action is what the hint's button does: "convert-python" (open the configuration
	// converted to a Python one), "edit" (open the configuration), or "" (no button).
	Action string `json:"action"`
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

type hintRule struct {
	re   *regexp.Regexp
	hint func(m []string, c RunConfig) *Hint
}

var hintRules = []hintRule{
	{
		// uv refuses projects whose pyproject.toml only holds tool settings.
		regexp.MustCompile("No `project` table found in"),
		func(_ []string, c RunConfig) *Hint {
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
		func(m []string, c RunConfig) *Hint {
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
		func(m []string, _ RunConfig) *Hint {
			return &Hint{Message: "Python could not find " + m[1] + ". Check the script and the working directory.", Action: "edit"}
		},
	},
	{
		regexp.MustCompile(`(?:command not found: (\S+))|(?:(?:^|\s)([^\s:]+): command not found)`),
		func(m []string, _ RunConfig) *Hint {
			name := strings.Trim(m[1]+m[2], "\"'")
			return &Hint{Message: "'" + name + "' is not installed or not on PATH in your login shell.", Action: "edit"}
		},
	},
	{
		regexp.MustCompile(`(?i)(?:That port is already in use|Address already in use|EADDRINUSE)`),
		func(_ []string, _ RunConfig) *Hint {
			return &Hint{Message: "The port is already in use. Another copy of the app may still be running; stop it or use a different port."}
		},
	},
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
		if h := r.hint(m, c); h != nil {
			best, bestAt = h, loc[0]
		}
	}
	return best
}
