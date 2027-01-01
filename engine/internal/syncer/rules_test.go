package syncer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
)

func TestSyncScopedRules_CursorClaudeAndNestedAgents(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Root Brain\n\nGlobal instructions.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n",
		"rules/go-tests.md": "---\ndescription: Go testing conventions\nglobs:\n  - \"**/*.go\"\nalwaysApply: false\n---\n\n# Go Tests\n\nAlways use table-driven tests.\n",
		"rules/api-service.md": "---\ndescription: API service rules\nsubdir: services/api\n---\n\n# API Service\n\nValidate all request payloads.\n",
		"rules/api-auth.md": "---\ndescription: API auth rules\nsubdir: services/api/\npaths:\n  - \"services/api/**/*.go\"\nalwaysApply: true\n---\n\n# API Auth\n\nEnforce JWT verification.\n",
		"rules/missing-dir.md": "---\ndescription: Missing subdir rule\nsubdir: services/nonexistent\n---\n\n# Missing\n\nShould not create directory.\n",
	})

	projectDir := t.TempDir()
	apiDir := filepath.Join(projectDir, "services", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existingNested := "# Existing API Notes\n\nKeep this user content.\n"
	writeTestFile(t, filepath.Join(apiDir, "AGENTS.md"), existingNested)

	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}

	// Verify Cursor scoped rule with alwaysApply: false and globs.
	cursorGoPath := filepath.Join(projectDir, ".cursor", "rules", "relic-go-tests.mdc")
	cursorGoBytes, err := os.ReadFile(cursorGoPath)
	if err != nil {
		t.Fatalf("read %s: %v", cursorGoPath, err)
	}
	cursorGo := string(cursorGoBytes)
	if !strings.Contains(cursorGo, "description: Go testing conventions") ||
		!strings.Contains(cursorGo, "alwaysApply: false") ||
		!strings.Contains(cursorGo, "**/*.go") ||
		!strings.Contains(cursorGo, "Always use table-driven tests.") {
		t.Fatalf("unexpected Cursor rule content:\n%s", cursorGo)
	}

	// Verify Cursor rule with alwaysApply: true.
	cursorAuthPath := filepath.Join(projectDir, ".cursor", "rules", "relic-api-auth.mdc")
	cursorAuthBytes, err := os.ReadFile(cursorAuthPath)
	if err != nil {
		t.Fatalf("read %s: %v", cursorAuthPath, err)
	}
	if !strings.Contains(string(cursorAuthBytes), "alwaysApply: true") {
		t.Fatalf("expected alwaysApply: true in %s:\n%s", cursorAuthPath, string(cursorAuthBytes))
	}

	// Verify Claude rule with paths frontmatter when globs/paths set.
	claudeGoPath := filepath.Join(projectDir, ".claude", "rules", "relic-go-tests.md")
	claudeGoBytes, err := os.ReadFile(claudeGoPath)
	if err != nil {
		t.Fatalf("read %s: %v", claudeGoPath, err)
	}
	claudeGo := string(claudeGoBytes)
	if !strings.HasPrefix(claudeGo, "---\npaths:\n") ||
		!strings.Contains(claudeGo, "**/*.go") ||
		!strings.Contains(claudeGo, "Always use table-driven tests.") {
		t.Fatalf("unexpected Claude rule content:\n%s", claudeGo)
	}

	// Verify Claude rule without globs/paths has no frontmatter.
	claudeApiPath := filepath.Join(projectDir, ".claude", "rules", "relic-api-service.md")
	claudeApiBytes, err := os.ReadFile(claudeApiPath)
	if err != nil {
		t.Fatalf("read %s: %v", claudeApiPath, err)
	}
	if strings.HasPrefix(string(claudeApiBytes), "---\n") {
		t.Fatalf("expected no frontmatter for unconditional Claude rule:\n%s", string(claudeApiBytes))
	}

	// Verify nested services/api/AGENTS.md preserves user content and groups rules in sorted order (api-auth before api-service).
	nestedPath := filepath.Join(apiDir, "AGENTS.md")
	nestedBytes, err := os.ReadFile(nestedPath)
	if err != nil {
		t.Fatalf("read %s: %v", nestedPath, err)
	}
	nested := string(nestedBytes)
	if !strings.Contains(nested, "Keep this user content.") ||
		!strings.Contains(nested, relicStartMarker) ||
		!strings.Contains(nested, relicEndMarker) {
		t.Fatalf("nested AGENTS.md missing user content or markers:\n%s", nested)
	}
	authIdx := strings.Index(nested, "Enforce JWT verification.")
	svcIdx := strings.Index(nested, "Validate all request payloads.")
	if authIdx < 0 || svcIdx < 0 || authIdx >= svcIdx {
		t.Fatalf("expected api-auth before api-service in nested AGENTS.md:\n%s", nested)
	}

	// Verify missing subdir was NOT created and produced a warning.
	if _, err := os.Stat(filepath.Join(projectDir, "services", "nonexistent")); !os.IsNotExist(err) {
		t.Fatal("Sync must not automatically create missing subdir")
	}
	if len(res.SkippedRules) != 1 || !strings.Contains(res.SkippedRules[0], "services/nonexistent") {
		t.Fatalf("expected SkippedRules warning for missing subdir, got: %v", res.SkippedRules)
	}

	// Verify sync-state.json recorded hashes for scoped rule files.
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatalf("LoadSyncState() error: %v", err)
	}
	rec := st.Targets["project:"+filepath.Clean(projectDir)]
	for _, tracked := range []string{cursorGoPath, claudeGoPath, cursorAuthPath, claudeApiPath} {
		if rec.FileHashes[filepath.Clean(tracked)] == "" {
			t.Errorf("expected SHA-256 hash recorded for %s", tracked)
		}
	}
	if !slices.Contains(rec.InstructionFiles, nestedPath) {
		t.Errorf("expected nested AGENTS.md %s in SyncRecord.InstructionFiles", nestedPath)
	}
}

func TestSyncScopedRules_DryRunAndExclude(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Root Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"rules/go-tests.md": "---\ndescription: Go tests\nglobs: [\"**/*.go\"]\n---\n\n# Go Tests\n",
		"rules/api-service.md": "---\ndescription: API\nsubdir: services/api\n---\n\n# API\n",
	})

	repoDir := t.TempDir()
	cmd := exec.Command("git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "services", "api"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Dry-run must list all planned files and exclude entries without modifying disk or sync-state.
	dryRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: repoDir, Exclude: true, DryRun: true})
	if err != nil {
		t.Fatalf("Sync(DryRun) error: %v", err)
	}
	for _, want := range []string{
		filepath.Join(repoDir, ".cursor", "rules", "relic-go-tests.mdc"),
		filepath.Join(repoDir, ".claude", "rules", "relic-go-tests.md"),
		filepath.Join(repoDir, "services", "api", "AGENTS.md"),
	} {
		if !slices.Contains(dryRes.InstructionFiles, want) {
			t.Errorf("dry-run InstructionFiles missing %s: %v", want, dryRes.InstructionFiles)
		}
		if _, err := os.Stat(want); !os.IsNotExist(err) {
			t.Errorf("dry-run must not write %s", want)
		}
	}
	for _, wantEx := range []string{
		".cursor/rules/relic-go-tests.mdc",
		".claude/rules/relic-go-tests.md",
		"services/api/AGENTS.md",
	} {
		if !slices.Contains(dryRes.ExcludeEntries, wantEx) {
			t.Errorf("dry-run ExcludeEntries missing %s: %v", wantEx, dryRes.ExcludeEntries)
		}
	}
	stPath, _ := config.SyncStatePath()
	if _, err := os.Stat(stPath); !os.IsNotExist(err) {
		t.Fatal("dry-run must not create sync-state.json")
	}

	// Real sync with --exclude writes .git/info/exclude.
	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: repoDir, Exclude: true})
	if err != nil {
		t.Fatalf("Sync(Exclude) error: %v", err)
	}
	exBytes, err := os.ReadFile(res.ExcludeFile)
	if err != nil {
		t.Fatalf("read exclude file: %v", err)
	}
	exText := string(exBytes)
	for _, wantEx := range []string{
		".cursor/rules/relic-go-tests.mdc",
		".claude/rules/relic-go-tests.md",
		"services/api/AGENTS.md",
	} {
		if !strings.Contains(exText, wantEx) {
			t.Errorf(".git/info/exclude missing %s:\n%s", wantEx, exText)
		}
	}
}

func TestSyncScopedRules_ProfileFilteringAndStalePruning(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Root Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\nprofiles: [backend]\n---\n\n# Alpha\n",
		"rules/go-tests.md": "---\ndescription: Go tests\nglobs: [\"**/*.go\"]\nprofiles: [backend]\n---\n\n# Go\n",
		"rules/ts-lint.md": "---\ndescription: TS lint\nglobs: [\"**/*.ts\"]\nprofiles: [frontend]\n---\n\n# TS\n",
		"rules/api-sub.md": "---\ndescription: API sub\nsubdir: services/api\nprofiles: [frontend]\n---\n\n# API Sub\n",
	})

	projectDir := t.TempDir()
	apiDir := filepath.Join(projectDir, "services", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(apiDir, "AGENTS.md"), "# User API Doc\n")

	// Initial sync with all profiles.
	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	// Locally modify .claude/rules/relic-ts-lint.md so pruning must skip it.
	claudeTsPath := filepath.Join(projectDir, ".claude", "rules", "relic-ts-lint.md")
	writeTestFile(t, claudeTsPath, "# Local user edit\n")

	// Re-sync with --profile backend: ts-lint (unmodified Cursor file) and api-sub (nested block) should be pruned,
	// while modified claudeTsPath must be preserved.
	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Profile: "backend"})
	if err != nil {
		t.Fatalf("re-Sync(Profile=backend) error: %v", err)
	}

	cursorTsPath := filepath.Join(projectDir, ".cursor", "rules", "relic-ts-lint.mdc")
	if _, err := os.Stat(cursorTsPath); !os.IsNotExist(err) {
		t.Errorf("expected unmodified stale rule %s to be pruned", cursorTsPath)
	}
	if !slices.Contains(res.PrunedFiles, cursorTsPath) {
		t.Errorf("expected %s in PrunedFiles, got %v", cursorTsPath, res.PrunedFiles)
	}

	// Modified Claude file must be preserved and reported in SkippedRules.
	gotClaudeTs, err := os.ReadFile(claudeTsPath)
	if err != nil || string(gotClaudeTs) != "# Local user edit\n" {
		t.Fatalf("modified stale rule %s was not preserved: %q err=%v", claudeTsPath, string(gotClaudeTs), err)
	}
	if len(res.SkippedRules) == 0 {
		t.Fatal("expected SkippedRules warning for modified stale rule")
	}

	// Nested services/api/AGENTS.md must have Relic block stripped while preserving user doc.
	nestedBytes, err := os.ReadFile(filepath.Join(apiDir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read nested AGENTS.md: %v", err)
	}
	if strings.Contains(string(nestedBytes), relicStartMarker) || !strings.Contains(string(nestedBytes), "# User API Doc") {
		t.Fatalf("expected Relic block pruned and user doc preserved, got:\n%s", string(nestedBytes))
	}
}

func TestUnsyncScopedRules_HashVerificationAndNestedCleanup(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Root Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"rules/go-tests.md": "---\ndescription: Go tests\nglobs: [\"**/*.go\"]\n---\n\n# Go\n",
		"rules/api-service.md": "---\ndescription: API\nsubdir: services/api\n---\n\n# API\n",
	})

	repoDir := t.TempDir()
	cmd := exec.Command("git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}
	apiDir := filepath.Join(repoDir, "services", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedPath := filepath.Join(apiDir, "AGENTS.md")
	writeTestFile(t, nestedPath, "# Keep My Subproject Notes\n")

	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: repoDir, Exclude: true}); err != nil {
		t.Fatalf("Sync() error: %v", err)
	}

	// Modify .claude/rules/relic-go-tests.md locally.
	claudeGoPath := filepath.Join(repoDir, ".claude", "rules", "relic-go-tests.md")
	writeTestFile(t, claudeGoPath, "# Locally edited rule\n")

	unsyncRes, err := Unsync(Options{Scope: ScopeProject, TargetDir: repoDir})
	if err != nil {
		t.Fatalf("Unsync() error: %v", err)
	}

	// Unmodified Cursor scoped rule must be deleted.
	cursorGoPath := filepath.Join(repoDir, ".cursor", "rules", "relic-go-tests.mdc")
	if _, err := os.Stat(cursorGoPath); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted by Unsync", cursorGoPath)
	}
	if !slices.Contains(unsyncRes.RemovedFiles, cursorGoPath) {
		t.Errorf("expected %s in RemovedFiles, got %v", cursorGoPath, unsyncRes.RemovedFiles)
	}

	// Modified Claude scoped rule must be preserved and reported with hash mismatch.
	gotClaude, err := os.ReadFile(claudeGoPath)
	if err != nil || string(gotClaude) != "# Locally edited rule\n" {
		t.Fatalf("modified rule %s was deleted or altered: %q err=%v", claudeGoPath, string(gotClaude), err)
	}
	foundMismatch := false
	for _, s := range unsyncRes.SkippedFiles {
		if strings.Contains(s, claudeGoPath) && strings.Contains(s, "hash mismatch") {
			foundMismatch = true
			break
		}
	}
	if !foundMismatch {
		t.Fatalf("expected hash mismatch report for %s in SkippedFiles, got %v", claudeGoPath, unsyncRes.SkippedFiles)
	}

	// Nested AGENTS.md must have Relic block stripped and user content preserved.
	gotNested, err := os.ReadFile(nestedPath)
	if err != nil {
		t.Fatalf("read nested AGENTS.md: %v", err)
	}
	if strings.Contains(string(gotNested), relicStartMarker) || strings.TrimSpace(string(gotNested)) != "# Keep My Subproject Notes" {
		t.Fatalf("unexpected nested AGENTS.md after unsync:\n%s", string(gotNested))
	}
	if !slices.Contains(unsyncRes.CleanedFiles, nestedPath) {
		t.Errorf("expected %s in CleanedFiles, got %v", nestedPath, unsyncRes.CleanedFiles)
	}
	if !unsyncRes.ExcludeCleaned {
		t.Error("expected .git/info/exclude to be cleaned")
	}
}

func TestSyncScopedRules_RejectsSymlinkSubdir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test skipped on Windows")
	}
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Root Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"rules/api-service.md": "---\ndescription: API\nsubdir: services/api\n---\n\n# API\n",
	})

	projectDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, "services"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(projectDir, "services", "api")); err != nil {
		t.Fatal(err)
	}

	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error for symlinked subdir, got: %v", err)
	}
}
