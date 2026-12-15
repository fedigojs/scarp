package debug

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"scarp/internal/fsutil"
)

// sourceMap is a decoded Source Map v3: test runners (vitest, jest) run transformed code, so
// breakpoints set on the user's lines must be moved to the generated lines, and paused
// locations moved back.
type sourceMap struct {
	sources []string    // absolute paths
	canon   []string    // sources with symlinks resolved
	lines   [][]segment // generated line -> segments sorted by column
}

type segment struct {
	genCol  int
	src     int // -1 when the segment maps to no source
	srcLine int
	srcCol  int
}

// parseInlineSourceMap decodes a data: URL source map. scriptPath is the generated script's
// path: relative sources are resolved against its folder.
func parseInlineSourceMap(dataURL, scriptPath string) (*sourceMap, error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return nil, errors.New("not an inline source map")
	}
	meta, payload, ok := strings.Cut(dataURL[len("data:"):], ",")
	if !ok {
		return nil, errors.New("bad data URL")
	}
	var raw []byte
	if strings.HasSuffix(meta, ";base64") {
		b, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	} else {
		s, err := url.PathUnescape(payload)
		if err != nil {
			return nil, err
		}
		raw = []byte(s)
	}
	var m struct {
		Version    int      `json:"version"`
		Sources    []string `json:"sources"`
		SourceRoot string   `json:"sourceRoot"`
		Mappings   string   `json:"mappings"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	sm := &sourceMap{}
	base := filepath.Dir(scriptPath)
	for _, s := range m.Sources {
		src := resolveSource(base, m.SourceRoot, s)
		sm.sources = append(sm.sources, src)
		sm.canon = append(sm.canon, fsutil.Canonical(src))
	}
	lines, err := decodeMappings(m.Mappings)
	if err != nil {
		return nil, err
	}
	sm.lines = lines
	return sm, nil
}

func resolveSource(base, root, src string) string {
	if strings.HasPrefix(src, "file://") {
		if u, err := url.Parse(src); err == nil {
			return filepath.Clean(filepath.FromSlash(u.Path))
		}
	}
	if root != "" && !strings.Contains(root, "://") {
		src = strings.TrimSuffix(root, "/") + "/" + src
	}
	if filepath.IsAbs(src) {
		return filepath.Clean(src)
	}
	return filepath.Clean(filepath.Join(base, filepath.FromSlash(src)))
}

const b64chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

var b64index = func() (t [256]int) {
	for i := range t {
		t[i] = -1
	}
	for i := 0; i < len(b64chars); i++ {
		t[b64chars[i]] = i
	}
	return
}()

// decodeMappings decodes the VLQ "mappings" field into segments per generated line.
func decodeMappings(s string) ([][]segment, error) {
	var lines [][]segment
	var cur []segment
	src, srcLine, srcCol := 0, 0, 0
	genCol := 0
	i := 0
	readVLQ := func() (int, error) {
		v, shift := 0, 0
		for {
			if i >= len(s) {
				return 0, errors.New("truncated mapping")
			}
			d := b64index[s[i]]
			i++
			if d < 0 {
				return 0, errors.New("bad mapping character")
			}
			v += (d & 31) << shift
			if d&32 == 0 {
				break
			}
			shift += 5
			if shift > 30 {
				return 0, errors.New("mapping value too large")
			}
		}
		if v&1 == 1 {
			return -(v >> 1), nil
		}
		return v >> 1, nil
	}
	for i <= len(s) {
		if i == len(s) || s[i] == ';' {
			sort.Slice(cur, func(a, b int) bool { return cur[a].genCol < cur[b].genCol })
			lines = append(lines, cur)
			cur, genCol = nil, 0
			if i == len(s) {
				break
			}
			i++
			continue
		}
		if s[i] == ',' {
			i++
			continue
		}
		var vals []int
		for i < len(s) && s[i] != ',' && s[i] != ';' {
			v, err := readVLQ()
			if err != nil {
				return nil, err
			}
			vals = append(vals, v)
		}
		genCol += vals[0]
		seg := segment{genCol: genCol, src: -1}
		if len(vals) >= 4 {
			src += vals[1]
			srcLine += vals[2]
			srcCol += vals[3]
			seg.src, seg.srcLine, seg.srcCol = src, srcLine, srcCol
		}
		cur = append(cur, seg)
	}
	return lines, nil
}

// sourceIndex is the index of file among the map's sources, or -1.
func (m *sourceMap) sourceIndex(file string) int {
	file = filepath.Clean(file)
	for i, s := range m.sources {
		if s == file {
			return i
		}
	}
	// The runtime may report real paths for files the editor opened through a symlink.
	real := fsutil.Canonical(file)
	for i, s := range m.canon {
		if s == real {
			return i
		}
	}
	return -1
}

// generatedFor finds where original line (0-based) of source src starts in the generated
// code: the earliest generated position mapped to that line. A line without code (blank,
// comment, type-only) moves down to the next line that has code, as editors do.
func (m *sourceMap) generatedFor(src, line int) (genLine, genCol int, actualLine int, ok bool) {
	for l := line; l < line+20; l++ {
		bestLine, bestCol := -1, 0
		for gl, segs := range m.lines {
			for _, sg := range segs {
				if sg.src == src && sg.srcLine == l {
					if bestLine < 0 || gl < bestLine || (gl == bestLine && sg.genCol < bestCol) {
						bestLine, bestCol = gl, sg.genCol
					}
				}
			}
		}
		if bestLine >= 0 {
			return bestLine, bestCol, l, true
		}
	}
	return 0, 0, 0, false
}

// originalFor maps a generated position (0-based) back to its source file and line.
func (m *sourceMap) originalFor(genLine, genCol int) (file string, line int, ok bool) {
	if genLine < 0 || genLine >= len(m.lines) {
		return "", 0, false
	}
	segs := m.lines[genLine]
	var hit *segment
	for k := range segs {
		if segs[k].genCol <= genCol && segs[k].src >= 0 {
			hit = &segs[k]
		}
	}
	if hit == nil {
		for k := range segs {
			if segs[k].src >= 0 {
				hit = &segs[k]
				break
			}
		}
	}
	if hit == nil || hit.src >= len(m.sources) {
		return "", 0, false
	}
	return m.sources[hit.src], hit.srcLine, true
}
