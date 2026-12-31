package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
)

const (
	backupMetadataFile = "metadata.json"
	backupFilesDirName = "files"
)

// BackupEntry records the pre-sync state of a single file or skill directory.
type BackupEntry struct {
	OriginalPath string `json:"original_path"`
	RelPath      string `json:"rel_path"`
	BackupRel    string `json:"backup_rel,omitempty"`
	Kind         string `json:"kind"` // "file" or "dir"
	Existed      bool   `json:"existed"`
}

// BackupMetadata is persisted as metadata.json inside each snapshot directory.
type BackupMetadata struct {
	ID        string        `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	Scope     Scope         `json:"scope"`
	TargetDir string        `json:"target_dir"`
	BrainName string        `json:"brain_name,omitempty"`
	Entries   []BackupEntry `json:"entries"`
}

// BackupSummary is a lightweight listing entry for a stored backup snapshot.
type BackupSummary struct {
	ID          string
	CreatedAt   time.Time
	Scope       Scope
	TargetDir   string
	BrainName   string
	EntryCount  int
	SnapshotDir string
}

// RestoreResult summarizes files and directories restored or removed during rollback.
type RestoreResult struct {
	SnapshotID    string
	TargetDir     string
	RestoredFiles []string
	RestoredDirs  []string
	RemovedFiles  []string
	RemovedDirs   []string
	DryRun        bool
}

func validateSnapshotID(id string) error {
	if id == "" || id == "." || id == ".." || strings.HasPrefix(id, ".") || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid backup snapshot ID %q", id)
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) || strings.ContainsRune(id, '\x00') {
		return fmt.Errorf("invalid backup snapshot ID %q", id)
	}
	for _, r := range id {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("invalid character in backup snapshot ID %q", id)
		}
	}
	return nil
}

func createBackupSnapshot(scope Scope, targetBase, brainName string, instrTargets []instructionTarget, skillDsts []string) (*BackupMetadata, string, error) {
	if strings.TrimSpace(targetBase) == "" {
		return nil, "", errors.New("backup target directory cannot be empty")
	}
	targetBase = filepath.Clean(targetBase)
	if info, err := os.Lstat(targetBase); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, "", fmt.Errorf("refusing to backup from symlink target directory %q", targetBase)
	}

	backupsDir, err := config.BackupsDir()
	if err != nil {
		return nil, "", fmt.Errorf("resolve backups directory: %w", err)
	}
	if err := os.MkdirAll(backupsDir, 0o700); err != nil {
		return nil, "", fmt.Errorf("create backups directory: %w", err)
	}
	if info, err := os.Lstat(backupsDir); err != nil {
		return nil, "", fmt.Errorf("stat backups directory: %w", err)
	} else if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", fmt.Errorf("refusing to write backups through symlink %q", backupsDir)
	}

	now := time.Now().UTC()
	baseID := now.Format("20060102T150405Z")
	var snapID, snapDir string
	for attempt := 0; attempt < 1000; attempt++ {
		candidateID := baseID
		if attempt > 0 {
			candidateID = fmt.Sprintf("%s-%d", baseID, attempt)
		}
		candidateDir := filepath.Join(backupsDir, candidateID)
		if !config.IsWithinDir(backupsDir, candidateDir) {
			return nil, "", fmt.Errorf("unsafe backup snapshot path %q", candidateDir)
		}
		if mkErr := os.Mkdir(candidateDir, 0o700); mkErr != nil {
			if os.IsExist(mkErr) {
				continue
			}
			return nil, "", fmt.Errorf("create backup snapshot directory: %w", mkErr)
		}
		snapID = candidateID
		snapDir = candidateDir
		break
	}
	if snapDir == "" {
		return nil, "", errors.New("could not allocate unique backup snapshot directory")
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(snapDir)
		}
	}()

	filesRoot := filepath.Join(snapDir, backupFilesDirName)
	if err := os.MkdirAll(filesRoot, 0o700); err != nil {
		return nil, "", fmt.Errorf("create backup files dir: %w", err)
	}

	meta := &BackupMetadata{
		ID:        snapID,
		CreatedAt: now,
		Scope:     scope,
		TargetDir: targetBase,
		BrainName: brainName,
	}

	for _, target := range instrTargets {
		entry, err := captureBackupEntry(targetBase, filesRoot, target.path, "file")
		if err != nil {
			return nil, "", err
		}
		meta.Entries = append(meta.Entries, entry)
	}

	for _, skillDst := range skillDsts {
		entry, err := captureBackupEntry(targetBase, filesRoot, skillDst, "dir")
		if err != nil {
			return nil, "", err
		}
		meta.Entries = append(meta.Entries, entry)
	}

	sort.Slice(meta.Entries, func(i, j int) bool {
		return meta.Entries[i].RelPath < meta.Entries[j].RelPath
	})

	if err := writeBackupMetadata(filepath.Join(snapDir, backupMetadataFile), meta); err != nil {
		return nil, "", err
	}

	cleanup = false
	return meta, snapDir, nil
}

func captureBackupEntry(targetBase, filesRoot, origPath, kind string) (BackupEntry, error) {
	cleanOrig := filepath.Clean(origPath)
	if !config.IsWithinDir(targetBase, cleanOrig) || cleanOrig == targetBase {
		return BackupEntry{}, fmt.Errorf("refusing to back up path %q outside target %q", cleanOrig, targetBase)
	}
	rel, err := filepath.Rel(targetBase, cleanOrig)
	if err != nil {
		return BackupEntry{}, fmt.Errorf("compute relative path for %q: %w", cleanOrig, err)
	}
	relSlash := filepath.ToSlash(rel)
	if err := config.ValidateSubpath(relSlash); err != nil {
		return BackupEntry{}, fmt.Errorf("unsafe relative backup path %q: %w", relSlash, err)
	}
	if err := checkNoSymlinkRelative(targetBase, relSlash); err != nil {
		return BackupEntry{}, err
	}

	entry := BackupEntry{
		OriginalPath: cleanOrig,
		RelPath:      relSlash,
		Kind:         kind,
	}

	info, statErr := os.Lstat(cleanOrig)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			entry.Existed = false
			return entry, nil
		}
		return BackupEntry{}, fmt.Errorf("stat %q: %w", cleanOrig, statErr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return BackupEntry{}, fmt.Errorf("refusing to back up symlink %q", cleanOrig)
	}

	dstPath := filepath.Join(filesRoot, filepath.FromSlash(relSlash))
	if !config.IsWithinDir(filesRoot, dstPath) || dstPath == filesRoot {
		return BackupEntry{}, fmt.Errorf("unsafe backup destination %q", dstPath)
	}

	switch kind {
	case "file":
		if info.IsDir() {
			return BackupEntry{}, fmt.Errorf("expected file at %q, found directory", cleanOrig)
		}
		if err := copyFileWithMode(cleanOrig, dstPath, 0o600); err != nil {
			return BackupEntry{}, fmt.Errorf("back up file %q: %w", cleanOrig, err)
		}
	case "dir":
		if !info.IsDir() {
			return BackupEntry{}, fmt.Errorf("expected directory at %q, found file", cleanOrig)
		}
		if err := copyDirNoSymlinks(cleanOrig, dstPath, 0o600, 0o700); err != nil {
			return BackupEntry{}, fmt.Errorf("back up directory %q: %w", cleanOrig, err)
		}
	default:
		return BackupEntry{}, fmt.Errorf("unsupported backup entry kind %q", kind)
	}

	entry.Existed = true
	entry.BackupRel = relSlash
	return entry, nil
}

// ListBackups returns all valid backup snapshots in $RELIC_HOME/backups sorted newest-first.
func ListBackups() ([]BackupSummary, error) {
	backupsDir, err := config.BackupsDir()
	if err != nil {
		return nil, fmt.Errorf("resolve backups directory: %w", err)
	}
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read backups directory: %w", err)
	}

	var summaries []BackupSummary
	for _, de := range entries {
		if de.Type()&os.ModeSymlink != 0 || !de.IsDir() {
			continue
		}
		if err := validateSnapshotID(de.Name()); err != nil {
			continue
		}
		snapDir := filepath.Join(backupsDir, de.Name())
		if !config.IsWithinDir(backupsDir, snapDir) {
			continue
		}
		meta, err := readBackupMetadata(filepath.Join(snapDir, backupMetadataFile))
		if err != nil {
			continue
		}
		summaries = append(summaries, BackupSummary{
			ID:          meta.ID,
			CreatedAt:   meta.CreatedAt,
			Scope:       meta.Scope,
			TargetDir:   meta.TargetDir,
			BrainName:   meta.BrainName,
			EntryCount:  len(meta.Entries),
			SnapshotDir: snapDir,
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		if !summaries[i].CreatedAt.Equal(summaries[j].CreatedAt) {
			return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
		}
		return summaries[i].ID > summaries[j].ID
	})
	return summaries, nil
}

// RestoreBackup rolls back a previously captured backup snapshot (or "latest").
// It enforces symlink-safety and path confinement on both the backup snapshot and target directory.
func RestoreBackup(id string, dryRun bool) (*RestoreResult, error) {
	trimmedID := strings.TrimSpace(id)
	if strings.EqualFold(trimmedID, "latest") {
		summaries, err := ListBackups()
		if err != nil {
			return nil, err
		}
		if len(summaries) == 0 {
			return nil, errors.New("no backup snapshots found")
		}
		trimmedID = summaries[0].ID
	}
	if err := validateSnapshotID(trimmedID); err != nil {
		return nil, err
	}

	backupsDir, err := config.BackupsDir()
	if err != nil {
		return nil, fmt.Errorf("resolve backups directory: %w", err)
	}
	if info, statErr := os.Lstat(backupsDir); statErr != nil {
		if os.IsNotExist(statErr) {
			return nil, fmt.Errorf("backup snapshot %q not found", trimmedID)
		}
		return nil, fmt.Errorf("stat backups directory: %w", statErr)
	} else if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to restore from symlink backups directory %q", backupsDir)
	}

	snapDir := filepath.Join(backupsDir, trimmedID)
	if !config.IsWithinDir(backupsDir, snapDir) || filepath.Clean(snapDir) == filepath.Clean(backupsDir) {
		return nil, fmt.Errorf("unsafe backup snapshot path %q", snapDir)
	}
	snapInfo, err := os.Lstat(snapDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("backup snapshot %q not found", trimmedID)
		}
		return nil, fmt.Errorf("stat backup snapshot %q: %w", trimmedID, err)
	}
	if snapInfo.Mode()&os.ModeSymlink != 0 || !snapInfo.IsDir() {
		return nil, fmt.Errorf("invalid backup snapshot %q", trimmedID)
	}

	meta, err := readBackupMetadata(filepath.Join(snapDir, backupMetadataFile))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(meta.TargetDir) == "" || !filepath.IsAbs(meta.TargetDir) {
		return nil, fmt.Errorf("invalid target directory %q in backup metadata", meta.TargetDir)
	}
	targetBase := filepath.Clean(meta.TargetDir)
	if info, statErr := os.Lstat(targetBase); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to restore into symlink target directory %q", targetBase)
	}

	filesRoot := filepath.Join(snapDir, backupFilesDirName)
	if info, statErr := os.Lstat(filesRoot); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to restore from symlink backup files directory %q", filesRoot)
	}

	res := &RestoreResult{
		SnapshotID: trimmedID,
		TargetDir:  targetBase,
		DryRun:     dryRun,
	}

	for _, entry := range meta.Entries {
		if entry.Kind != "file" && entry.Kind != "dir" {
			return nil, fmt.Errorf("unsupported backup entry kind %q", entry.Kind)
		}
		if strings.TrimSpace(entry.RelPath) == "" {
			return nil, errors.New("backup entry missing rel_path")
		}
		if err := config.ValidateSubpath(entry.RelPath); err != nil {
			return nil, fmt.Errorf("unsafe rel_path %q in backup metadata: %w", entry.RelPath, err)
		}

		dstPath := filepath.Join(targetBase, filepath.FromSlash(entry.RelPath))
		if !config.IsWithinDir(targetBase, dstPath) || filepath.Clean(dstPath) == targetBase {
			return nil, fmt.Errorf("refusing to restore %q outside target directory %q", dstPath, targetBase)
		}
		if entry.OriginalPath != "" && filepath.Clean(entry.OriginalPath) != filepath.Clean(dstPath) {
			return nil, fmt.Errorf("backup metadata mismatch: original_path %q does not match %q", entry.OriginalPath, dstPath)
		}
		if err := checkNoSymlinkRelative(targetBase, entry.RelPath); err != nil {
			return nil, err
		}

		if !entry.Existed {
			info, statErr := os.Lstat(dstPath)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					continue
				}
				return nil, fmt.Errorf("stat %q: %w", dstPath, statErr)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing to remove symlink %q during restore", dstPath)
			}
			if entry.Kind == "file" {
				if !dryRun {
					if err := os.Remove(dstPath); err != nil {
						return nil, fmt.Errorf("remove %q: %w", dstPath, err)
					}
				}
				res.RemovedFiles = append(res.RemovedFiles, dstPath)
			} else {
				if !info.IsDir() {
					return nil, fmt.Errorf("expected directory at %q, found file", dstPath)
				}
				if !dryRun {
					if err := os.RemoveAll(dstPath); err != nil {
						return nil, fmt.Errorf("remove directory %q: %w", dstPath, err)
					}
				}
				res.RemovedDirs = append(res.RemovedDirs, dstPath)
			}
			continue
		}

		if strings.TrimSpace(entry.BackupRel) == "" {
			return nil, fmt.Errorf("backup entry %q missing backup_rel", entry.RelPath)
		}
		if err := config.ValidateSubpath(entry.BackupRel); err != nil {
			return nil, fmt.Errorf("unsafe backup_rel %q in backup metadata: %w", entry.BackupRel, err)
		}
		srcPath := filepath.Join(filesRoot, filepath.FromSlash(entry.BackupRel))
		if !config.IsWithinDir(filesRoot, srcPath) || filepath.Clean(srcPath) == filepath.Clean(filesRoot) {
			return nil, fmt.Errorf("refusing to read backup source %q outside %q", srcPath, filesRoot)
		}
		if err := checkNoSymlinkRelative(filesRoot, entry.BackupRel); err != nil {
			return nil, err
		}
		srcInfo, statErr := os.Lstat(srcPath)
		if statErr != nil {
			return nil, fmt.Errorf("stat backup source %q: %w", srcPath, statErr)
		}
		if srcInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to restore symlink %q", srcPath)
		}

		if entry.Kind == "file" {
			if srcInfo.IsDir() {
				return nil, fmt.Errorf("expected backup file at %q, found directory", srcPath)
			}
			if !dryRun {
				if err := copyFileWithMode(srcPath, dstPath, 0o644); err != nil {
					return nil, fmt.Errorf("restore file %q: %w", dstPath, err)
				}
			}
			res.RestoredFiles = append(res.RestoredFiles, dstPath)
		} else {
			if !srcInfo.IsDir() {
				return nil, fmt.Errorf("expected backup directory at %q, found file", srcPath)
			}
			if err := verifyDirNoSymlinks(srcPath); err != nil {
				return nil, err
			}
			if !dryRun {
				if err := restoreDirSafe(srcPath, dstPath); err != nil {
					return nil, fmt.Errorf("restore directory %q: %w", dstPath, err)
				}
			}
			res.RestoredDirs = append(res.RestoredDirs, dstPath)
		}
	}

	sort.Strings(res.RestoredFiles)
	sort.Strings(res.RestoredDirs)
	sort.Strings(res.RemovedFiles)
	sort.Strings(res.RemovedDirs)
	return res, nil
}

func checkNoSymlinkRelative(baseDir, relSlash string) error {
	cur := filepath.Clean(baseDir)
	if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to traverse symlink %q", cur)
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to traverse symlink %q", cur)
		}
	}
	return nil
}

func verifyDirNoSymlinks(root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to read symlink %q inside backup", path)
		}
		return nil
	})
}

func copyDirNoSymlinks(srcDir, dstDir string, fileMode, dirMode os.FileMode) error {
	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return err
	}
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q", path)
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if !config.IsWithinDir(dstDir, target) {
			return fmt.Errorf("unsafe copy target %q", target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, dirMode)
		}
		return copyFileWithMode(path, target, fileMode)
	})
}

func restoreDirSafe(srcDir, dstDir string) error {
	parentDir := filepath.Dir(dstDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return err
	}
	stageDir, err := os.MkdirTemp(parentDir, ".relic-restore-*")
	if err != nil {
		return fmt.Errorf("create restore staging dir: %w", err)
	}
	cleanStage := true
	defer func() {
		if cleanStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	if err := copyDirNoSymlinks(srcDir, stageDir, 0o644, 0o755); err != nil {
		return err
	}
	if err := swapDir(stageDir, dstDir); err != nil {
		return err
	}
	cleanStage = false
	return nil
}

func copyFileWithMode(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(dst); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink %q", dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func writeBackupMetadata(path string, meta *BackupMetadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backup metadata: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".relic-meta-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp metadata file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readBackupMetadata(path string) (*BackupMetadata, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("stat backup metadata %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		return nil, fmt.Errorf("invalid backup metadata file %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read backup metadata %q: %w", path, err)
	}
	var meta BackupMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("parse backup metadata %q: %w", path, err)
	}
	return &meta, nil
}
