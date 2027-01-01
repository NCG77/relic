package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Frontmatter represents the YAML metadata block at the top of a SKILL.md file.
type Frontmatter struct {
	Name                   string   `yaml:"name"`
	Description            string   `yaml:"description"`
	License                string   `yaml:"license,omitempty"`
	Profiles               []string `yaml:"profiles,omitempty"`
	DisableModelInvocation bool     `yaml:"disable-model-invocation,omitempty"`
}

// Skill holds a parsed SKILL.md document and its source location metadata.
type Skill struct {
	Frontmatter
	Body     string
	FilePath string
	DirName  string
}

// CommandFrontmatter represents the YAML metadata block at the top of a commands/<slug>.md file.
type CommandFrontmatter struct {
	Name        string   `yaml:"name,omitempty"`
	Description string   `yaml:"description"`
	Profiles    []string `yaml:"profiles,omitempty"`
	Model       string   `yaml:"model,omitempty"`
	Tools       []string `yaml:"tools,omitempty"`
}

// Command holds a parsed commands/<slug>.md document and its source location metadata.
type Command struct {
	CommandFrontmatter
	Slug     string
	Body     string
	FilePath string
}

// AgentFrontmatter represents the YAML metadata block at the top of an agents/<slug>.md file.
type AgentFrontmatter struct {
	Name        string   `yaml:"name,omitempty"`
	Description string   `yaml:"description"`
	Profiles    []string `yaml:"profiles,omitempty"`
	Model       string   `yaml:"model,omitempty"`
	Tools       []string `yaml:"tools,omitempty"`
}

// Agent holds a parsed agents/<slug>.md document and its source location metadata.
type Agent struct {
	AgentFrontmatter
	Slug     string
	Body     string
	FilePath string
}

type rawArtifactFrontmatter struct {
	Name        string    `yaml:"name,omitempty"`
	Description string    `yaml:"description"`
	Profiles    []string  `yaml:"profiles,omitempty"`
	Model       string    `yaml:"model,omitempty"`
	Tools       yaml.Node `yaml:"tools,omitempty"`
}

// ParseFile reads a SKILL.md file from disk and parses its frontmatter and body.
func ParseFile(path string) (*Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read skill file %q: %w", path, err)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = filepath.Clean(path)
	}
	parentDirName := filepath.Base(filepath.Dir(absPath))

	return Parse(string(data), parentDirName, path)
}

// Parse extracts YAML frontmatter and the Markdown body from raw SKILL.md content.
func Parse(content, parentDirName, filePath string) (*Skill, error) {
	yamlBlock, body, err := splitFrontmatter(content, filePath, "skill")
	if err != nil {
		return nil, err
	}

	var fm Frontmatter
	if err := yaml.Unmarshal([]byte(yamlBlock), &fm); err != nil {
		return nil, fmt.Errorf("parse frontmatter in %q: %w", filePath, err)
	}

	return &Skill{
		Frontmatter: fm,
		Body:        body,
		FilePath:    filePath,
		DirName:     parentDirName,
	}, nil
}

// ParseCommandFile reads a commands/<slug>.md file from disk and parses its frontmatter and body.
func ParseCommandFile(path string) (*Command, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read command file %q: %w", path, err)
	}
	slug := strings.TrimSuffix(filepath.Base(path), ".md")
	return ParseCommand(string(data), slug, path)
}

// ParseCommand extracts YAML frontmatter and the Markdown body from raw command file content.
func ParseCommand(content, slug, filePath string) (*Command, error) {
	fm, body, err := parseArtifact(content, slug, filePath, "command")
	if err != nil {
		return nil, err
	}
	return &Command{
		CommandFrontmatter: CommandFrontmatter{
			Name:        fm.Name,
			Description: fm.Description,
			Profiles:    fm.Profiles,
			Model:       fm.Model,
			Tools:       fm.Tools,
		},
		Slug:     slug,
		Body:     body,
		FilePath: filePath,
	}, nil
}

// ParseAgentFile reads an agents/<slug>.md file from disk and parses its frontmatter and body.
func ParseAgentFile(path string) (*Agent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read agent file %q: %w", path, err)
	}
	slug := strings.TrimSuffix(filepath.Base(path), ".md")
	return ParseAgent(string(data), slug, path)
}

// ParseAgent extracts YAML frontmatter and the Markdown body from raw subagent file content.
func ParseAgent(content, slug, filePath string) (*Agent, error) {
	fm, body, err := parseArtifact(content, slug, filePath, "agent")
	if err != nil {
		return nil, err
	}
	return &Agent{
		AgentFrontmatter: AgentFrontmatter{
			Name:        fm.Name,
			Description: fm.Description,
			Profiles:    fm.Profiles,
			Model:       fm.Model,
			Tools:       fm.Tools,
		},
		Slug:     slug,
		Body:     body,
		FilePath: filePath,
	}, nil
}

func parseArtifact(content, slug, filePath, kind string) (CommandFrontmatter, string, error) {
	yamlBlock, body, err := splitFrontmatter(content, filePath, kind)
	if err != nil {
		return CommandFrontmatter{}, "", err
	}

	var raw rawArtifactFrontmatter
	if err := yaml.Unmarshal([]byte(yamlBlock), &raw); err != nil {
		return CommandFrontmatter{}, "", fmt.Errorf("parse frontmatter in %q: %w", filePath, err)
	}

	tools, err := parseToolsNode(raw.Tools)
	if err != nil {
		return CommandFrontmatter{}, "", fmt.Errorf("parse tools in %q: %w", filePath, err)
	}

	name := strings.TrimSpace(raw.Name)
	if name == "" {
		name = slug
	}

	return CommandFrontmatter{
		Name:        name,
		Description: raw.Description,
		Profiles:    raw.Profiles,
		Model:       strings.TrimSpace(raw.Model),
		Tools:       tools,
	}, body, nil
}

func parseToolsNode(node yaml.Node) ([]string, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	switch node.Kind {
	case yaml.SequenceNode:
		var list []string
		if err := node.Decode(&list); err != nil {
			return nil, err
		}
		var out []string
		for _, item := range list {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, nil
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return nil, nil
		}
		var s string
		if err := node.Decode(&s); err != nil {
			return nil, err
		}
		var out []string
		for _, part := range strings.Split(s, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("tools must be a list of strings or comma-separated string")
	}
}

func splitFrontmatter(content, filePath, kind string) (string, string, error) {
	normalized := normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return "", "", fmt.Errorf("%s %q must begin with YAML frontmatter delimiter '---'", kind, filePath)
	}

	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return "", "", fmt.Errorf("%s %q is missing closing YAML frontmatter delimiter '---'", kind, filePath)
	}

	yamlBlock := strings.Join(lines[1:endIdx], "\n")
	body := strings.Trim(strings.Join(lines[endIdx+1:], "\n"), "\n")
	return yamlBlock, body, nil
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
