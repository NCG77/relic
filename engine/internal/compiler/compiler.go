package compiler

import (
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
}

// Compile validates brainDir and writes brain-full.md, llms.txt (including ## Projects when non-empty projects exist), profiles/*.md, and projects/*.md into outDir.
func Compile(brainDir, outDir string) (*CompileResult, error) {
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

	return CompileBrain(brain, outDir)
}

// CompileBrain compiles an already-validated Brain into outDir without re-running ValidateBrainDir or re-listing projects/.
func CompileBrain(brain *skill.Brain, outDir string) (*CompileResult, error) {
	if brain == nil {
		return nil, fmt.Errorf("brain cannot be nil")
	}
	if strings.TrimSpace(outDir) == "" {
		outDir = "dist"
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output directory %q: %w", outDir, err)
	}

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
	if err := os.WriteFile(brainFullPath, []byte(brainFullContent), 0o644); err != nil {
		return nil, fmt.Errorf("write %q: %w", brainFullPath, err)
	}

	profileFiles := make(map[string]string, len(profileNames))
	if len(profileNames) > 0 {
		profilesDir := filepath.Join(outDir, "profiles")
		if err := os.MkdirAll(profilesDir, 0o755); err != nil {
			return nil, fmt.Errorf("create profiles directory %q: %w", profilesDir, err)
		}
		for _, profile := range profileNames {
			content := renderCompiledBundle(combinedInstructions, profileMap[profile])
			profilePath := filepath.Join(profilesDir, profile+".md")
			if err := os.WriteFile(profilePath, []byte(content), 0o644); err != nil {
				return nil, fmt.Errorf("write %q: %w", profilePath, err)
			}
			profileFiles[profile] = profilePath
		}
	}

	projectSlugs := brain.ProjectNames
	projectFiles := make(map[string]string, len(projectSlugs))
	var compiledProjects []string
	if len(projectSlugs) > 0 {
		projectsOutDir := filepath.Join(outDir, "projects")
		for _, slug := range projectSlugs {
			projCtx, exists, readErr := project.Read(brain.Dir, slug)
			if readErr != nil {
				return nil, readErr
			}
			if !exists || !projCtx.HasContent() {
				continue
			}
			if err := os.MkdirAll(projectsOutDir, 0o755); err != nil {
				return nil, fmt.Errorf("create projects output directory %q: %w", projectsOutDir, err)
			}
			bundle := project.RenderBundle(combinedInstructions, projCtx, true)
			outPath := filepath.Join(projectsOutDir, slug+".md")
			if err := os.WriteFile(outPath, []byte(bundle), 0o644); err != nil {
				return nil, fmt.Errorf("write %q: %w", outPath, err)
			}
			projectFiles[slug] = outPath
			compiledProjects = append(compiledProjects, slug)
		}
	}
	sort.Strings(compiledProjects)

	llmsTxtContent := renderLLMsTxt(brain, profileNames, compiledProjects)
	llmsTxtPath := filepath.Join(outDir, "llms.txt")
	if err := os.WriteFile(llmsTxtPath, []byte(llmsTxtContent), 0o644); err != nil {
		return nil, fmt.Errorf("write %q: %w", llmsTxtPath, err)
	}

	return &CompileResult{
		Brain:        brain,
		OutDir:       outDir,
		BrainFull:    brainFullPath,
		LLMsTxt:      llmsTxtPath,
		ProfileFiles: profileFiles,
		ProjectFiles: projectFiles,
	}, nil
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
