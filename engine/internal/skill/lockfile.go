package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/starter"
)

const (
	// LockfileVersion is the current schema version of skills-lock.json.
	LockfileVersion = 1
	// LockfileName is the provenance lockfile stored at the root of a brain directory.
	LockfileName = "skills-lock.json"
)

// Lockfile tracks provenance metadata for skills installed into a Relic brain.
type Lockfile struct {
	Version int                  `json:"version"`
	Skills  map[string]LockEntry `json:"skills"`
}

// LockEntry records the upstream source and integrity metadata for one installed skill.
type LockEntry struct {
	Source      string `json:"source"`
	CloneURL    string `json:"clone_url,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Subpath     string `json:"subpath,omitempty"`
	CommitSHA   string `json:"commit_sha,omitempty"`
	ContentHash string `json:"content_hash"`
	InstalledAt string `json:"installed_at"`
}

// NewLockfile returns an initialized Lockfile with schema version 1.
func NewLockfile() *Lockfile {
	return &Lockfile{
		Version: LockfileVersion,
		Skills:  make(map[string]LockEntry),
	}
}

// LoadLockfile reads <brainDir>/skills-lock.json via os.Root, rejecting symlinks and oversized files.
// When the file does not exist, it returns an initialized empty Lockfile with exists=false.
func LoadLockfile(brainDir string) (*Lockfile, bool, error) {
	root, absDir, err := starter.OpenSafeRoot(brainDir)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()

	info, err := root.Lstat(LockfileName)
	if err != nil {
		if os.IsNotExist(err) {
			return NewLockfile(), false, nil
		}
		return nil, false, fmt.Errorf("stat %q: %w", filepath.Join(absDir, LockfileName), err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("refusing to read symlinked lockfile %q", filepath.Join(absDir, LockfileName))
	}
	if info.IsDir() {
		return nil, false, fmt.Errorf("%q is a directory, expected a file", filepath.Join(absDir, LockfileName))
	}
	if info.Size() > MaxMarkdownBytes {
		return nil, false, fmt.Errorf("%q exceeds maximum size of %d bytes", filepath.Join(absDir, LockfileName), MaxMarkdownBytes)
	}

	data, err := root.ReadFile(LockfileName)
	if err != nil {
		return nil, false, fmt.Errorf("read %q: %w", filepath.Join(absDir, LockfileName), err)
	}

	var lf Lockfile
	if err := json.Unmarshal(data, &lf); err != nil {
		return nil, false, fmt.Errorf("parse %q: %w", filepath.Join(absDir, LockfileName), err)
	}
	if lf.Version == 0 {
		lf.Version = LockfileVersion
	}
	if lf.Skills == nil {
		lf.Skills = make(map[string]LockEntry)
	}
	return &lf, true, nil
}

// SaveLockfile writes lf deterministically and atomically to <brainDir>/skills-lock.json via os.Root.
func SaveLockfile(brainDir string, lf *Lockfile) error {
	if lf == nil {
		return errors.New("lockfile cannot be nil")
	}
	if lf.Version == 0 {
		lf.Version = LockfileVersion
	}
	if lf.Skills == nil {
		lf.Skills = make(map[string]LockEntry)
	}

	root, absDir, err := starter.OpenSafeRoot(brainDir)
	if err != nil {
		return err
	}
	defer root.Close()

	if info, statErr := root.Lstat(LockfileName); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symlinked lockfile %q", filepath.Join(absDir, LockfileName))
		}
		if info.IsDir() {
			return fmt.Errorf("%q is a directory, expected a file", filepath.Join(absDir, LockfileName))
		}
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("stat %q: %w", filepath.Join(absDir, LockfileName), statErr)
	}

	data, err := json.MarshalIndent(lf, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", LockfileName, err)
	}
	data = append(data, '\n')

	tmpName := fmt.Sprintf(".%s.%d.tmp", LockfileName, os.Getpid())
	f, err := root.OpenFile(tmpName, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create temp lockfile: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpName)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write temp lockfile: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp lockfile: %w", err)
	}
	if err := root.Rename(tmpName, LockfileName); err != nil {
		return fmt.Errorf("replace %q: %w", filepath.Join(absDir, LockfileName), err)
	}
	cleanup = false
	return nil
}

// HashSkillDir computes a deterministic sha256:<hex> digest of all regular files in skillDir.
// It excludes any .git metadata and rejects symlinks.
func HashSkillDir(skillDir string) (string, error) {
	info, err := os.Lstat(skillDir)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to hash symlinked skill directory %q", skillDir)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill path %q is not a directory", skillDir)
	}

	var relFiles []string
	err = filepath.WalkDir(skillDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == skillDir {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to hash symlink %q", path)
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(skillDir, path)
		if relErr != nil {
			return relErr
		}
		relFiles = append(relFiles, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}

	sort.Strings(relFiles)
	h := sha256.New()
	for _, rel := range relFiles {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		fileInfo, statErr := os.Lstat(full)
		if statErr != nil {
			return "", statErr
		}
		if fileInfo.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to hash symlink %q", full)
		}
		if !fileInfo.Mode().IsRegular() {
			return "", fmt.Errorf("unsupported non-regular file %q in skill directory", full)
		}
		if _, err := fmt.Fprintf(h, "file %s %d\n", rel, fileInfo.Size()); err != nil {
			return "", err
		}
		f, openErr := os.Open(full)
		if openErr != nil {
			return "", openErr
		}
		if _, copyErr := io.Copy(h, f); copyErr != nil {
			_ = f.Close()
			return "", copyErr
		}
		if closeErr := f.Close(); closeErr != nil {
			return "", closeErr
		}
		if _, err := h.Write([]byte{'\n'}); err != nil {
			return "", err
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// SortedSkillNames returns the skill names tracked in lf sorted lexicographically.
func (lf *Lockfile) SortedSkillNames() []string {
	if lf == nil || len(lf.Skills) == 0 {
		return nil
	}
	names := make([]string, 0, len(lf.Skills))
	for name := range lf.Skills {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// IsValidLockfileHash reports whether hash has the expected sha256:<64-hex> format.
func IsValidLockfileHash(hash string) bool {
	if !strings.HasPrefix(hash, "sha256:") {
		return false
	}
	hexPart := strings.TrimPrefix(hash, "sha256:")
	if len(hexPart) != 64 {
		return false
	}
	_, err := hex.DecodeString(hexPart)
	return err == nil
}
