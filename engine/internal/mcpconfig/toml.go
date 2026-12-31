package mcpconfig

import (
	"fmt"
	"strings"
)

type tomlSection struct {
	headerPath []string // nil for root/preamble before any table header
	isArray    bool
	startLine  int // inclusive
	endLine    int // exclusive
}

// mergeCodexTOML validates existing TOML content (if non-empty) and upserts the
// [mcp_servers.relic] table with the given command and args while preserving
// unrelated tables, keys, and comments.
func mergeCodexTOML(path, existing, command string, args []string) (updated string, changed bool, err error) {
	norm := normalizeNewlines(existing)
	block := renderRelicTOMLBlock(command, args)

	if strings.TrimSpace(norm) == "" {
		out := block + "\n"
		return out, out != norm, nil
	}

	sections, err := parseTOML(path, norm)
	if err != nil {
		return "", false, err
	}

	lines := splitLines(norm)
	matchIdx := -1
	for i, sec := range sections {
		if !sec.isArray && isRelicServerPath(sec.headerPath) {
			if matchIdx >= 0 {
				return "", false, fmt.Errorf("parse TOML %q: duplicate [mcp_servers.relic] table", path)
			}
			matchIdx = i
		}
	}

	blockLines := strings.Split(block, "\n")

	if matchIdx >= 0 {
		sec := sections[matchIdx]
		// Preserve trailing blank lines that separate this section from the next table.
		contentEnd := sec.endLine
		for contentEnd > sec.startLine && strings.TrimSpace(lines[contentEnd-1]) == "" {
			contentEnd--
		}
		var outLines []string
		outLines = append(outLines, lines[:sec.startLine]...)
		outLines = append(outLines, blockLines...)
		outLines = append(outLines, lines[contentEnd:]...)
		out := strings.TrimRight(strings.Join(outLines, "\n"), "\n") + "\n"
		return out, out != norm, nil
	}

	trimmed := strings.TrimRight(norm, "\n")
	out := trimmed + "\n\n" + block + "\n"
	return out, out != norm, nil
}

// removeCodexTOML validates existing TOML content and removes the [mcp_servers.relic]
// table (and any [mcp_servers.relic.*] sub-tables). It returns deleteFile=true when
// no other keys or tables remain in the file.
func removeCodexTOML(path, existing string) (updated string, removed bool, deleteFile bool, err error) {
	norm := normalizeNewlines(existing)
	if strings.TrimSpace(norm) == "" {
		return norm, false, false, nil
	}

	sections, err := parseTOML(path, norm)
	if err != nil {
		return "", false, false, err
	}

	lines := splitLines(norm)
	dropLine := make([]bool, len(lines))
	for _, sec := range sections {
		if isRelicServerOrSubtable(sec.headerPath) {
			removed = true
			for i := sec.startLine; i < sec.endLine; i++ {
				dropLine[i] = true
			}
		}
	}
	if !removed {
		return norm, false, false, nil
	}

	var kept []string
	for i, line := range lines {
		if !dropLine[i] {
			kept = append(kept, line)
		}
	}

	// Collapse excessive blank lines left at the removal boundary.
	cleaned := collapseBlankLines(kept)
	out := strings.TrimSpace(strings.Join(cleaned, "\n"))
	if out == "" {
		return "", true, true, nil
	}

	// Check if any non-comment TOML content remains.
	hasOtherContent := false
	for _, line := range cleaned {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			hasOtherContent = true
			break
		}
	}
	if !hasOtherContent {
		return "", true, true, nil
	}

	return out + "\n", true, false, nil
}

func renderRelicTOMLBlock(command string, args []string) string {
	var b strings.Builder
	b.WriteString("[mcp_servers.relic]\n")
	fmt.Fprintf(&b, "command = %s\n", formatTOMLString(command))
	quotedArgs := make([]string, len(args))
	for i, a := range args {
		quotedArgs[i] = formatTOMLString(a)
	}
	fmt.Fprintf(&b, "args = [%s]", strings.Join(quotedArgs, ", "))
	return b.String()
}

func formatTOMLString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func isRelicServerPath(parts []string) bool {
	return len(parts) == 2 && parts[0] == "mcp_servers" && parts[1] == "relic"
}

func isRelicServerOrSubtable(parts []string) bool {
	return len(parts) >= 2 && parts[0] == "mcp_servers" && parts[1] == "relic"
}

func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func splitLines(norm string) []string {
	if norm == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(norm, "\n"), "\n")
}

func collapseBlankLines(lines []string) []string {
	var out []string
	prevBlank := true
	for _, line := range lines {
		isBlank := strings.TrimSpace(line) == ""
		if isBlank {
			if prevBlank {
				continue
			}
			prevBlank = true
			out = append(out, "")
			continue
		}
		prevBlank = false
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// parseTOML validates TOML structure (headers, key-value lines, strings, arrays, inline tables)
// and returns the list of top-level sections with line ranges.
func parseTOML(path, norm string) ([]tomlSection, error) {
	lines := splitLines(norm)
	var sections []tomlSection
	current := tomlSection{headerPath: nil, startLine: 0}

	inMultiDouble := false
	inMultiSingle := false
	bracketDepth := 0
	braceDepth := 0

	for idx, rawLine := range lines {
		lineNum := idx + 1
		if inMultiDouble || inMultiSingle || bracketDepth > 0 || braceDepth > 0 {
			var scanErr error
			inMultiDouble, inMultiSingle, bracketDepth, braceDepth, scanErr = scanTOMLValueFragment(
				rawLine, inMultiDouble, inMultiSingle, bracketDepth, braceDepth,
			)
			if scanErr != nil {
				return nil, fmt.Errorf("parse TOML %q line %d: %w", path, lineNum, scanErr)
			}
			continue
		}

		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if strings.HasPrefix(trimmed, "[") {
			parts, isArr, err := parseTOMLTableHeader(trimmed)
			if err != nil {
				return nil, fmt.Errorf("parse TOML %q line %d: %w", path, lineNum, err)
			}
			current.endLine = idx
			if current.headerPath != nil || current.endLine > current.startLine {
				sections = append(sections, current)
			}
			current = tomlSection{
				headerPath: parts,
				isArray:    isArr,
				startLine:  idx,
			}
			continue
		}

		valPart, err := parseTOMLKeyValueLine(trimmed)
		if err != nil {
			return nil, fmt.Errorf("parse TOML %q line %d: %w", path, lineNum, err)
		}
		var scanErr error
		inMultiDouble, inMultiSingle, bracketDepth, braceDepth, scanErr = scanTOMLValueFragment(
			valPart, false, false, 0, 0,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("parse TOML %q line %d: %w", path, lineNum, scanErr)
		}
	}

	if inMultiDouble || inMultiSingle {
		return nil, fmt.Errorf("parse TOML %q: unterminated multiline string", path)
	}
	if bracketDepth > 0 {
		return nil, fmt.Errorf("parse TOML %q: unterminated array '['", path)
	}
	if braceDepth > 0 {
		return nil, fmt.Errorf("parse TOML %q: unterminated inline table '{'", path)
	}

	current.endLine = len(lines)
	if current.headerPath != nil || current.endLine > current.startLine {
		sections = append(sections, current)
	}

	return sections, nil
}

func parseTOMLTableHeader(trimmed string) ([]string, bool, error) {
	isArray := strings.HasPrefix(trimmed, "[[")
	openLen := 1
	closeToken := "]"
	if isArray {
		openLen = 2
		closeToken = "]]"
	}

	rest := trimmed[openLen:]
	// Find the closing bracket outside of quoted strings.
	inDouble := false
	inSingle := false
	escaped := false
	closeIdx := -1
	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == ']' {
			if isArray {
				if i+1 < len(rest) && rest[i+1] == ']' {
					closeIdx = i
					break
				}
				return nil, false, fmt.Errorf("expected %q in array table header", closeToken)
			}
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return nil, false, fmt.Errorf("unclosed table header %q", trimmed)
	}

	trailing := strings.TrimSpace(rest[closeIdx+len(closeToken):])
	if trailing != "" && !strings.HasPrefix(trailing, "#") {
		return nil, false, fmt.Errorf("unexpected trailing characters %q after table header", trailing)
	}

	keyExpr := strings.TrimSpace(rest[:closeIdx])
	parts, err := parseTOMLDottedKey(keyExpr)
	if err != nil {
		return nil, false, err
	}
	return parts, isArray, nil
}

func parseTOMLKeyValueLine(trimmed string) (string, error) {
	inDouble := false
	inSingle := false
	escaped := false
	eqIdx := -1
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '#' {
			break
		}
		if ch == '=' {
			eqIdx = i
			break
		}
	}
	if eqIdx < 0 {
		return "", fmt.Errorf("expected key = value assignment, got %q", trimmed)
	}
	keyPart := strings.TrimSpace(trimmed[:eqIdx])
	if _, err := parseTOMLDottedKey(keyPart); err != nil {
		return "", err
	}
	valPart := strings.TrimSpace(trimmed[eqIdx+1:])
	if valPart == "" || strings.HasPrefix(valPart, "#") {
		return "", fmt.Errorf("missing value for key %q", keyPart)
	}
	return valPart, nil
}

func parseTOMLDottedKey(expr string) ([]string, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("empty key")
	}
	var parts []string
	i := 0
	for {
		for i < len(expr) && (expr[i] == ' ' || expr[i] == '\t') {
			i++
		}
		if i >= len(expr) {
			return nil, fmt.Errorf("trailing dot in key %q", expr)
		}

		var part string
		switch expr[i] {
		case '"':
			i++
			var b strings.Builder
			closed := false
			for i < len(expr) {
				ch := expr[i]
				i++
				if ch == '\\' {
					if i >= len(expr) {
						return nil, fmt.Errorf("unterminated escape in key %q", expr)
					}
					b.WriteByte(expr[i])
					i++
					continue
				}
				if ch == '"' {
					closed = true
					break
				}
				b.WriteByte(ch)
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted key in %q", expr)
			}
			part = b.String()
		case '\'':
			i++
			start := i
			for i < len(expr) && expr[i] != '\'' {
				i++
			}
			if i >= len(expr) {
				return nil, fmt.Errorf("unterminated literal key in %q", expr)
			}
			part = expr[start:i]
			i++
		default:
			start := i
			for i < len(expr) && isTOMLBareKeyChar(expr[i]) {
				i++
			}
			if i == start {
				return nil, fmt.Errorf("invalid key character %q in %q", expr[i], expr)
			}
			part = expr[start:i]
		}
		parts = append(parts, part)

		for i < len(expr) && (expr[i] == ' ' || expr[i] == '\t') {
			i++
		}
		if i >= len(expr) {
			break
		}
		if expr[i] != '.' {
			return nil, fmt.Errorf("expected '.' in dotted key %q, got %q", expr, expr[i])
		}
		i++
	}
	return parts, nil
}

func isTOMLBareKeyChar(c byte) bool {
	return (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') ||
		c == '_' || c == '-'
}

func scanTOMLValueFragment(s string, inMultiDouble, inMultiSingle bool, bracketDepth, braceDepth int) (bool, bool, int, int, error) {
	inDouble := false
	inSingle := false
	escaped := false

	for i := 0; i < len(s); i++ {
		if inMultiDouble {
			if escaped {
				escaped = false
				continue
			}
			if s[i] == '\\' {
				escaped = true
				continue
			}
			if strings.HasPrefix(s[i:], `"""`) {
				inMultiDouble = false
				i += 2
			}
			continue
		}
		if inMultiSingle {
			if strings.HasPrefix(s[i:], `'''`) {
				inMultiSingle = false
				i += 2
			}
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if s[i] == '\\' {
				escaped = true
				continue
			}
			if s[i] == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if s[i] == '\'' {
				inSingle = false
			}
			continue
		}

		switch s[i] {
		case '#':
			return inMultiDouble, inMultiSingle, bracketDepth, braceDepth, nil
		case '"':
			if strings.HasPrefix(s[i:], `"""`) {
				inMultiDouble = true
				i += 2
			} else {
				inDouble = true
			}
		case '\'':
			if strings.HasPrefix(s[i:], `'''`) {
				inMultiSingle = true
				i += 2
			} else {
				inSingle = true
			}
		case '[':
			bracketDepth++
		case ']':
			bracketDepth--
			if bracketDepth < 0 {
				return false, false, 0, 0, fmt.Errorf("unexpected ']'")
			}
		case '{':
			braceDepth++
		case '}':
			braceDepth--
			if braceDepth < 0 {
				return false, false, 0, 0, fmt.Errorf("unexpected '}'")
			}
		}
	}

	if inDouble || inSingle {
		return false, false, 0, 0, fmt.Errorf("unterminated string literal")
	}
	return inMultiDouble, inMultiSingle, bracketDepth, braceDepth, nil
}
