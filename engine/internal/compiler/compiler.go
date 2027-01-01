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
	Brain         *skill.Brain
	OutDir        string
	BrainFull     string
	LLMsTxt       string
	ProfileFiles  map[string]string
	ProjectFiles  map[string]string
	CommandsCount int
	AgentsCount   int
}

// Compile validates brainDir and writes brain-full.md, llms.txt (including ## Projects when non-empty projects exist), profiles/*.md, and projects/*.md into outDir.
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
	cmdProfileMap := groupCommandsByProfile(brain.Commands)
	agentProfileMap := groupAgentsByProfile(brain.Agents)

	profileSet := make(map[string]struct{})
	for name := range profileMap {
		profileSet[name] = struct{}{}
	}
	for name := range cmdProfileMap {
		profileSet[name] = struct{}{}
	}
	for name := range agentProfileMap {
		profileSet[name] = struct{}{}
	}
	profileNames := make([]string, 0, len(profileSet))
	for name := range profileSet {
		profileNames = append(profileNames, name)
	}
	sort.Strings(profileNames)

	combinedInstructions := brain.CombinedInstructions()
	brainFullContent := renderCompiledBundle(combinedInstructions, activeSkills, brain.Commands, brain.Agents)
	brainFullPath := filepath.Join(outDir, "brain-full.md")
	if err := writeOutputFile(outRoot, outDir, "brain-full.md", brainFullContent); err != nil {
		return nil, fmt.Errorf("write %q: %w", brainFullPath, err)
	}

	profileFiles := make(map[string]string, len(profileNames))
	if len(profileNames) > 0 {
		profilesDir := filepath.Join(outDir, "profiles")
		if err := ensureSafeSubdir(outRoot, outDir, "profiles"); err != nil {
			return nil, fmt.Errorf("create profiles directory %q: %w", profilesDir, err)
		}
		for _, profile := range profileNames {
			content := renderCompiledBundle(combinedInstructions, profileMap[profile], cmdProfileMap[profile], agentProfileMap[profile])
			relPath := filepath.Join("profiles", profile+".md")
			profilePath := filepath.Join(profilesDir, profile+".md")
			if err := writeOutputFile(outRoot, outDir, relPath, content); err != nil {
				return nil, fmt.Errorf("write %q: %w", profilePath, err)
			}
			profileFiles[profile] = profilePath
		}
	}

	projectSlugs, err := project.List(brain.Dir)
	if err != nil {
		return nil, err
	}
	projectFiles := make(map[string]string, len(projectSlugs))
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
			relPath := filepath.Join("projects", slug+".md")
			outPath := filepath.Join(projectsOutDir, slug+".md")
			if err := writeOutputFile(outRoot, outDir, relPath, bundle); err != nil {
				return nil, fmt.Errorf("write %q: %w", outPath, err)
			}
			projectFiles[slug] = outPath
			compiledProjects = append(compiledProjects, slug)
		}
	}
	sort.Strings(compiledProjects)

	llmsTxtContent := renderLLMsTxt(brain, profileNames, compiledProjects)
	llmsTxtPath := filepath.Join(outDir, "llms.txt")
	if err := writeOutputFile(outRoot, outDir, "llms.txt", llmsTxtContent); err != nil {
		return nil, fmt.Errorf("write %q: %w", llmsTxtPath, err)
	}

	return &CompileResult{
		Brain:         brain,
		OutDir:        outDir,
		BrainFull:     brainFullPath,
		LLMsTxt:       llmsTxtPath,
		ProfileFiles:  profileFiles,
		ProjectFiles:  projectFiles,
		CommandsCount: len(brain.Commands),
		AgentsCount:   len(brain.Agents),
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

func writeOutputFile(root *os.Root, outDir, relPath, content string) error {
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

	if _, err := tmpFile.WriteString(content); err != nil {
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

func groupCommandsByProfile(commands []*skill.Command) map[string][]*skill.Command {
	grouped := make(map[string][]*skill.Command)
	for _, c := range commands {
		seen := make(map[string]struct{}, len(c.Profiles))
		for _, profile := range c.Profiles {
			if _, ok := seen[profile]; ok {
				continue
			}
			seen[profile] = struct{}{}
			grouped[profile] = append(grouped[profile], c)
		}
	}
	return grouped
}

func groupAgentsByProfile(agents []*skill.Agent) map[string][]*skill.Agent {
	grouped := make(map[string][]*skill.Agent)
	for _, a := range agents {
		seen := make(map[string]struct{}, len(a.Profiles))
		for _, profile := range a.Profiles {
			if _, ok := seen[profile]; ok {
				continue
			}
			seen[profile] = struct{}{}
			grouped[profile] = append(grouped[profile], a)
		}
	}
	return grouped
}

func renderCompiledBundle(agentsMD string, skills []*skill.Skill, commands []*skill.Command, agents []*skill.Agent) string {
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

	for _, c := range commands {
		b.WriteString("\n---\n\n")
		fmt.Fprintf(&b, "## Command: `/%s`\n\n", c.Name)
		fmt.Fprintf(&b, "> **Description:** %s\n", strings.TrimSpace(c.Description))
		if len(c.Profiles) > 0 {
			fmt.Fprintf(&b, "> **Profiles:** %s\n", strings.Join(c.Profiles, ", "))
		}
		if model := strings.TrimSpace(c.Model); model != "" {
			fmt.Fprintf(&b, "> **Model:** %s\n", model)
		}
		if len(c.Tools) > 0 {
			fmt.Fprintf(&b, "> **Tools:** %s\n", strings.Join(c.Tools, ", "))
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(c.Body))
		b.WriteString("\n")
	}

	for _, a := range agents {
		b.WriteString("\n---\n\n")
		fmt.Fprintf(&b, "## Subagent: `%s`\n\n", a.Name)
		fmt.Fprintf(&b, "> **Description:** %s\n", strings.TrimSpace(a.Description))
		if len(a.Profiles) > 0 {
			fmt.Fprintf(&b, "> **Profiles:** %s\n", strings.Join(a.Profiles, ", "))
		}
		if model := strings.TrimSpace(a.Model); model != "" {
			fmt.Fprintf(&b, "> **Model:** %s\n", model)
		}
		if len(a.Tools) > 0 {
			fmt.Fprintf(&b, "> **Tools:** %s\n", strings.Join(a.Tools, ", "))
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(a.Body))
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

	if len(brain.Commands) > 0 {
		b.WriteString("\n## Commands\n\n")
		for _, c := range brain.Commands {
			desc := strings.Join(strings.Fields(c.Description), " ")
			var tags []string
			if len(c.Profiles) > 0 {
				tags = append(tags, "profiles: "+strings.Join(c.Profiles, ", "))
			}
			if model := strings.TrimSpace(c.Model); model != "" {
				tags = append(tags, "model: "+model)
			}
			suffix := ""
			if len(tags) > 0 {
				suffix = " (" + strings.Join(tags, "; ") + ")"
			}
			fmt.Fprintf(&b, "- [/%s](commands/%s.md): %s%s\n", c.Name, c.Slug, desc, suffix)
		}
	}

	if len(brain.Agents) > 0 {
		b.WriteString("\n## Subagents\n\n")
		for _, a := range brain.Agents {
			desc := strings.Join(strings.Fields(a.Description), " ")
			var tags []string
			if len(a.Profiles) > 0 {
				tags = append(tags, "profiles: "+strings.Join(a.Profiles, ", "))
			}
			if model := strings.TrimSpace(a.Model); model != "" {
				tags = append(tags, "model: "+model)
			}
			suffix := ""
			if len(tags) > 0 {
				suffix = " (" + strings.Join(tags, "; ") + ")"
			}
			fmt.Fprintf(&b, "- [%s](agents/%s.md): %s%s\n", a.Name, a.Slug, desc, suffix)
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
