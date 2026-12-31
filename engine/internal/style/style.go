package style

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/NCG77/relic/engine/internal/guardrail"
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

// WriteOptions controls safety checks performed before mutating STYLE.md.
type WriteOptions struct {
	// AllowSecrets bypasses the local secret/PII guardrail when true.
	AllowSecrets bool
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
	return readStyleFileWithDefault(stylePath, createDefault, defaultHeader)
}

func readStyleFileWithDefault(stylePath string, createDefault bool, header string) (string, error) {
	info, statErr := os.Lstat(stylePath)
	if statErr != nil {
		if os.IsNotExist(statErr) && createDefault {
			if header == "" {
				header = defaultHeader
			}
			return header, nil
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
	return AppendRuleWithOptions(stylePath, section, rule, WriteOptions{})
}

// AppendRuleWithOptions behaves like AppendRule with explicit WriteOptions.
func AppendRuleWithOptions(stylePath, section, rule string, opts WriteOptions) (added bool, err error) {
	count, _, err := AppendRulesWithOptions(stylePath, section, []string{rule}, defaultHeader, opts)
	return count > 0, err
}

// AppendRules adds bullet rules under section in stylePath (creating STYLE.md if absent).
// Duplicate rules (case-insensitive against existing file content or earlier batch entries) are skipped.
// It returns the number of rules added and the final STYLE.md content.
func AppendRules(stylePath, section string, rules []string) (added int, content string, err error) {
	return AppendRulesWithHeader(stylePath, section, rules, defaultHeader)
}

// AppendRulesWithHeader behaves like AppendRules but uses header when initializing a missing or empty file.
func AppendRulesWithHeader(stylePath, section string, rules []string, header string) (added int, content string, err error) {
	return AppendRulesWithOptions(stylePath, section, rules, header, WriteOptions{})
}

// AppendRulesWithOptions behaves like AppendRulesWithHeader with explicit WriteOptions.
func AppendRulesWithOptions(stylePath, section string, rules []string, header string, opts WriteOptions) (added int, content string, err error) {
	cleanSection, err := sanitizeSection(section)
	if err != nil {
		return 0, "", err
	}
	if len(rules) == 0 {
		return 0, "", nil
	}
	cleanedRules := make([]string, len(rules))
	for i, r := range rules {
		c, err := sanitizeRule(r)
		if err != nil {
			return 0, "", err
		}
		cleanedRules[i] = c
	}

	if !opts.AllowSecrets {
		toScan := make([]string, 0, len(cleanedRules)+1)
		toScan = append(toScan, cleanSection)
		toScan = append(toScan, cleanedRules...)
		if err := guardrail.CheckTexts(toScan...); err != nil {
			return 0, "", err
		}
	}

	if header == "" {
		header = defaultHeader
	}
	raw, err := readStyleFileWithDefault(stylePath, true, header)
	if err != nil {
		return 0, "", err
	}

	seen := make(map[string]struct{})
	for _, line := range strings.Split(raw, "\n") {
		if text, ok := extractBulletText(line); ok {
			seen[strings.ToLower(text)] = struct{}{}
		}
	}

	var toAdd []string
	for _, c := range cleanedRules {
		lower := strings.ToLower(c)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		toAdd = append(toAdd, c)
	}
	if len(toAdd) == 0 {
		return 0, raw, nil
	}

	updated := insertRulesIntoSection(raw, cleanSection, toAdd, header)
	if err := writeStyleAtomic(stylePath, updated); err != nil {
		return 0, "", err
	}
	return len(toAdd), updated, nil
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
	return ReplaceRuleWithOptions(stylePath, oldMatch, newRule, section, WriteOptions{})
}

// ReplaceRuleWithOptions behaves like ReplaceRule with explicit WriteOptions.
func ReplaceRuleWithOptions(stylePath, oldMatch, newRule, section string, opts WriteOptions) (oldText string, err error) {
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

	if !opts.AllowSecrets {
		if err := guardrail.CheckTexts(cleanSection, cleanNew); err != nil {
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

func insertRuleIntoSection(doc, section, rule string) string {
	return insertRulesIntoSection(doc, section, []string{rule}, defaultHeader)
}

func insertRulesIntoSection(doc, section string, rules []string, header string) string {
	if len(rules) == 0 {
		return doc
	}
	if header == "" {
		header = defaultHeader
	}
	trimmedDoc := strings.TrimRight(doc, "\n")
	if trimmedDoc == "" {
		trimmedDoc = strings.TrimRight(header, "\n")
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

	bullets := make([]string, len(rules))
	for i, r := range rules {
		bullets[i] = "- " + r
	}

	if sectionIdx == -1 {
		lines = append(lines, "", "## "+section, "")
		lines = append(lines, bullets...)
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

	out := make([]string, 0, len(lines)+len(bullets)+1)
	out = append(out, lines[:insertAt]...)
	if insertAt == sectionIdx+1 {
		out = append(out, "")
	}
	out = append(out, bullets...)
	out = append(out, lines[insertAt:]...)

	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}
