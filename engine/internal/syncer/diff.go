package syncer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileDiff describes the previewed change for a single instruction file.
type FileDiff struct {
	Path    string
	Status  string // "added", "modified", or "unchanged"
	Unified string // unified diff text; empty when Status == "unchanged"
}

// SkillDiff summarizes the previewed change for a single skill destination directory.
type SkillDiff struct {
	Dir          string
	SkillName    string
	Status       string // "added", "updated", or "unchanged"
	AddedFiles   []string
	UpdatedFiles []string
	RemovedFiles []string
}

type diffOpKind int

const (
	diffEqual diffOpKind = iota
	diffDelete
	diffInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

// UnifiedDiff computes a standard unified diff between before and after with 3 lines of context.
// It returns an empty string when existed is true and before == after.
func UnifiedDiff(displayPath, before, after string, existed bool) string {
	normBefore := strings.ReplaceAll(before, "\r\n", "\n")
	normAfter := strings.ReplaceAll(after, "\r\n", "\n")
	if existed && normBefore == normAfter {
		return ""
	}

	oldLines := splitDiffLines(normBefore)
	newLines := splitDiffLines(normAfter)

	label := filepath.ToSlash(displayPath)
	oldHeader := "a/" + label
	newHeader := "b/" + label
	if !existed {
		oldHeader = "/dev/null"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n", oldHeader)
	fmt.Fprintf(&b, "+++ %s\n", newHeader)

	if !existed {
		if len(newLines) == 0 {
			return b.String()
		}
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(newLines))
		for _, line := range newLines {
			b.WriteByte('+')
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return b.String()
	}

	ops := computeLineDiff(oldLines, newLines)
	writeUnifiedHunks(&b, ops, 3)
	return b.String()
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return []string{""}
	}
	return strings.Split(s, "\n")
}

// computeLineDiff trims common prefix/suffix lines and runs Myers' O((N+M)D) diff algorithm
// on the differing middle slice.
func computeLineDiff(a, b []string) []diffOp {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	aEnd := len(a)
	bEnd := len(b)
	for aEnd > prefix && bEnd > prefix && a[aEnd-1] == b[bEnd-1] {
		aEnd--
		bEnd--
	}

	ops := make([]diffOp, 0, len(a)+len(b))
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: diffEqual, line: a[i]})
	}

	midOps := myersDiff(a[prefix:aEnd], b[prefix:bEnd])
	ops = append(ops, midOps...)

	for i := aEnd; i < len(a); i++ {
		ops = append(ops, diffOp{kind: diffEqual, line: a[i]})
	}
	return ops
}

func myersDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 {
		ops := make([]diffOp, m)
		for i, line := range b {
			ops[i] = diffOp{kind: diffInsert, line: line}
		}
		return ops
	}
	if m == 0 {
		ops := make([]diffOp, n)
		for i, line := range a {
			ops[i] = diffOp{kind: diffDelete, line: line}
		}
		return ops
	}

	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, 16)

	for d := 0; d <= maxD; d++ {
		snap := make([]int, len(v))
		copy(snap, v)
		trace = append(trace, snap)

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				return backtrackMyers(a, b, trace, offset)
			}
		}
	}
	return nil
}

func backtrackMyers(a, b []string, trace [][]int, offset int) []diffOp {
	x, y := len(a), len(b)
	var rev []diffOp

	for d := len(trace) - 1; d > 0; d-- {
		v := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := v[offset+prevK]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			rev = append(rev, diffOp{kind: diffEqual, line: a[x-1]})
			x--
			y--
		}
		if x == prevX {
			rev = append(rev, diffOp{kind: diffInsert, line: b[prevY]})
		} else {
			rev = append(rev, diffOp{kind: diffDelete, line: a[prevX]})
		}
		x, y = prevX, prevY
	}

	for x > 0 && y > 0 {
		rev = append(rev, diffOp{kind: diffEqual, line: a[x-1]})
		x--
		y--
	}

	// Reverse in place.
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func writeUnifiedHunks(w *strings.Builder, ops []diffOp, context int) {
	// Precompute 1-based line numbers before each op.
	oldPos := make([]int, len(ops)+1)
	newPos := make([]int, len(ops)+1)
	o, n := 1, 1
	for i, op := range ops {
		oldPos[i] = o
		newPos[i] = n
		switch op.kind {
		case diffEqual:
			o++
			n++
		case diffDelete:
			o++
		case diffInsert:
			n++
		}
	}
	oldPos[len(ops)] = o
	newPos[len(ops)] = n

	// Locate indices of changed ops and group into hunks separated by > 2*context equal ops.
	type span struct{ start, end int }
	var hunks []span
	i := 0
	for i < len(ops) {
		if ops[i].kind == diffEqual {
			i++
			continue
		}
		start := i - context
		if start < 0 {
			start = 0
		}
		lastChange := i
		j := i + 1
		for j < len(ops) {
			if ops[j].kind != diffEqual {
				lastChange = j
			} else if j-lastChange > 2*context {
				break
			}
			j++
		}
		end := lastChange + context + 1
		if end > len(ops) {
			end = len(ops)
		}
		hunks = append(hunks, span{start: start, end: end})
		i = end
	}

	for _, h := range hunks {
		oldStart := oldPos[h.start]
		newStart := newPos[h.start]
		oldCount := oldPos[h.end] - oldStart
		newCount := newPos[h.end] - newStart
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		fmt.Fprintf(w, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for idx := h.start; idx < h.end; idx++ {
			op := ops[idx]
			switch op.kind {
			case diffEqual:
				w.WriteByte(' ')
			case diffDelete:
				w.WriteByte('-')
			case diffInsert:
				w.WriteByte('+')
			}
			w.WriteString(op.line)
			w.WriteByte('\n')
		}
	}
}

// diffSkillDir compares the files that would be synced from srcDir into dstDir
// without modifying the filesystem, returning the SkillDiff summary and any skipped scripts.
func diffSkillDir(srcDir, dstDir, skillName string, allowScripts bool) (SkillDiff, []string, error) {
	realSrc, err := filepath.EvalSymlinks(srcDir)
	if err != nil {
		return SkillDiff{}, nil, fmt.Errorf("resolve skill directory %q: %w", srcDir, err)
	}

	srcFiles := make(map[string][]byte)
	var skipped []string

	err = filepath.WalkDir(realSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q from skill directory", path)
		}
		rel, err := filepath.Rel(realSrc, path)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if !allowScripts && strings.EqualFold(d.Name(), "scripts") {
				skipped = append(skipped, skillName+"/"+relSlash+"/")
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == ManagedMarkerFile {
			return nil
		}
		if !allowScripts {
			info, infoErr := d.Info()
			if infoErr != nil {
				return infoErr
			}
			blocked, checkErr := isBlockedScriptFile(path, info.Mode())
			if checkErr != nil {
				return checkErr
			}
			if blocked {
				skipped = append(skipped, skillName+"/"+relSlash)
				return nil
			}
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("read skill file %q: %w", path, readErr)
		}
		srcFiles[relSlash] = data
		return nil
	})
	if err != nil {
		return SkillDiff{}, nil, err
	}

	sd := SkillDiff{
		Dir:       dstDir,
		SkillName: skillName,
	}

	info, statErr := os.Lstat(dstDir)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			sd.Status = "added"
			for rel := range srcFiles {
				sd.AddedFiles = append(sd.AddedFiles, rel)
			}
			sort.Strings(sd.AddedFiles)
			return sd, skipped, nil
		}
		return SkillDiff{}, nil, statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return SkillDiff{}, nil, fmt.Errorf("refusing to inspect symlink skill target %q", dstDir)
	}

	dstFiles := make(map[string][]byte)
	err = filepath.WalkDir(dstDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to inspect symlink %q inside skill target %q", path, dstDir)
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dstDir, path)
		if err != nil {
			return err
		}
		if d.Name() == ManagedMarkerFile {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("read existing skill file %q: %w", path, readErr)
		}
		dstFiles[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		return SkillDiff{}, nil, err
	}

	for rel, srcData := range srcFiles {
		dstData, exists := dstFiles[rel]
		if !exists {
			sd.AddedFiles = append(sd.AddedFiles, rel)
		} else if !bytes.Equal(srcData, dstData) {
			sd.UpdatedFiles = append(sd.UpdatedFiles, rel)
		}
	}
	for rel := range dstFiles {
		if _, exists := srcFiles[rel]; !exists {
			sd.RemovedFiles = append(sd.RemovedFiles, rel)
		}
	}

	sort.Strings(sd.AddedFiles)
	sort.Strings(sd.UpdatedFiles)
	sort.Strings(sd.RemovedFiles)

	if len(sd.AddedFiles) == 0 && len(sd.UpdatedFiles) == 0 && len(sd.RemovedFiles) == 0 {
		sd.Status = "unchanged"
	} else {
		sd.Status = "updated"
	}
	return sd, skipped, nil
}
