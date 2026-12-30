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
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
)

type sourceInput struct {
	Source  string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL (including /tree/<branch>/<subpath>), owner/repo[@branch] slug, or local path"`
	Branch  string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
}

type loadSkillInput struct {
	SkillName string `json:"skill_name" jsonschema:"Exact name of the skill to load"`
	Source    string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo[@branch] slug, or local path"`
	Branch    string `json:"branch,omitempty" jsonschema:"Optional branch name override"`
	Refresh   bool   `json:"refresh,omitempty" jsonschema:"Set true to force a git pull from origin"`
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
		return resolveBrain(effectiveSource, effectiveBranch, refresh)
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_style",
		Description: "Load the user's personal coding style (STYLE.md) and engineering rules (AGENTS.md) from the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(in.Source, in.Branch, in.Refresh)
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
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_skills",
		Description: "List all available skills and profiles in the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
		entry, brain, err := resolveForTool(in.Source, in.Branch, in.Refresh)
		if err != nil {
			return nil, nil, err
		}
		return textResult(formatSkillsIndex(entry.Name, brain)), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_skill",
		Description: "Load the full SKILL.md instructions for a specific skill from the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in loadSkillInput) (*mcp.CallToolResult, any, error) {
		skillName := strings.TrimSpace(in.SkillName)
		if skillName == "" {
			return nil, nil, errors.New("skill_name must not be empty")
		}
		entry, brain, err := resolveForTool(in.Source, in.Branch, in.Refresh)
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
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_profile",
		Description: "Load merged AGENTS.md, STYLE.md, and all enabled skills matching a profile (e.g. coding, review, docs).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in loadProfileInput) (*mcp.CallToolResult, any, error) {
		profile := strings.TrimSpace(in.Profile)
		if profile == "" {
			return nil, nil, errors.New("profile must not be empty")
		}
		entry, brain, err := resolveForTool(in.Source, in.Branch, in.Refresh)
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
	})

	if !allowWrites {
		return server
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_style_rule",
		Description: "Save a new personal coding-style rule into the active Relic brain's STYLE.md and commit it locally.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in saveStyleRuleInput) (*mcp.CallToolResult, any, error) {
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
	committed, commitErr := gitops.CommitFile(entry.LocalPath, relStyle, commitMsg)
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
