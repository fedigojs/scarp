//go:build windows

package defaultapp

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Registration writes real values Explorer reads: the open command must survive a path with
// spaces, and writing twice (every start) must leave the same values, not fail.
func TestWindowsRegistrationWritesOpenCommand(t *testing.T) {
	prefix := fmt.Sprintf(`Software\ScarpTest%d\`, os.Getpid())
	t.Cleanup(func() { deleteTree(registry.CURRENT_USER, prefix[:len(prefix)-1]) })
	exe := `C:\Users\First Last\AppData\Local\Programs\Scarp\scarp.exe`
	values := windowsRegistration(exe)
	for i := 0; i < 2; i++ {
		if err := writeRegistration(prefix, values); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, prefix+`Software\Classes\Scarp.File\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	got, _, err := k.GetStringValue("")
	if err != nil {
		t.Fatal(err)
	}
	if want := `"` + exe + `" "%1"`; got != want {
		t.Fatalf("command = %s, want %s", got, want)
	}
}

func deleteTree(root registry.Key, path string) {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		_ = k.Close()
		for _, n := range names {
			deleteTree(root, path+`\`+n)
		}
	}
	_ = registry.DeleteKey(root, path)
}
