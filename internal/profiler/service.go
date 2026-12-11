package profiler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"scarp/internal/tools"
)

// ProfileRequest specifies what target and mode ("cpu" | "memory") to profile.
type ProfileRequest struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	FilePath      string `json:"filePath"`
	Language      string `json:"language"` // "go" | "python" | "typescript" | "javascript"
	Mode          string `json:"mode"`     // "cpu" | "memory"
	TestName      string `json:"testName"` // optional single test filter
}

// ProfileHotspot represents one profiled function/line hotspot sorted by self or total cost.
type ProfileHotspot struct {
	Function     string  `json:"function"`
	FilePath     string  `json:"filePath"`
	DisplayFile  string  `json:"displayFile"`
	Line         int     `json:"line"`
	SelfValue    float64 `json:"selfValue"`    // milliseconds (cpu) or bytes (memory)
	SelfLabel    string  `json:"selfLabel"`    // e.g. "42.3 ms" or "1.4 MB"
	SelfPercent  float64 `json:"selfPercent"`  // 0..100
	TotalValue   float64 `json:"totalValue"`   // cumulative ms or bytes
	TotalLabel   string  `json:"totalLabel"`
	TotalPercent float64 `json:"totalPercent"` // 0..100
	Calls        int64   `json:"calls"`        // call count or sample hits
	IsUserCode   bool    `json:"isUserCode"`   // true if file is inside workspaceRoot
}

// ProfileReport holds the completed CPU or Memory profiling report.
type ProfileReport struct {
	Language    string           `json:"language"`
	Mode        string           `json:"mode"` // "cpu" | "memory"
	Tool        string           `json:"tool"` // "go pprof" | "cProfile" | "tracemalloc" | "V8 --cpu-prof" | "V8 --heap-prof"
	Command     string           `json:"command"`
	Unit        string           `json:"unit"` // "ms" | "bytes"
	TotalValue  float64          `json:"totalValue"`
	TotalLabel  string           `json:"totalLabel"`
	DurationMs  int64            `json:"durationMs"`
	Hotspots    []ProfileHotspot `json:"hotspots"`
	RawOutput   string           `json:"rawOutput"`
}

// Service runs CPU and Memory profilers for Go, Python, and TypeScript/JavaScript.
type Service struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

// NewService creates a Profiler service.
func NewService() *Service {
	return &Service{}
}

// StopProfile cancels any currently running profiling command.
func (s *Service) StopProfile() {
	s.mu.Lock()
	c := s.cancel
	s.mu.Unlock()
	if c != nil {
		c()
	}
}

// RunProfile executes a CPU or Memory profile for Go, Python, or TypeScript/JavaScript.
func (s *Service) RunProfile(req ProfileRequest) (*ProfileReport, error) {
	if req.WorkspaceRoot == "" || strings.HasPrefix(req.WorkspaceRoot, "ssh://") {
		return nil, errors.New("profiler requires a local workspace")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "memory" {
		mode = "cpu"
	}
	req.Mode = mode

	s.StopProfile()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	switch req.Language {
	case "go":
		return s.profileGo(ctx, req)
	case "python":
		return s.profilePython(ctx, req)
	case "typescript", "tsx", "javascript", "jsx":
		return s.profileNode(ctx, req)
	default:
		return nil, fmt.Errorf("profiler supports Go, Python, and TypeScript/JS (got %q)", req.Language)
	}
}

// ===================== Go Profiler (go test + go tool pprof) =====================

var pprofRowRe = regexp.MustCompile(`^\s*([\d.]+[a-zA-Z]+)\s+([\d.]+)%\s+[\d.]+%\s+([\d.]+[a-zA-Z]+)\s+([\d.]+)%\s+(.+)$`)

func (s *Service) profileGo(ctx context.Context, req ProfileRequest) (*ProfileReport, error) {
	goBin := tools.FindBinary("go")
	if goBin == "" {
		return nil, errors.New("go binary not found in PATH")
	}
	tmpDir, err := os.MkdirTemp("", "scarp-goprof-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	profFile := filepath.Join(tmpDir, req.Mode+".prof")
	pkgTarget := "."
	if req.FilePath != "" {
		if rel, err := filepath.Rel(req.WorkspaceRoot, filepath.Dir(req.FilePath)); err == nil {
			rel = filepath.ToSlash(rel)
			if rel != "." && rel != "" {
				pkgTarget = "./" + rel
			}
		}
	}

	args := []string{"test", "-count=1"}
	if req.Mode == "memory" {
		args = append(args, "-memprofile="+profFile, "-memprofilerate=1")
	} else {
		args = append(args, "-cpuprofile="+profFile)
	}
	if req.TestName != "" {
		args = append(args, "-run", "^"+regexp.QuoteMeta(req.TestName)+"$")
	}
	args = append(args, pkgTarget)

	start := time.Now()
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()
	testOut, testErr := cmd.CombinedOutput()

	if _, stErr := os.Stat(profFile); stErr != nil {
		msg := strings.TrimSpace(string(testOut))
		if msg == "" && testErr != nil {
			msg = testErr.Error()
		}
		return nil, fmt.Errorf("go profile failed: %s", msg)
	}

	pprofArgs := []string{"tool", "pprof", "-top", "-nodecount=80", "-lines"}
	if req.Mode == "memory" {
		pprofArgs = append(pprofArgs, "-alloc_space")
	}
	pprofArgs = append(pprofArgs, profFile)
	pprofCmd := exec.CommandContext(ctx, goBin, pprofArgs...)
	pprofCmd.Dir = req.WorkspaceRoot
	pprofCmd.Env = tools.AugmentedEnv()
	pprofOut, err := pprofCmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go tool pprof failed: %s", strings.TrimSpace(string(pprofOut)))
	}

	hotspots, totalVal := parsePprofTop(string(pprofOut), req.WorkspaceRoot, req.Mode)
	unit := "ms"
	totalLabel := formatMs(totalVal)
	if req.Mode == "memory" {
		unit = "bytes"
		totalLabel = formatBytes(totalVal)
	}

	return &ProfileReport{
		Language:   "go",
		Mode:       req.Mode,
		Tool:       "go tool pprof",
		Command:    "go " + strings.Join(args, " "),
		Unit:       unit,
		TotalValue: totalVal,
		TotalLabel: totalLabel,
		DurationMs: time.Since(start).Milliseconds(),
		Hotspots:   hotspots,
		RawOutput:  string(pprofOut) + "\n--- go test ---\n" + string(testOut),
	}, nil
}

func parsePprofTop(raw string, wsRoot string, mode string) ([]ProfileHotspot, float64) {
	var out []ProfileHotspot
	var totalVal float64

	cleanRoot := filepath.Clean(wsRoot)
	for _, line := range strings.Split(raw, "\n") {
		if strings.Contains(line, "Total:") {
			fields := strings.Fields(line)
			for i, f := range fields {
				if f == "Total:" && i+1 < len(fields) {
					totalVal = parsePprofValue(fields[i+1], mode)
				}
			}
		}
		m := pprofRowRe.FindStringSubmatch(line)
		if len(m) < 6 {
			continue
		}
		flatVal := parsePprofValue(m[1], mode)
		flatPct, _ := strconv.ParseFloat(m[2], 64)
		cumVal := parsePprofValue(m[3], mode)
		cumPct, _ := strconv.ParseFloat(m[4], 64)
		fnPart := strings.TrimSpace(m[5])

		// With -lines, pprof formats tail as "pkg.Func /abs/path/file.go:42" or "pkg.Func file.go:42"
		fnName := fnPart
		filePath := ""
		lineNo := 0
		if spIdx := strings.LastIndex(fnPart, " "); spIdx > 0 {
			candLoc := fnPart[spIdx+1:]
			if colonIdx := strings.LastIndex(candLoc, ":"); colonIdx > 0 {
				if ln, err := strconv.Atoi(candLoc[colonIdx+1:]); err == nil {
					fnName = strings.TrimSpace(fnPart[:spIdx])
					filePath = candLoc[:colonIdx]
					lineNo = ln
				}
			}
		}
		isUser := filePath != "" && strings.HasPrefix(filepath.Clean(filePath), cleanRoot)
		dispFile := shortDisplayPath(filePath, wsRoot)

		selfLbl := formatMs(flatVal)
		totLbl := formatMs(cumVal)
		if mode == "memory" {
			selfLbl = formatBytes(flatVal)
			totLbl = formatBytes(cumVal)
		}

		out = append(out, ProfileHotspot{
			Function:     fnName,
			FilePath:     filePath,
			DisplayFile:  dispFile,
			Line:         lineNo,
			SelfValue:    flatVal,
			SelfLabel:    selfLbl,
			SelfPercent:  flatPct,
			TotalValue:   cumVal,
			TotalLabel:   totLbl,
			TotalPercent: cumPct,
			IsUserCode:   isUser,
		})
	}
	if totalVal == 0 {
		for _, h := range out {
			totalVal += h.SelfValue
		}
	}
	return out, totalVal
}

func parsePprofValue(tok string, mode string) float64 {
	tok = strings.TrimSpace(tok)
	if mode == "memory" {
		switch {
		case strings.HasSuffix(tok, "GB"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "GB"), 64)
			return v * 1024 * 1024 * 1024
		case strings.HasSuffix(tok, "MB"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "MB"), 64)
			return v * 1024 * 1024
		case strings.HasSuffix(tok, "kB"), strings.HasSuffix(tok, "KB"):
			v, _ := strconv.ParseFloat(tok[:len(tok)-2], 64)
			return v * 1024
		case strings.HasSuffix(tok, "B"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "B"), 64)
			return v
		}
		v, _ := strconv.ParseFloat(tok, 64)
		return v
	}
	// CPU time -> milliseconds
	switch {
	case strings.HasSuffix(tok, "ms"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "ms"), 64)
		return v
	case strings.HasSuffix(tok, "us"), strings.HasSuffix(tok, "µs"):
		v, _ := strconv.ParseFloat(strings.TrimRight(tok, "usµ"), 64)
		return v / 1000.0
	case strings.HasSuffix(tok, "ns"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "ns"), 64)
		return v / 1_000_000.0
	case strings.HasSuffix(tok, "s"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(tok, "s"), 64)
		return v * 1000.0
	}
	v, _ := strconv.ParseFloat(tok, 64)
	return v
}

// ===================== Python Profiler (stdlib cProfile & tracemalloc) =====================

func (s *Service) profilePython(ctx context.Context, req ProfileRequest) (*ProfileReport, error) {
	pyBin := findPythonBin(req.WorkspaceRoot)
	if pyBin == "" {
		return nil, errors.New("python3 not found in PATH or project .venv")
	}
	if req.FilePath == "" {
		return nil, errors.New("open a Python file to profile")
	}

	tmpDir, err := os.MkdirTemp("", "scarp-pyprof-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	jsonOut := filepath.Join(tmpDir, "report.json")

	var harness string
	toolName := "cProfile"
	if req.Mode == "memory" {
		toolName = "tracemalloc"
		harness = `
import json, os, runpy, sys, tracemalloc
target, out_path = sys.argv[1], sys.argv[2]
sys.path.insert(0, os.path.dirname(os.path.abspath(target)))
tracemalloc.start()
err_txt = ""
try:
    runpy.run_path(target, run_name="__main__")
except SystemExit:
    pass
except Exception as exc:
    import traceback
    err_txt = traceback.format_exc()
snap = tracemalloc.take_snapshot()
stats = snap.statistics("lineno")
total = sum(st.size for st in stats) or 1
rows = []
for st in stats[:100]:
    fr = st.traceback[0]
    rows.append({
        "function": f"{os.path.basename(fr.filename)}:{fr.lineno}",
        "file": os.path.abspath(fr.filename),
        "line": fr.lineno,
        "selfVal": float(st.size),
        "totalVal": float(st.size),
        "calls": int(st.count),
    })
with open(out_path, "w", encoding="utf-8") as f:
    json.dump({"total": float(total), "rows": rows, "error": err_txt}, f)
`
	} else {
		harness = `
import cProfile, json, os, pstats, runpy, sys
target, out_path = sys.argv[1], sys.argv[2]
sys.path.insert(0, os.path.dirname(os.path.abspath(target)))
pr = cProfile.Profile()
err_txt = ""
pr.enable()
try:
    runpy.run_path(target, run_name="__main__")
except SystemExit:
    pass
except Exception:
    import traceback
    err_txt = traceback.format_exc()
pr.disable()
st = pstats.Stats(pr)
total_ms = max(0.001, st.total_tt * 1000.0)
items = sorted(st.stats.items(), key=lambda kv: kv[1][2], reverse=True)[:100]
rows = []
for (fn, ln, name), (cc, nc, tt, ct, _callers) in items:
    abs_fn = os.path.abspath(fn) if fn and not fn.startswith("<") else fn
    rows.append({
        "function": name,
        "file": abs_fn,
        "line": int(ln),
        "selfVal": tt * 1000.0,
        "totalVal": ct * 1000.0,
        "calls": int(nc),
    })
with open(out_path, "w", encoding="utf-8") as f:
    json.dump({"total": total_ms, "rows": rows, "error": err_txt}, f)
`
	}

	start := time.Now()
	cmd := exec.CommandContext(ctx, pyBin, "-c", harness, req.FilePath, jsonOut)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()
	rawOut, runErr := cmd.CombinedOutput()

	data, readErr := os.ReadFile(jsonOut)
	if readErr != nil {
		msg := strings.TrimSpace(string(rawOut))
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("python profile failed: %s", msg)
	}

	var parsed struct {
		Total float64 `json:"total"`
		Error string  `json:"error"`
		Rows  []struct {
			Function string  `json:"function"`
			File     string  `json:"file"`
			Line     int     `json:"line"`
			SelfVal  float64 `json:"selfVal"`
			TotalVal float64 `json:"totalVal"`
			Calls    int64   `json:"calls"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}

	cleanRoot := filepath.Clean(req.WorkspaceRoot)
	hotspots := make([]ProfileHotspot, 0, len(parsed.Rows))
	for _, r := range parsed.Rows {
		selfPct := 0.0
		totPct := 0.0
		if parsed.Total > 0 {
			selfPct = (r.SelfVal / parsed.Total) * 100.0
			totPct = (r.TotalVal / parsed.Total) * 100.0
		}
		selfLbl := formatMs(r.SelfVal)
		totLbl := formatMs(r.TotalVal)
		if req.Mode == "memory" {
			selfLbl = formatBytes(r.SelfVal)
			totLbl = formatBytes(r.TotalVal)
		}
		isUser := r.File != "" && strings.HasPrefix(filepath.Clean(r.File), cleanRoot) && !strings.Contains(r.File, ".venv")
		hotspots = append(hotspots, ProfileHotspot{
			Function:     r.Function,
			FilePath:     r.File,
			DisplayFile:  shortDisplayPath(r.File, req.WorkspaceRoot),
			Line:         r.Line,
			SelfValue:    r.SelfVal,
			SelfLabel:    selfLbl,
			SelfPercent:  round1(selfPct),
			TotalValue:   r.TotalVal,
			TotalLabel:   totLbl,
			TotalPercent: round1(totPct),
			Calls:        r.Calls,
			IsUserCode:   isUser,
		})
	}

	unit := "ms"
	totLabel := formatMs(parsed.Total)
	if req.Mode == "memory" {
		unit = "bytes"
		totLabel = formatBytes(parsed.Total)
	}
	combinedLog := string(rawOut)
	if parsed.Error != "" {
		combinedLog += "\n" + parsed.Error
	}

	return &ProfileReport{
		Language:   "python",
		Mode:       req.Mode,
		Tool:       toolName,
		Command:    fmt.Sprintf("%s (%s) %s", filepath.Base(pyBin), toolName, filepath.Base(req.FilePath)),
		Unit:       unit,
		TotalValue: parsed.Total,
		TotalLabel: totLabel,
		DurationMs: time.Since(start).Milliseconds(),
		Hotspots:   hotspots,
		RawOutput:  combinedLog,
	}, nil
}

// ===================== TypeScript / JS Profiler (V8 --cpu-prof & --heap-prof) =====================

func (s *Service) profileNode(ctx context.Context, req ProfileRequest) (*ProfileReport, error) {
	nodeBin := tools.FindBinary("node")
	if nodeBin == "" {
		return nil, errors.New("Node.js not found in PATH")
	}
	if req.FilePath == "" {
		return nil, errors.New("open a TypeScript or JavaScript file to profile")
	}

	tmpDir, err := os.MkdirTemp("", "scarp-nodeprof-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	isTS := req.Language == "typescript" || req.Language == "tsx" ||
		strings.HasSuffix(strings.ToLower(req.FilePath), ".ts") ||
		strings.HasSuffix(strings.ToLower(req.FilePath), ".mts")

	var args []string
	toolName := "V8 --cpu-prof"
	if req.Mode == "memory" {
		toolName = "V8 --heap-prof"
		args = append(args, "--heap-prof", "--heap-prof-dir="+tmpDir, "--heap-prof-interval=4096")
	} else {
		args = append(args, "--cpu-prof", "--cpu-prof-dir="+tmpDir, "--cpu-prof-interval=200")
	}
	if isTS {
		args = append(args, "--experimental-strip-types")
	}
	args = append(args, req.FilePath)

	start := time.Now()
	cmd := exec.CommandContext(ctx, nodeBin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()
	rawOut, runErr := cmd.CombinedOutput()

	profPath := findFirstFileWithSuffix(tmpDir, map[string]string{"cpu": ".cpuprofile", "memory": ".heapprofile"}[req.Mode])
	if profPath == "" {
		msg := strings.TrimSpace(string(rawOut))
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("node profile did not produce output: %s", msg)
	}
	profData, err := os.ReadFile(profPath)
	if err != nil {
		return nil, err
	}

	var (
		hotspots   []ProfileHotspot
		totalVal   float64
		unit       string
		totalLabel string
	)
	if req.Mode == "memory" {
		hotspots, totalVal = parseV8HeapProfile(profData, req.WorkspaceRoot)
		unit = "bytes"
		totalLabel = formatBytes(totalVal)
	} else {
		hotspots, totalVal = parseV8CPUProfile(profData, req.WorkspaceRoot)
		unit = "ms"
		totalLabel = formatMs(totalVal)
	}

	return &ProfileReport{
		Language:   req.Language,
		Mode:       req.Mode,
		Tool:       toolName,
		Command:    "node " + strings.Join(args, " "),
		Unit:       unit,
		TotalValue: totalVal,
		TotalLabel: totalLabel,
		DurationMs: time.Since(start).Milliseconds(),
		Hotspots:   hotspots,
		RawOutput:  string(rawOut),
	}, nil
}

func parseV8CPUProfile(data []byte, wsRoot string) ([]ProfileHotspot, float64) {
	type v8Node struct {
		ID        int `json:"id"`
		CallFrame struct {
			FunctionName string `json:"functionName"`
			URL          string `json:"url"`
			LineNumber   int    `json:"lineNumber"`
		} `json:"callFrame"`
		HitCount int   `json:"hitCount"`
		Children []int `json:"children"`
	}
	var prof struct {
		Nodes      []v8Node `json:"nodes"`
		Samples    []int    `json:"samples"`
		TimeDeltas []int64  `json:"timeDeltas"`
	}
	if json.Unmarshal(data, &prof) != nil {
		return nil, 0
	}

	nodeMap := make(map[int]v8Node, len(prof.Nodes))
	parentMap := make(map[int]int, len(prof.Nodes))
	for _, n := range prof.Nodes {
		nodeMap[n.ID] = n
		for _, ch := range n.Children {
			parentMap[ch] = n.ID
		}
	}

	type agg struct {
		fn      string
		file    string
		line    int
		selfUs  int64
		totalUs int64
		hits    int64
	}
	byKey := make(map[string]*agg)
	keyOf := func(n v8Node) (string, string, string, int) {
		fn := n.CallFrame.FunctionName
		if fn == "" {
			fn = "(anonymous)"
		}
		fp := normalizeV8URL(n.CallFrame.URL)
		ln := n.CallFrame.LineNumber + 1
		if fp == "" {
			ln = 0
		}
		return fmt.Sprintf("%s@%s:%d", fn, fp, ln), fn, fp, ln
	}

	var totalUs int64
	for i, sampleID := range prof.Samples {
		var dt int64 = 200
		if i < len(prof.TimeDeltas) && prof.TimeDeltas[i] > 0 {
			dt = prof.TimeDeltas[i]
		}
		n, ok := nodeMap[sampleID]
		if !ok {
			continue
		}
		if n.CallFrame.FunctionName == "(idle)" || n.CallFrame.FunctionName == "(root)" {
			continue
		}
		totalUs += dt

		k, fn, fp, ln := keyOf(n)
		entry, ok := byKey[k]
		if !ok {
			entry = &agg{fn: fn, file: fp, line: ln}
			byKey[k] = entry
		}
		entry.selfUs += dt
		entry.hits++

		// Attribute cumulative time to all ancestors without double-counting recursion
		seen := map[string]bool{k: true}
		entry.totalUs += dt
		cur := sampleID
		for {
			pid, hasP := parentMap[cur]
			if !hasP || pid == cur {
				break
			}
			cur = pid
			pn, ok := nodeMap[cur]
			if !ok {
				break
			}
			if pn.CallFrame.FunctionName == "(root)" || pn.CallFrame.FunctionName == "(idle)" {
				continue
			}
			pk, pfn, pfp, pln := keyOf(pn)
			if seen[pk] {
				continue
			}
			seen[pk] = true
			pe, ok := byKey[pk]
			if !ok {
				pe = &agg{fn: pfn, file: pfp, line: pln}
				byKey[pk] = pe
			}
			pe.totalUs += dt
		}
	}

	totalMs := float64(totalUs) / 1000.0
	cleanRoot := filepath.Clean(wsRoot)
	var out []ProfileHotspot
	for _, a := range byKey {
		selfMs := float64(a.selfUs) / 1000.0
		totMs := float64(a.totalUs) / 1000.0
		selfPct := 0.0
		totPct := 0.0
		if totalMs > 0 {
			selfPct = (selfMs / totalMs) * 100.0
			totPct = (totMs / totalMs) * 100.0
		}
		isUser := a.file != "" && strings.HasPrefix(filepath.Clean(a.file), cleanRoot) && !strings.Contains(a.file, "node_modules")
		out = append(out, ProfileHotspot{
			Function:     a.fn,
			FilePath:     a.file,
			DisplayFile:  shortDisplayPath(a.file, wsRoot),
			Line:         a.line,
			SelfValue:    selfMs,
			SelfLabel:    formatMs(selfMs),
			SelfPercent:  round1(selfPct),
			TotalValue:   totMs,
			TotalLabel:   formatMs(totMs),
			TotalPercent: round1(totPct),
			Calls:        a.hits,
			IsUserCode:   isUser,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SelfValue != out[j].SelfValue {
			return out[i].SelfValue > out[j].SelfValue
		}
		return out[i].TotalValue > out[j].TotalValue
	})
	if len(out) > 100 {
		out = out[:100]
	}
	return out, totalMs
}

func parseV8HeapProfile(data []byte, wsRoot string) ([]ProfileHotspot, float64) {
	type heapNode struct {
		ID        int `json:"id"`
		CallFrame struct {
			FunctionName string `json:"functionName"`
			URL          string `json:"url"`
			LineNumber   int    `json:"lineNumber"`
		} `json:"callFrame"`
		SelfSize float64    `json:"selfSize"`
		Children []heapNode `json:"children"`
	}
	var prof struct {
		Head heapNode `json:"head"`
	}
	if json.Unmarshal(data, &prof) != nil {
		return nil, 0
	}

	type agg struct {
		fn    string
		file  string
		line  int
		self  float64
		total float64
	}
	byKey := make(map[string]*agg)

	var walk func(n heapNode) float64
	walk = func(n heapNode) float64 {
		cum := n.SelfSize
		for _, ch := range n.Children {
			cum += walk(ch)
		}
		fn := n.CallFrame.FunctionName
		if fn == "" {
			fn = "(anonymous)"
		}
		if fn != "(root)" && cum > 0 {
			fp := normalizeV8URL(n.CallFrame.URL)
			ln := n.CallFrame.LineNumber + 1
			if fp == "" {
				ln = 0
			}
			k := fmt.Sprintf("%s@%s:%d", fn, fp, ln)
			a, ok := byKey[k]
			if !ok {
				a = &agg{fn: fn, file: fp, line: ln}
				byKey[k] = a
			}
			a.self += n.SelfSize
			a.total += cum
		}
		return cum
	}
	totalBytes := walk(prof.Head)

	cleanRoot := filepath.Clean(wsRoot)
	var out []ProfileHotspot
	for _, a := range byKey {
		selfPct := 0.0
		totPct := 0.0
		if totalBytes > 0 {
			selfPct = (a.self / totalBytes) * 100.0
			totPct = (a.total / totalBytes) * 100.0
		}
		isUser := a.file != "" && strings.HasPrefix(filepath.Clean(a.file), cleanRoot) && !strings.Contains(a.file, "node_modules")
		out = append(out, ProfileHotspot{
			Function:     a.fn,
			FilePath:     a.file,
			DisplayFile:  shortDisplayPath(a.file, wsRoot),
			Line:         a.line,
			SelfValue:    a.self,
			SelfLabel:    formatBytes(a.self),
			SelfPercent:  round1(selfPct),
			TotalValue:   a.total,
			TotalLabel:   formatBytes(a.total),
			TotalPercent: round1(totPct),
			IsUserCode:   isUser,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SelfValue != out[j].SelfValue {
			return out[i].SelfValue > out[j].SelfValue
		}
		return out[i].TotalValue > out[j].TotalValue
	})
	if len(out) > 100 {
		out = out[:100]
	}
	return out, totalBytes
}

func findPythonBin(wsRoot string) string {
	for _, p := range []string{
		filepath.Join(wsRoot, ".venv", "bin", "python"),
		filepath.Join(wsRoot, "venv", "bin", "python"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return tools.FindBinary("python3")
}

func findFirstFileWithSuffix(dir string, suffix string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

func normalizeV8URL(raw string) string {
	if strings.HasPrefix(raw, "file://") {
		return strings.TrimPrefix(raw, "file://")
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	return ""
}

func shortDisplayPath(fp string, wsRoot string) string {
	if fp == "" {
		return ""
	}
	if rel, err := filepath.Rel(wsRoot, fp); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(fp)
}

func formatMs(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2f s", ms/1000.0)
	}
	if ms >= 10 {
		return fmt.Sprintf("%.1f ms", ms)
	}
	return fmt.Sprintf("%.2f ms", ms)
}

func formatBytes(b float64) string {
	if b >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", b/(1024*1024*1024))
	}
	if b >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", b/(1024*1024))
	}
	if b >= 1024 {
		return fmt.Sprintf("%.1f KB", b/1024)
	}
	return fmt.Sprintf("%.0f B", b)
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10.0
}
