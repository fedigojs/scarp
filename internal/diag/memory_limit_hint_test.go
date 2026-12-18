package diag

import (
	"testing"

	"scarp/internal/memwatch"
)

func TestMemoryLimitHintOffersTheNextStep(t *testing.T) {
	u := &ResourceUsage{GoMemory: memwatch.Status{LiveBytes: 100 << 20, LimitBytes: 128 << 20, GCPercent: 30, Pressure: true}}
	hints := buildHints(u, GoHeapBreakdown{})
	if len(hints) != 1 || hints[0].ID != "memory-limit" || hints[0].Action != "raise-limit" || hints[0].Target != "256" {
		t.Fatalf("hints = %+v", hints)
	}

	// At the top step the hint stays, without a button that could not raise anything.
	u.GoMemory.LimitBytes = 1 << 30
	if h := buildHints(u, GoHeapBreakdown{}); len(h) != 1 || h[0].Action != "" {
		t.Fatalf("at 1 GB: %+v", h)
	}

	u.GoMemory.Pressure = false
	if h := buildHints(u, GoHeapBreakdown{}); len(h) != 0 {
		t.Fatalf("no pressure, but hints = %+v", h)
	}
}
