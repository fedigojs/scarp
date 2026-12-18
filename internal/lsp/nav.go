package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ReferenceLocation describes a single usage returned by LSP Find Usages (`textDocument/references`).
type ReferenceLocation struct {
	FilePath string `json:"filePath"`
	RelPath  string `json:"relPath"`
	Line     int    `json:"line"` // 1-based
	Col      int    `json:"col"`  // 1-based
	Preview  string `json:"preview"`
}

// DocumentSymbolEntry describes an outline item (function, method, class, type) for Cmd+F12 File Structure.
type DocumentSymbolEntry struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // "function" | "method" | "class" | "type" | "const"
	Detail string `json:"detail"` // optional signature / parent
	Line   int    `json:"line"`   // 1-based
	Col    int    `json:"col"`    // 1-based
}

// RenameResult summarizes a workspace-wide LSP symbol rename.
type RenameResult struct {
	FilesChanged []string `json:"filesChanged"`
	EditsCount   int      `json:"editsCount"`
}

// FindReferences queries `textDocument/references` on the running LSP server for the symbol at (line0, char0),
// falling back to fast workspace-wide word search when LSP is unavailable or returns nothing.
func (s *Service) FindReferences(workspaceRoot string, language string, filePath string, line0 int, char0 int) ([]ReferenceLocation, error) {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		raw, err := cl.call(ctx, "textDocument/references", map[string]any{
			"textDocument": map[string]any{"uri": pathToURI(filePath)},
			"position":     map[string]any{"line": line0, "character": char0},
			"context":      map[string]any{"includeDeclaration": true},
		})
		cancel()
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			var locs []struct {
				URI   string `json:"uri"`
				Range struct {
					Start struct {
						Line      int `json:"line"`
						Character int `json:"character"`
					} `json:"start"`
				} `json:"range"`
			}
			if json.Unmarshal(raw, &locs) == nil && len(locs) > 0 {
				lineCache := make(map[string][]string)
				readLine := func(fp string, ln1 int) string {
					lines, ok := lineCache[fp]
					if !ok {
						if rawBytes, rErr := os.ReadFile(fp); rErr == nil {
							lines = strings.Split(string(rawBytes), "\n")
						}
						lineCache[fp] = lines
					}
					if ln1 >= 1 && ln1 <= len(lines) {
						return strings.TrimSpace(lines[ln1-1])
					}
					return ""
				}

				result := make([]ReferenceLocation, 0, len(locs))
				for _, l := range locs {
					fp := uriToPathInWorkspace(workspaceRoot, l.URI)
					rel := fp
					if r, rErr := filepath.Rel(workspaceRoot, fp); rErr == nil {
						rel = filepath.ToSlash(r)
					}
					ln := l.Range.Start.Line + 1
					result = append(result, ReferenceLocation{
						FilePath: fp,
						RelPath:  rel,
						Line:     ln,
						Col:      l.Range.Start.Character + 1,
						Preview:  readLine(fp, ln),
					})
				}
				return result, nil
			}
		}
	}

	symbol, _ := extractSymbolAt(filePath, line0, char0)
	if symbol == "" || len(symbol) < 2 || navKeywords[symbol] {
		return []ReferenceLocation{}, nil
	}
	return searchWorkspaceUsages(workspaceRoot, filePath, language, symbol, 150), nil
}

// RenameSymbol executes `textDocument/rename` on the active LSP server and applies the resulting WorkspaceEdit to disk.
func (s *Service) RenameSymbol(workspaceRoot string, language string, filePath string, line0 int, char0 int, newName string) (*RenameResult, error) {
	clean := strings.TrimSpace(newName)
	if clean == "" {
		return nil, errors.New("new symbol name cannot be empty")
	}
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return nil, errors.New("no LSP server running for " + language)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	raw, err := cl.call(ctx, "textDocument/rename", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(filePath)},
		"position":     map[string]any{"line": line0, "character": char0},
		"newName":      clean,
	})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, errors.New("server returned no rename edits")
	}

	type textEdit struct {
		Range struct {
			Start struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"start"`
			End struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"end"`
		} `json:"range"`
		NewText string `json:"newText"`
	}

	var editPayload struct {
		Changes         map[string][]textEdit `json:"changes"`
		DocumentChanges []struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Edits []textEdit `json:"edits"`
		} `json:"documentChanges"`
	}
	if err := json.Unmarshal(raw, &editPayload); err != nil {
		return nil, err
	}

	editsByPath := make(map[string][]textEdit)
	for uri, edits := range editPayload.Changes {
		fp := uriToPathInWorkspace(workspaceRoot, uri)
		editsByPath[fp] = append(editsByPath[fp], edits...)
	}
	for _, dc := range editPayload.DocumentChanges {
		if dc.TextDocument.URI != "" && len(dc.Edits) > 0 {
			fp := uriToPathInWorkspace(workspaceRoot, dc.TextDocument.URI)
			editsByPath[fp] = append(editsByPath[fp], dc.Edits...)
		}
	}

	if len(editsByPath) == 0 {
		return nil, errors.New("no occurrences renamed")
	}

	res := &RenameResult{FilesChanged: []string{}}
	for fp, edits := range editsByPath {
		data, err := os.ReadFile(fp)
		if err != nil {
			return nil, err
		}
		content := string(data)
		lineStarts := computeLineStarts(content)

		type spanEdit struct {
			from    int
			to      int
			newText string
		}
		spans := make([]spanEdit, 0, len(edits))
		for _, e := range edits {
			from := posToOffset(content, lineStarts, e.Range.Start.Line, e.Range.Start.Character)
			to := posToOffset(content, lineStarts, e.Range.End.Line, e.Range.End.Character)
			if from > to {
				from, to = to, from
			}
			spans = append(spans, spanEdit{from: from, to: to, newText: e.NewText})
		}
		// Apply from bottom to top so earlier byte offsets stay valid!
		sort.Slice(spans, func(i, j int) bool {
			return spans[i].from > spans[j].from
		})
		for _, sp := range spans {
			content = content[:sp.from] + sp.newText + content[sp.to:]
		}
		if err := os.WriteFile(fp, []byte(content), 0o644); err != nil {
			return nil, err
		}
		res.FilesChanged = append(res.FilesChanged, fp)
		res.EditsCount += len(spans)
	}
	sort.Strings(res.FilesChanged)
	return res, nil
}

// DocumentSymbols returns the symbol outline of filePath for Cmd+F12 File Structure.
// Uses LSP `textDocument/documentSymbol` when available, with a fast built-in parser fallback.
func (s *Service) DocumentSymbols(workspaceRoot string, language string, filePath string) ([]DocumentSymbolEntry, error) {
	if cl := s.getClient(workspaceRoot, language, filePath); cl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		raw, err := cl.call(ctx, "textDocument/documentSymbol", map[string]any{
			"textDocument": map[string]any{"uri": pathToURI(filePath)},
		})
		cancel()
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			if syms := parseDocumentSymbols(raw); len(syms) > 0 {
				return syms, nil
			}
		}
	}

	// Fast built-in outline fallback so Cmd+F12 always works even without LSP installed!
	data, err := os.ReadFile(filePath)
	if err != nil {
		return []DocumentSymbolEntry{}, nil
	}
	return fallbackOutline(language, string(data)), nil
}

func computeLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func posToOffset(s string, lineStarts []int, line0 int, char0 int) int {
	if line0 < 0 {
		return 0
	}
	if line0 >= len(lineStarts) {
		return len(s)
	}
	off := lineStarts[line0] + char0
	if off < 0 {
		return 0
	}
	if off > len(s) {
		return len(s)
	}
	return off
}

func parseDocumentSymbols(raw json.RawMessage) []DocumentSymbolEntry {
	type docSym struct {
		Name           string `json:"name"`
		Detail         string `json:"detail"`
		Kind           int    `json:"kind"`
		SelectionRange struct {
			Start struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"start"`
		} `json:"selectionRange"`
		Range struct {
			Start struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"start"`
		} `json:"range"`
		Location struct {
			Range struct {
				Start struct {
					Line      int `json:"line"`
					Character int `json:"character"`
				} `json:"start"`
			} `json:"range"`
		} `json:"location"`
		Children []docSym `json:"children"`
	}

	var rawList []docSym
	if err := json.Unmarshal(raw, &rawList); err != nil {
		return nil
	}

	var out []DocumentSymbolEntry
	var walk func(items []docSym, parent string)
	walk = func(items []docSym, parent string) {
		for _, it := range items {
			if it.Name == "" {
				continue
			}
			ln := it.SelectionRange.Start.Line
			col := it.SelectionRange.Start.Character
			if ln == 0 && col == 0 && (it.Range.Start.Line > 0 || it.Location.Range.Start.Line > 0) {
				if it.Range.Start.Line > 0 {
					ln = it.Range.Start.Line
					col = it.Range.Start.Character
				} else {
					ln = it.Location.Range.Start.Line
					col = it.Location.Range.Start.Character
				}
			}
			detail := it.Detail
			if parent != "" {
				if detail != "" {
					detail = parent + " · " + detail
				} else {
					detail = parent
				}
			}
			out = append(out, DocumentSymbolEntry{
				Name:   it.Name,
				Kind:   symbolKindLabel(it.Kind),
				Detail: detail,
				Line:   ln + 1,
				Col:    col + 1,
			})
			if len(it.Children) > 0 {
				walk(it.Children, it.Name)
			}
		}
	}
	walk(rawList, "")
	return out
}

func symbolKindLabel(kind int) string {
	switch kind {
	case 5:
		return "class"
	case 6, 9:
		return "method"
	case 11, 23:
		return "type"
	case 12:
		return "function"
	case 14:
		return "const"
	default:
		return "symbol"
	}
}

var (
	reGoFunc    = regexp.MustCompile(`^func\s+(?:\(([^)]+)\)\s+)?([A-Za-z_]\w*)\s*\(`)
	reGoType    = regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+(struct|interface|\w+)`)
	rePyDef     = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(`)
	rePyClass   = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_]\w*)`)
	reTSFunc    = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(`)
	reTSClass   = regexp.MustCompile(`^\s*(?:export\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)
	reTSType    = regexp.MustCompile(`^\s*(?:export\s+)?(?:interface|type)\s+([A-Za-z_$][\w$]*)`)
	reTSArrow   = regexp.MustCompile(`^\s*(?:export\s+)?const\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s+)?\(`)
	reRustFn    = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)`)
	reRustType  = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|impl)\s+([A-Za-z_]\w*)`)
	reMDHeading = regexp.MustCompile(`^(#{1,4})\s+(.+)$`)
)

func fallbackOutline(language string, content string) []DocumentSymbolEntry {
	var out []DocumentSymbolEntry
	scanOutline(language, content, func(sym DocumentSymbolEntry, _ string) {
		out = append(out, sym)
	})
	if out == nil {
		return []DocumentSymbolEntry{}
	}
	return out
}

// outlineLanguage reports whether fallbackOutline finds anything in this language at all.
// The symbol index skips reading files of the other languages (C++, Java…).
func outlineLanguage(language string) bool {
	switch language {
	case "go", "python", "typescript", "tsx", "javascript", "jsx", "svelte", "rust", "markdown":
		return true
	}
	return false
}

// reSpace is what `\s` means in the outline patterns (RE2: tab, newline, form feed, CR, space).
const reSpace = "\t\n\f\r "

// outlineCandidate is a cheap test that a line can match one of the language's outline
// patterns: every pattern starts with one of these words, after optional leading space for
// the languages whose patterns allow it. Most lines fail it, so the regexps run only on the
// few that might declare something. It may say yes to a line no pattern matches, never no
// to one a pattern would.
func outlineCandidate(language, line string) bool {
	switch language {
	case "go":
		return strings.HasPrefix(line, "func") || strings.HasPrefix(line, "type")
	case "markdown":
		return strings.HasPrefix(line, "#")
	}
	t := strings.TrimLeft(line, reSpace)
	if t == "" {
		return false
	}
	switch language {
	case "python":
		return hasAnyPrefix(t, "def", "class", "async")
	case "typescript", "tsx", "javascript", "jsx", "svelte":
		return hasAnyPrefix(t, "export", "default", "async", "function", "abstract", "class",
			"interface", "type", "const")
	case "rust":
		return hasAnyPrefix(t, "pub", "async", "fn", "struct", "enum", "trait", "impl")
	}
	return false
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// scanOutline finds the outline symbols of content line by line, without splitting the whole
// file into a slice first, and calls fn with each symbol and the line it is on. Lines are
// cut at "\n" exactly as strings.Split does, so a CRLF line keeps its "\r".
func scanOutline(language string, content string, fn func(sym DocumentSymbolEntry, line string)) {
	if !outlineLanguage(language) {
		return
	}
	ln := 0
	for rest := content; ; {
		ln++
		line := rest
		nl := strings.IndexByte(rest, '\n')
		if nl >= 0 {
			line, rest = rest[:nl], rest[nl+1:]
		}
		if outlineCandidate(language, line) {
			if sym, ok := outlineLine(language, line, ln); ok {
				fn(sym, line)
			}
		}
		if nl < 0 {
			return
		}
	}
}

func outlineLine(language, line string, ln int) (DocumentSymbolEntry, bool) {
	switch language {
	case "go":
		if m := reGoFunc.FindStringSubmatch(line); len(m) == 3 {
			kind := "function"
			if strings.TrimSpace(m[1]) != "" {
				kind = "method"
			}
			return DocumentSymbolEntry{Name: m[2], Kind: kind, Detail: strings.TrimSpace(m[1]), Line: ln, Col: 1}, true
		} else if m := reGoType.FindStringSubmatch(line); len(m) == 3 {
			return DocumentSymbolEntry{Name: m[1], Kind: "type", Detail: m[2], Line: ln, Col: 1}, true
		}
	case "python":
		if m := rePyClass.FindStringSubmatch(line); len(m) == 3 {
			return DocumentSymbolEntry{Name: m[2], Kind: "class", Line: ln, Col: len(m[1]) + 1}, true
		} else if m := rePyDef.FindStringSubmatch(line); len(m) == 3 {
			kind := "function"
			if len(m[1]) > 0 {
				kind = "method"
			}
			return DocumentSymbolEntry{Name: m[2], Kind: kind, Line: ln, Col: len(m[1]) + 1}, true
		}
	case "typescript", "tsx", "javascript", "jsx", "svelte":
		if m := reTSClass.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "class", Line: ln, Col: 1}, true
		} else if m := reTSType.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "type", Line: ln, Col: 1}, true
		} else if m := reTSFunc.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "function", Line: ln, Col: 1}, true
		} else if m := reTSArrow.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "function", Line: ln, Col: 1}, true
		}
	case "rust":
		if m := reRustType.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "type", Line: ln, Col: 1}, true
		} else if m := reRustFn.FindStringSubmatch(line); len(m) == 2 {
			return DocumentSymbolEntry{Name: m[1], Kind: "function", Line: ln, Col: 1}, true
		}
	case "markdown":
		if m := reMDHeading.FindStringSubmatch(line); len(m) == 3 {
			return DocumentSymbolEntry{Name: strings.TrimSpace(m[2]), Kind: "section", Detail: m[1], Line: ln, Col: 1}, true
		}
	}
	return DocumentSymbolEntry{}, false
}
