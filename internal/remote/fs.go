package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxRemoteFileBytes = 2 << 20 // 2 MiB editor cap

// RemoteFileEntry describes a single entry in a remote directory listing.
type RemoteFileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
}

// RemoteDirListing is the resolved remote path and its sorted entries.
type RemoteDirListing struct {
	Host    string            `json:"host"`
	Path    string            `json:"path"`
	Entries []RemoteFileEntry `json:"entries"`
}

// RemoteFileContent holds a file fetched from a remote SSH host.
type RemoteFileContent struct {
	Host     string `json:"host"`
	Path     string `json:"path"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	IsBinary bool   `json:"isBinary"`
	Size     int64  `json:"size"`
}

// ListRemoteDir lists files in dirPath on the SSH host (directories first, then files).
// Always runs inside POSIX `sh -c` (safe even when the remote user's login shell is zsh/fish)
// and uses `stat` instead of `wc -c` so large dumps/archives never block directory listing.
func (s *Service) ListRemoteDir(alias string, dirPath string) (*RemoteDirListing, error) {
	target := strings.TrimSpace(dirPath)
	if target == "" {
		target = "~"
	}

	var body string
	if target == "~" || strings.HasPrefix(target, "~/") {
		sub := strings.TrimPrefix(strings.TrimPrefix(target, "~"), "/")
		body = fmt.Sprintf(`D="$HOME"
if [ -n %s ]; then D="$HOME/%s"; fi
cd -- "$D" 2>/dev/null || { echo "ERR:cannot open directory" >&2; exit 1; }
printf '__DIR__\t%%s\n' "$PWD"
for f in .* *; do
  [ "$f" = "." ] || [ "$f" = ".." ] && continue
  [ -e "$f" ] || [ -L "$f" ] || continue
  if [ -d "$f" ]; then
    printf 'D\t0\t%%s\n' "$f"
  else
    sz=$(stat -c %%s "$f" 2>/dev/null || stat -f %%z "$f" 2>/dev/null || echo 0)
    printf 'F\t%%s\t%%s\n' "${sz:-0}" "$f"
  fi
done`, shellQuote(sub), strings.ReplaceAll(sub, `"`, `\"`))
	} else {
		body = fmt.Sprintf(`cd -- %s 2>/dev/null || { echo "ERR:cannot open directory" >&2; exit 1; }
printf '__DIR__\t%%s\n' "$PWD"
for f in .* *; do
  [ "$f" = "." ] || [ "$f" = ".." ] && continue
  [ -e "$f" ] || [ -L "$f" ] || continue
  if [ -d "$f" ]; then
    printf 'D\t0\t%%s\n' "$f"
  else
    sz=$(stat -c %%s "$f" 2>/dev/null || stat -f %%z "$f" 2>/dev/null || echo 0)
    printf 'F\t%%s\t%%s\n' "${sz:-0}" "$f"
  fi
done`, shellQuote(target))
	}

	script := "sh -c " + shellQuote(body)
	out, _, err := s.runSSH(context.Background(), alias, nil, script, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return parseRemoteDirListing(alias, target, out), nil
}

func parseRemoteDirListing(alias, fallbackPath, out string) *RemoteDirListing {
	resolved := fallbackPath
	entries := make([]RemoteFileEntry, 0, 32)

	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "__DIR__\t") {
			resolved = strings.TrimSpace(strings.TrimPrefix(line, "__DIR__\t"))
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		kind, sizeStr, name := parts[0], parts[1], parts[2]
		if name == "" || name == "." || name == ".." {
			continue
		}
		sz, _ := strconv.ParseInt(strings.TrimSpace(sizeStr), 10, 64)
		full := path.Join(resolved, name)
		entries = append(entries, RemoteFileEntry{
			Name:  name,
			Path:  full,
			IsDir: kind == "D",
			Size:  sz,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return &RemoteDirListing{
		Host:    alias,
		Path:    resolved,
		Entries: entries,
	}
}

// ReadRemoteFile reads a remote text file over SSH (up to 2 MiB, detects binary files safely).
func (s *Service) ReadRemoteFile(alias string, remotePath string) (*RemoteFileContent, error) {
	if strings.TrimSpace(remotePath) == "" {
		return nil, errors.New("remote file path is required")
	}
	// Check size first using stat so we never pull a 1GB log into memory!
	body := fmt.Sprintf(
		`p=%s; [ -f "$p" ] || { echo "not a regular file" >&2; exit 1; }; sz=$(stat -c %%s "$p" 2>/dev/null || stat -f %%z "$p" 2>/dev/null || wc -c < "$p" | tr -d ' '); if [ "${sz:-0}" -gt %d ]; then echo "file exceeds 2 MiB edit limit ($sz bytes)" >&2; exit 1; fi; cat -- "$p"`,
		shellQuote(remotePath),
		maxRemoteFileBytes,
	)
	cmd := "sh -c " + shellQuote(body)
	out, _, err := s.runSSH(context.Background(), alias, nil, cmd, 20*time.Second)
	if err != nil {
		return nil, err
	}
	raw := []byte(out)
	isBin := bytes.IndexByte(raw, 0) != -1
	content := out
	if isBin {
		content = ""
	}
	return &RemoteFileContent{
		Host:     alias,
		Path:     remotePath,
		Name:     path.Base(remotePath),
		Content:  content,
		IsBinary: isBin,
		Size:     int64(len(raw)),
	}, nil
}

// WriteRemoteFile writes content to remotePath via SSH stdin (content never touches argv/shell).
func (s *Service) WriteRemoteFile(alias string, remotePath string, content string) (*RemoteFileContent, error) {
	if strings.TrimSpace(remotePath) == "" {
		return nil, errors.New("remote file path is required")
	}
	raw := []byte(content)
	if len(raw) > maxRemoteFileBytes {
		return nil, fmt.Errorf("file exceeds 2 MiB edit limit (%d bytes)", len(raw))
	}
	cmd := "sh -c " + shellQuote(atomicWriteScript(remotePath, len(raw)))
	if _, _, err := s.runSSH(context.Background(), alias, raw, cmd, 20*time.Second); err != nil {
		return nil, err
	}
	return &RemoteFileContent{
		Host:     alias,
		Path:     remotePath,
		Name:     path.Base(remotePath),
		Content:  content,
		IsBinary: false,
		Size:     int64(len(raw)),
	}, nil
}

// atomicWriteScript saves stdin to path without ever leaving a half-written file: the data goes
// to a temporary file next to it, its size is checked against size, and only then is it renamed
// over path (keeping the old file's permissions). A dropped connection leaves the old file as it
// was. A symlink is followed, so the link itself stays a link.
func atomicWriteScript(remotePath string, size int) string {
	return fmt.Sprintf(`p=%s
if [ -L "$p" ]; then t=$(readlink -f -- "$p" 2>/dev/null) && [ -n "$t" ] && p=$t; fi
[ -d "$p" ] && { echo "is a directory" >&2; exit 1; }
d=$(dirname -- "$p")
tmp=$(mktemp "$d/.scarp-save.XXXXXX") || exit 1
trap 'rm -f -- "$tmp"' EXIT HUP INT TERM
cat > "$tmp" || exit 1
n=$(wc -c < "$tmp" | tr -d ' ')
[ "$n" = %d ] || { echo "upload interrupted: the file was not changed" >&2; exit 1; }
if [ -e "$p" ]; then
  m=$(stat -c %%a -- "$p" 2>/dev/null || stat -f %%Lp -- "$p" 2>/dev/null) && chmod "$m" "$tmp"
else
  chmod "$(printf '%%o' $((0666 & ~0$(umask))))" "$tmp"
fi
mv -f -- "$tmp" "$p"`, shellQuote(remotePath), size)
}

// CreateRemoteEntry creates a new empty file or directory on the SSH host.
func (s *Service) CreateRemoteEntry(alias string, remotePath string, isDir bool) error {
	if strings.TrimSpace(remotePath) == "" {
		return errors.New("path is required")
	}
	var cmd string
	if isDir {
		cmd = fmt.Sprintf(`mkdir -p -- %s`, shellQuote(remotePath))
	} else {
		cmd = fmt.Sprintf(`mkdir -p -- "$(dirname -- %s)" && : >> %s`, shellQuote(remotePath), shellQuote(remotePath))
	}
	_, _, err := s.runSSH(context.Background(), alias, nil, cmd, 15*time.Second)
	return err
}

// RenameRemoteEntry renames or moves a remote file/directory.
func (s *Service) RenameRemoteEntry(alias string, oldPath string, newPath string) error {
	if strings.TrimSpace(oldPath) == "" || strings.TrimSpace(newPath) == "" {
		return errors.New("oldPath and newPath are required")
	}
	cmd := fmt.Sprintf(`mv -- %s %s`, shellQuote(oldPath), shellQuote(newPath))
	_, _, err := s.runSSH(context.Background(), alias, nil, cmd, 15*time.Second)
	return err
}

// DeleteRemoteEntry removes a remote file or directory.
func (s *Service) DeleteRemoteEntry(alias string, remotePath string) error {
	clean := path.Clean(strings.TrimSpace(remotePath))
	if clean == "" || clean == "/" || clean == "." || clean == ".." {
		return errors.New("refusing to delete root or empty path")
	}
	cmd := fmt.Sprintf(`rm -rf -- %s`, shellQuote(clean))
	_, _, err := s.runSSH(context.Background(), alias, nil, cmd, 15*time.Second)
	return err
}
