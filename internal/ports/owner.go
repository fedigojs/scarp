package ports

import (
	"path/filepath"
	"strconv"
	"strings"
)

// Session is a running Scarp terminal or Run Configuration session: its shell's pid roots the
// process tree that counts as "started from Scarp".
type Session struct {
	ID    string
	Kind  string // "run" | "shell" | "command"
	Label string
	PID   int
}

// Container is a running local Docker container and the host ports it publishes.
type Container struct {
	ID    string
	Name  string
	Ports []int
}

// proc is one row of the process table.
type proc struct {
	pid, ppid, uid int
	user, comm     string
}

// maxAncestry bounds the walk up the parent chain (a broken table must not loop forever).
const maxAncestry = 128

// ancestors returns pid and its parents up to (not including) pid 0, nearest first.
func ancestors(procs map[int]proc, pid int) []int {
	var out []int
	seen := map[int]bool{}
	for i := 0; pid > 0 && i < maxAncestry && !seen[pid]; i++ {
		seen[pid] = true
		out = append(out, pid)
		p, ok := procs[pid]
		if !ok {
			break
		}
		pid = p.ppid
	}
	return out
}

// assignOwners marks each listener with what started it: a Scarp session whose shell is an
// ancestor of the listening process wins (a dev server run from Scarp), then a running
// container publishing the port. Docker Desktop and OrbStack listen through their own proxy
// processes (com.docker.backend, vpnkit, docker-proxy), so containers match by port alone.
func assignOwners(ls []Listener, procs map[int]proc, sessions []Session, containers []Container) {
	byRoot := map[int]Session{}
	for _, s := range sessions {
		if s.PID > 1 {
			byRoot[s.PID] = s
		}
	}
	byPort := map[int]Container{}
	for _, c := range containers {
		for _, p := range c.Ports {
			if _, taken := byPort[p]; !taken {
				byPort[p] = c
			}
		}
	}
	for i := range ls {
		l := &ls[i]
		l.Owner = Owner{}
		if l.PID > 0 {
			for _, pid := range ancestors(procs, l.PID) {
				if s, ok := byRoot[pid]; ok {
					kind := OwnerTerminal
					if s.Kind == "run" {
						kind = OwnerRun
					}
					l.Owner = Owner{Kind: kind, SessionID: s.ID, Label: s.Label}
					break
				}
			}
		}
		if l.Owner.Kind != "" {
			continue
		}
		if c, ok := byPort[l.Port]; ok {
			l.Owner = Owner{Kind: OwnerDocker, Label: c.Name, ContainerID: c.ID, Container: c.Name}
		}
	}
}

// parseDockerPorts reads the published TCP host ports out of `docker ps`'s Ports column:
// "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp, 127.0.0.1:8000-8001->8000-8001/tcp, 5432/tcp".
// Exposed but unpublished ports ("5432/tcp") and UDP ports are skipped.
func parseDockerPorts(s string) []int {
	var out []int
	seen := map[int]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		hostSide, containerSide, ok := strings.Cut(part, "->")
		if !ok || !strings.HasSuffix(containerSide, "/tcp") {
			continue
		}
		i := strings.LastIndex(hostSide, ":")
		if i < 0 {
			continue
		}
		lo, hi, ok := portRange(hostSide[i+1:])
		if !ok {
			continue
		}
		for p := lo; p <= hi; p++ {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// portRange parses "8080" or "8000-8010" (at most 1024 ports, so a typo cannot blow up).
func portRange(s string) (int, int, bool) {
	a, b, isRange := strings.Cut(s, "-")
	lo, err := strconv.Atoi(a)
	if err != nil || lo <= 0 || lo > 65535 {
		return 0, 0, false
	}
	if !isRange {
		return lo, lo, true
	}
	hi, err := strconv.Atoi(b)
	if err != nil || hi < lo || hi > 65535 || hi-lo > 1024 {
		return 0, 0, false
	}
	return lo, hi, true
}

// systemDaemons are background services of the OS that listen on ports nobody started by hand
// (AirPlay receiver on 5000/7000, Handoff, printing, name resolution).
var systemDaemons = map[string]bool{
	"controlcenter": true, "rapportd": true, "sharingd": true, "identityservicesd": true,
	"airplayxpchelper": true, "remoted": true, "mdnsresponder": true, "launchd": true,
	"usereventagent": true, "remotepairingd": true, "netbiosd": true, "screensharingd": true,
	"cupsd": true, "systemd": true, "systemd-resolved": true, "systemd-resolve": true,
	"sshd": true, "avahi-daemon": true, "dnsmasq": true, "rpcbind": true, "chronyd": true,
	"cups-browsed": true, "smbd": true, "nmbd": true, "postfix": true, "master": true,
}

// isSystemProcess reports whether a listener belongs to the OS rather than to the user's work:
// another user's (or an unknown) process, a known daemon, or a binary under the system folders.
func isSystemProcess(l Listener, selfUID int) bool {
	if l.PID <= 1 || (l.UID >= 0 && l.UID != selfUID) {
		return true
	}
	name := strings.ToLower(filepath.Base(l.Process))
	if systemDaemons[name] || strings.HasPrefix(name, "com.apple.") {
		return true
	}
	exe := l.Command
	if f := strings.Fields(exe); len(f) > 0 {
		exe = f[0]
	}
	for _, dir := range []string{"/System/", "/usr/libexec/", "/usr/sbin/", "/sbin/"} {
		if strings.HasPrefix(exe, dir) {
			return true
		}
	}
	return false
}
