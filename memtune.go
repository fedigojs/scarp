package main

import (
	"log"
	"math"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime/debug"
	"time"
)

// defaultMemoryLimit is the Go runtime's soft memory limit when GOMEMLIMIT is not set.
// The backend's live heap is a few megabytes when idle; the limit makes the collector
// run harder and return pages to the OS once a burst (a large search, a noisy terminal)
// has passed, instead of keeping the peak mapped.
const defaultMemoryLimit = 128 << 20

// memoryLimitFor turns the Memory Limit setting (MB; 0 = default, -1 = none) into bytes for
// debug.SetMemoryLimit. ok is false when GOMEMLIMIT is set: the environment wins.
func memoryLimitFor(settingMB int, env string) (limit int64, ok bool) {
	if env != "" {
		return 0, false
	}
	switch {
	case settingMB < 0:
		return math.MaxInt64, true
	case settingMB == 0:
		return defaultMemoryLimit, true
	default:
		return int64(settingMB) << 20, true
	}
}

// applyMemoryLimit sets the runtime's soft memory limit from the setting. It takes effect at
// once: the collector reads the new limit on its next cycle.
func applyMemoryLimit(settingMB int) {
	if limit, ok := memoryLimitFor(settingMB, os.Getenv("GOMEMLIMIT")); ok {
		debug.SetMemoryLimit(limit)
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
