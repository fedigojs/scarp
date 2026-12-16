package updater

import "testing"

// An update used to start the new version on a timer, while the old one could still be open on
// the "Quit Scarp?" question: two instances ran side by side and shared the same state files.

func updateWithHeldQuit(t *testing.T) *installFixture {
	t.Helper()
	// The Windows install steps need no OS tools, so this runs everywhere.
	asset := "scarp-windows-amd64.zip"
	archive := zipFiles(t, map[string]string{"Scarp/scarp.exe": "new build"})
	fr := newFakeRelease(t)
	fr.files[asset] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")
	f := windowsFixture(t, fr)
	quits := 0
	f.svc.quit = func() { quits++ } // held: a command still runs
	if err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt")); err != nil {
		t.Fatal(err)
	}
	if quits != 1 {
		t.Fatalf("update asked to quit %d times, want 1", quits)
	}
	if len(f.relaunch) != 0 {
		t.Fatalf("new version started while the old one is still open: %v", f.relaunch)
	}
	return f
}

func TestUpdateStartsNewVersionOnceWhenQuitIsConfirmed(t *testing.T) {
	f := updateWithHeldQuit(t)
	RelaunchOnShutdown(f.svc)
	RelaunchOnShutdown(f.svc)
	if len(f.relaunch) != 1 || f.relaunch[0] != f.target {
		t.Fatalf("relaunch = %v, want once %s", f.relaunch, f.target)
	}
}

func TestCancelledQuitDropsTheRestart(t *testing.T) {
	f := updateWithHeldQuit(t)
	CancelRelaunch(f.svc)
	RelaunchOnShutdown(f.svc) // an ordinary quit later on
	if len(f.relaunch) != 0 {
		t.Fatalf("a later quit opened Scarp again: %v", f.relaunch)
	}
}
