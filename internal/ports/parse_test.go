package ports

import (
	"reflect"
	"testing"
)

// Real `lsof -F pcuLtn` output from macOS, plus a process whose second socket is IPv6 only.
const lsofSample = `p441
crapportd
u501
Lkate
f8
tIPv4
n*:64070
f9
tIPv6
n*:64070
p30181
cnode
u501
Lkate
f16
tIPv4
n127.0.0.1:9245
f17
tIPv6
n[::1]:9245
p911
cpostgres
u70
L_postgres
f7
tIPv6
n[fe80::1%lo0]:5432
`

func TestParseLsofMergesFamiliesOfOneProcess(t *testing.T) {
	ls := mergeSockets(parseLsof(lsofSample))
	if len(ls) != 3 {
		t.Fatalf("want 3 listeners, got %d: %+v", len(ls), ls)
	}
	pg, node, rap := ls[0], ls[1], ls[2]
	if pg.Port != 5432 || pg.PID != 911 || pg.UID != 70 || pg.User != "_postgres" {
		t.Fatalf("postgres: %+v", pg)
	}
	if !reflect.DeepEqual(pg.Addresses, []string{"fe80::1"}) {
		t.Fatalf("zone must be dropped: %v", pg.Addresses)
	}
	if node.Port != 9245 || node.Process != "node" || !reflect.DeepEqual(node.Addresses, []string{"127.0.0.1", "::1"}) {
		t.Fatalf("node: %+v", node)
	}
	if !isLoopback(node.Addresses) {
		t.Fatal("127.0.0.1 + ::1 is loopback only")
	}
	if rap.Port != 64070 || !reflect.DeepEqual(rap.Addresses, []string{"0.0.0.0", "::"}) {
		t.Fatalf("wildcard IPv4+IPv6 must merge into one row: %+v", rap)
	}
	if isLoopback(rap.Addresses) {
		t.Fatal("a wildcard listener is reachable from the network")
	}
}

func TestParseLsofSkipsMalformedLines(t *testing.T) {
	out := "pnotanumber\ncghost\nf3\nn*:80\n" + // no valid pid: its sockets are dropped
		"p12\ncweb\nu501\nf4\nn*:http\nf5\nn*:0\nf6\nn*:70000\nf7\nnno-port\n\x00\nf8\ntIPv4\nn*:8080\n"
	ls := mergeSockets(parseLsof(out))
	if len(ls) != 1 || ls[0].PID != 12 || ls[0].Port != 8080 {
		t.Fatalf("want only pid 12 on 8080, got %+v", ls)
	}
}

func TestParseLsofSamePortDifferentProcesses(t *testing.T) {
	// SO_REUSEPORT: two processes on one port stay two rows.
	out := "p100\ncworker\nu501\nf3\ntIPv4\nn*:3000\np101\ncworker\nu501\nf3\ntIPv4\nn*:3000\n"
	ls := mergeSockets(parseLsof(out))
	if len(ls) != 2 || ls[0].PID != 100 || ls[1].PID != 101 {
		t.Fatalf("got %+v", ls)
	}
}

func TestParseSS(t *testing.T) {
	out := `LISTEN 0      4096   127.0.0.53%lo:53        0.0.0.0:*    users:(("systemd-resolve",pid=812,fd=14))
LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=1234,fd=6),("nginx",pid=1233,fd=6))
LISTEN 0      511             [::]:80           [::]:*    users:(("nginx",pid=1234,fd=7),("nginx",pid=1233,fd=7))
LISTEN 0      4096               *:8080             *:*
LISTEN 0      128            [::1]:5432          [::]:*    users:(("postgres",pid=77,fd=5))
garbage line
LISTEN 0 1 bad-address 0.0.0.0:*
`
	ls := mergeSockets(parseSS(out))
	want := []struct {
		port, pid int
		proc      string
		addrs     []string
	}{
		{53, 812, "systemd-resolve", []string{"127.0.0.53"}},
		{80, 1233, "nginx", []string{"0.0.0.0", "::"}},
		{80, 1234, "nginx", []string{"0.0.0.0", "::"}},
		{5432, 77, "postgres", []string{"::1"}},
		{8080, 0, "", []string{"0.0.0.0"}},
	}
	if len(ls) != len(want) {
		t.Fatalf("want %d listeners, got %d: %+v", len(want), len(ls), ls)
	}
	for i, w := range want {
		l := ls[i]
		if l.Port != w.port || l.PID != w.pid || l.Process != w.proc || !reflect.DeepEqual(l.Addresses, w.addrs) {
			t.Errorf("row %d: got %+v, want %+v", i, l, w)
		}
		if l.UID != -1 {
			t.Errorf("ss does not report uids; row %d has %d", i, l.UID)
		}
	}
}

func TestParsePS(t *testing.T) {
	out := "    1     0     0 root             /sbin/launchd\n" +
		"  463     1   501 kate             /System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter\n" +
		"  728     1   501 kate             /Applications/Mic Drop.app/Contents/MacOS/Mic Drop\n" +
		"  bad line\n"
	procs := parsePS(out)
	if len(procs) != 3 {
		t.Fatalf("got %+v", procs)
	}
	if p := procs[728]; p.ppid != 1 || p.uid != 501 || p.comm != "/Applications/Mic Drop.app/Contents/MacOS/Mic Drop" {
		t.Fatalf("command with spaces: %+v", p)
	}
}
