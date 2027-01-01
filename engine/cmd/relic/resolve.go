package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/starter"
)

func useSource(raw, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, bool, bool, error) {
	parsed, err := config.ParseSource(raw, branchOverride)
	if err != nil {
		return nil, nil, false, false, err
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, nil, false, false, err
	}

	var lastPulled time.Time
	if existing, ok := cfg.Brains[parsed.Name]; ok {
		lastPulled = existing.LastPulledAt
	}

	var cloned, pulled bool
	if parsed.IsRemote {
		cloned, pulled, err = gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
		if err != nil {
			return nil, nil, false, false, err
		}
		if cloned || pulled {
			lastPulled = time.Now().UTC()
		}
	} else if parsed.Branch != "" && gitops.IsGitRepo(parsed.LocalPath) {
		if err := gitops.SwitchBranch(parsed.LocalPath, parsed.Branch); err != nil {
			return nil, nil, false, false, err
		}
	}

	brainDir, err := config.ResolveBrainSubdir(parsed.LocalPath, parsed.Subpath)
	if err != nil {
		return nil, nil, cloned, pulled, err
	}

	brain, err := loadAndValidateBrain(brainDir)
	if err != nil {
		return nil, nil, cloned, pulled, err
	}

	entry := config.BrainEntry{
		Name:         parsed.Name,
		Source:       parsed.Source,
		CloneURL:     parsed.CloneURL,
		LocalPath:    parsed.LocalPath,
		BrainDir:     brainDir,
		Branch:       parsed.Branch,
		Subpath:      parsed.Subpath,
		IsRemote:     parsed.IsRemote,
		LastPulledAt: lastPulled,
	}
	cfg.ActiveBrain = entry.Name
	cfg.Brains[entry.Name] = entry

	if err := config.Save(cfg); err != nil {
		return nil, nil, cloned, pulled, err
	}
	return &entry, brain, cloned, pulled, nil
}

type resolveOptions struct {
	ReadOnly bool
}

func resolveBrain(sourceOverride, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, error) {
	return resolveBrainWithOptions(sourceOverride, branchOverride, forceRefresh, resolveOptions{})
}

func resolveBrainWithOptions(sourceOverride, branchOverride string, forceRefresh bool, opts resolveOptions) (*config.BrainEntry, *skill.Brain, error) {
	if opts.ReadOnly && forceRefresh {
		return nil, nil, errors.New("refresh=true is not permitted in read-only mode; run `relic pull` to update your cached brain")
	}

	trimmed := strings.TrimSpace(sourceOverride)
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}

	if trimmed != "" {
		parsed, err := config.ParseSource(trimmed, branchOverride)
		if err != nil {
			return nil, nil, err
		}

		var lastPulled time.Time
		if existing, ok := cfg.Brains[parsed.Name]; ok {
			lastPulled = existing.LastPulledAt
		}

		if parsed.IsRemote {
			if opts.ReadOnly {
				info, statErr := os.Stat(parsed.LocalPath)
				if statErr != nil || !info.IsDir() {
					useCmd := formatRelicUseCommand(trimmed, branchOverride, parsed)
					return nil, nil, fmt.Errorf("remote source %q is not cached locally and cannot be cloned in read-only mode; run `%s` to cache it locally first", parsed.Source, useCmd)
				}
			} else {
				cloned, pulled, cloneErr := gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
				if cloneErr != nil {
					return nil, nil, cloneErr
				}
				if cloned || pulled {
					lastPulled = time.Now().UTC()
					entry := config.BrainEntry{
						Name:         parsed.Name,
						Source:       parsed.Source,
						CloneURL:     parsed.CloneURL,
						LocalPath:    parsed.LocalPath,
						Branch:       parsed.Branch,
						Subpath:      parsed.Subpath,
						IsRemote:     true,
						LastPulledAt: lastPulled,
					}
					if brainDir, subErr := config.ResolveBrainSubdir(parsed.LocalPath, parsed.Subpath); subErr == nil {
						entry.BrainDir = brainDir
					}
					cfg.Brains[entry.Name] = entry
					if saveErr := config.Save(cfg); saveErr != nil {
						return nil, nil, fmt.Errorf("save config: %w", saveErr)
					}
				}
			}
		} else if parsed.Branch != "" && gitops.IsGitRepo(parsed.LocalPath) {
			if err := checkOrSwitchLocalBranch(parsed.LocalPath, parsed.Branch, opts.ReadOnly); err != nil {
				return nil, nil, err
			}
		}

		brainDir, err := config.ResolveBrainSubdir(parsed.LocalPath, parsed.Subpath)
		if err != nil {
			return nil, nil, err
		}
		brain, err := loadAndValidateBrain(brainDir)
		if err != nil {
			return nil, nil, err
		}
		return &config.BrainEntry{
			Name:         parsed.Name,
			Source:       parsed.Source,
			CloneURL:     parsed.CloneURL,
			LocalPath:    parsed.LocalPath,
			BrainDir:     brainDir,
			Branch:       parsed.Branch,
			Subpath:      parsed.Subpath,
			IsRemote:     parsed.IsRemote,
			LastPulledAt: lastPulled,
		}, brain, nil
	}

	branch := strings.TrimSpace(branchOverride)
	if err := config.ValidateBranch(branch); err != nil {
		return nil, nil, err
	}

	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		return nil, nil, err
	}
	if branch != "" {
		if entry.IsRemote {
			if entry.Branch != branch && strings.TrimSpace(entry.Source) != "" {
				return resolveBrainWithOptions(entry.Source, branch, forceRefresh, opts)
			}
		} else if gitops.IsGitRepo(entry.LocalPath) {
			if err := checkOrSwitchLocalBranch(entry.LocalPath, branch, opts.ReadOnly); err != nil {
				return nil, nil, err
			}
		}
	}
	if entry.IsRemote && forceRefresh {
		cloned, pulled, cloneErr := gitops.CloneOrPull(entry.CloneURL, entry.LocalPath, entry.Branch, true)
		if cloneErr != nil {
			return nil, nil, cloneErr
		}
		if cloned || pulled {
			entry.LastPulledAt = time.Now().UTC()
			cfg.Brains[entry.Name] = *entry
			if saveErr := config.Save(cfg); saveErr != nil {
				return nil, nil, fmt.Errorf("save config: %w", saveErr)
			}
		}
	}

	brainDir, err := config.ResolveBrainSubdir(entry.LocalPath, entry.Subpath)
	if err != nil {
		return nil, nil, err
	}
	entry.BrainDir = brainDir

	brain, err := loadAndValidateBrain(brainDir)
	if err != nil {
		return nil, nil, err
	}
	return entry, brain, nil
}

func formatRelicUseCommand(rawSource, branchOverride string, parsed *config.ParsedSource) string {
	if strings.TrimSpace(branchOverride) != "" {
		if strings.Contains(rawSource, "/tree/") || strings.Contains(rawSource, "@") {
			return fmt.Sprintf("relic use %s", parsed.Source)
		}
		return fmt.Sprintf("relic use %s --branch %s", rawSource, parsed.Branch)
	}
	return fmt.Sprintf("relic use %s", rawSource)
}

func checkOrSwitchLocalBranch(localPath, branch string, readOnly bool) error {
	if readOnly {
		current := gitops.CurrentBranch(localPath)
		if current != branch {
			if current == "" {
				return fmt.Errorf("local Git repository %q is in detached HEAD state (requested branch %q) and cannot switch branches in read-only mode; run `git -C %s switch %s` or `relic use %s --branch %s` first", localPath, branch, localPath, branch, localPath, branch)
			}
			return fmt.Errorf("local Git repository %q is on branch %q (requested %q) and cannot switch branches in read-only mode; run `git -C %s switch %s` or `relic use %s --branch %s` first", localPath, current, branch, localPath, branch, localPath, branch)
		}
		return nil
	}
	return gitops.SwitchBranch(localPath, branch)
}

func loadAndValidateBrain(dir string) (*skill.Brain, error) {
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return nil, fmt.Errorf("validation failed for %s:\n  - %s", dir, strings.Join(msgs, "\n  - "))
	}
	return brain, nil
}

// copyBrainBlueprint copies AGENTS.md, STYLE.md (if present), and skills/ from srcBrainDir into destDir
// without copying .git metadata, overwriting existing files, or following symlinks.
func copyBrainBlueprint(srcBrainDir, destDir string) ([]string, error) {
	destRoot, absDest, err := starter.OpenSafeRoot(destDir)
	if err != nil {
		return nil, err
	}
	defer destRoot.Close()

	realSrc, err := filepath.EvalSymlinks(srcBrainDir)
	if err != nil {
		return nil, fmt.Errorf("resolve source brain %q: %w", srcBrainDir, err)
	}

	var created []string
	copyOne := func(rel string) error {
		relPath := filepath.FromSlash(rel)
		srcPath := filepath.Join(realSrc, relPath)
		info, statErr := os.Lstat(srcPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return nil
			}
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q", srcPath)
		}
		if err := starter.EnsureDirInRoot(destRoot, absDest, filepath.Dir(relPath)); err != nil {
			return err
		}
		dstInfo, dstErr := destRoot.Lstat(relPath)
		if dstErr == nil {
			if dstInfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to write through symlink %q", filepath.Join(absDest, relPath))
			}
			return nil
		}
		if !os.IsNotExist(dstErr) {
			return fmt.Errorf("stat %q: %w", filepath.Join(absDest, relPath), dstErr)
		}
		if err := copyRegularFile(destRoot, absDest, srcPath, relPath); err != nil {
			return err
		}
		created = append(created, rel)
		return nil
	}

	if err := copyOne("AGENTS.md"); err != nil {
		return nil, err
	}
	if err := copyOne("STYLE.md"); err != nil {
		return nil, err
	}

	skillsSrc := filepath.Join(realSrc, "skills")
	if info, statErr := os.Lstat(skillsSrc); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to copy symlinked skills directory %q", skillsSrc)
		}
		if info.IsDir() {
			err = filepath.WalkDir(skillsSrc, func(path string, d os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.Type()&os.ModeSymlink != 0 {
					return fmt.Errorf("refusing to copy symlink %q", path)
				}
				if d.IsDir() {
					return nil
				}
				rel, relErr := filepath.Rel(realSrc, path)
				if relErr != nil {
					return relErr
				}
				return copyOne(filepath.ToSlash(rel))
			})
			if err != nil {
				return nil, err
			}
		}
	}

	sort.Strings(created)
	return created, nil
}

func copyRegularFile(destRoot *os.Root, destDir, src, rel string) error {
	if err := starter.EnsureDirInRoot(destRoot, destDir, filepath.Dir(rel)); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := destRoot.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
