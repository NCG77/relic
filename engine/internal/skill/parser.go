package skill

import (
	"errors"
	"fmt"
	"io"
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
	normalized := normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, fmt.Errorf("skill %q must begin with YAML frontmatter delimiter '---'", filePath)
	}

	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return nil, fmt.Errorf("skill %q is missing closing YAML frontmatter delimiter '---'", filePath)
	}

	yamlBlock := strings.Join(lines[1:endIdx], "\n")
	var fm Frontmatter
	dec := yaml.NewDecoder(strings.NewReader(yamlBlock))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse frontmatter in %q: %w", filePath, err)
	}

	body := strings.Trim(strings.Join(lines[endIdx+1:], "\n"), "\n")

	return &Skill{
		Frontmatter: fm,
		Body:        body,
		FilePath:    filePath,
		DirName:     parentDirName,
	}, nil
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
