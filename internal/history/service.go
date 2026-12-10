package history

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"scarp/internal/workspace"
)

const maxSnapshotsPerFile = 100

// SnapshotEntry describes a saved Local History revision of a file.
type SnapshotEntry struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"` // unix ms
	RelTime   string `json:"relTime"`
	TimeLabel string `json:"timeLabel"`
	Size      int    `json:"size"`
	Label     string `json:"label"`
	Hash      string `json:"hash"`
}

// SnapshotDiff compares a historical snapshot against the current file on disk.
type SnapshotDiff struct {
	RelPath         string `json:"relPath"`
	Language        string `json:"language"`
	SnapshotID      string `json:"snapshotId"`
	SnapshotLabel   string `json:"snapshotLabel"`
	SnapshotContent string `json:"snapshotContent"`
	CurrentContent  string `json:"currentContent"`
}

type snapshotMeta struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Size      int    `json:"size"`
	Label     string `json:"label"`
	Hash      string `json:"hash"`
}

// Service persists JetBrains-style Local History snapshots on every file save.
type Service struct {
	mu      sync.Mutex
	baseDir string
}

// NewService creates a LocalHistory Service stored under the user config directory.
func NewService() *Service {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return &Service{
		baseDir: filepath.Join(dir, "scarp", "local-history"),
	}
}

func newServiceWithDir(dir string) *Service {
	return &Service{baseDir: dir}
}

// PutLabel records a named Local History checkpoint for relPath (like PyCharm's "Put Label..."),
// even if the file content matches the previous snapshot.
func (s *Service) PutLabel(workspaceRoot string, relPath string, label string) error {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(relPath) == "" {
		return errors.New("workspace or path is empty")
	}
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = "Checkpoint"
	}
	absPath := filepath.Join(workspaceRoot, filepath.FromSlash(relPath))
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	return s.recordSnapshotInternal(workspaceRoot, relPath, string(data), "★ "+cleanLabel, true)
}

// RecordSnapshot saves a deduplicated snapshot of content for (workspaceRoot, relPath).
func (s *Service) RecordSnapshot(workspaceRoot string, relPath string, content string, label string) error {
	return s.recordSnapshotInternal(workspaceRoot, relPath, content, label, false)
}

func (s *Service) recordSnapshotInternal(workspaceRoot string, relPath string, content string, label string, force bool) error {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(relPath) == "" {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	bucket := s.bucketDir(workspaceRoot, relPath)
	if err := os.MkdirAll(bucket, 0o755); err != nil {
		return err
	}

	sum := sha256.Sum256([]byte(content))
	contentHash := hex.EncodeToString(sum[:8])

	existing := s.readMetaLocked(bucket)
	if !force && len(existing) > 0 && existing[0].Hash == contentHash {
		// Content unchanged since latest snapshot; skip duplicate.
		return nil
	}

	now := time.Now()
	id := fmt.Sprintf("%d-%s", now.UnixMilli(), contentHash[:6])
	if strings.TrimSpace(label) == "" {
		label = "Saved"
	}

	meta := snapshotMeta{
		ID:        id,
		Timestamp: now.UnixMilli(),
		Size:      len(content),
		Label:     label,
		Hash:      contentHash,
	}

	if err := os.WriteFile(filepath.Join(bucket, id+".blob"), []byte(content), 0o644); err != nil {
		return err
	}
	rawMeta, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(bucket, id+".json"), rawMeta, 0o644); err != nil {
		return err
	}

	// Prune old snapshots beyond maxSnapshotsPerFile.
	existing = append([]snapshotMeta{meta}, existing...)
	if len(existing) > maxSnapshotsPerFile {
		for _, old := range existing[maxSnapshotsPerFile:] {
			_ = os.Remove(filepath.Join(bucket, old.ID+".blob"))
			_ = os.Remove(filepath.Join(bucket, old.ID+".json"))
		}
	}

	return nil
}

// ListSnapshots returns saved Local History entries for relPath (newest first).
func (s *Service) ListSnapshots(workspaceRoot string, relPath string) ([]SnapshotEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	bucket := s.bucketDir(workspaceRoot, relPath)
	metas := s.readMetaLocked(bucket)

	entries := make([]SnapshotEntry, 0, len(metas))
	for _, m := range metas {
		t := time.UnixMilli(m.Timestamp)
		entries = append(entries, SnapshotEntry{
			ID:        m.ID,
			Timestamp: m.Timestamp,
			RelTime:   relDuration(time.Since(t)),
			TimeLabel: t.Format("15:04:05 · Jan 02"),
			Size:      m.Size,
			Label:     m.Label,
			Hash:      m.Hash,
		})
	}
	return entries, nil
}

// GetSnapshotDiff returns the historical snapshot content alongside the current file on disk.
func (s *Service) GetSnapshotDiff(workspaceRoot string, relPath string, snapshotID string) (*SnapshotDiff, error) {
	s.mu.Lock()
	bucket := s.bucketDir(workspaceRoot, relPath)
	blobBytes, err := os.ReadFile(filepath.Join(bucket, snapshotID+".blob"))
	metaBytes, _ := os.ReadFile(filepath.Join(bucket, snapshotID+".json"))
	s.mu.Unlock()

	if err != nil {
		return nil, fmt.Errorf("snapshot not found: %w", err)
	}

	label := snapshotID
	var m snapshotMeta
	if json.Unmarshal(metaBytes, &m) == nil && m.Timestamp > 0 {
		label = fmt.Sprintf("%s (%s)", m.Label, time.UnixMilli(m.Timestamp).Format("15:04:05"))
	}

	absPath := filepath.Join(workspaceRoot, filepath.FromSlash(relPath))
	curBytes, _ := os.ReadFile(absPath)

	return &SnapshotDiff{
		RelPath:         relPath,
		Language:        workspace.DetectLanguage(relPath),
		SnapshotID:      snapshotID,
		SnapshotLabel:   label,
		SnapshotContent: string(blobBytes),
		CurrentContent:  string(curBytes),
	}, nil
}

// RestoreSnapshot restores a saved snapshot onto disk (first recording current content as a safety snapshot).
func (s *Service) RestoreSnapshot(workspaceRoot string, relPath string, snapshotID string) (string, error) {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(relPath) == "" {
		return "", errors.New("workspace or path is empty")
	}

	absPath := filepath.Join(workspaceRoot, filepath.FromSlash(relPath))
	if curBytes, err := os.ReadFile(absPath); err == nil {
		_ = s.RecordSnapshot(workspaceRoot, relPath, string(curBytes), "Before restore")
	}

	s.mu.Lock()
	bucket := s.bucketDir(workspaceRoot, relPath)
	blobBytes, err := os.ReadFile(filepath.Join(bucket, snapshotID+".blob"))
	s.mu.Unlock()
	if err != nil {
		return "", fmt.Errorf("read snapshot: %w", err)
	}

	if err := os.WriteFile(absPath, blobBytes, 0o644); err != nil {
		return "", fmt.Errorf("restore file: %w", err)
	}

	_ = s.RecordSnapshot(workspaceRoot, relPath, string(blobBytes), "Restored")
	return string(blobBytes), nil
}

func (s *Service) bucketDir(workspaceRoot string, relPath string) string {
	wsHash := shortHash(filepath.Clean(workspaceRoot))
	fileHash := shortHash(filepath.ToSlash(relPath))
	return filepath.Join(s.baseDir, wsHash, fileHash)
}

// BaseDir returns the root directory where Local History snapshots are stored on disk.
func (s *Service) BaseDir() string {
	return s.baseDir
}

// ProjectDiskUsage calculates the total disk bytes and snapshot count stored for workspaceRoot.
func (s *Service) ProjectDiskUsage(workspaceRoot string) (int64, int) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return 0, 0
	}
	wsDir := filepath.Join(s.baseDir, shortHash(filepath.Clean(workspaceRoot)))
	return measureHistoryDir(wsDir)
}

// TotalDiskUsage calculates total disk bytes and snapshot count across all projects in Local History.
func (s *Service) TotalDiskUsage() (int64, int) {
	return measureHistoryDir(s.baseDir)
}

// ClearProjectHistory deletes all Local History snapshots for a single workspace.
func (s *Service) ClearProjectHistory(workspaceRoot string) error {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	wsDir := filepath.Join(s.baseDir, shortHash(filepath.Clean(workspaceRoot)))
	return os.RemoveAll(wsDir)
}

// ClearAllHistory deletes all Local History snapshots across all workspaces.
func (s *Service) ClearAllHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.baseDir == "" {
		return nil
	}
	return os.RemoveAll(s.baseDir)
}

func measureHistoryDir(root string) (int64, int) {
	var totalBytes int64
	var snapshots int
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			totalBytes += info.Size()
		}
		if strings.HasSuffix(d.Name(), ".blob") {
			snapshots++
		}
		return nil
	})
	return totalBytes, snapshots
}

func (s *Service) readMetaLocked(bucket string) []snapshotMeta {
	dirEntries, err := os.ReadDir(bucket)
	if err != nil {
		return nil
	}
	var metas []snapshotMeta
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(bucket, de.Name()))
		if err != nil {
			continue
		}
		var m snapshotMeta
		if json.Unmarshal(raw, &m) == nil && m.ID != "" {
			metas = append(metas, m)
		}
	}
	sort.Slice(metas, func(i, j int) bool {
		return metas[i].Timestamp > metas[j].Timestamp
	})
	return metas
}

func shortHash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:8])
}

func relDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
