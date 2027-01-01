package syncer

import (
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestEncodeTOMLString_StrictEscaping(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "plain ascii",
			in:   "hello world",
			want: `"hello world"`,
		},
		{
			name: "quotes and backslashes",
			in:   `say "hi" \ path\to\file`,
			want: `"say \"hi\" \\ path\\to\\file"`,
		},
		{
			name: "whitespace controls",
			in:   "line1\nline2\r\ntab\there\b\f",
			want: `"line1\nline2\r\ntab\there\b\f"`,
		},
		{
			name: "low control chars and DEL",
			in:   "a\x00b\x07c\x1fd\x7fe",
			want: `"a\u0000b\u0007c\u001Fd\u007Fe"`,
		},
		{
			name: "unicode preserved",
			in:   "café — 日本語",
			want: `"café — 日本語"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := encodeTOMLString(tc.in)
			if got != tc.want {
				t.Fatalf("encodeTOMLString(%q) = %s, want %s", tc.in, got, tc.want)
			}
		})
	}
}

func TestRenderCodexAgentTOML(t *testing.T) {
	agent := &skill.Agent{
		AgentFrontmatter: skill.AgentFrontmatter{
			Name:        "sec-reviewer",
			Description: `Reviews "critical" paths\inputs`,
			Model:       "gpt-5-codex",
			Tools:       []string{"Read", "Grep"},
		},
		Slug: "sec-reviewer",
		Body: "Line 1\nCheck \"quotes\" and \\slashes\\.",
	}

	got := renderCodexAgentTOML(agent)
	for _, want := range []string{
		`name = "sec-reviewer"`,
		`description = "Reviews \"critical\" paths\\inputs"`,
		`model = "gpt-5-codex"`,
		`tools = ["Read", "Grep"]`,
		`developer_instructions = "Line 1\nCheck \"quotes\" and \\slashes\\."`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected TOML output to contain %s, got:\n%s", want, got)
		}
	}
}
