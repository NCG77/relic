package importer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/syncer"
)

const (
	importedSectionPrefix = "## Imported from "
	defaultBrainHeader    = "# Engineering Brain"
)

var (
	nonSlugCharsPattern   = regexp.MustCompile(`[^a-z0-9]+`)
	validProfilePattern   = regexp.MustCompile(`^[a-z0-9]+([_-][a-z0-9]+)*$`)
	validSkillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// Options configures how existing agent instruction files and skills are imported into a Relic brain.
type Options struct {
	Scope          syncer.Scope
	SourceDir      string
	HomeDir        string
	TargetBrainDir string
	Agents         []syncer.Agent
	IncludeCopilot bool
	Force          bool
	AllowScripts   bool
	DryRun         bool
}

// ImportedInstruction records a single source instruction file merged into AGENTS.md.
type ImportedInstruction struct {
	Label      string
	SourcePath string
	Replaced   bool
}

// ImportedSkill records a single normalized skill directory copied into skills/<slug>/.
type ImportedSkill struct {
	Slug      string
	SourceDir string
	TargetDir string
	Replaced  bool
}

// Result summarizes everything discovered, imported, skipped, and validated by Import.
type Result struct {
	Scope                syncer.Scope
	TargetBrainDir       string
	InitializedBrain     bool
	ImportedInstructions []ImportedInstruction
	ImportedSkills       []ImportedSkill
	SkippedConflicts     []string
	SkippedManaged       []string
	SkippedScripts       []string
	Validated            bool
	ValidatedSkills      int
	DryRun               bool
}

// ParseAgents parses a comma-separated agent list for import.
// It reuses syncer.ParseAgents for claude, cursor, codex, and antigravity (alias: gemini),
// and additionally recognizes "copilot" for .github/copilot-instructions.md.
func ParseAgents(raw string) ([]syncer.Agent, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return slices.Clone(syncer.DefaultAgents), true, nil
	}

	var other []string
	includeCopilot := false
	includeAll := false

	for _, part := range strings.Split(trimmed, ",") {
		token := strings.ToLower(strings.TrimSpace(part))
		switch token {
		case "":
			return nil, false, fmt.Errorf("unknown agent %q (supported: claude, cursor, codex, antigravity, copilot)", part)
		case "all":
			includeAll = true
			includeCopilot = true
		case "copilot":
			includeCopilot = true
		default:
			other = append(other, token)
		}
	}

	if includeAll {
		return slices.Clone(syncer.DefaultAgents), true, nil
	}
	if len(other) == 0 {
		return nil, includeCopilot, nil
	}

	agents, err := syncer.ParseAgents(strings.Join(other, ","))
	if err != nil {
		return nil, false, fmt.Errorf("%w (or copilot)", err)
	}
	return agents, includeCopilot, nil
}

type discoveredInstruction struct {
	path   string
	label  string
	isMDC  bool
	body   string
	marker bool
}

type plannedSkill struct {
	slug           string
	sourceDir      string
	targetDir      string
	replaced       bool
	normalizedMD   string
	supportFiles   []string // relative paths inside sourceDir
	skippedScripts []string
}

// Import discovers existing agent instruction files and unmanaged skill directories,
// cleans Relic markers and Cursor .mdc frontmatter, normalizes skills, merges into the
// target Relic brain, and validates the resulting brain with skill.ValidateBrainDir.
func Import(opts Options) (*Result, error) {
	scope := opts.Scope
	if scope == "" {
		scope = syncer.ScopeProject
	}
	if scope != syncer.ScopeProject && scope != syncer.ScopeGlobal {
		return nil, fmt.Errorf("unsupported import scope %q", scope)
	}

	if strings.TrimSpace(opts.TargetBrainDir) == "" {
		return nil, fmt.Errorf("target brain directory cannot be empty")
	}
	targetBrainDir, err := filepath.Abs(opts.TargetBrainDir)
	if err != nil {
		return nil, fmt.Errorf("resolve target brain directory: %w", err)
	}
	targetBrainDir = filepath.Clean(targetBrainDir)

	if err := refuseSymlink(targetBrainDir, "target brain directory"); err != nil {
		return nil, err
	}
	targetAgentsPath := filepath.Join(targetBrainDir, "AGENTS.md")
	if err := refuseSymlink(targetAgentsPath, "target AGENTS.md"); err != nil {
		return nil, err
	}
	targetSkillsDir := filepath.Join(targetBrainDir, "skills")
	if err := refuseSymlink(targetSkillsDir, "target skills directory"); err != nil {
		return nil, err
	}

	targetInfo, targetStatErr := os.Lstat(targetBrainDir)
	targetExists := targetStatErr == nil
	if targetStatErr != nil && !os.IsNotExist(targetStatErr) {
		return nil, fmt.Errorf("stat target brain directory %q: %w", targetBrainDir, targetStatErr)
	}
	if targetExists && !targetInfo.IsDir() {
		return nil, fmt.Errorf("target brain path %q is not a directory", targetBrainDir)
	}

	sourceDir := opts.SourceDir
	homeDir := opts.HomeDir
	if scope == syncer.ScopeProject {
		if strings.TrimSpace(sourceDir) == "" {
			cwd, wdErr := os.Getwd()
			if wdErr != nil {
				return nil, fmt.Errorf("get working directory: %w", wdErr)
			}
			sourceDir = cwd
		}
		abs, absErr := filepath.Abs(sourceDir)
		if absErr != nil {
			return nil, fmt.Errorf("resolve source directory: %w", absErr)
		}
		sourceDir = filepath.Clean(abs)
	} else {
		if strings.TrimSpace(homeDir) == "" {
			h, hErr := os.UserHomeDir()
			if hErr != nil {
				return nil, fmt.Errorf("get home directory: %w", hErr)
			}
			homeDir = h
		}
		abs, absErr := filepath.Abs(homeDir)
		if absErr != nil {
			return nil, fmt.Errorf("resolve home directory: %w", absErr)
		}
		homeDir = filepath.Clean(abs)
	}

	agents := opts.Agents
	includeCopilot := opts.IncludeCopilot
	if len(agents) == 0 && !includeCopilot {
		agents = slices.Clone(syncer.DefaultAgents)
		includeCopilot = true
	}

	res := &Result{
		Scope:            scope,
		TargetBrainDir:   targetBrainDir,
		InitializedBrain: !targetExists,
		DryRun:           opts.DryRun,
	}

	instrCandidates, skillRoots, err := discoverTargets(scope, sourceDir, homeDir, targetAgentsPath, agents, includeCopilot)
	if err != nil {
		return nil, err
	}

	// Read and clean discovered instruction files.
	var instructions []discoveredInstruction
	for _, cand := range instrCandidates {
		info, statErr := os.Lstat(cand.path)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, fmt.Errorf("stat instruction file %q: %w", cand.path, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to import symlink %q", cand.path)
		}
		if info.IsDir() {
			continue
		}
		if info.Size() > skill.MaxMarkdownBytes {
			return nil, fmt.Errorf("instruction file %q exceeds maximum size of %d bytes", cand.path, skill.MaxMarkdownBytes)
		}

		rawBytes, readErr := os.ReadFile(cand.path)
		if readErr != nil {
			return nil, fmt.Errorf("read instruction file %q: %w", cand.path, readErr)
		}
		raw := normalizeLineEndings(strings.TrimPrefix(string(rawBytes), "\uFEFF"))

		// Skip Relic-generated .cursor/rules/relic.mdc files.
		if cand.isMDC && strings.HasSuffix(filepath.ToSlash(cand.path), ".cursor/rules/relic.mdc") &&
			strings.HasPrefix(strings.TrimSpace(raw), syncer.CursorRuleHeader) {
			res.SkippedManaged = append(res.SkippedManaged, fmt.Sprintf("%s (managed by Relic)", cand.label))
			continue
		}

		cleaned, hadMarkers := stripRelicMarkers(raw)
		if cand.isMDC {
			cleaned = stripYAMLFrontmatter(cleaned)
		}
		cleaned = strings.TrimSpace(cleaned)
		if cleaned == "" {
			if hadMarkers {
				res.SkippedManaged = append(res.SkippedManaged, fmt.Sprintf("%s (contains only Relic-managed content)", cand.label))
			}
			continue
		}

		cand.body = cleaned
		cand.marker = hadMarkers
		instructions = append(instructions, cand)
	}

	// Load existing target AGENTS.md if present.
	existingAgentsMD := ""
	agentsExists := false
	if agentsInfo, statErr := os.Lstat(targetAgentsPath); statErr == nil {
		if agentsInfo.IsDir() {
			return nil, fmt.Errorf("target AGENTS.md path %q is a directory", targetAgentsPath)
		}
		if agentsInfo.Size() > skill.MaxMarkdownBytes {
			return nil, fmt.Errorf("target AGENTS.md exceeds maximum size of %d bytes", skill.MaxMarkdownBytes)
		}
		data, readErr := os.ReadFile(targetAgentsPath)
		if readErr != nil {
			return nil, fmt.Errorf("read target AGENTS.md %q: %w", targetAgentsPath, readErr)
		}
		existingAgentsMD = normalizeLineEndings(strings.TrimPrefix(string(data), "\uFEFF"))
		agentsExists = true
	} else if !os.IsNotExist(statErr) {
		return nil, fmt.Errorf("stat target AGENTS.md %q: %w", targetAgentsPath, statErr)
	}

	mergedAgentsMD := existingAgentsMD
	agentsChanged := false
	for _, instr := range instructions {
		heading := importedSectionPrefix + instr.label
		if hasImportedSection(mergedAgentsMD, instr.label) {
			if !opts.Force {
				res.SkippedConflicts = append(res.SkippedConflicts, fmt.Sprintf("AGENTS.md section %q already exists (pass --force to overwrite)", heading))
				continue
			}
			mergedAgentsMD = replaceImportedSection(mergedAgentsMD, instr.label, instr.body)
			agentsChanged = true
			res.ImportedInstructions = append(res.ImportedInstructions, ImportedInstruction{
				Label:      instr.label,
				SourcePath: instr.path,
				Replaced:   true,
			})
			continue
		}

		mergedAgentsMD = appendImportedSection(mergedAgentsMD, instr.label, instr.body)
		agentsChanged = true
		res.ImportedInstructions = append(res.ImportedInstructions, ImportedInstruction{
			Label:      instr.label,
			SourcePath: instr.path,
			Replaced:   false,
		})
	}

	// Discover and normalize unmanaged skills.
	plannedSkillsBySlug := make(map[string]plannedSkill)
	var plannedOrder []string
	canonTargetSkills := canonicalPath(targetSkillsDir)

	for _, root := range skillRoots {
		rootInfo, statErr := os.Lstat(root)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, fmt.Errorf("stat skill root %q: %w", root, statErr)
		}
		if rootInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to import from symlinked skill directory %q", root)
		}
		if !rootInfo.IsDir() {
			continue
		}

		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			return nil, fmt.Errorf("read skill root %q: %w", root, readErr)
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		for _, entry := range entries {
			entryPath := filepath.Join(root, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing to import symlinked skill %q", entryPath)
			}
			if !entry.IsDir() {
				continue
			}

			// Skip if this skill directory is already inside the target brain's skills/.
			if config.IsWithinDir(canonTargetSkills, canonicalPath(entryPath)) {
				continue
			}

			// Skip Relic-managed skill directories.
			if isRelicManagedDir(entryPath) {
				res.SkippedManaged = append(res.SkippedManaged, fmt.Sprintf("%s (managed by Relic)", entryPath))
				continue
			}

			skillFilePath, skillFileName, findErr := findSkillMarkdown(entryPath)
			if findErr != nil {
				return nil, findErr
			}
			if skillFilePath == "" {
				continue
			}

			skillInfo, skillStatErr := os.Lstat(skillFilePath)
			if skillStatErr != nil {
				return nil, fmt.Errorf("stat %q: %w", skillFilePath, skillStatErr)
			}
			if skillInfo.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing to import symlink %q", skillFilePath)
			}
			if skillInfo.Size() > skill.MaxMarkdownBytes {
				return nil, fmt.Errorf("skill file %q exceeds maximum size of %d bytes", skillFilePath, skill.MaxMarkdownBytes)
			}

			rawSkillBytes, readSkillErr := os.ReadFile(skillFilePath)
			if readSkillErr != nil {
				return nil, fmt.Errorf("read skill file %q: %w", skillFilePath, readSkillErr)
			}

			slug, normalizedMD, normErr := normalizeSkillContent(string(rawSkillBytes), entry.Name(), skillFilePath)
			if normErr != nil {
				return nil, fmt.Errorf("normalize skill %q: %w", entryPath, normErr)
			}

			supportFiles, skippedScripts, walkErr := inspectImportSkillDir(entryPath, slug, skillFileName, opts.AllowScripts)
			if walkErr != nil {
				return nil, walkErr
			}

			dstDir := filepath.Join(targetSkillsDir, slug)
			if !config.IsWithinDir(targetSkillsDir, dstDir) {
				return nil, fmt.Errorf("unsafe skill destination path %q", dstDir)
			}
			if err := refuseSymlink(dstDir, "target skill directory"); err != nil {
				return nil, err
			}

			dstExists := false
			if _, dstErr := os.Lstat(dstDir); dstErr == nil {
				dstExists = true
			} else if !os.IsNotExist(dstErr) {
				return nil, fmt.Errorf("stat target skill %q: %w", dstDir, dstErr)
			}

			_, alreadyPlanned := plannedSkillsBySlug[slug]
			if (dstExists || alreadyPlanned) && !opts.Force {
				res.SkippedConflicts = append(res.SkippedConflicts, fmt.Sprintf("skills/%s already exists (skipped %s; pass --force to overwrite)", slug, entryPath))
				continue
			}

			ps := plannedSkill{
				slug:           slug,
				sourceDir:      entryPath,
				targetDir:      dstDir,
				replaced:       dstExists || alreadyPlanned,
				normalizedMD:   normalizedMD,
				supportFiles:   supportFiles,
				skippedScripts: skippedScripts,
			}
			if !alreadyPlanned {
				plannedOrder = append(plannedOrder, slug)
			}
			plannedSkillsBySlug[slug] = ps
		}
	}

	sort.Strings(plannedOrder)
	for _, slug := range plannedOrder {
		ps := plannedSkillsBySlug[slug]
		res.ImportedSkills = append(res.ImportedSkills, ImportedSkill{
			Slug:      ps.slug,
			SourceDir: ps.sourceDir,
			TargetDir: ps.targetDir,
			Replaced:  ps.replaced,
		})
		res.SkippedScripts = append(res.SkippedScripts, ps.skippedScripts...)
	}

	res.SkippedConflicts = dedupeAndSort(res.SkippedConflicts)
	res.SkippedManaged = dedupeAndSort(res.SkippedManaged)
	res.SkippedScripts = dedupeAndSort(res.SkippedScripts)

	if opts.DryRun {
		return res, nil
	}

	// Nothing to write: validate existing brain if it exists, without creating an empty brain.
	if len(res.ImportedInstructions) == 0 && len(res.ImportedSkills) == 0 {
		if targetExists {
			brain, valErrs, valErr := skill.ValidateBrainDir(targetBrainDir)
			if valErr != nil {
				return nil, valErr
			}
			if len(valErrs) > 0 {
				return nil, formatValidationErrors(targetBrainDir, valErrs)
			}
			res.Validated = true
			res.ValidatedSkills = len(brain.Skills)
		}
		return res, nil
	}

	// Initialize brain directory structure when it does not exist.
	if err := os.MkdirAll(targetSkillsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create brain skills directory %q: %w", targetSkillsDir, err)
	}

	if agentsChanged || !agentsExists {
		if strings.TrimSpace(mergedAgentsMD) == "" {
			mergedAgentsMD = defaultBrainHeader + "\n\nImported agent configuration.\n"
		}
		if len(mergedAgentsMD) > skill.MaxMarkdownBytes {
			return nil, fmt.Errorf("merged AGENTS.md exceeds maximum size of %d bytes", skill.MaxMarkdownBytes)
		}
		if err := writeFileAtomic(targetAgentsPath, []byte(mergedAgentsMD), 0o644); err != nil {
			return nil, fmt.Errorf("write %q: %w", targetAgentsPath, err)
		}
	}

	for _, slug := range plannedOrder {
		ps := plannedSkillsBySlug[slug]
		if err := writePlannedSkill(ps, targetSkillsDir); err != nil {
			return nil, err
		}
	}

	brain, valErrs, valErr := skill.ValidateBrainDir(targetBrainDir)
	if valErr != nil {
		return nil, fmt.Errorf("validate imported brain %q: %w", targetBrainDir, valErr)
	}
	if len(valErrs) > 0 {
		return nil, formatValidationErrors(targetBrainDir, valErrs)
	}
	res.Validated = true
	res.ValidatedSkills = len(brain.Skills)

	return res, nil
}

func discoverTargets(scope syncer.Scope, sourceDir, homeDir, targetAgentsPath string, agents []syncer.Agent, includeCopilot bool) ([]discoveredInstruction, []string, error) {
	var instrPaths []string
	var skillRoots []string

	if len(agents) > 0 {
		var err error
		_, instrPaths, skillRoots, err = syncer.ResolveAgentTargets(syncer.Options{
			Scope:     scope,
			TargetDir: sourceDir,
			HomeDir:   homeDir,
			Agents:    agents,
		}, targetAgentsPath)
		if err != nil {
			return nil, nil, err
		}
	}

	canonTargetAgents := canonicalPath(targetAgentsPath)
	seenPath := make(map[string]bool)
	var candidates []discoveredInstruction

	addCandidate := func(path string, isMDC bool) {
		clean := filepath.Clean(path)
		canon := canonicalPath(clean)
		if canon == canonTargetAgents || seenPath[canon] {
			return
		}
		seenPath[canon] = true
		candidates = append(candidates, discoveredInstruction{
			path:  clean,
			label: formatDisplayLabel(scope, sourceDir, homeDir, clean),
			isMDC: isMDC,
		})
	}

	for _, p := range instrPaths {
		slash := filepath.ToSlash(p)
		if scope == syncer.ScopeProject && strings.HasSuffix(slash, ".cursor/rules/relic.mdc") {
			// Cursor project instructions include .cursorrules and all .cursor/rules/*.mdc.
			addCandidate(filepath.Join(sourceDir, ".cursorrules"), false)

			rulesDir := filepath.Dir(p)
			rulesInfo, statErr := os.Lstat(rulesDir)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					continue
				}
				return nil, nil, fmt.Errorf("stat Cursor rules directory %q: %w", rulesDir, statErr)
			}
			if rulesInfo.Mode()&os.ModeSymlink != 0 {
				return nil, nil, fmt.Errorf("refusing to import from symlinked rules directory %q", rulesDir)
			}
			if !rulesInfo.IsDir() {
				continue
			}
			entries, readErr := os.ReadDir(rulesDir)
			if readErr != nil {
				return nil, nil, fmt.Errorf("read Cursor rules directory %q: %w", rulesDir, readErr)
			}
			sort.Slice(entries, func(i, j int) bool {
				return entries[i].Name() < entries[j].Name()
			})
			for _, entry := range entries {
				if !strings.EqualFold(filepath.Ext(entry.Name()), ".mdc") {
					continue
				}
				full := filepath.Join(rulesDir, entry.Name())
				if entry.Type()&os.ModeSymlink != 0 {
					return nil, nil, fmt.Errorf("refusing to import symlink %q", full)
				}
				if entry.IsDir() {
					continue
				}
				addCandidate(full, true)
			}
			continue
		}

		addCandidate(p, strings.EqualFold(filepath.Ext(p), ".mdc"))
	}

	if includeCopilot && scope == syncer.ScopeProject {
		addCandidate(filepath.Join(sourceDir, ".github", "copilot-instructions.md"), false)
	}

	return candidates, skillRoots, nil
}

func formatDisplayLabel(scope syncer.Scope, sourceDir, homeDir, fullPath string) string {
	if scope == syncer.ScopeGlobal {
		if rel, err := filepath.Rel(homeDir, fullPath); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
		return filepath.ToSlash(fullPath)
	}
	if rel, err := filepath.Rel(sourceDir, fullPath); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(fullPath)
}

func stripRelicMarkers(content string) (string, bool) {
	normalized := normalizeLineEndings(content)
	changed := false

	for {
		startIdx := strings.Index(normalized, syncer.RelicStartMarker)
		if startIdx < 0 {
			break
		}
		afterStart := startIdx + len(syncer.RelicStartMarker)
		relEndIdx := strings.Index(normalized[afterStart:], syncer.RelicEndMarker)
		if relEndIdx < 0 {
			break
		}
		endIdx := afterStart + relEndIdx
		before := strings.TrimRight(strings.TrimRight(normalized[:startIdx], " \t"), "\n")
		after := strings.TrimLeft(strings.TrimLeft(normalized[endIdx+len(syncer.RelicEndMarker):], " \t"), "\n")
		switch {
		case before == "" && after == "":
			normalized = ""
		case before == "":
			normalized = after
		case after == "":
			normalized = before
		default:
			normalized = before + "\n\n" + after
		}
		changed = true
	}

	// Remove any stray unmatched markers so ValidateBrainDir never fails on reserved markers.
	if strings.Contains(normalized, syncer.RelicStartMarker) {
		normalized = strings.ReplaceAll(normalized, syncer.RelicStartMarker, "")
		changed = true
	}
	if strings.Contains(normalized, syncer.RelicEndMarker) {
		normalized = strings.ReplaceAll(normalized, syncer.RelicEndMarker, "")
		changed = true
	}

	return strings.TrimSpace(normalized), changed
}

func stripYAMLFrontmatter(content string) string {
	normalized := normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF"))
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return normalized
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
		}
	}
	return normalized
}

func hasImportedSection(content, label string) bool {
	target := importedSectionPrefix + label
	for _, line := range strings.Split(normalizeLineEndings(content), "\n") {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}

func appendImportedSection(existing, label, body string) string {
	section := importedSectionPrefix + label + "\n\n" + strings.TrimSpace(body)
	trimmed := strings.TrimRight(normalizeLineEndings(existing), "\n")
	if strings.TrimSpace(trimmed) == "" {
		return defaultBrainHeader + "\n\n" + section + "\n"
	}
	return trimmed + "\n\n" + section + "\n"
}

func replaceImportedSection(existing, label, body string) string {
	lines := strings.Split(normalizeLineEndings(existing), "\n")
	target := importedSectionPrefix + label

	startIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == target {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		return appendImportedSection(existing, label, body)
	}

	endIdx := len(lines)
	for i := startIdx + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), importedSectionPrefix) {
			endIdx = i
			break
		}
	}

	before := strings.TrimRight(strings.Join(lines[:startIdx], "\n"), "\n")
	after := strings.TrimLeft(strings.Join(lines[endIdx:], "\n"), "\n")
	section := target + "\n\n" + strings.TrimSpace(body)

	var parts []string
	if strings.TrimSpace(before) != "" {
		parts = append(parts, before)
	}
	parts = append(parts, section)
	if strings.TrimSpace(after) != "" {
		parts = append(parts, strings.TrimRight(after, "\n"))
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func isRelicManagedDir(dir string) bool {
	if syncer.HasManagedMarker(dir) {
		return true
	}
	_, err := os.Lstat(filepath.Join(dir, syncer.ManagedMarkerFile))
	return err == nil
}

func findSkillMarkdown(dir string) (fullPath string, baseName string, err error) {
	primary := filepath.Join(dir, "SKILL.md")
	if info, statErr := os.Lstat(primary); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("refusing to import symlink %q", primary)
		}
		if !info.IsDir() {
			return primary, "SKILL.md", nil
		}
	} else if !os.IsNotExist(statErr) {
		return "", "", fmt.Errorf("stat %q: %w", primary, statErr)
	}

	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		return "", "", fmt.Errorf("read skill directory %q: %w", dir, readErr)
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), "SKILL.md") {
			candidate := filepath.Join(dir, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				return "", "", fmt.Errorf("refusing to import symlink %q", candidate)
			}
			if !entry.IsDir() {
				return candidate, entry.Name(), nil
			}
		}
	}
	return "", "", nil
}

func normalizeSkillContent(rawContent, origDirName, filePath string) (string, string, error) {
	var fm skill.Frontmatter
	var body string

	if parsed, err := skill.Parse(rawContent, origDirName, filePath); err == nil {
		fm = parsed.Frontmatter
		body = strings.TrimSpace(parsed.Body)
	} else {
		body = strings.TrimSpace(stripYAMLFrontmatter(rawContent))
	}

	slugSource := strings.TrimSpace(fm.Name)
	if slugSource == "" {
		slugSource = origDirName
	}
	slug := normalizeSkillSlug(slugSource)
	fm.Name = slug

	desc := strings.TrimSpace(fm.Description)
	if desc == "" {
		desc = deriveDescription(body, slug)
	}
	fm.Description = truncateRunes(desc, skill.MaxDescriptionLength)

	if len(fm.Profiles) > 0 {
		var cleanProfiles []string
		seen := make(map[string]bool)
		for _, p := range fm.Profiles {
			norm := normalizeProfileSlug(p)
			if norm != "" && !seen[norm] {
				seen[norm] = true
				cleanProfiles = append(cleanProfiles, norm)
			}
		}
		fm.Profiles = cleanProfiles
	}

	if body == "" {
		body = fmt.Sprintf("# %s\n\n%s", slug, fm.Description)
	}

	yamlBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return "", "", fmt.Errorf("marshal frontmatter: %w", err)
	}
	rendered := "---\n" + strings.TrimRight(string(yamlBytes), "\n") + "\n---\n\n" + body + "\n"

	parsedCheck, err := skill.Parse(rendered, slug, filePath)
	if err != nil {
		return "", "", fmt.Errorf("verify normalized skill parse: %w", err)
	}
	if valErrs := skill.ValidateSkill(parsedCheck); len(valErrs) > 0 {
		return "", "", fmt.Errorf("normalized skill failed validation: %s", valErrs[0].Error())
	}

	return slug, rendered, nil
}

func normalizeSkillSlug(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	slug := nonSlugCharsPattern.ReplaceAllString(lower, "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > skill.MaxNameLength {
		slug = strings.TrimRight(slug[:skill.MaxNameLength], "-")
	}
	if slug == "" || !validSkillNamePattern.MatchString(slug) {
		return "imported-skill"
	}
	return slug
}

func normalizeProfileSlug(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" || strings.Contains(lower, "..") || strings.ContainsAny(lower, `/\`) {
		return ""
	}
	if len(lower) <= skill.MaxNameLength && validProfilePattern.MatchString(lower) {
		return lower
	}
	slug := nonSlugCharsPattern.ReplaceAllString(lower, "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > skill.MaxNameLength {
		slug = strings.TrimRight(slug[:skill.MaxNameLength], "-")
	}
	if slug != "" && validProfilePattern.MatchString(slug) {
		return slug
	}
	return ""
}

func deriveDescription(body, slug string) string {
	for _, line := range strings.Split(normalizeLineEndings(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "```") {
			continue
		}
		trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "#-* "))
		if trimmed != "" {
			return truncateRunes(trimmed, skill.MaxDescriptionLength)
		}
	}
	return "Imported skill " + slug
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:max]))
}

func inspectImportSkillDir(srcDir, slug, skillFileName string, allowScripts bool) ([]string, []string, error) {
	var supportFiles []string
	var skippedScripts []string

	err := filepath.WalkDir(srcDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to import symlink %q from skill directory", path)
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if !allowScripts && strings.EqualFold(d.Name(), "scripts") {
				skippedScripts = append(skippedScripts, slug+"/"+relSlash+"/")
				return filepath.SkipDir
			}
			return nil
		}

		if d.Name() == syncer.ManagedMarkerFile {
			return nil
		}
		if rel == skillFileName {
			return nil
		}

		if !allowScripts {
			info, infoErr := d.Info()
			if infoErr != nil {
				return infoErr
			}
			blocked, checkErr := syncer.IsBlockedScriptFile(path, info.Mode())
			if checkErr != nil {
				return checkErr
			}
			if blocked {
				skippedScripts = append(skippedScripts, slug+"/"+relSlash)
				return nil
			}
		}

		supportFiles = append(supportFiles, rel)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return supportFiles, skippedScripts, nil
}

func writePlannedSkill(ps plannedSkill, targetSkillsDir string) error {
	stageDir, err := os.MkdirTemp(targetSkillsDir, ".relic-import-stage-*")
	if err != nil {
		return fmt.Errorf("create skill staging dir: %w", err)
	}
	cleanStage := true
	defer func() {
		if cleanStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	skillDst := filepath.Join(stageDir, "SKILL.md")
	if err := os.WriteFile(skillDst, []byte(ps.normalizedMD), 0o644); err != nil {
		return fmt.Errorf("write normalized SKILL.md for %q: %w", ps.slug, err)
	}

	for _, rel := range ps.supportFiles {
		srcFile := filepath.Join(ps.sourceDir, rel)
		dstFile := filepath.Join(stageDir, rel)
		if !config.IsWithinDir(stageDir, dstFile) {
			return fmt.Errorf("unsafe destination path %q", dstFile)
		}
		if err := copyRegularFile(srcFile, dstFile); err != nil {
			return fmt.Errorf("copy skill file %q: %w", srcFile, err)
		}
	}

	if err := syncer.SwapDir(stageDir, ps.targetDir); err != nil {
		return fmt.Errorf("install imported skill %q: %w", ps.slug, err)
	}
	cleanStage = false
	return nil
}

func copyRegularFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".relic-import-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func refuseSymlink(path, label string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %s %q: %w", label, path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked %s %q", label, path)
	}
	return nil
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

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func dedupeAndSort(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

func formatValidationErrors(dir string, valErrs []skill.ValidationError) error {
	msgs := make([]string, len(valErrs))
	for i, ve := range valErrs {
		msgs[i] = ve.Error()
	}
	return fmt.Errorf("validation failed for %s:\n  - %s", dir, strings.Join(msgs, "\n  - "))
}
