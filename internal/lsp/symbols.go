package lsp

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// NavigateResult is returned by NavigateSymbol ("Go to Declaration or Usages").
type NavigateResult struct {
	Kind      string              `json:"kind"` // "definition" | "usages" | "none"
	Symbol    string              `json:"symbol"`
	Locations []ReferenceLocation `json:"locations"`
}

var skipNavDirs = map[string]bool{
	".git":          true,
	"node_modules":  true,
	"dist":          true,
	"build":         true,
	"bin":           true,
	"out":           true,
	"target":        true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	".pytest_cache": true,
	".mypy_cache":   true,
	".next":         true,
	".svelte-kit":   true,
	".idea":         true,
	".task":         true,
	"vendor":        true,
}

var navKeywords = map[string]bool{
	"if": true, "else": true, "elif": true, "for": true, "while": true, "do": true,
	"switch": true, "case": true, "default": true, "break": true, "continue": true,
	"return": true, "yield": true, "await": true, "async": true, "try": true,
	"catch": true, "except": true, "finally": true, "raise": true, "throw": true,
	"import": true, "from": true, "export": true, "as": true, "package": true,
	"func": true, "function": true, "def": true, "class": true, "struct": true,
	"interface": true, "type": true, "enum": true, "trait": true, "impl": true,
	"var": true, "let": true, "const": true, "mut": true, "pub": true, "fn": true,
	"true": true, "false": true, "nil": true, "null": true, "undefined": true,
	"none": true, "None": true, "True": true, "False": true, "self": true, "this": true,
	"super": true, "new": true, "in": true, "not": true, "and": true, "or": true,
	"is": true, "pass": true, "with": true, "defer": true, "go": true, "chan": true,
	"select": true, "range": true, "map": true, "void": true, "static": true,
	"public": true, "private": true, "protected": true, "readonly": true,
}

// NavigateSymbol performs "Go to Declaration" at 0-based (line0, char0):
//  1. Tries running LSP textDocument/definition first.
//  2. Traces full qualifier chains (`a.b.c.symbol`) & imports of the current file
//     (Python, TS/JS/Svelte with tsconfig aliases & re-exports, Go with go.mod & package files)
//     directly to the root file where the symbol is defined!
//  3. Checks local declaration in the same file (ONLY for unqualified or self/this calls!).
//  4. Falls back to workspace-wide symbol resolution weighted heavily by chain segments (e.g. `features`/`document_hub`).
//
// If the cursor is already on the symbol's own declaration, returns Usages instead.
func (s *Service) NavigateSymbol(workspaceRoot string, language string, filePath string, line0 int, char0 int) (*NavigateResult, error) {
	symbol, chain, currentLine := extractSymbolAndChainAt(filePath, line0, char0)
	if symbol == "" || len(symbol) < 2 || navKeywords[symbol] {
		return &NavigateResult{Kind: "none", Symbol: symbol, Locations: []ReferenceLocation{}}, nil
	}

	line1 := line0 + 1
	fam := languageFamily(language)
	if fam == "" {
		fam = fileFamilyFromExt(filePath)
	}
	onImportLine := isImportStatementLine(currentLine)
	onOwnDecl := !onImportLine && len(chain) == 0 && isDeclarationLine(currentLine, symbol, language)

	// 1. Try running LSP server first (if not standing on own declaration).
	if !onOwnDecl {
		if cl := s.getClient(workspaceRoot, language, filePath); cl != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
			raw, err := cl.call(ctx, "textDocument/definition", map[string]any{
				"textDocument": map[string]any{"uri": pathToURI(filePath)},
				"position":     map[string]any{"line": line0, "character": char0},
			})
			cancel()
			if err == nil && len(raw) > 0 && string(raw) != "null" {
				if def := parseDefinitionResponse(workspaceRoot, raw); def != nil && def.FilePath != "" {
					sameSpot := sameCleanPath(def.FilePath, filePath) && def.Line == line1
					if !sameSpot {
						rel := def.FilePath
						if r, rErr := filepath.Rel(workspaceRoot, def.FilePath); rErr == nil {
							rel = filepath.ToSlash(r)
						}
						return &NavigateResult{
							Kind:   "definition",
							Symbol: symbol,
							Locations: []ReferenceLocation{{
								FilePath: def.FilePath,
								RelPath:  rel,
								Line:     def.Line,
								Col:      def.Col,
								Preview:  readSingleLine(def.FilePath, def.Line),
							}},
						}, nil
					}
					onOwnDecl = true
				}
			}
		}
	}

	// 2. If cursor is already on the symbol's own declaration -> show Usages!
	if onOwnDecl {
		usages, _ := s.FindReferences(workspaceRoot, language, filePath, line0, char0)
		if len(usages) > 0 {
			return &NavigateResult{
				Kind:      "usages",
				Symbol:    symbol,
				Locations: usages,
			}, nil
		}
	}

	// 3. Import-aware resolution: follow imports / attribute chains / re-exports straight to the root file!
	if loc := resolveImportedChain(workspaceRoot, filePath, language, symbol, chain); loc != nil {
		if !(sameCleanPath(loc.FilePath, filePath) && loc.Line == line1) {
			return &NavigateResult{
				Kind:      "definition",
				Symbol:    symbol,
				Locations: []ReferenceLocation{*loc},
			}, nil
		}
	}

	// 4. Local declaration in the same file — ONLY when NOT externally qualified!
	// (e.g., `features.document_hub.create_unbound_document(...)` must NEVER jump to local `def create_unbound_document(...)`!)
	if len(chain) == 0 {
		if loc := findDefinitionInFile(workspaceRoot, filePath, fam, symbol); loc != nil {
			if loc.Line != line1 {
				return &NavigateResult{
					Kind:      "definition",
					Symbol:    symbol,
					Locations: []ReferenceLocation{*loc},
				}, nil
			}
		}
	}

	// 5. Instant in-memory workspace symbol index lookup (< 1ms!), heavily weighted by `chain`
	// and excluding the current file when an external qualifier chain is present!
	idx := s.getOrBuildIndex(workspaceRoot)
	defs := idx.lookupByName(symbol, fam, filePath, chain)
	if len(defs) == 0 {
		// Rare fallback for non-outline declarations (e.g. top-level variables/constants).
		defs = searchWorkspaceDefinitionsWithChain(workspaceRoot, filePath, language, symbol, chain)
	}
	filtered := make([]ReferenceLocation, 0, len(defs))
	for _, d := range defs {
		if sameCleanPath(d.FilePath, filePath) && (d.Line == line1 || len(chain) > 0) {
			continue
		}
		filtered = append(filtered, d)
	}
	if len(filtered) > 0 {
		return &NavigateResult{
			Kind:      "definition",
			Symbol:    symbol,
			Locations: []ReferenceLocation{filtered[0]},
		}, nil
	}

	return &NavigateResult{Kind: "none", Symbol: symbol, Locations: []ReferenceLocation{}}, nil
}

func isImportStatementLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "import ") ||
		strings.HasPrefix(trimmed, "from ") ||
		strings.HasPrefix(trimmed, "export ") && strings.Contains(trimmed, " from ")
}

// extractSymbolAndChainAt returns (symbol, qualifierChain, currentLine) at (line0, char0).
// For `features.document_hub.create_unbound_document(...)` with cursor on `create_unbound_document`:
// returns ("create_unbound_document", ["features", "document_hub"], line).
func extractSymbolAndChainAt(filePath string, line0 int, char0 int) (string, []string, string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", nil, ""
	}
	lines := strings.Split(string(data), "\n")
	if line0 < 0 || line0 >= len(lines) {
		return "", nil, ""
	}
	line := lines[line0]
	if len(line) == 0 {
		return "", nil, ""
	}
	idx := char0
	if idx < 0 {
		idx = 0
	}
	if idx >= len(line) {
		idx = len(line) - 1
	}
	isIdent := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
	}
	if !isIdent(line[idx]) && idx > 0 && isIdent(line[idx-1]) {
		idx--
	}
	if !isIdent(line[idx]) {
		return "", nil, line
	}
	start := idx
	for start > 0 && isIdent(line[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(line) && isIdent(line[end]) {
		end++
	}
	word := line[start:end]
	allDigits := true
	for _, r := range word {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	if allDigits {
		return "", nil, line
	}

	// Walk backwards across chained `.ident` segments: `a.b.c.word` -> ["a", "b", "c"]
	var revChain []string
	curStart := start
	for curStart >= 2 && line[curStart-1] == '.' && isIdent(line[curStart-2]) {
		qEnd := curStart - 1
		qStart := qEnd - 1
		for qStart > 0 && isIdent(line[qStart-1]) {
			qStart--
		}
		seg := line[qStart:qEnd]
		if seg == "self" || seg == "this" || seg == "super" || seg == "cls" {
			break
		}
		revChain = append(revChain, seg)
		curStart = qStart
	}
	var chain []string
	if len(revChain) > 0 {
		chain = make([]string, len(revChain))
		for i := range revChain {
			chain[i] = revChain[len(revChain)-1-i]
		}
	}
	return word, chain, line
}

func sameCleanPath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func readSingleLine(fp string, ln1 int) string {
	data, err := os.ReadFile(fp)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if ln1 >= 1 && ln1 <= len(lines) {
		return strings.TrimSpace(lines[ln1-1])
	}
	return ""
}

func extractSymbolAt(filePath string, line0 int, char0 int) (string, string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", ""
	}
	lines := strings.Split(string(data), "\n")
	if line0 < 0 || line0 >= len(lines) {
		return "", ""
	}
	line := lines[line0]
	if len(line) == 0 {
		return "", ""
	}
	idx := char0
	if idx < 0 {
		idx = 0
	}
	if idx >= len(line) {
		idx = len(line) - 1
	}
	isIdent := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
	}
	if !isIdent(line[idx]) && idx > 0 && isIdent(line[idx-1]) {
		idx--
	}
	if !isIdent(line[idx]) {
		return "", line
	}
	start := idx
	for start > 0 && isIdent(line[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(line) && isIdent(line[end]) {
		end++
	}
	word := line[start:end]
	// Ignore pure numbers.
	allDigits := true
	for _, r := range word {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	if allDigits {
		return "", line
	}
	return word, line
}

func languageFamily(lang string) string {
	switch strings.ToLower(lang) {
	case "go":
		return "go"
	case "python":
		return "python"
	case "typescript", "javascript", "tsx", "jsx", "svelte":
		return "jsts"
	case "rust":
		return "rust"
	case "c", "cpp":
		return "cpp"
	case "java", "kotlin":
		return "jvm"
	default:
		return strings.ToLower(lang)
	}
}

func fileFamilyFromExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".py", ".pyi":
		return "python"
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".svelte":
		return "jsts"
	case ".rs":
		return "rust"
	case ".c", ".h", ".cpp", ".cc", ".cxx", ".hpp":
		return "cpp"
	case ".java", ".kt", ".kts":
		return "jvm"
	default:
		return ""
	}
}

func buildDefPatterns(symbol string, fam string) []*regexp.Regexp {
	q := regexp.QuoteMeta(symbol)
	var raw []string
	switch fam {
	case "go":
		raw = []string{
			`^\s*func\s+(?:\([^)]+\)\s+)?` + q + `\s*[\[(]`,
			`^\s*type\s+` + q + `\b`,
			`^\s*(?:const|var)\s+` + q + `\b`,
		}
	case "python":
		raw = []string{
			`^\s*(?:async\s+)?def\s+` + q + `\s*\(`,
			`^\s*class\s+` + q + `\b`,
			`^` + q + `\s*(?::[^=]+)?=\s*`,
		}
	case "jsts":
		raw = []string{
			`^\s*(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s+` + q + `\s*[(<]`,
			`^\s*(?:export\s+(?:default\s+)?)?(?:abstract\s+)?class\s+` + q + `\b`,
			`^\s*(?:export\s+)?(?:interface|type|enum)\s+` + q + `\b`,
			`^\s*(?:export\s+)?(?:const|let|var)\s+` + q + `\s*(?::[^=]+)?=\s*(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>`,
			`^\s*(?:export\s+)?(?:const|let|var)\s+` + q + `\s*(?::[^=]+)?=\s*(?:async\s+)?function\b`,
			`^\s*(?:export\s+)?(?:const|let|var)\s+` + q + `\s*(?::[^=]+)?=\s*`,
			`^\s*(?:public|private|protected|static|async|get|set|\s)*` + q + `\s*(?:<[^>]*>)?\s*\([^)]*\)\s*(?::[^{;]+)?\{`,
		}
	case "rust":
		raw = []string{
			`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+` + q + `\b`,
			`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|type|const|static|mod)\s+` + q + `\b`,
		}
	default:
		raw = []string{
			`^\s*(?:export\s+)?(?:public|private|protected|static|async|\s)*(?:func|function|def|class|struct|interface|type|enum|trait|fn)\s+` + q + `\b`,
		}
	}
	res := make([]*regexp.Regexp, 0, len(raw))
	for _, p := range raw {
		if re, err := regexp.Compile(p); err == nil {
			res = append(res, re)
		}
	}
	return res
}

func isDeclarationLine(line string, symbol string, language string) bool {
	for _, re := range buildDefPatterns(symbol, languageFamily(language)) {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

type scoredLocation struct {
	loc   ReferenceLocation
	score int
}

func commonDirDepth(pathA, pathB string) int {
	aParts := strings.Split(filepath.ToSlash(filepath.Dir(pathA)), "/")
	bParts := strings.Split(filepath.ToSlash(filepath.Dir(pathB)), "/")
	n := len(aParts)
	if len(bParts) < n {
		n = len(bParts)
	}
	depth := 0
	for i := 0; i < n; i++ {
		if aParts[i] == bParts[i] {
			depth++
		} else {
			break
		}
	}
	return depth
}

func searchWorkspaceDefinitionsWithChain(workspaceRoot string, currentFile string, language string, symbol string, chain []string) []ReferenceLocation {
	fam := languageFamily(language)
	patterns := buildDefPatterns(symbol, fam)
	if len(patterns) == 0 {
		return nil
	}
	needle := []byte(symbol)
	var scored []scoredLocation

	_ = filepath.WalkDir(workspaceRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if shouldSkipIndexDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		fileFam := fileFamilyFromExt(p)
		if fam != "" && fileFam != "" && fileFam != fam {
			return nil
		}
		if fileFam == "" && !sameCleanPath(p, currentFile) {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil || info.Size() > 1024*1024 {
			return nil
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil || !bytes.Contains(data, needle) {
			return nil
		}
		lines := strings.Split(string(data), "\n")
		for idx, line := range lines {
			if !strings.Contains(line, symbol) {
				continue
			}
			matchedPatIdx := -1
			for pi, re := range patterns {
				if re.MatchString(line) {
					matchedPatIdx = pi
					break
				}
			}
			if matchedPatIdx == -1 {
				continue
			}
			col := strings.Index(line, symbol) + 1
			if col < 1 {
				col = 1
			}
			rel := p
			if r, rErr := filepath.Rel(workspaceRoot, p); rErr == nil {
				rel = filepath.ToSlash(r)
			}
			score := 100 - matchedPatIdx*12
			if len(chain) == 0 {
				if sameCleanPath(p, currentFile) {
					score += 200
				} else {
					score += commonDirDepth(p, currentFile) * 18
				}
			} else {
				// Strongly prefer files whose path or class/module name matches segments of the qualifier chain!
				// e.g., `features.document_hub.create_unbound_document` -> `.../features/document_hub/create_unbound_document.py`
				relLower := strings.ToLower(rel)
				pathSegs := strings.FieldsFunc(relLower, func(r rune) bool {
					return r == '/' || r == '.'
				})
				for ci, seg := range chain {
					segLower := strings.ToLower(seg)
					segHit := false
					for _, ps := range pathSegs {
						if ps == segLower {
							segHit = true
							break
						}
					}
					if segHit {
						// Later segments in the chain (closer to the function) matter even more.
						score += 320 + ci*60
					} else if strings.Contains(relLower, segLower) {
						score += 140
					}
				}
				// Slight preference for same subproject when chain segments tie.
				score += commonDirDepth(p, currentFile) * 6
			}
			if strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "/tests/") || strings.HasPrefix(filepath.Base(rel), "test_") {
				score -= 40
			}
			scored = append(scored, scoredLocation{
				loc: ReferenceLocation{
					FilePath: p,
					RelPath:  rel,
					Line:     idx + 1,
					Col:      col,
					Preview:  strings.TrimSpace(line),
				},
				score: score,
			})
		}
		return nil
	})

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].loc.RelPath != scored[j].loc.RelPath {
			return scored[i].loc.RelPath < scored[j].loc.RelPath
		}
		return scored[i].loc.Line < scored[j].loc.Line
	})

	limit := len(scored)
	if limit > 40 {
		limit = 40
	}
	out := make([]ReferenceLocation, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, scored[i].loc)
	}
	return out
}

func searchWorkspaceUsages(workspaceRoot string, currentFile string, language string, symbol string, maxResults int) []ReferenceLocation {
	fam := languageFamily(language)
	wordRe, err := regexp.Compile(`\b` + regexp.QuoteMeta(symbol) + `\b`)
	if err != nil {
		return nil
	}
	needle := []byte(symbol)
	var scored []scoredLocation

	_ = filepath.WalkDir(workspaceRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if shouldSkipIndexDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if len(scored) >= maxResults*2 {
			return fs.SkipAll
		}
		fileFam := fileFamilyFromExt(p)
		if fam != "" && fileFam != "" && fileFam != fam {
			return nil
		}
		if fileFam == "" && !sameCleanPath(p, currentFile) {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil || info.Size() > 1024*1024 {
			return nil
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil || !bytes.Contains(data, needle) {
			return nil
		}
		lines := strings.Split(string(data), "\n")
		rel := p
		if r, rErr := filepath.Rel(workspaceRoot, p); rErr == nil {
			rel = filepath.ToSlash(r)
		}
		baseScore := commonDirDepth(p, currentFile) * 15
		if sameCleanPath(p, currentFile) {
			baseScore += 150
		}
		for idx, line := range lines {
			locIdx := wordRe.FindStringIndex(line)
			if locIdx == nil {
				continue
			}
			scored = append(scored, scoredLocation{
				loc: ReferenceLocation{
					FilePath: p,
					RelPath:  rel,
					Line:     idx + 1,
					Col:      locIdx[0] + 1,
					Preview:  strings.TrimSpace(line),
				},
				score: baseScore,
			})
			if len(scored) >= maxResults*2 {
				break
			}
		}
		return nil
	})

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].loc.RelPath != scored[j].loc.RelPath {
			return scored[i].loc.RelPath < scored[j].loc.RelPath
		}
		return scored[i].loc.Line < scored[j].loc.Line
	})

	if len(scored) > maxResults {
		scored = scored[:maxResults]
	}
	out := make([]ReferenceLocation, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.loc)
	}
	return out
}
