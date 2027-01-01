package syncer

import (
	"fmt"
	"strings"

	"github.com/NCG77/relic/engine/internal/skill"
)

// renderCodexAgentTOML serializes a subagent definition into a Codex .toml file
// using only the Go standard library with strict TOML v1.0.0 string escaping.
func renderCodexAgentTOML(a *skill.Agent) string {
	var b strings.Builder
	b.WriteString("name = ")
	b.WriteString(encodeTOMLString(a.Name))
	b.WriteByte('\n')

	b.WriteString("description = ")
	b.WriteString(encodeTOMLString(strings.TrimSpace(a.Description)))
	b.WriteByte('\n')

	if model := strings.TrimSpace(a.Model); model != "" {
		b.WriteString("model = ")
		b.WriteString(encodeTOMLString(model))
		b.WriteByte('\n')
	}

	if len(a.Tools) > 0 {
		b.WriteString("tools = [")
		for i, tool := range a.Tools {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(encodeTOMLString(tool))
		}
		b.WriteString("]\n")
	}

	b.WriteString("developer_instructions = ")
	b.WriteString(encodeTOMLString(strings.TrimSpace(a.Body)))
	b.WriteByte('\n')

	return b.String()
}

// encodeTOMLString encodes s as a TOML v1.0.0 basic string literal wrapped in double quotes.
func encodeTOMLString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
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
