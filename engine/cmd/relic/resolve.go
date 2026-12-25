package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
)

func useSource(raw string) (*config.BrainEntry, *skill.Brain, bool, error) {
	parsed, err := config.ParseSource(raw)
	if err != nil {
		return nil, nil, false, err
	}

	var cloned bool
	if parsed.IsRemote {
		cloned, err = gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath)
		if err != nil {
			return nil, nil, false, err
		}
	}

	brain, err := loadAndValidateBrain(parsed.LocalPath)
	if err != nil {
		return nil, nil, cloned, err
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, nil, cloned, err
	}

	entry := config.BrainEntry{
		Name:      parsed.Name,
		Source:    parsed.Source,
		LocalPath: parsed.LocalPath,
		IsRemote:  parsed.IsRemote,
	}
	cfg.ActiveBrain = entry.Name
	cfg.Brains[entry.Name] = entry

	if err := config.Save(cfg); err != nil {
		return nil, nil, cloned, err
	}
	return &entry, brain, cloned, nil
}

func resolveBrain(sourceOverride string) (*config.BrainEntry, *skill.Brain, error) {
	trimmed := strings.TrimSpace(sourceOverride)
	if trimmed != "" {
		parsed, err := config.ParseSource(trimmed)
		if err != nil {
			return nil, nil, err
		}
		if parsed.IsRemote {
			if _, err := gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath); err != nil {
				return nil, nil, err
			}
		}
		brain, err := loadAndValidateBrain(parsed.LocalPath)
		if err != nil {
			return nil, nil, err
		}
		return &config.BrainEntry{
			Name:      parsed.Name,
			Source:    parsed.Source,
			LocalPath: parsed.LocalPath,
			IsRemote:  parsed.IsRemote,
		}, brain, nil
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		return nil, nil, err
	}
	brain, err := loadAndValidateBrain(entry.LocalPath)
	if err != nil {
		return nil, nil, err
	}
	return entry, brain, nil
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

func scaffoldBrain(dir string) ([]string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve directory %q: %w", dir, err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create brain directory %q: %w", absDir, err)
	}

	files := map[string]string{
		filepath.Join(absDir, "AGENTS.md"): `# Engineering Standards

Write clean, modular, self-documenting code.

## Core Principles

- Keep functions small and single-purpose with shallow nesting.
- Validate inputs explicitly at system boundaries.
- Run tests, linters, and type-checks before finishing a task.
`,
		filepath.Join(absDir, "STYLE.md"): `# Personal Coding Style

Customize this file with your personal preferences and conventions.

## General

- Prefer early returns over deeply nested conditionals.

## Error Handling

- Return explicit errors with context rather than swallowing failures.
`,
		filepath.Join(absDir, "skills", "code-review", "SKILL.md"): `---
name: code-review
description: Review diffs for correctness, edge cases, and adherence to personal coding style.
profiles:
  - review
---

# Code Review

1. Verify edge cases, error handling, and input validation.
2. Check that new code follows STYLE.md and AGENTS.md conventions.
3. Keep feedback concise and actionable.
`,
	}

	var created []string
	for path, content := range files {
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create directory for %q: %w", path, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return nil, fmt.Errorf("write %q: %w", path, err)
		}
		rel, _ := filepath.Rel(absDir, path)
		created = append(created, rel)
	}
	return created, nil
}
