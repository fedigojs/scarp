//go:build !windows

package ports

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// osSystem reads sockets with lsof (macOS, most Linux) or ss (Linux without lsof) and the
// process table with ps. Nothing goes through a shell.
type osSystem struct{}

func (osSystem) supported() bool { return true }

func (osSystem) sockets() ([]socket, error) {
	if path, err := exec.LookPath("lsof"); err == nil {
		out, err := run(path, "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pcuLtn")
		// lsof exits 1 when nothing matches; that is an empty list, not a failure.
		var exit *exec.ExitError
		if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(bytes.TrimSpace(out)) == 0) {
			return nil, fmt.Errorf("lsof: %w", err)
		}
		return parseLsof(string(out)), nil
	}
	if path, err := exec.LookPath("ss"); err == nil {
		out, err := run(path, "-ltnpH")
		if err != nil {
			return nil, fmt.Errorf("ss: %w", err)
		}
		return parseSS(string(out)), nil
	}
	return nil, errors.New("neither lsof nor ss is installed")
}

func (osSystem) processes() (map[int]proc, error) {
	out, err := run("ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "uid=", "-o", "user=", "-o", "comm=")
	if err != nil {
		return nil, err
	}
	return parsePS(string(out)), nil
}

func (osSystem) commandLines(pids []int) map[int]string {
	out := map[int]string{}
	if len(pids) == 0 {
		return out
	}
	list := make([]string, 0, len(pids))
	for _, p := range pids {
		list = append(list, strconv.Itoa(p))
	}
	// ps exits 1 when one of the pids is gone; the rest of its output is still good.
	raw, _ := run("ps", "-ww", "-o", "pid=", "-o", "command=", "-p", strings.Join(list, ","))
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		pidStr, cmd, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if pid, err := strconv.Atoi(pidStr); err == nil {
			out[pid] = strings.TrimSpace(cmd)
		}
	}
	return out
}

func (osSystem) signal(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}

func (osSystem) alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (osSystem) selfPID() int { return os.Getpid() }
func (osSystem) selfUID() int { return os.Getuid() }

func run(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
