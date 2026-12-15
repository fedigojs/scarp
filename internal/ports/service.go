// Package ports lists the TCP ports listening on this machine, tells which Scarp run
// configuration, terminal or Docker container each belongs to, and stops the process behind
// a port on request, with guards against stopping the wrong thing.
package ports

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"scarp/internal/applog"
)

// Owner kinds.
const (
	OwnerRun      = "run"      // a Run Configuration session
	OwnerTerminal = "terminal" // a terminal (or ssh / docker exec) session
	OwnerDocker   = "docker"   // a published port of a running container
)

// Owner tells what started a listener; Kind is "" when Scarp does not know it.
type Owner struct {
	Kind        string `json:"kind"`
	SessionID   string `json:"sessionId,omitempty"`
	Label       string `json:"label"`
	Container   string `json:"container,omitempty"`
	ContainerID string `json:"containerId,omitempty"`
}

// Listener is one process listening on one TCP port (its IPv4 and IPv6 sockets merged).
type Listener struct {
	Port      int      `json:"port"`
	Addresses []string `json:"addresses"` // "0.0.0.0", "::", "127.0.0.1", "::1", ...
	Loopback  bool     `json:"loopback"`  // reachable from this machine only
	PID       int      `json:"pid"`       // 0 when the OS does not tell (another user's socket)
	Process   string   `json:"process"`
	Command   string   `json:"command"`
	User      string   `json:"user"`
	UID       int      `json:"uid"` // -1 when unknown
	// System: another user's process or an OS daemon (hidden by "Hide system processes").
	System bool `json:"system"`
	// Protected is why Scarp will not stop this process ("" when it can).
	Protected string `json:"protected"`
	Owner     Owner  `json:"owner"`
}

// Snapshot is one listing of the listening ports.
type Snapshot struct {
	Supported bool       `json:"supported"`
	Error     string     `json:"error"`
	Listeners []Listener `json:"listeners"`
	// DockerError is set when Docker is installed but could not be asked (daemon stopped).
	DockerError string `json:"dockerError"`
}

// SessionSource returns the running terminal and Run Configuration sessions.
type SessionSource func() []Session

// ContainerSource returns the running local containers with their published ports.
type ContainerSource func(ctx context.Context) ([]Container, error)

// system is what the service needs from the OS; tests replace it.
type system interface {
	supported() bool
	sockets() ([]socket, error)
	processes() (map[int]proc, error)
	commandLines(pids []int) map[int]string
	signal(pid int, force bool) error
	alive(pid int) bool
	selfPID() int
	selfUID() int
}

const (
	dockerTTL     = 5 * time.Second
	dockerFailTTL = 30 * time.Second
)

// Service is the Ports tool window's backend.
type Service struct {
	sys        system
	sessions   SessionSource
	containers ContainerSource

	mu          sync.Mutex
	dockerAt    time.Time
	dockerList  []Container
	dockerErr   error
	dockerValid time.Duration
}

// NewService creates the service. Either source may be nil.
func NewService(sessions SessionSource, containers ContainerSource) *Service {
	return &Service{sys: osSystem{}, sessions: sessions, containers: containers}
}

// List returns every listening TCP port with its process and owner.
func (s *Service) List() Snapshot {
	if !s.sys.supported() {
		return Snapshot{Error: "Listing ports is not supported on this system yet.", Listeners: []Listener{}}
	}
	ls, procs, err := s.listeners()
	if err != nil {
		return Snapshot{Supported: true, Error: err.Error(), Listeners: []Listener{}}
	}
	var sessions []Session
	if s.sessions != nil {
		sessions = s.sessions()
	}
	containers, dockerErr := s.runningContainers()
	assignOwners(ls, procs, sessions, containers)
	snap := Snapshot{Supported: true, Listeners: ls}
	if dockerErr != nil {
		snap.DockerError = dockerErr.Error()
	}
	return snap
}

// ListenerOnPort returns the process listening on port (the one Scarp can stop first), or nil.
func (s *Service) ListenerOnPort(port int) *Listener {
	if port <= 0 || port > 65535 {
		return nil
	}
	snap := s.List()
	var found *Listener
	for i := range snap.Listeners {
		l := &snap.Listeners[i]
		if l.Port != port {
			continue
		}
		if found == nil || (found.Protected != "" && l.Protected == "") {
			found = l
		}
	}
	return found
}

// KillPortProcess sends SIGTERM (SIGKILL when force) to pid, which must still be listening on
// port: a pid can be reused by an unrelated process between the listing and the click. It
// refuses pid 1, Scarp and its parents, and other users' processes.
func (s *Service) KillPortProcess(pid int, port int, force bool) error {
	if pid <= 1 {
		return errors.New("refusing to stop a system process")
	}
	if !s.sys.supported() {
		return errors.New("stopping processes is not supported on this system yet")
	}
	ls, procs, err := s.listeners()
	if err != nil {
		return fmt.Errorf("could not check the port: %w", err)
	}
	var target *Listener
	for i := range ls {
		if ls[i].PID == pid && ls[i].Port == port {
			target = &ls[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("process %d no longer listens on port %d", pid, port)
	}
	if target.Protected == "" {
		target.Protected = s.protection(*target, procs)
	}
	if target.Protected != "" {
		return errors.New(target.Protected)
	}
	sig := "SIGTERM"
	if force {
		sig = "SIGKILL"
	}
	applog.Info("ports", "stopping process", "pid", pid, "port", port, "process", target.Process, "signal", sig)
	if err := s.sys.signal(pid, force); err != nil {
		return fmt.Errorf("could not stop %s (pid %d): %w", target.Process, pid, err)
	}
	return nil
}

// ProcessAlive reports whether pid still runs (the UI waits for a SIGTERM to take effect).
func (s *Service) ProcessAlive(pid int) bool {
	return pid > 1 && s.sys.alive(pid)
}

// listeners reads the sockets and the process table and builds the merged, annotated list.
func (s *Service) listeners() ([]Listener, map[int]proc, error) {
	socks, err := s.sys.sockets()
	if err != nil {
		return nil, nil, err
	}
	procs, err := s.sys.processes()
	if err != nil {
		procs = map[int]proc{}
	}
	ls := mergeSockets(socks)
	var pids []int
	for i := range ls {
		l := &ls[i]
		if p, ok := procs[l.PID]; ok {
			if l.UID < 0 {
				l.UID = p.uid
			}
			if l.User == "" {
				l.User = p.user
			}
			if l.Process == "" {
				l.Process = p.comm
			}
		}
		if l.PID > 0 {
			pids = append(pids, l.PID)
		}
	}
	cmds := s.sys.commandLines(pids)
	self := s.sys.selfUID()
	for i := range ls {
		l := &ls[i]
		l.Command = cmds[l.PID]
		l.Loopback = isLoopback(l.Addresses)
		l.Protected = s.protection(*l, procs)
		l.System = isSystemProcess(*l, self)
		if l.Addresses == nil {
			l.Addresses = []string{}
		}
	}
	return ls, procs, nil
}

// protection says why l must not be stopped from Scarp, or "".
func (s *Service) protection(l Listener, procs map[int]proc) string {
	switch {
	case l.PID == 0:
		return "The process is not visible to Scarp (it belongs to another user)."
	case l.PID == 1:
		return "This is a system process."
	}
	for _, pid := range ancestors(procs, s.sys.selfPID()) {
		if pid == l.PID {
			return "This is Scarp itself or the program that started it."
		}
	}
	if l.PID == s.sys.selfPID() {
		return "This is Scarp itself or the program that started it."
	}
	if l.UID < 0 {
		return "Scarp cannot tell who owns this process."
	}
	if l.UID != s.sys.selfUID() {
		owner := l.User
		if owner == "" {
			owner = fmt.Sprintf("uid %d", l.UID)
		}
		return fmt.Sprintf("The process belongs to another user (%s).", owner)
	}
	return ""
}

// runningContainers asks Docker at most every few seconds (longer after a failure, so a
// stopped daemon does not slow every refresh down).
func (s *Service) runningContainers() ([]Container, error) {
	if s.containers == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dockerAt.IsZero() && time.Since(s.dockerAt) < s.dockerValid {
		return s.dockerList, s.dockerErr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	list, err := s.containers(ctx)
	s.dockerAt = time.Now()
	s.dockerList, s.dockerErr = list, err
	s.dockerValid = dockerTTL
	if err != nil {
		s.dockerValid = dockerFailTTL
	}
	return list, err
}

// ContainerPorts converts docker ps's Ports column to the published host ports.
func ContainerPorts(portsColumn string) []int {
	return parseDockerPorts(portsColumn)
}
