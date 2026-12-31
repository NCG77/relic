package targets

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/NCG77/relic/engine/internal/config"
)

// Scope identifies whether a target path resolves under a project directory or user home directory.
type Scope string

const (
	// ScopeProject resolves target paths relative to a project repository root.
	ScopeProject Scope = "project"
	// ScopeGlobal resolves target paths relative to the user's home directory.
	ScopeGlobal Scope = "global"
)

// InstructionFormat controls how Relic renders and tracks an instruction file.
type InstructionFormat string

const (
	// FormatMarkdown wraps synced instructions in <!-- relic:start --> / <!-- relic:end --> markers,
	// preserving surrounding user content on sync and unsync.
	FormatMarkdown InstructionFormat = "markdown"
	// FormatFrontmatter writes a standalone file prefixed by YAML frontmatter and tracks its
	// SHA-256 hash in sync-state.json so unsync only removes unmodified files.
	FormatFrontmatter InstructionFormat = "frontmatter"
	// FormatCursorMDC is a preset alias for FormatFrontmatter using CursorRuleHeader by default.
	FormatCursorMDC InstructionFormat = "cursor-mdc"
)

const (
	// CursorRuleHeader is the built-in YAML frontmatter header used for Cursor .mdc rule files.
	CursorRuleHeader = "---\ndescription: Relic engineering standards and personal coding style\nalwaysApply: true\n---"

	// MaxConfigBytes caps the size of a declarative targets.yaml file.
	MaxConfigBytes = 1 << 20 // 1 MiB

	relicStartMarker = "<!-- relic:start -->"
	relicEndMarker   = "<!-- relic:end -->"
)

var agentNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// InstructionSpec declaratively describes an agent's instruction file target.
type InstructionSpec struct {
	Path        string            `yaml:"path" json:"path"`
	Format      InstructionFormat `yaml:"format,omitempty" json:"format,omitempty"`
	Frontmatter string            `yaml:"frontmatter,omitempty" json:"frontmatter,omitempty"`
}

// ScopeSpec declaratively describes an agent's instruction file and skills directory for one scope.
type ScopeSpec struct {
	Instruction *InstructionSpec `yaml:"instruction,omitempty" json:"instruction,omitempty"`
	SkillsDir   string           `yaml:"skills_dir,omitempty" json:"skills_dir,omitempty"`
}

// Target declaratively defines an AI coding agent adapter.
type Target struct {
	Name    string     `yaml:"name" json:"name"`
	Aliases []string   `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	Default *bool      `yaml:"default,omitempty" json:"default,omitempty"`
	Project *ScopeSpec `yaml:"project,omitempty" json:"project,omitempty"`
	Global  *ScopeSpec `yaml:"global,omitempty" json:"global,omitempty"`
}

// IsDefault reports whether the target is included when syncing default/"all" agents.
// When Default is omitted (nil), it defaults to true.
func (t Target) IsDefault() bool {
	if t.Default == nil {
		return true
	}
	return *t.Default
}

// ScopeSpec returns the ScopeSpec configured for scope, or nil if unsupported.
func (t Target) ScopeSpec(scope Scope) *ScopeSpec {
	switch scope {
	case ScopeProject:
		return t.Project
	case ScopeGlobal:
		return t.Global
	default:
		return nil
	}
}

// FileConfig is the top-level schema for $RELIC_HOME/targets.yaml.
type FileConfig struct {
	Targets []Target `yaml:"targets" json:"targets"`
}

// ResolvedInstruction is a concrete, path-confined instruction file target ready for syncing.
type ResolvedInstruction struct {
	Path        string
	Format      InstructionFormat
	Frontmatter string
}

// Registry holds declarative agent target definitions and resolves agent names, aliases, and paths.
type Registry struct {
	order   []string
	targets map[string]Target
	aliases map[string]string
}

func boolPtr(v bool) *bool { return &v }

// BuiltinTargets returns declarative definitions for Relic's built-in coding agents
// in their canonical default order.
func BuiltinTargets() []Target {
	return []Target{
		{
			Name:    "claude",
			Default: boolPtr(true),
			Project: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   "CLAUDE.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".claude/skills",
			},
			Global: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   ".claude/CLAUDE.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".claude/skills",
			},
		},
		{
			Name:    "cursor",
			Default: boolPtr(true),
			Project: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:        ".cursor/rules/relic.mdc",
					Format:      FormatFrontmatter,
					Frontmatter: CursorRuleHeader,
				},
				SkillsDir: ".cursor/skills",
			},
			Global: &ScopeSpec{
				SkillsDir: ".cursor/skills",
			},
		},
		{
			Name:    "codex",
			Default: boolPtr(true),
			Project: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   "AGENTS.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".agents/skills",
			},
			Global: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   ".codex/AGENTS.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".agents/skills",
			},
		},
		{
			Name:    "antigravity",
			Aliases: []string{"gemini"},
			Default: boolPtr(true),
			Project: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   "AGENTS.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".agents/skills",
			},
			Global: &ScopeSpec{
				Instruction: &InstructionSpec{
					Path:   ".gemini/GEMINI.md",
					Format: FormatMarkdown,
				},
				SkillsDir: ".gemini/config/skills",
			},
		},
	}
}

// Builtin returns a Registry populated with Relic's built-in agent targets.
func Builtin() *Registry {
	reg := &Registry{
		targets: make(map[string]Target),
		aliases: make(map[string]string),
	}
	for _, t := range BuiltinTargets() {
		if err := reg.Register(t); err != nil {
			panic(fmt.Sprintf("invalid built-in target %q: %v", t.Name, err))
		}
	}
	return reg
}

// LoadDefault returns Builtin() merged with $RELIC_HOME/targets.yaml when that file exists.
// If $RELIC_HOME/targets.yaml does not exist, Builtin() is returned without error.
func LoadDefault() (*Registry, error) {
	cfgPath, err := config.TargetsPath()
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Lstat(cfgPath); statErr != nil {
		if os.IsNotExist(statErr) {
			return Builtin(), nil
		}
		return nil, fmt.Errorf("inspect targets config %q: %w", cfgPath, statErr)
	}
	return LoadFile(cfgPath)
}

// LoadFile returns Builtin() merged with the declarative targets defined in path.
// It rejects symlinks, non-regular files, files larger than MaxConfigBytes, and unknown YAML fields.
func LoadFile(cfgPath string) (*Registry, error) {
	info, err := os.Lstat(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("stat targets config %q: %w", cfgPath, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to load targets config through symlink %q", cfgPath)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("targets config %q is not a regular file", cfgPath)
	}
	if info.Size() > MaxConfigBytes {
		return nil, fmt.Errorf("targets config %q exceeds %d bytes", cfgPath, MaxConfigBytes)
	}

	f, err := os.Open(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("open targets config %q: %w", cfgPath, err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read targets config %q: %w", cfgPath, err)
	}
	if len(data) > MaxConfigBytes {
		return nil, fmt.Errorf("targets config %q exceeds %d bytes", cfgPath, MaxConfigBytes)
	}

	reg := Builtin()
	if len(bytes.TrimSpace(data)) == 0 {
		return reg, nil
	}

	var fc FileConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&fc); err != nil {
		return nil, fmt.Errorf("parse targets config %q: %w", cfgPath, err)
	}

	seenInFile := make(map[string]bool, len(fc.Targets))
	for _, t := range fc.Targets {
		normName := strings.ToLower(strings.TrimSpace(t.Name))
		if normName != "" && seenInFile[normName] {
			return nil, fmt.Errorf("targets config %q: duplicate target %q", cfgPath, normName)
		}
		if err := reg.Register(t); err != nil {
			return nil, fmt.Errorf("targets config %q: %w", cfgPath, err)
		}
		seenInFile[normName] = true
	}
	return reg, nil
}

// Register validates and adds or updates a declarative target in the registry.
func (r *Registry) Register(t Target) error {
	norm, err := normalizeAndValidateTarget(t)
	if err != nil {
		return err
	}

	// Ensure target name does not collide with another target's alias.
	if owner, exists := r.aliases[norm.Name]; exists && owner != norm.Name {
		return fmt.Errorf("target name %q conflicts with alias of target %q", norm.Name, owner)
	}

	// Ensure aliases do not collide with any other target's name or alias.
	for _, alias := range norm.Aliases {
		if _, exists := r.targets[alias]; exists && alias != norm.Name {
			return fmt.Errorf("target %q alias %q conflicts with existing target %q", norm.Name, alias, alias)
		}
		if owner, exists := r.aliases[alias]; exists && owner != norm.Name {
			return fmt.Errorf("target %q alias %q conflicts with alias of target %q", norm.Name, alias, owner)
		}
	}

	// If overriding an existing target, clear its previous aliases first.
	if prev, exists := r.targets[norm.Name]; exists {
		for _, oldAlias := range prev.Aliases {
			delete(r.aliases, oldAlias)
		}
	} else {
		r.order = append(r.order, norm.Name)
	}

	r.targets[norm.Name] = norm
	for _, alias := range norm.Aliases {
		r.aliases[alias] = norm.Name
	}
	return nil
}

// Lookup finds a registered target by canonical name or alias (case-insensitive).
func (r *Registry) Lookup(nameOrAlias string) (Target, bool) {
	key := strings.ToLower(strings.TrimSpace(nameOrAlias))
	if key == "" {
		return Target{}, false
	}
	if canonical, ok := r.aliases[key]; ok {
		key = canonical
	}
	t, ok := r.targets[key]
	if !ok {
		return Target{}, false
	}
	return cloneTarget(t), true
}

// DefaultNames returns canonical names of all default-enabled targets in registration order.
func (r *Registry) DefaultNames() []string {
	out := make([]string, 0, len(r.order))
	for _, name := range r.order {
		if r.targets[name].IsDefault() {
			out = append(out, name)
		}
	}
	return out
}

// AllNames returns all registered canonical target names in registration order.
func (r *Registry) AllNames() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// ParseAgents parses a comma-separated list of target names or aliases into deduplicated
// canonical target names. Empty input or "all" resolves to DefaultNames().
func (r *Registry) ParseAgents(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return r.DefaultNames(), nil
	}

	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(trimmed, ",") {
		t, ok := r.Lookup(part)
		if !ok {
			return nil, fmt.Errorf("unknown agent %q (supported: %s)", part, strings.Join(r.AllNames(), ", "))
		}
		if !seen[t.Name] {
			seen[t.Name] = true
			out = append(out, t.Name)
		}
	}
	return out, nil
}

// Resolve maps a scope, base directory, and agent list into deduplicated, path-confined
// instruction targets and skill root directories.
func (r *Registry) Resolve(scope Scope, baseDir string, agents []string, skipPath string) ([]ResolvedInstruction, []string, error) {
	if scope != ScopeProject && scope != ScopeGlobal {
		return nil, nil, fmt.Errorf("unsupported sync scope %q", scope)
	}
	cleanBase := filepath.Clean(baseDir)
	cleanSkip := ""
	if skipPath != "" {
		cleanSkip = filepath.Clean(skipPath)
	}

	if len(agents) == 0 {
		agents = r.DefaultNames()
	}

	seenInstr := make(map[string]bool)
	seenSkillRoot := make(map[string]bool)
	var instrTargets []ResolvedInstruction
	var skillRoots []string

	for _, rawAgent := range agents {
		t, ok := r.Lookup(rawAgent)
		if !ok {
			return nil, nil, fmt.Errorf("unknown agent %q (supported: %s)", rawAgent, strings.Join(r.AllNames(), ", "))
		}
		spec := t.ScopeSpec(scope)
		if spec == nil {
			continue
		}

		if spec.Instruction != nil {
			resolvedPath, err := confinePath(cleanBase, spec.Instruction.Path)
			if err != nil {
				return nil, nil, fmt.Errorf("target %q %s instruction path: %w", t.Name, scope, err)
			}
			if (cleanSkip == "" || resolvedPath != cleanSkip) && !seenInstr[resolvedPath] {
				seenInstr[resolvedPath] = true
				instrTargets = append(instrTargets, ResolvedInstruction{
					Path:        resolvedPath,
					Format:      spec.Instruction.Format,
					Frontmatter: spec.Instruction.Frontmatter,
				})
			}
		}

		if spec.SkillsDir != "" {
			resolvedDir, err := confinePath(cleanBase, spec.SkillsDir)
			if err != nil {
				return nil, nil, fmt.Errorf("target %q %s skills_dir: %w", t.Name, scope, err)
			}
			if !seenSkillRoot[resolvedDir] {
				seenSkillRoot[resolvedDir] = true
				skillRoots = append(skillRoots, resolvedDir)
			}
		}
	}

	return instrTargets, skillRoots, nil
}

// FormatFrontmatterBlock ensures frontmatter is wrapped in --- fences with normalized newlines.
func FormatFrontmatterBlock(raw string) string {
	normalized := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if normalized == "" {
		return ""
	}
	if strings.HasPrefix(normalized, "---\n") && strings.HasSuffix(normalized, "\n---") {
		return normalized
	}
	return "---\n" + normalized + "\n---"
}

// ValidateTarget checks whether t satisfies all naming, format, and path-confinement rules.
func ValidateTarget(t Target) error {
	_, err := normalizeAndValidateTarget(t)
	return err
}

func normalizeAndValidateTarget(t Target) (Target, error) {
	name := strings.ToLower(strings.TrimSpace(t.Name))
	if err := validateAgentName(name, "target name"); err != nil {
		return Target{}, err
	}

	seenAliases := make(map[string]bool, len(t.Aliases))
	var aliases []string
	for _, rawAlias := range t.Aliases {
		alias := strings.ToLower(strings.TrimSpace(rawAlias))
		if err := validateAgentName(alias, fmt.Sprintf("target %q alias", name)); err != nil {
			return Target{}, err
		}
		if alias == name {
			return Target{}, fmt.Errorf("target %q alias %q must not duplicate target name", name, alias)
		}
		if seenAliases[alias] {
			return Target{}, fmt.Errorf("target %q has duplicate alias %q", name, alias)
		}
		seenAliases[alias] = true
		aliases = append(aliases, alias)
	}

	if t.Project == nil && t.Global == nil {
		return Target{}, fmt.Errorf("target %q must define at least one scope (project or global)", name)
	}

	proj, err := normalizeAndValidateScope(name, ScopeProject, t.Project)
	if err != nil {
		return Target{}, err
	}
	glob, err := normalizeAndValidateScope(name, ScopeGlobal, t.Global)
	if err != nil {
		return Target{}, err
	}

	var defPtr *bool
	if t.Default != nil {
		v := *t.Default
		defPtr = &v
	}

	return Target{
		Name:    name,
		Aliases: aliases,
		Default: defPtr,
		Project: proj,
		Global:  glob,
	}, nil
}

func normalizeAndValidateScope(targetName string, scope Scope, spec *ScopeSpec) (*ScopeSpec, error) {
	if spec == nil {
		return nil, nil
	}

	skillsDir := strings.TrimSpace(spec.SkillsDir)
	if spec.Instruction == nil && skillsDir == "" {
		return nil, fmt.Errorf("target %q %s scope must define instruction or skills_dir", targetName, scope)
	}

	var instr *InstructionSpec
	if spec.Instruction != nil {
		p := strings.TrimSpace(spec.Instruction.Path)
		if err := ValidateRelativePath(p); err != nil {
			return nil, fmt.Errorf("target %q %s instruction.path: %w", targetName, scope, err)
		}

		format := InstructionFormat(strings.ToLower(strings.TrimSpace(string(spec.Instruction.Format))))
		if format == "" {
			format = FormatMarkdown
		}
		fm := strings.ReplaceAll(spec.Instruction.Frontmatter, "\r\n", "\n")
		if strings.ContainsRune(fm, '\x00') {
			return nil, fmt.Errorf("target %q %s instruction.frontmatter must not contain NUL bytes", targetName, scope)
		}
		if strings.Contains(fm, relicStartMarker) || strings.Contains(fm, relicEndMarker) {
			return nil, fmt.Errorf("target %q %s instruction.frontmatter must not contain reserved Relic markers", targetName, scope)
		}

		switch format {
		case FormatMarkdown:
			if strings.TrimSpace(fm) != "" {
				return nil, fmt.Errorf("target %q %s instruction.frontmatter is only valid with format %q or %q", targetName, scope, FormatFrontmatter, FormatCursorMDC)
			}
		case FormatCursorMDC:
			format = FormatFrontmatter
			if strings.TrimSpace(fm) == "" {
				fm = CursorRuleHeader
			} else {
				fm = FormatFrontmatterBlock(fm)
			}
		case FormatFrontmatter:
			if strings.TrimSpace(fm) == "" {
				return nil, fmt.Errorf("target %q %s instruction.frontmatter is required when format is %q", targetName, scope, FormatFrontmatter)
			}
			fm = FormatFrontmatterBlock(fm)
		default:
			return nil, fmt.Errorf("target %q %s unsupported instruction format %q (supported: markdown, frontmatter, cursor-mdc)", targetName, scope, spec.Instruction.Format)
		}

		instr = &InstructionSpec{
			Path:        path.Clean(p),
			Format:      format,
			Frontmatter: fm,
		}
	}

	if skillsDir != "" {
		if err := ValidateRelativePath(skillsDir); err != nil {
			return nil, fmt.Errorf("target %q %s skills_dir: %w", targetName, scope, err)
		}
		skillsDir = path.Clean(skillsDir)
	}

	return &ScopeSpec{
		Instruction: instr,
		SkillsDir:   skillsDir,
	}, nil
}

func validateAgentName(name, label string) error {
	if name == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if name == "all" {
		return fmt.Errorf("%s %q is reserved", label, name)
	}
	if !agentNamePattern.MatchString(name) {
		return fmt.Errorf("invalid %s %q (must match ^[a-z0-9][a-z0-9_-]{0,63}$)", label, name)
	}
	return nil
}

// ValidateRelativePath strictly validates a relative target path so it cannot escape
// the target base directory or touch Git metadata.
func ValidateRelativePath(raw string) error {
	if raw == "" {
		return errors.New("path must not be empty")
	}
	if strings.ContainsRune(raw, '\x00') || strings.ContainsAny(raw, "\r\n") {
		return fmt.Errorf("invalid path %q: control characters are not allowed", raw)
	}
	if strings.ContainsRune(raw, '\\') {
		return fmt.Errorf("invalid path %q: use forward slashes '/'", raw)
	}
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return fmt.Errorf("invalid path %q: absolute paths are not allowed", raw)
	}
	if hasWindowsDrivePrefix(raw) {
		return fmt.Errorf("invalid path %q: absolute paths are not allowed", raw)
	}
	if strings.HasPrefix(raw, "~") {
		return fmt.Errorf("invalid path %q: home expansion '~' is not allowed", raw)
	}
	if strings.HasPrefix(raw, "-") {
		return fmt.Errorf("invalid path %q: leading '-' is not allowed", raw)
	}

	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return fmt.Errorf("invalid path %q: path traversal '..' is not allowed", raw)
		}
		if seg == ".git" {
			return fmt.Errorf("invalid path %q: targeting '.git' metadata is not allowed", raw)
		}
	}

	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("invalid path %q: must resolve strictly inside target directory", raw)
	}
	return nil
}

func hasWindowsDrivePrefix(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func confinePath(baseDir, relPath string) (string, error) {
	if err := ValidateRelativePath(relPath); err != nil {
		return "", err
	}
	joined := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(relPath)))
	if !config.IsWithinDir(baseDir, joined) || joined == filepath.Clean(baseDir) {
		return "", fmt.Errorf("resolved path %q escapes base directory %q", joined, baseDir)
	}
	return joined, nil
}

func cloneTarget(t Target) Target {
	out := Target{
		Name: t.Name,
	}
	if len(t.Aliases) > 0 {
		out.Aliases = append([]string(nil), t.Aliases...)
	}
	if t.Default != nil {
		v := *t.Default
		out.Default = &v
	}
	if t.Project != nil {
		out.Project = cloneScopeSpec(t.Project)
	}
	if t.Global != nil {
		out.Global = cloneScopeSpec(t.Global)
	}
	return out
}

func cloneScopeSpec(s *ScopeSpec) *ScopeSpec {
	out := &ScopeSpec{SkillsDir: s.SkillsDir}
	if s.Instruction != nil {
		instr := *s.Instruction
		out.Instruction = &instr
	}
	return out
}
