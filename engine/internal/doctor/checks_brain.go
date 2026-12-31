package doctor

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
)

func (a *auditContext) checkBrain(cfg *config.Config) {
	if cfg == nil {
		return
	}
	activeName := strings.TrimSpace(cfg.ActiveBrain)
	if activeName == "" {
		a.add("brain", SeverityWarn, "", "no active brain configured", "Run `relic use <github-url-or-local-path>` to select a brain.")
		a.checkInactiveBrains(cfg, "")
		return
	}

	a.report.ActiveBrain = activeName
	entry, ok := cfg.Brains[activeName]
	if !ok {
		a.add("brain", SeverityFail, activeName, fmt.Sprintf("active brain %q is missing from config.json brains map", activeName), "Run `relic use <github-url-or-local-path>` to repair active brain selection.")
		a.checkInactiveBrains(cfg, activeName)
		return
	}

	localPath := strings.TrimSpace(entry.LocalPath)
	if localPath == "" {
		a.add("brain", SeverityFail, activeName, "active brain entry has an empty local_path", "Re-register the brain with `relic use`.")
		return
	}

	localInfo, err := os.Lstat(localPath)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("brain", SeverityFail, localPath, "active brain path does not exist", "Re-clone or re-register the brain with `relic use`.")
		} else {
			a.add("brain", SeverityFail, localPath, fmt.Sprintf("active brain path is unreadable: %v", err), "Check filesystem permissions on the brain directory.")
		}
		a.checkInactiveBrains(cfg, activeName)
		return
	}

	if localInfo.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", localPath)
		if _, statErr := os.Stat(localPath); statErr != nil {
			a.checkInactiveBrains(cfg, activeName)
			return
		}
	} else if !localInfo.IsDir() {
		a.add("brain", SeverityFail, localPath, "active brain path is not a directory", "")
		a.checkInactiveBrains(cfg, activeName)
		return
	}

	if _, err := os.ReadDir(localPath); err != nil {
		a.add("brain", SeverityFail, localPath, fmt.Sprintf("active brain directory is not readable: %v", err), "Check directory permissions.")
		a.checkInactiveBrains(cfg, activeName)
		return
	}

	brainDir, err := config.ResolveBrainSubdir(localPath, entry.Subpath)
	if err != nil {
		a.add("brain", SeverityFail, localPath, fmt.Sprintf("failed to resolve brain directory: %v", err), "Verify the brain path and subpath configuration.")
	} else {
		a.report.BrainDir = brainDir
		a.activeBrainDir = brainDir

		if info, statErr := os.Lstat(brainDir); statErr != nil {
			a.add("brain", SeverityFail, brainDir, fmt.Sprintf("resolved brain directory is unreadable: %v", statErr), "")
		} else if info.Mode()&os.ModeSymlink != 0 {
			a.recordSymlink("symlinks", brainDir)
		} else {
			// Scan resolved brain directory for symlinks (deduped against RELIC_HOME walk).
			if found := a.scanDirSymlinks("symlinks", brainDir); found == 0 {
				a.add("symlinks", SeverityPass, brainDir, "no broken or unexpected symlinks in active brain", "")
			}

			brain, valErrs, valErr := skill.ValidateBrainDir(brainDir)
			switch {
			case valErr != nil:
				a.add("brain", SeverityFail, brainDir, fmt.Sprintf("failed to read brain structure: %v", valErr), "")
			case len(valErrs) > 0:
				msgs := make([]string, len(valErrs))
				for i, ve := range valErrs {
					msgs[i] = ve.Error()
				}
				a.add("brain", SeverityFail, brainDir, fmt.Sprintf("brain validation failed (%d error(s)): %s", len(valErrs), strings.Join(msgs, "; ")), "Run `relic validate` for details.")
			default:
				a.add("brain", SeverityPass, brainDir, fmt.Sprintf("brain valid (%d skill(s), %d project(s))", len(brain.Skills), len(brain.ProjectNames)), "")
			}
		}
	}

	a.checkBrainGitHealth(entry)
	a.checkInactiveBrains(cfg, activeName)
}

func (a *auditContext) checkBrainGitHealth(entry config.BrainEntry) {
	repoDir := entry.LocalPath
	if !gitops.IsGitRepo(repoDir) {
		if entry.IsRemote {
			a.add("brain-git", SeverityFail, repoDir, "remote brain clone is not a valid git repository", "Re-clone the brain with `relic use`.")
		} else {
			a.add("brain-git", SeverityWarn, repoDir, "local brain directory is not a git repository", "Run `git init` inside your brain directory to enable versioned history and `relic push`.")
		}
		return
	}

	detached, detachErr := gitops.IsDetachedHEAD(repoDir)
	if detachErr != nil {
		a.add("brain-git", SeverityFail, repoDir, fmt.Sprintf("could not inspect git HEAD state: %v", detachErr), "Verify git repository integrity and repo-local git config.")
		return
	}

	dirty, dirtyErr := gitops.DirtyFiles(repoDir)
	if dirtyErr != nil {
		a.add("brain-git", SeverityFail, repoDir, fmt.Sprintf("could not inspect git working tree: %v", dirtyErr), "Verify git repository integrity and repo-local git config.")
		return
	}

	head := gitops.HeadCommit(repoDir)
	branch := gitops.CurrentBranch(repoDir)
	issues := 0

	if detached {
		issues++
		shaDesc := head
		if shaDesc == "" {
			shaDesc = "unknown commit"
		}
		a.add("brain-git", SeverityWarn, repoDir, fmt.Sprintf("brain repository is in detached HEAD state (%s)", shaDesc), "Switch to a branch (e.g. `git switch main`) so updates stay tracked cleanly.")
	} else if entry.Branch != "" && branch != "" && branch != entry.Branch {
		issues++
		a.add("brain-git", SeverityWarn, repoDir, fmt.Sprintf("brain repository is on branch %q, expected %q", branch, entry.Branch), fmt.Sprintf("Run `git -C %s switch %s` or re-run `relic use`.", repoDir, entry.Branch))
	}

	if len(dirty) > 0 {
		issues++
		a.add("brain-git", SeverityWarn, repoDir, fmt.Sprintf("brain working tree is dirty/unpinned (%d uncommitted change(s))", len(dirty)), "Review and commit or discard local changes in the brain repository.")
	}

	if issues == 0 {
		ref := branch
		if ref == "" {
			ref = "unborn branch"
		}
		if head != "" {
			a.add("brain-git", SeverityPass, repoDir, fmt.Sprintf("brain git repository clean at %s (%s)", ref, head), "")
		} else {
			a.add("brain-git", SeverityPass, repoDir, fmt.Sprintf("brain git repository clean (%s)", ref), "")
		}
	}
}

func (a *auditContext) checkInactiveBrains(cfg *config.Config, activeName string) {
	names := make([]string, 0, len(cfg.Brains))
	for name := range cfg.Brains {
		if name == activeName {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := cfg.Brains[name]
		if strings.TrimSpace(entry.LocalPath) == "" {
			a.add("brain", SeverityWarn, name, "registered inactive brain has an empty local_path", "")
			continue
		}
		if _, err := os.Lstat(entry.LocalPath); err != nil {
			if os.IsNotExist(err) {
				a.add("brain", SeverityWarn, entry.LocalPath, fmt.Sprintf("registered inactive brain %q path no longer exists on disk", name), "Remove stale entry or re-register with `relic use`.")
			}
		}
	}
}
