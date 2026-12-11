package main

import (
	"log"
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

func tuneRuntimeMemory() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(defaultMemoryLimit)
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
