package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"sync"
	"time"

	"scarp/internal/memwatch"
)

// MemorySample is one point of the memory history shown as a chart.
type MemorySample struct {
	AtUnixMs     int64 `json:"atUnixMs"`
	TotalBytes   int64 `json:"totalBytes"`
	CoreBytes    int64 `json:"coreBytes"`
	WebViewBytes int64 `json:"webViewBytes"`
	GoHeapBytes  int64 `json:"goHeapBytes"`
}

// GoHeapBreakdown splits the Go runtime's memory by what holds it.
type GoHeapBreakdown struct {
	// SymbolIndexBytes is the estimated size of all in-memory symbol indexes.
	SymbolIndexBytes int64 `json:"symbolIndexBytes"`
	// OtherLiveBytes is the rest of the allocated heap: caches, buffers, garbage not yet collected.
	OtherLiveBytes int64 `json:"otherLiveBytes"`
	// StackBytes is goroutine stacks.
	StackBytes int64 `json:"stackBytes"`
	// RuntimeBytes is GC metadata, span tables and other runtime structures.
	RuntimeBytes int64 `json:"runtimeBytes"`
	// FreeHeldBytes is heap the runtime has freed but not yet returned to the OS.
	FreeHeldBytes int64 `json:"freeHeldBytes"`
}

// MemoryPeaks holds the highest values reached since launch.
type MemoryPeaks struct {
	CoreBytes    int64 `json:"coreBytes"`
	WebViewBytes int64 `json:"webViewBytes"`
	TotalBytes   int64 `json:"totalBytes"`
}

// MemoryHint is a suggestion to free memory, optionally with an action the UI can run.
type MemoryHint struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // "info" | "warn"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Bytes    int64  `json:"bytes"`
	// Action is "gc", "drop-index" (Target = workspace root), "drop-inactive-indexes" or "".
	Action string `json:"action"`
	Target string `json:"target"`
}

const (
	memorySampleEvery = 5 * time.Second
	memorySampleKeep  = 180 // 15 minutes
)

type memoryHistory struct {
	once    sync.Once
	mu      sync.Mutex
	samples []MemorySample
}

func (h *memoryHistory) add(sm MemorySample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.samples = append(h.samples, sm)
	if len(h.samples) > memorySampleKeep {
		h.samples = append(h.samples[:0:0], h.samples[len(h.samples)-memorySampleKeep:]...)
	}
}

func (h *memoryHistory) snapshot() []MemorySample {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]MemorySample(nil), h.samples...)
}

// startSampler records memory every few seconds so the UI can show the last minutes,
// not only the moment it was opened. It starts with the first usage request.
func (s *Service) startSampler() {
	s.history.once.Do(func() {
		go func() {
			s.history.add(s.sampleMemory())
			t := time.NewTicker(memorySampleEvery)
			defer t.Stop()
			for range t.C {
				s.history.add(s.sampleMemory())
			}
		}()
	})
}

// sampleMemory measures the main process, its WebKit helpers and the Go heap without
// running ps: on macOS it reads footprints directly, elsewhere only the Go figures move.
func (s *Service) sampleMemory() MemorySample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	mainPID := os.Getpid()
	sm := MemorySample{AtUnixMs: time.Now().UnixMilli(), GoHeapBytes: int64(ms.HeapAlloc)} //nolint:gosec // heap size fits int64
	if fp := physFootprint(mainPID); fp > 0 {
		sm.CoreBytes = fp
		for _, pid := range helperProcesses(mainPID) {
			if b := physFootprint(pid); b > 0 {
				sm.WebViewBytes += b
			}
		}
	} else {
		sm.CoreBytes = int64(ms.Sys - ms.HeapReleased) //nolint:gosec // memory size fits int64
	}
	sm.TotalBytes = sm.CoreBytes + sm.WebViewBytes
	return sm
}

func goHeapBreakdown(ms *runtime.MemStats, indexBytes int64) GoHeapBreakdown {
	live := int64(ms.HeapAlloc) //nolint:gosec // heap size fits int64
	idx := min(indexBytes, live)
	return GoHeapBreakdown{
		SymbolIndexBytes: idx,
		OtherLiveBytes:   live - idx,
		StackBytes:       int64(ms.StackSys),                                                          //nolint:gosec // fits int64
		RuntimeBytes:     int64(ms.GCSys + ms.MSpanSys + ms.MCacheSys + ms.BuckHashSys + ms.OtherSys), //nolint:gosec // fits int64
		FreeHeldBytes:    int64(ms.HeapIdle-ms.HeapReleased) + int64(ms.HeapInuse-ms.HeapAlloc),       //nolint:gosec // fits int64
	}
}

func historyPeaks(samples []MemorySample, cur MemorySample, mainPID int, helpers []int) MemoryPeaks {
	p := MemoryPeaks{CoreBytes: cur.CoreBytes, WebViewBytes: cur.WebViewBytes, TotalBytes: cur.TotalBytes}
	for _, sm := range samples {
		p.CoreBytes = max(p.CoreBytes, sm.CoreBytes)
		p.WebViewBytes = max(p.WebViewBytes, sm.WebViewBytes)
		p.TotalBytes = max(p.TotalBytes, sm.TotalBytes)
	}
	// The kernel remembers each process' own peak since launch, before sampling began.
	if pk := physFootprintPeak(mainPID); pk > p.CoreBytes {
		p.CoreBytes = pk
	}
	var helperPeak int64
	for _, pid := range helpers {
		if pk := physFootprintPeak(pid); pk > 0 {
			helperPeak += pk
		}
	}
	p.WebViewBytes = max(p.WebViewBytes, helperPeak)
	p.TotalBytes = max(p.TotalBytes, p.CoreBytes+p.WebViewBytes)
	return p
}

const (
	hintFreeHeldMin   = 24 << 20
	hintIndexMin      = 4 << 20
	hintWebViewWarn   = 350 << 20
	hintTerminalsWarn = 6
)

func buildHints(u *ResourceUsage, br GoHeapBreakdown) []MemoryHint {
	var hints []MemoryHint
	if gm := u.GoMemory; gm.Pressure {
		h := MemoryHint{
			ID:       "memory-limit",
			Severity: "warn",
			Title:    fmt.Sprintf("Go memory is short of room (%d of %d MB)", gm.LiveBytes>>20, gm.LimitBytes>>20),
			Detail: fmt.Sprintf("Over the last minute the garbage collector took %.0f%% of Scarp's processor time, "+
				"because what Scarp keeps is close to the memory limit. A higher limit lets it run less often.", gm.GCPercent),
			Bytes: gm.LiveBytes,
		}
		if next := memwatch.NextStepMB(gm.LimitBytes); next > 0 {
			h.Action, h.Target = "raise-limit", strconv.Itoa(next)
		}
		hints = append(hints, h)
	}
	if br.FreeHeldBytes >= hintFreeHeldMin {
		hints = append(hints, MemoryHint{
			ID:       "gc",
			Severity: "info",
			Title:    "Go keeps freed memory",
			Detail:   "The runtime has freed this memory but not yet returned it to macOS. It does so on its own over a few minutes; Run GC returns it now.",
			Bytes:    br.FreeHeldBytes,
			Action:   "gc",
		})
	}
	var inactive int64
	var inactiveCount int
	for _, p := range u.Projects {
		if p.Active || p.IndexRamBytes < hintIndexMin {
			continue
		}
		inactive += p.IndexRamBytes
		inactiveCount++
		hints = append(hints, MemoryHint{
			ID:       "index:" + p.Root,
			Severity: "info",
			Title:    fmt.Sprintf("Symbol index of %s (not the active project)", p.Name),
			Detail:   "Dropping it frees the memory now. It is rebuilt in under a second the next time you navigate in that project.",
			Bytes:    p.IndexRamBytes,
			Action:   "drop-index",
			Target:   p.Root,
		})
	}
	if inactiveCount > 1 {
		hints = append(hints, MemoryHint{
			ID:       "inactive-indexes",
			Severity: "info",
			Title:    "Indexes of all inactive projects",
			Bytes:    inactive,
			Action:   "drop-inactive-indexes",
		})
	}
	if u.OrphanedIndexRamBytes >= hintIndexMin {
		hints = append(hints, MemoryHint{
			ID:       "orphaned-indexes",
			Severity: "warn",
			Title:    "Indexes of closed projects",
			Detail:   "These projects are closed but their symbol indexes are still in memory.",
			Bytes:    u.OrphanedIndexRamBytes,
			Action:   "drop-inactive-indexes",
		})
	}
	if u.Memory.WebViewBytes >= hintWebViewWarn {
		hints = append(hints, MemoryHint{
			ID:       "webview",
			Severity: "warn",
			Title:    "The UI process is large",
			Detail:   "WebView memory grows with open editor tabs, terminal scrollback and long Git logs. Closing tabs and terminals you no longer need shrinks it.",
			Bytes:    u.Memory.WebViewBytes,
		})
	}
	if n := len(u.Terminals); n >= hintTerminalsWarn {
		hints = append(hints, MemoryHint{
			ID:       "terminals",
			Severity: "info",
			Title:    fmt.Sprintf("%d terminals are running", n),
			Detail:   "Each terminal keeps a shell and its scrollback in memory.",
			Bytes:    u.Memory.TerminalsBytes,
		})
	}
	sort.SliceStable(hints, func(i, j int) bool { return hints[i].Bytes > hints[j].Bytes })
	return hints
}

// DropInactiveIndexes drops the symbol indexes of every project except the active one,
// including indexes left from closed projects, then returns fresh usage.
func (s *Service) DropInactiveIndexes() (*ResourceUsage, error) {
	if s.lsp != nil {
		active := ""
		if s.ws != nil {
			if snap := s.ws.GetWorkspaces(); snap != nil {
				active = filepath.Clean(snap.ActiveRoot)
			}
		}
		for root := range s.lsp.SnapshotIndexMemory() {
			if root != active {
				s.lsp.DropWorkspaceIndex(root)
			}
		}
	}
	runtime.GC()
	debug.FreeOSMemory()
	return s.GetResourceUsage()
}
