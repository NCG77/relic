package compiler

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/project"
	"github.com/NCG77/relic/engine/internal/skill"
)

// CompileResult reports the validated Brain and generated output file paths.
type CompileResult struct {
	Brain        *skill.Brain
	OutDir       string
	BrainFull    string
	LLMsTxt      string
	ProfileFiles map[string]string
	ProjectFiles map[string]string
	SkillDirs    map[string]string
}

// Compile validates brainDir and writes brain-full.md, llms.txt, skills/<name>/, profiles/*.md, and projects/*.md into outDir.
func Compile(brainDir, outDir string) (*CompileResult, error) {
	if strings.TrimSpace(outDir) == "" {
		outDir = "dist"
	}

	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return nil, fmt.Errorf("brain validation failed with %d error(s):\n  - %s", len(valErrs), strings.Join(msgs, "\n  - "))
	}

	skillFileLists := make(map[string][]string, len(brain.Skills))
	for _, s := range brain.Skills {
		files, collectErr := skill.CollectSafeSkillFiles(filepath.Dir(s.FilePath))
		if collectErr != nil {
			return nil, fmt.Errorf("collect skill %q files: %w", s.Name, collectErr)
		}
		skillFileLists[s.Name] = files
	}

	if err := ensureSafeOutDir(outDir); err != nil {
		return nil, fmt.Errorf("create output directory %q: %w", outDir, err)
	}
	outRoot, err := os.OpenRoot(outDir)
	if err != nil {
		return nil, fmt.Errorf("open output directory %q: %w", outDir, err)
	}
	defer outRoot.Close()

	activeSkills := filterActiveSkills(brain.Skills)
	profileMap := groupByProfile(activeSkills)

	profileNames := make([]string, 0, len(profileMap))
	for name := range profileMap {
		profileNames = append(profileNames, name)
	}
	sort.Strings(profileNames)

	combinedInstructions := brain.CombinedInstructions()
	brainFullContent := renderCompiledBundle(combinedInstructions, activeSkills)
	brainFullPath := filepath.Join(outDir, "brain-full.md")
	if err := writeOutputFile(outRoot, outDir, "brain-full.md", brainFullContent); err != nil {
		return nil, fmt.Errorf("write %q: %w", brainFullPath, err)
	}

	profileFiles := make(map[string]string, len(profileNames))
	keepProfileFiles := make(map[string]bool, len(profileNames))
	if len(profileNames) > 0 {
		profilesDir := filepath.Join(outDir, "profiles")
		if err := ensureSafeSubdir(outRoot, outDir, "profiles"); err != nil {
			return nil, fmt.Errorf("create profiles directory %q: %w", profilesDir, err)
		}
		for _, profile := range profileNames {
			content := renderCompiledBundle(combinedInstructions, profileMap[profile])
			fileName := profile + ".md"
			relPath := filepath.Join("profiles", fileName)
			profilePath := filepath.Join(profilesDir, fileName)
			if err := writeOutputFile(outRoot, outDir, relPath, content); err != nil {
				return nil, fmt.Errorf("write %q: %w", profilePath, err)
			}
			profileFiles[profile] = profilePath
			keepProfileFiles[fileName] = true
		}
	}
	if err := pruneMarkdownDir(outRoot, outDir, "profiles", keepProfileFiles); err != nil {
		return nil, fmt.Errorf("prune profiles directory: %w", err)
	}

	projectSlugs, err := project.List(brain.Dir)
	if err != nil {
		return nil, err
	}
	projectFiles := make(map[string]string, len(projectSlugs))
	keepProjectFiles := make(map[string]bool, len(projectSlugs))
	var compiledProjects []string
	if len(projectSlugs) > 0 {
		projectsOutDir := filepath.Join(outDir, "projects")
		projectsDirReady := false
		for _, slug := range projectSlugs {
			projCtx, exists, readErr := project.Read(brain.Dir, slug)
			if readErr != nil {
				return nil, readErr
			}
			if !exists || !projCtx.HasContent() {
				continue
			}
			if !projectsDirReady {
				if err := ensureSafeSubdir(outRoot, outDir, "projects"); err != nil {
					return nil, fmt.Errorf("create projects output directory %q: %w", projectsOutDir, err)
				}
				projectsDirReady = true
			}
			bundle := project.RenderBundle(combinedInstructions, projCtx, true)
			fileName := slug + ".md"
			relPath := filepath.Join("projects", fileName)
			outPath := filepath.Join(projectsOutDir, fileName)
			if err := writeOutputFile(outRoot, outDir, relPath, bundle); err != nil {
				return nil, fmt.Errorf("write %q: %w", outPath, err)
			}
			projectFiles[slug] = outPath
			keepProjectFiles[fileName] = true
			compiledProjects = append(compiledProjects, slug)
		}
	}
	sort.Strings(compiledProjects)
	if err := pruneMarkdownDir(outRoot, outDir, "projects", keepProjectFiles); err != nil {
		return nil, fmt.Errorf("prune projects directory: %w", err)
	}

	skillDirs := make(map[string]string, len(brain.Skills))
	expectedSkillFiles := make(map[string]map[string]bool, len(brain.Skills))
	if len(brain.Skills) > 0 {
		skillsOutDir := filepath.Join(outDir, "skills")
		if err := ensureSafeSubdir(outRoot, outDir, "skills"); err != nil {
			return nil, fmt.Errorf("create skills output directory %q: %w", skillsOutDir, err)
		}
		for _, s := range brain.Skills {
			skillSrcDir := filepath.Dir(s.FilePath)
			skillRelDir := filepath.Join("skills", s.Name)
			if err := ensureSafeSubdir(outRoot, outDir, skillRelDir); err != nil {
				return nil, fmt.Errorf("create skill output directory %q: %w", filepath.Join(outDir, skillRelDir), err)
			}
			files := skillFileLists[s.Name]
			keepFiles := make(map[string]bool, len(files))
			for _, relSlash := range files {
				relNative := filepath.FromSlash(relSlash)
				targetRel := filepath.Join(skillRelDir, relNative)
				if parentRel := filepath.Dir(targetRel); parentRel != skillRelDir {
					if err := ensureSafeSubdirPath(outRoot, outDir, parentRel); err != nil {
						return nil, fmt.Errorf("create skill asset directory %q: %w", filepath.Join(outDir, parentRel), err)
					}
				}
				srcPath := filepath.Join(skillSrcDir, relNative)
				data, readErr := os.ReadFile(srcPath)
				if readErr != nil {
					return nil, fmt.Errorf("read skill file %q: %w", srcPath, readErr)
				}
				if err := writeOutputBytes(outRoot, outDir, targetRel, data); err != nil {
					return nil, fmt.Errorf("write %q: %w", filepath.Join(outDir, targetRel), err)
				}
				keepFiles[relSlash] = true
			}
			skillDirs[s.Name] = filepath.Join(outDir, skillRelDir)
			expectedSkillFiles[s.Name] = keepFiles
		}
	}
	if err := pruneSkillsDir(outRoot, outDir, expectedSkillFiles); err != nil {
		return nil, fmt.Errorf("prune skills directory: %w", err)
	}

	llmsTxtContent := renderLLMsTxt(brain, profileNames, compiledProjects)
	llmsTxtPath := filepath.Join(outDir, "llms.txt")
	if err := writeOutputFile(outRoot, outDir, "llms.txt", llmsTxtContent); err != nil {
		return nil, fmt.Errorf("write %q: %w", llmsTxtPath, err)
	}

	return &CompileResult{
		Brain:        brain,
		OutDir:       outDir,
		BrainFull:    brainFullPath,
		LLMsTxt:      llmsTxtPath,
		ProfileFiles: profileFiles,
		ProjectFiles: projectFiles,
		SkillDirs:    skillDirs,
	}, nil
}

func ensureSafeOutDir(outDir string) error {
	clean := filepath.Clean(outDir)
	if !filepath.IsAbs(clean) {
		return ensureSafeRelativeDir(clean)
	}
	return ensureSafeAbsoluteDir(clean)
}

func ensureSafeRelativeDir(clean string) error {
	if clean == "." {
		return nil
	}
	parts := strings.Split(clean, string(os.PathSeparator))
	var cur string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		if part == "." || part == ".." {
			continue
		}
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to use symlinked output directory %q", cur)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", cur)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		if err := os.Mkdir(cur, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func ensureSafeAbsoluteDir(clean string) error {
	var missing []string
	cur := clean
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to use symlinked output directory %q", cur)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", cur)
			}
			break
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		missing = append(missing, cur)
		cur = parent
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil {
			return err
		}
	}
	return nil
}

func ensureSafeSubdir(root *os.Root, outDir, relDir string) error {
	fullPath := filepath.Join(outDir, relDir)
	info, err := root.Lstat(relDir)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to use symlinked output directory %q", fullPath)
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a directory", fullPath)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("stat %q: %w", fullPath, err)
	}
	return root.Mkdir(relDir, 0o755)
}

func ensureSafeSubdirPath(root *os.Root, outDir, relDir string) error {
	clean := filepath.Clean(relDir)
	if clean == "." || clean == "" {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(clean), "/")
	var cur string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		if err := ensureSafeSubdir(root, outDir, cur); err != nil {
			return err
		}
	}
	return nil
}

func writeOutputFile(root *os.Root, outDir, relPath, content string) error {
	return writeOutputBytes(root, outDir, relPath, []byte(content))
}

func writeOutputBytes(root *os.Root, outDir, relPath string, data []byte) error {
	fullPath := filepath.Join(outDir, relPath)
	info, err := root.Lstat(relPath)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symlink %q", fullPath)
		}
		if info.IsDir() {
			return fmt.Errorf("%q is a directory, not a file", fullPath)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to write to non-regular file %q", fullPath)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %q: %w", fullPath, err)
	}

	var randBytes [8]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		return fmt.Errorf("generate temp filename: %w", err)
	}
	tmpName := ".relic-compile-" + hex.EncodeToString(randBytes[:]) + ".tmp"
	tmpRel := filepath.Join(filepath.Dir(relPath), tmpName)

	tmpFile, err := root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpRel)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := root.Rename(tmpRel, relPath); err != nil {
		return fmt.Errorf("replace %q: %w", fullPath, err)
	}
	cleanup = false
	return nil
}

func pruneMarkdownDir(root *os.Root, outDir, subdir string, keepNames map[string]bool) error {
	fullDir := filepath.Join(outDir, subdir)
	info, err := root.Lstat(subdir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %q: %w", fullDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked output directory %q", fullDir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", fullDir)
	}

	entries, err := readDirInRoot(root, subdir)
	if err != nil {
		return fmt.Errorf("read %q: %w", fullDir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") || keepNames[name] {
			continue
		}
		rel := filepath.Join(subdir, name)
		eInfo, lstatErr := root.Lstat(rel)
		if lstatErr != nil {
			return fmt.Errorf("stat %q: %w", filepath.Join(outDir, rel), lstatErr)
		}
		if eInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to remove symlink %q", filepath.Join(outDir, rel))
		}
		if eInfo.IsDir() {
			continue
		}
		if err := root.Remove(rel); err != nil {
			return fmt.Errorf("remove stale %q: %w", filepath.Join(outDir, rel), err)
		}
	}

	if len(keepNames) == 0 {
		empty, err := isDirEmptyInRoot(root, subdir)
		if err != nil {
			return err
		}
		if empty {
			if err := root.Remove(subdir); err != nil {
				return fmt.Errorf("remove empty %q: %w", fullDir, err)
			}
		}
	}
	return nil
}

func pruneSkillsDir(root *os.Root, outDir string, expectedSkillFiles map[string]map[string]bool) error {
	skillsFull := filepath.Join(outDir, "skills")
	info, err := root.Lstat("skills")
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %q: %w", skillsFull, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked output directory %q", skillsFull)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", skillsFull)
	}

	entries, err := readDirInRoot(root, "skills")
	if err != nil {
		return fmt.Errorf("read %q: %w", skillsFull, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		entryRel := filepath.Join("skills", name)
		eInfo, lstatErr := root.Lstat(entryRel)
		if lstatErr != nil {
			return fmt.Errorf("stat %q: %w", filepath.Join(outDir, entryRel), lstatErr)
		}
		if eInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to use symlinked output path %q", filepath.Join(outDir, entryRel))
		}
		keepFiles, ok := expectedSkillFiles[name]
		if !ok {
			if err := removeTreeInRoot(root, outDir, entryRel); err != nil {
				return err
			}
			continue
		}
		if !eInfo.IsDir() {
			return fmt.Errorf("%q is not a directory", filepath.Join(outDir, entryRel))
		}
		if err := pruneSkillSubtree(root, outDir, entryRel, "", keepFiles); err != nil {
			return err
		}
	}

	if len(expectedSkillFiles) == 0 {
		empty, err := isDirEmptyInRoot(root, "skills")
		if err != nil {
			return err
		}
		if empty {
			if err := root.Remove("skills"); err != nil {
				return fmt.Errorf("remove empty %q: %w", skillsFull, err)
			}
		}
	}
	return nil
}

func pruneSkillSubtree(root *os.Root, outDir, rootRel, subSlash string, keepFiles map[string]bool) error {
	entries, err := readDirInRoot(root, rootRel)
	if err != nil {
		return fmt.Errorf("read %q: %w", filepath.Join(outDir, rootRel), err)
	}
	for _, entry := range entries {
		name := entry.Name()
		childRel := filepath.Join(rootRel, name)
		childSlash := name
		if subSlash != "" {
			childSlash = subSlash + "/" + name
		}
		info, lstatErr := root.Lstat(childRel)
		if lstatErr != nil {
			return fmt.Errorf("stat %q: %w", filepath.Join(outDir, childRel), lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to use symlinked output path %q", filepath.Join(outDir, childRel))
		}
		if info.IsDir() {
			if err := pruneSkillSubtree(root, outDir, childRel, childSlash, keepFiles); err != nil {
				return err
			}
			empty, err := isDirEmptyInRoot(root, childRel)
			if err != nil {
				return err
			}
			if empty {
				if err := root.Remove(childRel); err != nil {
					return fmt.Errorf("remove empty %q: %w", filepath.Join(outDir, childRel), err)
				}
			}
			continue
		}
		if !keepFiles[childSlash] {
			if err := root.Remove(childRel); err != nil {
				return fmt.Errorf("remove stale %q: %w", filepath.Join(outDir, childRel), err)
			}
		}
	}
	return nil
}

func removeTreeInRoot(root *os.Root, outDir, relPath string) error {
	fullPath := filepath.Join(outDir, relPath)
	info, err := root.Lstat(relPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %q: %w", fullPath, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to remove symlink %q", fullPath)
	}
	if info.IsDir() {
		entries, err := readDirInRoot(root, relPath)
		if err != nil {
			return fmt.Errorf("read %q: %w", fullPath, err)
		}
		for _, entry := range entries {
			if err := removeTreeInRoot(root, outDir, filepath.Join(relPath, entry.Name())); err != nil {
				return err
			}
		}
	}
	if err := root.Remove(relPath); err != nil {
		return fmt.Errorf("remove %q: %w", fullPath, err)
	}
	return nil
}

func readDirInRoot(root *os.Root, relDir string) ([]os.DirEntry, error) {
	f, err := root.Open(relDir)
	if err != nil {
		return nil, err
	}
	entries, readErr := f.ReadDir(-1)
	closeErr := f.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return entries, nil
}

func isDirEmptyInRoot(root *os.Root, relDir string) (bool, error) {
	entries, err := readDirInRoot(root, relDir)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

func filterActiveSkills(skills []*skill.Skill) []*skill.Skill {
	var active []*skill.Skill
	for _, s := range skills {
		if !s.DisableModelInvocation {
			active = append(active, s)
		}
	}
	return active
}

func groupByProfile(skills []*skill.Skill) map[string][]*skill.Skill {
	grouped := make(map[string][]*skill.Skill)
	for _, s := range skills {
		seen := make(map[string]struct{}, len(s.Profiles))
		for _, profile := range s.Profiles {
			if _, ok := seen[profile]; ok {
				continue
			}
			seen[profile] = struct{}{}
			grouped[profile] = append(grouped[profile], s)
		}
	}
	return grouped
}

func renderCompiledBundle(agentsMD string, skills []*skill.Skill) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(agentsMD, "\n"))
	b.WriteString("\n")

	for _, s := range skills {
		b.WriteString("\n---\n\n")
		fmt.Fprintf(&b, "## Skill: `%s`\n\n", s.Name)
		fmt.Fprintf(&b, "> **Description:** %s\n", strings.TrimSpace(s.Description))
		if len(s.Profiles) > 0 {
			fmt.Fprintf(&b, "> **Profiles:** %s\n", strings.Join(s.Profiles, ", "))
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(s.Body))
		b.WriteString("\n")
	}

	return b.String()
}

func renderLLMsTxt(brain *skill.Brain, profileNames, projectNames []string) string {
	title, summary := extractTitleAndSummary(brain.AgentsMD)

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	if summary != "" {
		fmt.Fprintf(&b, "> %s\n\n", summary)
	}

	b.WriteString("## Brain\n\n")
	b.WriteString("- [brain-full.md](brain-full.md): Complete compiled brain instructions and active skills\n")

	if len(brain.Skills) > 0 {
		b.WriteString("\n## Skills\n\n")
		for _, s := range brain.Skills {
			desc := strings.Join(strings.Fields(s.Description), " ")
			var tags []string
			if len(s.Profiles) > 0 {
				tags = append(tags, "profiles: "+strings.Join(s.Profiles, ", "))
			}
			if s.DisableModelInvocation {
				tags = append(tags, "manual-only")
			}
			suffix := ""
			if len(tags) > 0 {
				suffix = " (" + strings.Join(tags, "; ") + ")"
			}
			fmt.Fprintf(&b, "- [%s](skills/%s/SKILL.md): %s%s\n", s.Name, s.Name, desc, suffix)
		}
	}

	if len(profileNames) > 0 {
		b.WriteString("\n## Profiles\n\n")
		for _, profile := range profileNames {
			fmt.Fprintf(&b, "- [%s](profiles/%s.md): Compiled instructions for the %s profile\n", profile, profile, profile)
		}
	}

	if len(projectNames) > 0 {
		b.WriteString("\n## Projects\n\n")
		for _, proj := range projectNames {
			fmt.Fprintf(&b, "- [%s](projects/%s.md): Full handoff bundle (brain + project memory) for %s\n", proj, proj, proj)
		}
	}

	return b.String()
}

func extractTitleAndSummary(agentsMD string) (string, string) {
	lines := strings.Split(agentsMD, "\n")
	title := "Relic Brain"
	titleIdx := -1

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			titleIdx = i
			break
		}
	}

	var summaryParts []string
	start := 0
	if titleIdx >= 0 {
		start = titleIdx + 1
	}
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			if len(summaryParts) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			break
		}
		summaryParts = append(summaryParts, trimmed)
	}

	return title, strings.Join(summaryParts, " ")
}
