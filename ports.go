package main

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"scarp/internal/ports"
	"scarp/internal/remote"
	"scarp/internal/terminal"
)

// portSessions feeds the Ports panel the running terminal and Run Configuration sessions, so
// a dev server started from Scarp shows which run it belongs to.
func portSessions(term *terminal.Service) ports.SessionSource {
	return func() []ports.Session {
		running := term.SnapshotRunningSessions()
		out := make([]ports.Session, 0, len(running))
		for _, s := range running {
			out = append(out, ports.Session{ID: s.ID, Kind: s.Kind, Label: s.Label, PID: s.PID})
		}
		return out
	}
}

// localContainers lists the running local containers and their published ports. A machine
// without Docker is not an error worth showing.
func localContainers(ctx context.Context) ([]ports.Container, error) {
	list, err := remote.LocalRunningContainers(ctx, 3*time.Second)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]ports.Container, 0, len(list))
	for _, c := range list {
		out = append(out, ports.Container{ID: c.ID, Name: c.Name, Ports: ports.ContainerPorts(c.Ports)})
	}
	return out, nil
}
