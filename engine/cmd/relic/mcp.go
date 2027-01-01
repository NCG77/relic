package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/project"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
)

type sourceReadOnlyInput struct {
	Source string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL (including /tree/<branch>/<subpath>), owner/repo[@branch] slug, or local path"`
	Branch string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
}

type sourceInput struct {
	Source  string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL (including /tree/<branch>/<subpath>), owner/repo[@branch] slug, or local path"`
	Branch  string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
}

type loadSkillReadOnlyInput struct {
	SkillName string `json:"skill_name" jsonschema:"Exact name of the skill to load"`
	Source    string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch    string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
}

type loadSkillInput struct {
	SkillName string `json:"skill_name" jsonschema:"Exact name of the skill to load"`
	Source    string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch    string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh   bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
}

type loadProfileReadOnlyInput struct {
	Profile string `json:"profile" jsonschema:"Profile name to load (e.g. coding, review, docs)"`
	Source  string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch  string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
}

type loadProfileInput struct {
	Profile string `json:"profile" jsonschema:"Profile name to load (e.g. coding, review, docs)"`
	Source  string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch  string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
}

type saveStyleRuleInput struct {
	Rule    string `json:"rule" jsonschema:"Concise single-line personal coding-style preference or rule to save into STYLE.md"`
	Section string `json:"section,omitempty" jsonschema:"Optional STYLE.md section heading (e.g. General, Naming & Structure, Error Handling, Testing & Tooling, Avoid)"`
}

type forgetStyleRuleInput struct {
	Match string `json:"match" jsonschema:"Exact rule text or unique substring identifying the STYLE.md rule to remove"`
}

type replaceStyleRuleInput struct {
	OldMatch string `json:"old_match" jsonschema:"Exact rule text or unique substring identifying the STYLE.md rule to replace"`
	NewRule  string `json:"new_rule" jsonschema:"Replacement single-line coding-style rule"`
	Section  string `json:"section,omitempty" jsonschema:"Optional section heading to move the updated rule into"`
}

type getProjectMemoryInput struct {
	ProjectDir string `json:"project_dir,omitempty" jsonschema:"Optional project directory path (defaults to current working directory)"`
}

type saveProjectMemoryInput struct {
	ProjectDir string   `json:"project_dir,omitempty" jsonschema:"Optional project directory path (defaults to current working directory)"`
	Goal       string   `json:"goal,omitempty" jsonschema:"Current task or goal for the next agent to resume"`
	Decisions  []string `json:"decisions,omitempty" jsonschema:"Key architectural or implementation decisions made so far"`
	Completed  []string `json:"completed,omitempty" jsonschema:"Completed steps so the next agent does not redo work"`
	NextSteps  []string `json:"next_steps,omitempty" jsonschema:"Concrete next steps to execute next"`
	Blockers   []string `json:"blockers,omitempty" jsonschema:"Open blockers, failing tests, or edge cases to watch"`
	Agent      string   `json:"agent,omitempty" jsonschema:"Agent saving this handoff (e.g. antigravity, claude, cursor, codex)"`
	Track      bool     `json:"track,omitempty" jsonschema:"If true, do not add .relic/memory.md to .git/info/exclude"`
}

type getProjectContextReadOnlyInput struct {
	Project      string `json:"project,omitempty" jsonschema:"Optional project slug under projects/<project>/ in the Relic brain (auto-detected from git origin or folder name if omitted)"`
	ProjectDir   string `json:"project_dir,omitempty" jsonschema:"Optional local project directory used to auto-detect the project slug"`
	File         string `json:"file,omitempty" jsonschema:"Optional single file to load: status, plan, decisions, or style"`
	IncludeBrain bool   `json:"include_brain,omitempty" jsonschema:"Set true to prepend global AGENTS.md and STYLE.md (defaults to false for MCP)"`
	Source       string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch       string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
}

type getProjectContextInput struct {
	Project      string `json:"project,omitempty" jsonschema:"Optional project slug under projects/<project>/ in the Relic brain (auto-detected from git origin or folder name if omitted)"`
	ProjectDir   string `json:"project_dir,omitempty" jsonschema:"Optional local project directory used to auto-detect the project slug"`
	File         string `json:"file,omitempty" jsonschema:"Optional single file to load: status, plan, decisions, or style"`
	IncludeBrain bool   `json:"include_brain,omitempty" jsonschema:"Set true to prepend global AGENTS.md and STYLE.md (defaults to false for MCP)"`
	Source       string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch       string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh      bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
}

type saveProjectContextInput struct {
	Project         string   `json:"project,omitempty" jsonschema:"Optional project slug under projects/<project>/ (auto-detected if omitted)"`
	ProjectDir      string   `json:"project_dir,omitempty" jsonschema:"Optional local project directory for slug and branch detection"`
	Goal            string   `json:"goal,omitempty" jsonschema:"Current goal for STATUS.md"`
	StatusDecisions []string `json:"status_decisions,omitempty" jsonschema:"Decisions & Context bullets for STATUS.md"`
	Completed       []string `json:"completed,omitempty" jsonschema:"Completed So Far bullets for STATUS.md"`
	NextSteps       []string `json:"next_steps,omitempty" jsonschema:"Next Steps bullets for STATUS.md"`
	Blockers        []string `json:"blockers,omitempty" jsonschema:"Blockers & Notes bullets for STATUS.md"`
	Decisions       []string `json:"decisions,omitempty" jsonschema:"Timestamped decisions to append to DECISIONS.md"`
	Plan            string   `json:"plan,omitempty" jsonschema:"Markdown content for PLAN.md (replaces by default, or appends when plan_append is true)"`
	PlanAppend      bool     `json:"plan_append,omitempty" jsonschema:"When true, append plan content to existing PLAN.md instead of replacing"`
	StyleRules      []string `json:"style_rules,omitempty" jsonschema:"Single-line project-specific coding style rules to append to projects/<project>/STYLE.md"`
	StyleSection    string   `json:"style_section,omitempty" jsonschema:"Optional section heading for style_rules (default General)"`
	Agent           string   `json:"agent,omitempty" jsonschema:"Agent saving this update (e.g. antigravity, claude, cursor, codex)"`
}

func runMCP(args []string, stderr io.Writer) int {
	var defaultSource, defaultBranch string
	allowWrites := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stderr, "Usage: relic mcp [--source <github-url | owner/repo[@branch] | local-path>] [--branch <branch>] [--allow-writes]")
			return 0
		case arg == "--allow-writes":
			allowWrites = true
		case arg == "--source" || strings.HasPrefix(arg, "--source="):
			val, nextIdx, err := readFlagValue(args, i, "--source")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			defaultSource = val
		case arg == "--branch" || arg == "-b" || strings.HasPrefix(arg, "--branch=") || strings.HasPrefix(arg, "-b="):
			name := flagBaseName(arg, "--branch", "-b")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			defaultBranch = val
		default:
			fmt.Fprintf(stderr, "unknown flag %q\n", arg)
			return 2
		}
	}

	if strings.TrimSpace(defaultSource) != "" || strings.TrimSpace(defaultBranch) != "" {
		if _, _, err := resolveBrainWithOptions(defaultSource, defaultBranch, false, resolveOptions{
			ReadOnly: !allowWrites,
		}); err != nil {
			fmt.Fprintf(stderr, "relic mcp error: %v\n", err)
			return 1
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	server := newMCPServer(defaultSource, defaultBranch, allowWrites)
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "relic mcp error: %v\n", err)
		return 1
	}
	return 0
}

func newMCPServer(defaultSource, defaultBranch string, allowWrites bool) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "relic",
		Version: "0.2.1",
	}, nil)

	resolveForTool := func(source, branch string, refresh bool) (*config.BrainEntry, *skill.Brain, error) {
		effectiveSource := strings.TrimSpace(source)
		if effectiveSource == "" {
			effectiveSource = defaultSource
		}
		effectiveBranch := strings.TrimSpace(branch)
		if effectiveBranch == "" {
			effectiveBranch = defaultBranch
		}
		return resolveBrainWithOptions(effectiveSource, effectiveBranch, refresh, resolveOptions{
			ReadOnly: !allowWrites,
		})
	}

	handleGetStyle := func(source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		combined := brain.CombinedInstructions()
		if strings.TrimSpace(combined) == "" {
			return textResult(fmt.Sprintf("Brain %q has no AGENTS.md or STYLE.md instructions.", entry.Name)), nil, nil
		}
		if warnings := style.CheckBudget(brain.StyleMD); len(warnings) > 0 {
			combined += "\n\n---\n> **Budget warning:** " + strings.Join(warnings, " ") + "\n"
		}
		return textResult(combined), nil, nil
	}

	handleListSkills := func(source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		return textResult(formatSkillsIndex(entry.Name, brain)), nil, nil
	}

	handleLoadSkill := func(skillNameRaw, source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		skillName := strings.TrimSpace(skillNameRaw)
		if skillName == "" {
			return nil, nil, errors.New("skill_name must not be empty")
		}
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		for _, s := range brain.Skills {
			if s.Name == skillName {
				content, readErr := readSafeSkillFile(brain.Dir, s.FilePath)
				if readErr != nil {
					return nil, nil, fmt.Errorf("read skill %q: %w", skillName, readErr)
				}
				return textResult(content), nil, nil
			}
		}
		return nil, nil, fmt.Errorf("skill %q not found in brain %q", skillName, entry.Name)
	}

	handleLoadProfile := func(profileRaw, source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		profile := strings.TrimSpace(profileRaw)
		if profile == "" {
			return nil, nil, errors.New("profile must not be empty")
		}
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		var matched []*skill.Skill
		for _, s := range brain.Skills {
			if !s.DisableModelInvocation && slices.Contains(s.Profiles, profile) {
				matched = append(matched, s)
			}
		}
		if len(matched) == 0 {
			return nil, nil, fmt.Errorf("no active skills match profile %q in brain %q", profile, entry.Name)
		}

		var b strings.Builder
		b.WriteString(brain.CombinedInstructions())
		for _, s := range matched {
			b.WriteString("\n---\n\n")
			fmt.Fprintf(&b, "## Skill: `%s`\n\n> **Description:** %s\n\n%s\n", s.Name, strings.TrimSpace(s.Description), strings.TrimSpace(s.Body))
		}
		return textResult(b.String()), nil, nil
	}

	handleListProjects := func(source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		slugs, err := project.List(brain.Dir)
		if err != nil {
			return nil, nil, err
		}
		if len(slugs) == 0 {
			return textResult(fmt.Sprintf("No projects found in brain %q.", entry.Name)), nil, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# Projects in %s\n\n", entry.Name)
		for _, slug := range slugs {
			fmt.Fprintf(&b, "- `%s`\n", slug)
		}
		return textResult(b.String()), nil, nil
	}

	handleGetProjectContext := func(projectName, projectDir, file string, includeBrain bool, source, branch string, refresh bool) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(source, branch, refresh)
		if err != nil {
			return nil, nil, err
		}
		dir, err := resolveProjectDir(projectDir)
		if err != nil {
			return nil, nil, err
		}
		slug, err := project.ResolveSlug(projectName, dir)
		if err != nil {
			return nil, nil, err
		}
		ctx, exists, err := project.Read(brain.Dir, slug)
		if err != nil {
			return nil, nil, err
		}
		if !exists || !ctx.HasContent() {
			return textResult(fmt.Sprintf("No shared project memory found for %q in brain %q.", slug, entry.Name)), nil, nil
		}
		if strings.TrimSpace(file) != "" {
			filename, content, fileErr := ctx.FileContent(file)
			if fileErr != nil {
				return nil, nil, fileErr
			}
			if strings.TrimSpace(content) == "" {
				return textResult(fmt.Sprintf("%s is empty for project %q.", filename, slug)), nil, nil
			}
			return textResult(strings.TrimRight(content, "\n") + "\n"), nil, nil
		}
		return textResult(project.RenderBundle(brain.CombinedInstructions(), ctx, includeBrain)), nil, nil
	}

	getStyleTool := &mcp.Tool{
		Name:        "get_style",
		Description: "Load the user's personal coding style (STYLE.md) and engineering rules (AGENTS.md) from the active Relic brain or a provided GitHub/local repo.",
	}
	listSkillsTool := &mcp.Tool{
		Name:        "list_skills",
		Description: "List all available skills and profiles in the active Relic brain or a provided GitHub/local repo.",
	}
	loadSkillTool := &mcp.Tool{
		Name:        "load_skill",
		Description: "Load the full SKILL.md instructions for a specific skill from the active Relic brain or a provided GitHub/local repo.",
	}
	loadProfileTool := &mcp.Tool{
		Name:        "load_profile",
		Description: "Load merged AGENTS.md, STYLE.md, and all enabled skills matching a profile (e.g. coding, review, docs).",
	}
	listProjectsTool := &mcp.Tool{
		Name:        "list_projects",
		Description: "List shared project memory folders under projects/<project>/ in the active Relic brain or a provided GitHub/local repo.",
	}
	getProjectContextTool := &mcp.Tool{
		Name:        "get_project_context",
		Description: "Load shared project memory (STATUS.md, PLAN.md, DECISIONS.md, STYLE.md) from projects/<project>/ in the active Relic brain so you can resume work seamlessly across agents.",
	}

	if allowWrites {
		mcp.AddTool(server, getStyleTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
			return handleGetStyle(in.Source, in.Branch, in.Refresh)
		})
		mcp.AddTool(server, listSkillsTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
			return handleListSkills(in.Source, in.Branch, in.Refresh)
		})
		mcp.AddTool(server, loadSkillTool, func(_ context.Context, _ *mcp.CallToolRequest, in loadSkillInput) (*mcp.CallToolResult, any, error) {
			return handleLoadSkill(in.SkillName, in.Source, in.Branch, in.Refresh)
		})
		mcp.AddTool(server, loadProfileTool, func(_ context.Context, _ *mcp.CallToolRequest, in loadProfileInput) (*mcp.CallToolResult, any, error) {
			return handleLoadProfile(in.Profile, in.Source, in.Branch, in.Refresh)
		})
	} else {
		mcp.AddTool(server, getStyleTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleGetStyle(in.Source, in.Branch, false)
		})
		mcp.AddTool(server, listSkillsTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleListSkills(in.Source, in.Branch, false)
		})
		mcp.AddTool(server, loadSkillTool, func(_ context.Context, _ *mcp.CallToolRequest, in loadSkillReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleLoadSkill(in.SkillName, in.Source, in.Branch, false)
		})
		mcp.AddTool(server, loadProfileTool, func(_ context.Context, _ *mcp.CallToolRequest, in loadProfileReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleLoadProfile(in.Profile, in.Source, in.Branch, false)
		})
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_project_memory",
		Description: "Load the current project's cross-agent handoff memory (.relic/memory.md) so you can seamlessly resume work from another coding agent.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in getProjectMemoryInput) (*mcp.CallToolResult, any, error) {
		dir, err := resolveProjectDir(in.ProjectDir)
		if err != nil {
			return nil, nil, err
		}
		content, exists, err := memory.Read(dir)
		if err != nil {
			return nil, nil, err
		}
		if !exists {
			return textResult(fmt.Sprintf("No project memory found at %s.", memory.Path(dir))), nil, nil
		}
		return textResult(content), nil, nil
	})

	if allowWrites {
		mcp.AddTool(server, listProjectsTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
			return handleListProjects(in.Source, in.Branch, in.Refresh)
		})
		mcp.AddTool(server, getProjectContextTool, func(_ context.Context, _ *mcp.CallToolRequest, in getProjectContextInput) (*mcp.CallToolResult, any, error) {
			return handleGetProjectContext(in.Project, in.ProjectDir, in.File, in.IncludeBrain, in.Source, in.Branch, in.Refresh)
		})
	} else {
		mcp.AddTool(server, listProjectsTool, func(_ context.Context, _ *mcp.CallToolRequest, in sourceReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleListProjects(in.Source, in.Branch, false)
		})
		mcp.AddTool(server, getProjectContextTool, func(_ context.Context, _ *mcp.CallToolRequest, in getProjectContextReadOnlyInput) (*mcp.CallToolResult, any, error) {
			return handleGetProjectContext(in.Project, in.ProjectDir, in.File, in.IncludeBrain, in.Source, in.Branch, false)
		})
	}

	if !allowWrites {
		return server
	}

	var writeMu sync.Mutex

	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_style_rule",
		Description: "Save a new personal coding-style rule into the active Relic brain's STYLE.md and commit it locally.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in saveStyleRuleInput) (*mcp.CallToolResult, any, error) {
		writeMu.Lock()
		defer writeMu.Unlock()

		rule := strings.TrimSpace(in.Rule)
		if rule == "" {
			return nil, nil, errors.New("rule must not be empty")
		}
		section := strings.TrimSpace(in.Section)
		if section == "" {
			section = "General"
		}

		entry, brain, err := resolveBrain(defaultSource, defaultBranch, false)
		if err != nil {
			return nil, nil, err
		}
		added, err := style.AppendRule(brain.StylePath, section, rule)
		if err != nil {
			return nil, nil, err
		}
		if !added {
			return textResult(fmt.Sprintf("Rule already exists in %s.", brain.StylePath)), nil, nil
		}

		msg := commitStyleForMCP(entry, brain, "style: "+rule, fmt.Sprintf("Saved rule to %s under %q", brain.StylePath, section))
		if updated, readErr := os.ReadFile(brain.StylePath); readErr == nil {
			if warnings := style.CheckBudget(string(updated)); len(warnings) > 0 {
				msg += " Budget warning: " + strings.Join(warnings, " ")
			}
		}
		return textResult(msg), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "forget_style_rule",
		Description: "Remove a single matching coding-style rule from the active Relic brain's STYLE.md and commit locally.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in forgetStyleRuleInput) (*mcp.CallToolResult, any, error) {
		writeMu.Lock()
		defer writeMu.Unlock()

		entry, brain, err := resolveBrain(defaultSource, defaultBranch, false)
		if err != nil {
			return nil, nil, err
		}
		removed, err := style.ForgetRule(brain.StylePath, in.Match)
		if err != nil {
			return nil, nil, err
		}
		msg := commitStyleForMCP(entry, brain, "style: remove "+removed, fmt.Sprintf("Removed rule %q from %s", removed, brain.StylePath))
		return textResult(msg), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "replace_style_rule",
		Description: "Replace a single matching coding-style rule in the active Relic brain's STYLE.md and commit locally.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in replaceStyleRuleInput) (*mcp.CallToolResult, any, error) {
		writeMu.Lock()
		defer writeMu.Unlock()

		entry, brain, err := resolveBrain(defaultSource, defaultBranch, false)
		if err != nil {
			return nil, nil, err
		}
		oldText, err := style.ReplaceRule(brain.StylePath, in.OldMatch, in.NewRule, in.Section)
		if err != nil {
			return nil, nil, err
		}
		msg := commitStyleForMCP(entry, brain, "style: update "+in.NewRule, fmt.Sprintf("Replaced %q with %q in %s", oldText, in.NewRule, brain.StylePath))
		return textResult(msg), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_project_memory",
		Description: "Save a cross-agent handoff snapshot to the current project's .relic/memory.md (hidden in .git/info/exclude by default) so another coding agent can resume seamlessly.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in saveProjectMemoryInput) (*mcp.CallToolResult, any, error) {
		writeMu.Lock()
		defer writeMu.Unlock()

		dir, err := resolveProjectDir(in.ProjectDir)
		if err != nil {
			return nil, nil, err
		}
		savedPath, err := memory.Save(dir, memory.Entry{
			Goal:      in.Goal,
			Decisions: in.Decisions,
			Completed: in.Completed,
			NextSteps: in.NextSteps,
			Blockers:  in.Blockers,
			Agent:     in.Agent,
		})
		if err != nil {
			return nil, nil, err
		}
		note := "saved (tracked)"
		if in.Track {
			_, _ = memory.RemoveGitExclude(dir)
		} else {
			if _, exErr := memory.EnsureGitExclude(dir); exErr != nil {
				note = fmt.Sprintf("saved (git exclude warning: %v)", exErr)
			} else {
				note = "saved (hidden via .git/info/exclude)"
			}
		}
		return textResult(fmt.Sprintf("Project memory %s at %s.", note, savedPath)), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_project_context",
		Description: "Update shared project memory under projects/<project>/ in the active Relic brain (STATUS.md, PLAN.md, DECISIONS.md, and/or STYLE.md) and commit locally.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in saveProjectContextInput) (*mcp.CallToolResult, any, error) {
		writeMu.Lock()
		defer writeMu.Unlock()

		entry, brain, err := resolveBrain(defaultSource, defaultBranch, false)
		if err != nil {
			return nil, nil, err
		}
		dir, err := resolveProjectDir(in.ProjectDir)
		if err != nil {
			return nil, nil, err
		}
		slug, err := project.ResolveSlug(in.Project, dir)
		if err != nil {
			return nil, nil, err
		}

		var changedFiles []string
		var styleWarnings []string

		hasStatus := strings.TrimSpace(in.Goal) != "" ||
			len(in.StatusDecisions) > 0 ||
			len(in.Completed) > 0 ||
			len(in.NextSteps) > 0 ||
			len(in.Blockers) > 0
		if hasStatus {
			p, sErr := project.SaveStatus(brain.Dir, slug, memory.Entry{
				Goal:      in.Goal,
				Decisions: in.StatusDecisions,
				Completed: in.Completed,
				NextSteps: in.NextSteps,
				Blockers:  in.Blockers,
				Agent:     in.Agent,
			}, dir)
			if sErr != nil {
				return nil, nil, sErr
			}
			changedFiles = append(changedFiles, p)
		}

		if len(in.Decisions) > 0 {
			p, added, dErr := project.AppendDecisions(brain.Dir, slug, in.Decisions, in.Agent)
			if dErr != nil {
				return nil, nil, dErr
			}
			if added > 0 {
				changedFiles = append(changedFiles, p)
			}
		}

		if strings.TrimSpace(in.Plan) != "" {
			p, pErr := project.SavePlan(brain.Dir, slug, in.Plan, in.PlanAppend)
			if pErr != nil {
				return nil, nil, pErr
			}
			changedFiles = append(changedFiles, p)
		}

		if len(in.StyleRules) > 0 {
			section := strings.TrimSpace(in.StyleSection)
			if section == "" {
				section = "General"
			}
			p, added, styleContent, rErr := project.AppendStyleRules(brain.Dir, slug, section, in.StyleRules)
			if rErr != nil {
				return nil, nil, rErr
			}
			if added > 0 {
				changedFiles = append(changedFiles, p)
			}
			styleWarnings = style.CheckBudget(styleContent)
		}

		if len(changedFiles) == 0 {
			if !hasStatus && len(in.Decisions) == 0 && strings.TrimSpace(in.Plan) == "" && len(in.StyleRules) == 0 {
				return nil, nil, errors.New("provide at least one status field, decisions, plan, or style_rules to save")
			}
			return textResult(fmt.Sprintf("No new changes needed for project %q (entries already present).", slug)), nil, nil
		}

		rels := relativePaths(entry.LocalPath, changedFiles)
		msg := commitProjectForMCP(entry, rels, "project("+slug+"): update memory", fmt.Sprintf("Updated project %q (%s)", slug, strings.Join(rels, ", ")))
		if len(styleWarnings) > 0 {
			msg += " Budget warning: " + strings.Join(styleWarnings, " ")
		}
		return textResult(msg), nil, nil
	})

	return server
}

func readSafeSkillFile(brainDir, skillPath string) (string, error) {
	realBrain, err := filepath.EvalSymlinks(brainDir)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(skillPath)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("refusing to read symlinked SKILL.md")
	}
	if info.Size() > skill.MaxMarkdownBytes {
		return "", fmt.Errorf("SKILL.md exceeds maximum size of %d bytes", skill.MaxMarkdownBytes)
	}
	realSkill, err := filepath.EvalSymlinks(skillPath)
	if err != nil {
		return "", err
	}
	if !config.IsWithinDir(realBrain, realSkill) {
		return "", errors.New("SKILL.md path escapes brain directory")
	}
	data, err := os.ReadFile(realSkill)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func relativeStylePath(repoRoot, stylePath string) string {
	base := repoRoot
	if realBase, err := filepath.EvalSymlinks(repoRoot); err == nil {
		base = realBase
	}
	target := stylePath
	if realTarget, err := filepath.EvalSymlinks(stylePath); err == nil {
		target = realTarget
	} else if realDir, dirErr := filepath.EvalSymlinks(filepath.Dir(stylePath)); dirErr == nil {
		target = filepath.Join(realDir, filepath.Base(stylePath))
	}
	if rel, err := filepath.Rel(base, target); err == nil {
		return rel
	}
	return "STYLE.md"
}

func commitStyleForMCP(entry *config.BrainEntry, brain *skill.Brain, commitMsg, summary string) string {
	relStyle := relativeStylePath(entry.LocalPath, brain.StylePath)
	return commitProjectForMCP(entry, []string{relStyle}, commitMsg, summary)
}

func commitProjectForMCP(entry *config.BrainEntry, relPaths []string, commitMsg, summary string) string {
	committed, commitErr := gitops.CommitFiles(entry.LocalPath, relPaths, commitMsg)
	if commitErr != nil {
		return fmt.Sprintf("%s (git commit warning: %v).", summary, commitErr)
	}

	var msg strings.Builder
	msg.WriteString(summary)
	if committed {
		msg.WriteString(" and created a local git commit")
	}
	msg.WriteString(".")
	if entry.IsRemote {
		fmt.Fprintf(&msg, " Note: %q is a cached clone of %s; use a local clone via `relic use <path>` if you want to push.", entry.Name, entry.Source)
	} else if gitops.IsGitRepo(entry.LocalPath) {
		msg.WriteString(" Run `relic push` when ready to push to GitHub.")
	}
	return msg.String()
}

func formatSkillsIndex(brainName string, brain *skill.Brain) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", brainName)
	fmt.Fprintf(&b, "Style rules in STYLE.md: %d\n\n", style.CountRules(brain.StyleMD))
	if warnings := style.CheckBudget(brain.StyleMD); len(warnings) > 0 {
		fmt.Fprintf(&b, "> Budget warning: %s\n\n", strings.Join(warnings, " "))
	}
	if len(brain.Skills) == 0 {
		b.WriteString("No skills found.\n")
		return b.String()
	}
	b.WriteString("## Skills\n\n")
	for _, s := range brain.Skills {
		var meta []string
		if len(s.Profiles) > 0 {
			meta = append(meta, "profiles: "+strings.Join(s.Profiles, ", "))
		}
		if s.DisableModelInvocation {
			meta = append(meta, "manual-only")
		}
		suffix := ""
		if len(meta) > 0 {
			suffix = " (" + strings.Join(meta, "; ") + ")"
		}
		fmt.Fprintf(&b, "- `%s`: %s%s\n", s.Name, strings.Join(strings.Fields(s.Description), " "), suffix)
	}
	return b.String()
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}
