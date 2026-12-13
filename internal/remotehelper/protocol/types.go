package protocol

import "encoding/json"

// ProtocolMajor and ProtocolMinor identify the wire protocol version.
// A major mismatch causes Scarp to stop the helper and offer an update;
// minor differences are negotiated via capabilities.
const (
	ProtocolMajor = 1
	ProtocolMinor = 0
)

// Stable error codes carried in JSON-RPC Error.Data.Code.
const (
	ErrOutsideWorkspace = "outside_workspace"
	ErrNotFound         = "not_found"
	ErrPermissionDenied = "permission_denied"
	ErrTooLarge         = "too_large"
	ErrConflict         = "conflict"
	ErrLimitReached     = "limit_reached"
	ErrUnsupported      = "unsupported"
	ErrInvalidParams    = "invalid_params"
	ErrCancelled        = "cancelled"
)

// Standard JSON-RPC 2.0 numeric error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeServerError    = -32000
	CodeCancelled      = -32800
)

// Method names for requests and notifications.
const (
	MethodInitialize      = "initialize"
	MethodWorkspaceOpen   = "workspace/open"
	MethodWorkspaceClose  = "workspace/close"
	MethodFSList          = "fs/list"
	MethodFSRead          = "fs/read"
	MethodFSStat          = "fs/stat"
	MethodFSWrite         = "fs/write"
	MethodFSCreate        = "fs/create"
	MethodFSRename        = "fs/rename"
	MethodFSDelete        = "fs/delete"
	MethodIndexFiles      = "index/files"
	MethodIndexReindex    = "index/reindex"
	MethodSearchText      = "search/text"
	MethodCancel          = "$/cancel"
	MethodHelperStatus    = "helper/status"
	MethodHelperShutdown  = "helper/shutdown"
	MethodWatchChanges    = "watch/changes"
	MethodToolsDetect     = "tools/detect"
	MethodLSPStart        = "lsp/start"
	MethodLSPMessage      = "lsp/message"
	MethodLSPStop         = "lsp/stop"
	MethodLSPNotification = "lsp/notification"
)

// Envelope is a JSON-RPC 2.0 message (request, response, or notification).
type Envelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCErrorData holds the stable string error code and optional detail fields.
type RPCErrorData struct {
	Code    string `json:"code"`
	Detail  string `json:"detail,omitempty"`
	Current string `json:"current,omitempty"` // e.g. current hash on conflict
}

// RPCError is a JSON-RPC 2.0 error object with a stable string code in Data.
type RPCError struct {
	Code    int           `json:"code"`
	Message string        `json:"message"`
	Data    *RPCErrorData `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	if e.Data != nil && e.Data.Code != "" {
		return e.Data.Code + ": " + e.Message
	}
	return e.Message
}

// StringCode returns the stable error code or "" if unset.
func (e *RPCError) StringCode() string {
	if e == nil || e.Data == nil {
		return ""
	}
	return e.Data.Code
}

// NewRPCError builds an RPCError with a stable data.code.
func NewRPCError(numCode int, strCode, message string) *RPCError {
	return &RPCError{
		Code:    numCode,
		Message: message,
		Data:    &RPCErrorData{Code: strCode},
	}
}

// ResourceLimits configures helper memory, watcher, cache and idle limits.
type ResourceLimits struct {
	MaxMemoryMB    int `json:"maxMemoryMB,omitempty"`
	MaxWatchedDirs int `json:"maxWatchedDirs,omitempty"`
	MaxFileBytes   int `json:"maxFileBytes,omitempty"`
	MaxCacheMB     int `json:"maxCacheMB,omitempty"`
	IdleMinutes    int `json:"idleMinutes,omitempty"`
}

// InitializeParams is the first message Scarp sends to scarp-server.
type InitializeParams struct {
	ProtocolVersion int            `json:"protocolVersion"`
	ProtocolMinor   int            `json:"protocolMinor,omitempty"`
	ClientVersion   string         `json:"clientVersion"`
	Capabilities    []string       `json:"capabilities"`
	Limits          ResourceLimits `json:"limits"`
}

// InitializeResult is returned by scarp-server on initialize.
type InitializeResult struct {
	ProtocolVersion int      `json:"protocolVersion"`
	ProtocolMinor   int      `json:"protocolMinor"`
	HelperVersion   string   `json:"helperVersion"`
	Platform        string   `json:"platform"`
	Capabilities    []string `json:"capabilities"`
	HomeDir         string   `json:"homeDir"`
}

// WorkspaceOpenParams registers a workspace root and starts indexing & watching.
type WorkspaceOpenParams struct {
	Root    string `json:"root"`
	Trusted bool   `json:"trusted,omitempty"`
}

// WorkspaceOpenResult identifies an opened workspace.
type WorkspaceOpenResult struct {
	WorkspaceID string `json:"workspaceId"`
	Root        string `json:"root"`
	IsGitRepo   bool   `json:"isGitRepo"`
	WatchMode   string `json:"watchMode"` // "inotify" | "polling" | "off"
	WatchHint   string `json:"watchHint,omitempty"`
}

// WorkspaceCloseParams drops a workspace root and its index from memory.
type WorkspaceCloseParams struct {
	WorkspaceID string `json:"workspaceId"`
}

// FSListParams lists one directory. AllowBrowse lets the pre-open folder picker read outside roots.
type FSListParams struct {
	Path        string `json:"path"`
	AllowBrowse bool   `json:"allowBrowse,omitempty"`
}

// FSEntry describes one directory entry.
type FSEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	IsSymlink bool   `json:"isSymlink,omitempty"`
	Size      int64  `json:"size"`
	Mode      string `json:"mode"`
	ModTime   string `json:"modTime"`
}

// FSListResult holds the resolved directory path and sorted entries.
type FSListResult struct {
	Path    string    `json:"path"`
	Entries []FSEntry `json:"entries"`
}

// FSReadParams requests a file's contents.
type FSReadParams struct {
	Path     string `json:"path"`
	MaxBytes int64  `json:"maxBytes,omitempty"`
}

// FSReadResult returns text or base64 binary content alongside mtime and SHA-256 hash.
type FSReadResult struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Content    string `json:"content"`
	IsBinary   bool   `json:"isBinary"`
	IsBase64   bool   `json:"isBase64,omitempty"`
	Size       int64  `json:"size"`
	ModTime    string `json:"modTime"`
	ContentSHA string `json:"contentSha"`
}

// FSStatParams requests metadata for a batch of paths.
type FSStatParams struct {
	Paths []string `json:"paths"`
}

// FSStatItem reports metadata for one requested path.
type FSStatItem struct {
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
	Error   string `json:"error,omitempty"`
}

// FSStatResult is the batch stat response.
type FSStatResult struct {
	Items []FSStatItem `json:"items"`
}

// FSWriteParams requests an atomic save with optional conflict check.
type FSWriteParams struct {
	Path         string `json:"path"`
	Content      string `json:"content"`
	IsBase64     bool   `json:"isBase64,omitempty"`
	ExpectedHash string `json:"expectedHash,omitempty"`
}

// FSWriteResult returns the new file size, mtime, SHA-256 hash and any fallback warning.
type FSWriteResult struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	ModTime    string `json:"modTime"`
	ContentSHA string `json:"contentSha"`
	Warning    string `json:"warning,omitempty"`
}

// FSCreateParams creates a new file or directory inside a workspace.
type FSCreateParams struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

// FSRenameParams renames/moves a file or directory inside a workspace.
type FSRenameParams struct {
	OldPath string `json:"oldPath"`
	NewPath string `json:"newPath"`
}

// FSDeleteParams deletes a file or directory inside a workspace.
type FSDeleteParams struct {
	Path string `json:"path"`
}

// IndexFilesParams queries fuzzy Go to File matches.
type IndexFilesParams struct {
	WorkspaceID string `json:"workspaceId"`
	Query       string `json:"query"`
	Limit       int    `json:"limit,omitempty"`
}

// IndexedFileEntry is a single fuzzy-matched file path.
type IndexedFileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Score   int    `json:"score,omitempty"`
}

// IndexFilesResult returns top-ranked file matches and total indexed file count.
type IndexFilesResult struct {
	Files      []IndexedFileEntry `json:"files"`
	TotalFiles int                `json:"totalFiles"`
	Indexing   bool               `json:"indexing"`
}

// IndexReindexParams forces a fresh walk & trigram rebuild of one workspace.
type IndexReindexParams struct {
	WorkspaceID string `json:"workspaceId"`
}

// SearchTextParams searches text across a workspace.
type SearchTextParams struct {
	WorkspaceID   string `json:"workspaceId"`
	Query         string `json:"query"`
	Regex         bool   `json:"regex,omitempty"`
	CaseSensitive bool   `json:"caseSensitive,omitempty"`
	Include       string `json:"include,omitempty"`
	Exclude       string `json:"exclude,omitempty"`
	MaxResults    int    `json:"maxResults,omitempty"`
}

// SearchMatch is a single matching line inside a file.
type SearchMatch struct {
	Line       int    `json:"line"`
	Col        int    `json:"col"`
	LineText   string `json:"lineText"`
	MatchStart int    `json:"matchStart"`
	MatchEnd   int    `json:"matchEnd"`
}

// SearchFileResult groups all matches in one file.
type SearchFileResult struct {
	Path    string        `json:"path"`
	RelPath string        `json:"relPath"`
	Name    string        `json:"name"`
	Matches []SearchMatch `json:"matches"`
}

// SearchTextResult returns all search matches.
type SearchTextResult struct {
	Files        []SearchFileResult `json:"files"`
	TotalMatches int                `json:"totalMatches"`
	Truncated    bool               `json:"truncated"`
	UsedTrigrams bool               `json:"usedTrigrams"`
}

// CancelParams cancels an in-flight JSON-RPC request by ID.
type CancelParams struct {
	ID int64 `json:"id"`
}

// HelperStatusResult reports helper health, resource usage, index & watcher metrics.
type HelperStatusResult struct {
	Version        string `json:"version"`
	Platform       string `json:"platform"`
	PID            int    `json:"pid"`
	UptimeSeconds  int64  `json:"uptimeSeconds"`
	MemoryBytes    uint64 `json:"memoryBytes"`
	Workspaces     int    `json:"workspaces"`
	IndexedFiles   int    `json:"indexedFiles"`
	TrigramFiles   int    `json:"trigramFiles"`
	TrigramDropped bool   `json:"trigramDropped"`
	WatchedDirs    int    `json:"watchedDirs"`
	WatchMode      string `json:"watchMode"` // "inotify" | "polling" | "off"
	WatchHint      string `json:"watchHint,omitempty"`
	ActiveLSPs     int    `json:"activeLsps"`
}

// WatchChangeEvent is one debounced filesystem event.
type WatchChangeEvent struct {
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Kind    string `json:"kind"` // created | changed | deleted | renamed
	IsDir   bool   `json:"isDir"`
}

// WatchChangesNotification is pushed from scarp-server to Scarp when watched files change.
type WatchChangesNotification struct {
	WorkspaceID string             `json:"workspaceId"`
	Root        string             `json:"root"`
	Events      []WatchChangeEvent `json:"events"`
	WatchMode   string             `json:"watchMode,omitempty"`
	WatchHint   string             `json:"watchHint,omitempty"`
}

// ToolsDetectParams asks the helper to discover sub-projects and installed language tools.
type ToolsDetectParams struct {
	WorkspaceID string `json:"workspaceId"`
}

// RemoteSubProject describes a detected sub-project root inside a remote workspace/monorepo.
type RemoteSubProject struct {
	Root        string   `json:"root"`
	RelRoot     string   `json:"relRoot"`
	Languages   []string `json:"languages"`
	Markers     []string `json:"markers"`
	PythonVenv  string   `json:"pythonVenv,omitempty"`
	NodeModules string   `json:"nodeModules,omitempty"`
}

// RemoteToolInfo reports whether a language server or toolchain binary exists on the server.
type RemoteToolInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	Command     string `json:"command"`
	Found       bool   `json:"found"`
	Path        string `json:"path,omitempty"`
	InstallHint string `json:"installHint,omitempty"`
}

// ToolsDetectResult lists discovered sub-projects and tool availability on the remote host.
type ToolsDetectResult struct {
	WorkspaceID string             `json:"workspaceId"`
	SubProjects []RemoteSubProject `json:"subProjects"`
	Tools       []RemoteToolInfo   `json:"tools"`
}

// LSPStartParams asks scarp-server to spawn a whitelisted stdio LSP server in a confined root.
type LSPStartParams struct {
	WorkspaceID string            `json:"workspaceId"`
	ServerID    string            `json:"serverId"`
	Root        string            `json:"root"`
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Trusted     bool              `json:"trusted,omitempty"`
}

// LSPStartResult identifies a running remote LSP proxy session.
type LSPStartResult struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	Root      string `json:"root"`
}

// LSPMessageParams forwards a single JSON-RPC LSP payload to a running remote LSP session.
type LSPMessageParams struct {
	SessionID string          `json:"sessionId"`
	Payload   json.RawMessage `json:"payload"`
}

// LSPStopParams terminates a remote LSP session.
type LSPStopParams struct {
	SessionID string `json:"sessionId"`
}

// LSPNotification carries an incoming LSP payload or exit status from scarp-server to Scarp.
type LSPNotification struct {
	SessionID string          `json:"sessionId"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Exited    bool            `json:"exited,omitempty"`
	Error     string          `json:"error,omitempty"`
	Stderr    string          `json:"stderr,omitempty"`
}
