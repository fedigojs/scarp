package memwatch

import (
	"math"
	"testing"
	"time"
)

const mb = int64(1) << 20

// minute builds readings 10 s apart over one window, with a constant live heap and the
// collector taking gcPerStep of busyPerStep CPU seconds at each step.
func minute(start time.Time, live, limit int64, gcPerStep, busyPerStep float64) []Reading {
	var out []Reading
	for i := 0; i <= 6; i++ {
		out = append(out, Reading{
			At:         start.Add(time.Duration(i) * 10 * time.Second),
			GCSeconds:  float64(i) * gcPerStep,
			BusySecs:   float64(i) * busyPerStep,
			LiveBytes:  live,
			LimitBytes: limit,
		})
	}
	return out
}

func TestAssess(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	cases := []struct {
		name string
		in   []Reading
		want bool
	}{
		// Live heap 92 of 128 MB, collector at 30%: what the index build measured.
		{"short of room", minute(t0, 92*mb, 128*mb, 0.6, 2), true},
		{"plenty of room", minute(t0, 50*mb, 128*mb, 0.6, 2), false},
		{"collector cheap", minute(t0, 100*mb, 128*mb, 0.1, 2), false},
		// 50% of almost nothing: an idle process collecting now and then.
		{"idle process", minute(t0, 100*mb, 128*mb, 0.05, 0.1), false},
		{"no limit", minute(t0, 900*mb, math.MaxInt64, 0.6, 2), false},
		{"window not full", minute(t0, 92*mb, 128*mb, 0.6, 2)[:4], false},
	}
	for _, c := range cases {
		if got := Assess(c.in).Pressure; got != c.want {
			t.Errorf("%s: pressure = %v, want %v (%+v)", c.name, got, c.want, Assess(c.in))
		}
	}

	// A burst: the heap was near the limit only at the end of the window.
	burst := minute(t0, 50*mb, 128*mb, 0.6, 2)
	burst[len(burst)-1].LiveBytes = 120 * mb
	if Assess(burst).Pressure {
		t.Error("a burst at the end of the window counted as a shortage")
	}

	st := Assess(minute(t0, 92*mb, 128*mb, 0.6, 2))
	if st.GCPercent < 29 || st.GCPercent > 31 || st.LiveBytes != 92*mb || st.LimitBytes != 128*mb {
		t.Errorf("status = %+v", st)
	}
}

func TestWatcherReportsOncePerLimit(t *testing.T) {
	var reports []Status
	w := New(func(st Status) { reports = append(reports, st) })
	t0 := time.Unix(1_800_000_000, 0)
	for _, r := range minute(t0, 92*mb, 128*mb, 0.6, 2) {
		w.add(r)
	}
	if len(reports) != 1 || reports[0].LimitBytes != 128*mb {
		t.Fatalf("after one minute short of room: %d reports", len(reports))
	}
	// Still short of room under the same limit: no second report.
	for _, r := range minute(t0.Add(70*time.Second), 92*mb, 128*mb, 0.6, 2) {
		r.GCSeconds += 3.6
		r.BusySecs += 12
		w.add(r)
	}
	if len(reports) != 1 {
		t.Fatalf("reported %d times under the same limit", len(reports))
	}

	// A raised limit starts over: the readings under 128 MB don't count for 256 MB.
	t1 := t0.Add(3 * time.Minute)
	w.add(Reading{At: t1, GCSeconds: 100, BusySecs: 300, LiveBytes: 200 * mb, LimitBytes: 256 * mb})
	if st := w.Status(); st.Pressure || st.LimitBytes != 256*mb {
		t.Fatalf("right after the limit changed: %+v", st)
	}
	for _, r := range minute(t1, 200*mb, 256*mb, 0.6, 2) {
		r.GCSeconds += 100
		r.BusySecs += 300
		w.add(r)
	}
	if len(reports) != 2 || reports[1].LimitBytes != 256*mb {
		t.Fatalf("no report under the raised limit: %+v", reports)
	}
}

func TestWatcherKeepsOnlyTheLastWindow(t *testing.T) {
	w := New(nil)
	t0 := time.Unix(1_800_000_000, 0)
	// Ten minutes of a heavy collector, then a quiet minute: the quiet minute decides.
	for i := 0; i <= 60; i++ {
		w.add(Reading{At: t0.Add(time.Duration(i) * 10 * time.Second), GCSeconds: float64(i), BusySecs: float64(2 * i), LiveBytes: 100 * mb, LimitBytes: 128 * mb})
	}
	if !w.Status().Pressure {
		t.Fatal("ten minutes short of room did not count")
	}
	for i := 61; i <= 67; i++ {
		w.add(Reading{At: t0.Add(time.Duration(i) * 10 * time.Second), GCSeconds: 60, BusySecs: float64(2 * i), LiveBytes: 100 * mb, LimitBytes: 128 * mb})
	}
	if st := w.Status(); st.Pressure || st.GCSeconds != 0 {
		t.Fatalf("an old minute still counted: %+v", st)
	}
	if n := len(w.readings); n > 8 {
		t.Fatalf("kept %d readings for one minute", n)
	}
}

func TestNextStepMB(t *testing.T) {
	for limit, want := range map[int64]int{128 * mb: 256, 256 * mb: 512, 300 * mb: 512, 512 * mb: 1024, 1024 * mb: 0, math.MaxInt64: 0} {
		if got := NextStepMB(limit); got != want {
			t.Errorf("NextStepMB(%d MB) = %d, want %d", limit/mb, got, want)
		}
	}
}

func TestReadGivesTheRuntimeLimit(t *testing.T) {
	r := read(time.Now())
	if r.LimitBytes <= 0 || r.BusySecs < 0 {
		t.Fatalf("reading = %+v", r)
	}
}
