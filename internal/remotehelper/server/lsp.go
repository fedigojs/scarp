package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"scarp/internal/remotehelper/protocol"
)

type remoteLSPSession struct {
	id      string
	root    string
	command string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex
	closed  atomic.Bool
	stderr  *ringTail
}

type ringTail struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (r *ringTail) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.max <= 0 {
		r.max = 4096
	}
	r.buf.Write(p)
	if r.buf.Len() > r.max {
		b := r.buf.Bytes()
		r.buf.Reset()
		r.buf.Write(b[len(b)-r.max:])
	}
	return len(p), nil
}

func (r *ringTail) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.TrimSpace(r.buf.String())
}

// knownServerSpecs defines standard language servers checked by tools/detect.
var knownServerSpecs = []struct {
	id          string
	name        string
	language    string
	binaries    []string
	installHint string
}{
	{
		id:          "python",
		name:        "Pyright / BasedPyright",
		language:    "python",
		binaries:    []string{"basedpyright-langserver", "pyright-langserver"},
		installHint: "pip install pyright  # or: npm i -g pyright",
	},
	{
		id:          "go",
		name:        "gopls",
		language:    "go",
		binaries:    []string{"gopls"},
		installHint: "go install golang.org/x/tools/gopls@latest",
	},
	{
		id:          "typescript",
		name:        "typescript-language-server",
		language:    "typescript",
		binaries:    []string{"typescript-language-server"},
		installHint: "npm i -g typescript typescript-language-server",
	},
	{
		id:          "svelte",
		name:        "svelteserver",
		language:    "svelte",
		binaries:    []string{"svelteserver"},
		installHint: "npm i -g svelte-language-server",
	},
	{
		id:          "rust",
		name:        "rust-analyzer",
		language:    "rust",
		binaries:    []string{"rust-analyzer"},
		installHint: "rustup component add rust-analyzer",
	},
}

// handleToolsDetect discovers sub-projects (monorepo roots) up to depth 3 and checks which
// language servers exist on the server (including project-local .venv/bin and node_modules/.bin).
func (s *Server) handleToolsDetect(p protocol.ToolsDetectParams) (*protocol.ToolsDetectResult, error) {
	ws := s.getWorkspace(p.WorkspaceID)
	if ws == nil {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace not open")
	}

	subProjects := detectSubProjects(ws.root)
	neededLangs := map[string]bool{}
	var extraBins []string
	for _, sp := range subProjects {
		for _, l := range sp.Languages {
			neededLangs[l] = true
		}
		if ws.trusted {
			if sp.PythonVenv != "" {
				extraBins = append(extraBins, filepath.Join(sp.PythonVenv, "bin"))
			}
			if sp.NodeModules != "" {
				extraBins = append(extraBins, filepath.Join(sp.NodeModules, ".bin"))
			}
		}
	}

	tools := make([]protocol.RemoteToolInfo, 0, len(knownServerSpecs))
	for _, spec := range knownServerSpecs {
		if len(neededLangs) > 0 && !neededLangs[spec.language] {
			continue
		}
		foundPath := ""
		foundBin := spec.binaries[0]
		for _, bin := range spec.binaries {
			if resolved := lookupBinary(bin, extraBins); resolved != "" {
				foundPath = resolved
				foundBin = bin
				break
			}
		}
		tools = append(tools, protocol.RemoteToolInfo{
			ID:          spec.id,
			Name:        spec.name,
			Language:    spec.language,
			Command:     foundBin,
			Found:       foundPath != "",
			Path:        foundPath,
			InstallHint: spec.installHint,
		})
	}

	return &protocol.ToolsDetectResult{
		WorkspaceID: ws.id,
		SubProjects: subProjects,
		Tools:       tools,
	}, nil
}

func detectSubProjects(root string) []protocol.RemoteSubProject {
	var out []protocol.RemoteSubProject
	baseDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != root {
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			if ignoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			depth := strings.Count(filepath.Clean(p), string(filepath.Separator)) - baseDepth
			if depth > 3 {
				return filepath.SkipDir
			}
			_ = rel
		}

		markers := []string{}
		langSet := map[string]bool{}
		add := func(marker, lang string) {
			markers = append(markers, marker)
			if lang != "" {
				langSet[lang] = true
			}
		}

		checkFile := func(name string) bool {
			_, serr := os.Stat(filepath.Join(p, name))
			return serr == nil
		}

		if checkFile("pyproject.toml") {
			add("pyproject.toml", "python")
		} else if checkFile("requirements.txt") {
			add("requirements.txt", "python")
		} else if checkFile("setup.py") {
			add("setup.py", "python")
		}
		if checkFile("go.mod") {
			add("go.mod", "go")
		}
		if checkFile("tsconfig.json") {
			add("tsconfig.json", "typescript")
		} else if checkFile("package.json") {
			add("package.json", "typescript")
		}
		if checkFile("svelte.config.js") || checkFile("svelte.config.ts") {
			add("svelte.config", "svelte")
		}
		if checkFile("Cargo.toml") {
			add("Cargo.toml", "rust")
		}

		venv := ""
		for _, vdir := range []string{".venv", "venv"} {
			vp := filepath.Join(p, vdir)
			if st, serr := os.Stat(filepath.Join(vp, "bin", "python")); serr == nil && !st.IsDir() {
				venv = vp
				if !langSet["python"] {
					add(vdir, "python")
				}
				break
			}
		}
		nodeMods := ""
		if st, serr := os.Stat(filepath.Join(p, "node_modules", ".bin")); serr == nil && st.IsDir() {
			nodeMods = filepath.Join(p, "node_modules")
		}

		if len(markers) == 0 {
			return nil
		}
		langs := make([]string, 0, len(langSet))
		for l := range langSet {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		relRoot := "."
		if r, rerr := filepath.Rel(root, p); rerr == nil && r != "" {
			relRoot = filepath.ToSlash(r)
		}
		out = append(out, protocol.RemoteSubProject{
			Root:        p,
			RelRoot:     relRoot,
			Languages:   langs,
			Markers:     markers,
			PythonVenv:  venv,
			NodeModules: nodeMods,
		})
		return nil
	})
	return out
}

func lookupBinary(name string, extraDirs []string) string {
	if filepath.IsAbs(name) {
		if st, err := os.Stat(name); err == nil && !st.IsDir() {
			return name
		}
		return ""
	}
	for _, dir := range extraDirs {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	// Check common user-local install locations even if non-interactive SSH PATH is minimal.
	home, _ := os.UserHomeDir()
	if home != "" {
		for _, sub := range []string{".local/bin", "go/bin", ".cargo/bin", ".npm-global/bin"} {
			cand := filepath.Join(home, sub, name)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

// handleLSPStart spawns a configured stdio language server inside a confined sub-project root.
func (s *Server) handleLSPStart(p protocol.LSPStartParams) (*protocol.LSPStartResult, error) {
	ws := s.getWorkspace(p.WorkspaceID)
	if ws == nil {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace not open")
	}
	targetRoot := strings.TrimSpace(p.Root)
	if targetRoot == "" {
		targetRoot = ws.root
	}
	resolvedRoot, _, err := confinePath([]string{ws.root}, targetRoot, true)
	if err != nil {
		return nil, err
	}
	cmdName := strings.TrimSpace(p.Command)
	if cmdName == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "LSP command is required")
	}

	// Only check project-local .venv/bin and node_modules/.bin when the workspace is trusted.
	var extraBins []string
	var venvDir string
	trusted := ws.trusted && p.Trusted
	if trusted {
		for _, vdir := range []string{".venv", "venv"} {
			vp := filepath.Join(resolvedRoot, vdir)
			if st, serr := os.Stat(filepath.Join(vp, "bin")); serr == nil && st.IsDir() {
				venvDir = vp
				extraBins = append(extraBins, filepath.Join(vp, "bin"))
				break
			}
		}
		if st, serr := os.Stat(filepath.Join(resolvedRoot, "node_modules", ".bin")); serr == nil && st.IsDir() {
			extraBins = append(extraBins, filepath.Join(resolvedRoot, "node_modules", ".bin"))
		}
	}

	resolvedBin := lookupBinary(cmdName, extraBins)
	if resolvedBin == "" {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, fmt.Sprintf("language server %q not found on server", cmdName))
	}

	cmd := exec.Command(resolvedBin, p.Args...)
	cmd.Dir = resolvedRoot
	cmd.Env = buildCleanLSPEnv(venvDir, extraBins, p.Env, trusted)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInvalidParams, err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInvalidParams, err.Error())
	}
	tail := &ringTail{max: 4096}
	cmd.Stderr = tail

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, err.Error())
	}

	sessID := fmt.Sprintf("lsp-%d", s.nextSessionID.Add(1))
	sess := &remoteLSPSession{
		id:      sessID,
		root:    resolvedRoot,
		command: resolvedBin,
		cmd:     cmd,
		stdin:   stdin,
		stderr:  tail,
	}

	s.lspMu.Lock()
	s.lspSessions[sessID] = sess
	s.lspMu.Unlock()

	go s.pumpLSPStdout(sess, stdout)

	return &protocol.LSPStartResult{
		SessionID: sessID,
		Command:   resolvedBin,
		Root:      resolvedRoot,
	}, nil
}

func buildCleanLSPEnv(venvDir string, extraBins []string, custom map[string]string, trusted bool) []string {
	// Section 7.8: minimal environment + HOME, USER, PATH, LANG (and VIRTUAL_ENV only when trusted).
	envMap := map[string]string{}
	for _, k := range []string{"HOME", "USER", "LOGNAME", "PATH", "LANG", "LC_ALL", "TMPDIR", "GOPATH", "GOMODCACHE", "GOCACHE", "CARGO_HOME", "RUSTUP_HOME"} {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			envMap[k] = v
		}
	}
	home, _ := os.UserHomeDir()
	pathParts := make([]string, 0, len(extraBins)+6)
	if trusted {
		pathParts = append(pathParts, extraBins...)
		if venvDir != "" {
			envMap["VIRTUAL_ENV"] = venvDir
		}
	}
	if cur := envMap["PATH"]; cur != "" {
		pathParts = append(pathParts, cur)
	}
	if home != "" {
		pathParts = append(pathParts,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".cargo", "bin"),
		)
	}
	envMap["PATH"] = strings.Join(pathParts, string(os.PathListSeparator))

	if trusted {
		for k, v := range custom {
			if k != "" {
				envMap[k] = v
			}
		}
	}

	env := make([]string, 0, len(envMap))
	for k, v := range envMap {
		env = append(env, k+"="+v)
	}
	return env
}

func (s *Server) pumpLSPStdout(sess *remoteLSPSession, stdout io.ReadCloser) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		frame, err := protocol.ReadFrame(reader)
		if err != nil {
			break
		}
		s.sendNotification(protocol.MethodLSPNotification, protocol.LSPNotification{
			SessionID: sess.id,
			Payload:   json.RawMessage(frame),
		})
	}

	waitErr := sess.cmd.Wait()
	s.lspMu.Lock()
	delete(s.lspSessions, sess.id)
	s.lspMu.Unlock()

	if !sess.closed.Load() {
		errMsg := ""
		if waitErr != nil {
			errMsg = waitErr.Error()
		}
		s.sendNotification(protocol.MethodLSPNotification, protocol.LSPNotification{
			SessionID: sess.id,
			Exited:    true,
			Error:     errMsg,
			Stderr:    sess.stderr.String(),
		})
	}
}

func (s *Server) handleLSPMessage(p protocol.LSPMessageParams) error {
	s.lspMu.Lock()
	sess := s.lspSessions[p.SessionID]
	s.lspMu.Unlock()
	if sess == nil {
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "LSP session not running")
	}
	if len(p.Payload) == 0 {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "empty LSP payload")
	}
	sess.writeMu.Lock()
	err := protocol.WriteFrame(sess.stdin, p.Payload)
	sess.writeMu.Unlock()
	if err != nil {
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrInvalidParams, err.Error())
	}
	return nil
}

func (s *Server) handleLSPStop(p protocol.LSPStopParams) error {
	s.lspMu.Lock()
	sess := s.lspSessions[p.SessionID]
	delete(s.lspSessions, p.SessionID)
	s.lspMu.Unlock()
	if sess == nil {
		return nil
	}
	stopLSPSession(sess)
	return nil
}

func stopLSPSession(sess *remoteLSPSession) {
	sess.closed.Store(true)
	_ = sess.stdin.Close()
	if sess.cmd != nil && sess.cmd.Process != nil {
		_ = sess.cmd.Process.Kill()
	}
}

func (s *Server) stopAllLSPSessions() {
	s.lspMu.Lock()
	sessions := make([]*remoteLSPSession, 0, len(s.lspSessions))
	for id, sess := range s.lspSessions {
		sessions = append(sessions, sess)
		delete(s.lspSessions, id)
	}
	s.lspMu.Unlock()
	for _, sess := range sessions {
		stopLSPSession(sess)
	}
}

func (s *Server) activeLSPCount() int {
	s.lspMu.Lock()
	defer s.lspMu.Unlock()
	return len(s.lspSessions)
}

var _ = errors.New
