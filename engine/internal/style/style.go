package style

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const defaultHeader = "# Personal Coding Style\n"

// AppendRule adds a bullet rule under section in stylePath (creating STYLE.md if absent).
// It returns added=false when an equivalent rule already exists in the file.
func AppendRule(stylePath, section, rule string) (added bool, err error) {
	cleanRule := strings.TrimSpace(rule)
	cleanRule = strings.TrimPrefix(cleanRule, "- ")
	cleanRule = strings.TrimPrefix(cleanRule, "* ")
	cleanRule = strings.TrimSpace(cleanRule)
	if cleanRule == "" {
		return false, errors.New("rule must not be empty")
	}

	cleanSection := strings.TrimSpace(section)
	if cleanSection == "" {
		cleanSection = "General"
	}

	var raw string
	data, readErr := os.ReadFile(stylePath)
	if readErr != nil {
		if !os.IsNotExist(readErr) {
			return false, fmt.Errorf("read %q: %w", stylePath, readErr)
		}
		raw = defaultHeader
	} else {
		raw = strings.ReplaceAll(strings.TrimPrefix(string(data), "\uFEFF"), "\r\n", "\n")
	}

	if hasRule(raw, cleanRule) {
		return false, nil
	}

	updated := insertRuleIntoSection(raw, cleanSection, cleanRule)
	if err := os.MkdirAll(filepath.Dir(stylePath), 0o755); err != nil {
		return false, fmt.Errorf("create directory for %q: %w", stylePath, err)
	}
	if err := os.WriteFile(stylePath, []byte(updated), 0o644); err != nil {
		return false, fmt.Errorf("write %q: %w", stylePath, err)
	}
	return true, nil
}

// CountRules returns the number of Markdown bullet items in STYLE.md content.
func CountRules(styleMD string) int {
	normalized := strings.ReplaceAll(styleMD, "\r\n", "\n")
	count := 0
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			count++
		}
	}
	return count
}

func hasRule(doc, rule string) bool {
	target := strings.ToLower(strings.TrimSpace(rule))
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "- "):
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		case strings.HasPrefix(trimmed, "* "):
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "* "))
		default:
			continue
		}
		if strings.ToLower(trimmed) == target {
			return true
		}
	}
	return false
}

func insertRuleIntoSection(doc, section, rule string) string {
	trimmedDoc := strings.TrimRight(doc, "\n")
	if trimmedDoc == "" {
		trimmedDoc = strings.TrimRight(defaultHeader, "\n")
	}
	lines := strings.Split(trimmedDoc, "\n")

	sectionIdx := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			heading := strings.TrimSpace(strings.TrimPrefix(t, "## "))
			if strings.EqualFold(heading, section) {
				sectionIdx = i
				break
			}
		}
	}

	bullet := "- " + rule
	if sectionIdx == -1 {
		lines = append(lines, "", "## "+section, "", bullet)
		return strings.Join(lines, "\n") + "\n"
	}

	nextSectionIdx := len(lines)
	for i := sectionIdx + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			nextSectionIdx = i
			break
		}
	}

	insertAt := nextSectionIdx
	for insertAt > sectionIdx+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
		insertAt--
	}

	out := make([]string, 0, len(lines)+2)
	out = append(out, lines[:insertAt]...)
	if insertAt == sectionIdx+1 {
		out = append(out, "")
	}
	out = append(out, bullet)
	out = append(out, lines[insertAt:]...)

	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}
