//go:build !windows

package terminal

import (
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shellSession starts an interactive terminal with shell and returns a function that waits
// until the output so far contains want.
type shellSession struct {
	t   *testing.T
	svc *Service
	id  string
	out chan string
	acc strings.Builder
}

func startShell(t *testing.T, shell string, blocks bool) *shellSession {
	t.Helper()
	path, err := exec.LookPath(shell)
	if err != nil {
		t.Skipf("%s not installed", shell)
	}
	svc := NewService()
	SetShellPreference(svc, func() string { return path })
	SetCommandBlocks(svc, func() bool { return blocks })
	ss := &shellSession{t: t, svc: svc, out: make(chan string, 256)}
	svc.setEmitters(func(ev DataEvent) { ss.out <- ev.Data }, func(ExitEvent) {})
	info, err := svc.CreateSession(t.TempDir(), 200, 40)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	ss.id = info.ID
	t.Cleanup(svc.CloseAll)
	return ss
}

func (ss *shellSession) run(line string) {
	ss.t.Helper()
	if err := ss.svc.Write(ss.id, line+"\n"); err != nil {
		ss.t.Fatalf("write: %v", err)
	}
}

func (ss *shellSession) waitFor(want string) string {
	ss.t.Helper()
	deadline := time.After(8 * time.Second)
	for !strings.Contains(ss.acc.String(), want) {
		select {
		case chunk := <-ss.out:
			ss.acc.WriteString(chunk)
		case <-deadline:
			ss.t.Fatalf("timed out waiting for %q; output:\n%q", want, ss.acc.String())
		}
	}
	return ss.acc.String()
}

func writeFiles(t *testing.T, dir string, files map[string]string) map[string][32]byte {
	t.Helper()
	sums := map[string][32]byte{}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		sums[p] = sha256.Sum256([]byte(body))
	}
	return sums
}

func assertUnchanged(t *testing.T, sums map[string][32]byte) {
	t.Helper()
	for p, want := range sums {
		b, err := os.ReadFile(p)
		if err != nil || sha256.Sum256(b) != want {
			t.Errorf("%s was changed or removed (err %v)", filepath.Base(p), err)
		}
	}
}

func TestZshIntegrationKeepsUserSetup(t *testing.T) {
	for _, ownZdotdir := range []bool{false, true} {
		name := "home"
		if ownZdotdir {
			name = "own ZDOTDIR"
		}
		t.Run(name, func(t *testing.T) {
			isolateShell(t)
			home := os.Getenv("HOME")
			dotdir := home
			if ownZdotdir {
				dotdir = filepath.Join(home, "zconf")
				if err := os.Mkdir(dotdir, 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("ZDOTDIR", dotdir)
			} else {
				_ = os.Unsetenv("ZDOTDIR")
			}
			sums := writeFiles(t, dotdir, map[string]string{
				".zshenv":   "export FROM_ZSHENV=env-ok\n",
				".zprofile": "export FROM_ZPROFILE=profile-ok\n",
				".zshrc": "alias hi='echo HI_FROM_ALIAS'\n" +
					"user_precmd() { USER_HOOK_RAN=hook-ok }\n" +
					"precmd_functions+=(user_precmd)\n",
			})

			ss := startShell(t, "zsh", true)
			ss.run(`hi; echo "Z=[${ZDOTDIR-unset}] S=[${SCARP_USER_ZDOTDIR-unset}] $FROM_ZSHENV $FROM_ZPROFILE"`)
			ss.waitFor("HI_FROM_ALIAS")
			wantZ := "unset"
			if ownZdotdir {
				wantZ = dotdir
			}
			ss.waitFor("Z=[" + wantZ + "] S=[unset] env-ok profile-ok")
			ss.run(`echo "HOOK=$USER_HOOK_RAN"`)
			ss.waitFor("HOOK=hook-ok")
			assertUnchanged(t, sums)
		})
	}
}

func TestZshMarksCommandsAndExitCodes(t *testing.T) {
	isolateShell(t)
	ss := startShell(t, "zsh", true)
	ss.waitFor("\x1b]133;A\a")
	ss.run("false")
	ss.waitFor("\x1b]133;C;cmdline_url=false\a")
	ss.waitFor("\x1b]133;D;1\a")
	// ; and % would break the mark if sent as-is.
	ss.run("echo 'a;b%c'")
	ss.waitFor("\x1b]133;C;cmdline_url=echo 'a%3Bb%25c'\a")
	ss.waitFor("\x1b]133;D;0\a")
}

func TestBashIntegrationKeepsUserSetup(t *testing.T) {
	isolateShell(t)
	home := os.Getenv("HOME")
	sums := writeFiles(t, home, map[string]string{
		".bash_profile": "export FROM_PROFILE=profile-ok\n. \"$HOME/.bashrc\"\n",
		".bashrc": "alias hi='echo HI_FROM_ALIAS'\n" +
			// The user's prompt command must still see the exit status of the last command.
			"PROMPT_COMMAND='echo \"USER_PC_STATUS=$?\"'\n",
	})
	ss := startShell(t, "bash", true)
	ss.waitFor("\x1b]133;A\a")
	ss.run("hi")
	ss.waitFor("HI_FROM_ALIAS")
	ss.run(`echo "P=$FROM_PROFILE S=${SCARP_BASH_LOGIN-unset}"`)
	ss.waitFor("P=profile-ok S=unset")
	ss.run("false")
	ss.waitFor("\x1b]133;C;cmdline_url=false\a")
	out := ss.waitFor("\x1b]133;D;1\a")
	ss.waitFor("USER_PC_STATUS=1")
	if strings.Contains(out, "cmdline_url=_scarp") {
		t.Errorf("the integration's own prompt hooks were marked as user commands:\n%q", out)
	}
	assertUnchanged(t, sums)
}

func TestBashEmptyEnterIsNotACommand(t *testing.T) {
	isolateShell(t)
	ss := startShell(t, "bash", true)
	ss.waitFor("\x1b]133;A\a")
	ss.run("")
	ss.run("echo DONE_MARK")
	out := ss.waitFor("\x1b]133;D;0\a")
	if n := strings.Count(out, "\x1b]133;C"); n != 1 {
		t.Errorf("want one command start mark, got %d:\n%q", n, out)
	}
}

func TestCommandBlocksOffLeavesShellAlone(t *testing.T) {
	isolateShell(t)
	ss := startShell(t, "bash", false)
	ss.run("echo READY_MARK; false")
	out := ss.waitFor("READY_MARK\r\n")
	time.Sleep(300 * time.Millisecond)
	for len(ss.out) > 0 {
		out += <-ss.out
	}
	if strings.Contains(out, "\x1b]133;") {
		t.Errorf("command blocks are off but the shell printed marks:\n%q", out)
	}
}

// A temp cleaner can delete the scripts folder while Scarp runs. zsh would then start with an
// empty ZDOTDIR and silently skip the user's .zshrc.
func TestDeletedIntegrationFolderIsRewritten(t *testing.T) {
	isolateShell(t)
	home := os.Getenv("HOME")
	writeFiles(t, home, map[string]string{".zshrc": "alias hi='echo HI_FROM_ALIAS'\n"})
	ss := startShell(t, "zsh", true)
	ss.waitFor("\x1b]133;A\a")
	dir, err := ss.svc.integrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	info, err := ss.svc.CreateSession(t.TempDir(), 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	ss.id = info.ID
	ss.acc.Reset()
	ss.run("hi")
	ss.waitFor("HI_FROM_ALIAS")
}

func TestIntegrationOnlyForZshAndBash(t *testing.T) {
	svc := NewService()
	t.Cleanup(svc.removeIntegrationFiles)
	for _, shell := range []string{"/bin/sh", "/usr/bin/fish", "/usr/local/bin/nu", "/usr/bin/pwsh"} {
		cmd := shellCommand(shell, "")
		before := strings.Join(cmd.Args, " ")
		svc.addShellIntegration(shell, cmd)
		if got := strings.Join(cmd.Args, " "); got != before || len(cmd.Env) != 0 {
			t.Errorf("%s: integration changed args %q -> %q, env %v", shell, before, got, cmd.Env)
		}
	}
}

func TestSaveOutputWritesFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out.txt")
	if err := NewService().SaveOutput(dest, "line 1\nline 2\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "line 1\nline 2\n" {
		t.Errorf("file = %q", b)
	}
}

// The project tab learns from Go what runs in a terminal, whichever window shows it.
func TestShellActivityReportsRunningCommandOfItsProject(t *testing.T) {
	isolateShell(t)
	ss := startShell(t, "bash", true)
	events := make(chan Activity, 64)
	ss.svc.mu.Lock()
	ss.svc.emitActivity = func(a Activity) { events <- a }
	ss.svc.mu.Unlock()
	ss.svc.Tag(ss.id, "/work/mono/backend", "Terminal")
	ss.waitFor("\x1b]133;A\a")

	ss.run("sleep 0.4; false")
	next := func() Activity {
		t.Helper()
		select {
		case a := <-events:
			return a
		case <-time.After(8 * time.Second):
			t.Fatal("no activity event")
			return Activity{}
		}
	}
	a := next()
	if !a.Running || a.Command != "sleep 0.4; false" || a.ProjectKey != "/work/mono/backend" || a.SessionID != ss.id {
		t.Fatalf("start: %+v", a)
	}
	if got := ss.svc.GetActivity(); len(got) != 1 || !got[0].Running {
		t.Fatalf("GetActivity while running: %+v", got)
	}
	a = next()
	if a.Running || a.LastExitCode != 1 || a.LastCommand != "sleep 0.4; false" || a.LastDurationMs < 300 {
		t.Fatalf("end: %+v", a)
	}
}
