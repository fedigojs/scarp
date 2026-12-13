//go:build bundle_helpers

package bundle

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed assets/scarp-server-linux-amd64.gz assets/scarp-server-linux-arm64.gz assets/checksums.json
var embeddedHelpers embed.FS

func loadEmbedded(arch, version string) (*Binary, bool, error) {
	manifestRaw, err := embeddedHelpers.ReadFile("assets/checksums.json")
	if err != nil {
		return nil, true, fmt.Errorf("missing embedded helper checksum manifest: %w", err)
	}
	var manifest ChecksumManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, true, fmt.Errorf("invalid embedded helper checksum manifest: %w", err)
	}
	expected := manifest.SHA256["linux/"+arch]
	if expected == "" {
		return nil, true, fmt.Errorf("no compiled-in checksum for linux/%s", arch)
	}
	gz, err := embeddedHelpers.ReadFile("assets/scarp-server-linux-" + arch + ".gz")
	if err != nil {
		return nil, true, fmt.Errorf("missing embedded helper for linux/%s: %w", arch, err)
	}
	data, sha, err := gunzipAndVerify(gz, expected)
	if err != nil {
		return nil, true, err
	}
	ver := manifest.Version
	if ver == "" {
		ver = version
	}
	return &Binary{
		Arch:    arch,
		Version: ver,
		SHA256:  sha,
		Data:    data,
	}, true, nil
}
