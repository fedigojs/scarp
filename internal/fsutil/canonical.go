package fsutil

import "path/filepath"

// Canonical returns p as an absolute path with symlinks resolved, so two spellings of
// one file compare equal (on macOS /var and /tmp are links to /private/...). Parts that
// do not exist yet are kept as written under the resolved existing parent.
func Canonical(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	var rest []string
	for cur := p; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{real}, rest...)...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// SamePath reports whether a and b name the same file, through symlinks too.
func SamePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	return Canonical(a) == Canonical(b)
}
