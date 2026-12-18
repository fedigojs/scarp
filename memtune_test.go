package main

import (
	"math"
	"runtime/debug"
	"testing"

	"scarp/internal/memwatch"
)

func TestMemoryLimitFor(t *testing.T) {
	cases := []struct {
		setting int
		env     string
		want    int64
		ok      bool
	}{
		{0, "", 128 << 20, true},
		{256, "", 256 << 20, true},
		{1024, "", 1 << 30, true},
		{-1, "", math.MaxInt64, true},
		{memoryLimitAdaptive, "", 128 << 20, true},
		// GOMEMLIMIT wins over the setting, so the runtime keeps what it read from it.
		{512, "300MiB", 0, false},
	}
	for _, c := range cases {
		got, ok := memoryLimitFor(c.setting, c.env)
		if got != c.want || ok != c.ok {
			t.Errorf("memoryLimitFor(%d, %q) = %d, %v; want %d, %v", c.setting, c.env, got, ok, c.want, c.ok)
		}
	}
}

func TestMemoryGuardAppliesTheSetting(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "")
	prev := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })

	g := newMemoryGuard()
	for _, c := range []struct {
		setting int
		want    int64
	}{{512, 512 << 20}, {-1, math.MaxInt64}, {0, 128 << 20}, {memoryLimitAdaptive, 128 << 20}} {
		g.apply(c.setting, false)
		if got := debug.SetMemoryLimit(-1); got != c.want {
			t.Fatalf("limit after setting %d = %d, want %d", c.setting, got, c.want)
		}
	}

	t.Setenv("GOMEMLIMIT", "300MiB")
	g.apply(1024, false)
	if got := debug.SetMemoryLimit(-1); got != 128<<20 {
		t.Fatalf("GOMEMLIMIT set, but the setting changed the limit to %d", got)
	}
}

// fakeGuard records limits and events instead of touching the runtime.
func fakeGuard(env string) (*memoryGuard, *int64, *[]memoryPressureEvent) {
	limit := new(int64)
	var events []memoryPressureEvent
	g := &memoryGuard{
		env:      func() string { return env },
		setLimit: func(v int64) int64 { old := *limit; *limit = v; return old },
	}
	g.emit = func(name string, data any) {
		if name == eventMemoryPressure {
			events = append(events, data.(memoryPressureEvent))
		}
	}
	return g, limit, &events
}

func pressureAt(limitMB int64) memwatch.Status {
	return memwatch.Status{LiveBytes: limitMB << 20 * 3 / 4, LimitBytes: limitMB << 20, GCPercent: 30, Pressure: true}
}

func TestAdaptiveLimitRisesAStepAtATime(t *testing.T) {
	g, limit, events := fakeGuard("")
	g.apply(memoryLimitAdaptive, false)
	for _, want := range []int64{256, 512, 1024, 1024} {
		g.onPressure(pressureAt(*limit >> 20))
		if *limit != want<<20 {
			t.Fatalf("limit = %d MB, want %d MB", *limit>>20, want)
		}
	}
	if len(*events) != 0 {
		t.Fatalf("notified with Warn When Short of Memory off: %+v", *events)
	}
}

func TestSavingOtherSettingsKeepsTheAdaptiveRaise(t *testing.T) {
	g, limit, _ := fakeGuard("")
	g.apply(memoryLimitAdaptive, false)
	g.onPressure(pressureAt(128))
	// Every save sends the whole settings, Memory Limit unchanged.
	g.apply(memoryLimitAdaptive, true)
	if *limit != 256<<20 {
		t.Fatalf("saving another setting reset the raised limit to %d MB", *limit>>20)
	}
	// Choosing Memory Limit again does start over.
	g.apply(512, true)
	g.apply(memoryLimitAdaptive, true)
	if *limit != 128<<20 {
		t.Fatalf("choosing Adaptive again left the limit at %d MB", *limit>>20)
	}
}

func TestPressureNotifiesOnlyWhenAsked(t *testing.T) {
	g, limit, events := fakeGuard("")
	g.apply(0, true)
	g.onPressure(pressureAt(128))
	if *limit != 128<<20 {
		t.Fatalf("a fixed limit was changed to %d MB without the user", *limit>>20)
	}
	if len(*events) != 1 || (*events)[0].NextMB != 256 || (*events)[0].RaisedToMB != 0 || (*events)[0].LimitMB != 128 {
		t.Fatalf("events = %+v", *events)
	}

	g.apply(memoryLimitAdaptive, true)
	g.onPressure(pressureAt(128))
	if ev := (*events)[1]; ev.RaisedToMB != 256 || ev.NextMB != 256 {
		t.Fatalf("adaptive raise event = %+v", ev)
	}

	g.apply(1024, true)
	g.onPressure(pressureAt(1024))
	if ev := (*events)[2]; ev.NextMB != 0 || ev.RaisedToMB != 0 {
		t.Fatalf("at the top: %+v", ev)
	}
}

func TestPressureLeavesGOMEMLIMITAlone(t *testing.T) {
	g, limit, events := fakeGuard("300MiB")
	g.apply(memoryLimitAdaptive, true)
	g.onPressure(pressureAt(300))
	if *limit != 0 || len(*events) != 0 {
		t.Fatalf("with GOMEMLIMIT set: limit %d, events %+v", *limit, *events)
	}
}
