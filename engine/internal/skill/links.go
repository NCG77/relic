package skill

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type markdownLink struct {
	Target string
	Line   int
}

var (
	uriSchemePattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]+:`)
	refLinkDefPattern  = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:[ \t]*(.+)$`)
	fencedBlockPattern = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// extractMarkdownLinks scans Markdown content for inline links, image links,
// and reference-style link definitions while ignoring YAML frontmatter (when
// requested), fenced code blocks, HTML comments, and inline code spans.
func extractMarkdownLinks(content string, skipFrontmatter bool) []markdownLink {
	normalized := normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	startIdx := 0
	if skipFrontmatter && len(lines) > 0 && strings.TrimRight(lines[0], " \t") == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimRight(lines[i], " \t") == "---" {
				startIdx = i + 1
				break
			}
		}
	}

	var links []markdownLink
	var inFence bool
	var fenceChar byte
	var fenceLen int
	var inHTMLComment bool

	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		lineNum := i + 1

		if inFence {
			if isClosingFence(line, fenceChar, fenceLen) {
				inFence = false
			}
			continue
		}

		if ch, n, ok := openingFence(line); ok {
			inFence = true
			fenceChar = ch
			fenceLen = n
			continue
		}

		cleaned, commentOpen := stripHTMLComments(line, inHTMLComment)
		inHTMLComment = commentOpen
		if strings.TrimSpace(cleaned) == "" {
			continue
		}

		if m := refLinkDefPattern.FindStringSubmatch(cleaned); m != nil {
			if dest := parseLinkDestination(m[1]); dest != "" {
				links = append(links, markdownLink{Target: dest, Line: lineNum})
			}
			continue
		}

		stripped := stripInlineCodeSpans(cleaned)
		for _, dest := range extractInlineLinksFromLine(stripped) {
			links = append(links, markdownLink{Target: dest, Line: lineNum})
		}
	}

	return links
}

func openingFence(line string) (byte, int, bool) {
	m := fencedBlockPattern.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	fence := m[1]
	// Backtick info strings cannot contain backticks per CommonMark.
	if fence[0] == '`' {
		rest := line[strings.Index(line, fence)+len(fence):]
		if strings.ContainsRune(rest, '`') {
			return 0, 0, false
		}
	}
	return fence[0], len(fence), true
}

func isClosingFence(line string, fenceChar byte, fenceLen int) bool {
	trimmed := strings.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmed)
	if leadingSpaces > 3 {
		return false
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == fenceChar {
		count++
	}
	if count < fenceLen {
		return false
	}
	return strings.TrimSpace(trimmed[count:]) == ""
}

func stripHTMLComments(line string, inComment bool) (string, bool) {
	var b strings.Builder
	i := 0
	for i < len(line) {
		if inComment {
			end := strings.Index(line[i:], "-->")
			if end == -1 {
				return b.String(), true
			}
			i += end + 3
			inComment = false
			continue
		}
		start := strings.Index(line[i:], "<!--")
		if start == -1 {
			b.WriteString(line[i:])
			break
		}
		b.WriteString(line[i : i+start])
		i += start + 4
		inComment = true
	}
	return b.String(), inComment
}

// stripInlineCodeSpans replaces inline backtick code spans with spaces so links
// inside backticks are ignored without shifting surrounding syntax.
func stripInlineCodeSpans(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	i := 0
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			b.WriteByte(line[i])
			b.WriteByte(line[i+1])
			i += 2
			continue
		}
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		ticks := 0
		for i+ticks < len(line) && line[i+ticks] == '`' {
			ticks++
		}
		closeIdx := findClosingBackticks(line, i+ticks, ticks)
		if closeIdx == -1 {
			b.WriteString(line[i : i+ticks])
			i += ticks
			continue
		}
		for k := i; k < closeIdx+ticks; k++ {
			b.WriteByte(' ')
		}
		i = closeIdx + ticks
	}
	return b.String()
}

func findClosingBackticks(s string, start, ticks int) int {
	for i := start; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		if n == ticks {
			return i
		}
		i += n
	}
	return -1
}

// extractInlineLinksFromLine finds all inline Markdown links and images on a
// single line (with inline code spans already stripped).
func extractInlineLinksFromLine(line string) []string {
	var dests []string
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if line[i] != '[' {
			continue
		}
		closeBracket := findMatchingBracket(line, i)
		if closeBracket == -1 {
			continue
		}
		if closeBracket+1 >= len(line) || line[closeBracket+1] != '(' {
			continue
		}
		dest, endParen, ok := parseParenDestination(line, closeBracket+1)
		if !ok {
			continue
		}
		if dest != "" {
			dests = append(dests, dest)
		}
		// Advance past ')' unless nested links exist inside the label (e.g. [![img](a.png)](b.md)),
		// in which case we still let the outer loop inspect the inner label by not skipping it.
		if !strings.Contains(line[i+1:closeBracket], "](") {
			i = endParen
		}
	}
	return dests
}

func findMatchingBracket(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseParenDestination parses a Markdown inline link destination starting at '('.
func parseParenDestination(s string, openParen int) (string, int, bool) {
	i := openParen + 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return "", -1, false
	}

	if s[i] == '<' {
		start := i + 1
		i++
		for i < len(s) && s[i] != '>' {
			if s[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(s) {
			return "", -1, false
		}
		dest := strings.TrimSpace(s[start:i])
		endParen := strings.IndexByte(s[i+1:], ')')
		if endParen == -1 {
			return "", -1, false
		}
		return dest, i + 1 + endParen, true
	}

	start := i
	depth := 0
	destEnd := -1
	for i < len(s) {
		ch := s[i]
		if ch == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if ch == '(' {
			depth++
			i++
			continue
		}
		if ch == ')' {
			if depth == 0 {
				if destEnd == -1 {
					destEnd = i
				}
				return strings.TrimSpace(s[start:destEnd]), i, true
			}
			depth--
			i++
			continue
		}
		if (ch == ' ' || ch == '\t') && destEnd == -1 {
			destEnd = i
		}
		i++
	}
	return "", -1, false
}

// parseLinkDestination extracts the URL/path portion from a reference link definition.
func parseLinkDestination(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "<") {
		if end := strings.IndexByte(trimmed[1:], '>'); end != -1 {
			return strings.TrimSpace(trimmed[1 : 1+end])
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func isIgnoredLinkTarget(target string) bool {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return true
	}
	if strings.HasPrefix(trimmed, "#") {
		return true
	}
	if strings.HasPrefix(trimmed, "//") {
		return true
	}
	if uriSchemePattern.MatchString(trimmed) {
		return true
	}
	return false
}

func validateRelativeLinksInFile(brainRoot, filePath, content string, skipFrontmatter bool) []ValidationError {
	links := extractMarkdownLinks(content, skipFrontmatter)
	if len(links) == 0 {
		return nil
	}

	absRoot, err := filepath.Abs(brainRoot)
	if err != nil {
		absRoot = filepath.Clean(brainRoot)
	}
	absFile, err := filepath.Abs(filePath)
	if err != nil {
		absFile = filepath.Clean(filePath)
	}
	sourceDir := filepath.Dir(absFile)

	var errs []ValidationError
	for _, link := range links {
		if isIgnoredLinkTarget(link.Target) {
			continue
		}

		pathPart := link.Target
		if idx := strings.IndexByte(pathPart, '#'); idx != -1 {
			pathPart = pathPart[:idx]
		}
		if idx := strings.IndexByte(pathPart, '?'); idx != -1 {
			pathPart = pathPart[:idx]
		}
		pathPart = strings.TrimSpace(pathPart)
		if pathPart == "" {
			continue
		}

		if unescaped, err := url.PathUnescape(pathPart); err == nil {
			pathPart = unescaped
		}

		var resolved string
		if strings.HasPrefix(pathPart, "/") {
			resolved = filepath.Join(absRoot, filepath.FromSlash(strings.TrimPrefix(pathPart, "/")))
		} else {
			resolved = filepath.Join(sourceDir, filepath.FromSlash(pathPart))
		}
		resolved = filepath.Clean(resolved)

		relToRoot, relErr := filepath.Rel(absRoot, resolved)
		if relErr != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
			errs = append(errs, ValidationError{
				File:    filePath,
				Line:    link.Line,
				Field:   "links",
				Message: fmt.Sprintf("relative link %q escapes brain root", link.Target),
			})
			continue
		}

		info, statErr := os.Lstat(resolved)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				errs = append(errs, ValidationError{
					File:    filePath,
					Line:    link.Line,
					Field:   "links",
					Message: fmt.Sprintf("broken relative link %q (target %q does not exist)", link.Target, filepath.ToSlash(relToRoot)),
				})
			} else {
				errs = append(errs, ValidationError{
					File:    filePath,
					Line:    link.Line,
					Field:   "links",
					Message: fmt.Sprintf("broken relative link %q: %v", link.Target, statErr),
				})
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    filePath,
				Line:    link.Line,
				Field:   "links",
				Message: fmt.Sprintf("relative link %q points to a symlink", link.Target),
			})
		}
	}
	return errs
}
