package main

import (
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

func resolveBrainDir(sourceOverride, branchOverride string, forceRefresh bool) (*config.BrainEntry, error) {
	trimmed := strings.TrimSpace(sourceOverride)
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}

	if trimmed != "" {
		parsed, err := config.ParseSource(trimmed, branchOverride)
		if err != nil {
			return nil, err
		}

		var lastPulled time.Time
		if existing, ok := cfg.Brains[parsed.Name]; ok {
			lastPulled = existing.LastPulledAt
		}

		if parsed.IsRemote {
			cloned, pulled, cloneErr := gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
			if cloneErr != nil {
				return nil, cloneErr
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
					return nil, fmt.Errorf("save config: %w", saveErr)
				}
			}
		} else if parsed.Branch != "" && gitops.IsGitRepo(parsed.LocalPath) {
			if err := gitops.SwitchBranch(parsed.LocalPath, parsed.Branch); err != nil {
				return nil, err
			}
		}

		brainDir, err := config.ResolveBrainSubdir(parsed.LocalPath, parsed.Subpath)
		if err != nil {
			return nil, err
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
		}, nil
	}

	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		return nil, err
	}
	if entry.IsRemote && forceRefresh {
		cloned, pulled, cloneErr := gitops.CloneOrPull(entry.CloneURL, entry.LocalPath, entry.Branch, true)
		if cloneErr != nil {
			return nil, cloneErr
		}
		if cloned || pulled {
			entry.LastPulledAt = time.Now().UTC()
			cfg.Brains[entry.Name] = *entry
			if saveErr := config.Save(cfg); saveErr != nil {
				return nil, fmt.Errorf("save config: %w", saveErr)
			}
		}
	}

	brainDir, err := config.ResolveBrainSubdir(entry.LocalPath, entry.Subpath)
	if err != nil {
		return nil, err
	}
	entry.BrainDir = brainDir
	return entry, nil
}

func resolveBrain(sourceOverride, branchOverride string, forceRefresh bool) (*config.BrainEntry, *skill.Brain, error) {
	entry, err := resolveBrainDir(sourceOverride, branchOverride, forceRefresh)
	if err != nil {
		return nil, nil, err
	}
	brain, err := loadAndValidateBrain(entry.EffectiveBrainDir())
	if err != nil {
		return nil, nil, err
	}
	return entry, brain, nil
}

func formatValidationErrors(dir string, valErrs []skill.ValidationError) error {
	msgs := make([]string, len(valErrs))
	for i, ve := range valErrs {
		msgs[i] = ve.Error()
	}
	return fmt.Errorf("validation failed for %s:\n  - %s", dir, strings.Join(msgs, "\n  - "))
}

func loadAndValidateBrain(dir string) (*skill.Brain, error) {
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		return nil, formatValidationErrors(dir, valErrs)
	}
	return brain, nil
}

func loadBrainInstructions(dir string) (*skill.Brain, error) {
	brain, valErrs, err := skill.LoadInstructions(dir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		return nil, formatValidationErrors(dir, valErrs)
	}
	return brain, nil
}

func loadBrainSkills(dir string) (*skill.Brain, error) {
	brain, valErrs, err := skill.LoadSkills(dir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		return nil, formatValidationErrors(dir, valErrs)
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
