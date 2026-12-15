package testrunner

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Static test parsers: one per language. They read source text only (no code of the project is
// executed), so discovery is instant and safe in untrusted repositories. Each returns test items
// with 1-based lines; Kind "func" is a runnable test, "class" a group (class, describe, mod).

// jsSuiteSep joins nested describe titles in a JS test's Suite and ID.
const jsSuiteSep = " > "

var (
	goTestFnRe    = regexp.MustCompile(`^func\s+(Test[A-Za-z0-9_]*|Benchmark[A-Za-z0-9_]+)\s*\(`)
	pyTestClassRe = regexp.MustCompile(`^class\s+(Test[A-Za-z0-9_]*)\s*[\(:]`)
	pyTestFnRe    = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+(test[A-Za-z0-9_]*)\s*\(`)
	jsTestCallRe  = regexp.MustCompile(`^(\s*)(?:it|test)(?:\.(?:only|skip|todo|concurrent|fails))?\s*\(\s*(['"\x60])((?:\\.|[^\\])*?)['"\x60]`)
	jsSuiteCallRe = regexp.MustCompile(`^(\s*)describe(?:\.(?:only|skip|todo|concurrent|sequential))?\s*\(\s*(['"\x60])((?:\\.|[^\\])*?)['"\x60]`)
	rsTestAttrRe  = regexp.MustCompile(`^\s*#\[(?:[A-Za-z_][A-Za-z0-9_]*::)*test(?:\s*\(.*\))?\]`)
	rsFnRe        = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rsModRe       = regexp.MustCompile(`^(\s*)(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
)

// isGoTestFile, isPyTestFile, isJSTestFile and isRustSource say which files a parser looks at.
func isGoTestFile(name string) bool { return strings.HasSuffix(name, "_test.go") }

func isPyTestFile(name string) bool {
	return strings.HasSuffix(name, ".py") && (strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") || name == "tests.py")
}

var jsTestExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts"}

func isJSTestFile(rel string) bool {
	name := filepath.Base(rel)
	ext := filepath.Ext(name)
	known := false
	for _, e := range jsTestExts {
		if ext == e {
			known = true
			break
		}
	}
	if !known {
		return false
	}
	stem := strings.TrimSuffix(name, ext)
	if strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") {
		return true
	}
	return strings.Contains(filepath.ToSlash(rel), "/__tests__/") || strings.HasPrefix(filepath.ToSlash(rel), "__tests__/")
}

func splitLines(content string) []string {
	return strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// parseGo finds TestX/BenchmarkX functions. ID uses the package folder because go test reports
// results per package, and a test name is unique within one.
func parseGo(filePath, content string, withBench bool) []TestItem {
	var items []TestItem
	dir := filepath.Dir(filePath)
	for i, line := range splitLines(content) {
		m := goTestFnRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		name := m[1]
		if strings.HasPrefix(name, "Benchmark") && !withBench {
			continue
		}
		if name != "Test" && strings.HasPrefix(name, "Test") && len(name) > 4 {
			// Test + lowercase letter is not a test for go test (TestingHelper is fine, Testify is not).
			if r := name[4]; r >= 'a' && r <= 'z' {
				continue
			}
		}
		items = append(items, TestItem{
			ID:       dir + "::" + name,
			Name:     name,
			FilePath: filePath,
			Line:     i + 1,
			Kind:     "func",
			Runner:   "go test",
		})
	}
	return items
}

// parsePython finds test classes and test functions/methods (pytest naming rules).
func parsePython(filePath, content string) []TestItem {
	var items []TestItem
	curClass := ""
	for i, line := range splitLines(content) {
		if cm := pyTestClassRe.FindStringSubmatch(line); len(cm) > 1 {
			curClass = cm[1]
			items = append(items, TestItem{
				ID:       filePath + "::" + curClass,
				Name:     curClass,
				Suite:    curClass,
				FilePath: filePath,
				Line:     i + 1,
				Kind:     "class",
				Runner:   "pytest",
			})
			continue
		}
		if line != "" && line[0] != ' ' && line[0] != '\t' && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "@") && !strings.HasPrefix(line, ")") {
			curClass = ""
		}
		fm := pyTestFnRe.FindStringSubmatch(line)
		if len(fm) < 3 {
			continue
		}
		indent, fnName := fm[1], fm[2]
		if len(indent) > 0 && curClass == "" {
			continue // a nested helper def inside a function, not a test
		}
		suite := ""
		id := filePath + "::" + fnName
		if len(indent) > 0 {
			suite = curClass
			id = filePath + "::" + curClass + "::" + fnName
		}
		items = append(items, TestItem{
			ID:       id,
			Name:     fnName,
			Suite:    suite,
			FilePath: filePath,
			Line:     i + 1,
			Kind:     "func",
			Runner:   "pytest",
		})
	}
	return items
}

type openBlock struct {
	indent int
	name   string
}

// popClosed drops blocks that ended before line: a non-blank line indented no deeper than the
// block's own opening line closes it (formatters put the closing brace there).
func popClosed(stack []openBlock, line string) []openBlock {
	if strings.TrimSpace(line) == "" {
		return stack
	}
	ind := indentOf(line)
	for len(stack) > 0 && ind <= stack[len(stack)-1].indent {
		stack = stack[:len(stack)-1]
	}
	return stack
}

func blockNames(stack []openBlock) []string {
	out := make([]string, len(stack))
	for i, b := range stack {
		out[i] = b.name
	}
	return out
}

// jsTestID is the ID of a JS test: the file plus every describe title and the test title.
func jsTestID(filePath string, suites []string, title string) string {
	return filePath + "::" + strings.Join(append(append([]string{}, suites...), title), jsSuiteSep)
}

func unescapeJSString(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parseJS finds describe/it/test calls, tracking nested describes by indentation.
func parseJS(filePath, content, runner string) []TestItem {
	var items []TestItem
	var stack []openBlock
	for i, line := range splitLines(content) {
		stack = popClosed(stack, line)
		if sm := jsSuiteCallRe.FindStringSubmatch(line); len(sm) > 3 {
			title := unescapeJSString(sm[3])
			suites := blockNames(stack)
			items = append(items, TestItem{
				ID:       jsTestID(filePath, suites, title),
				Name:     title,
				Suite:    strings.Join(append(suites, title), jsSuiteSep),
				FilePath: filePath,
				Line:     i + 1,
				Kind:     "class",
				Runner:   runner,
			})
			stack = append(stack, openBlock{indent: len(sm[1]), name: title})
			continue
		}
		if tm := jsTestCallRe.FindStringSubmatch(line); len(tm) > 3 {
			title := unescapeJSString(tm[3])
			suites := blockNames(stack)
			items = append(items, TestItem{
				ID:       jsTestID(filePath, suites, title),
				Name:     title,
				Suite:    strings.Join(suites, jsSuiteSep),
				FilePath: filePath,
				Line:     i + 1,
				Kind:     "func",
				Runner:   runner,
			})
		}
	}
	return items
}

// rustTarget says which cargo test target compiles file and the module path of the file within
// it: ("lib", "net::http") for src/net/http.rs, ("test:api", "") for tests/api.rs. ok is false
// for files cargo does not build as a test target root or module (tests/common/mod.rs).
func rustTarget(crateDir, filePath string) (target, modPath string, ok bool) {
	rel, err := filepath.Rel(crateDir, filePath)
	if err != nil {
		return "", "", false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	modFrom := func(ps []string) string {
		var mods []string
		for i, p := range ps {
			p = strings.TrimSuffix(p, ".rs")
			if i == len(ps)-1 && (p == "mod" || p == "lib" || p == "main") {
				continue
			}
			mods = append(mods, p)
		}
		return strings.Join(mods, "::")
	}
	switch {
	case len(parts) >= 2 && parts[0] == "tests":
		if len(parts) == 2 {
			return "test:" + strings.TrimSuffix(parts[1], ".rs"), "", true
		}
		if len(parts) == 3 && parts[2] == "main.rs" {
			return "test:" + parts[1], "", true
		}
		return "", "", false
	case len(parts) >= 2 && parts[0] == "src":
		if len(parts) >= 3 && parts[1] == "bin" {
			name := strings.TrimSuffix(parts[2], ".rs")
			if len(parts) == 3 {
				return "bin:" + name, "", true
			}
			return "bin:" + name, modFrom(parts[3:]), true
		}
		if len(parts) == 2 && parts[1] == "main.rs" {
			return "bin", "", true
		}
		if len(parts) == 2 && parts[1] == "lib.rs" {
			return "lib", "", true
		}
		if isFile(filepath.Join(crateDir, "src", "lib.rs")) {
			return "lib", modFrom(parts[1:]), true
		}
		return "bin", modFrom(parts[1:]), true
	}
	return "", "", false
}

// rustTestID is the ID of a Rust test: crate folder, cargo target and the test's full path as
// the test binary prints it ("net::tests::parses").
func rustTestID(crateDir, target, path string) string {
	return crateDir + "::" + target + "::" + path
}

// parseRust finds #[test] / #[tokio::test]-style functions and the inline modules around them.
// crateDir is "" when the crate is unknown (editor gutter outside a crate): the IDs are then
// file-based and only the names matter.
func parseRust(crateDir, filePath, content string) []TestItem {
	target, filePathMod := "", ""
	if crateDir != "" {
		t, m, ok := rustTarget(crateDir, filePath)
		if !ok {
			return nil
		}
		target, filePathMod = t, m
	}
	var items []TestItem
	var stack []openBlock
	pendingTest := false
	lines := splitLines(content)
	for i, line := range lines {
		stack = popClosed(stack, line)
		if mm := rsModRe.FindStringSubmatch(line); len(mm) > 2 {
			stack = append(stack, openBlock{indent: len(mm[1]), name: mm[2]})
			continue
		}
		if rsTestAttrRe.MatchString(line) {
			pendingTest = true
			continue
		}
		if !pendingTest {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#[") || strings.HasPrefix(trimmed, "//") || trimmed == "" {
			continue
		}
		pendingTest = false
		fm := rsFnRe.FindStringSubmatch(line)
		if len(fm) < 2 {
			continue
		}
		mods := blockNames(stack)
		if filePathMod != "" {
			mods = append([]string{filePathMod}, mods...)
		}
		suite := strings.Join(mods, "::")
		full := fm[1]
		if suite != "" {
			full = suite + "::" + fm[1]
		}
		id := filePath + "::" + full
		if crateDir != "" {
			id = rustTestID(crateDir, target, full)
		}
		items = append(items, TestItem{
			ID:       id,
			Name:     fm[1],
			Suite:    suite,
			FilePath: filePath,
			Line:     i + 1,
			Kind:     "func",
			Runner:   "cargo test",
		})
	}
	return items
}
