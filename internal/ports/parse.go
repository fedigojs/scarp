package ports

import (
	"net"
	"sort"
	"strconv"
	"strings"
)

// socket is one listening TCP socket as lsof or ss report it, before sockets of the same
// process and port are merged into a Listener.
type socket struct {
	pid     int
	command string // short process name (lsof c / ss users:(("name",...)))
	uid     int    // -1 when unknown
	user    string
	addr    string // normalized bind address: "0.0.0.0", "::", "127.0.0.1", "::1", ...
	port    int
}

// parseLsof reads `lsof -nP -iTCP -sTCP:LISTEN -F pcuLtn` output: one field per line, the first
// character naming the field. p starts a process set (c, u, L describe it), f starts a file of
// that process (t is its address family, n its name "host:port").
func parseLsof(out string) []socket {
	var list []socket
	var (
		pid     int
		command string
		uid     = -1
		user    string
		family  string
	)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		val := line[1:]
		switch line[0] {
		case 'p':
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				pid = 0
				continue
			}
			pid, command, uid, user, family = n, "", -1, "", ""
		case 'c':
			command = val
		case 'u':
			if n, err := strconv.Atoi(val); err == nil {
				uid = n
			}
		case 'L':
			user = val
		case 'f':
			family = ""
		case 't':
			family = val
		case 'n':
			if pid == 0 {
				continue
			}
			host, port, ok := splitHostPort(val)
			if !ok {
				continue
			}
			list = append(list, socket{
				pid: pid, command: command, uid: uid, user: user,
				addr: normalizeAddr(host, family == "IPv6"), port: port,
			})
		}
	}
	return list
}

// parseSS reads `ss -ltnpH` output (Linux without lsof). Without privileges the users:(...)
// column is missing for other users' sockets: those come back with pid 0.
//
//	LISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:* users:(("systemd-resolve",pid=812,fd=14))
func parseSS(out string) []socket {
	var list []socket
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "LISTEN" {
			continue
		}
		host, port, ok := splitHostPort(f[3])
		if !ok {
			continue
		}
		v6 := strings.HasPrefix(f[3], "[") || strings.Count(host, ":") > 1
		addr := normalizeAddr(host, v6)
		procs := parseSSUsers(strings.Join(f[5:], " "))
		if len(procs) == 0 {
			list = append(list, socket{uid: -1, addr: addr, port: port})
			continue
		}
		for _, p := range procs {
			list = append(list, socket{pid: p.pid, command: p.command, uid: -1, addr: addr, port: port})
		}
	}
	return list
}

type ssProc struct {
	pid     int
	command string
}

// parseSSUsers reads users:(("nginx",pid=1234,fd=6),("nginx",pid=1233,fd=6)).
func parseSSUsers(s string) []ssProc {
	_, rest, ok := strings.Cut(s, "users:(")
	if !ok {
		return nil
	}
	var out []ssProc
	seen := map[int]bool{}
	for {
		start := strings.Index(rest, "(\"")
		if start < 0 {
			break
		}
		rest = rest[start+2:]
		name, after, ok := strings.Cut(rest, "\"")
		if !ok {
			break
		}
		end := strings.Index(after, ")")
		if end < 0 {
			break
		}
		attrs := after[:end]
		rest = after[end:]
		for _, a := range strings.Split(attrs, ",") {
			if v, ok := strings.CutPrefix(a, "pid="); ok {
				if pid, err := strconv.Atoi(v); err == nil && pid > 0 && !seen[pid] {
					seen[pid] = true
					out = append(out, ssProc{pid: pid, command: name})
				}
			}
		}
	}
	return out
}

// splitHostPort splits "127.0.0.1:8080", "*:8080", "[::1]:8080" and "127.0.0.53%lo:53".
func splitHostPort(s string) (string, int, bool) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return "", 0, false
	}
	host, p := s[:i], s[i+1:]
	port, err := strconv.Atoi(p)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, false
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if z := strings.IndexByte(host, '%'); z >= 0 {
		host = host[:z]
	}
	if host == "" {
		return "", 0, false
	}
	return host, port, true
}

// normalizeAddr turns the wildcard spellings into 0.0.0.0 / :: and canonicalizes IPs.
func normalizeAddr(host string, v6 bool) string {
	if host == "*" || host == "0.0.0.0" || host == "::" {
		if v6 || host == "::" {
			return "::"
		}
		return "0.0.0.0"
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil && !strings.Contains(host, ":") {
			return ip4.String()
		}
		return ip.String()
	}
	return host
}

// mergeSockets folds the sockets of one process on one port (IPv4 + IPv6, several
// interfaces, several fds) into one Listener, sorted by port then pid.
func mergeSockets(socks []socket) []Listener {
	type key struct{ pid, port int }
	index := map[key]int{}
	var out []Listener
	for _, s := range socks {
		k := key{s.pid, s.port}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, Listener{Port: s.port, PID: s.pid, Process: s.command, UID: s.uid, User: s.user})
		}
		l := &out[i]
		if l.Process == "" {
			l.Process = s.command
		}
		if l.UID < 0 && s.uid >= 0 {
			l.UID = s.uid
		}
		if l.User == "" {
			l.User = s.user
		}
		if !containsStr(l.Addresses, s.addr) {
			l.Addresses = append(l.Addresses, s.addr)
		}
	}
	for i := range out {
		sort.Slice(out[i].Addresses, func(a, b int) bool { return addrRank(out[i].Addresses[a]) < addrRank(out[i].Addresses[b]) })
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Port != out[b].Port {
			return out[a].Port < out[b].Port
		}
		return out[a].PID < out[b].PID
	})
	return out
}

func addrRank(a string) string {
	switch a {
	case "0.0.0.0":
		return "0"
	case "::":
		return "1"
	}
	if strings.Contains(a, ":") {
		return "3" + a
	}
	return "2" + a
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// isLoopback reports whether every address only accepts local connections.
func isLoopback(addrs []string) bool {
	if len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		ip := net.ParseIP(a)
		if ip == nil || !ip.IsLoopback() {
			return false
		}
	}
	return true
}

// parsePS reads `ps -A -o pid= -o ppid= -o uid= -o user= -o comm=` (comm last: it may hold spaces).
func parsePS(out string) map[int]proc {
	procs := map[int]proc{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		uid, e3 := strconv.Atoi(f[2])
		if e1 != nil || e2 != nil || e3 != nil || pid <= 0 {
			continue
		}
		procs[pid] = proc{pid: pid, ppid: ppid, uid: uid, user: f[3], comm: strings.Join(f[4:], " ")}
	}
	return procs
}
