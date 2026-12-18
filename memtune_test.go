package main

import (
	"math"
	"runtime/debug"
	"testing"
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

func TestApplyMemoryLimitChangesTheRuntimeLimit(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "")
	prev := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })

	applyMemoryLimit(512)
	if got := debug.SetMemoryLimit(-1); got != 512<<20 {
		t.Fatalf("limit after 512 MB = %d", got)
	}
	applyMemoryLimit(-1)
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Fatalf("limit after No limit = %d", got)
	}
	applyMemoryLimit(0)
	if got := debug.SetMemoryLimit(-1); got != 128<<20 {
		t.Fatalf("limit after Automatic = %d", got)
	}

	t.Setenv("GOMEMLIMIT", "300MiB")
	applyMemoryLimit(1024)
	if got := debug.SetMemoryLimit(-1); got != 128<<20 {
		t.Fatalf("GOMEMLIMIT set, but the setting changed the limit to %d", got)
	}
}
