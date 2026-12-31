package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
)

var (
	configMu             sync.Mutex
	cloneOrPullFunc      = gitops.CloneOrPullContext
	validateBrainDirFunc = skill.ValidateBrainDir
)

func loadConfigLocked() (*config.Config, error) {
	configMu.Lock()
	defer configMu.Unlock()
	return config.Load()
}

func updateConfigLocked(fn func(*config.Config) error) error {
	configMu.Lock()
	defer configMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := fn(cfg); err != nil {
		return err
	}
	return config.Save(cfg)
}

func useSource(raw, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, bool, bool, error) {
	parsed, err := config.ParseSource(raw, branchOverride)
	if err != nil {
		return nil, nil, false, false, err
	}

	cfg, err := loadConfigLocked()
	if err != nil {
		return nil, nil, false, false, err
	}

	var lastPulled time.Time
	if existing, ok := cfg.Brains[parsed.Name]; ok {
		lastPulled = existing.LastPulledAt
	}

	var cloned, pulled bool
	if parsed.IsRemote {
		cloned, pulled, err = cloneOrPullFunc(context.Background(), parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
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
	if err := updateConfigLocked(func(latest *config.Config) error {
		latest.ActiveBrain = entry.Name
		latest.Brains[entry.Name] = entry
		return nil
	}); err != nil {
		return nil, nil, cloned, pulled, err
	}
	return &entry, brain, cloned, pulled, nil
}

func resolveBrain(sourceOverride, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, error) {
	return resolveBrainContext(context.Background(), sourceOverride, branchOverride, forceRefresh)
}

func resolveBrainContext(ctx context.Context, sourceOverride, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	trimmed := strings.TrimSpace(sourceOverride)
	cfg, err := loadConfigLocked()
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
			cloned, pulled, cloneErr := cloneOrPullFunc(ctx, parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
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
				if saveErr := updateConfigLocked(func(latest *config.Config) error {
					latest.Brains[entry.Name] = entry
					return nil
				}); saveErr != nil {
					return nil, nil, fmt.Errorf("save config: %w", saveErr)
				}
			}
		} else if parsed.Branch != "" && gitops.IsGitRepoContext(ctx, parsed.LocalPath) {
			if err := gitops.SwitchBranchContext(ctx, parsed.LocalPath, parsed.Branch); err != nil {
				return nil, nil, err
			}
		}

		if err := ctx.Err(); err != nil {
			return nil, nil, err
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

	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		return nil, nil, err
	}
	if entry.IsRemote && forceRefresh {
		cloned, pulled, cloneErr := cloneOrPullFunc(ctx, entry.CloneURL, entry.LocalPath, entry.Branch, true)
		if cloneErr != nil {
			return nil, nil, cloneErr
		}
		if cloned || pulled {
			entry.LastPulledAt = time.Now().UTC()
			updatedEntry := *entry
			if saveErr := updateConfigLocked(func(latest *config.Config) error {
				latest.Brains[updatedEntry.Name] = updatedEntry
				return nil
			}); saveErr != nil {
				return nil, nil, fmt.Errorf("save config: %w", saveErr)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, err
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

func loadAndValidateBrain(dir string) (*skill.Brain, error) {
	brain, valErrs, err := validateBrainDirFunc(dir)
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
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return nil, fmt.Errorf("resolve directory %q: %w", destDir, err)
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return nil, fmt.Errorf("create brain directory %q: %w", absDest, err)
	}

	realSrc, err := filepath.EvalSymlinks(srcBrainDir)
	if err != nil {
		return nil, fmt.Errorf("resolve source brain %q: %w", srcBrainDir, err)
	}

	var created []string
	copyOne := func(rel string) error {
		srcPath := filepath.Join(realSrc, filepath.FromSlash(rel))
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
		dstPath := filepath.Join(absDest, filepath.FromSlash(rel))
		if _, err := os.Lstat(dstPath); err == nil {
			return nil
		}
		if err := copyRegularFile(srcPath, dstPath); err != nil {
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

func copyRegularFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
