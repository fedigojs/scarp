package profiler

import (
	"os"
	"path/filepath"
	"testing"

	"scarp/internal/tools"
)

func TestProfilePythonCPUAndMemory(t *testing.T) {
	if tools.FindBinary("python3") == "" {
		t.Skip("python3 not installed")
	}
	tmp := t.TempDir()
	pyFile := filepath.Join(tmp, "work.py")
	code := `
def hot_loop(n):
    data = [i * i for i in range(n)]
    return sum(data)

if __name__ == "__main__":
    hot_loop(80000)
`
	if err := os.WriteFile(pyFile, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	cpuRep, err := svc.RunProfile(ProfileRequest{
		WorkspaceRoot: tmp,
		FilePath:      pyFile,
		Language:      "python",
		Mode:          "cpu",
	})
	if err != nil {
		t.Fatalf("Python CPU profile failed: %v", err)
	}
	if len(cpuRep.Hotspots) == 0 || cpuRep.TotalValue <= 0 {
		t.Fatalf("expected CPU hotspots, got %+v", cpuRep)
	}

	memRep, err := svc.RunProfile(ProfileRequest{
		WorkspaceRoot: tmp,
		FilePath:      pyFile,
		Language:      "python",
		Mode:          "memory",
	})
	if err != nil {
		t.Fatalf("Python Memory profile failed: %v", err)
	}
	if len(memRep.Hotspots) == 0 || memRep.TotalValue <= 0 {
		t.Fatalf("expected Memory hotspots, got %+v", memRep)
	}
}

func TestProfileTypeScriptCPUAndMemory(t *testing.T) {
	if tools.FindBinary("node") == "" {
		t.Skip("node not installed")
	}
	tmp := t.TempDir()
	tsFile := filepath.Join(tmp, "bench.ts")
	code := `
function burn(n: number): number {
  const arr: number[] = [];
  let sum = 0;
  for (let i = 0; i < n; i++) {
    arr.push(i * 3);
    sum += i % 7;
  }
  return sum + arr.length;
}
console.log(burn(250000));
`
	if err := os.WriteFile(tsFile, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	cpuRep, err := svc.RunProfile(ProfileRequest{
		WorkspaceRoot: tmp,
		FilePath:      tsFile,
		Language:      "typescript",
		Mode:          "cpu",
	})
	if err != nil {
		t.Fatalf("TS CPU profile failed: %v", err)
	}
	if len(cpuRep.Hotspots) == 0 {
		t.Fatalf("expected TS CPU hotspots, got %+v", cpuRep)
	}

	memRep, err := svc.RunProfile(ProfileRequest{
		WorkspaceRoot: tmp,
		FilePath:      tsFile,
		Language:      "typescript",
		Mode:          "memory",
	})
	if err != nil {
		t.Fatalf("TS Memory profile failed: %v", err)
	}
	if len(memRep.Hotspots) == 0 || memRep.TotalValue <= 0 {
		t.Fatalf("expected TS Memory hotspots, got %+v", memRep)
	}
}

func TestProfileGoMemory(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/profdemo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(tmp, "alloc_test.go")
	code := `package profdemo
import "testing"
func makeBuf(n int) []byte { return make([]byte, n) }
func TestAlloc(t *testing.T) {
	var total int
	for i := 0; i < 200; i++ {
		total += len(makeBuf(4096))
	}
	if total == 0 { t.Fatal("empty") }
}
`
	if err := os.WriteFile(testFile, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	rep, err := svc.RunProfile(ProfileRequest{
		WorkspaceRoot: tmp,
		FilePath:      testFile,
		Language:      "go",
		Mode:          "memory",
	})
	if err != nil {
		t.Fatalf("Go memory profile failed: %v", err)
	}
	if len(rep.Hotspots) == 0 || rep.TotalValue <= 0 {
		t.Fatalf("expected Go pprof memory hotspots, got %+v", rep)
	}
}
