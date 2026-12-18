package diag

import (
	"bufio"
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/history"
	"scarp/internal/lsp"
	"scarp/internal/memwatch"
	"scarp/internal/terminal"
	"scarp/internal/tools"
	"scarp/internal/workspace"
)

const macBundleID = "dev.scarp.ide"

// LSPProcUsage describes the real RSS memory of one running LSP server child process.
type LSPProcUsage struct {
	ServerName string `json:"serverName"`
	PID        int    `json:"pid"`
	RSSBytes   int64  `json:"rssBytes"`
}

// TerminalProcUsage describes one running embedded PTY shell / SSH / Docker exec process tree.
type TerminalProcUsage struct {
	ID       string `json:"id"`
	Shell    string `json:"shell"`
	Cwd      string `json:"cwd"`
	PID      int    `json:"pid"`
	RSSBytes int64  `json:"rssBytes"`
	// TopProcesses are the largest processes running in this terminal, biggest first.
	TopProcesses []HelperProcUsage `json:"topProcesses"`
}

// ProjectResourceUsage summarizes backend memory and disk cache attributed to one open project.
type ProjectResourceUsage struct {
	Root             string         `json:"root"`
	Name             string         `json:"name"`
	Active           bool           `json:"active"`
	IndexFiles       int            `json:"indexFiles"`
	IndexSymbols     int            `json:"indexSymbols"`
	IndexRamBytes    int64          `json:"indexRamBytes"`
	LSPServers       []LSPProcUsage `json:"lspServers"`
	LSPRamBytes      int64          `json:"lspRamBytes"`
	TotalRamBytes    int64          `json:"totalRamBytes"`
	HistoryDiskBytes int64          `json:"historyDiskBytes"`
	HistorySnapshots int            `json:"historySnapshots"`
}

// CacheItem describes one on-disk cache or storage location used by Scarp.
type CacheItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	FileCount int    `json:"fileCount"`
	Clearable bool   `json:"clearable"`
}

// HelperProcUsage describes one process that works for Scarp, such as a WebKit helper.
type HelperProcUsage struct {
	Name  string `json:"name"`
	PID   int    `json:"pid"`
	Bytes int64  `json:"bytes"`
}

// AppMemorySummary captures total process-tree RAM and Go runtime memory stats.
//
// On macOS every process is measured by its physical footprint, the figure Activity
// Monitor shows; elsewhere by RSS. Metric says which one was used.
type AppMemorySummary struct {
	Metric           string            `json:"metric"`
	MainPID          int               `json:"mainPid"`
	MainProcessBytes int64             `json:"mainProcessBytes"`
	WebViewBytes     int64             `json:"webViewBytes"`
	WebViewProcesses []HelperProcUsage `json:"webViewProcesses"`
	LSPServersBytes  int64             `json:"lspServersBytes"`
	// TerminalsBytes is what the user's own programs in terminals use (shells, dev
	// servers, workers). It is reported apart and not part of TotalAppBytes.
	TerminalsBytes int64 `json:"terminalsBytes"`
	// TotalAppBytes is Scarp itself: the core, its WebView and the language servers it runs.
	TotalAppBytes    int64 `json:"totalAppBytes"`
	GoHeapAllocBytes int64 `json:"goHeapAllocBytes"`
	GoHeapInuseBytes int64 `json:"goHeapInuseBytes"`
	GoSysBytes       int64 `json:"goSysBytes"`
	// GoRetainedBytes is memory the Go runtime holds from the OS (Sys minus pages already returned).
	GoRetainedBytes int64 `json:"goRetainedBytes"`
	// GoMemoryLimitBytes is the soft limit set with GOMEMLIMIT / debug.SetMemoryLimit.
	GoMemoryLimitBytes int64 `json:"goMemoryLimitBytes"`
	Goroutines         int   `json:"goroutines"`
}

// ResourceUsage is the complete real-time memory and disk storage snapshot for Scarp.
type ResourceUsage struct {
	CollectedAtUnix       int64                  `json:"collectedAtUnix"`
	Memory                AppMemorySummary       `json:"memory"`
	Projects              []ProjectResourceUsage `json:"projects"`
	Terminals             []TerminalProcUsage    `json:"terminals"`
	Caches                []CacheItem            `json:"caches"`
	TotalDiskBytes        int64                  `json:"totalDiskBytes"`
	ClosedHistoryBytes    int64                  `json:"closedHistoryBytes"`
	ClosedHistorySnapCnt  int                    `json:"closedHistorySnapCnt"`
	OrphanedIndexRamBytes int64                  `json:"orphanedIndexRamBytes"`
	// History is the memory of the last minutes, oldest first, one sample every 5 seconds.
	History     []MemorySample  `json:"history"`
	Peaks       MemoryPeaks     `json:"peaks"`
	GoBreakdown GoHeapBreakdown `json:"goBreakdown"`
	Hints       []MemoryHint    `json:"hints"`
	// GoMemory is how the Go process fared under its memory limit over the last minute.
	GoMemory memwatch.Status `json:"goMemory"`
}

var goMemoryStatus atomic.Pointer[func() memwatch.Status]

// SetGoMemoryStatus gives the usage report the memory watcher's view of the last minute. A
// package function so the frontend bindings don't expose it.
func SetGoMemoryStatus(fn func() memwatch.Status) {
	goMemoryStatus.Store(&fn)
}

// Service exposes real-time memory, per-project footprint, and disk cache inspection & cleanup.
type Service struct {
	ws    *workspace.Service
	lsp   *lsp.Service
	hist  *history.Service
	term  *terminal.Service
	tools *tools.Service

	diskMu sync.Mutex
	disk   *diskSnapshot

	history memoryHistory
}

// diskSnapshot holds the on-disk sizes, which need directory walks: the status bar
// polls usage every few seconds, while these sizes change rarely.
type diskSnapshot struct {
	at time.Time
	// histMu guards projectHist: the snapshot is shared by every GetResourceUsage call
	// running at once, and each one fills in the projects it has not seen yet.
	histMu      sync.Mutex
	projectHist map[string][2]int64 // root -> {bytes, snapshots}
	totalBytes  int64
	totalSnaps  int
	histBaseDir string
	caches      []CacheItem
}

const diskSnapshotTTL = 30 * time.Second

// NewService creates a Diagnostics Service wired to the live IDE subsystems.
func NewService(ws *workspace.Service, lspSvc *lsp.Service, histSvc *history.Service, termSvc *terminal.Service, toolsSvc *tools.Service) *Service {
	return &Service{
		ws:    ws,
		lsp:   lspSvc,
		hist:  histSvc,
		term:  termSvc,
		tools: toolsSvc,
	}
}

// GetResourceUsage collects real-time RAM (process RSS + Go runtime + LSP + symbol indexes)
// and on-disk storage/cache sizes for the entire app and each open project.
func (s *Service) GetResourceUsage() (*ResourceUsage, error) {
	s.startSampler()
	procs := snapshotProcessTable()
	mainPID := os.Getpid()
	measure, metric := processMeter(procs)

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	accounted := map[int]bool{mainPID: true}

	// 1. Measure running LSP servers grouped by workspace root.
	lspByRoot := make(map[string][]LSPProcUsage)
	lspRamByRoot := make(map[string]int64)
	var totalLSPRam int64
	if s.lsp != nil {
		for _, srv := range s.lsp.SnapshotRunningServers() {
			rss := subtreeRSS(srv.PID, procs, accounted, measure)
			totalLSPRam += rss
			lspRamByRoot[srv.WorkspaceRoot] += rss
			lspByRoot[srv.WorkspaceRoot] = append(lspByRoot[srv.WorkspaceRoot], LSPProcUsage{
				ServerName: srv.ServerName,
				PID:        srv.PID,
				RSSBytes:   rss,
			})
		}
	}

	// 2. Measure running embedded PTY terminals (local shells, SSH, Docker exec).
	var termList []TerminalProcUsage
	var totalTermRam int64
	if s.term != nil {
		for _, sess := range s.term.SnapshotRunningSessions() {
			before := make(map[int]bool, len(accounted))
			for pid := range accounted {
				before[pid] = true
			}
			rss := subtreeRSS(sess.PID, procs, accounted, measure)
			totalTermRam += rss
			termList = append(termList, TerminalProcUsage{
				ID:           sess.ID,
				Shell:        sess.Shell,
				Cwd:          sess.Cwd,
				PID:          sess.PID,
				RSSBytes:     rss,
				TopProcesses: topProcesses(accounted, before, procs, measure, 5),
			})
		}
	}

	// 3. Measure main Scarp process + remaining child processes + the WebKit helpers
	// macOS attributes to Scarp (they are spawned by launchd, not by Scarp).
	mainRSS := measure(mainPID)
	webViewRSS := unaccountedChildrenRSS(mainPID, procs, accounted, measure)
	var webViewProcs []HelperProcUsage
	helpers := helperProcesses(mainPID)
	for _, pid := range helpers {
		if accounted[pid] {
			continue
		}
		accounted[pid] = true
		b := measure(pid)
		webViewRSS += b
		webViewProcs = append(webViewProcs, HelperProcUsage{Name: helperName(procs[pid].comm), PID: pid, Bytes: b})
	}
	sort.Slice(webViewProcs, func(i, j int) bool { return webViewProcs[i].Bytes > webViewProcs[j].Bytes })

	// 4. Snapshot symbol index memory per workspace.
	indexMem := map[string]lsp.IndexMemoryInfo{}
	if s.lsp != nil {
		indexMem = s.lsp.SnapshotIndexMemory()
	}

	disk := s.diskUsage()

	// 5. Build per-open-project breakdown.
	var projects []ProjectResourceUsage
	openSet := map[string]bool{}
	var openHistoryBytes int64
	var openHistorySnaps int

	if s.ws != nil {
		snap := s.ws.GetWorkspaces()
		if snap != nil {
			for _, w := range snap.Workspaces {
				cleanRoot := filepath.Clean(w.Root)
				openSet[cleanRoot] = true

				idxInfo := indexMem[cleanRoot]
				lspList := lspByRoot[cleanRoot]
				sort.Slice(lspList, func(i, j int) bool {
					return lspList[i].RSSBytes > lspList[j].RSSBytes
				})
				lspRam := lspRamByRoot[cleanRoot]

				var histBytes int64
				var histSnaps int
				if s.hist != nil {
					histBytes, histSnaps = disk.projectHistory(cleanRoot, s.hist.ProjectDiskUsage)
				}
				openHistoryBytes += histBytes
				openHistorySnaps += histSnaps

				projects = append(projects, ProjectResourceUsage{
					Root:             cleanRoot,
					Name:             w.Name,
					Active:           filepath.Clean(snap.ActiveRoot) == cleanRoot,
					IndexFiles:       idxInfo.Files,
					IndexSymbols:     idxInfo.Symbols,
					IndexRamBytes:    idxInfo.EstimatedBytes,
					LSPServers:       lspList,
					LSPRamBytes:      lspRam,
					TotalRamBytes:    idxInfo.EstimatedBytes + lspRam,
					HistoryDiskBytes: histBytes,
					HistorySnapshots: histSnaps,
				})
			}
		}
	}

	var orphanedIndexRam, totalIndexRam int64
	for root, idxInfo := range indexMem {
		totalIndexRam += idxInfo.EstimatedBytes
		if !openSet[root] {
			orphanedIndexRam += idxInfo.EstimatedBytes
		}
	}

	// 6. On-disk application cache & storage (cached, see diskSnapshot).
	closedHistBytes := maxInt64(0, disk.totalBytes-openHistoryBytes)
	closedHistSnaps := maxInt(0, disk.totalSnaps-openHistorySnaps)

	caches := disk.caches
	var totalDisk int64
	for _, c := range caches {
		totalDisk += c.Bytes
	}

	u := &ResourceUsage{
		CollectedAtUnix: time.Now().Unix(),
		Memory: AppMemorySummary{
			Metric:           metric,
			MainPID:          mainPID,
			MainProcessBytes: mainRSS,
			WebViewBytes:     webViewRSS,
			WebViewProcesses: webViewProcs,
			LSPServersBytes:  totalLSPRam,
			TerminalsBytes:   totalTermRam,
			TotalAppBytes:    mainRSS + webViewRSS + totalLSPRam + totalTermRam,
			GoHeapAllocBytes: int64(ms.HeapAlloc),
			GoHeapInuseBytes: int64(ms.HeapInuse),
			GoSysBytes:       int64(ms.Sys),
			GoRetainedBytes:  int64(ms.Sys - ms.HeapReleased),
			GoMemoryLimitBytes: func() int64 {
				if l := debug.SetMemoryLimit(-1); l != math.MaxInt64 {
					return l
				}
				return 0
			}(),
			Goroutines: runtime.NumGoroutine(),
		},
		Projects:              projects,
		Terminals:             termList,
		Caches:                caches,
		TotalDiskBytes:        totalDisk,
		ClosedHistoryBytes:    closedHistBytes,
		ClosedHistorySnapCnt:  closedHistSnaps,
		OrphanedIndexRamBytes: orphanedIndexRam,
	}

	history := s.history.snapshot()
	cur := MemorySample{
		AtUnixMs:     time.Now().UnixMilli(),
		TotalBytes:   mainRSS + webViewRSS,
		CoreBytes:    mainRSS,
		WebViewBytes: webViewRSS,
		GoHeapBytes:  int64(ms.HeapAlloc), //nolint:gosec // heap size fits int64
	}
	u.History = history
	u.Peaks = historyPeaks(history, cur, mainPID, helpers)
	u.GoBreakdown = goHeapBreakdown(&ms, totalIndexRam)
	if fn := goMemoryStatus.Load(); fn != nil {
		u.GoMemory = (*fn)()
	}
	u.Hints = buildHints(u, u.GoBreakdown)
	return u, nil
}

// RunGC triggers Go garbage collection and returns unused memory pages to the OS, then returns fresh usage.
func (s *Service) RunGC() (*ResourceUsage, error) {
	runtime.GC()
	debug.FreeOSMemory()
	s.invalidateDisk()
	return s.GetResourceUsage()
}

// ClearProjectHistory deletes Local History disk snapshots for a single workspace.
func (s *Service) ClearProjectHistory(workspaceRoot string) (*ResourceUsage, error) {
	if s.hist != nil {
		if err := s.hist.ClearProjectHistory(workspaceRoot); err != nil {
			return nil, err
		}
	}
	s.invalidateDisk()
	return s.GetResourceUsage()
}

// ClearAllHistory deletes all Local History snapshots across all workspaces.
func (s *Service) ClearAllHistory() (*ResourceUsage, error) {
	if s.hist != nil {
		if err := s.hist.ClearAllHistory(); err != nil {
			return nil, err
		}
	}
	s.invalidateDisk()
	return s.GetResourceUsage()
}

// ClearProjectIndex drops the in-memory symbol index for a workspace and runs GC.
func (s *Service) ClearProjectIndex(workspaceRoot string) (*ResourceUsage, error) {
	if s.lsp != nil {
		s.lsp.DropWorkspaceIndex(workspaceRoot)
	}
	runtime.GC()
	debug.FreeOSMemory()
	s.invalidateDisk()
	return s.GetResourceUsage()
}

// ClearWebKitCache removes macOS WebView/WebKit disk caches for Scarp.
func (s *Service) ClearWebKitCache() (*ResourceUsage, error) {
	for _, p := range webKitCacheDirs() {
		_ = os.RemoveAll(p)
	}
	s.invalidateDisk()
	return s.GetResourceUsage()
}

// ClearManagedTools removes all Scarp-managed language servers and formatters from disk.
func (s *Service) ClearManagedTools() (*ResourceUsage, error) {
	if s.tools != nil {
		if err := s.tools.ClearAllManagedTools(); err != nil {
			return nil, err
		}
	}
	s.invalidateDisk()
	return s.GetResourceUsage()
}

func (s *Service) collectCaches(histBaseDir string, totalHistBytes int64, totalHistSnaps int) []CacheItem {
	var items []CacheItem

	// 1. Local History snapshots
	items = append(items, CacheItem{
		Key:       "local-history",
		Label:     "Local History Snapshots",
		Path:      histBaseDir,
		Bytes:     totalHistBytes,
		FileCount: totalHistSnaps,
		Clearable: true,
	})

	// 2. Managed Language Tools (LSP servers & formatters in Application Support/scarp/tools)
	toolsBaseDir := tools.BaseDir()
	var toolsBytes int64
	var toolsFiles int
	if s.tools != nil {
		toolsBytes, toolsFiles = s.tools.TotalDiskUsage()
	} else {
		toolsBytes, toolsFiles = measureDirExcluding(toolsBaseDir)
	}
	items = append(items, CacheItem{
		Key:       "language-tools",
		Label:     "Language Tools (LSP & Formatters)",
		Path:      toolsBaseDir,
		Bytes:     toolsBytes,
		FileCount: toolsFiles,
		Clearable: true,
	})

	// 3. App Config & Workspace State (Application Support/scarp excluding local-history & tools)
	cfgDir := ""
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		cfgDir = filepath.Join(base, "scarp")
	}
	cfgBytes, cfgFiles := measureDirExcluding(cfgDir, histBaseDir, toolsBaseDir)
	items = append(items, CacheItem{
		Key:       "app-config",
		Label:     "Settings & Workspace State",
		Path:      cfgDir,
		Bytes:     cfgBytes,
		FileCount: cfgFiles,
		Clearable: false,
	})

	// 4. WebKit / WebView Disk Cache (macOS ~/Library/Caches/dev.scarp.ide & ~/Library/WebKit/dev.scarp.ide)
	wkDirs := webKitCacheDirs()
	var wkBytes int64
	var wkFiles int
	for _, d := range wkDirs {
		b, n := measureDirExcluding(d)
		wkBytes += b
		wkFiles += n
	}
	wkLabelPath := ""
	if len(wkDirs) > 0 {
		wkLabelPath = wkDirs[0]
	}
	items = append(items, CacheItem{
		Key:       "webkit-cache",
		Label:     "WebView / WebKit Cache",
		Path:      wkLabelPath,
		Bytes:     wkBytes,
		FileCount: wkFiles,
		Clearable: true,
	})

	// 5. SSH ControlMaster temporary sockets
	sshDir := filepath.Join(os.TempDir(), "scarp-ssh-ctl")
	sshBytes, sshFiles := measureDirExcluding(sshDir)
	items = append(items, CacheItem{
		Key:       "ssh-ctl",
		Label:     "SSH ControlMaster Sockets",
		Path:      sshDir,
		Bytes:     sshBytes,
		FileCount: sshFiles,
		Clearable: false,
	})

	return items
}

func webKitCacheDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	if runtime.GOOS == "darwin" {
		return []string{
			filepath.Join(home, "Library", "Caches", macBundleID),
			filepath.Join(home, "Library", "WebKit", macBundleID),
		}
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return []string{filepath.Join(cacheDir, "scarp")}
	}
	return nil
}

func measureDirExcluding(root string, excludeDirs ...string) (int64, int) {
	if strings.TrimSpace(root) == "" {
		return 0, 0
	}
	excludeSet := make(map[string]bool, len(excludeDirs))
	for _, d := range excludeDirs {
		if d != "" {
			excludeSet[filepath.Clean(d)] = true
		}
	}
	var totalBytes int64
	var files int
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if excludeSet[filepath.Clean(p)] {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			totalBytes += info.Size()
			files++
		}
		return nil
	})
	return totalBytes, files
}

// ==================== Process RSS table via POSIX ps ====================

type procEntry struct {
	pid      int
	ppid     int
	rssBytes int64
	comm     string
}

func snapshotProcessTable() map[int]procEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,rss=,comm=")
	out, err := cmd.Output()
	if err != nil {
		return map[int]procEntry{}
	}
	return parseProcessTable(out)
}

func parseProcessTable(raw []byte) map[int]procEntry {
	table := make(map[int]procEntry, 256)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		rssKiB, err3 := strconv.ParseInt(fields[2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || pid <= 0 {
			continue
		}
		comm := strings.Join(fields[3:], " ")
		table[pid] = procEntry{
			pid:      pid,
			ppid:     ppid,
			rssBytes: rssKiB * 1024,
			comm:     comm,
		}
	}
	return table
}

func buildChildrenMap(procs map[int]procEntry) map[int][]int {
	children := make(map[int][]int, len(procs)/4)
	for pid, entry := range procs {
		if entry.ppid > 0 && entry.ppid != pid {
			children[entry.ppid] = append(children[entry.ppid], pid)
		}
	}
	return children
}

func subtreeRSS(rootPID int, procs map[int]procEntry, accounted map[int]bool, measure func(int) int64) int64 {
	if rootPID <= 0 {
		return 0
	}
	children := buildChildrenMap(procs)
	var sum int64
	stack := []int{rootPID}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if accounted[cur] {
			continue
		}
		accounted[cur] = true
		if _, ok := procs[cur]; ok {
			sum += measure(cur)
		}
		for _, ch := range children[cur] {
			if !accounted[ch] {
				stack = append(stack, ch)
			}
		}
	}
	return sum
}

func unaccountedChildrenRSS(rootPID int, procs map[int]procEntry, accounted map[int]bool, measure func(int) int64) int64 {
	children := buildChildrenMap(procs)
	var sum int64
	stack := append([]int{}, children[rootPID]...)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if accounted[cur] {
			continue
		}
		accounted[cur] = true
		if _, ok := procs[cur]; ok {
			sum += measure(cur)
		}
		for _, ch := range children[cur] {
			if !accounted[ch] {
				stack = append(stack, ch)
			}
		}
	}
	return sum
}

// topProcesses returns the n largest processes that are in accounted but not in before.
func topProcesses(accounted, before map[int]bool, procs map[int]procEntry, measure func(int) int64, n int) []HelperProcUsage {
	var list []HelperProcUsage
	for pid := range accounted {
		if before[pid] {
			continue
		}
		p, ok := procs[pid]
		if !ok {
			continue
		}
		list = append(list, HelperProcUsage{Name: filepath.Base(p.comm), PID: pid, Bytes: measure(pid)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Bytes > list[j].Bytes })
	if len(list) > n {
		list = list[:n]
	}
	return list
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// processMeter returns how to measure one process: physical footprint where the OS
// reports it (macOS), RSS from the ps table otherwise.
func processMeter(procs map[int]procEntry) (func(int) int64, string) {
	if physFootprint(os.Getpid()) > 0 {
		return func(pid int) int64 {
			if b := physFootprint(pid); b >= 0 {
				return b
			}
			return procs[pid].rssBytes
		}, "footprint"
	}
	return func(pid int) int64 { return procs[pid].rssBytes }, "rss"
}

// helperName turns an executable path such as
// .../com.apple.WebKit.WebContent.xpc/Contents/MacOS/com.apple.WebKit.WebContent into "WebContent".
func helperName(comm string) string {
	name := filepath.Base(comm)
	name = strings.TrimPrefix(name, "com.apple.WebKit.")
	if name == "" || name == "." {
		return "helper"
	}
	return name
}

func (s *Service) diskUsage() *diskSnapshot {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()
	if s.disk != nil && time.Since(s.disk.at) < diskSnapshotTTL {
		return s.disk
	}
	d := &diskSnapshot{at: time.Now(), projectHist: map[string][2]int64{}}
	if s.hist != nil {
		d.histBaseDir = s.hist.BaseDir()
		d.totalBytes, d.totalSnaps = s.hist.TotalDiskUsage()
	}
	d.caches = s.collectCaches(d.histBaseDir, d.totalBytes, d.totalSnaps)
	s.disk = d
	return d
}

// projectHistory returns the Local History size of root, measuring it once per snapshot.
func (d *diskSnapshot) projectHistory(root string, measure func(string) (int64, int)) (int64, int) {
	d.histMu.Lock()
	defer d.histMu.Unlock()
	if h, ok := d.projectHist[root]; ok {
		return h[0], int(h[1])
	}
	bytes, snaps := measure(root)
	d.projectHist[root] = [2]int64{bytes, int64(snaps)}
	return bytes, snaps
}

func (s *Service) invalidateDisk() {
	s.diskMu.Lock()
	s.disk = nil
	s.diskMu.Unlock()
}
