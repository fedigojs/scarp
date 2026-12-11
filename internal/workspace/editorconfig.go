package workspace

import (
	"bufio"
	"os"

	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// EditorConfig holds the .editorconfig properties that apply to one file
// (https://spec.editorconfig.org). Empty / zero fields mean "not specified".
type EditorConfig struct {
	IndentStyle            string `json:"indentStyle"` // "space" | "tab"
	IndentSize             int    `json:"indentSize"`
	TabWidth               int    `json:"tabWidth"`
	EndOfLine              string `json:"endOfLine"` // "lf" | "crlf" | "cr"
	Charset                string `json:"charset"`
	TrimTrailingWhitespace *bool  `json:"trimTrailingWhitespace"`
	InsertFinalNewline     *bool  `json:"insertFinalNewline"`
	MaxLineLength          int    `json:"maxLineLength"`
	Found                  bool   `json:"found"` // at least one .editorconfig section matched
}

type ecSection struct {
	glob  string
	props map[string]string
}

type ecFile struct {
	root     bool
	sections []ecSection
}

func parseEditorConfigFile(p string) (*ecFile, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := &ecFile{}
	var cur *ecSection
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			out.sections = append(out.sections, ecSection{glob: line[1 : len(line)-1], props: map[string]string{}})
			cur = &out.sections[len(out.sections)-1]
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if cur == nil {
			if k == "root" && strings.EqualFold(v, "true") {
				out.root = true
			}
			continue
		}
		cur.props[k] = strings.ToLower(v)
	}
	return out, sc.Err()
}

// editorConfigGlobToRegexp translates an EditorConfig section glob for a file located
// relative to the directory of the .editorconfig file.
func editorConfigGlobToRegexp(glob string) (*regexp.Regexp, error) {
	// A glob without "/" matches the file name in any directory.
	if !strings.Contains(glob, "/") {
		glob = "**/" + glob
	} else {
		glob = strings.TrimPrefix(glob, "/")
	}
	var b strings.Builder
	b.WriteString("^")
	braceDepth := 0
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(glob[i:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := glob[i+1 : i+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += end
		case '{':
			// {num1..num2}
			end := strings.IndexByte(glob[i:], '}')
			if end > 0 {
				inner := glob[i+1 : i+end]
				if lo, hi, ok := strings.Cut(inner, ".."); ok {
					a, e1 := strconv.Atoi(lo)
					z, e2 := strconv.Atoi(hi)
					if e1 == nil && e2 == nil && a <= z && z-a <= 1000 {
						alts := make([]string, 0, z-a+1)
						for n := a; n <= z; n++ {
							alts = append(alts, strconv.Itoa(n))
						}
						b.WriteString("(?:" + strings.Join(alts, "|") + ")")
						i += end
						continue
					}
				}
				if !strings.Contains(inner, ",") {
					b.WriteString(regexp.QuoteMeta("{" + inner + "}"))
					i += end
					continue
				}
			}
			braceDepth++
			b.WriteString("(?:")
		case '}':
			if braceDepth > 0 {
				braceDepth--
				b.WriteString(")")
			} else {
				b.WriteString(`\}`)
			}
		case ',':
			if braceDepth > 0 {
				b.WriteString("|")
			} else {
				b.WriteString(",")
			}
		case '\\':
			if i+1 < len(glob) {
				i++
				b.WriteString(regexp.QuoteMeta(string(glob[i])))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	for ; braceDepth > 0; braceDepth-- {
		b.WriteString(")")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// ResolveEditorConfig returns the .editorconfig settings for filePath, reading .editorconfig
// files from the file's directory up to the workspace root (or the first `root = true`).
func (s *Service) ResolveEditorConfig(workspaceRoot string, filePath string) (*EditorConfig, error) {
	result := &EditorConfig{}
	if strings.TrimSpace(filePath) == "" || strings.Contains(workspaceRoot, "://") || strings.Contains(filePath, "://") {
		return result, nil
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return result, nil
	}
	stopAt := ""
	if workspaceRoot != "" {
		if r, err := filepath.Abs(workspaceRoot); err == nil {
			stopAt = r
		}
	}

	// Collect files from the nearest directory upward; apply from the top down so closer
	// files override.
	var files []struct {
		dir string
		f   *ecFile
	}
	dir := filepath.Dir(abs)
	for {
		if f, err := parseEditorConfigFile(filepath.Join(dir, ".editorconfig")); err == nil {
			files = append(files, struct {
				dir string
				f   *ecFile
			}{dir, f})
			if f.root {
				break
			}
		}
		if dir == stopAt {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	props := map[string]string{}
	for i := len(files) - 1; i >= 0; i-- {
		rel, err := filepath.Rel(files[i].dir, abs)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		for _, sec := range files[i].f.sections {
			re, err := editorConfigGlobToRegexp(sec.glob)
			if err != nil || !re.MatchString(rel) {
				continue
			}
			result.Found = true
			for k, v := range sec.props {
				props[k] = v
			}
		}
	}
	applyEditorConfigProps(result, props)
	return result, nil
}

func applyEditorConfigProps(r *EditorConfig, p map[string]string) {
	if v := p["indent_style"]; v == "space" || v == "tab" {
		r.IndentStyle = v
	}
	if n, err := strconv.Atoi(p["tab_width"]); err == nil && n > 0 && n <= 16 {
		r.TabWidth = n
	}
	switch v := p["indent_size"]; {
	case v == "tab":
		r.IndentSize = r.TabWidth
	default:
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 16 {
			r.IndentSize = n
		}
	}
	if r.TabWidth == 0 && r.IndentSize > 0 {
		r.TabWidth = r.IndentSize
	}
	if r.IndentSize == 0 && r.IndentStyle == "tab" && r.TabWidth > 0 {
		r.IndentSize = r.TabWidth
	}
	if v := p["end_of_line"]; v == "lf" || v == "crlf" || v == "cr" {
		r.EndOfLine = v
	}
	if v := p["charset"]; v != "" && v != "unset" {
		r.Charset = v
	}
	if v, ok := p["trim_trailing_whitespace"]; ok && (v == "true" || v == "false") {
		b := v == "true"
		r.TrimTrailingWhitespace = &b
	}
	if v, ok := p["insert_final_newline"]; ok && (v == "true" || v == "false") {
		b := v == "true"
		r.InsertFinalNewline = &b
	}
	if n, err := strconv.Atoi(p["max_line_length"]); err == nil && n > 0 {
		r.MaxLineLength = n
	}
}
