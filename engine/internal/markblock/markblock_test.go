package markblock

import "testing"

func TestUpsert(t *testing.T) {
	const (
		start = "<!-- relic:start -->"
		end   = "<!-- relic:end -->"
		block = start + "\nnew body\n" + end
	)

	tests := []struct {
		name     string
		existing string
		block    string
		start    string
		end      string
		want     string
	}{
		{
			name:     "empty existing",
			existing: "",
			block:    block,
			start:    start,
			end:      end,
			want:     block + "\n",
		},
		{
			name:     "only newlines existing",
			existing: "\r\n\r\n",
			block:    block,
			start:    start,
			end:      end,
			want:     block + "\n",
		},
		{
			name:     "append to user content",
			existing: "# User Notes\n",
			block:    block,
			start:    start,
			end:      end,
			want:     "# User Notes\n\n" + block + "\n",
		},
		{
			name:     "replace existing block preserving surrounding content",
			existing: "# Header\n\n" + start + "\nold\n" + end + "\n\n# Footer\n",
			block:    block,
			start:    start,
			end:      end,
			want:     "# Header\n\n" + block + "\n\n# Footer\n",
		},
		{
			name:     "CRLF whitespace around markers and nested end marker",
			existing: "# Header\r\n\r\n \t <!-- relic:start --> \t \r\nold\r\n<!-- relic:end -->\r\ncanary\r\n<!-- relic:end --> \t \r\n\r\n    indented user line\r\n",
			block:    start + "\r\nnew body\r\n" + end,
			start:    start,
			end:      end,
			want:     "# Header\n\n" + block + "\n\n    indented user line\n",
		},
		{
			name:     "replace block at start of file",
			existing: "\t " + start + "\nold\n" + end + " \t\n\n# Footer\n",
			block:    block,
			start:    start,
			end:      end,
			want:     block + "\n\n# Footer\n",
		},
		{
			name:     "replace block at end of file",
			existing: "# Header\n\n" + start + "\nold\n" + end + "\n",
			block:    block,
			start:    start,
			end:      end,
			want:     "# Header\n\n" + block + "\n",
		},
		{
			name:     "adjacent coexisting exclude blocks",
			existing: "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nOLD.md\n# relic:end\n",
			block:    "# relic:start\nCLAUDE.md\n# relic:end",
			start:    "# relic:start",
			end:      "# relic:end",
			want:     "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nCLAUDE.md\n# relic:end\n",
		},
		{
			name:     "inverted markers appends new block",
			existing: end + "\ncontent\n" + start + "\n",
			block:    block,
			start:    start,
			end:      end,
			want:     end + "\ncontent\n" + start + "\n\n" + block + "\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Upsert(tc.existing, tc.block, tc.start, tc.end)
			if got != tc.want {
				t.Fatalf("Upsert() mismatch:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	const (
		start = "<!-- relic:start -->"
		end   = "<!-- relic:end -->"
	)

	tests := []struct {
		name        string
		existing    string
		start       string
		end         string
		want        string
		wantChanged bool
	}{
		{
			name:        "missing markers returns original unchanged",
			existing:    "# User\r\ncontent\r\n",
			start:       start,
			end:         end,
			want:        "# User\r\ncontent\r\n",
			wantChanged: false,
		},
		{
			name:        "inverted markers returns original unchanged",
			existing:    end + "\n" + start + "\n",
			start:       start,
			end:         end,
			want:        end + "\n" + start + "\n",
			wantChanged: false,
		},
		{
			name:        "only block returns empty string",
			existing:    "  " + start + "\nmanaged\n" + end + "\t\n",
			start:       start,
			end:         end,
			want:        "",
			wantChanged: true,
		},
		{
			name:        "only after content remains",
			existing:    start + "\nmanaged\n" + end + "\n\n# Footer\n",
			start:       start,
			end:         end,
			want:        "# Footer\n",
			wantChanged: true,
		},
		{
			name:        "only before content remains",
			existing:    "# Header\n\n" + start + "\nmanaged\n" + end + "\n",
			start:       start,
			end:         end,
			want:        "# Header\n",
			wantChanged: true,
		},
		{
			name:        "CRLF spaces tabs and nested end marker",
			existing:    "# Header\r\n\r\n\t <!-- relic:start --> \t\r\nold\r\n<!-- relic:end -->\r\ncanary\r\n<!-- relic:end -->  \r\n\r\n    indented user line\r\n",
			start:       start,
			end:         end,
			want:        "# Header\n\n    indented user line\n",
			wantChanged: true,
		},
		{
			name:        "remove sync block preserving adjacent memory block",
			existing:    "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nCLAUDE.md\n# relic:end\n",
			start:       "# relic:start",
			end:         "# relic:end",
			want:        "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n",
			wantChanged: true,
		},
		{
			name:        "remove memory block preserving adjacent sync block",
			existing:    "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nCLAUDE.md\n# relic:end\n",
			start:       "# relic:memory:start",
			end:         "# relic:memory:end",
			want:        "# user rules\n*.log\n\n# relic:start\nCLAUDE.md\n# relic:end\n",
			wantChanged: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := Remove(tc.existing, tc.start, tc.end)
			if changed != tc.wantChanged {
				t.Fatalf("Remove() changed = %v, want %v", changed, tc.wantChanged)
			}
			if got != tc.want {
				t.Fatalf("Remove() mismatch:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}
