// Package memwatch tells when Scarp's Go process is short of room under its soft memory
// limit: the data it keeps comes close to the limit and the garbage collector, which then
// runs far more often, takes a noticeable share of the processor.
package memwatch

import (
	"math"
	"runtime/metrics"
	"sync"
	"time"
)

const (
	// Window is how long the pressure must last before it counts.
	Window = time.Minute
	// sampleEvery is how often the runtime's counters are read (a few microseconds each).
	sampleEvery = 10 * time.Second

	// liveShare is how close the live heap must come to the limit.
	liveShare = 0.70
	// gcShare is the share of the process's busy CPU time the collector must take.
	gcShare = 0.10
	// gcSecondsMin keeps an idle process, whose few collections are a large share of almost
	// nothing, from counting.
	gcSecondsMin = 1.0
)

// Reading is one sample of the runtime's cumulative counters.
type Reading struct {
	At         time.Time
	GCSeconds  float64 // CPU time spent in the garbage collector since start
	BusySecs   float64 // CPU time the process was not idle since start
	LiveBytes  int64   // heap still in use after the last collection
	LimitBytes int64   // the soft memory limit; math.MaxInt64 when there is none
}

// Status is what the readings of the last minute say.
type Status struct {
	// GCPercent is the collector's share of the process's CPU time over the window.
	GCPercent float64 `json:"gcPercent"`
	// GCSeconds is the CPU time the collector took over the window.
	GCSeconds  float64 `json:"gcSeconds"`
	LiveBytes  int64   `json:"liveBytes"`
	LimitBytes int64   `json:"limitBytes"`
	// Pressure is true when the process has been short of room for the whole window.
	Pressure bool `json:"pressure"`
}

// Assess compares the oldest and newest readings. They must span at least Window and share
// the same limit (a new limit starts a new window, see Watcher.add).
func Assess(readings []Reading) Status {
	if len(readings) == 0 {
		return Status{}
	}
	first, last := readings[0], readings[len(readings)-1]
	st := Status{LiveBytes: last.LiveBytes, LimitBytes: last.LimitBytes}
	gc := last.GCSeconds - first.GCSeconds
	busy := last.BusySecs - first.BusySecs
	if busy > 0 && gc > 0 {
		st.GCSeconds = gc
		st.GCPercent = math.Min(100, 100*gc/busy)
	}
	if last.At.Sub(first.At) < Window || last.LimitBytes <= 0 || last.LimitBytes == math.MaxInt64 {
		return st
	}
	// The live heap of every reading: a burst that came and went is not a shortage.
	for _, r := range readings {
		if float64(r.LiveBytes) < liveShare*float64(r.LimitBytes) {
			return st
		}
	}
	st.Pressure = gc >= gcSecondsMin && st.GCPercent >= 100*gcShare
	return st
}

var samples = []metrics.Sample{
	{Name: "/cpu/classes/gc/total:cpu-seconds"},
	{Name: "/cpu/classes/total:cpu-seconds"},
	{Name: "/cpu/classes/idle:cpu-seconds"},
	{Name: "/gc/heap/live:bytes"},
	{Name: "/gc/gomemlimit:bytes"},
}

func read(now time.Time) Reading {
	s := make([]metrics.Sample, len(samples))
	copy(s, samples)
	metrics.Read(s)
	f := func(i int) float64 {
		if s[i].Value.Kind() == metrics.KindFloat64 {
			return s[i].Value.Float64()
		}
		return 0
	}
	u := func(i int) int64 {
		if s[i].Value.Kind() == metrics.KindUint64 {
			return int64(min(s[i].Value.Uint64(), math.MaxInt64)) //nolint:gosec // clamped above
		}
		return 0
	}
	return Reading{At: now, GCSeconds: f(0), BusySecs: f(1) - f(2), LiveBytes: u(3), LimitBytes: u(4)}
}

// Watcher keeps the readings of the last window and calls onPressure once each time the
// process becomes short of room under a given limit.
type Watcher struct {
	mu         sync.Mutex
	readings   []Reading
	status     Status
	reportedAt int64 // the limit the last report was for
	onPressure func(Status)
}

// New returns a watcher; onPressure runs on the watcher's goroutine.
func New(onPressure func(Status)) *Watcher {
	return &Watcher{onPressure: onPressure}
}

// Start reads the runtime's counters every few seconds until the process exits.
func (w *Watcher) Start() {
	go func() {
		t := time.NewTicker(sampleEvery)
		defer t.Stop()
		w.add(read(time.Now()))
		for now := range t.C {
			w.add(read(now))
		}
	}()
}

// Status returns what the last minute looked like.
func (w *Watcher) Status() Status {
	if w == nil {
		return Status{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

func (w *Watcher) add(r Reading) {
	w.mu.Lock()
	n := len(w.readings)
	if n > 0 && w.readings[n-1].LimitBytes != r.LimitBytes {
		// A new limit: what the collector did under the old one says nothing about it.
		w.readings = w.readings[:0]
	}
	w.readings = append(w.readings, r)
	// Keep one reading at or before the start of the window, so the window is always whole.
	for len(w.readings) > 2 && r.At.Sub(w.readings[1].At) >= Window {
		w.readings = w.readings[1:]
	}
	w.status = Assess(w.readings)
	st := w.status
	report := st.Pressure && w.reportedAt != st.LimitBytes
	if report {
		w.reportedAt = st.LimitBytes
	}
	w.mu.Unlock()
	if report && w.onPressure != nil {
		w.onPressure(st)
	}
}

// NextStepMB is the next limit to offer above the current one (bytes), or 0 at the top.
func NextStepMB(limitBytes int64) int {
	for _, mb := range []int{256, 512, 1024} {
		if int64(mb)<<20 > limitBytes {
			return mb
		}
	}
	return 0
}
