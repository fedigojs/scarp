package ports

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeSystem is a process table and socket list; signal records what would have been killed.
type fakeSystem struct {
	socks   []socket
	procs   map[int]proc
	self    int
	uid     int
	killed  []int
	forced  []bool
	sockErr error
}

func (f *fakeSystem) supported() bool { return true }
func (f *fakeSystem) sockets() ([]socket, error) {
	return f.socks, f.sockErr
}
func (f *fakeSystem) processes() (map[int]proc, error)    { return f.procs, nil }
func (f *fakeSystem) commandLines(_ []int) map[int]string { return map[int]string{} }
func (f *fakeSystem) signal(pid int, force bool) error {
	f.killed = append(f.killed, pid)
	f.forced = append(f.forced, force)
	return nil
}
func (f *fakeSystem) alive(pid int) bool { _, ok := f.procs[pid]; return ok }
func (f *fakeSystem) selfPID() int       { return f.self }
func (f *fakeSystem) selfUID() int       { return f.uid }

// A machine where Scarp (pid 50) was started from a terminal: launchd(1) → Terminal(10) →
// zsh(20) → scarp(50). A dev server (pid 120) of the same user listens on 3000, postgres of
// another user on 5432, and the parent zsh happens to listen on 7777.
func newFake() *fakeSystem {
	return &fakeSystem{
		self: 50,
		uid:  501,
		procs: map[int]proc{
			1:   {pid: 1, ppid: 0, uid: 0, user: "root", comm: "launchd"},
			10:  {pid: 10, ppid: 1, uid: 501, user: "kate", comm: "Terminal"},
			20:  {pid: 20, ppid: 10, uid: 501, user: "kate", comm: "zsh"},
			50:  {pid: 50, ppid: 20, uid: 501, user: "kate", comm: "scarp"},
			120: {pid: 120, ppid: 1, uid: 501, user: "kate", comm: "node"},
			911: {pid: 911, ppid: 1, uid: 70, user: "_postgres", comm: "postgres"},
		},
		socks: []socket{
			{pid: 1, command: "launchd", uid: 0, addr: "0.0.0.0", port: 22},
			{pid: 50, command: "scarp", uid: 501, addr: "127.0.0.1", port: 6060},
			{pid: 20, command: "zsh", uid: 501, addr: "127.0.0.1", port: 7777},
			{pid: 120, command: "node", uid: 501, addr: "0.0.0.0", port: 3000},
			{pid: 911, command: "postgres", uid: 70, user: "_postgres", addr: "::1", port: 5432},
			{pid: 0, uid: -1, addr: "0.0.0.0", port: 8080},
		},
	}
}

func TestKillStopsOwnProcessOnItsPort(t *testing.T) {
	f := newFake()
	s := &Service{sys: f}
	if err := s.KillPortProcess(120, 3000, false); err != nil {
		t.Fatal(err)
	}
	if err := s.KillPortProcess(120, 3000, true); err != nil {
		t.Fatal(err)
	}
	if len(f.killed) != 2 || f.killed[0] != 120 || f.forced[0] || !f.forced[1] {
		t.Fatalf("killed %v forced %v", f.killed, f.forced)
	}
}

func TestKillRefusals(t *testing.T) {
	cases := []struct {
		name      string
		pid, port int
		wantErr   string
	}{
		{"pid 1", 1, 22, "system process"},
		{"pid 0", 0, 8080, "system process"},
		{"negative pid", -5, 3000, "system process"},
		{"Scarp itself", 50, 6060, "Scarp itself"},
		{"Scarp's parent shell", 20, 7777, "Scarp itself"},
		{"another user", 911, 5432, "another user (_postgres)"},
		{"pid reused: no longer on that port", 120, 4000, "no longer listens on port 4000"},
		{"pid gone", 4242, 3000, "no longer listens"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			s := &Service{sys: f}
			err := s.KillPortProcess(c.pid, c.port, true)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("got %v, want an error with %q", err, c.wantErr)
			}
			if len(f.killed) != 0 {
				t.Fatalf("signalled %v despite refusing", f.killed)
			}
		})
	}
}

func TestKillRechecksBeforeSignalling(t *testing.T) {
	// The list the user looked at said node (120) is on 3000; by the time they confirm, node
	// exited and pid 120 now belongs to an unrelated process with no socket.
	f := newFake()
	s := &Service{sys: f}
	if l := s.ListenerOnPort(3000); l == nil || l.PID != 120 || l.Protected != "" {
		t.Fatalf("listing: %+v", l)
	}
	f.socks = f.socks[:3]
	f.procs[120] = proc{pid: 120, ppid: 1, uid: 501, comm: "Safari"}
	if err := s.KillPortProcess(120, 3000, false); err == nil {
		t.Fatal("must refuse: pid 120 no longer listens on 3000")
	}
	if len(f.killed) != 0 {
		t.Fatalf("signalled %v", f.killed)
	}
}

func TestKillUnknownOwnerFromSS(t *testing.T) {
	// ss reports no uid; when ps cannot tell either, Scarp must not guess.
	f := newFake()
	f.socks = []socket{{pid: 300, command: "java", uid: -1, addr: "0.0.0.0", port: 8081}}
	s := &Service{sys: f}
	if err := s.KillPortProcess(300, 8081, false); err == nil || !strings.Contains(err.Error(), "cannot tell who owns") {
		t.Fatalf("got %v", err)
	}
	f.procs[300] = proc{pid: 300, ppid: 1, uid: 501, comm: "java"}
	if err := s.KillPortProcess(300, 8081, false); err != nil {
		t.Fatalf("uid known from ps now: %v", err)
	}
}

func TestListMarksProtectedAndOwners(t *testing.T) {
	f := newFake()
	s := NewService(
		func() []Session { return []Session{{ID: "term-3", Kind: "run", Label: "npm start", PID: 10}} },
		func(context.Context) ([]Container, error) {
			return nil, errors.New("Cannot connect to the Docker daemon")
		},
	)
	s.sys = f
	snap := s.List()
	if !snap.Supported || snap.Error != "" || !strings.Contains(snap.DockerError, "Docker daemon") {
		t.Fatalf("snapshot: %+v", snap)
	}
	by := map[int]Listener{}
	for _, l := range snap.Listeners {
		by[l.Port] = l
	}
	if by[3000].Protected != "" || by[3000].System {
		t.Fatalf("dev server must be stoppable and not hidden: %+v", by[3000])
	}
	for _, port := range []int{22, 6060, 7777, 5432, 8080} {
		if by[port].Protected == "" {
			t.Errorf("port %d must be protected: %+v", port, by[port])
		}
	}
	if !by[5432].System || !by[8080].System {
		t.Error("other users' processes are system processes")
	}
	// Session 10 is Scarp's grandparent here; zsh(20) is its child, so it counts as that session.
	if by[7777].Owner.Kind != OwnerRun {
		t.Errorf("owner: %+v", by[7777].Owner)
	}
}

func TestDockerFailureIsCached(t *testing.T) {
	calls := 0
	s := NewService(nil, func(context.Context) ([]Container, error) {
		calls++
		return nil, errors.New("daemon down")
	})
	s.sys = newFake()
	s.List()
	s.List()
	if calls != 1 {
		t.Fatalf("a stopped daemon was asked %d times in a row", calls)
	}
}

func TestListReportsSocketErrors(t *testing.T) {
	f := newFake()
	f.sockErr = errors.New("neither lsof nor ss is installed")
	s := &Service{sys: f}
	snap := s.List()
	if snap.Error == "" || snap.Listeners == nil {
		t.Fatalf("got %+v", snap)
	}
	if err := s.KillPortProcess(120, 3000, false); err == nil {
		t.Fatal("must not signal when the port cannot be checked")
	}
	if len(f.killed) != 0 {
		t.Fatal("signalled without a check")
	}
}
