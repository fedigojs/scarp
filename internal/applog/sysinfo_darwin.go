//go:build darwin

package applog

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func platformFacts() []Fact {
	var facts []Fact
	if v, err := unix.Sysctl("kern.osproductversion"); err == nil {
		facts = append(facts, Fact{"macos", v})
	}
	if v, err := unix.Sysctl("hw.model"); err == nil {
		facts = append(facts, Fact{"model", v})
	}
	if v, err := unix.Sysctl("machdep.cpu.brand_string"); err == nil {
		facts = append(facts, Fact{"cpu", v})
	}
	if v, err := unix.SysctlUint64("hw.memsize"); err == nil {
		facts = append(facts, Fact{"memory", fmt.Sprintf("%d GB", v>>30)})
	}
	// 1 when an x86_64 build runs under Rosetta on Apple silicon.
	if v, err := unix.SysctlUint32("sysctl.proc_translated"); err == nil && v == 1 {
		facts = append(facts, Fact{"rosetta", "yes"})
	}
	return facts
}
