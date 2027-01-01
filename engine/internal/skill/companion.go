package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/NCG77/relic/engine/internal/config"
)

var allowedTextSkillFileExts = map[string]bool{
	".md":   true,
	".txt":  true,
	".json": true,
	".yaml": true,
	".yml":  true,
	".toml": true,
	".csv":  true,
	".svg":  true,
}

var allowedBinarySkillFileExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
}

var allowedSkillFileNames = map[string]bool{
	"license": true,
}

var executableMagicHeaders = [][]byte{
	[]byte("#!"),
	{0x7f, 'E', 'L', 'F'},    // ELF
	{'M', 'Z'},               // PE / DOS executable
	{0xfe, 0xed, 0xfa, 0xce}, // Mach-O 32-bit big-endian
	{0xce, 0xfa, 0xed, 0xfe}, // Mach-O 32-bit little-endian
	{0xfe, 0xed, 0xfa, 0xcf}, // Mach-O 64-bit big-endian
	{0xcf, 0xfa, 0xed, 0xfe}, // Mach-O 64-bit little-endian
	{0xca, 0xfe, 0xba, 0xbe}, // Mach-O universal / Java class
	{0xbe, 0xba, 0xfe, 0xca}, // Mach-O universal little-endian
	{0xca, 0xfe, 0xba, 0xbf}, // Mach-O universal 64-bit big-endian
	{0xbf, 0xba, 0xfe, 0xca}, // Mach-O universal 64-bit little-endian
	{'P', 'K', 0x03, 0x04},   // ZIP / JAR archive
}

// IsScriptDirName reports whether a directory name is a reserved scripts directory.
func IsScriptDirName(name string) bool {
	return strings.EqualFold(name, "scripts")
}

// IsTextCompanionFileName reports whether base has an allowlisted UTF-8 text companion name or extension.
func IsTextCompanionFileName(base string) bool {
	lower := strings.ToLower(base)
	if allowedSkillFileNames[lower] {
		return true
	}
	return allowedTextSkillFileExts[strings.ToLower(filepath.Ext(base))]
}

// IsBinaryCompanionFileName reports whether base has an allowlisted binary image asset extension.
func IsBinaryCompanionFileName(base string) bool {
	return allowedBinarySkillFileExts[strings.ToLower(filepath.Ext(base))]
}

// IsAllowedCompanionFileName reports whether base is in the safe companion file allowlist.
func IsAllowedCompanionFileName(base string) bool {
	return IsTextCompanionFileName(base) || IsBinaryCompanionFileName(base)
}

// HasExecutableHeader reports whether header starts with a shebang or known executable/archive magic bytes.
func HasExecutableHeader(header []byte) bool {
	if len(header) == 0 {
		return false
	}
	trimmed := bytes.TrimPrefix(header, []byte{0xef, 0xbb, 0xbf})
	if bytes.HasPrefix(trimmed, []byte("#!")) {
		return true
	}
	for _, magic := range executableMagicHeaders {
		if bytes.HasPrefix(header, magic) {
			return true
		}
	}
	return false
}

// IsBlockedScriptFile reports whether path should be blocked by Relic's default companion-file policy.
func IsBlockedScriptFile(path string, mode os.FileMode) (bool, error) {
	if mode&0o111 != 0 {
		return true, nil
	}
	base := filepath.Base(path)
	if !IsAllowedCompanionFileName(base) {
		return true, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("inspect skill file %q: %w", path, err)
	}
	defer f.Close()

	var header [512]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, fmt.Errorf("read skill file header %q: %w", path, err)
	}
	return HasExecutableHeader(header[:n]), nil
}

// CollectSafeSkillFiles walks skillDir and returns sorted forward-slash relative paths for
// SKILL.md and all safe companion files. Any symlink inside skillDir returns an error;
// scripts/ directories and blocked files are skipped.
func CollectSafeSkillFiles(skillDir string) ([]string, error) {
	return walkSafeSkillFiles(skillDir, true, true)
}

// ListSafeCompanionFiles walks skillDir and returns sorted forward-slash relative paths for
// safe companion files (excluding SKILL.md). Symlinks, scripts/ directories, and blocked files
// are excluded.
func ListSafeCompanionFiles(skillDir string) ([]string, error) {
	return walkSafeSkillFiles(skillDir, false, false)
}

func walkSafeSkillFiles(skillDir string, includeSkillMD bool, rejectSymlinks bool) ([]string, error) {
	dirInfo, err := os.Lstat(skillDir)
	if err != nil {
		return nil, fmt.Errorf("stat skill directory %q: %w", skillDir, err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to read symlinked skill directory %q", skillDir)
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("skill path %q is not a directory", skillDir)
	}

	realSrc, err := filepath.EvalSymlinks(skillDir)
	if err != nil {
		return nil, fmt.Errorf("resolve skill directory %q: %w", skillDir, err)
	}

	var files []string
	err = filepath.WalkDir(realSrc, func(entryPath string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			if rejectSymlinks {
				return fmt.Errorf("refusing to copy symlink %q from skill directory", entryPath)
			}
			return nil
		}
		rel, err := filepath.Rel(realSrc, entryPath)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if IsScriptDirName(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}

		if !includeSkillMD && strings.EqualFold(relSlash, "SKILL.md") {
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		blocked, checkErr := IsBlockedScriptFile(entryPath, info.Mode())
		if checkErr != nil {
			return checkErr
		}
		if blocked {
			return nil
		}
		files = append(files, relSlash)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// ReadSafeCompanionFile validates and reads a UTF-8 text companion file relative to skillDir.
func ReadSafeCompanionFile(brainDir, skillDir, relFilePath string) (string, error) {
	trimmed := strings.TrimSpace(relFilePath)
	if trimmed == "" {
		return "", errors.New("file_path must not be empty")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("invalid file_path %q: contains null byte", relFilePath)
	}
	if filepath.IsAbs(trimmed) || filepath.VolumeName(trimmed) != "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") {
		return "", fmt.Errorf("invalid file_path %q: must be a relative path", relFilePath)
	}

	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("invalid file_path %q: path traversal is not allowed", relFilePath)
		}
	}

	clean := path.Clean(normalized)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("invalid file_path %q: path traversal is not allowed", relFilePath)
	}

	parts := strings.Split(clean, "/")
	for _, dirSeg := range parts[:len(parts)-1] {
		if IsScriptDirName(dirSeg) {
			return "", fmt.Errorf("refusing to read file inside scripts/ directory: %q", clean)
		}
	}

	realBrain, err := filepath.EvalSymlinks(brainDir)
	if err != nil {
		return "", fmt.Errorf("resolve brain directory: %w", err)
	}

	skillInfo, err := os.Lstat(skillDir)
	if err != nil {
		return "", fmt.Errorf("stat skill directory: %w", err)
	}
	if skillInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("refusing to read from symlinked skill directory")
	}
	realSkillDir, err := filepath.EvalSymlinks(skillDir)
	if err != nil {
		return "", fmt.Errorf("resolve skill directory: %w", err)
	}
	if !config.IsWithinDir(realBrain, realSkillDir) {
		return "", errors.New("skill directory escapes brain directory")
	}

	cur := realSkillDir
	var targetInfo os.FileInfo
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, lstatErr := os.Lstat(cur)
		if lstatErr != nil {
			if os.IsNotExist(lstatErr) {
				return "", fmt.Errorf("companion file %q not found", clean)
			}
			return "", fmt.Errorf("stat companion file %q: %w", clean, lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to read symlink %q", clean)
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return "", fmt.Errorf("companion file %q not found", clean)
			}
		} else {
			targetInfo = info
		}
	}

	if targetInfo.IsDir() {
		return "", fmt.Errorf("companion path %q is a directory, not a file", clean)
	}
	if !targetInfo.Mode().IsRegular() {
		return "", fmt.Errorf("refusing to read non-regular file %q", clean)
	}
	if targetInfo.Mode()&0o111 != 0 {
		return "", fmt.Errorf("refusing to read executable file %q", clean)
	}

	base := parts[len(parts)-1]
	if IsBinaryCompanionFileName(base) {
		return "", fmt.Errorf("cannot read binary image asset %q as text", clean)
	}
	if !IsTextCompanionFileName(base) {
		return "", fmt.Errorf("refusing to read disallowed file type %q", clean)
	}
	if targetInfo.Size() > MaxMarkdownBytes {
		return "", fmt.Errorf("companion file %q exceeds maximum size of %d bytes", clean, MaxMarkdownBytes)
	}

	realTarget, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", fmt.Errorf("resolve companion file %q: %w", clean, err)
	}
	if !config.IsWithinDir(realSkillDir, realTarget) || !config.IsWithinDir(realBrain, realTarget) {
		return "", fmt.Errorf("companion file %q escapes skill directory", clean)
	}

	f, err := os.Open(realTarget)
	if err != nil {
		return "", fmt.Errorf("open companion file %q: %w", clean, err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxMarkdownBytes+1))
	if err != nil {
		return "", fmt.Errorf("read companion file %q: %w", clean, err)
	}
	if int64(len(data)) > MaxMarkdownBytes {
		return "", fmt.Errorf("companion file %q exceeds maximum size of %d bytes", clean, MaxMarkdownBytes)
	}

	headerLen := len(data)
	if headerLen > 512 {
		headerLen = 512
	}
	if HasExecutableHeader(data[:headerLen]) {
		return "", fmt.Errorf("refusing to read file %q with executable header", clean)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", fmt.Errorf("companion file %q is not valid UTF-8 text", clean)
	}

	return string(data), nil
}
