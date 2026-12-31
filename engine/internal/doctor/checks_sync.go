package doctor

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func (a *auditContext) checkSyncTargets(st *config.SyncState, dirFilter string) {
	if st == nil {
		if dirFilter != "" {
			a.auditUntrackedDir(dirFilter)
		}
		return
	}

	keys := make([]string, 0, len(st.Targets))
	for k := range st.Targets {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	if dirFilter != "" {
		matched := false
		for _, key := range keys {
			scope, targetBase, ok := parseSyncStateKey(key)
			if !ok || scope != "project" {
				continue
			}
			if samePath(targetBase, dirFilter) {
				matched = true
				a.auditSyncTarget(key, scope, targetBase, st.Targets[key])
			}
		}
		if !matched {
			a.auditUntrackedDir(dirFilter)
		}
		return
	}

	if len(keys) == 0 {
		a.add("sync-state", SeverityPass, "", "no synced repositories tracked in sync-state.json", "")
		return
	}

	for _, key := range keys {
		scope, targetBase, ok := parseSyncStateKey(key)
		if !ok {
			a.add("sync-state", SeverityFail, key, fmt.Sprintf("malformed sync-state.json target key %q", key), "Remove the invalid entry from sync-state.json.")
			continue
		}
		a.auditSyncTarget(key, scope, targetBase, st.Targets[key])
	}
}

func parseSyncStateKey(key string) (scope, targetBase string, ok bool) {
	switch {
	case strings.HasPrefix(key, "project:"):
		base := strings.TrimPrefix(key, "project:")
		if strings.TrimSpace(base) == "" {
			return "", "", false
		}
		return "project", filepath.Clean(base), true
	case strings.HasPrefix(key, "global:"):
		base := strings.TrimPrefix(key, "global:")
		if strings.TrimSpace(base) == "" {
			return "", "", false
		}
		return "global", filepath.Clean(base), true
	default:
		return "", "", false
	}
}

func (a *auditContext) auditSyncTarget(key, scope, targetBase string, record config.SyncRecord) {
	info, err := os.Lstat(targetBase)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("sync-state", SeverityWarn, targetBase, fmt.Sprintf("orphaned sync-state.json target %q: directory no longer exists on disk", key), "Remove stale target entry from sync-state.json or re-create the project.")
			return
		}
		a.add("sync-state", SeverityFail, targetBase, fmt.Sprintf("cannot inspect synced target directory: %v", err), "")
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", targetBase)
		if _, statErr := os.Stat(targetBase); statErr != nil {
			return
		}
	} else if !info.IsDir() {
		a.add("sync-state", SeverityFail, targetBase, "synced target path exists but is not a directory", "")
		return
	}

	targetIssues := 0
	trackedInstr := make(map[string]bool, len(record.InstructionFiles))

	instrFiles := append([]string(nil), record.InstructionFiles...)
	sort.Strings(instrFiles)
	for _, filePath := range instrFiles {
		cleanFile := filepath.Clean(filePath)
		trackedInstr[canonicalPath(cleanFile)] = true
		if !a.auditTrackedInstructionFile(cleanFile, record.FileHashes[cleanFile]) {
			targetIssues++
		}
	}

	skillDirs := append([]string(nil), record.SkillDirs...)
	sort.Strings(skillDirs)
	for _, skillDir := range skillDirs {
		if !a.auditTrackedSkillDir(targetBase, filepath.Clean(skillDir)) {
			targetIssues++
		}
	}

	if record.Excluded && scope == "project" && gitops.IsGitRepo(targetBase) {
		if !a.auditGitExclude(targetBase) {
			targetIssues++
		}
	}

	if !a.auditOrphanedManagedBlocks(scope, targetBase, trackedInstr) {
		targetIssues++
	}

	if targetIssues == 0 {
		a.add("sync-state", SeverityPass, targetBase, fmt.Sprintf("synced target healthy (%d instruction file(s), %d skill dir(s))", len(record.InstructionFiles), len(record.SkillDirs)), "")
	}
}

func (a *auditContext) auditUntrackedDir(dir string) {
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("sync-state", SeverityFail, dir, "target directory does not exist", "")
			return
		}
		a.add("sync-state", SeverityFail, dir, fmt.Sprintf("cannot inspect target directory: %v", err), "")
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", dir)
		if _, statErr := os.Stat(dir); statErr != nil {
			return
		}
	} else if !info.IsDir() {
		a.add("sync-state", SeverityFail, dir, "target path is not a directory", "")
		return
	}

	a.add("sync-state", SeverityWarn, dir, "directory is not tracked in sync-state.json", "Run `relic sync --project` in this directory if you expect it to be managed by Relic.")
	a.auditOrphanedManagedBlocks("project", dir, nil)
}

func (a *auditContext) auditTrackedInstructionFile(filePath, expectedHash string) bool {
	info, err := os.Lstat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("sync-state", SeverityWarn, filePath, "stale sync-state.json entry: synced instruction file no longer exists", "Run `relic sync` to restore or `relic unsync` to clean up sync-state.json.")
			return false
		}
		a.add("sync-state", SeverityFail, filePath, fmt.Sprintf("cannot inspect synced instruction file: %v", err), "")
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", filePath)
		return false
	}
	if info.IsDir() {
		a.add("sync-state", SeverityFail, filePath, "synced instruction path is a directory instead of a file", "")
		return false
	}
	if info.Size() > maxAuditFileBytes {
		a.add("managed-blocks", SeverityFail, filePath, fmt.Sprintf("synced instruction file exceeds %d-byte safety limit", maxAuditFileBytes), "")
		return false
	}

	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		a.add("managed-blocks", SeverityFail, filePath, fmt.Sprintf("failed to read synced instruction file: %v", err), "")
		return false
	}

	if strings.HasSuffix(filepath.ToSlash(filePath), ".cursor/rules/relic.mdc") {
		if expectedHash != "" && sha256Hex(rawBytes) != expectedHash {
			a.add("managed-blocks", SeverityWarn, filePath, "Cursor rule file relic.mdc was modified after last sync (SHA-256 mismatch)", "Run `relic sync` to refresh or keep local edits; `relic unsync` will skip modified relic.mdc files.")
			return false
		}
		return true
	}

	return a.auditManagedBlockContent(filePath, string(rawBytes), true)
}

func (a *auditContext) auditTrackedSkillDir(targetBase, skillDir string) bool {
	if !config.IsWithinDir(targetBase, skillDir) || filepath.Clean(skillDir) == filepath.Clean(targetBase) {
		a.add("sync-state", SeverityFail, skillDir, fmt.Sprintf("tracked skill directory escapes target root %q", targetBase), "Inspect and clean up sync-state.json.")
		return false
	}

	info, err := os.Lstat(skillDir)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("sync-state", SeverityWarn, skillDir, "stale sync-state.json entry: synced skill directory no longer exists", "Run `relic sync` to restore or `relic unsync` to clean up sync-state.json.")
			return false
		}
		a.add("sync-state", SeverityFail, skillDir, fmt.Sprintf("cannot inspect synced skill directory: %v", err), "")
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", skillDir)
		return false
	}
	if !info.IsDir() {
		a.add("sync-state", SeverityFail, skillDir, "tracked skill path is not a directory", "")
		return false
	}

	ok := true
	markerPath := filepath.Join(skillDir, syncer.ManagedMarkerFile)
	markerInfo, markerErr := os.Lstat(markerPath)
	switch {
	case markerErr != nil && os.IsNotExist(markerErr):
		a.add("sync-state", SeverityWarn, skillDir, fmt.Sprintf("synced skill directory is missing %s marker", syncer.ManagedMarkerFile), "Run `relic sync --force` to restore managed ownership; `relic unsync` will skip unmarked directories.")
		ok = false
	case markerErr != nil:
		a.add("sync-state", SeverityFail, markerPath, fmt.Sprintf("cannot inspect %s marker: %v", syncer.ManagedMarkerFile, markerErr), "")
		ok = false
	case markerInfo.Mode()&os.ModeSymlink != 0:
		a.recordSymlink("symlinks", markerPath)
		ok = false
	case markerInfo.IsDir():
		a.add("sync-state", SeverityFail, markerPath, fmt.Sprintf("%s marker is a directory instead of a regular file", syncer.ManagedMarkerFile), "")
		ok = false
	default:
		data, readErr := os.ReadFile(markerPath)
		if readErr != nil || !strings.HasPrefix(strings.TrimSpace(string(data)), "managed-by: relic") {
			a.add("sync-state", SeverityWarn, markerPath, fmt.Sprintf("tampered or unreadable %s marker", syncer.ManagedMarkerFile), "Re-sync with `relic sync --force` to restore the marker.")
			ok = false
		}
	}

	if found := a.scanDirSymlinks("symlinks", skillDir); found > 0 {
		ok = false
	}
	return ok
}

func (a *auditContext) auditGitExclude(targetBase string) bool {
	excludeFile, err := gitops.ExcludeFile(targetBase)
	if err != nil {
		return true
	}
	info, statErr := os.Lstat(excludeFile)
	if statErr != nil {
		return true
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", excludeFile)
		return false
	}
	if info.IsDir() || info.Size() > maxAuditFileBytes {
		return true
	}
	data, readErr := os.ReadFile(excludeFile)
	if readErr != nil {
		return true
	}
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	starts := strings.Count(normalized, excludeStartMark)
	ends := strings.Count(normalized, excludeEndMark)
	if starts == 0 && ends == 0 {
		return true
	}
	if starts != ends || starts > 1 || strings.Index(normalized, excludeStartMark) > strings.LastIndex(normalized, excludeEndMark) {
		a.add("managed-blocks", SeverityFail, excludeFile, fmt.Sprintf("unbalanced Relic exclude markers (%d start, %d end)", starts, ends), "Repair `# relic:start` / `# relic:end` in .git/info/exclude.")
		return false
	}
	return true
}

func (a *auditContext) auditOrphanedManagedBlocks(scope, targetBase string, trackedInstr map[string]bool) bool {
	var candidates []string
	switch scope {
	case "project":
		candidates = []string{
			filepath.Join(targetBase, "AGENTS.md"),
			filepath.Join(targetBase, "CLAUDE.md"),
		}
	case "global":
		candidates = []string{
			filepath.Join(targetBase, ".codex", "AGENTS.md"),
			filepath.Join(targetBase, ".claude", "CLAUDE.md"),
			filepath.Join(targetBase, ".gemini", "GEMINI.md"),
		}
	}

	activeBrainAgents := ""
	if a.activeBrainDir != "" {
		activeBrainAgents = filepath.Join(a.activeBrainDir, "AGENTS.md")
	}

	ok := true
	for _, path := range candidates {
		if trackedInstr != nil && trackedInstr[canonicalPath(path)] {
			continue
		}
		if activeBrainAgents != "" && samePath(path, activeBrainAgents) {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			a.recordSymlink("symlinks", path)
			ok = false
			continue
		}
		if info.IsDir() || info.Size() > maxAuditFileBytes {
			continue
		}
		rawBytes, readErr := os.ReadFile(path)
		if readErr != nil {
			continue
		}
		content := string(rawBytes)
		if !hasAnyRelicMarkerFragment(content) {
			continue
		}
		if !a.auditManagedBlockContent(path, content, false) {
			ok = false
			continue
		}
		a.add("managed-blocks", SeverityWarn, path, "orphaned Relic managed block found in file not tracked in sync-state.json", "Run `relic sync` to re-register or `relic unsync` to remove the block.")
		ok = false
	}
	return ok
}

func hasAnyRelicMarkerFragment(content string) bool {
	return strings.Contains(content, "<!-- relic:start") || strings.Contains(content, "<!-- relic:end")
}

// auditManagedBlockContent validates <!-- relic:start --> / <!-- relic:end --> markers.
// When tracked is true, the absence of any managed block is a failure.
func (a *auditContext) auditManagedBlockContent(filePath, content string, tracked bool) bool {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")

	starts := strings.Count(normalized, relicStartMarker)
	ends := strings.Count(normalized, relicEndMarker)
	startFragments := strings.Count(normalized, "<!-- relic:start")
	endFragments := strings.Count(normalized, "<!-- relic:end")

	if startFragments != starts || endFragments != ends {
		a.add("managed-blocks", SeverityFail, filePath, "tampered or malformed Relic marker detected (incomplete `<!-- relic:start -->` or `<!-- relic:end -->` tag)", "Repair the Relic markers manually or re-run `relic sync`.")
		return false
	}

	if starts == 0 && ends == 0 {
		if tracked {
			a.add("managed-blocks", SeverityFail, filePath, "tracked instruction file is missing its `<!-- relic:start -->` / `<!-- relic:end -->` managed block", "Run `relic sync` to restore the managed block or `relic unsync` to stop tracking this file.")
			return false
		}
		return true
	}

	if starts != ends {
		a.add("managed-blocks", SeverityFail, filePath, fmt.Sprintf("unbalanced Relic managed block markers (%d start, %d end)", starts, ends), "Ensure there is exactly one `<!-- relic:start -->` followed by one `<!-- relic:end -->`.")
		return false
	}

	if starts > 1 {
		a.add("managed-blocks", SeverityFail, filePath, fmt.Sprintf("duplicate or nested Relic managed blocks detected (%d blocks)", starts), "Remove duplicate `<!-- relic:start -->` / `<!-- relic:end -->` blocks so only one remains.")
		return false
	}

	startIdx := strings.Index(normalized, relicStartMarker)
	endIdx := strings.Index(normalized, relicEndMarker)
	if endIdx < startIdx {
		a.add("managed-blocks", SeverityFail, filePath, "inverted Relic managed block (`<!-- relic:end -->` appears before `<!-- relic:start -->`)", "Fix the marker order or remove the corrupted markers and re-run `relic sync`.")
		return false
	}

	inner := strings.TrimSpace(normalized[startIdx+len(relicStartMarker) : endIdx])
	if inner == "" {
		a.add("managed-blocks", SeverityFail, filePath, "tampered/empty Relic managed block between `<!-- relic:start -->` and `<!-- relic:end -->`", "Run `relic sync` to repopulate the managed block.")
		return false
	}

	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
