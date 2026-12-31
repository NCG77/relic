package skill

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// PrimaryLayerName is the provenance label assigned to the primary personal brain during composition.
const PrimaryLayerName = "primary"

// LayerSpec describes a read-only overlay brain or skill pack to compose with a primary brain.
type LayerSpec struct {
	Name   string
	Dir    string
	Source string
}

// BrainLayer holds the validated, read-only contents of a single overlay layer.
type BrainLayer struct {
	Name       string
	Dir        string
	Source     string
	AgentsPath string
	AgentsMD   string
	StylePath  string
	StyleMD    string
	SkillCount int
}

// SkillOverride records a skill from a lower-precedence layer that was shadowed by a higher-precedence layer.
type SkillOverride struct {
	SkillName       string
	WinnerLayer     string
	OverriddenLayer string
}

// LayerPrecedence returns the ordered layer names from highest to lowest precedence
// (starting with "primary" followed by each overlay layer in order).
func (b *Brain) LayerPrecedence() []string {
	if b == nil || len(b.Layers) == 0 {
		return nil
	}
	order := make([]string, 0, len(b.Layers)+1)
	order = append(order, PrimaryLayerName)
	for _, layer := range b.Layers {
		order = append(order, layer.Name)
	}
	return order
}

// OverridesForSkill returns the names of lower-precedence layers whose definition of skillName was overridden.
func (b *Brain) OverridesForSkill(skillName string) []string {
	if b == nil || len(b.Overrides) == 0 {
		return nil
	}
	var out []string
	for _, ov := range b.Overrides {
		if ov.SkillName == skillName {
			out = append(out, ov.OverriddenLayer)
		}
	}
	return out
}

// ValidateLayerDir validates a read-only overlay brain or skill pack directory.
// Unlike ValidateBrainDir, AGENTS.md, STYLE.md, and skills/ are each optional,
// but at least one must be present. All symlink, path containment, size, marker,
// and skill spec checks are strictly enforced.
func ValidateLayerDir(dir string) (*Brain, []ValidationError, error) {
	if strings.ContainsRune(dir, '\x00') || strings.ContainsAny(dir, "\r\n") {
		return nil, nil, fmt.Errorf("invalid layer path %q", dir)
	}
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, nil, errors.New("layer directory path must not be empty")
	}

	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve layer directory %q: %w", dir, err)
	}
	cleanDir := filepath.Clean(absDir)

	linfo, err := os.Lstat(cleanDir)
	if err != nil {
		return nil, nil, fmt.Errorf("stat layer directory %q: %w", dir, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("layer directory %q must not be a symlink", dir)
	}
	if !linfo.IsDir() {
		return nil, nil, fmt.Errorf("layer path %q is not a directory", dir)
	}

	realRoot, err := filepath.EvalSymlinks(cleanDir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve layer directory %q: %w", dir, err)
	}
	realRoot = filepath.Clean(realRoot)

	layer := &Brain{
		Dir:        cleanDir,
		AgentsPath: filepath.Join(cleanDir, "AGENTS.md"),
		StylePath:  filepath.Join(cleanDir, "STYLE.md"),
	}
	var errs []ValidationError
	hasContribution := false

	// Optional AGENTS.md
	if agentsInfo, statErr := os.Lstat(layer.AgentsPath); statErr == nil {
		hasContribution = true
		if agentsInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    layer.AgentsPath,
				Field:   "AGENTS.md",
				Message: "AGENTS.md must not be a symlink",
			})
		} else if agentsInfo.IsDir() {
			errs = append(errs, ValidationError{
				File:    layer.AgentsPath,
				Field:   "AGENTS.md",
				Message: "AGENTS.md must be a file, not a directory",
			})
		} else if agentsInfo.Size() > MaxMarkdownBytes {
			errs = append(errs, ValidationError{
				File:    layer.AgentsPath,
				Field:   "AGENTS.md",
				Message: fmt.Sprintf("AGENTS.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
			})
		} else if !isWithinRealRoot(realRoot, layer.AgentsPath) {
			errs = append(errs, ValidationError{
				File:    layer.AgentsPath,
				Field:   "AGENTS.md",
				Message: "AGENTS.md escapes layer directory",
			})
		} else {
			agentsData, readErr := os.ReadFile(layer.AgentsPath)
			if readErr != nil {
				errs = append(errs, ValidationError{
					File:    layer.AgentsPath,
					Field:   "AGENTS.md",
					Message: fmt.Sprintf("cannot read AGENTS.md: %v", readErr),
				})
			} else {
				layer.AgentsMD = normalizeLineEndings(strings.TrimPrefix(string(agentsData), "\uFEFF"))
				if strings.TrimSpace(layer.AgentsMD) == "" {
					errs = append(errs, ValidationError{
						File:    layer.AgentsPath,
						Field:   "AGENTS.md",
						Message: "AGENTS.md must not be empty",
					})
				} else if containsRelicMarker(layer.AgentsMD) {
					errs = append(errs, ValidationError{
						File:    layer.AgentsPath,
						Field:   "AGENTS.md",
						Message: fmt.Sprintf("AGENTS.md must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
					})
				}
			}
		}
	} else if !os.IsNotExist(statErr) {
		errs = append(errs, ValidationError{
			File:    layer.AgentsPath,
			Field:   "AGENTS.md",
			Message: fmt.Sprintf("cannot stat AGENTS.md: %v", statErr),
		})
	}

	// Optional STYLE.md
	if styleInfo, statErr := os.Lstat(layer.StylePath); statErr == nil {
		hasContribution = true
		if styleInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    layer.StylePath,
				Field:   "STYLE.md",
				Message: "STYLE.md must not be a symlink",
			})
		} else if styleInfo.IsDir() {
			errs = append(errs, ValidationError{
				File:    layer.StylePath,
				Field:   "STYLE.md",
				Message: "STYLE.md must be a file, not a directory",
			})
		} else if styleInfo.Size() > MaxMarkdownBytes {
			errs = append(errs, ValidationError{
				File:    layer.StylePath,
				Field:   "STYLE.md",
				Message: fmt.Sprintf("STYLE.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
			})
		} else if !isWithinRealRoot(realRoot, layer.StylePath) {
			errs = append(errs, ValidationError{
				File:    layer.StylePath,
				Field:   "STYLE.md",
				Message: "STYLE.md escapes layer directory",
			})
		} else {
			styleData, readErr := os.ReadFile(layer.StylePath)
			if readErr != nil {
				errs = append(errs, ValidationError{
					File:    layer.StylePath,
					Field:   "STYLE.md",
					Message: fmt.Sprintf("cannot read STYLE.md: %v", readErr),
				})
			} else {
				layer.StyleMD = normalizeLineEndings(strings.TrimPrefix(string(styleData), "\uFEFF"))
				if containsRelicMarker(layer.StyleMD) {
					errs = append(errs, ValidationError{
						File:    layer.StylePath,
						Field:   "STYLE.md",
						Message: fmt.Sprintf("STYLE.md must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
					})
				}
			}
		}
	} else if !os.IsNotExist(statErr) {
		errs = append(errs, ValidationError{
			File:    layer.StylePath,
			Field:   "STYLE.md",
			Message: fmt.Sprintf("cannot stat STYLE.md: %v", statErr),
		})
	}

	// Optional skills/
	skillsDir := filepath.Join(cleanDir, "skills")
	if skillsInfo, statErr := os.Lstat(skillsDir); statErr == nil {
		hasContribution = true
		if skillsInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    skillsDir,
				Field:   "skills",
				Message: "skills directory must not be a symlink",
			})
		} else if !skillsInfo.IsDir() {
			errs = append(errs, ValidationError{
				File:    skillsDir,
				Field:   "skills",
				Message: "skills path must be a directory",
			})
		} else if !isWithinRealRoot(realRoot, skillsDir) {
			errs = append(errs, ValidationError{
				File:    skillsDir,
				Field:   "skills",
				Message: "skills directory escapes layer directory",
			})
		} else {
			entries, readErr := os.ReadDir(skillsDir)
			if readErr != nil {
				return nil, nil, fmt.Errorf("read layer skills directory %q: %w", skillsDir, readErr)
			}
			sort.Slice(entries, func(i, j int) bool {
				return entries[i].Name() < entries[j].Name()
			})

			seenNames := make(map[string]string)
			for _, entry := range entries {
				skillDir := filepath.Join(skillsDir, entry.Name())
				if entry.Type()&os.ModeSymlink != 0 {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillDir,
						Field:   "skills",
						Message: "skill directory must not be a symlink",
					})
					continue
				}
				if !entry.IsDir() {
					continue
				}

				skillPath := filepath.Join(skillDir, "SKILL.md")
				skillInfo, sErr := os.Lstat(skillPath)
				if sErr != nil || skillInfo.IsDir() {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillPath,
						Field:   "SKILL.md",
						Message: "missing SKILL.md in skill directory",
					})
					continue
				}
				if skillInfo.Mode()&os.ModeSymlink != 0 {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillPath,
						Field:   "SKILL.md",
						Message: "SKILL.md must not be a symlink",
					})
					continue
				}
				if skillInfo.Size() > MaxMarkdownBytes {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillPath,
						Field:   "SKILL.md",
						Message: fmt.Sprintf("SKILL.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
					})
					continue
				}
				if !isWithinRealRoot(realRoot, skillPath) {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillPath,
						Field:   "SKILL.md",
						Message: "SKILL.md escapes layer directory",
					})
					continue
				}

				parsed, parseErr := ParseFile(skillPath)
				if parseErr != nil {
					errs = append(errs, ValidationError{
						Skill:   entry.Name(),
						File:    skillPath,
						Field:   "frontmatter",
						Message: parseErr.Error(),
					})
					continue
				}

				errs = append(errs, ValidateSkill(parsed)...)

				if prevFile, exists := seenNames[parsed.Name]; exists && parsed.Name != "" {
					errs = append(errs, ValidationError{
						Skill:   parsed.Name,
						File:    skillPath,
						Field:   "name",
						Message: fmt.Sprintf("duplicate skill name %q (already defined in %s)", parsed.Name, prevFile),
					})
				} else if parsed.Name != "" {
					seenNames[parsed.Name] = skillPath
				}

				parsed.LayerDir = layer.Dir
				layer.Skills = append(layer.Skills, parsed)
			}

			sort.Slice(layer.Skills, func(i, j int) bool {
				return layer.Skills[i].Name < layer.Skills[j].Name
			})
		}
	} else if !os.IsNotExist(statErr) {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: fmt.Sprintf("cannot stat skills directory: %v", statErr),
		})
	}

	if !hasContribution && len(errs) == 0 {
		errs = append(errs, ValidationError{
			File:    cleanDir,
			Field:   "layer",
			Message: "overlay layer must contain at least one of AGENTS.md, STYLE.md, or skills/",
		})
	}

	return layer, errs, nil
}

// Compose merges a validated primary personal brain with one or more read-only overlay layers.
//
// Precedence is strictly deterministic:
//   primary > specs[0] > specs[1] > ... > specs[n-1]
//
// Primary skills always override overlay skills with the same name. Among overlays, earlier
// layers override later layers. The returned Brain preserves primary.Dir, primary.AgentsPath,
// primary.StylePath, and primary.ProjectsDir so write commands always target only the primary brain.
func Compose(primary *Brain, specs []LayerSpec) (*Brain, []ValidationError, error) {
	if primary == nil {
		return nil, nil, errors.New("primary brain cannot be nil")
	}
	if len(specs) == 0 {
		return primary, nil, nil
	}

	realPrimary, err := filepath.EvalSymlinks(primary.Dir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve primary brain directory %q: %w", primary.Dir, err)
	}
	realPrimary = filepath.Clean(realPrimary)

	seenPaths := map[string]string{
		realPrimary: PrimaryLayerName,
	}
	usedNames := map[string]int{
		PrimaryLayerName: 1,
	}

	composed := &Brain{
		Dir:          primary.Dir,
		AgentsPath:   primary.AgentsPath,
		AgentsMD:     primary.AgentsMD,
		StylePath:    primary.StylePath,
		StyleMD:      primary.StyleMD,
		ProjectsDir:  primary.ProjectsDir,
		ProjectNames: slices.Clone(primary.ProjectNames),
	}

	skillByName := make(map[string]*Skill, len(primary.Skills))
	for _, s := range primary.Skills {
		cloned := cloneSkill(s)
		cloned.LayerName = PrimaryLayerName
		if cloned.LayerDir == "" {
			cloned.LayerDir = primary.Dir
		}
		skillByName[cloned.Name] = cloned
	}

	var allValErrs []ValidationError
	for _, spec := range specs {
		layerBrain, valErrs, loadErr := ValidateLayerDir(spec.Dir)
		if loadErr != nil {
			return nil, nil, loadErr
		}
		if len(valErrs) > 0 {
			allValErrs = append(allValErrs, valErrs...)
			continue
		}

		realLayer, err := filepath.EvalSymlinks(layerBrain.Dir)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve layer directory %q: %w", spec.Dir, err)
		}
		realLayer = filepath.Clean(realLayer)

		if prev, dup := seenPaths[realLayer]; dup {
			if prev == PrimaryLayerName {
				return nil, nil, fmt.Errorf("overlay layer %q resolves to the same directory as the primary brain", spec.Dir)
			}
			return nil, nil, fmt.Errorf("duplicate overlay layer %q (already included as %q)", spec.Dir, prev)
		}

		layerName := uniqueLayerName(spec.Name, layerBrain.Dir, usedNames)
		seenPaths[realLayer] = layerName

		source := strings.TrimSpace(spec.Source)
		if source == "" {
			source = layerBrain.Dir
		}

		composed.Layers = append(composed.Layers, BrainLayer{
			Name:       layerName,
			Dir:        layerBrain.Dir,
			Source:     source,
			AgentsPath: layerBrain.AgentsPath,
			AgentsMD:   layerBrain.AgentsMD,
			StylePath:  layerBrain.StylePath,
			StyleMD:    layerBrain.StyleMD,
			SkillCount: len(layerBrain.Skills),
		})

		for _, s := range layerBrain.Skills {
			if existing, conflict := skillByName[s.Name]; conflict {
				composed.Overrides = append(composed.Overrides, SkillOverride{
					SkillName:       s.Name,
					WinnerLayer:     existing.LayerName,
					OverriddenLayer: layerName,
				})
				continue
			}
			cloned := cloneSkill(s)
			cloned.LayerName = layerName
			cloned.LayerDir = layerBrain.Dir
			skillByName[cloned.Name] = cloned
		}
	}

	if len(allValErrs) > 0 {
		return composed, allValErrs, nil
	}

	composed.Skills = make([]*Skill, 0, len(skillByName))
	for _, s := range skillByName {
		composed.Skills = append(composed.Skills, s)
	}
	sort.Slice(composed.Skills, func(i, j int) bool {
		return composed.Skills[i].Name < composed.Skills[j].Name
	})

	sort.Slice(composed.Overrides, func(i, j int) bool {
		if composed.Overrides[i].SkillName != composed.Overrides[j].SkillName {
			return composed.Overrides[i].SkillName < composed.Overrides[j].SkillName
		}
		return composed.Overrides[i].OverriddenLayer < composed.Overrides[j].OverriddenLayer
	})

	return composed, nil, nil
}

func cloneSkill(s *Skill) *Skill {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Profiles = slices.Clone(s.Profiles)
	return &cp
}

func uniqueLayerName(preferred, dir string, used map[string]int) string {
	base := strings.TrimSpace(preferred)
	if base == "" {
		base = filepath.Base(filepath.Clean(dir))
	}
	if base == "" || base == "." || base == string(os.PathSeparator) {
		base = "layer"
	}
	if used[base] == 0 {
		used[base] = 1
		return base
	}
	for n := used[base] + 1; ; n++ {
		candidate := fmt.Sprintf("%s#%d", base, n)
		if used[candidate] == 0 {
			used[base] = n
			used[candidate] = 1
			return candidate
		}
	}
}

func isWithinRealRoot(realRoot, target string) bool {
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(realRoot), filepath.Clean(realTarget))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
