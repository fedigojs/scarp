package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"syscall"

	"scarp/internal/remotehelper/server"
)

// Version is set at build time via -ldflags="-X main.Version=...".
var Version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print scarp-server version and exit")
	selfCheck := flag.Bool("self-check", false, "print SHA-256 of the running executable and exit")
	stdio := flag.Bool("stdio", false, "serve JSON-RPC 2.0 over stdin/stdout")
	flag.Parse()

	if *showVersion {
		fmt.Println(Version)
		return
	}
	if *selfCheck {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "self-check failed: %v\n", err)
			os.Exit(1)
		}
		sum, err := sha256File(exe)
		if err != nil {
			fmt.Fprintf(os.Stderr, "self-check failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(sum)
		return
	}
	if !*stdio {
		fmt.Fprintln(os.Stderr, "Usage: scarp-server [--version | --self-check | --stdio]")
		os.Exit(2)
	}

	// Default soft memory limit of 256 MiB (overridable via initialize limits).
	debug.SetMemoryLimit(256 << 20)

	home, _ := os.UserHomeDir()
	baseDir := ""
	cacheDir := ""
	if home != "" {
		baseDir = filepath.Join(home, ".scarp-server")
		cacheDir = filepath.Join(baseDir, "cache")
		_ = os.MkdirAll(baseDir, 0o700)
		_ = os.MkdirAll(cacheDir, 0o700)
		setupLogFile(filepath.Join(baseDir, "logs", "helper.log"))
	}

	releaseLock := acquireVersionLock(baseDir, Version)
	defer releaseLock()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(server.Options{
		Version:  Version,
		CacheDir: cacheDir,
	})
	if err := srv.Serve(ctx, os.Stdin, os.Stdout); err != nil {
		log.Printf("scarp-server stopped with error: %v", err)
		os.Exit(1)
	}
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// setupLogFile rotates helper.log at 1 MiB (max 2 files = 2 MiB) and tees logs to stderr.
func setupLogFile(logPath string) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return
	}
	if st, err := os.Stat(logPath); err == nil && st.Size() > (1<<20) {
		_ = os.Rename(logPath, logPath+".1")
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
}

// acquireVersionLock creates a PID lock file inside ~/.scarp-server/<version>/running.lock
// so cleanup skips versions currently used by another active connection.
func acquireVersionLock(baseDir, ver string) func() {
	if baseDir == "" || ver == "" {
		return func() {}
	}
	lockPath := filepath.Join(baseDir, ver, "running.lock")
	_ = os.MkdirAll(filepath.Dir(lockPath), 0o700)
	_ = os.WriteFile(lockPath, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
	return func() {
		_ = os.Remove(lockPath)
	}
}
