package style

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	defaultHeader = "# Personal Coding Style\n"

	// MaxRecommendedRules is the soft budget before Relic warns about STYLE.md growth.
	MaxRecommendedRules = 40
	// MaxRecommendedLines is the soft line-count budget before Relic warns about STYLE.md growth.
	MaxRecommendedLines = 100
	// MaxRuleLength caps individual rule length to prevent prompt bloat or accidental pastes.
	MaxRuleLength = 500
)

// Rule represents a single coding-style bullet item and its parent Markdown section.
type Rule struct {
	Section string
	Text    string
}

func sanitizeRule(rule string) (string, error) {
	if strings.ContainsRune(rule, '\x00') || strings.ContainsAny(rule, "\r\n") {
		return "", errors.New("rule must be a single line without control characters")
	}
	clean := strings.TrimSpace(rule)
	clean = strings.TrimPrefix(clean, "- ")
	clean = strings.TrimPrefix(clean, "* ")
	clean = strings.TrimSpace(clean)
	if clean == "" || clean == "-" || clean == "*" {
		return "", errors.New("rule must not be empty")
	}
	if utf8.RuneCountInString(clean) > MaxRuleLength {
		return "", fmt.Errorf("rule exceeds maximum length of %d characters", MaxRuleLength)
	}
	return clean, nil
}

func sanitizeSection(section string) (string, error) {
	if strings.ContainsRune(section, '\x00') || strings.ContainsAny(section, "\r\n") {
		return "", errors.New("section must be a single line without control characters")
	}
	clean := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(section), "#"))
	if clean == "" {
		return "General", nil
	}
	return clean, nil
}

func readStyleFile(stylePath string, createDefault bool) (string, error) {
	info, statErr := os.Lstat(stylePath)
	if statErr != nil {
		if os.IsNotExist(statErr) && createDefault {
			return defaultHeader, nil
		}
		return "", statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to follow symlink %q", stylePath)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%q is a directory, not a file", stylePath)
	}
	data, err := os.ReadFile(stylePath)
	if err != nil {
		return "", fmt.Errorf("read %q: %w", stylePath, err)
	}
	return strings.ReplaceAll(strings.TrimPrefix(string(data), "\uFEFF"), "\r\n", "\n"), nil
}

func writeStyleAtomic(stylePath, content string) error {
	dir := filepath.Dir(stylePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", stylePath, err)
	}

	tmp, err := os.CreateTemp(dir, ".style-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %q: %w", stylePath, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write([]byte(content)); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, stylePath); err != nil {
		return fmt.Errorf("replace %q: %w", stylePath, err)
	}
	cleanup = false
	return nil
}

// AppendRule adds a bullet rule under section in stylePath (creating STYLE.md if absent).
// It returns added=false when an equivalent rule already exists in the file.
func AppendRule(stylePath, section, rule string) (added bool, err error) {
	cleanRule, err := sanitizeRule(rule)
	if err != nil {
		return false, err
	}
	cleanSection, err := sanitizeSection(section)
	if err != nil {
		return false, err
	}

	raw, err := readStyleFile(stylePath, true)
	if err != nil {
		return false, err
	}
	if hasRule(raw, cleanRule) {
		return false, nil
	}

	updated := insertRuleIntoSection(raw, cleanSection, cleanRule)
	if err := writeStyleAtomic(stylePath, updated); err != nil {
		return false, err
	}
	return true, nil
}

// ForgetRule removes a single matching bullet rule from stylePath.
// Exact case-insensitive match is tried first; otherwise a unique substring match is required.
func ForgetRule(stylePath, match string) (removedRule string, err error) {
	query := strings.TrimSpace(match)
	query = strings.TrimPrefix(query, "- ")
	query = strings.TrimPrefix(query, "* ")
	query = strings.TrimSpace(query)
	if query == "" {
		return "", errors.New("match query must not be empty")
	}

	raw, err := readStyleFile(stylePath, false)
	if err != nil {
		return "", err
	}

	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	idx, oldText, err := findUniqueRuleLine(lines, query)
	if err != nil {
		return "", err
	}

	out := append(lines[:idx], lines[idx+1:]...)
	updated := strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
	if err := writeStyleAtomic(stylePath, updated); err != nil {
		return "", err
	}
	return oldText, nil
}

// ReplaceRule replaces a single matching bullet rule with newRule.
// When section is empty, the rule is replaced in place; otherwise it moves to section.
func ReplaceRule(stylePath, oldMatch, newRule, section string) (oldText string, err error) {
	cleanNew, err := sanitizeRule(newRule)
	if err != nil {
		return "", err
	}
	hasSection := strings.TrimSpace(section) != ""
	var cleanSection string
	if hasSection {
		cleanSection, err = sanitizeSection(section)
		if err != nil {
			return "", err
		}
	}

	query := strings.TrimSpace(oldMatch)
	query = strings.TrimPrefix(query, "- ")
	query = strings.TrimPrefix(query, "* ")
	query = strings.TrimSpace(query)
	if query == "" {
		return "", errors.New("match query must not be empty")
	}

	raw, err := readStyleFile(stylePath, false)
	if err != nil {
		return "", err
	}

	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	idx, matchedText, err := findUniqueRuleLine(lines, query)
	if err != nil {
		return "", err
	}

	if hasSection {
		without := append(lines[:idx], lines[idx+1:]...)
		updated := insertRuleIntoSection(strings.Join(without, "\n")+"\n", cleanSection, cleanNew)
		if err := writeStyleAtomic(stylePath, updated); err != nil {
			return "", err
		}
		return matchedText, nil
	}

	leadingWS := lines[idx][:len(lines[idx])-len(strings.TrimLeft(lines[idx], " \t"))]
	lines[idx] = leadingWS + "- " + cleanNew
	updated := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
	if err := writeStyleAtomic(stylePath, updated); err != nil {
		return "", err
	}
	return matchedText, nil
}

func findUniqueRuleLine(lines []string, query string) (int, string, error) {
	target := strings.ToLower(query)
	var exactIdx []int
	var subIdx []int
	texts := make(map[int]string)

	for i, line := range lines {
		text, ok := extractBulletText(line)
		if !ok {
			continue
		}
		lower := strings.ToLower(text)
		texts[i] = text
		if lower == target {
			exactIdx = append(exactIdx, i)
		} else if strings.Contains(lower, target) {
			subIdx = append(subIdx, i)
		}
	}

	candidates := exactIdx
	if len(candidates) == 0 {
		candidates = subIdx
	}
	if len(candidates) == 0 {
		return -1, "", fmt.Errorf("no rule matching %q found in STYLE.md", query)
	}
	if len(candidates) > 1 {
		var choices []string
		for _, idx := range candidates {
			choices = append(choices, fmt.Sprintf("%q", texts[idx]))
		}
		return -1, "", fmt.Errorf("multiple rules match %q: %s (be more specific)", query, strings.Join(choices, ", "))
	}
	idx := candidates[0]
	return idx, texts[idx], nil
}

// ListRules returns all bullet rules in styleMD paired with their current ## section heading.
func ListRules(styleMD string) []Rule {
	normalized := strings.ReplaceAll(styleMD, "\r\n", "\n")
	section := "General"
	var rules []Rule
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			section = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if text, ok := extractBulletText(line); ok {
			rules = append(rules, Rule{Section: section, Text: text})
		}
	}
	return rules
}

// CountRules returns the number of Markdown bullet items in STYLE.md content.
func CountRules(styleMD string) int {
	return len(ListRules(styleMD))
}

// CheckBudget returns warning messages when STYLE.md exceeds recommended rule or line budgets.
func CheckBudget(styleMD string) []string {
	var warnings []string
	rules := CountRules(styleMD)
	if rules > MaxRecommendedRules {
		warnings = append(warnings, fmt.Sprintf("STYLE.md has %d rules (recommended <= %d); consider pruning with `relic forget`", rules, MaxRecommendedRules))
	}
	trimmed := strings.TrimSpace(strings.ReplaceAll(styleMD, "\r\n", "\n"))
	if trimmed != "" {
		lines := len(strings.Split(trimmed, "\n"))
		if lines > MaxRecommendedLines {
			warnings = append(warnings, fmt.Sprintf("STYLE.md has %d lines (recommended <= %d); keep rules concise to preserve agent context", lines, MaxRecommendedLines))
		}
	}
	return warnings
}

func extractBulletText(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trimmed, "- "):
		return strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")), true
	case strings.HasPrefix(trimmed, "* "):
		return strings.TrimSpace(strings.TrimPrefix(trimmed, "* ")), true
	default:
		return "", false
	}
}

func hasRule(doc, rule string) bool {
	target := strings.ToLower(strings.TrimSpace(rule))
	for _, line := range strings.Split(doc, "\n") {
		text, ok := extractBulletText(line)
		if ok && strings.ToLower(text) == target {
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
