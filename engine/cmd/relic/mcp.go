package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
)

type sourceInput struct {
	Source string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo slug, or local path; defaults to active Relic brain"`
}

type loadSkillInput struct {
	SkillName string `json:"skill_name" jsonschema:"Exact name of the skill to load"`
	Source    string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo slug, or local path; defaults to active Relic brain"`
}

type loadProfileInput struct {
	Profile string `json:"profile" jsonschema:"Profile name to load (e.g. coding, review, docs)"`
	Source  string `json:"source,omitempty" jsonschema:"Optional GitHub repo URL, owner/repo slug, or local path; defaults to active Relic brain"`
}

type saveStyleRuleInput struct {
	Rule    string `json:"rule" jsonschema:"Concise personal coding-style preference or rule to save into STYLE.md"`
	Section string `json:"section,omitempty" jsonschema:"Optional STYLE.md section heading (e.g. General, Naming & Structure, Error Handling, Testing & Tooling, Avoid)"`
}

func runMCP(args []string, stderr io.Writer) int {
	var defaultSource string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stderr, "Usage: relic mcp [--source <github-url | owner/repo | local-path>]")
			return 0
		case arg == "--source" || strings.HasPrefix(arg, "--source="):
			val, nextIdx, err := readFlagValue(args, i, "--source")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			defaultSource = val
		default:
			fmt.Fprintf(stderr, "unknown flag %q\n", arg)
			return 2
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	server := newMCPServer(defaultSource)
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "relic mcp error: %v\n", err)
		return 1
	}
	return 0
}

func newMCPServer(defaultSource string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "relic",
		Version: "0.2.0",
	}, nil)

	resolveForTool := func(source string) (string, *skill.Brain, error) {
		effective := strings.TrimSpace(source)
		if effective == "" {
			effective = defaultSource
		}
		entry, brain, err := resolveBrain(effective)
		if err != nil {
			return "", nil, err
		}
		return entry.Name, brain, nil
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_style",
		Description: "Load the user's personal coding style (STYLE.md) and engineering rules (AGENTS.md) from the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
		name, brain, err := resolveForTool(in.Source)
		if err != nil {
			return nil, nil, err
		}
		combined := brain.CombinedInstructions()
		if strings.TrimSpace(combined) == "" {
			return textResult(fmt.Sprintf("Brain %q has no AGENTS.md or STYLE.md instructions.", name)), nil, nil
		}
		return textResult(combined), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_skills",
		Description: "List all available skills and profiles in the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in sourceInput) (*mcp.CallToolResult, any, error) {
		name, brain, err := resolveForTool(in.Source)
		if err != nil {
			return nil, nil, err
		}
		return textResult(formatSkillsIndex(name, brain)), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_skill",
		Description: "Load the full SKILL.md instructions for a specific skill from the active Relic brain or a provided GitHub/local repo.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in loadSkillInput) (*mcp.CallToolResult, any, error) {
		skillName := strings.TrimSpace(in.SkillName)
		if skillName == "" {
			return nil, nil, errors.New("skill_name must not be empty")
		}
		name, brain, err := resolveForTool(in.Source)
		if err != nil {
			return nil, nil, err
		}
		for _, s := range brain.Skills {
			if s.Name == skillName {
				raw, readErr := os.ReadFile(s.FilePath)
				if readErr != nil {
					return nil, nil, fmt.Errorf("read skill %q: %w", skillName, readErr)
				}
				return textResult(string(raw)), nil, nil
			}
		}
		return nil, nil, fmt.Errorf("skill %q not found in brain %q", skillName, name)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_profile",
		Description: "Load merged AGENTS.md, STYLE.md, and all enabled skills matching a profile (e.g. coding, review, docs).",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in loadProfileInput) (*mcp.CallToolResult, any, error) {
		profile := strings.TrimSpace(in.Profile)
		if profile == "" {
			return nil, nil, errors.New("profile must not be empty")
		}
		name, brain, err := resolveForTool(in.Source)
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
			return nil, nil, fmt.Errorf("no active skills match profile %q in brain %q", profile, name)
		}

		var b strings.Builder
		b.WriteString(brain.CombinedInstructions())
		for _, s := range matched {
			b.WriteString("\n---\n\n")
			fmt.Fprintf(&b, "## Skill: `%s`\n\n> **Description:** %s\n\n%s\n", s.Name, strings.TrimSpace(s.Description), strings.TrimSpace(s.Body))
		}
		return textResult(b.String()), nil, nil
	})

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

		entry, brain, err := resolveBrain(defaultSource)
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

		committed, commitErr := gitops.CommitFile(entry.LocalPath, "STYLE.md", "style: "+rule)
		if commitErr != nil {
			return textResult(fmt.Sprintf("Saved rule to %s under %q (git commit warning: %v).", brain.StylePath, section, commitErr)), nil, nil
		}

		var msg strings.Builder
		fmt.Fprintf(&msg, "Saved rule to %s under %q", brain.StylePath, section)
		if committed {
			msg.WriteString(" and created a local git commit")
		}
		msg.WriteString(".")
		if entry.IsRemote {
			fmt.Fprintf(&msg, " Note: %q is a cached clone of %s; use a local clone via `relic use <path>` if you want to push.", entry.Name, entry.Source)
		} else if gitops.IsGitRepo(entry.LocalPath) {
			msg.WriteString(" Run `relic push` when ready to push to GitHub.")
		}
		return textResult(msg.String()), nil, nil
	})

	return server
}

func formatSkillsIndex(brainName string, brain *skill.Brain) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", brainName)
	fmt.Fprintf(&b, "Style rules in STYLE.md: %d\n\n", style.CountRules(brain.StyleMD))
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
