package remote

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// Password sign-in runs the real askpass round trip: a fake ssh calls $SSH_ASKPASS (this test
// binary, see TestMain) for each prompt, the answer travels over the askpass socket, and the
// fake server accepts only the expected password.

func TestMain(m *testing.M) {
	if AskpassRequested() {
		os.Exit(AskpassMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeAuthSSH: `-O check` succeeds once a master is up; `-M` asks every prompt listed in
// $FAKE_SSH_STATE/prompts ("prompt<TAB>expected answer") through askpass; anything else needs
// the master and then runs the remote command locally. Every call's argv and environment are
// recorded so tests can check the password never shows up there.
const fakeAuthSSH = `#!/bin/sh
st="$FAKE_SSH_STATE"
printf '%s\n' "$@" >> "$st/argv"
env >> "$st/env"
mode=run; op=; errf=; prev=
for a; do
  case "$a" in -M) mode=master ;; -O) mode=ctl ;; esac
  [ "$prev" = -O ] && op=$a
  [ "$prev" = -E ] && errf=$a
  prev=$a
done
for a; do last=$a; done
case $mode in
ctl)
  if [ "$op" = check ]; then [ -f "$st/up" ]; exit $?; fi
  rm -f "$st/up"; exit 0 ;;
master)
  tab=$(printf '\t')
  if [ -f "$st/prompts" ]; then
    exec 3< "$st/prompts"
    while IFS="$tab" read -r p want <&3; do
      if ! ans=$("$SSH_ASKPASS" "$p"); then echo "askpass cancelled" >> "$errf"; exit 255; fi
      printf '%s\n' "$ans" >> "$st/answers"
      if [ "$ans" != "$want" ]; then
        echo "muser@10.0.0.5: Permission denied (publickey,password)." >> "$errf"; exit 255
      fi
    done
  fi
  touch "$st/up"; exit 0 ;;
esac
[ -f "$st/up" ] || { echo "Control socket connect: No such file or directory" >&2; exit 255; }
exec sh -c "$last"
`

type memKeyring struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKeyring) Get(a string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[a]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (k *memKeyring) Set(a, p string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[a] = p
	return nil
}

func (k *memKeyring) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, a)
	return nil
}

type authRig struct {
	s       *Service
	kr      *memKeyring
	state   string
	mu      sync.Mutex
	prompts []AuthPrompt
	// reply answers a prompt shown to the person; nil = fail the test.
	reply func(p AuthPrompt) (answer string, remember, cancelled bool)
}

// shortTempDir is a temp dir for askpass sockets. t.TempDir() puts the test's name in the path,
// which on macOS goes past the 104-byte limit for unix socket paths.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func newAuthRig(t *testing.T, serverPrompts ...string) *authRig {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeAuthSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	state := t.TempDir()
	t.Setenv("FAKE_SSH_STATE", state)
	if len(serverPrompts) > 0 {
		if err := os.WriteFile(filepath.Join(state, "prompts"), []byte(strings.Join(serverPrompts, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg := filepath.Join(home, "ssh_config")
	conf := "Host prod\n    HostName 10.0.0.5\n    User muser\n\nHost inner\n    HostName 10.0.0.9\n    User muser\n    ProxyJump bastion\n"
	if err := os.WriteFile(cfg, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}

	r := &authRig{kr: &memKeyring{m: map[string]string{}}, state: state}
	s := NewService()
	s.ctlDir = shortTempDir(t)
	s.sshConfig = cfg
	s.secrets = r.kr
	s.authEmit = func(name string, payload any) {
		p, ok := payload.(AuthPrompt)
		if name != EventAuthPrompt || !ok {
			return
		}
		r.mu.Lock()
		r.prompts = append(r.prompts, p)
		reply := r.reply
		r.mu.Unlock()
		if reply == nil {
			t.Errorf("unexpected sign-in prompt shown: %+v", p)
			_ = s.AnswerAuthPrompt(p.ID, "", false, true)
			return
		}
		go func() {
			ans, rem, cancel := reply(p)
			_ = s.AnswerAuthPrompt(p.ID, ans, rem, cancel)
		}()
	}
	r.s = s
	return r
}

func (r *authRig) file(name string) string {
	b, _ := os.ReadFile(filepath.Join(r.state, name))
	return string(b)
}

func (r *authRig) answers() []string {
	return strings.Fields(r.file("answers"))
}

func (r *authRig) shown() []AuthPrompt {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]AuthPrompt(nil), r.prompts...)
}

func TestSavedPasswordSignsInWithoutAskingAndNeverLeaks(t *testing.T) {
	r := newAuthRig(t, "muser@10.0.0.5's password: \tS3cret-pw")
	if err := r.s.SetHostAuth("prod", "", AuthPassword, true, "S3cret-pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.ConnectHost("prod"); err != nil {
		t.Fatalf("connect: %v", err)
	}
	// Later calls ride the master connection: no new sign-in.
	if out, _, err := r.s.runSSH(context.Background(), "prod", nil, "echo hi", 5*time.Second); err != nil || strings.TrimSpace(out) != "hi" {
		t.Fatalf("second call: %q %v", out, err)
	}
	if got := r.answers(); len(got) != 1 {
		t.Fatalf("password sent %d times, want once: %v", len(got), got)
	}
	if len(r.shown()) != 0 {
		t.Fatalf("a prompt was shown although the password is saved: %+v", r.shown())
	}
	for _, f := range []string{"argv", "env"} {
		if strings.Contains(r.file(f), "S3cret-pw") {
			t.Fatalf("password leaked into ssh %s", f)
		}
	}
	if !strings.Contains(r.file("argv"), "NumberOfPasswordPrompts=1") {
		t.Fatal("master must allow only one password try")
	}
	if !strings.Contains(r.file("argv"), "PreferredAuthentications=keyboard-interactive,password") {
		t.Fatal("password host should not offer agent keys first")
	}
}

func TestRejectedSavedPasswordIsNotRetriedAndNewOneIsSavedOnSuccess(t *testing.T) {
	r := newAuthRig(t, "muser@10.0.0.5's password: \tnew-pw")
	if err := r.s.SetHostAuth("prod", "", AuthPassword, true, "old-pw"); err != nil {
		t.Fatal(err)
	}
	_, err := r.s.ConnectHost("prod")
	if err == nil || !strings.Contains(err.Error(), "rejected the saved password") {
		t.Fatalf("want rejected-password error, got %v", err)
	}
	if got := r.answers(); len(got) != 1 || got[0] != "old-pw" {
		t.Fatalf("saved password must be tried exactly once, got %v", got)
	}

	// Next connect must ask the person instead of sending the old password again.
	r.reply = func(p AuthPrompt) (string, bool, bool) {
		if p.Kind != "password" || !p.Retry || !p.CanRemember {
			t.Errorf("prompt = %+v, want a retry password prompt that can be saved", p)
		}
		return "new-pw", true, false
	}
	if _, err := r.s.ConnectHost("prod"); err != nil {
		t.Fatalf("connect with new password: %v", err)
	}
	if got := r.answers(); len(got) != 2 || got[1] != "new-pw" {
		t.Fatalf("answers = %v", got)
	}
	if pw, _ := r.kr.Get("prod"); pw != "new-pw" {
		t.Fatalf("keychain = %q, want the new password", pw)
	}
}

func TestTypedPasswordIsNotSavedWhenServerRejectsIt(t *testing.T) {
	r := newAuthRig(t, "muser@10.0.0.5's password: \tright")
	if err := r.s.SetHostAuth("prod", "", AuthPassword, true, ""); err != nil {
		t.Fatal(err)
	}
	r.reply = func(AuthPrompt) (string, bool, bool) { return "typo", true, false }
	if _, err := r.s.ConnectHost("prod"); err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("want permission denied, got %v", err)
	}
	if _, err := r.kr.Get("prod"); err == nil {
		t.Fatal("a password the server rejected was saved in the keychain")
	}
}

func TestCancelledPromptStopsSignIn(t *testing.T) {
	r := newAuthRig(t, "muser@10.0.0.5's password: \tright")
	if err := r.s.SetHostAuth("prod", "", AuthPassword, false, ""); err != nil {
		t.Fatal(err)
	}
	r.reply = func(AuthPrompt) (string, bool, bool) { return "", false, true }
	done := make(chan error, 1)
	go func() { _, err := r.s.ConnectHost("prod"); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, errAuthCancelled) {
			t.Fatalf("err = %v, want cancelled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("connect hung after the prompt was cancelled")
	}
}

func TestTypingTimeDoesNotEatCommandTimeout(t *testing.T) {
	r := newAuthRig(t, "muser@10.0.0.5's password: \tpw")
	if err := r.s.SetHostAuth("prod", "", AuthPassword, false, ""); err != nil {
		t.Fatal(err)
	}
	r.reply = func(AuthPrompt) (string, bool, bool) {
		time.Sleep(700 * time.Millisecond) // a person typing
		return "pw", false, false
	}
	out, _, err := r.s.runSSH(context.Background(), "prod", nil, "echo ok", 500*time.Millisecond)
	if err != nil || strings.TrimSpace(out) != "ok" {
		t.Fatalf("got %q %v; the command timeout must start after sign-in", out, err)
	}
}

func TestOtherPromptsGoToThePersonNotTheSavedPassword(t *testing.T) {
	// A jump host's password and a one-time code must never be answered with the saved
	// password of the target host.
	r := newAuthRig(t,
		"fedigo@bastion's password: \tjump-pw",
		"Verification code: \t123456",
		"(muser@10.0.0.9) Password: \ttarget-pw",
	)
	if err := r.s.SetHostAuth("inner", "", AuthPassword, true, "target-pw"); err != nil {
		t.Fatal(err)
	}
	r.reply = func(p AuthPrompt) (string, bool, bool) {
		if p.Kind != "secret" || p.CanRemember {
			t.Errorf("prompt %q: kind=%s canRemember=%v", p.Prompt, p.Kind, p.CanRemember)
		}
		switch {
		case strings.Contains(p.Prompt, "bastion"):
			return "jump-pw", false, false
		case strings.Contains(p.Prompt, "Verification"):
			return "123456", false, false
		}
		t.Errorf("target password prompt was shown although it is saved: %q", p.Prompt)
		return "", false, true
	}
	if _, err := r.s.ConnectHost("inner"); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if got := len(r.shown()); got != 2 {
		t.Fatalf("shown %d prompts, want 2", got)
	}
}

func TestIsTargetPasswordPrompt(t *testing.T) {
	prod := SSHHost{Alias: "prod", HostName: "192.168.97.117", User: "muser"}
	jumped := SSHHost{Alias: "inner", HostName: "10.0.0.9", User: "muser", ProxyJump: "bastion"}
	cases := []struct {
		host   SSHHost
		prompt string
		want   bool
	}{
		{prod, "muser@192.168.97.117's password: ", true},
		{prod, "(muser@192.168.97.117) Password: ", true},
		{prod, "Password: ", true},
		{prod, "root@192.168.97.117's password: ", false},
		{prod, "fedigo@bastion's password: ", false},
		{prod, "Enter passphrase for key '/Users/x/.ssh/id_ed25519': ", false},
		{prod, "Verification code: ", false},
		{jumped, "Password: ", false},
		{jumped, "muser@10.0.0.9's password: ", true},
	}
	for _, c := range cases {
		if got := isTargetPasswordPrompt(c.prompt, c.host); got != c.want {
			t.Errorf("%s %q = %v, want %v", c.host.Alias, c.prompt, got, c.want)
		}
	}
}

func TestAskpassOnlyAnswersItsOwnToken(t *testing.T) {
	calls := 0
	a, err := startAskpass(shortTempDir(t), func(context.Context, string) (string, bool) {
		calls++
		return "pw", true
	})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := askpassClient(a.path, "not-the-token", []string{"Password:"}, &out); code == 0 || out.Len() != 0 || calls != 0 {
		t.Fatalf("wrong token: code=%d out=%q calls=%d", code, out.String(), calls)
	}
	if code := askpassClient(a.path, a.token, []string{"Password:"}, &out); code != 0 || out.String() != "pw\n" {
		t.Fatalf("right token: code=%d out=%q", code, out.String())
	}
	if st, err := os.Stat(a.path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode: %v %v", st, err)
	}
	a.close()
	if code := askpassClient(a.path, a.token, []string{"Password:"}, &bytes.Buffer{}); code == 0 {
		t.Fatal("askpass still answers after the connection attempt ended")
	}
}

func TestRenameMovesAndDeleteRemovesSavedPassword(t *testing.T) {
	r := newAuthRig(t)
	if err := r.s.SetHostAuth("prod", "", AuthPassword, true, "pw"); err != nil {
		t.Fatal(err)
	}
	if err := r.s.SaveSSHHost(SSHHost{Alias: "prod2", HostName: "10.0.0.5", User: "muser"}, "prod"); err != nil {
		t.Fatal(err)
	}
	if err := r.s.SetHostAuth("prod2", "prod", AuthPassword, true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.kr.Get("prod"); err == nil {
		t.Fatal("old alias still has a saved password")
	}
	if a, _ := r.s.GetHostAuth("prod2"); a.Mode != AuthPassword || !a.HasSavedPassword {
		t.Fatalf("renamed host auth = %+v", a)
	}

	if err := r.s.DeleteSSHHost("prod2"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.kr.Get("prod2"); err == nil {
		t.Fatal("removed host's password is still in the keychain")
	}
	if a, _ := r.s.GetHostAuth("prod2"); a.Mode != AuthKey {
		t.Fatalf("removed host still signs in with %q", a.Mode)
	}

	// Switching back to key sign-in forgets the password.
	if err := r.s.SetHostAuth("inner", "", AuthPassword, true, "pw2"); err != nil {
		t.Fatal(err)
	}
	if err := r.s.SetHostAuth("inner", "", AuthKey, true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.kr.Get("inner"); err == nil {
		t.Fatal("key host kept a saved password")
	}
}
