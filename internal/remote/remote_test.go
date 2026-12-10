package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHConfigParseSaveAndDeletePreservesOtherBlocks(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	initial := `# Global defaults
Host *
    AddKeysToAgent yes
    UseKeychain yes

# Existing server
Host ksu-prod
    HostName 10.0.0.10
    User deploy
    Port 2222
    IdentityFile ~/.ssh/id_ed25519
    ForwardAgent yes
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	svc.sshConfig = cfgPath

	hosts, err := svc.ListSSHHosts()
	if err != nil {
		t.Fatalf("ListSSHHosts failed: %v", err)
	}
	if len(hosts) != 1 || hosts[0].Alias != "ksu-prod" || hosts[0].Port != 2222 || !hosts[0].ForwardAgent {
		t.Fatalf("unexpected parsed hosts: %+v", hosts)
	}

	// Add a second host
	err = svc.SaveSSHHost(SSHHost{
		Alias:     "fem-stage",
		HostName:  "192.168.1.50",
		User:      "ubuntu",
		Port:      22,
		ProxyJump: "ksu-prod",
	}, "")
	if err != nil {
		t.Fatalf("SaveSSHHost add failed: %v", err)
	}

	hosts, _ = svc.ListSSHHosts()
	if len(hosts) != 2 || hosts[1].Alias != "fem-stage" || hosts[1].ProxyJump != "ksu-prod" {
		t.Fatalf("expected 2 hosts after add, got %+v", hosts)
	}

	// Edit existing host
	err = svc.SaveSSHHost(SSHHost{
		Alias:    "ksu-prod",
		HostName: "10.0.0.11",
		User:     "root",
		Port:     22,
	}, "ksu-prod")
	if err != nil {
		t.Fatalf("SaveSSHHost edit failed: %v", err)
	}

	raw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "Host *") || !strings.Contains(string(raw), "10.0.0.11") {
		t.Fatalf("Host * or updated HostName missing:\n%s", string(raw))
	}

	// Delete second host
	if err := svc.DeleteSSHHost("fem-stage"); err != nil {
		t.Fatalf("DeleteSSHHost failed: %v", err)
	}
	hosts, _ = svc.ListSSHHosts()
	if len(hosts) != 1 || hosts[0].Alias != "ksu-prod" {
		t.Fatalf("expected 1 host after delete, got %+v", hosts)
	}
}

func TestParseRemoteDirAndDockerParsers(t *testing.T) {
	dirOut := "__DIR__\t/srv/app\nF\t128\tdocker-compose.yml\nD\t0\tnginx\nF\t42\t.env\n"
	listing := parseRemoteDirListing("prod", "~", dirOut)
	if listing.Path != "/srv/app" || len(listing.Entries) != 3 {
		t.Fatalf("unexpected listing: %+v", listing)
	}
	if !listing.Entries[0].IsDir || listing.Entries[0].Name != "nginx" {
		t.Fatalf("expected dir first, got %+v", listing.Entries[0])
	}

	psOut := "1234567890abcdef\tfem-api\tpython:3.12\trunning\tUp 3 hours\t0.0.0.0:8000->8000/tcp\tfem\tapi\t3 hours ago\n" +
		"fedcba0987654321\tredis-standalone\tredis:7\texited\tExited (0)\t\t\t\t2 days ago\n"
	containers := parseDockerPS(psOut)
	if len(containers) != 2 || containers[0].ComposeProject != "fem" || containers[0].State != "running" {
		t.Fatalf("unexpected containers: %+v", containers)
	}

	inspectRaw := `[{"Id":"1234567890abcdef999","Name":"/fem-api","RestartCount":1,"State":{"Status":"running","StartedAt":"2026-12-10T10:00:00Z"},"Config":{"Image":"python:3.12","Cmd":["uvicorn","app:app"],"Env":["ENV=prod"]},"HostConfig":{"RestartPolicy":{"Name":"unless-stopped"}},"Mounts":[{"Type":"bind","Source":"/srv/data","Destination":"/data","RW":true}],"NetworkSettings":{"Ports":{"8000/tcp":[{"HostIp":"0.0.0.0","HostPort":"8000"}]},"Networks":{"fem_net":{"IPAddress":"172.18.0.2"}}}}]`
	insp, err := parseInspectJSON([]byte(inspectRaw))
	if err != nil {
		t.Fatalf("parseInspectJSON failed: %v", err)
	}
	if insp.Name != "fem-api" || len(insp.Ports) != 1 || len(insp.Mounts) != 1 || len(insp.Networks) != 1 {
		t.Fatalf("unexpected inspect: %+v", insp)
	}
}

func TestRemoteProjectSearchQuickOpenAndGitParsers(t *testing.T) {
	qo := parseQuickOpenRemote("prod", "/srv/app", "./main.go\nsrc/api/handler.py\n")
	if len(qo) != 2 || qo[0].Path != "ssh://prod/srv/app/main.go" || qo[1].RelPath != "src/api/handler.py" {
		t.Fatalf("unexpected quick open: %+v", qo)
	}

	searchOut := "./src/app.py:14:5:def create_order(payload):\n./README.md:3:create_order example\n"
	sr := parseRemoteSearchOutput("prod", "/srv/app", "create_order", false, searchOut, 100)
	if sr.TotalMatches != 2 || len(sr.Files) != 2 || sr.Files[0].Path != "ssh://prod/srv/app/src/app.py" {
		t.Fatalf("unexpected search response: %+v", sr)
	}

	gitOut := "# branch.oid abc1234\n# branch.head main\n# branch.upstream origin/main\n# branch.ab +2 -1\n1 M. N... 100644 100644 100644 aaa bbb src/app.py\n? notes.txt\n"
	st := parseRemoteGitStatus("/srv/app", gitOut)
	if !st.IsRepo || st.Branch != "main" || st.Ahead != 2 || st.Behind != 1 || len(st.Changes) != 2 {
		t.Fatalf("unexpected remote git status: %+v", st)
	}
	if st.Changes[0].Staged != "full" || !st.Changes[1].Untracked {
		t.Fatalf("unexpected changes flags: %+v", st.Changes)
	}
}

func TestRemoteStatePersistence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	svc := NewService()

	st, err := svc.RememberRemoteFolder("prod", "/srv/app")
	if err != nil {
		t.Fatalf("RememberRemoteFolder failed: %v", err)
	}
	if len(st.RecentByHost["prod"]) != 1 || st.RecentByHost["prod"][0] != "/srv/app" {
		t.Fatalf("unexpected recent folders: %+v", st.RecentByHost)
	}

	st, _ = svc.RememberRemoteFolder("prod", "/var/www/site")
	if len(st.RecentByHost["prod"]) != 2 || st.RecentByHost["prod"][0] != "/var/www/site" {
		t.Fatalf("expected newest folder first: %+v", st.RecentByHost)
	}

	if err := svc.SaveOpenRemoteProjects([]SavedRemoteProject{{Host: "prod", Root: "/var/www/site", Name: "site"}}); err != nil {
		t.Fatalf("SaveOpenRemoteProjects failed: %v", err)
	}

	loaded, err := svc.GetRemoteState()
	if err != nil {
		t.Fatalf("GetRemoteState failed: %v", err)
	}
	if len(loaded.OpenProjects) != 1 || loaded.OpenProjects[0].Root != "/var/www/site" {
		t.Fatalf("unexpected saved open projects: %+v", loaded.OpenProjects)
	}

	st, _ = svc.RemoveRememberedRemoteFolder("prod", "/srv/app")
	if len(st.RecentByHost["prod"]) != 1 || st.RecentByHost["prod"][0] != "/var/www/site" {
		t.Fatalf("expected /srv/app removed: %+v", st.RecentByHost)
	}
}
