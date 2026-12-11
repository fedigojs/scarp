package lsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// RefactorResult describes the output of a single-file refactoring (Extract Function / Extract Variable).
type RefactorResult struct {
	Content       string   `json:"content"`
	Summary       string   `json:"summary"`
	Params        []string `json:"params"`
	Returns       []string `json:"returns"`
	InsertedLine  int      `json:"insertedLine"` // 1-based line where extracted symbol was placed
	ModifiedFiles []string `json:"modifiedFiles"`
}

var identTokenRe = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\b`)

var commonKeywords = map[string]bool{
	"if": true, "else": true, "elif": true, "for": true, "while": true, "return": true,
	"def": true, "class": true, "async": true, "await": true, "import": true, "from": true,
	"as": true, "try": true, "except": true, "finally": true, "with": true, "pass": true,
	"break": true, "continue": true, "and": true, "or": true, "not": true, "in": true,
	"is": true, "None": true, "True": true, "False": true, "self": true, "cls": true,
	"lambda": true, "yield": true, "raise": true, "assert": true, "global": true, "nonlocal": true,
	"func": true, "var": true, "const": true, "let": true, "type": true, "struct": true,
	"interface": true, "package": true, "range": true, "switch": true, "case": true, "default": true,
	"defer": true, "go": true, "select": true, "chan": true, "map": true, "nil": true, "true": true,
	"false": true, "err": true, "error": true, "string": true, "int": true, "bool": true, "any": true,
	"function": true, "export": true, "new": true, "this": true, "super": true, "null": true,
	"undefined": true, "typeof": true, "instanceof": true, "void": true, "throw": true, "catch": true,
	"fn": true, "pub": true, "mut": true, "impl": true, "match": true, "use": true, "mod": true,
	"print": true, "len": true, "str": true, "dict": true, "list": true, "set": true, "tuple": true,
	"console": true, "Math": true, "Object": true, "Array": true, "JSON": true, "Promise": true,
	"fmt": true, "append": true, "make": true, "cap": true,
}

// ExtractFunction extracts 1-based inclusive line range [startLine, endLine] into a new helper
// function/method with smart parameter and return value inference.
func (s *Service) ExtractFunction(
	language string,
	content string,
	startLine int,
	endLine int,
	newName string,
) (*RefactorResult, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" || !identTokenRe.MatchString(newName) {
		return nil, errors.New("invalid function name")
	}

	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if startLine < 1 || endLine < startLine || endLine > len(lines) {
		return nil, fmt.Errorf("invalid line range %d..%d", startLine, endLine)
	}

	sel := lines[startLine-1 : endLine]
	minIndent := detectMinIndent(sel)
	beforeText := strings.Join(lines[:startLine-1], "\n")
	selText := strings.Join(sel, "\n")
	afterText := strings.Join(lines[endLine:], "\n")

	params, returns := inferExtractSignature(language, beforeText, selText, afterText)
	bodyUnit := detectIndentUnit(lines, minIndent)
	dedented := dedentLines(sel, minIndent)

	var fnLines []string
	var callLine string

	switch language {
	case "python":
		paramStr := strings.Join(params, ", ")
		fnLines = append(fnLines, fmt.Sprintf("def %s(%s):", newName, paramStr))
		for _, dl := range dedented {
			if strings.TrimSpace(dl) == "" {
				fnLines = append(fnLines, "")
			} else {
				fnLines = append(fnLines, bodyUnit+dl)
			}
		}
		if len(returns) > 0 {
			fnLines = append(fnLines, fmt.Sprintf("%sreturn %s", bodyUnit, strings.Join(returns, ", ")))
		}
		callExpr := fmt.Sprintf("%s(%s)", newName, paramStr)
		if len(returns) > 0 {
			callLine = fmt.Sprintf("%s%s = %s", minIndent, strings.Join(returns, ", "), callExpr)
		} else {
			callLine = minIndent + callExpr
		}

	case "go":
		var typedParams []string
		for _, p := range params {
			typedParams = append(typedParams, p+" any")
		}
		retSig := ""
		if len(returns) == 1 {
			retSig = " any"
		} else if len(returns) > 1 {
			anys := make([]string, len(returns))
			for i := range anys {
				anys[i] = "any"
			}
			retSig = " (" + strings.Join(anys, ", ") + ")"
		}
		fnLines = append(fnLines, fmt.Sprintf("func %s(%s)%s {", newName, strings.Join(typedParams, ", "), retSig))
		for _, dl := range dedented {
			if strings.TrimSpace(dl) == "" {
				fnLines = append(fnLines, "")
			} else {
				fnLines = append(fnLines, bodyUnit+dl)
			}
		}
		if len(returns) > 0 {
			fnLines = append(fnLines, fmt.Sprintf("%sreturn %s", bodyUnit, strings.Join(returns, ", ")))
		}
		fnLines = append(fnLines, "}")

		callExpr := fmt.Sprintf("%s(%s)", newName, strings.Join(params, ", "))
		if len(returns) > 0 {
			callLine = fmt.Sprintf("%s%s := %s", minIndent, strings.Join(returns, ", "), callExpr)
		} else {
			callLine = minIndent + callExpr
		}

	case "rust":
		var typedParams []string
		for _, p := range params {
			typedParams = append(typedParams, p+": _")
		}
		fnLines = append(fnLines, fmt.Sprintf("fn %s(%s) {", newName, strings.Join(typedParams, ", ")))
		for _, dl := range dedented {
			if strings.TrimSpace(dl) == "" {
				fnLines = append(fnLines, "")
			} else {
				fnLines = append(fnLines, bodyUnit+dl)
			}
		}
		if len(returns) > 0 {
			fnLines = append(fnLines, fmt.Sprintf("%s(%s)", bodyUnit, strings.Join(returns, ", ")))
		}
		fnLines = append(fnLines, "}")
		callExpr := fmt.Sprintf("%s(%s)", newName, strings.Join(params, ", "))
		if len(returns) == 1 {
			callLine = fmt.Sprintf("%slet %s = %s;", minIndent, returns[0], callExpr)
		} else if len(returns) > 1 {
			callLine = fmt.Sprintf("%slet (%s) = %s;", minIndent, strings.Join(returns, ", "), callExpr)
		} else {
			callLine = fmt.Sprintf("%s%s;", minIndent, callExpr)
		}

	default: // typescript, javascript, svelte, etc.
		paramStr := strings.Join(params, ", ")
		fnLines = append(fnLines, fmt.Sprintf("function %s(%s) {", newName, paramStr))
		for _, dl := range dedented {
			if strings.TrimSpace(dl) == "" {
				fnLines = append(fnLines, "")
			} else {
				fnLines = append(fnLines, bodyUnit+dl)
			}
		}
		if len(returns) == 1 {
			fnLines = append(fnLines, fmt.Sprintf("%sreturn %s;", bodyUnit, returns[0]))
		} else if len(returns) > 1 {
			fnLines = append(fnLines, fmt.Sprintf("%sreturn { %s };", bodyUnit, strings.Join(returns, ", ")))
		}
		fnLines = append(fnLines, "}")

		callExpr := fmt.Sprintf("%s(%s)", newName, paramStr)
		if len(returns) == 1 {
			callLine = fmt.Sprintf("%sconst %s = %s;", minIndent, returns[0], callExpr)
		} else if len(returns) > 1 {
			callLine = fmt.Sprintf("%sconst { %s } = %s;", minIndent, strings.Join(returns, ", "), callExpr)
		} else {
			callLine = fmt.Sprintf("%s%s;", minIndent, callExpr)
		}
	}

	// Replace selection with call site, then insert extracted function right above the enclosing top-level block.
	replaced := make([]string, 0, len(lines)-(endLine-startLine)+len(fnLines)+3)
	replaced = append(replaced, lines[:startLine-1]...)
	replaced = append(replaced, callLine)
	replaced = append(replaced, lines[endLine:]...)

	insertIdx := findEnclosingTopLevelLine(replaced, startLine-1)
	finalLines := make([]string, 0, len(replaced)+len(fnLines)+2)
	finalLines = append(finalLines, replaced[:insertIdx]...)
	finalLines = append(finalLines, fnLines...)
	finalLines = append(finalLines, "")
	finalLines = append(finalLines, replaced[insertIdx:]...)

	return &RefactorResult{
		Content:      strings.Join(finalLines, "\n"),
		Summary:      fmt.Sprintf("Extracted %s(%s)", newName, strings.Join(params, ", ")),
		Params:       params,
		Returns:      returns,
		InsertedLine: insertIdx + 1,
	}, nil
}

// ExtractVariable extracts a selected expression on 1-based line1 [startCol0, endCol0) into a local variable.
func (s *Service) ExtractVariable(
	language string,
	content string,
	line1 int,
	startCol0 int,
	endCol0 int,
	varName string,
) (*RefactorResult, error) {
	varName = strings.TrimSpace(varName)
	if varName == "" || !identTokenRe.MatchString(varName) {
		return nil, errors.New("invalid variable name")
	}

	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if line1 < 1 || line1 > len(lines) {
		return nil, errors.New("line out of range")
	}
	line := lines[line1-1]
	if startCol0 < 0 || endCol0 <= startCol0 || endCol0 > len(line) {
		return nil, errors.New("select an expression to extract")
	}

	expr := strings.TrimSpace(line[startCol0:endCol0])
	if expr == "" {
		return nil, errors.New("selected expression is empty")
	}
	indent := leadingWhitespace(line)

	var decl string
	switch language {
	case "python":
		decl = fmt.Sprintf("%s%s = %s", indent, varName, expr)
	case "go":
		decl = fmt.Sprintf("%s%s := %s", indent, varName, expr)
	case "rust":
		decl = fmt.Sprintf("%slet %s = %s;", indent, varName, expr)
	default:
		decl = fmt.Sprintf("%sconst %s = %s;", indent, varName, expr)
	}

	newLine := line[:startCol0] + varName + line[endCol0:]
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:line1-1]...)
	out = append(out, decl)
	out = append(out, newLine)
	out = append(out, lines[line1:]...)

	return &RefactorResult{
		Content:      strings.Join(out, "\n"),
		Summary:      fmt.Sprintf("Extracted variable %s", varName),
		InsertedLine: line1,
	}, nil
}

// MoveSymbolToFile moves a top-level class/function/struct starting at 1-based startLine from sourceFile
// into targetRelPath (creating the file if needed) and inserts an import back into sourceFile.
func (s *Service) MoveSymbolToFile(
	workspaceRoot string,
	language string,
	sourceFile string,
	targetRelPath string,
	symbolName string,
	startLine int,
) (*RefactorResult, error) {
	if workspaceRoot == "" || sourceFile == "" {
		return nil, errors.New("missing workspace or source file")
	}
	targetRelPath = strings.TrimSpace(filepath.ToSlash(targetRelPath))
	if targetRelPath == "" {
		return nil, errors.New("target file path is required")
	}
	targetAbs := filepath.Join(workspaceRoot, filepath.FromSlash(targetRelPath))
	if filepath.Clean(targetAbs) == filepath.Clean(sourceFile) {
		return nil, errors.New("target file must be different from source file")
	}

	rawSrc, err := os.ReadFile(sourceFile)
	if err != nil {
		return nil, err
	}
	srcLines := strings.Split(strings.ReplaceAll(string(rawSrc), "\r\n", "\n"), "\n")
	if startLine < 1 || startLine > len(srcLines) {
		return nil, errors.New("start line out of range")
	}

	blockStart, blockEnd := detectTopLevelBlock(language, srcLines, startLine-1)
	block := append([]string(nil), srcLines[blockStart:blockEnd]...)
	if len(block) == 0 {
		return nil, errors.New("could not detect symbol block at cursor")
	}

	// Ensure target file exists (create parent dirs if needed) and append symbol block cleanly.
	if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
		return nil, err
	}
	existingTarget := ""
	if b, err := os.ReadFile(targetAbs); err == nil {
		existingTarget = strings.ReplaceAll(string(b), "\r\n", "\n")
	} else if language == "go" {
		pkg := filepath.Base(filepath.Dir(targetAbs))
		existingTarget = fmt.Sprintf("package %s\n", pkg)
	}

	var targetBuilder strings.Builder
	targetBuilder.WriteString(strings.TrimRight(existingTarget, "\n"))
	if targetBuilder.Len() > 0 {
		targetBuilder.WriteString("\n\n")
	}
	targetBuilder.WriteString(strings.Join(block, "\n"))
	targetBuilder.WriteString("\n")
	if err := os.WriteFile(targetAbs, []byte(targetBuilder.String()), 0o644); err != nil {
		return nil, err
	}

	// Remove block from sourceFile and add import if symbol is referenced elsewhere in sourceFile.
	remLines := make([]string, 0, len(srcLines)-(blockEnd-blockStart))
	remLines = append(remLines, srcLines[:blockStart]...)
	remLines = append(remLines, srcLines[blockEnd:]...)
	updatedSrc := strings.Join(remLines, "\n")

	if symbolName != "" && containsIdent(updatedSrc, symbolName) {
		stmt, _ := buildImportStatement(workspaceRoot, language, sourceFile, targetAbs, symbolName)
		if stmt != "" && !strings.Contains(updatedSrc, stmt) {
			insLine := findImportInsertLine(language, updatedSrc)
			updatedSrc = applyEditsToString(updatedSrc, []FileTextEdit{
				{FilePath: sourceFile, StartLine: insLine, StartCol: 0, EndLine: insLine, EndCol: 0, NewText: stmt + "\n"},
			})
		}
	}

	if err := os.WriteFile(sourceFile, []byte(updatedSrc), 0o644); err != nil {
		return nil, err
	}

	return &RefactorResult{
		Content:       updatedSrc,
		Summary:       fmt.Sprintf("Moved %s to %s", symbolName, targetRelPath),
		ModifiedFiles: []string{sourceFile, targetAbs},
	}, nil
}

func inferExtractSignature(language string, before string, sel string, after string) ([]string, []string) {
	definedBefore := extractDefinedIdents(before)
	assignedInSel := extractAssignedIdents(language, sel)
	usedInSel := extractReferencedIdents(sel)
	usedAfter := extractReferencedIdents(after)

	var params []string
	for id := range usedInSel {
		if commonKeywords[id] {
			continue
		}
		if definedBefore[id] && !assignedInSel[id] {
			params = append(params, id)
		}
	}
	sort.Strings(params)

	var returns []string
	for id := range assignedInSel {
		if commonKeywords[id] {
			continue
		}
		if usedAfter[id] {
			returns = append(returns, id)
		}
	}
	sort.Strings(returns)
	return params, returns
}

var (
	pyAssignRe  = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*(?::[^=]+)?=\s*[^=]`)
	goAssignRe  = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:=`)
	jsAssignRe  = regexp.MustCompile(`^\s*(?:const|let|var)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rsAssignRe  = regexp.MustCompile(`^\s*let\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	paramDeclRe = regexp.MustCompile(`\(([^)]*)\)`)
)

func extractAssignedIdents(language string, text string) map[string]bool {
	out := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		var m []string
		switch language {
		case "python":
			m = pyAssignRe.FindStringSubmatch(line)
		case "go":
			m = goAssignRe.FindStringSubmatch(line)
		case "rust":
			m = rsAssignRe.FindStringSubmatch(line)
		default:
			m = jsAssignRe.FindStringSubmatch(line)
		}
		if len(m) > 1 {
			out[m[1]] = true
		}
	}
	return out
}

func extractDefinedIdents(text string) map[string]bool {
	out := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		for _, re := range []*regexp.Regexp{pyAssignRe, goAssignRe, jsAssignRe, rsAssignRe} {
			if m := re.FindStringSubmatch(line); len(m) > 1 {
				out[m[1]] = true
			}
		}
		tr := strings.TrimSpace(line)
		if strings.HasPrefix(tr, "def ") || strings.HasPrefix(tr, "async def ") ||
			strings.HasPrefix(tr, "func ") || strings.HasPrefix(tr, "function ") || strings.HasPrefix(tr, "fn ") {
			if pm := paramDeclRe.FindStringSubmatch(tr); len(pm) > 1 {
				for _, seg := range strings.Split(pm[1], ",") {
					seg = strings.TrimSpace(seg)
					if seg == "" {
						continue
					}
					tok := identTokenRe.FindString(seg)
					if tok != "" && !commonKeywords[tok] {
						out[tok] = true
					}
				}
			}
		}
	}
	return out
}

func extractReferencedIdents(text string) map[string]bool {
	out := make(map[string]bool)
	for _, tok := range identTokenRe.FindAllString(text, -1) {
		if !commonKeywords[tok] {
			out[tok] = true
		}
	}
	return out
}

func detectMinIndent(lines []string) string {
	min := ""
	first := true
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := leadingWhitespace(l)
		if first || len(ind) < len(min) {
			min = ind
			first = false
		}
	}
	return min
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func detectIndentUnit(lines []string, sample string) string {
	if strings.Contains(sample, "\t") {
		return "\t"
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "\t") {
			return "\t"
		}
		if strings.HasPrefix(l, "    ") {
			return "    "
		}
	}
	return "  "
}

func dedentLines(lines []string, prefix string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimPrefix(l, prefix)
	}
	return out
}

func findEnclosingTopLevelLine(lines []string, fromIdx int) int {
	for i := fromIdx; i >= 0; i-- {
		tr := strings.TrimSpace(lines[i])
		if tr == "" {
			continue
		}
		if leadingWhitespace(lines[i]) == "" {
			if strings.HasPrefix(tr, "def ") || strings.HasPrefix(tr, "async def ") ||
				strings.HasPrefix(tr, "class ") || strings.HasPrefix(tr, "func ") ||
				strings.HasPrefix(tr, "function ") || strings.HasPrefix(tr, "export ") ||
				strings.HasPrefix(tr, "fn ") || strings.HasPrefix(tr, "pub fn ") {
				return i
			}
		}
	}
	return 0
}

func detectTopLevelBlock(language string, lines []string, startIdx int) (int, int) {
	// Include leading decorators/comments attached directly above the symbol (e.g. @decorator or // comment)
	s := startIdx
	for s > 0 {
		prev := strings.TrimSpace(lines[s-1])
		if strings.HasPrefix(prev, "@") || strings.HasPrefix(prev, "//") || strings.HasPrefix(prev, "#") {
			s--
		} else {
			break
		}
	}

	if language == "python" {
		baseIndent := len(leadingWhitespace(lines[startIdx]))
		e := startIdx + 1
		for e < len(lines) {
			if strings.TrimSpace(lines[e]) == "" {
				e++
				continue
			}
			if len(leadingWhitespace(lines[e])) <= baseIndent {
				break
			}
			e++
		}
		for e > startIdx+1 && strings.TrimSpace(lines[e-1]) == "" {
			e--
		}
		return s, e
	}

	// Brace-delimited languages (Go, TS, JS, Rust)
	depth := 0
	opened := false
	e := startIdx
	for e < len(lines) {
		for _, ch := range lines[e] {
			if ch == '{' {
				depth++
				opened = true
			} else if ch == '}' {
				depth--
			}
		}
		e++
		if opened && depth <= 0 {
			break
		}
	}
	return s, e
}
