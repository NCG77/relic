package skill

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/starter"
)

// InitOptions configures scaffolding a new local skill in a Relic brain.
type InitOptions struct {
	Name        string
	Description string
	Profiles    []string
	License     string
}

// DiscoveredSkill describes a validated skill found inside a source repository or local directory.
type DiscoveredSkill struct {
	Skill   *Skill
	Dir     string
	Subpath string // slash-separated path relative to source repo root ("" for repo root)
	IsRoot  bool
}

// ValidateNameSlug checks that name satisfies Relic's skill slug rules and length limit.
func ValidateNameSlug(name string) error {
	if name == "" {
		return errors.New("skill name is required")
	}
	if utf8.RuneCountInString(name) > MaxNameLength || len(name) > MaxNameLength {
		return fmt.Errorf("skill name %q must be at most %d characters", name, MaxNameLength)
	}
	if !skillNamePattern.MatchString(name) {
		return fmt.Errorf("invalid skill name %q: must contain only lowercase ASCII letters, digits, and single non-leading/non-trailing hyphens", name)
	}
	return nil
}

// InitSkill scaffolds skills/<name>/SKILL.md inside brainDir using os.Root confinement.
func InitSkill(brainDir string, opts InitOptions) (*Skill, string, error) {
	name := strings.TrimSpace(opts.Name)
	if err := ValidateNameSlug(name); err != nil {
		return nil, "", err
	}

	desc := strings.TrimSpace(opts.Description)
	if desc == "" {
		desc = fmt.Sprintf("TODO: describe when and how to use %s.", name)
	}

	var profiles []string
	seenProfiles := make(map[string]bool)
	for _, p := range opts.Profiles {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		if !seenProfiles[trimmed] {
			seenProfiles[trimmed] = true
			profiles = append(profiles, trimmed)
		}
	}

	fm := Frontmatter{
		Name:        name,
		Description: desc,
		License:     strings.TrimSpace(opts.License),
		Profiles:    profiles,
	}

	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return nil, "", fmt.Errorf("marshal frontmatter: %w", err)
	}

	title := formatSkillTitle(name)
	content := fmt.Sprintf("---\n%s---\n\n# %s\n\n%s\n\n## Workflow\n\n1. Inspect the relevant files and context.\n2. Apply the guidelines for this skill.\n3. Verify the result before finishing.\n",
		string(fmBytes), title, desc)

	if len(content) > MaxMarkdownBytes {
		return nil, "", fmt.Errorf("generated SKILL.md exceeds maximum size of %d bytes", MaxMarkdownBytes)
	}

	relSkillDir := filepath.Join("skills", name)
	relSkillFile := filepath.Join(relSkillDir, "SKILL.md")

	parsed, err := Parse(content, name, relSkillFile)
	if err != nil {
		return nil, "", fmt.Errorf("validate generated skill: %w", err)
	}
	if valErrs := ValidateSkill(parsed); len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return nil, "", fmt.Errorf("invalid skill definition: %s", strings.Join(msgs, "; "))
	}

	root, absBrain, err := starter.OpenSafeRoot(brainDir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()

	if err := starter.EnsureDirInRoot(root, absBrain, "skills"); err != nil {
		return nil, "", err
	}
	if info, statErr := root.Lstat(relSkillDir); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("refusing to write through symlinked directory %q", filepath.Join(absBrain, relSkillDir))
		}
		if !info.IsDir() {
			return nil, "", fmt.Errorf("%q exists and is not a directory", filepath.Join(absBrain, relSkillDir))
		}
		if _, fileErr := root.Lstat(relSkillFile); fileErr == nil {
			return nil, "", fmt.Errorf("skill %q already exists at %q", name, filepath.Join(absBrain, relSkillFile))
		}
	} else if !os.IsNotExist(statErr) {
		return nil, "", fmt.Errorf("stat %q: %w", filepath.Join(absBrain, relSkillDir), statErr)
	}

	if err := starter.EnsureDirInRoot(root, absBrain, relSkillDir); err != nil {
		return nil, "", err
	}

	f, err := root.OpenFile(relSkillFile, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return nil, "", fmt.Errorf("create %q: %w", filepath.Join(absBrain, relSkillFile), err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return nil, "", fmt.Errorf("write %q: %w", filepath.Join(absBrain, relSkillFile), err)
	}
	if err := f.Close(); err != nil {
		return nil, "", fmt.Errorf("close %q: %w", filepath.Join(absBrain, relSkillFile), err)
	}

	fullPath := filepath.Join(absBrain, relSkillFile)
	parsed.FilePath = fullPath
	return parsed, fullPath, nil
}

type skillCandidate struct {
	nameHint string // empty for root SKILL.md until parsed
	dir      string
	subpath  string
	isRoot   bool
}

// DiscoverSourceSkills finds and validates skills in repoRoot (optionally constrained to explicitSubpath
// and/or filtered to selectedNames). It rejects symlinks, path traversal, and invalid frontmatter.
func DiscoverSourceSkills(repoRoot, explicitSubpath string, selectedNames []string) ([]DiscoveredSkill, error) {
	realRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve source directory %q: %w", repoRoot, err)
	}
	realRoot = filepath.Clean(realRoot)

	rootInfo, err := os.Stat(realRoot)
	if err != nil {
		return nil, fmt.Errorf("stat source directory %q: %w", repoRoot, err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("source path %q is not a directory", repoRoot)
	}

	var candidates []skillCandidate
	trimmedSub := strings.Trim(strings.TrimSpace(explicitSubpath), "/")
	if trimmedSub != "" {
		targetDir, subErr := resolveSafeSubpath(realRoot, trimmedSub)
		if subErr != nil {
			return nil, subErr
		}
		targetInfo, statErr := os.Lstat(targetDir)
		if statErr != nil {
			return nil, fmt.Errorf("source subpath %q not found: %w", trimmedSub, statErr)
		}
		if targetInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing symlinked source subpath %q", targetDir)
		}
		if !targetInfo.IsDir() {
			return nil, fmt.Errorf("source subpath %q is not a directory", trimmedSub)
		}

		if hasEntry(targetDir, "SKILL.md") {
			candidates = append(candidates, skillCandidate{
				nameHint: filepath.Base(targetDir),
				dir:      targetDir,
				subpath:  filepath.ToSlash(trimmedSub),
				isRoot:   false,
			})
		} else if skillsDir := filepath.Join(targetDir, "skills"); hasDirEntry(skillsDir) {
			nested, nestedErr := listSkillSubdirs(skillsDir, filepath.ToSlash(trimmedSub)+"/skills")
			if nestedErr != nil {
				return nil, nestedErr
			}
			candidates = append(candidates, nested...)
		} else {
			nested, nestedErr := listSkillSubdirs(targetDir, filepath.ToSlash(trimmedSub))
			if nestedErr != nil {
				return nil, nestedErr
			}
			candidates = append(candidates, nested...)
		}
	} else {
		if hasEntry(realRoot, "SKILL.md") {
			candidates = append(candidates, skillCandidate{
				dir:     realRoot,
				subpath: "",
				isRoot:  true,
			})
		}
		skillsDir := filepath.Join(realRoot, "skills")
		if info, statErr := os.Lstat(skillsDir); statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing symlinked skills directory %q", skillsDir)
			}
			if info.IsDir() {
				nested, nestedErr := listSkillSubdirs(skillsDir, "skills")
				if nestedErr != nil {
					return nil, nestedErr
				}
				candidates = append(candidates, nested...)
			}
		}
	}

	if len(candidates) == 0 {
		if trimmedSub != "" {
			return nil, fmt.Errorf("no skills found under %q in %s", trimmedSub, repoRoot)
		}
		return nil, fmt.Errorf("no skills found in %s (expected root SKILL.md or skills/<name>/SKILL.md)", repoRoot)
	}

	// Filter candidates when --skill names were explicitly requested so unrelated broken skills do not block.
	selected := make([]skillCandidate, 0, len(candidates))
	if len(selectedNames) > 0 {
		want := make(map[string]bool, len(selectedNames))
		var orderedWant []string
		for _, n := range selectedNames {
			n = strings.TrimSpace(n)
			if n == "" {
				continue
			}
			if err := ValidateNameSlug(n); err != nil {
				return nil, err
			}
			if !want[n] {
				want[n] = true
				orderedWant = append(orderedWant, n)
			}
		}
		matched := make(map[string]bool, len(want))
		for _, c := range candidates {
			if !c.isRoot {
				if want[c.nameHint] {
					selected = append(selected, c)
					matched[c.nameHint] = true
				}
				continue
			}
			// Root SKILL.md: inspect its frontmatter name to see if it matches.
			parsed, parseErr := validateSourceSkillCandidate(c)
			if parseErr != nil {
				// If root is the only candidate, surface its validation error directly.
				if len(candidates) == 1 {
					return nil, parseErr
				}
				continue
			}
			if want[parsed.Skill.Name] {
				selected = append(selected, c)
				matched[parsed.Skill.Name] = true
			}
		}
		var missing []string
		for _, name := range orderedWant {
			if !matched[name] {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("skill(s) not found in source: %s", strings.Join(missing, ", "))
		}
	} else {
		selected = candidates
	}

	var discovered []DiscoveredSkill
	seenNames := make(map[string]bool, len(selected))
	for _, c := range selected {
		ds, valErr := validateSourceSkillCandidate(c)
		if valErr != nil {
			return nil, valErr
		}
		if seenNames[ds.Skill.Name] {
			return nil, fmt.Errorf("duplicate skill name %q discovered in source", ds.Skill.Name)
		}
		seenNames[ds.Skill.Name] = true
		discovered = append(discovered, ds)
	}

	sort.Slice(discovered, func(i, j int) bool {
		return discovered[i].Skill.Name < discovered[j].Skill.Name
	})
	return discovered, nil
}

// ResolveSourceSkillAtSubpath locates and validates one expected skill in repoRoot using its recorded subpath.
func ResolveSourceSkillAtSubpath(repoRoot, subpath, expectedName string) (*DiscoveredSkill, error) {
	if err := ValidateNameSlug(expectedName); err != nil {
		return nil, err
	}
	trimmed := strings.Trim(strings.TrimSpace(subpath), "/")
	if trimmed != "" {
		discovered, err := DiscoverSourceSkills(repoRoot, trimmed, []string{expectedName})
		if err != nil {
			return nil, err
		}
		return &discovered[0], nil
	}
	discovered, err := DiscoverSourceSkills(repoRoot, "", []string{expectedName})
	if err != nil {
		return nil, err
	}
	return &discovered[0], nil
}

// InstallSkill validates and copies src into <brainDir>/skills/<name>/ using os.Root confinement.
// It refuses to overwrite an existing skill unless force is true, and returns the installed content_hash.
func InstallSkill(brainDir string, src DiscoveredSkill, force bool) (string, error) {
	if src.Skill == nil {
		return "", errors.New("source skill cannot be nil")
	}
	name := src.Skill.Name
	if err := ValidateNameSlug(name); err != nil {
		return "", err
	}

	// Re-validate source directory tree (no symlinks, valid SKILL.md) before modifying brainDir.
	if _, err := validateSourceSkillCandidate(skillCandidate{
		nameHint: name,
		dir:      src.Dir,
		subpath:  src.Subpath,
		isRoot:   src.IsRoot,
	}); err != nil {
		return "", err
	}

	root, absBrain, err := starter.OpenSafeRoot(brainDir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	if err := starter.EnsureDirInRoot(root, absBrain, "skills"); err != nil {
		return "", err
	}

	relTarget := filepath.Join("skills", name)
	existingTarget := false
	if info, statErr := root.Lstat(relTarget); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to overwrite symlinked skill path %q", filepath.Join(absBrain, relTarget))
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%q exists and is not a directory", filepath.Join(absBrain, relTarget))
		}
		if !force {
			return "", fmt.Errorf("skill %q already exists in brain (pass --force to overwrite)", name)
		}
		existingTarget = true
	} else if !os.IsNotExist(statErr) {
		return "", fmt.Errorf("stat %q: %w", filepath.Join(absBrain, relTarget), statErr)
	}

	suffix, err := randomHex(6)
	if err != nil {
		return "", err
	}
	relStage := filepath.Join("skills", fmt.Sprintf(".relic-tmp-%s-%s", name, suffix))
	if err := root.Mkdir(relStage, 0o755); err != nil {
		return "", fmt.Errorf("create staging directory: %w", err)
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = root.RemoveAll(relStage)
		}
	}()

	if err := copySkillTreeToRoot(root, absBrain, src.Dir, relStage); err != nil {
		return "", err
	}

	if existingTarget {
		if err := verifyNoSymlinksInRootDir(root, absBrain, relTarget); err != nil {
			return "", err
		}
		if err := root.RemoveAll(relTarget); err != nil {
			return "", fmt.Errorf("remove existing skill %q: %w", name, err)
		}
	}

	if err := root.Rename(relStage, relTarget); err != nil {
		return "", fmt.Errorf("install skill %q: %w", name, err)
	}
	cleanupStage = false

	return HashSkillDir(filepath.Join(absBrain, relTarget))
}

// RemoveSkill deletes <brainDir>/skills/<name>/ via os.Root (refusing symlinks and out-of-root paths)
// and removes its entry from skills-lock.json if present.
func RemoveSkill(brainDir, name string) (removedLockEntry bool, err error) {
	name = strings.TrimSpace(name)
	if err := ValidateNameSlug(name); err != nil {
		return false, err
	}

	root, absBrain, err := starter.OpenSafeRoot(brainDir)
	if err != nil {
		return false, err
	}
	defer root.Close()

	skillsInfo, err := root.Lstat("skills")
	if err != nil {
		if os.IsNotExist(err) {
			return false, fmt.Errorf("skill %q not found (skills directory does not exist)", name)
		}
		return false, fmt.Errorf("stat skills directory: %w", err)
	}
	if skillsInfo.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to remove from symlinked skills directory %q", filepath.Join(absBrain, "skills"))
	}
	if !skillsInfo.IsDir() {
		return false, fmt.Errorf("%q is not a directory", filepath.Join(absBrain, "skills"))
	}

	relTarget := filepath.Join("skills", name)
	targetInfo, err := root.Lstat(relTarget)
	if err != nil {
		if os.IsNotExist(err) {
			return false, fmt.Errorf("skill %q not found in %q", name, filepath.Join(absBrain, "skills"))
		}
		return false, fmt.Errorf("stat %q: %w", filepath.Join(absBrain, relTarget), err)
	}
	if targetInfo.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to remove symlinked skill %q", filepath.Join(absBrain, relTarget))
	}
	if !targetInfo.IsDir() {
		return false, fmt.Errorf("%q is not a directory", filepath.Join(absBrain, relTarget))
	}

	if err := verifyNoSymlinksInRootDir(root, absBrain, relTarget); err != nil {
		return false, err
	}
	if err := root.RemoveAll(relTarget); err != nil {
		return false, fmt.Errorf("remove skill %q: %w", name, err)
	}

	lf, exists, err := LoadLockfile(absBrain)
	if err != nil {
		return false, err
	}
	if exists {
		if _, tracked := lf.Skills[name]; tracked {
			delete(lf.Skills, name)
			if err := SaveLockfile(absBrain, lf); err != nil {
				return false, err
			}
			removedLockEntry = true
		}
	}
	return removedLockEntry, nil
}

func validateSourceSkillCandidate(c skillCandidate) (DiscoveredSkill, error) {
	dirInfo, err := os.Lstat(c.dir)
	if err != nil {
		return DiscoveredSkill{}, fmt.Errorf("stat skill directory %q: %w", c.dir, err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 {
		return DiscoveredSkill{}, fmt.Errorf("refusing symlinked skill directory %q", c.dir)
	}
	if !dirInfo.IsDir() {
		return DiscoveredSkill{}, fmt.Errorf("skill path %q is not a directory", c.dir)
	}

	// Walk entire source skill tree to reject symlinks and non-regular files (skipping .git).
	err = filepath.WalkDir(c.dir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == c.dir {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink %q inside source skill", path)
		}
		if d.IsDir() {
			return nil
		}
		info, statErr := os.Lstat(path)
		if statErr != nil {
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink %q inside source skill", path)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported non-regular file %q inside source skill", path)
		}
		return nil
	})
	if err != nil {
		return DiscoveredSkill{}, err
	}

	skillPath := filepath.Join(c.dir, "SKILL.md")
	skillInfo, err := os.Lstat(skillPath)
	if err != nil {
		return DiscoveredSkill{}, fmt.Errorf("missing SKILL.md in %q: %w", c.dir, err)
	}
	if skillInfo.Mode()&os.ModeSymlink != 0 {
		return DiscoveredSkill{}, fmt.Errorf("SKILL.md must not be a symlink: %q", skillPath)
	}
	if skillInfo.IsDir() {
		return DiscoveredSkill{}, fmt.Errorf("SKILL.md must be a file, not a directory: %q", skillPath)
	}
	if skillInfo.Size() > MaxMarkdownBytes {
		return DiscoveredSkill{}, fmt.Errorf("SKILL.md in %q exceeds maximum size of %d bytes", c.dir, MaxMarkdownBytes)
	}

	data, err := os.ReadFile(skillPath)
	if err != nil {
		return DiscoveredSkill{}, fmt.Errorf("read %q: %w", skillPath, err)
	}

	parentDirName := filepath.Base(c.dir)
	if c.isRoot {
		// Root SKILL.md lives in a repository directory whose name may differ from frontmatter name.
		parentDirName = ""
	}
	parsed, err := Parse(string(data), parentDirName, skillPath)
	if err != nil {
		return DiscoveredSkill{}, err
	}
	if valErrs := ValidateSkill(parsed); len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return DiscoveredSkill{}, fmt.Errorf("invalid skill %q: %s", skillPath, strings.Join(msgs, "; "))
	}

	return DiscoveredSkill{
		Skill:   parsed,
		Dir:     c.dir,
		Subpath: c.subpath,
		IsRoot:  c.isRoot,
	}, nil
}

func resolveSafeSubpath(realRoot, subpath string) (string, error) {
	if err := config.ValidateSubpath(subpath); err != nil {
		return "", err
	}
	parts := strings.Split(filepath.ToSlash(subpath), "/")
	cur := realRoot
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", fmt.Errorf("source subpath %q not found: %w", subpath, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlinked path segment %q in source subpath %q", part, subpath)
		}
	}
	if !config.IsWithinDir(realRoot, cur) {
		return "", fmt.Errorf("source subpath %q escapes repository root", subpath)
	}
	return cur, nil
}

func listSkillSubdirs(parentDir, parentSubpath string) ([]skillCandidate, error) {
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		return nil, fmt.Errorf("read directory %q: %w", parentDir, err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	var out []skillCandidate
	for _, entry := range entries {
		entryPath := filepath.Join(parentDir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing symlinked entry %q in skills directory", entryPath)
		}
		if !entry.IsDir() {
			continue
		}
		if !hasEntry(entryPath, "SKILL.md") {
			continue
		}
		sub := entry.Name()
		if parentSubpath != "" {
			sub = parentSubpath + "/" + entry.Name()
		}
		out = append(out, skillCandidate{
			nameHint: entry.Name(),
			dir:      entryPath,
			subpath:  sub,
			isRoot:   false,
		})
	}
	return out, nil
}

func copySkillTreeToRoot(root *os.Root, absBrain, srcDir, relStage string) error {
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == srcDir {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q", path)
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		dstRel := filepath.Join(relStage, rel)
		if d.IsDir() {
			return starter.EnsureDirInRoot(root, absBrain, dstRel)
		}
		if err := starter.EnsureDirInRoot(root, absBrain, filepath.Dir(dstRel)); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()

		out, err := root.OpenFile(dstRel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

func verifyNoSymlinksInRootDir(root *os.Root, absBrain, relDir string) error {
	absTarget := filepath.Join(absBrain, relDir)
	return filepath.WalkDir(absTarget, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlinked path %q inside %q", path, absTarget)
		}
		rel, err := filepath.Rel(absBrain, path)
		if err != nil {
			return err
		}
		info, err := root.Lstat(rel)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlinked path %q inside %q", path, absTarget)
		}
		return nil
	})
}

func hasEntry(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func hasDirEntry(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func formatSkillTitle(slug string) string {
	parts := strings.Split(slug, "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
