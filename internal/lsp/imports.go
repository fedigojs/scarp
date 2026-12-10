package lsp

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// WorkspaceSymbolEntry represents a function, method, class, or type found across the workspace
// (used by PyCharm-style Double Shift Search Everywhere -> All / Symbols).
type WorkspaceSymbolEntry struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // "function" | "method" | "class" | "type" | "const"
	Detail   string `json:"detail"`
	FilePath string `json:"filePath"`
	RelPath  string `json:"relPath"`
	Line     int    `json:"line"` // 1-based
	Col      int    `json:"col"`  // 1-based
}

// resolveImportedChain traces `symbol` along an arbitrary qualifier chain (e.g. `features.document_hub.create_unbound_document`
// -> chain=["features","document_hub"], symbol="create_unbound_document") through imports, packages, re-exports,
// and class/object attributes down to the root file where `symbol` is defined!
func resolveImportedChain(workspaceRoot, filePath, language, symbol string, chain []string) *ReferenceLocation {
	visited := make(map[string]bool)
	if len(chain) <= 1 {
		qual := ""
		if len(chain) == 1 {
			qual = chain[0]
		}
		return resolveImportedRec(workspaceRoot, filePath, language, symbol, qual, visited, 0)
	}

	// Multi-segment chain like `features.document_hub.create_unbound_document`:
	// Step 1: resolve chain[0] (e.g. `features`) to its defining file/module/class,
	// Step 2: advance through chain[1:] (`document_hub`),
	// Step 3: resolve final `symbol` (`create_unbound_document`) inside that target!
	fam := languageFamily(language)
	if fam == "" {
		fam = fileFamilyFromExt(filePath)
	}
	if fam == "python" {
		if loc := resolvePythonChain(workspaceRoot, filepath.Clean(filePath), chain, symbol, visited, 0); loc != nil {
			return loc
		}
	}
	// Fallback: try resolving the last qualifier directly if imported in the file.
	return resolveImportedRec(workspaceRoot, filePath, language, symbol, chain[len(chain)-1], visited, 0)
}

// resolvePythonChain steps through `chain[0] -> chain[1] -> ... -> symbol` starting from `fromFile`.
func resolvePythonChain(
	workspaceRoot, fromFile string,
	chain []string,
	symbol string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	if depth > 6 || len(chain) == 0 {
		return nil
	}
	key := fromFile + "::chain::" + strings.Join(chain, ".") + "." + symbol
	if visited[key] {
		return nil
	}
	visited[key] = true

	data, err := os.ReadFile(fromFile)
	if err != nil {
		return nil
	}
	content := string(data)
	head := chain[0]
	rest := chain[1:]

	// Helper: given a candidate module/file that defines `head`, advance into `rest` + `symbol`.
	advanceIntoFile := func(targetFile string) *ReferenceLocation {
		// Case A: `targetFile` is a package `__init__.py` or module -> check submodule `<dir>/<next>.py` or `<dir>/<next>/__init__.py`
		nextSeg := symbol
		if len(rest) > 0 {
			nextSeg = rest[0]
		}
		targetDir := filepath.Dir(targetFile)
		if filepath.Base(targetFile) == "__init__.py" {
			subPy := filepath.Join(targetDir, nextSeg+".py")
			subInit := filepath.Join(targetDir, nextSeg, "__init__.py")
			for _, sub := range []string{subPy, subInit} {
				if fi, stErr := os.Stat(sub); stErr == nil && !fi.IsDir() {
					if len(rest) == 0 {
						if loc := findDefinitionInFile(workspaceRoot, sub, "python", symbol); loc != nil {
							return loc
						}
						if loc := resolveImportedRec(workspaceRoot, sub, "python", symbol, "", visited, depth+1); loc != nil {
							return loc
						}
					} else if len(rest) == 1 {
						if loc := findDefinitionInFile(workspaceRoot, sub, "python", symbol); loc != nil {
							return loc
						}
						if loc := resolveImportedRec(workspaceRoot, sub, "python", symbol, "", visited, depth+1); loc != nil {
							return loc
						}
						// Also check `<subDir>/<symbol>.py` when `sub` is `<next>/__init__.py`!
						if filepath.Base(sub) == "__init__.py" {
							leafPy := filepath.Join(filepath.Dir(sub), symbol+".py")
							if fi2, err2 := os.Stat(leafPy); err2 == nil && !fi2.IsDir() {
								if loc := findDefinitionInFile(workspaceRoot, leafPy, "python", symbol); loc != nil {
									return loc
								}
							}
						}
					} else {
						if loc := resolvePythonChain(workspaceRoot, sub, rest[1:], symbol, visited, depth+1); loc != nil {
							return loc
						}
					}
				}
			}
		}

		// Case B: Inside `targetFile`, `rest` (or `symbol`) may be imported / re-exported / assigned as an object instance!
		if len(rest) == 0 {
			if loc := findDefinitionInFile(workspaceRoot, targetFile, "python", symbol); loc != nil {
				return loc
			}
			return resolveImportedRec(workspaceRoot, targetFile, "python", symbol, "", visited, depth+1)
		}
		if loc := resolvePythonChain(workspaceRoot, targetFile, rest, symbol, visited, depth+1); loc != nil {
			return loc
		}

		// Case C: `head` inside `targetFile` is assigned to a class instance (`features = Features()` or `document_hub = DocumentHub()`)
		// or type-annotated (`document_hub: DocumentHubService`). Follow that class type!
		if typeName := findPythonAssignedType(targetFile, head); typeName != "" {
			if typeLoc := resolveImportedRec(workspaceRoot, targetFile, "python", typeName, "", visited, depth+1); typeLoc != nil {
				if loc := resolvePythonChain(workspaceRoot, typeLoc.FilePath, rest, symbol, visited, depth+1); loc != nil {
					return loc
				}
			}
			// Maybe the class is defined right inside `targetFile`!
			if findDefinitionInFile(workspaceRoot, targetFile, "python", typeName) != nil {
				if loc := resolvePythonChain(workspaceRoot, targetFile, rest, symbol, visited, depth+1); loc != nil {
					return loc
				}
			}
		}
		return nil
	}

	// 1. Check `from pkg.mod import ..., head [as ...]`
	for _, m := range rePyFromImport.FindAllStringSubmatch(content, -1) {
		modSpec := strings.TrimSpace(m[1])
		namesBlock := m[2]
		if namesBlock == "" {
			namesBlock = m[3]
		}
		namesBlock = strings.ReplaceAll(namesBlock, "\\\n", " ")
		namesBlock = strings.ReplaceAll(namesBlock, "\n", " ")
		for _, part := range strings.Split(namesBlock, ",") {
			part = strings.TrimSpace(part)
			if part == "" || part == "*" {
				continue
			}
			origName := part
			localName := part
			if fields := strings.Fields(part); len(fields) == 3 && fields[1] == "as" {
				origName = fields[0]
				localName = fields[2]
			}
			if localName != head {
				continue
			}
			// Try both `modSpec.origName` as a submodule AND `modSpec` as a module containing `origName`!
			subMod := modSpec
			if subMod == "" || strings.HasSuffix(subMod, ".") {
				subMod = subMod + origName
			} else {
				subMod = subMod + "." + origName
			}
			for _, cand := range resolvePythonModuleFiles(workspaceRoot, fromFile, subMod, "") {
				if loc := advanceIntoFile(cand); loc != nil {
					return loc
				}
			}
			for _, cand := range resolvePythonModuleFiles(workspaceRoot, fromFile, modSpec, origName) {
				if loc := advanceIntoFile(cand); loc != nil {
					return loc
				}
			}
		}
	}

	// 2. Check `import pkg.mod as head`
	for _, m := range rePyImport.FindAllStringSubmatch(content, -1) {
		for _, part := range strings.Split(m[1], ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			modPath := part
			localName := part
			if fields := strings.Fields(part); len(fields) == 3 && fields[1] == "as" {
				modPath = fields[0]
				localName = fields[2]
			} else if dot := strings.LastIndex(part, "."); dot != -1 {
				localName = part[dot+1:]
			}
			if localName == head || modPath == head {
				for _, cand := range resolvePythonModuleFiles(workspaceRoot, fromFile, modPath, "") {
					if loc := advanceIntoFile(cand); loc != nil {
						return loc
					}
				}
			}
		}
	}

	// 3. Check local attribute / assignment inside `fromFile` (e.g. `features = Features()` or `document_hub: DocumentHub = ...`)
	if typeName := findPythonAssignedType(fromFile, head); typeName != "" {
		if typeLoc := resolveImportedRec(workspaceRoot, fromFile, "python", typeName, "", visited, depth+1); typeLoc != nil {
			if len(rest) == 0 {
				if loc := findDefinitionInFile(workspaceRoot, typeLoc.FilePath, "python", symbol); loc != nil {
					return loc
				}
			} else if loc := resolvePythonChain(workspaceRoot, typeLoc.FilePath, rest, symbol, visited, depth+1); loc != nil {
				return loc
			}
		}
		if findDefinitionInFile(workspaceRoot, fromFile, "python", typeName) != nil {
			if len(rest) == 0 {
				if loc := findDefinitionInFile(workspaceRoot, fromFile, "python", symbol); loc != nil {
					return loc
				}
			} else if loc := resolvePythonChain(workspaceRoot, fromFile, rest, symbol, visited, depth+1); loc != nil {
				return loc
			}
		}
	}

	return nil
}

// findPythonAssignedType extracts `ClassName` from lines like:
//   `features = Features()`
//   `self.document_hub = DocumentHubService(...)`
//   `document_hub: DocumentHubService = ...`
func findPythonAssignedType(filePath, varName string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	q := regexp.QuoteMeta(varName)
	pats := []*regexp.Regexp{
		regexp.MustCompile(`(?m)^\s*(?:self\.)?` + q + `\s*:\s*([A-Z][\w]*)`),
		regexp.MustCompile(`(?m)^\s*(?:self\.)?` + q + `\s*=\s*([A-Z][\w]*)\s*\(`),
		regexp.MustCompile(`(?m)^\s*(?:self\.)?` + q + `\s*=\s*([A-Za-z_][\w]*)\s*$`),
	}
	for _, re := range pats {
		if m := re.FindSubmatch(data); len(m) > 1 {
			cand := string(m[1])
			if cand != varName && !navKeywords[cand] {
				return cand
			}
		}
	}
	return ""
}

func resolveImportedRec(
	workspaceRoot, filePath, language, symbol, qualifier string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	if depth > 4 {
		return nil
	}
	cleanFile := filepath.Clean(filePath)
	visitKey := cleanFile + "::" + qualifier + "." + symbol
	if visited[visitKey] {
		return nil
	}
	visited[visitKey] = true

	data, err := os.ReadFile(cleanFile)
	if err != nil {
		return nil
	}
	content := string(data)
	fam := languageFamily(language)
	if fam == "" {
		fam = fileFamilyFromExt(cleanFile)
	}

	switch fam {
	case "python":
		return resolvePythonImport(workspaceRoot, cleanFile, content, symbol, qualifier, visited, depth)
	case "jsts":
		return resolveJSTSImport(workspaceRoot, cleanFile, content, symbol, qualifier, visited, depth)
	case "go":
		return resolveGoImport(workspaceRoot, cleanFile, content, symbol, qualifier)
	default:
		return nil
	}
}

// findDefinitionInFile searches for the declaration of `symbol` inside a single file.
func findDefinitionInFile(workspaceRoot, fp, fam, symbol string) *ReferenceLocation {
	data, err := os.ReadFile(fp)
	if err != nil {
		return nil
	}
	patterns := buildDefPatterns(symbol, fam)
	lines := strings.Split(string(data), "\n")
	for idx, line := range lines {
		if !strings.Contains(line, symbol) {
			continue
		}
		for _, re := range patterns {
			if re.MatchString(line) {
				col := strings.Index(line, symbol) + 1
				if col < 1 {
					col = 1
				}
				rel := fp
				if r, rErr := filepath.Rel(workspaceRoot, fp); rErr == nil {
					rel = filepath.ToSlash(r)
				}
				return &ReferenceLocation{
					FilePath: fp,
					RelPath:  rel,
					Line:     idx + 1,
					Col:      col,
					Preview:  strings.TrimSpace(line),
				}
			}
		}
	}
	return nil
}

// ==================== Python Import Resolution ====================

var (
	rePyFromImport = regexp.MustCompile(`(?m)^\s*from\s+(\.*[\w.]*)\s+import\s+(?:\(([^)]*)\)|([^\n#]+))`)
	rePyImport     = regexp.MustCompile(`(?m)^\s*import\s+([^\n#]+)`)
)

func resolvePythonImport(
	workspaceRoot, filePath, content, symbol, qualifier string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	// Case 1: `from pkg.mod import Foo` or `from pkg.mod import Foo as Bar`
	for _, m := range rePyFromImport.FindAllStringSubmatch(content, -1) {
		modSpec := strings.TrimSpace(m[1])
		namesBlock := m[2]
		if namesBlock == "" {
			namesBlock = m[3]
		}
		namesBlock = strings.ReplaceAll(namesBlock, "\\\n", " ")
		namesBlock = strings.ReplaceAll(namesBlock, "\n", " ")
		for _, part := range strings.Split(namesBlock, ",") {
			part = strings.TrimSpace(part)
			if part == "" || part == "*" {
				continue
			}
			origName := part
			localName := part
			if fields := strings.Fields(part); len(fields) == 3 && fields[1] == "as" {
				origName = fields[0]
				localName = fields[2]
			}

			// Direct match: `from x.y import symbol` (or `as symbol`)
			if qualifier == "" && localName == symbol {
				if loc := resolvePythonModuleAndSymbol(workspaceRoot, filePath, modSpec, origName, visited, depth); loc != nil {
					return loc
				}
			}
			// Qualified match: `from x import mod` then `mod.symbol`
			if qualifier != "" && localName == qualifier {
				subMod := modSpec
				if subMod == "" || strings.HasSuffix(subMod, ".") {
					subMod = subMod + origName
				} else {
					subMod = subMod + "." + origName
				}
				if loc := resolvePythonModuleAndSymbol(workspaceRoot, filePath, subMod, symbol, visited, depth); loc != nil {
					return loc
				}
			}
		}
	}

	// Case 2: `import a.b.c as alias` -> `alias.symbol` or `a.b.c.symbol`
	if qualifier != "" {
		for _, m := range rePyImport.FindAllStringSubmatch(content, -1) {
			for _, part := range strings.Split(m[1], ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				modPath := part
				localName := part
				if fields := strings.Fields(part); len(fields) == 3 && fields[1] == "as" {
					modPath = fields[0]
					localName = fields[2]
				} else if dot := strings.LastIndex(part, "."); dot != -1 {
					localName = part[dot+1:]
				}
				if localName == qualifier || modPath == qualifier {
					if loc := resolvePythonModuleAndSymbol(workspaceRoot, filePath, modPath, symbol, visited, depth); loc != nil {
						return loc
					}
				}
			}
		}
	}

	return nil
}

func resolvePythonModuleAndSymbol(
	workspaceRoot, fromFile, modSpec, origSymbol string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	candidates := resolvePythonModuleFiles(workspaceRoot, fromFile, modSpec, origSymbol)
	for _, cand := range candidates {
		// 1. Check if the symbol is defined directly in this file.
		if loc := findDefinitionInFile(workspaceRoot, cand, "python", origSymbol); loc != nil {
			return loc
		}
		// 2. Follow re-exports (e.g., __init__.py doing `from .impl import origSymbol`).
		if loc := resolveImportedRec(workspaceRoot, cand, "python", origSymbol, "", visited, depth+1); loc != nil {
			return loc
		}
	}
	// If `from pkg import submod` and `submod.py` itself is the module being imported:
	for _, cand := range candidates {
		if strings.TrimSuffix(filepath.Base(cand), ".py") == origSymbol {
			rel := cand
			if r, err := filepath.Rel(workspaceRoot, cand); err == nil {
				rel = filepath.ToSlash(r)
			}
			return &ReferenceLocation{
				FilePath: cand,
				RelPath:  rel,
				Line:     1,
				Col:      1,
				Preview:  readSingleLine(cand, 1),
			}
		}
	}
	return nil
}

func resolvePythonModuleFiles(workspaceRoot, fromFile, modSpec, origSymbol string) []string {
	var results []string
	seen := make(map[string]bool)
	addIfExists := func(p string) {
		p = filepath.Clean(p)
		if seen[p] {
			return
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			seen[p] = true
			results = append(results, p)
		}
	}

	// Relative import: `.foo`, `..bar.baz`, `.`
	if strings.HasPrefix(modSpec, ".") {
		dots := 0
		for dots < len(modSpec) && modSpec[dots] == '.' {
			dots++
		}
		rest := modSpec[dots:]
		baseDir := filepath.Dir(fromFile)
		for i := 1; i < dots; i++ {
			baseDir = filepath.Dir(baseDir)
		}
		relParts := []string{}
		if rest != "" {
			relParts = strings.Split(rest, ".")
		}
		targetBase := filepath.Join(append([]string{baseDir}, relParts...)...)
		if rest != "" {
			addIfExists(targetBase + ".py")
			addIfExists(filepath.Join(targetBase, "__init__.py"))
		}
		if origSymbol != "" {
			addIfExists(filepath.Join(targetBase, origSymbol+".py"))
			addIfExists(filepath.Join(targetBase, origSymbol, "__init__.py"))
		}
		return results
	}

	// Absolute import: try roots walking up from current file to workspaceRoot, plus `<root>/src`!
	relParts := strings.Split(modSpec, ".")
	searchRoots := collectPythonRoots(workspaceRoot, fromFile)
	for _, root := range searchRoots {
		targetBase := filepath.Join(append([]string{root}, relParts...)...)
		addIfExists(targetBase + ".py")
		addIfExists(filepath.Join(targetBase, "__init__.py"))
		if origSymbol != "" {
			addIfExists(filepath.Join(targetBase, origSymbol+".py"))
			addIfExists(filepath.Join(targetBase, origSymbol, "__init__.py"))
		}
	}
	return results
}

func collectPythonRoots(workspaceRoot, fromFile string) []string {
	var roots []string
	seen := make(map[string]bool)
	add := func(d string) {
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			roots = append(roots, d)
		}
	}

	wsClean := filepath.Clean(workspaceRoot)
	cur := filepath.Dir(fromFile)
	for {
		add(cur)
		srcDir := filepath.Join(cur, "src")
		if fi, err := os.Stat(srcDir); err == nil && fi.IsDir() {
			add(srcDir)
		}
		if cur == wsClean || cur == filepath.Dir(cur) {
			break
		}
		cur = filepath.Dir(cur)
	}
	add(wsClean)
	return roots
}

// ==================== JS / TS / TSX / Svelte Import Resolution ====================

var (
	reJSImportNamed   = regexp.MustCompile(`(?ms)^\s*import\s+(?:type\s+)?\{([^}]*)\}\s*from\s*["']([^"']+)["']`)
	reJSImportDefault = regexp.MustCompile(`(?m)^\s*import\s+(?:type\s+)?([A-Za-z_$][\w$]*)\s*(?:,\s*\{([^}]*)\})?\s*from\s*["']([^"']+)["']`)
	reJSImportNS      = regexp.MustCompile(`(?m)^\s*import\s+\*\s+as\s+([A-Za-z_$][\w$]*)\s+from\s*["']([^"']+)["']`)
	reJSReexportNamed = regexp.MustCompile(`(?ms)^\s*export\s+(?:type\s+)?\{([^}]*)\}\s*from\s*["']([^"']+)["']`)
	reJSReexportStar  = regexp.MustCompile(`(?m)^\s*export\s+\*\s+from\s*["']([^"']+)["']`)
)

func resolveJSTSImport(
	workspaceRoot, filePath, content, symbol, qualifier string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	// Helper to parse `{ a, b as c }`
	findInBraces := func(block string, want string) (string, bool) {
		for _, part := range strings.Split(block, ",") {
			part = strings.TrimSpace(part)
			part = strings.TrimPrefix(part, "type ")
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			orig := part
			local := part
			if fields := strings.Fields(part); len(fields) == 3 && fields[1] == "as" {
				orig = fields[0]
				local = fields[2]
			}
			if local == want {
				return orig, true
			}
		}
		return "", false
	}

	// 1. Named imports: `import { Foo, Bar as Baz } from './mod'`
	if qualifier == "" {
		for _, m := range reJSImportNamed.FindAllStringSubmatch(content, -1) {
			if orig, ok := findInBraces(m[1], symbol); ok {
				if loc := resolveJSTSTarget(workspaceRoot, filePath, m[2], orig, visited, depth); loc != nil {
					return loc
				}
			}
		}
	}

	// 2. Default (+ optional named) imports: `import Foo, { Bar } from './mod'`
	for _, m := range reJSImportDefault.FindAllStringSubmatch(content, -1) {
		defName := m[1]
		namedBlock := m[2]
		spec := m[3]
		if qualifier == "" && defName == symbol {
			if loc := resolveJSTSTarget(workspaceRoot, filePath, spec, symbol, visited, depth); loc != nil {
				return loc
			}
			// Default export might have another name or be a Svelte component -> jump to target file!
			if fp := resolveJSTSFile(workspaceRoot, filePath, spec); fp != "" {
				return fileTopLocation(workspaceRoot, fp)
			}
		}
		if qualifier != "" && defName == qualifier {
			if loc := resolveJSTSTarget(workspaceRoot, filePath, spec, symbol, visited, depth); loc != nil {
				return loc
			}
		}
		if qualifier == "" && namedBlock != "" {
			if orig, ok := findInBraces(namedBlock, symbol); ok {
				if loc := resolveJSTSTarget(workspaceRoot, filePath, spec, orig, visited, depth); loc != nil {
					return loc
				}
			}
		}
	}

	// 3. Namespace import: `import * as api from './api'` -> `api.syncOrders`
	if qualifier != "" {
		for _, m := range reJSImportNS.FindAllStringSubmatch(content, -1) {
			if m[1] == qualifier {
				if loc := resolveJSTSTarget(workspaceRoot, filePath, m[2], symbol, visited, depth); loc != nil {
					return loc
				}
			}
		}
	}

	// 4. Re-exports (when traversing barrel files like `index.ts`):
	if depth > 0 && qualifier == "" {
		for _, m := range reJSReexportNamed.FindAllStringSubmatch(content, -1) {
			if orig, ok := findInBraces(m[1], symbol); ok {
				if loc := resolveJSTSTarget(workspaceRoot, filePath, m[2], orig, visited, depth); loc != nil {
					return loc
				}
			}
		}
		for _, m := range reJSReexportStar.FindAllStringSubmatch(content, -1) {
			if loc := resolveJSTSTarget(workspaceRoot, filePath, m[1], symbol, visited, depth); loc != nil {
				return loc
			}
		}
	}

	return nil
}

func resolveJSTSTarget(
	workspaceRoot, fromFile, spec, origSymbol string,
	visited map[string]bool,
	depth int,
) *ReferenceLocation {
	targetFile := resolveJSTSFile(workspaceRoot, fromFile, spec)
	if targetFile == "" {
		return nil
	}
	if loc := findDefinitionInFile(workspaceRoot, targetFile, "jsts", origSymbol); loc != nil {
		return loc
	}
	// Follow re-exports in barrel files (`index.ts`)
	if loc := resolveImportedRec(workspaceRoot, targetFile, "typescript", origSymbol, "", visited, depth+1); loc != nil {
		return loc
	}
	return nil
}

func fileTopLocation(workspaceRoot, fp string) *ReferenceLocation {
	rel := fp
	if r, err := filepath.Rel(workspaceRoot, fp); err == nil {
		rel = filepath.ToSlash(r)
	}
	return &ReferenceLocation{
		FilePath: fp,
		RelPath:  rel,
		Line:     1,
		Col:      1,
		Preview:  readSingleLine(fp, 1),
	}
}

func resolveJSTSFile(workspaceRoot, fromFile, spec string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	exts := []string{"", ".ts", ".tsx", ".js", ".jsx", ".svelte", ".mts", ".mjs"}
	tryBase := func(base string) string {
		for _, ext := range exts {
			cand := base + ext
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				return filepath.Clean(cand)
			}
		}
		// Directory index file
		for _, idxName := range []string{"index.ts", "index.tsx", "index.js", "index.jsx"} {
			cand := filepath.Join(base, idxName)
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				return filepath.Clean(cand)
			}
		}
		return ""
	}

	// Relative import `./` or `../`
	if strings.HasPrefix(spec, ".") {
		return tryBase(filepath.Join(filepath.Dir(fromFile), spec))
	}

	// Check nearest tsconfig.json / jsconfig.json (`baseUrl`, `paths`) and common `@/` -> `src/` aliases!
	tsDir := findNearestFileDir(workspaceRoot, fromFile, "tsconfig.json", "jsconfig.json", "package.json")
	if tsDir != "" {
		if resolved := resolveViaTSConfig(tsDir, spec, tryBase); resolved != "" {
			return resolved
		}
		// Common fallback aliases (`@/...`, `~/...`, `src/...`, `entities/...`, `shared/...`)
		stripped := strings.TrimPrefix(strings.TrimPrefix(spec, "@/"), "~/")
		for _, root := range []string{filepath.Join(tsDir, "src"), tsDir} {
			if fp := tryBase(filepath.Join(root, stripped)); fp != "" {
				return fp
			}
		}
	}
	return ""
}

func findNearestFileDir(workspaceRoot, fromFile string, names ...string) string {
	wsClean := filepath.Clean(workspaceRoot)
	cur := filepath.Dir(fromFile)
	for {
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(cur, n)); err == nil && !fi.IsDir() {
				return cur
			}
		}
		if cur == wsClean || cur == filepath.Dir(cur) {
			break
		}
		cur = filepath.Dir(cur)
	}
	return ""
}

var reJSONComments = regexp.MustCompile(`(?m)//.*$`)

func resolveViaTSConfig(tsDir, spec string, tryBase func(string) string) string {
	raw, err := os.ReadFile(filepath.Join(tsDir, "tsconfig.json"))
	if err != nil {
		raw, err = os.ReadFile(filepath.Join(tsDir, "jsconfig.json"))
		if err != nil {
			return ""
		}
	}
	cleaned := reJSONComments.ReplaceAll(raw, nil)
	var cfg struct {
		CompilerOptions struct {
			BaseUrl string              `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if json.Unmarshal(cleaned, &cfg) != nil {
		return ""
	}
	baseDir := tsDir
	if cfg.CompilerOptions.BaseUrl != "" {
		baseDir = filepath.Join(tsDir, cfg.CompilerOptions.BaseUrl)
	}
	for pattern, targets := range cfg.CompilerOptions.Paths {
		if strings.HasSuffix(pattern, "/*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(spec, prefix) {
				rest := strings.TrimPrefix(spec, prefix)
				for _, t := range targets {
					tPrefix := strings.TrimSuffix(t, "*")
					if fp := tryBase(filepath.Join(baseDir, tPrefix+rest)); fp != "" {
						return fp
					}
				}
			}
		} else if pattern == spec {
			for _, t := range targets {
				if fp := tryBase(filepath.Join(baseDir, t)); fp != "" {
					return fp
				}
			}
		}
	}
	if cfg.CompilerOptions.BaseUrl != "" {
		if fp := tryBase(filepath.Join(baseDir, spec)); fp != "" {
			return fp
		}
	}
	return ""
}

// ==================== Go Import & Package Resolution ====================

var (
	reGoImportLine = regexp.MustCompile(`(?m)^\s*(?:([A-Za-z_]\w*)\s+)?"([^"]+)"`)
	reGoModLine    = regexp.MustCompile(`(?m)^\s*module\s+(\S+)`)
)

func resolveGoImport(workspaceRoot, filePath, content, symbol, qualifier string) *ReferenceLocation {
	// Case 1: Unqualified symbol -> check same Go package directory first!
	if qualifier == "" {
		pkgDir := filepath.Dir(filePath)
		entries, err := os.ReadDir(pkgDir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
					continue
				}
				cand := filepath.Join(pkgDir, e.Name())
				if sameCleanPath(cand, filePath) {
					continue
				}
				if loc := findDefinitionInFile(workspaceRoot, cand, "go", symbol); loc != nil {
					return loc
				}
			}
		}
		return nil
	}

	// Case 2: Qualified `pkg.Symbol` -> find matching import path, resolve via nearest go.mod!
	goModDir := findNearestFileDir(workspaceRoot, filePath, "go.mod")
	modName := ""
	if goModDir != "" {
		if raw, err := os.ReadFile(filepath.Join(goModDir, "go.mod")); err == nil {
			if m := reGoModLine.FindSubmatch(raw); len(m) > 1 {
				modName = string(m[1])
			}
		}
	}

	for _, m := range reGoImportLine.FindAllStringSubmatch(content, -1) {
		alias := m[1]
		impPath := m[2]
		pkgName := alias
		if pkgName == "" {
			if slash := strings.LastIndex(impPath, "/"); slash != -1 {
				pkgName = impPath[slash+1:]
			} else {
				pkgName = impPath
			}
		}
		if pkgName != qualifier {
			continue
		}
		// Resolve impPath relative to goModDir
		var targetDir string
		if modName != "" && (impPath == modName || strings.HasPrefix(impPath, modName+"/")) {
			relSub := strings.TrimPrefix(strings.TrimPrefix(impPath, modName), "/")
			targetDir = filepath.Join(goModDir, relSub)
		} else {
			// Fallback: try directly inside workspaceRoot or goModDir
			if goModDir != "" {
				if fi, err := os.Stat(filepath.Join(goModDir, impPath)); err == nil && fi.IsDir() {
					targetDir = filepath.Join(goModDir, impPath)
				}
			}
			if targetDir == "" {
				if fi, err := os.Stat(filepath.Join(workspaceRoot, impPath)); err == nil && fi.IsDir() {
					targetDir = filepath.Join(workspaceRoot, impPath)
				}
			}
		}
		if targetDir == "" {
			continue
		}
		entries, err := os.ReadDir(targetDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			cand := filepath.Join(targetDir, e.Name())
			if loc := findDefinitionInFile(workspaceRoot, cand, "go", symbol); loc != nil {
				return loc
			}
		}
	}
	return nil
}

// ==================== Workspace Symbol Search (Double Shift) ====================

// SearchWorkspaceSymbols scans workspace source files for functions, methods, classes, and types matching `query`.
// Powers PyCharm-style Search Everywhere (Double Shift -> All / Symbols).
func (s *Service) SearchWorkspaceSymbols(workspaceRoot string, query string, limit int) ([]WorkspaceSymbolEntry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []WorkspaceSymbolEntry{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}

	type scoredSym struct {
		entry WorkspaceSymbolEntry
		score int
	}

	var results []scoredSym
	maxFiles := 3000
	filesScanned := 0

	_ = filepath.WalkDir(workspaceRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipNavDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		fam := fileFamilyFromExt(p)
		if fam == "" {
			return nil
		}
		filesScanned++
		if filesScanned > maxFiles {
			return fs.SkipAll
		}
		info, infoErr := d.Info()
		if infoErr != nil || info.Size() > 512*1024 {
			return nil
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		// Fast case-insensitive prefilter before running regex outline
		if !bytes.Contains(bytes.ToLower(data), []byte(q)) {
			return nil
		}

		lang := langFromFamilyAndExt(fam, filepath.Ext(p))
		syms := fallbackOutline(lang, string(data))
		if len(syms) == 0 {
			return nil
		}

		rel := p
		if r, rErr := filepath.Rel(workspaceRoot, p); rErr == nil {
			rel = filepath.ToSlash(r)
		}
		isTest := strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "/tests/") || strings.HasPrefix(filepath.Base(rel), "test_")

		for _, sym := range syms {
			sc := matchSymbolScore(sym.Name, q)
			if sc <= 0 {
				continue
			}
			if isTest {
				sc -= 15
			}
			results = append(results, scoredSym{
				entry: WorkspaceSymbolEntry{
					Name:     sym.Name,
					Kind:     sym.Kind,
					Detail:   sym.Detail,
					FilePath: p,
					RelPath:  rel,
					Line:     sym.Line,
					Col:      sym.Col,
				},
				score: sc,
			})
		}
		return nil
	})

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		if len(results[i].entry.Name) != len(results[j].entry.Name) {
			return len(results[i].entry.Name) < len(results[j].entry.Name)
		}
		return results[i].entry.RelPath < results[j].entry.RelPath
	})

	if len(results) > limit {
		results = results[:limit]
	}
	out := make([]WorkspaceSymbolEntry, 0, len(results))
	for _, r := range results {
		out = append(out, r.entry)
	}
	return out, nil
}

func langFromFamilyAndExt(fam, ext string) string {
	switch fam {
	case "go":
		return "go"
	case "python":
		return "python"
	case "rust":
		return "rust"
	case "jsts":
		if strings.EqualFold(ext, ".svelte") {
			return "svelte"
		}
		return "typescript"
	default:
		return fam
	}
}

func matchSymbolScore(name, qLower string) int {
	lower := strings.ToLower(name)
	if lower == qLower {
		return 1000
	}
	if strings.HasPrefix(lower, qLower) {
		return 750 - len(name)
	}
	if idx := strings.Index(lower, qLower); idx >= 0 {
		bonus := 0
		if idx > 0 && (name[idx-1] == '_' || (name[idx] >= 'A' && name[idx] <= 'Z')) {
			bonus = 120
		}
		return 450 + bonus - idx - len(name)/2
	}
	return 0
}
