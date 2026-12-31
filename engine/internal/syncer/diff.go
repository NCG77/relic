package syncer

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	diffContextLines = 3
	maxDiffMatrix    = 4_000_000
)

type diffOpKind int

const (
	diffEqual diffOpKind = iota
	diffDelete
	diffInsert
)

type diffLine struct {
	kind diffOpKind
	text string
}

// isUTF8Text reports whether data is valid UTF-8 without NUL bytes.
func isUTF8Text(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}

// unifiedDiff computes a unified diff between oldText and newText for path.
// It returns an empty string if the normalized contents are identical.
func unifiedDiff(path, oldText, newText string) string {
	oldNorm := strings.ReplaceAll(oldText, "\r\n", "\n")
	newNorm := strings.ReplaceAll(newText, "\r\n", "\n")
	if oldNorm == newNorm {
		return ""
	}

	oldLines := splitDiffLines(oldNorm)
	newLines := splitDiffLines(newNorm)
	ops := computeLineDiff(oldLines, newLines)

	displayPath := filepath.ToSlash(path)
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n", displayPath)
	fmt.Fprintf(&b, "+++ b/%s\n", displayPath)

	type hunkRange struct {
		start int
		end   int
	}

	var ranges []hunkRange
	for i, op := range ops {
		if op.kind == diffEqual {
			continue
		}
		start := max(0, i-diffContextLines)
		end := min(len(ops), i+diffContextLines+1)
		if len(ranges) > 0 && start <= ranges[len(ranges)-1].end {
			if end > ranges[len(ranges)-1].end {
				ranges[len(ranges)-1].end = end
			}
		} else {
			ranges = append(ranges, hunkRange{start: start, end: end})
		}
	}

	for _, r := range ranges {
		oldStart, newStart := 1, 1
		for i := 0; i < r.start; i++ {
			switch ops[i].kind {
			case diffEqual:
				oldStart++
				newStart++
			case diffDelete:
				oldStart++
			case diffInsert:
				newStart++
			}
		}

		oldCount, newCount := 0, 0
		for i := r.start; i < r.end; i++ {
			switch ops[i].kind {
			case diffEqual:
				oldCount++
				newCount++
			case diffDelete:
				oldCount++
			case diffInsert:
				newCount++
			}
		}

		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}

		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for i := r.start; i < r.end; i++ {
			switch ops[i].kind {
			case diffEqual:
				b.WriteByte(' ')
			case diffDelete:
				b.WriteByte('-')
			case diffInsert:
				b.WriteByte('+')
			}
			b.WriteString(ops[i].text)
			b.WriteByte('\n')
		}
	}

	return b.String()
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(s, "\n")
	return strings.Split(trimmed, "\n")
}

func computeLineDiff(oldLines, newLines []string) []diffLine {
	// Trim common prefix and suffix to keep the DP table small for typical edits.
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}

	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	var ops []diffLine
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffLine{kind: diffEqual, text: oldLines[i]})
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]

	if len(midOld)*len(midNew) > maxDiffMatrix {
		for _, line := range midOld {
			ops = append(ops, diffLine{kind: diffDelete, text: line})
		}
		for _, line := range midNew {
			ops = append(ops, diffLine{kind: diffInsert, text: line})
		}
	} else {
		ops = append(ops, lcsDiff(midOld, midNew)...)
	}

	for i := oldEnd; i < len(oldLines); i++ {
		ops = append(ops, diffLine{kind: diffEqual, text: oldLines[i]})
	}
	return ops
}

func lcsDiff(a, b []string) []diffLine {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}

	// dp[i*(m+1)+j] is the LCS length of a[i:] and b[j:].
	stride := m + 1
	dp := make([]int, (n+1)*stride)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i*stride+j] = dp[(i+1)*stride+(j+1)] + 1
			} else if dp[(i+1)*stride+j] >= dp[i*stride+(j+1)] {
				dp[i*stride+j] = dp[(i+1)*stride+j]
			} else {
				dp[i*stride+j] = dp[i*stride+(j+1)]
			}
		}
	}

	ops := make([]diffLine, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, diffLine{kind: diffEqual, text: a[i]})
			i++
			j++
		} else if dp[(i+1)*stride+j] >= dp[i*stride+(j+1)] {
			ops = append(ops, diffLine{kind: diffDelete, text: a[i]})
			i++
		} else {
			ops = append(ops, diffLine{kind: diffInsert, text: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffLine{kind: diffDelete, text: a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffLine{kind: diffInsert, text: b[j]})
	}
	return ops
}
