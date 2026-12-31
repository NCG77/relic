package doctor

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
)

// Severity classifies the outcome of an individual doctor check.
type Severity string

const (
	SeverityPass Severity = "pass"
	SeverityWarn Severity = "warn"
	SeverityFail Severity = "fail"
)

const (
	maxAuditFileBytes = 5 << 20 // 5 MiB safety cap matching validator/memory/project
	relicStartMarker  = "<!-- relic:start -->"
	relicEndMarker    = "<!-- relic:end -->"
	excludeStartMark  = "# relic:start"
	excludeEndMark    = "# relic:end"
)

// Finding describes a single check result emitted by Run.
type Finding struct {
	Category string   `json:"category"`
	Severity Severity `json:"severity"`
	Target   string   `json:"target,omitempty"`
	Message  string   `json:"message"`
	Hint     string   `json:"hint,omitempty"`
}

// Summary tallies findings by severity.
type Summary struct {
	Pass int `json:"pass"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// Report contains the complete read-only audit output.
type Report struct {
	RelicHome   string    `json:"relic_home"`
	ActiveBrain string    `json:"active_brain,omitempty"`
	BrainDir    string    `json:"brain_dir,omitempty"`
	DirFilter   string    `json:"dir_filter,omitempty"`
	Findings    []Finding `json:"findings"`
	Summary     Summary   `json:"summary"`
}

// HasFailures reports whether any critical integrity failure was detected.
func (r *Report) HasFailures() bool {
	return r != nil && r.Summary.Fail > 0
}

// Options configures a read-only doctor audit.
type Options struct {
	// RelicHome overrides the default config.RelicHome() when non-empty.
	RelicHome string
	// Dir optionally focuses the synced-target audit on a specific project directory.
	Dir string
}

type auditContext struct {
	report         *Report
	relicHome      string
	activeBrainDir string
	seenSymlinks   map[string]bool
}

func (a *auditContext) add(category string, severity Severity, target, message, hint string) {
	f := Finding{
		Category: category,
		Severity: severity,
		Target:   target,
		Message:  message,
		Hint:     hint,
	}
	a.report.Findings = append(a.report.Findings, f)
	switch severity {
	case SeverityPass:
		a.report.Summary.Pass++
	case SeverityWarn:
		a.report.Summary.Warn++
	case SeverityFail:
		a.report.Summary.Fail++
	}
}

// Run executes a strictly read-only self-check and integrity audit of $RELIC_HOME,
// the active brain repository, and tracked synced repositories from sync-state.json.
func Run(opts Options) *Report {
	report := &Report{
		Findings: []Finding{},
	}
	ctx := &auditContext{
		report:       report,
		seenSymlinks: make(map[string]bool),
	}

	home := strings.TrimSpace(opts.RelicHome)
	if home == "" {
		resolved, err := config.RelicHome()
		if err != nil {
			ctx.add("relic-home", SeverityFail, "", fmt.Sprintf("could not resolve RELIC_HOME: %v", err), "Set RELIC_HOME to a valid directory path.")
			return report
		}
		home = resolved
	} else {
		if abs, err := filepath.Abs(home); err == nil {
			home = abs
		}
	}
	home = filepath.Clean(home)
	ctx.relicHome = home
	report.RelicHome = home

	dirFilter := strings.TrimSpace(opts.Dir)
	if dirFilter != "" {
		if abs, err := filepath.Abs(dirFilter); err == nil {
			dirFilter = filepath.Clean(abs)
		}
		report.DirFilter = dirFilter
	}

	cfg, syncState, homeOK := ctx.checkRelicHome()
	if homeOK {
		ctx.checkBrain(cfg)
		ctx.checkSyncTargets(syncState, dirFilter)
	} else if dirFilter != "" {
		// Even when RELIC_HOME is missing or broken, still audit the requested --dir.
		ctx.checkSyncTargets(syncState, dirFilter)
	}

	return report
}

// FormatText writes a human-readable summary of r to w.
func FormatText(w io.Writer, r *Report) {
	fmt.Fprintln(w, "Relic Doctor")
	if r.RelicHome != "" {
		fmt.Fprintf(w, "  RELIC_HOME:   %s\n", r.RelicHome)
	}
	if r.ActiveBrain != "" {
		if r.BrainDir != "" {
			fmt.Fprintf(w, "  Active brain: %s (%s)\n", r.ActiveBrain, r.BrainDir)
		} else {
			fmt.Fprintf(w, "  Active brain: %s\n", r.ActiveBrain)
		}
	}
	if r.DirFilter != "" {
		fmt.Fprintf(w, "  Target dir:   %s\n", r.DirFilter)
	}
	fmt.Fprintln(w, "")

	for _, f := range r.Findings {
		label := strings.ToUpper(string(f.Severity))
		if f.Target != "" {
			fmt.Fprintf(w, "[%s] %s (%s): %s\n", label, f.Category, f.Target, f.Message)
		} else {
			fmt.Fprintf(w, "[%s] %s: %s\n", label, f.Category, f.Message)
		}
		if f.Hint != "" {
			fmt.Fprintf(w, "       hint: %s\n", f.Hint)
		}
	}

	fmt.Fprintf(w, "\nSummary: %d passed, %d warning(s), %d failure(s)\n", r.Summary.Pass, r.Summary.Warn, r.Summary.Fail)
}

func canonicalPath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var suffix []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
		cur = parent
	}
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b) || canonicalPath(a) == canonicalPath(b)
}

// checkSymlinkEntry inspects a single path for broken or unexpected symlinks.
// Returns true if the path is a symlink (and records the finding if not already seen).
func (a *auditContext) checkSymlinkEntry(category, path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	a.recordSymlink(category, path)
	return true
}

func (a *auditContext) recordSymlink(category, path string) {
	key := filepath.Clean(path)
	if a.seenSymlinks[key] {
		return
	}
	a.seenSymlinks[key] = true

	target, readErr := os.Readlink(path)
	targetDesc := ""
	if readErr == nil && target != "" {
		targetDesc = fmt.Sprintf(" -> %s", target)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		a.add(category, SeverityFail, path, fmt.Sprintf("broken symlink%s (%v)", targetDesc, statErr), "Remove or replace the broken symlink with a regular file or directory.")
		return
	}
	a.add(category, SeverityFail, path, fmt.Sprintf("unexpected symlink%s (Relic rejects symlinks for security)", targetDesc), "Replace the symlink with a regular file or directory.")
}

// scanDirSymlinks walks root (skipping .git directories) and reports any broken or unexpected symlinks.
// Returns the number of symlinks found in this walk.
func (a *auditContext) scanDirSymlinks(category, root string) int {
	count := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			a.add(category, SeverityFail, path, fmt.Sprintf("unreadable path during symlink scan: %v", walkErr), "Check filesystem permissions.")
			return nil
		}
		if path != root && d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink != 0 {
			count++
			a.recordSymlink(category, path)
		}
		return nil
	})
	return count
}
