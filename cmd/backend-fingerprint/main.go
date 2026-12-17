// Command backend-fingerprint prints the backend fingerprint of the git checkout it runs in. The
// release workflow stamps it into the binary (updater.BackendFingerprint) and publishes it in
// frontend.json, so a running Scarp can tell whether a newer release changed only its frontend.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"scarp/internal/buildfp"
)

func main() {
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "git ls-files:", err)
		os.Exit(1)
	}
	var files []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if s := strings.TrimSpace(string(f)); s != "" {
			files = append(files, s)
		}
	}
	fp, err := buildfp.Compute(".", files)
	if err != nil {
		fmt.Fprintln(os.Stderr, "backend fingerprint:", err)
		os.Exit(1)
	}
	fmt.Println(fp)
}
