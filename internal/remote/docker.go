package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventDockerLog = "remote:docker-log"

// DockerLogEvent streams live container log lines (`docker logs -f`) to the frontend.
type DockerLogEvent struct {
	StreamID  string `json:"streamId"`
	Host      string `json:"host"` // "" for local, or SSH alias
	Container string `json:"container"`
	Line      string `json:"line"`
	Closed    bool   `json:"closed"`
	Error     string `json:"error,omitempty"`
}

// DockerContainer describes one container from `docker ps -a`.
type DockerContainer struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Image          string `json:"image"`
	State          string `json:"state"` // running | exited | paused | restarting | created
	Status         string `json:"status"`
	Ports          string `json:"ports"`
	ComposeProject string `json:"composeProject"`
	ComposeService string `json:"composeService"`
	Created        string `json:"created"`
}

// DockerImage describes one image from `docker images`.
type DockerImage struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	Created    string `json:"created"`
}

// DockerVolume describes one volume from `docker volume ls`.
type DockerVolume struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

// DockerResources bundles containers, images, and volumes for a local or SSH Docker host.
type DockerResources struct {
	Host       string            `json:"host"` // "" for local
	Available  bool              `json:"available"`
	Error      string            `json:"error"`
	Containers []DockerContainer `json:"containers"`
	Images     []DockerImage     `json:"images"`
	Volumes    []DockerVolume    `json:"volumes"`
}

// ContainerInspect summarizes key fields from `docker inspect`.
type ContainerInspect struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	State        string   `json:"state"`
	StartedAt    string   `json:"startedAt"`
	RestartCount int      `json:"restartCount"`
	RestartPol   string   `json:"restartPolicy"`
	Command      string   `json:"command"`
	Ports        []string `json:"ports"`
	Mounts       []string `json:"mounts"`
	Networks     []string `json:"networks"`
	Env          []string `json:"env"`
}

var (
	containerNameRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	composeProjectRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	dockerIDRe       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/@-]{0,255}$`)
)

func validContainerName(name string) bool { return containerNameRe.MatchString(name) }
func validComposeProject(p string) bool   { return composeProjectRe.MatchString(p) }
func validDockerID(id string) bool        { return dockerIDRe.MatchString(id) }

func (s *Service) runDocker(ctx context.Context, hostAlias string, args []string, timeout time.Duration) (string, error) {
	host := strings.TrimSpace(hostAlias)
	if host == "" || host == "local" {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Env = augmentedRemoteEnv()
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = strings.TrimSpace(stdout.String())
			}
			if msg == "" {
				msg = err.Error()
			}
			return "", errors.New(msg)
		}
		return stdout.String(), nil
	}

	// Build safely shell-quoted remote command
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "docker")
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	out, _, err := s.runSSH(ctx, host, nil, strings.Join(parts, " "), timeout)
	return out, err
}

// dockerPSFormat is the `docker ps --format` template parseDockerPS reads.
const dockerPSFormat = `{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Ports}}\t{{.Label "com.docker.compose.project"}}\t{{.Label "com.docker.compose.service"}}\t{{.RunningFor}}`

// ListDockerResources returns all containers, images, and volumes from local Docker or an SSH host.
func (s *Service) ListDockerResources(hostAlias string) (*DockerResources, error) {
	res := &DockerResources{
		Host:       hostAlias,
		Containers: []DockerContainer{},
		Images:     []DockerImage{},
		Volumes:    []DockerVolume{},
	}

	psFmt := dockerPSFormat
	imgFmt := `{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedSince}}`
	volFmt := `{{.Name}}\t{{.Driver}}`

	psOut, err := s.runDocker(context.Background(), hostAlias, []string{"ps", "-a", "--no-trunc", "--format", psFmt}, 20*time.Second)
	if err != nil {
		res.Available = false
		res.Error = err.Error()
		return res, nil
	}
	res.Available = true
	res.Containers = parseDockerPS(psOut)

	if imgOut, err := s.runDocker(context.Background(), hostAlias, []string{"images", "--format", imgFmt}, 15*time.Second); err == nil {
		res.Images = parseDockerImages(imgOut)
	}
	if volOut, err := s.runDocker(context.Background(), hostAlias, []string{"volume", "ls", "--format", volFmt}, 15*time.Second); err == nil {
		res.Volumes = parseDockerVolumes(volOut)
	}
	return res, nil
}

// LocalRunningContainers lists the running containers of the local Docker daemon (no images or
// volumes): the Ports panel calls it every few seconds to tell which listeners are published
// container ports.
func LocalRunningContainers(ctx context.Context, timeout time.Duration) ([]DockerContainer, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "ps", "--no-trunc", "--filter", "status=running", "--format", dockerPSFormat)
	cmd.Env = augmentedRemoteEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return parseDockerPS(stdout.String()), nil
}

func parseDockerPS(out string) []DockerContainer {
	var list []DockerContainer
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 5 {
			continue
		}
		get := func(i int) string {
			if i < len(cols) {
				return strings.TrimSpace(cols[i])
			}
			return ""
		}
		id := get(0)
		if len(id) > 12 {
			id = id[:12]
		}
		list = append(list, DockerContainer{
			ID:             id,
			Name:           get(1),
			Image:          get(2),
			State:          strings.ToLower(get(3)),
			Status:         get(4),
			Ports:          get(5),
			ComposeProject: get(6),
			ComposeService: get(7),
			Created:        get(8),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].ComposeProject != list[j].ComposeProject {
			if list[i].ComposeProject == "" {
				return false
			}
			if list[j].ComposeProject == "" {
				return true
			}
			return list[i].ComposeProject < list[j].ComposeProject
		}
		if (list[i].State == "running") != (list[j].State == "running") {
			return list[i].State == "running"
		}
		return list[i].Name < list[j].Name
	})
	return list
}

func parseDockerImages(out string) []DockerImage {
	var list []DockerImage
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 4 {
			continue
		}
		created := ""
		if len(cols) > 4 {
			created = strings.TrimSpace(cols[4])
		}
		list = append(list, DockerImage{
			ID:         strings.TrimSpace(cols[0]),
			Repository: strings.TrimSpace(cols[1]),
			Tag:        strings.TrimSpace(cols[2]),
			Size:       strings.TrimSpace(cols[3]),
			Created:    created,
		})
	}
	return list
}

func parseDockerVolumes(out string) []DockerVolume {
	var list []DockerVolume
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		list = append(list, DockerVolume{
			Name:   strings.TrimSpace(cols[0]),
			Driver: strings.TrimSpace(cols[1]),
		})
	}
	return list
}

// ContainerAction runs an allowlisted Docker lifecycle action (start, stop, restart, pause, unpause, rm).
func (s *Service) ContainerAction(hostAlias string, container string, action string) (string, error) {
	if !validContainerName(container) {
		return "", fmt.Errorf("invalid container name %q", container)
	}
	var args []string
	switch action {
	case "start", "stop", "restart", "pause", "unpause":
		args = []string{action, "--", container}
	case "rm":
		args = []string{"rm", "-f", "--", container}
	default:
		return "", fmt.Errorf("unsupported container action %q", action)
	}
	return s.runDocker(context.Background(), hostAlias, args, 45*time.Second)
}

// ComposeAction starts, stops, or restarts all containers belonging to a Compose project label.
func (s *Service) ComposeAction(hostAlias string, project string, action string) (string, error) {
	if !validComposeProject(project) {
		return "", fmt.Errorf("invalid compose project %q", project)
	}
	if action != "start" && action != "stop" && action != "restart" {
		return "", fmt.Errorf("unsupported compose action %q", action)
	}
	idsOut, err := s.runDocker(
		context.Background(),
		hostAlias,
		[]string{"ps", "-a", "-q", "--filter", "label=com.docker.compose.project=" + project},
		20*time.Second,
	)
	if err != nil {
		return "", err
	}
	ids := strings.Fields(idsOut)
	if len(ids) == 0 {
		return "", fmt.Errorf("no containers found for compose project %q", project)
	}
	args := append([]string{action, "--"}, ids...)
	return s.runDocker(context.Background(), hostAlias, args, 60*time.Second)
}

// InspectContainer returns structured runtime details for a container.
func (s *Service) InspectContainer(hostAlias string, container string) (*ContainerInspect, error) {
	if !validContainerName(container) {
		return nil, fmt.Errorf("invalid container name %q", container)
	}
	out, err := s.runDocker(context.Background(), hostAlias, []string{"inspect", "--", container}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return parseInspectJSON([]byte(out))
}

func parseInspectJSON(raw []byte) (*ContainerInspect, error) {
	var arr []struct {
		ID           string `json:"Id"`
		Name         string `json:"Name"`
		RestartCount int    `json:"RestartCount"`
		State        struct {
			Status    string `json:"Status"`
			StartedAt string `json:"StartedAt"`
		} `json:"State"`
		Config struct {
			Image string   `json:"Image"`
			Cmd   []string `json:"Cmd"`
			Env   []string `json:"Env"`
		} `json:"Config"`
		HostConfig struct {
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		NetworkSettings struct {
			Ports map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(raw, &arr); err != nil || len(arr) == 0 {
		return nil, errors.New("could not parse docker inspect output")
	}
	c := arr[0]
	id := c.ID
	if len(id) > 12 {
		id = id[:12]
	}

	ports := []string{}
	for cPort, binds := range c.NetworkSettings.Ports {
		if len(binds) == 0 {
			ports = append(ports, cPort)
			continue
		}
		for _, b := range binds {
			host := b.HostIP
			if host == "" {
				host = "0.0.0.0"
			}
			ports = append(ports, fmt.Sprintf("%s:%s -> %s", host, b.HostPort, cPort))
		}
	}
	sort.Strings(ports)

	mounts := []string{}
	for _, m := range c.Mounts {
		mode := "ro"
		if m.RW {
			mode = "rw"
		}
		mounts = append(mounts, fmt.Sprintf("[%s] %s -> %s (%s)", m.Type, m.Source, m.Destination, mode))
	}

	nets := []string{}
	for name, n := range c.NetworkSettings.Networks {
		if n.IPAddress != "" {
			nets = append(nets, fmt.Sprintf("%s (%s)", name, n.IPAddress))
		} else {
			nets = append(nets, name)
		}
	}
	sort.Strings(nets)

	env := c.Config.Env
	if env == nil {
		env = []string{}
	}
	sort.Strings(env)

	return &ContainerInspect{
		ID:           id,
		Name:         strings.TrimPrefix(c.Name, "/"),
		Image:        c.Config.Image,
		State:        c.State.Status,
		StartedAt:    c.State.StartedAt,
		RestartCount: c.RestartCount,
		RestartPol:   c.HostConfig.RestartPolicy.Name,
		Command:      strings.Join(c.Config.Cmd, " "),
		Ports:        ports,
		Mounts:       mounts,
		Networks:     nets,
		Env:          env,
	}, nil
}

// RemoveDockerImage removes a Docker image by ID or ref.
func (s *Service) RemoveDockerImage(hostAlias string, id string, force bool) (string, error) {
	if !validDockerID(id) {
		return "", fmt.Errorf("invalid image id %q", id)
	}
	args := []string{"rmi"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, "--", id)
	return s.runDocker(context.Background(), hostAlias, args, 30*time.Second)
}

// RemoveDockerVolume removes a Docker volume by name.
func (s *Service) RemoveDockerVolume(hostAlias string, name string) (string, error) {
	if !validDockerID(name) {
		return "", fmt.Errorf("invalid volume name %q", name)
	}
	return s.runDocker(context.Background(), hostAlias, []string{"volume", "rm", "--", name}, 30*time.Second)
}

// ==================== Live Docker Logs Streaming ====================

func (s *Service) dispatchLog(ev DockerLogEvent) {
	s.mu.Lock()
	fn := s.logEmit
	s.mu.Unlock()
	if fn != nil {
		fn(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventDockerLog, ev)
	}
}

// StartContainerLogs streams `docker logs -f --tail <N> --timestamps <container>` via EventDockerLog.
func (s *Service) StartContainerLogs(hostAlias string, container string, tailLines int) (string, error) {
	if !validContainerName(container) {
		return "", fmt.Errorf("invalid container name %q", container)
	}
	if tailLines <= 0 || tailLines > 5000 {
		tailLines = 200
	}

	streamID := fmt.Sprintf("dlog-%d", time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())

	var cmd *exec.Cmd
	host := strings.TrimSpace(hostAlias)
	if host == "" || host == "local" {
		cmd = exec.CommandContext(ctx, "docker", "logs", "-f", "--timestamps", "--tail", strconv.Itoa(tailLines), "--", container)
	} else {
		if !isValidHostAlias(host) {
			cancel()
			return "", fmt.Errorf("invalid SSH host alias %q", host)
		}
		if err := s.ensureControlMaster(ctx, host); err != nil {
			cancel()
			return "", err
		}
		remoteCmd := fmt.Sprintf("docker logs -f --timestamps --tail %d -- %s 2>&1", tailLines, shellQuote(container))
		args := append(s.sshBaseArgs(host), host, remoteCmd)
		cmd = exec.CommandContext(ctx, "ssh", args...)
	}
	cmd.Env = augmentedRemoteEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return "", err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		cancel()
		return "", err
	}

	s.mu.Lock()
	s.logStreams[streamID] = cancel
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.logStreams, streamID)
			s.mu.Unlock()
			cancel()
		}()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			s.dispatchLog(DockerLogEvent{
				StreamID:  streamID,
				Host:      host,
				Container: container,
				Line:      scanner.Text(),
			})
		}
		waitErr := cmd.Wait()
		errMsg := ""
		if waitErr != nil && ctx.Err() == nil {
			errMsg = waitErr.Error()
		}
		s.dispatchLog(DockerLogEvent{
			StreamID:  streamID,
			Host:      host,
			Container: container,
			Closed:    true,
			Error:     errMsg,
		})
	}()

	return streamID, nil
}

// StopContainerLogs cancels an active Docker log stream.
func (s *Service) StopContainerLogs(streamID string) {
	s.mu.Lock()
	cancel, ok := s.logStreams[streamID]
	if ok {
		delete(s.logStreams, streamID)
	}
	s.mu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}
