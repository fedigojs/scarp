package ports

import (
	"reflect"
	"testing"
)

func TestParseDockerPorts(t *testing.T) {
	cases := map[string][]int{
		"0.0.0.0:8080->80/tcp, [::]:8080->80/tcp":     {8080},
		"127.0.0.1:5434->5432/tcp":                    {5434},
		":::3000->3000/tcp":                           {3000},
		"0.0.0.0:8000-8002->8000-8002/tcp":            {8000, 8001, 8002},
		"5432/tcp":                                    nil, // exposed, not published
		"0.0.0.0:5353->5353/udp":                      nil,
		"0.0.0.0:1-65535->1-65535/tcp":                nil, // absurd range is ignored
		"0.0.0.0:abc->80/tcp, 0.0.0.0:9000->9000/tcp": {9000},
		"": nil,
		"0.0.0.0:6379->6379/tcp, 0.0.0.0:6379->6379/tcp": {6379},
	}
	for in, want := range cases {
		if got := parseDockerPorts(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestAssignOwners(t *testing.T) {
	// launchd(1) ─ zsh(100, Run session) ─ npm(110) ─ node(120) listening on 3000
	//            ─ zsh(200, terminal)     ─ python(210) on 8000
	//            ─ com.docker.backend(300) on 5432 (published by a container)
	//            ─ nginx(400) on 80, not started from Scarp
	//            ─ go(500, parent of the Run session shell 100) on 9000: an ancestor, not a child
	procs := map[int]proc{
		1:   {pid: 1, ppid: 0},
		100: {pid: 100, ppid: 500},
		110: {pid: 110, ppid: 100},
		120: {pid: 120, ppid: 110},
		200: {pid: 200, ppid: 1},
		210: {pid: 210, ppid: 200},
		300: {pid: 300, ppid: 1},
		400: {pid: 400, ppid: 1},
		500: {pid: 500, ppid: 1},
	}
	ls := []Listener{
		{Port: 3000, PID: 120}, {Port: 8000, PID: 210}, {Port: 5432, PID: 300},
		{Port: 80, PID: 400}, {Port: 9000, PID: 500}, {Port: 8080, PID: 0},
	}
	sessions := []Session{
		{ID: "term-1", Kind: "run", Label: "npm run dev", PID: 100},
		{ID: "term-2", Kind: "shell", PID: 200},
	}
	containers := []Container{{ID: "abc", Name: "db", Ports: []int{5432}}, {ID: "def", Name: "web", Ports: []int{8080}}}
	assignOwners(ls, procs, sessions, containers)

	want := []Owner{
		{Kind: OwnerRun, SessionID: "term-1", Label: "npm run dev"},
		{Kind: OwnerTerminal, SessionID: "term-2"},
		{Kind: OwnerDocker, Label: "db", Container: "db", ContainerID: "abc"},
		{},
		{},
		{Kind: OwnerDocker, Label: "web", Container: "web", ContainerID: "def"},
	}
	for i, w := range want {
		if ls[i].Owner != w {
			t.Errorf("port %d: got %+v, want %+v", ls[i].Port, ls[i].Owner, w)
		}
	}
}

func TestAssignOwnersSessionBeatsContainerPort(t *testing.T) {
	// A dev server from a Run session on a port a stopped-then-restarted container also lists.
	procs := map[int]proc{10: {pid: 10, ppid: 1}, 11: {pid: 11, ppid: 10}}
	ls := []Listener{{Port: 8080, PID: 11}}
	assignOwners(ls, procs, []Session{{ID: "t", Kind: "run", PID: 10}}, []Container{{Name: "web", Ports: []int{8080}}})
	if ls[0].Owner.Kind != OwnerRun {
		t.Fatalf("got %+v", ls[0].Owner)
	}
}

func TestAncestorsSurvivesCycles(t *testing.T) {
	procs := map[int]proc{5: {pid: 5, ppid: 6}, 6: {pid: 6, ppid: 5}}
	if got := ancestors(procs, 5); !reflect.DeepEqual(got, []int{5, 6}) {
		t.Fatalf("got %v", got)
	}
}

func TestIsSystemProcess(t *testing.T) {
	const me = 501
	cases := []struct {
		l    Listener
		want bool
	}{
		{Listener{PID: 463, UID: me, Process: "ControlCenter"}, true},
		{Listener{PID: 441, UID: me, Process: "rapportd"}, true},
		{Listener{PID: 90, UID: 0, Process: "nginx"}, true}, // another user
		{Listener{PID: 0, UID: -1}, true},                   // unknown process
		{Listener{PID: 77, UID: me, Process: "x", Command: "/usr/libexec/x --flag"}, true},
		{Listener{PID: 120, UID: me, Process: "node", Command: "node server.js"}, false},
		{Listener{PID: 121, UID: -1, Process: "python3"}, false}, // ss: uid filled later, unknown is not "another user"
	}
	for _, c := range cases {
		if got := isSystemProcess(c.l, me); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.l, got, c.want)
		}
	}
}
