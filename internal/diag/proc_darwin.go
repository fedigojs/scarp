//go:build darwin

package diag

/*
#include <libproc.h>
#include <stdlib.h>
#include <sys/resource.h>

// Private but stable libsystem call (used by Activity Monitor) that maps an XPC helper
// such as com.apple.WebKit.WebContent back to the app it works for.
extern int responsibility_get_pid_responsible_for_pid(pid_t pid);

static int scarp_responsible_pid(int pid) {
	return responsibility_get_pid_responsible_for_pid((pid_t)pid);
}

// phys_footprint is the figure Activity Monitor shows in its "Memory" column.
static long long scarp_phys_footprint(int pid) {
	struct rusage_info_v2 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V2, (rusage_info_t *)&ri) != 0) {
		return -1;
	}
	return (long long)ri.ri_phys_footprint;
}

// Highest phys_footprint the process has reached since it started.
static long long scarp_phys_footprint_peak(int pid) {
	struct rusage_info_v4 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)&ri) != 0) {
		return -1;
	}
	return (long long)ri.ri_lifetime_max_phys_footprint;
}

static int scarp_list_pids(int *buf, int cap) {
	int n = proc_listallpids(buf, cap * (int)sizeof(int));
	return n;
}
*/
import "C"

import "unsafe"

// physFootprint returns the process' physical footprint in bytes, or -1 when unavailable.
func physFootprint(pid int) int64 {
	if pid <= 0 {
		return -1
	}
	return int64(C.scarp_phys_footprint(C.int(pid)))
}

// physFootprintPeak returns the highest footprint the process has reached, or -1.
func physFootprintPeak(pid int) int64 {
	if pid <= 0 {
		return -1
	}
	return int64(C.scarp_phys_footprint_peak(C.int(pid)))
}

// helperProcesses lists processes that macOS attributes to rootPID but that are not
// its descendants: WebKit runs WebContent, GPU and Networking as launchd-spawned XPC
// services (parent PID 1), so a parent/child walk never finds them.
func helperProcesses(rootPID int) []int {
	capacity := 4096
	buf := make([]C.int, capacity)
	n := int(C.scarp_list_pids((*C.int)(unsafe.Pointer(&buf[0])), C.int(capacity)))
	if n <= 0 {
		return nil
	}
	if n > capacity {
		n = capacity
	}
	var out []int
	for _, p := range buf[:n] {
		pid := int(p)
		if pid <= 0 || pid == rootPID {
			continue
		}
		if int(C.scarp_responsible_pid(C.int(pid))) == rootPID {
			out = append(out, pid)
		}
	}
	return out
}
