//go:build !windows

package ports

import (
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The real lsof/ss and ps: a socket this test process opens must show up, attributed to this
// process, and Scarp must refuse to kill it (it is "Scarp itself" here).
func TestRealListingFindsOwnSocketAndRefusesToKillIt(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		if _, err := exec.LookPath("ss"); err != nil {
			t.Skip("neither lsof nor ss installed")
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	s := NewService(nil, nil)
	l := s.ListenerOnPort(port)
	if l == nil {
		t.Skipf("port %d not visible to lsof/ss in this environment", port)
	}
	if l.PID != os.Getpid() {
		t.Fatalf("pid %d, want %d", l.PID, os.Getpid())
	}
	if !l.Loopback || l.Protected == "" || !strings.Contains(l.Protected, "Scarp itself") {
		t.Fatalf("listener: %+v", l)
	}
	if err := s.KillPortProcess(os.Getpid(), port, true); err == nil {
		t.Fatal("killed itself")
	}
}
