package terminal

import (
	"slices"
	"testing"
)

// Run Configurations used to start every shell as `<shell> -lc <command>`, which PowerShell,
// cmd and WSL reject.
func TestShellArgsPerShell(t *testing.T) {
	cases := []struct {
		shell, command string
		want           []string
	}{
		{"/bin/zsh", "", []string{"-l"}},
		{"/bin/zsh", "npm run dev", []string{"-lc", "npm run dev"}},
		{`C:\Program Files\Git\bin\bash.exe`, "make", []string{"-lc", "make"}},
		{`C:\Program Files\PowerShell\7\pwsh.exe`, "", []string{"-NoLogo"}},
		{`C:\Windows\System32\WindowsPowerShell\v1.0\PowerShell.EXE`, "npm test", []string{"-NoLogo", "-Command", "npm test"}},
		{`C:\Windows\System32\cmd.exe`, "", nil},
		{`C:\Windows\System32\cmd.exe`, `echo "a b"`, []string{"/S", "/C", `echo "a b"`}},
		{`C:\Windows\System32\wsl.exe`, "", nil},
		{`C:\Windows\System32\wsl.exe`, "make", []string{"-e", "sh", "-lc", "make"}},
	}
	for _, c := range cases {
		if got := shellArgs(c.shell, c.command); !slices.Equal(got, c.want) {
			t.Errorf("shellArgs(%q, %q) = %q, want %q", c.shell, c.command, got, c.want)
		}
	}
}

// cmd.exe must get the command exactly as written: Go's argument escaping (\" for quotes)
// means nothing to cmd and breaks commands with quoted paths.
func TestRawCmdLineKeepsCommandUnchanged(t *testing.T) {
	got := rawCmdLine(`C:\Windows\System32\cmd.exe`, `"C:\tools\run.bat" --name "a b" & exit 3`)
	want := `"C:\Windows\System32\cmd.exe" /S /C ""C:\tools\run.bat" --name "a b" & exit 3"`
	if got != want {
		t.Fatalf("rawCmdLine = %s\nwant          %s", got, want)
	}
}
