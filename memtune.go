package main

import (
	"log"
	"math"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"scarp/internal/applog"
	"scarp/internal/memwatch"
)

// defaultMemoryLimit is the Go runtime's soft memory limit when GOMEMLIMIT is not set.
// The backend's live heap is a few megabytes when idle; the limit makes the collector
// run harder and return pages to the OS once a burst (a large search, a noisy terminal)
// has passed, instead of keeping the peak mapped.
const defaultMemoryLimit = 128 << 20

// memoryLimitAdaptive is the Memory Limit setting that starts at the default and is raised a
// step at a time while the process is short of room (see memoryGuard.onPressure).
const memoryLimitAdaptive = -2

// eventMemoryPressure tells the main window the Go process has been short of room under its
// memory limit for a minute (memoryPressureEvent). Sent only with Warn When Short of Memory on.
const eventMemoryPressure = "memory:pressure"

// memoryPressureEvent is the payload of eventMemoryPressure.
type memoryPressureEvent struct {
	LiveMB    int     `json:"liveMB"`
	LimitMB   int     `json:"limitMB"`
	GCPercent float64 `json:"gcPercent"`
	// NextMB is the limit to offer next, 0 when the limit is already at the top (1 GB).
	NextMB int `json:"nextMB"`
	// RaisedToMB is set when the Adaptive limit has just been raised to it.
	RaisedToMB int `json:"raisedToMB"`
}

// memoryLimitFor turns the Memory Limit setting (MB; 0 = default, -1 = none, -2 = adaptive,
// which starts at the default) into bytes for
// debug.SetMemoryLimit. ok is false when GOMEMLIMIT is set: the environment wins.
func memoryLimitFor(settingMB int, env string) (limit int64, ok bool) {
	if env != "" {
		return 0, false
	}
	switch {
	case settingMB == -1:
		return math.MaxInt64, true
	case settingMB <= 0:
		return defaultMemoryLimit, true
	default:
		return int64(settingMB) << 20, true
	}
}

// memoryGuard applies the Memory Limit setting and acts when the process runs short of room.
type memoryGuard struct {
	mu      sync.Mutex
	setting int
	applied bool
	notify  bool

	env      func() string               // GOMEMLIMIT
	setLimit func(int64) int64           // debug.SetMemoryLimit
	emit     func(name string, data any) // to the windows; nil before the app runs
}

func newMemoryGuard() *memoryGuard {
	return &memoryGuard{
		env:      func() string { return os.Getenv("GOMEMLIMIT") },
		setLimit: debug.SetMemoryLimit,
	}
}

// apply takes the saved settings. Saving any other setting must not undo a raise of the
// Adaptive limit, so the limit is set again only when the Memory Limit choice changed.
func (g *memoryGuard) apply(settingMB int, notify bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.notify = notify
	if g.applied && g.setting == settingMB {
		return
	}
	g.setting, g.applied = settingMB, true
	if limit, ok := memoryLimitFor(settingMB, g.env()); ok {
		g.setLimit(limit)
	}
}

// onPressure runs when the process has been short of room under its limit for a minute:
// the Adaptive limit goes up a step, and the window is told when the user asked for that.
func (g *memoryGuard) onPressure(st memwatch.Status) {
	if g.env() != "" {
		return // GOMEMLIMIT is the user's own choice, not something Settings can change
	}
	g.mu.Lock()
	ev := memoryPressureEvent{
		LiveMB:    int(st.LiveBytes >> 20),
		LimitMB:   int(st.LimitBytes >> 20),
		GCPercent: st.GCPercent,
		NextMB:    memwatch.NextStepMB(st.LimitBytes),
	}
	if g.setting == memoryLimitAdaptive && ev.NextMB > 0 {
		g.setLimit(int64(ev.NextMB) << 20)
		ev.RaisedToMB = ev.NextMB
	}
	notify, emit := g.notify, g.emit
	g.mu.Unlock()

	if ev.RaisedToMB > 0 {
		applog.Info("memory", "raised the Go memory limit", "from_mb", ev.LimitMB, "to_mb", ev.RaisedToMB,
			"live_mb", ev.LiveMB, "gc_cpu_percent", int(ev.GCPercent))
	} else {
		applog.Warn("memory", "Go memory is short of room under its limit", "limit_mb", ev.LimitMB,
			"live_mb", ev.LiveMB, "gc_cpu_percent", int(ev.GCPercent))
	}
	if notify && emit != nil {
		emit(eventMemoryPressure, ev)
	}
}

// startPprofServer serves runtime profiles when SCARP_PPROF names a loopback address,
// e.g. SCARP_PPROF=127.0.0.1:6060. It is off by default.
func startPprofServer() {
	addr := os.Getenv("SCARP_PPROF")
	if addr == "" {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		log.Print("pprof server: SCARP_PPROF must be host:port")
		return
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Print("pprof server: SCARP_PPROF must be a loopback address")
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("pprof server: %v", err)
		}
	}()
}
