package remote

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// SSH asks for passwords, passphrases, one-time codes and host key confirmations through an
// "askpass" program when it has no terminal. Scarp points SSH_ASKPASS at its own executable:
// started that way, Scarp only forwards ssh's prompt over a unix socket to the running app and
// prints the answer. The password never appears in ssh's arguments, its environment or on
// disk; the socket sits in Scarp's 0700 control directory and only accepts the random token
// handed to this one connection attempt.

const (
	askpassSockEnv  = "SCARP_ASKPASS_SOCK"  //nolint:gosec // env var name, not a credential
	askpassTokenEnv = "SCARP_ASKPASS_TOKEN" //nolint:gosec // env var name, not a credential

	// askpassAnswerTimeout is how long a prompt waits for the person before the sign-in is
	// given up.
	askpassAnswerTimeout = 2 * time.Minute
)

type askpassRequest struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
}

type askpassResponse struct {
	OK     bool   `json:"ok"`
	Answer string `json:"answer,omitempty"`
}

// AskpassRequested reports whether this process was started by ssh as Scarp's askpass helper.
func AskpassRequested() bool { return os.Getenv(askpassSockEnv) != "" }

// AskpassMain runs the askpass helper: it sends ssh's prompt (args[0]) to the running Scarp
// and prints the answer for ssh. A non-zero exit code tells ssh the prompt was cancelled.
func AskpassMain(args []string) int {
	return askpassClient(os.Getenv(askpassSockEnv), os.Getenv(askpassTokenEnv), args, os.Stdout)
}

func askpassClient(sock, token string, args []string, out io.Writer) int {
	prompt := ""
	if len(args) > 0 {
		prompt = args[0]
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second) //nolint:gosec // local socket Scarp handed to ssh
	if err != nil {
		fmt.Fprintln(os.Stderr, "scarp askpass:", err)
		return 1
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(askpassAnswerTimeout + 30*time.Second))
	if err := json.NewEncoder(conn).Encode(askpassRequest{Token: token, Prompt: prompt}); err != nil {
		return 1
	}
	var resp askpassResponse
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil || !resp.OK {
		return 1
	}
	if _, err := fmt.Fprintln(out, resp.Answer); err != nil {
		return 1
	}
	return 0
}

// askpassServer answers the prompts of one ssh connection attempt.
type askpassServer struct {
	ln     net.Listener
	path   string
	token  string
	exe    string
	answer func(ctx context.Context, prompt string) (string, bool)
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

// startAskpass listens on a fresh socket in dir. answer is called once per ssh prompt; it
// returns false when the prompt was cancelled.
func startAskpass(dir string, answer func(ctx context.Context, prompt string) (string, bool)) (*askpassServer, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Short name: unix socket paths are limited to 104 bytes on macOS.
	p := filepath.Join(dir, "ap-"+randomHex(6))
	ln, err := net.Listen("unix", p)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(p, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &askpassServer{
		ln: ln, path: p, token: randomHex(32), exe: exe,
		answer: answer, ctx: ctx, cancel: cancel,
	}
	a.wg.Add(1)
	go a.loop()
	return a, nil
}

// env is what ssh needs to use this server. SSH_ASKPASS_REQUIRE=force (OpenSSH 8.4+) makes ssh
// use askpass even without a display.
func (a *askpassServer) env() []string {
	return []string{
		"SSH_ASKPASS=" + a.exe,
		"SSH_ASKPASS_REQUIRE=force",
		askpassSockEnv + "=" + a.path,
		askpassTokenEnv + "=" + a.token,
	}
}

func (a *askpassServer) loop() {
	defer a.wg.Done()
	for {
		c, err := a.ln.Accept()
		if err != nil {
			return
		}
		a.wg.Add(1)
		go a.handle(c)
	}
}

func (a *askpassServer) handle(c net.Conn) {
	defer a.wg.Done()
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req askpassRequest
	if err := json.NewDecoder(io.LimitReader(c, 64<<10)).Decode(&req); err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	resp := askpassResponse{}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(a.token)) == 1 {
		resp.Answer, resp.OK = a.answer(a.ctx, req.Prompt)
	}
	_ = json.NewEncoder(c).Encode(resp)
}

// close stops listening, cancels prompts still waiting for the person and removes the socket.
func (a *askpassServer) close() {
	a.cancel()
	_ = a.ln.Close()
	a.wg.Wait()
	_ = os.Remove(a.path)
}
