package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FileTextEdit represents a single 0-based line/col replacement in a file.
type FileTextEdit struct {
	FilePath  string `json:"filePath"`
	StartLine int    `json:"startLine"` // 0-based
	StartCol  int    `json:"startCol"`  // 0-based
	EndLine   int    `json:"endLine"`   // 0-based
	EndCol    int    `json:"endCol"`    // 0-based
	NewText   string `json:"newText"`
}

// CodeActionItem represents an Alt+Enter Quick Fix or Auto-Import suggestion.
type CodeActionItem struct {
	Title       string         `json:"title"`
	Kind        string         `json:"kind"` // "quickfix" | "refactor" | "source.organizeImports" | "autoimport"
	IsPreferred bool           `json:"isPreferred"`
	Source      string         `json:"source"` // "lsp" | "index"
	Edits       []FileTextEdit `json:"edits"`
}

// GetCodeActions queries the running LSP server for textDocument/codeAction at the given range,
// and enriches the result with fast workspace-index auto-import suggestions when applicable.
func (s *Service) GetCodeActions(
	workspaceRoot string,
	language string,
	filePath string,
	content string,
	startLine0 int,
	startCol0 int,
	endLine0 int,
	endCol0 int,
) ([]CodeActionItem, error) {
	var actions []CodeActionItem
	seenTitles := make(map[string]bool)

	// 1. Query running LSP server if available
	if cl := s.getClient(workspaceRoot, language, filePath); cl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		raw, err := cl.call(ctx, "textDocument/codeAction", map[string]any{
			"textDocument": map[string]any{"uri": pathToURI(filePath)},
			"range": map[string]any{
				"start": map[string]any{"line": startLine0, "character": startCol0},
				"end":   map[string]any{"line": endLine0, "character": endCol0},
			},
			"context": map[string]any{
				"diagnostics": []any{},
			},
		})
		cancel()
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			for _, act := range parseCodeActions(workspaceRoot, raw) {
				if len(act.Edits) == 0 {
					continue
				}
				if !seenTitles[act.Title] {
					seenTitles[act.Title] = true
					actions = append(actions, act)
				}
			}
		}
	}

	// 2. Built-in workspace-index Auto-Import Quick Fixes (works even without LSP!)
	if word := wordAtPosition(content, startLine0, startCol0); word != "" && len(word) >= 2 {
		for _, autoAct := range s.suggestAutoImports(workspaceRoot, language, filePath, content, word) {
			if !seenTitles[autoAct.Title] {
				seenTitles[autoAct.Title] = true
				actions = append(actions, autoAct)
			}
		}
	}

	return actions, nil
}

// ApplyCodeActionEdits applies a set of FileTextEdits atomically per file (bottom-to-top)
// and returns the list of modified absolute file paths.
func (s *Service) ApplyCodeActionEdits(edits []FileTextEdit) ([]string, error) {
	if len(edits) == 0 {
		return nil, nil
	}
	byFile := make(map[string][]FileTextEdit)
	for _, e := range edits {
		if e.FilePath == "" {
			continue
		}
		byFile[e.FilePath] = append(byFile[e.FilePath], e)
	}

	var modified []string
	for fp, fileEdits := range byFile {
		raw, err := os.ReadFile(fp)
		if err != nil {
			return modified, fmt.Errorf("read %s: %w", fp, err)
		}
		updated := applyEditsToString(string(raw), fileEdits)
		if err := os.WriteFile(fp, []byte(updated), 0o644); err != nil {
			return modified, fmt.Errorf("write %s: %w", fp, err)
		}
		modified = append(modified, fp)
	}
	sort.Strings(modified)
	return modified, nil
}

func parseCodeActions(workspaceRoot string, raw json.RawMessage) []CodeActionItem {
	type lspPos struct {
		Line      int `json:"line"`
		Character int `json:"character"`
	}
	type lspRange struct {
		Start lspPos `json:"start"`
		End   lspPos `json:"end"`
	}
	type lspTextEdit struct {
		Range   lspRange `json:"range"`
		NewText string   `json:"newText"`
	}
	type lspDocChange struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Edits []lspTextEdit `json:"edits"`
	}
	type lspWorkspaceEdit struct {
		Changes         map[string][]lspTextEdit `json:"changes"`
		DocumentChanges []lspDocChange           `json:"documentChanges"`
	}
	type lspAction struct {
		Title       string            `json:"title"`
		Kind        string            `json:"kind"`
		IsPreferred bool              `json:"isPreferred"`
		Edit        *lspWorkspaceEdit `json:"edit"`
	}

	var list []lspAction
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}

	out := make([]CodeActionItem, 0, len(list))
	for _, a := range list {
		if a.Title == "" || a.Edit == nil {
			continue
		}
		var edits []FileTextEdit
		for uri, teList := range a.Edit.Changes {
			fp := uriToPathInWorkspace(workspaceRoot, uri)
			for _, te := range teList {
				edits = append(edits, FileTextEdit{
					FilePath:  fp,
					StartLine: te.Range.Start.Line,
					StartCol:  te.Range.Start.Character,
					EndLine:   te.Range.End.Line,
					EndCol:    te.Range.End.Character,
					NewText:   te.NewText,
				})
			}
		}
		for _, dc := range a.Edit.DocumentChanges {
			if dc.TextDocument.URI == "" {
				continue
			}
			fp := uriToPathInWorkspace(workspaceRoot, dc.TextDocument.URI)
			for _, te := range dc.Edits {
				edits = append(edits, FileTextEdit{
					FilePath:  fp,
					StartLine: te.Range.Start.Line,
					StartCol:  te.Range.Start.Character,
					EndLine:   te.Range.End.Line,
					EndCol:    te.Range.End.Character,
					NewText:   te.NewText,
				})
			}
		}
		if len(edits) == 0 {
			continue
		}
		kind := a.Kind
		if kind == "" {
			kind = "quickfix"
		}
		out = append(out, CodeActionItem{
			Title:       a.Title,
			Kind:        kind,
			IsPreferred: a.IsPreferred,
			Source:      "lsp",
			Edits:       edits,
		})
	}
	return out
}

func (s *Service) suggestAutoImports(
	workspaceRoot string,
	language string,
	filePath string,
	content string,
	word string,
) []CodeActionItem {
	if workspaceRoot == "" || strings.HasPrefix(workspaceRoot, "ssh://") {
		return nil
	}
	// Quick check: if symbol is already defined or imported in current file, skip.
	if isSymbolAlreadyInFile(language, content, word) {
		return nil
	}

	candidates, _ := s.SearchWorkspaceSymbols(workspaceRoot, word, 25)
	if len(candidates) == 0 {
		return nil
	}

	cleanSelf := filepath.Clean(filePath)
	insertLine := findImportInsertLine(language, content)
	var out []CodeActionItem

	for _, sym := range candidates {
		if sym.Name != word {
			continue
		}
		if filepath.Clean(sym.FilePath) == cleanSelf {
			continue
		}
		stmt, title := buildImportStatement(workspaceRoot, language, cleanSelf, sym.FilePath, word)
		if stmt == "" {
			continue
		}
		out = append(out, CodeActionItem{
			Title:       title,
			Kind:        "autoimport",
			IsPreferred: len(out) == 0,
			Source:      "index",
			Edits: []FileTextEdit{
				{
					FilePath:  filePath,
					StartLine: insertLine,
					StartCol:  0,
					EndLine:   insertLine,
					EndCol:    0,
					NewText:   stmt + "\n",
				},
			},
		})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func buildImportStatement(wsRoot string, language string, selfPath string, targetPath string, symbol string) (string, string) {
	relTarget, err := filepath.Rel(wsRoot, targetPath)
	if err != nil {
		return "", ""
	}
	relTarget = filepath.ToSlash(relTarget)

	switch language {
	case "python":
		if !strings.HasSuffix(relTarget, ".py") {
			return "", ""
		}
		mod := strings.TrimSuffix(relTarget, ".py")
		mod = strings.TrimSuffix(mod, "/__init__")
		mod = strings.ReplaceAll(mod, "/", ".")
		if mod == "" {
			return "", ""
		}
		stmt := fmt.Sprintf("from %s import %s", mod, symbol)
		return stmt, fmt.Sprintf("Import '%s' from %s", symbol, mod)

	case "typescript", "tsx", "javascript", "jsx", "svelte":
		ext := strings.ToLower(filepath.Ext(targetPath))
		if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" && ext != ".svelte" {
			return "", ""
		}
		rel, err := filepath.Rel(filepath.Dir(selfPath), targetPath)
		if err != nil {
			return "", ""
		}
		rel = filepath.ToSlash(rel)
		if ext != ".svelte" {
			rel = strings.TrimSuffix(rel, ext)
			rel = strings.TrimSuffix(rel, "/index")
		}
		if !strings.HasPrefix(rel, ".") {
			rel = "./" + rel
		}
		stmt := fmt.Sprintf("import { %s } from %q;", symbol, rel)
		if ext == ".svelte" {
			stmt = fmt.Sprintf("import %s from %q;", symbol, rel)
		}
		return stmt, fmt.Sprintf("Import '%s' from %q", symbol, rel)

	case "go":
		if !strings.HasSuffix(relTarget, ".go") {
			return "", ""
		}
		targetDir := filepath.Dir(targetPath)
		if filepath.Clean(targetDir) == filepath.Clean(filepath.Dir(selfPath)) {
			return "", "" // Same package, no import needed
		}
		modPath := readGoModulePath(wsRoot)
		relDir, err := filepath.Rel(wsRoot, targetDir)
		if err != nil || modPath == "" {
			return "", ""
		}
		pkgImport := modPath + "/" + filepath.ToSlash(relDir)
		stmt := fmt.Sprintf("import %q", pkgImport)
		return stmt, fmt.Sprintf("Import package %q", pkgImport)
	}
	return "", ""
}

func readGoModulePath(wsRoot string) string {
	data, err := os.ReadFile(filepath.Join(wsRoot, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func isSymbolAlreadyInFile(language string, content string, word string) bool {
	for _, line := range strings.Split(content, "\n") {
		tr := strings.TrimSpace(line)
		switch language {
		case "python":
			if strings.HasPrefix(tr, "def "+word+"(") || strings.HasPrefix(tr, "async def "+word+"(") ||
				strings.HasPrefix(tr, "class "+word+"(") || strings.HasPrefix(tr, "class "+word+":") {
				return true
			}
			if (strings.HasPrefix(tr, "from ") || strings.HasPrefix(tr, "import ")) && containsIdent(tr, word) {
				return true
			}
		case "typescript", "tsx", "javascript", "jsx", "svelte":
			if strings.HasPrefix(tr, "import ") && containsIdent(tr, word) {
				return true
			}
			if strings.Contains(tr, "function "+word+"(") || strings.Contains(tr, "class "+word+" ") ||
				strings.Contains(tr, "interface "+word+" ") || strings.Contains(tr, "type "+word+" ") {
				return true
			}
		case "go":
			if strings.HasPrefix(tr, "func "+word+"(") || strings.HasPrefix(tr, "type "+word+" ") {
				return true
			}
		}
	}
	return false
}

func findImportInsertLine(language string, content string) int {
	lines := strings.Split(content, "\n")
	lastImport := -1
	inScript := language != "svelte"
	scriptLine := 0

	for i, line := range lines {
		tr := strings.TrimSpace(line)
		if language == "svelte" {
			if strings.HasPrefix(tr, "<script") {
				inScript = true
				scriptLine = i + 1
				continue
			}
			if strings.HasPrefix(tr, "</script>") {
				break
			}
			if !inScript {
				continue
			}
		}
		switch language {
		case "python":
			if strings.HasPrefix(tr, "import ") || strings.HasPrefix(tr, "from ") {
				lastImport = i
			}
		case "typescript", "tsx", "javascript", "jsx", "svelte":
			if strings.HasPrefix(tr, "import ") {
				lastImport = i
			}
		case "go":
			if strings.HasPrefix(tr, "package ") && lastImport == -1 {
				lastImport = i
			}
			if strings.HasPrefix(tr, "import ") {
				lastImport = i
			}
		}
	}
	if lastImport >= 0 {
		return lastImport + 1
	}
	if language == "svelte" {
		return scriptLine
	}
	return 0
}

func wordAtPosition(content string, line0 int, col0 int) string {
	lines := strings.Split(content, "\n")
	if line0 < 0 || line0 >= len(lines) {
		return ""
	}
	line := lines[line0]
	if col0 < 0 {
		col0 = 0
	}
	if col0 > len(line) {
		col0 = len(line)
	}
	start := col0
	for start > 0 && isIdentChar(line[start-1]) {
		start--
	}
	end := col0
	for end < len(line) && isIdentChar(line[end]) {
		end++
	}
	return line[start:end]
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func containsIdent(line string, ident string) bool {
	idx := 0
	for {
		pos := strings.Index(line[idx:], ident)
		if pos < 0 {
			return false
		}
		abs := idx + pos
		leftOK := abs == 0 || !isIdentChar(line[abs-1])
		rightPos := abs + len(ident)
		rightOK := rightPos == len(line) || !isIdentChar(line[rightPos])
		if leftOK && rightOK {
			return true
		}
		idx = abs + len(ident)
	}
}

func applyEditsToString(content string, edits []FileTextEdit) string {
	sorted := append([]FileTextEdit(nil), edits...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].StartLine != sorted[j].StartLine {
			return sorted[i].StartLine > sorted[j].StartLine
		}
		return sorted[i].StartCol > sorted[j].StartCol
	})

	cur := content
	for _, e := range sorted {
		from := lineColToOffset(cur, e.StartLine, e.StartCol)
		to := lineColToOffset(cur, e.EndLine, e.EndCol)
		if from > to {
			from, to = to, from
		}
		cur = cur[:from] + e.NewText + cur[to:]
	}
	return cur
}

func lineColToOffset(text string, line0 int, col0 int) int {
	if line0 <= 0 {
		if col0 < 0 {
			return 0
		}
		nl := strings.IndexByte(text, '\n')
		maxCol := len(text)
		if nl >= 0 {
			maxCol = nl
		}
		if col0 > maxCol {
			return maxCol
		}
		return col0
	}
	curLine := 0
	offset := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			curLine++
			offset = i + 1
			if curLine == line0 {
				break
			}
		}
	}
	if curLine < line0 {
		return len(text)
	}
	nl := strings.IndexByte(text[offset:], '\n')
	lineLen := len(text) - offset
	if nl >= 0 {
		lineLen = nl
	}
	if col0 < 0 {
		col0 = 0
	}
	if col0 > lineLen {
		col0 = lineLen
	}
	return offset + col0
}
