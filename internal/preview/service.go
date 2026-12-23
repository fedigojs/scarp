package preview

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"scarp/internal/spreadsheet"
	"scarp/internal/tools"
)

// WorkspaceValidator checks whether a workspace root is currently open in Scarp.
type WorkspaceValidator interface {
	HasOpenWorkspace(root string) bool
}

// onlineRenderingPolicy is optionally implemented by the WorkspaceValidator (the workspace
// service) to tell whether diagram sources may be sent to public rendering servers.
type onlineRenderingPolicy interface {
	AllowOnlineDiagramRendering() bool
}

// looseFileResolver is optionally implemented by the WorkspaceValidator (the workspace service)
// to find a file of the "Files" tab, which has no folder: only files the system asked Scarp to
// open are allowed.
type looseFileResolver interface {
	ResolveLooseFile(workspaceRoot string, filePath string) (resolved string, isLoose bool, err error)
}

const onlineDisabledHint = "Install a local renderer (brew install plantuml graphviz) or enable \"Online diagram rendering\" in Settings → Privacy. " +
	"Online rendering sends the diagram source (including !include'd files) to plantuml.com / kroki.io."

// onlineAllowed reports whether a public rendering server may be used.
func (s *Service) onlineAllowed() bool {
	if p, ok := s.validator.(onlineRenderingPolicy); ok {
		return p.AllowOnlineDiagramRendering()
	}
	return false
}

// DiagramRenderResult holds the rendered SVG (or error) for a PlantUML diagram.
type DiagramRenderResult struct {
	SVG        string `json:"svg"`
	Engine     string `json:"engine"` // "local" | "server"
	DurationMs int64  `json:"durationMs"`
	Cached     bool   `json:"cached"`
	Error      string `json:"error,omitempty"`
	Hint       string `json:"hint,omitempty"`
}

// PlantUMLStatus reports availability of local PlantUML and Graphviz binaries.
type PlantUMLStatus struct {
	LocalAvailable bool   `json:"localAvailable"`
	PlantUMLPath   string `json:"plantumlPath"`
	GraphvizPath   string `json:"graphvizPath"`
	InstallHint    string `json:"installHint"`
}

type cacheEntry struct {
	svg    string
	engine string
	at     time.Time
}

// Service renders diagrams (PlantUML) and safely serves local media files (images, PDFs, audio, video).
type Service struct {
	validator  WorkspaceValidator
	httpClient *http.Client

	mu    sync.Mutex
	cache map[string]cacheEntry
	order []string
}

const maxCacheEntries = 64

// NewService creates a Preview Service backed by the workspace validator.
func NewService(validator WorkspaceValidator) *Service {
	return &Service{
		validator:  validator,
		httpClient: &http.Client{Timeout: 20 * time.Second},
		cache:      make(map[string]cacheEntry, maxCacheEntries),
	}
}

// CheckPlantUMLStatus reports whether local plantuml + dot binaries are available.
func (s *Service) CheckPlantUMLStatus() PlantUMLStatus {
	puml := tools.FindBinary("plantuml")
	dot := tools.FindBinary("dot")
	hint := "brew install plantuml graphviz"
	if runtime.GOOS == "linux" {
		hint = "sudo apt install plantuml graphviz"
	}
	return PlantUMLStatus{
		LocalAvailable: puml != "",
		PlantUMLPath:   puml,
		GraphvizPath:   dot,
		InstallHint:    hint,
	}
}

// RenderPlantUML renders PlantUML source to SVG using local `plantuml` first,
// falling back to PlantUML's official SVG server if local `plantuml` is unavailable.
func (s *Service) RenderPlantUML(workspaceRoot string, filePath string, source string, darkMode bool) (*DiagramRenderResult, error) {
	started := time.Now()
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return &DiagramRenderResult{Error: "Empty PlantUML diagram"}, nil
	}

	baseDir := workspaceRoot
	if filePath != "" {
		if filepath.IsAbs(filePath) {
			baseDir = filepath.Dir(filePath)
		} else if workspaceRoot != "" {
			baseDir = filepath.Dir(filepath.Join(workspaceRoot, filePath))
		}
	}

	// Detect Graphviz DOT diagrams (`@startdot ... @enddot` or standalone `.dot`/`.gv` files).
	// PlantUML 1.2025+ suppresses `@startdot` by default, so we render DOT directly via Graphviz `dot`
	// (respecting `layout=neato/fdp/circo/...` inside the graph), with Kroki fallback if `dot` is absent.
	if isDotDiagram(filePath, source) {
		dotBody := stripStartEndDot(source)
		cacheKey := diagramCacheKey(baseDir, false, "dot:"+dotBody)
		if entry, ok := s.getCache(cacheKey); ok {
			return &DiagramRenderResult{
				SVG:        entry.svg,
				Engine:     entry.engine,
				DurationMs: time.Since(started).Milliseconds(),
				Cached:     true,
			}, nil
		}
		if dotBin := tools.FindBinary("dot"); dotBin != "" {
			svg, err := s.renderGraphvizLocal(dotBin, baseDir, dotBody)
			if err != nil {
				return &DiagramRenderResult{
					Engine:     "graphviz",
					DurationMs: time.Since(started).Milliseconds(),
					Error:      err.Error(),
				}, nil
			}
			s.putCache(cacheKey, svg, "graphviz")
			return &DiagramRenderResult{
				SVG:        svg,
				Engine:     "graphviz",
				DurationMs: time.Since(started).Milliseconds(),
			}, nil
		}
		if !s.onlineAllowed() {
			return &DiagramRenderResult{
				Engine:     "graphviz",
				DurationMs: time.Since(started).Milliseconds(),
				Error:      "Graphviz `dot` is not installed and online rendering is disabled",
				Hint:       onlineDisabledHint,
			}, nil
		}
		svg, err := s.renderGraphvizServer(dotBody)
		if err != nil {
			return &DiagramRenderResult{
				Engine:     "kroki",
				DurationMs: time.Since(started).Milliseconds(),
				Error:      err.Error(),
				Hint:       "Install Graphviz locally for instant offline @startdot rendering (brew install graphviz)",
			}, nil
		}
		s.putCache(cacheKey, svg, "kroki")
		return &DiagramRenderResult{
			SVG:        svg,
			Engine:     "kroki",
			DurationMs: time.Since(started).Milliseconds(),
			Hint:       "Rendered via kroki.io — install Graphviz locally for offline rendering (brew install graphviz)",
		}, nil
	}

	// Ensure diagram has @startuml/@enduml wrapper if user wrote bare PlantUML snippet (e.g. inside Markdown)
	normalized := ensureStartEndUML(source)

	cacheKey := diagramCacheKey(baseDir, darkMode, normalized)
	if entry, ok := s.getCache(cacheKey); ok {
		return &DiagramRenderResult{
			SVG:        entry.svg,
			Engine:     entry.engine,
			DurationMs: time.Since(started).Milliseconds(),
			Cached:     true,
		}, nil
	}

	// 1. Try local `plantuml` binary (works offline + supports !include + native -darkmode)
	pumlBin := tools.FindBinary("plantuml")
	if pumlBin != "" {
		svg, err := s.renderPlantUMLLocal(pumlBin, baseDir, normalized, darkMode)
		if err == nil && svg != "" {
			s.putCache(cacheKey, svg, "local")
			return &DiagramRenderResult{
				SVG:        svg,
				Engine:     "local",
				DurationMs: time.Since(started).Milliseconds(),
			}, nil
		}
		// If local plantuml produced a syntax error SVG or stderr, return that cleanly instead of hitting the internet.
		if svg != "" {
			return &DiagramRenderResult{
				SVG:        svg,
				Engine:     "local",
				DurationMs: time.Since(started).Milliseconds(),
				Error:      errString(err),
			}, nil
		}
		if err != nil {
			return &DiagramRenderResult{
				Engine:     "local",
				DurationMs: time.Since(started).Milliseconds(),
				Error:      err.Error(),
			}, nil
		}
	}

	// 2. Zero-setup fallback (opt-in): expand local !include directives and render via the official PlantUML SVG endpoint
	if !s.onlineAllowed() {
		return &DiagramRenderResult{
			Engine:     "local",
			DurationMs: time.Since(started).Milliseconds(),
			Error:      "PlantUML is not installed and online rendering is disabled",
			Hint:       onlineDisabledHint,
		}, nil
	}
	expanded := expandLocalIncludes(normalized, baseDir, 0)
	svg, err := s.renderPlantUMLServer(expanded, darkMode)
	if err != nil {
		st := s.CheckPlantUMLStatus()
		return &DiagramRenderResult{
			Engine:     "server",
			DurationMs: time.Since(started).Milliseconds(),
			Error:      err.Error(),
			Hint:       "Install PlantUML locally for offline & instant rendering: " + st.InstallHint,
		}, nil
	}
	s.putCache(cacheKey, svg, "server")
	return &DiagramRenderResult{
		SVG:        svg,
		Engine:     "server",
		DurationMs: time.Since(started).Milliseconds(),
		Hint:       "Rendered via plantuml.com — install locally for offline rendering (" + s.CheckPlantUMLStatus().InstallHint + ")",
	}, nil
}

// ExportPlantUML exports the rendered diagram to .svg or .png next to the source file and returns the saved path.
func (s *Service) ExportPlantUML(workspaceRoot string, filePath string, source string, format string, darkMode bool) (string, error) {
	if workspaceRoot == "" || strings.HasPrefix(workspaceRoot, "ssh://") {
		return "", errors.New("export requires a local workspace")
	}
	format = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	if format != "svg" && format != "png" {
		return "", fmt.Errorf("unsupported export format %q (use svg or png)", format)
	}

	absSrc := filePath
	if !filepath.IsAbs(absSrc) {
		absSrc = filepath.Join(workspaceRoot, filePath)
	}
	ext := filepath.Ext(absSrc)
	outPath := strings.TrimSuffix(absSrc, ext) + "." + format
	normalized := ensureStartEndUML(source)
	baseDir := filepath.Dir(absSrc)

	if format == "svg" {
		res, err := s.RenderPlantUML(workspaceRoot, absSrc, normalized, darkMode)
		if err != nil {
			return "", err
		}
		if res.SVG == "" {
			return "", errors.New(res.Error)
		}
		if err := os.WriteFile(outPath, []byte(res.SVG), 0o644); err != nil {
			return "", err
		}
		return outPath, nil
	}

	// PNG export for @startdot / .dot via Graphviz dot
	if isDotDiagram(absSrc, source) {
		dotBody := stripStartEndDot(source)
		if dotBin := tools.FindBinary("dot"); dotBin != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, dotBin, "-Tpng")
			cmd.Dir = baseDir
			cmd.Env = tools.AugmentedEnv()
			cmd.Stdin = strings.NewReader(dotBody)
			var outBuf, errBuf bytes.Buffer
			cmd.Stdout = &outBuf
			cmd.Stderr = &errBuf
			if err := cmd.Run(); err != nil && outBuf.Len() == 0 {
				return "", fmt.Errorf("graphviz png export failed: %s", strings.TrimSpace(errBuf.String()))
			}
			if err := os.WriteFile(outPath, outBuf.Bytes(), 0o644); err != nil {
				return "", err
			}
			return outPath, nil
		}
	}

	// PNG export via local plantuml (or server fallback)
	if pumlBin := tools.FindBinary("plantuml"); pumlBin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		args := []string{"-tpng", "-pipe", "-charset", "UTF-8"}
		if darkMode {
			args = append([]string{"-darkmode"}, args...)
		}
		cmd := exec.CommandContext(ctx, pumlBin, args...)
		cmd.Dir = baseDir
		cmd.Env = tools.AugmentedEnv()
		if dot := tools.FindBinary("dot"); dot != "" {
			cmd.Env = append(cmd.Env, "GRAPHVIZ_DOT="+dot)
		}
		cmd.Stdin = strings.NewReader(normalized)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil && outBuf.Len() == 0 {
			return "", fmt.Errorf("plantuml png export failed: %s", strings.TrimSpace(errBuf.String()))
		}
		if err := os.WriteFile(outPath, outBuf.Bytes(), 0o644); err != nil {
			return "", err
		}
		return outPath, nil
	}

	if !s.onlineAllowed() {
		return "", errors.New("PNG export needs a local PlantUML install, or enable online diagram rendering in Settings → Privacy")
	}
	expanded := expandLocalIncludes(normalized, baseDir, 0)
	encoded := encodePlantUML(expanded)
	endpoint := "https://www.plantuml.com/plantuml/png/" + encoded
	if darkMode {
		endpoint = "https://www.plantuml.com/plantuml/dpng/" + encoded
	}
	resp, err := s.httpClient.Get(endpoint)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("plantuml server returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25*1024*1024))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

// ReadSpreadsheet returns the text of one sheet of an Excel workbook inside the workspace. An
// empty or unknown sheet name means the sheet that was active when the workbook was saved.
func (s *Service) ReadSpreadsheet(workspaceRoot string, filePath string, sheet string) (*spreadsheet.Sheet, error) {
	resolved, err := s.validateMediaPath(workspaceRoot, filePath)
	if err != nil {
		return nil, err
	}
	return spreadsheet.Read(resolved, sheet, spreadsheet.DefaultLimits)
}

// OpenExternally opens a file inside the workspace with the OS default application (Preview on macOS, xdg-open on Linux).
func (s *Service) OpenExternally(workspaceRoot string, filePath string) error {
	resolved, err := s.validateMediaPath(workspaceRoot, filePath)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", resolved)
	case "linux":
		cmd = exec.Command("xdg-open", resolved)
	default:
		return fmt.Errorf("open externally not supported on %s", runtime.GOOS)
	}
	return cmd.Start()
}

// MediaHandler returns an http.Handler that securely serves local media files (images, PDFs, SVG, video, audio)
// inside currently opened workspaces. Route: /__scarp_media__?root=<workspaceRoot>&path=<absOrRelPath>
func MediaHandler(s *Service) http.Handler {
	return http.HandlerFunc(s.serveMediaHTTP)
}

func (s *Service) serveMediaHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root := r.URL.Query().Get("root")
	filePath := r.URL.Query().Get("path")
	resolved, err := s.validateMediaPath(root, filePath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	fi, err := os.Stat(resolved)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}

	// Set crisp MIME types for common media formats WebKit renders natively
	switch strings.ToLower(filepath.Ext(resolved)) {
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".pdf":
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", "inline")
	case ".webp":
		w.Header().Set("Content-Type", "image/webp")
	case ".avif":
		w.Header().Set("Content-Type", "image/avif")
	case ".ico":
		w.Header().Set("Content-Type", "image/x-icon")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, resolved)
}

func (s *Service) validateMediaPath(workspaceRoot string, filePath string) (string, error) {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(filePath) == "" {
		return "", errors.New("missing root or path")
	}
	if strings.HasPrefix(workspaceRoot, "ssh://") {
		return "", errors.New("remote media preview not supported over HTTP route")
	}
	if r, ok := s.validator.(looseFileResolver); ok {
		if resolved, isLoose, err := r.ResolveLooseFile(workspaceRoot, filePath); isLoose {
			return resolved, err
		}
	}
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", err
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = realRoot
	}
	if s.validator != nil && !s.validator.HasOpenWorkspace(absRoot) && !s.validator.HasOpenWorkspace(workspaceRoot) {
		return "", errors.New("workspace is not open")
	}

	candidate := filePath
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absRoot, candidate)
	}
	absTarget, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	if realTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
		absTarget = realTarget
	}

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes workspace root")
	}
	return absTarget, nil
}

func (s *Service) renderPlantUMLLocal(pumlBin string, baseDir string, source string, darkMode bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	args := []string{"-tsvg", "-pipe", "-charset", "UTF-8"}
	if darkMode {
		args = append([]string{"-darkmode"}, args...)
	}

	cmd := exec.CommandContext(ctx, pumlBin, args...)
	if baseDir != "" {
		if st, err := os.Stat(baseDir); err == nil && st.IsDir() {
			cmd.Dir = baseDir
		}
	}
	env := tools.AugmentedEnv()
	if dot := tools.FindBinary("dot"); dot != "" {
		env = append(env, "GRAPHVIZ_DOT="+dot)
	}
	cmd.Env = env
	cmd.Stdin = strings.NewReader(source)

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	runErr := cmd.Run()
	svg := extractSVG(outBuf.String())
	if runErr != nil {
		errMsg := strings.TrimSpace(errBuf.String())
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		if svg != "" {
			// PlantUML often emits a diagnostic SVG with the exact error line highlighted
			return svg, errors.New(errMsg)
		}
		return "", errors.New(errMsg)
	}
	if svg == "" {
		return "", fmt.Errorf("plantuml returned no SVG (%s)", strings.TrimSpace(errBuf.String()))
	}
	return svg, nil
}

func (s *Service) renderPlantUMLServer(source string, darkMode bool) (string, error) {
	encoded := encodePlantUML(source)
	endpoint := "https://www.plantuml.com/plantuml/svg/" + encoded
	if darkMode {
		endpoint = "https://www.plantuml.com/plantuml/dsvg/" + encoded
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("plantuml server request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return "", err
	}
	svg := extractSVG(string(body))
	if resp.StatusCode != http.StatusOK && svg == "" {
		return "", fmt.Errorf("plantuml server returned HTTP %d", resp.StatusCode)
	}
	if svg == "" {
		return "", errors.New("plantuml server did not return SVG")
	}
	return svg, nil
}

func isDotDiagram(filePath string, source string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext == ".dot" || ext == ".gv" {
		return true
	}
	for _, line := range strings.Split(source, "\n") {
		t := strings.TrimSpace(strings.ToLower(line))
		if t == "" || strings.HasPrefix(t, "'") || strings.HasPrefix(t, "//") {
			continue
		}
		return strings.HasPrefix(t, "@startdot") ||
			strings.HasPrefix(t, "digraph ") ||
			strings.HasPrefix(t, "digraph{") ||
			strings.HasPrefix(t, "strict digraph")
	}
	return false
}

func stripStartEndDot(source string) string {
	lines := strings.Split(source, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		t := strings.TrimSpace(strings.ToLower(line))
		if strings.HasPrefix(t, "@startdot") || strings.HasPrefix(t, "@enddot") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func (s *Service) renderGraphvizLocal(dotBin string, baseDir string, dotSource string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, dotBin, "-Tsvg")
	if baseDir != "" {
		if st, err := os.Stat(baseDir); err == nil && st.IsDir() {
			cmd.Dir = baseDir
		}
	}
	cmd.Env = tools.AugmentedEnv()
	cmd.Stdin = strings.NewReader(dotSource)

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	svg := extractSVG(outBuf.String())
	if svg == "" {
		return "", fmt.Errorf("graphviz returned no SVG (%s)", strings.TrimSpace(errBuf.String()))
	}
	return svg, nil
}

func (s *Service) renderGraphvizServer(dotSource string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://kroki.io/graphviz/svg", strings.NewReader(dotSource))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("graphviz server request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("graphviz server returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	svg := extractSVG(string(body))
	if svg == "" {
		return "", errors.New("graphviz server did not return SVG")
	}
	return svg, nil
}

func ensureStartEndUML(src string) string {
	lower := strings.ToLower(src)
	if strings.Contains(lower, "@start") {
		return src
	}
	return "@startuml\n" + src + "\n@enduml\n"
}

func extractSVG(raw string) string {
	idx := strings.Index(raw, "<svg")
	if idx < 0 {
		return ""
	}
	end := strings.LastIndex(raw, "</svg>")
	if end < idx {
		return raw[idx:]
	}
	return raw[idx : end+len("</svg>")]
}

// expandLocalIncludes recursively inlines relative `!include path.puml` statements for server fallback.
func expandLocalIncludes(source string, baseDir string, depth int) string {
	if baseDir == "" || depth > 5 {
		return source
	}
	lines := strings.Split(source, "\n")
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "!include ") || strings.HasPrefix(trimmed, "!include_once ") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 2 {
				ref := strings.Trim(parts[1], `"'`)
				// Skip remote URLs and stdlib <...> includes
				if !strings.HasPrefix(ref, "<") && !strings.HasPrefix(ref, "http://") && !strings.HasPrefix(ref, "https://") {
					incPath := ref
					if !filepath.IsAbs(incPath) {
						incPath = filepath.Join(baseDir, ref)
					}
					if raw, err := os.ReadFile(incPath); err == nil {
						inlined := expandLocalIncludes(string(raw), filepath.Dir(incPath), depth+1)
						// Strip nested @startuml/@enduml wrappers
						for _, il := range strings.Split(inlined, "\n") {
							tl := strings.TrimSpace(strings.ToLower(il))
							if strings.HasPrefix(tl, "@start") || strings.HasPrefix(tl, "@end") {
								continue
							}
							out = append(out, il)
						}
						continue
					}
				}
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// encodePlantUML encodes PlantUML text using raw DEFLATE + PlantUML custom 6-bit alphabet.
func encodePlantUML(text string) string {
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return ""
	}
	_, _ = w.Write([]byte(text))
	_ = w.Close()
	return encode64PlantUML(buf.Bytes())
}

const pumlAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_"

func encode64PlantUML(data []byte) string {
	var sb strings.Builder
	sb.Grow((len(data)*4)/3 + 4)
	for i := 0; i < len(data); i += 3 {
		var b1, b2, b3 byte
		b1 = data[i]
		if i+1 < len(data) {
			b2 = data[i+1]
		}
		if i+2 < len(data) {
			b3 = data[i+2]
		}
		c1 := b1 >> 2
		c2 := ((b1 & 0x3) << 4) | (b2 >> 4)
		c3 := ((b2 & 0xF) << 2) | (b3 >> 6)
		c4 := b3 & 0x3F
		sb.WriteByte(pumlAlphabet[c1&0x3F])
		sb.WriteByte(pumlAlphabet[c2&0x3F])
		sb.WriteByte(pumlAlphabet[c3&0x3F])
		sb.WriteByte(pumlAlphabet[c4&0x3F])
	}
	return sb.String()
}

func diagramCacheKey(baseDir string, darkMode bool, source string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(baseDir))
	if darkMode {
		_, _ = h.Write([]byte("|dark|"))
	} else {
		_, _ = h.Write([]byte("|light|"))
	}
	_, _ = h.Write([]byte(source))
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) getCache(key string) (cacheEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[key]
	return e, ok
}

func (s *Service) putCache(key string, svg string, engine string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.cache[key]; !exists {
		s.order = append(s.order, key)
		if len(s.order) > maxCacheEntries {
			evict := s.order[0]
			s.order = s.order[1:]
			delete(s.cache, evict)
		}
	}
	s.cache[key] = cacheEntry{svg: svg, engine: engine, at: time.Now()}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
