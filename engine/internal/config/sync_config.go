package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// ProjectConfigRelPath is the committed repository-level sync defaults file.
	ProjectConfigRelPath = ".relic/config.json"
	// LocalConfigRelPath is the untracked personal override file in a repository.
	LocalConfigRelPath = ".relic/config.local.json"

	maxSyncConfigBytes = 1 << 20 // 1 MiB
)

// DefaultAgentNames is the canonical list of supported coding agents.
var DefaultAgentNames = []string{"claude", "cursor", "codex", "antigravity"}

// AgentList decodes a JSON array of agent names (e.g. ["claude", "codex"])
// or a comma-separated string (e.g. "claude,codex"), and always marshals as a JSON array.
type AgentList []string

// UnmarshalJSON accepts either a JSON string array or a single comma-separated string.
func (a *AgentList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*a = nil
		return nil
	}
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		if strings.TrimSpace(s) == "" {
			return errors.New("agents must not be empty")
		}
		parts := strings.Split(s, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			out = append(out, strings.TrimSpace(p))
		}
		*a = out
		return nil
	}

	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return fmt.Errorf("agents must be a JSON array of strings or a comma-separated string: %w", err)
	}
	if len(list) == 0 {
		return errors.New("agents must not be empty")
	}
	*a = list
	return nil
}

// MarshalJSON encodes AgentList as a JSON array of strings.
func (a AgentList) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string(a))
}

// SyncDefaults holds optional persistent sync defaults stored in global, repo, or local JSON config.
// Pointer fields distinguish omitted settings from explicit zero/false/empty overrides.
type SyncDefaults struct {
	Scope           *string    `json:"scope,omitempty"`
	Agents          *AgentList `json:"agents,omitempty"`
	Profile         *string    `json:"profile,omitempty"`
	ProjectName     *string    `json:"project_name,omitempty"`
	Exclude         *bool      `json:"exclude,omitempty"`
	NoProjectMemory *bool      `json:"no_project_memory,omitempty"`
	Source          *string    `json:"source,omitempty"`
	Branch          *string    `json:"branch,omitempty"`
}

// ResolvedSyncDefaults holds the concrete merged values across hardcoded defaults and config layers.
type ResolvedSyncDefaults struct {
	Scope           string
	Agents          []string
	Profile         string
	ProjectName     string
	Exclude         bool
	NoProjectMemory bool
	Source          string
	Branch          string
}

// DefaultResolvedSyncDefaults returns the hardcoded baseline sync defaults.
func DefaultResolvedSyncDefaults() ResolvedSyncDefaults {
	return ResolvedSyncDefaults{
		Scope:  "project",
		Agents: slices.Clone(DefaultAgentNames),
	}
}

// ValidateScope validates and normalizes a sync scope ("project" or "global").
func ValidateScope(raw string) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(raw))
	switch scope {
	case "project", "global":
		return scope, nil
	default:
		return "", fmt.Errorf("unsupported sync scope %q (supported: project, global)", raw)
	}
}

// ParseAgentNames parses a comma-separated agent list into validated canonical agent names.
// It accepts "all" (or empty input) for DefaultAgentNames, and "gemini" as an alias for "antigravity".
func ParseAgentNames(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return slices.Clone(DefaultAgentNames), nil
	}

	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(trimmed, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		switch name {
		case "claude", "cursor", "codex", "antigravity":
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		case "gemini":
			if !seen["antigravity"] {
				seen["antigravity"] = true
				out = append(out, "antigravity")
			}
		default:
			return nil, fmt.Errorf("unknown agent %q (supported: claude, cursor, codex, antigravity)", part)
		}
	}
	return out, nil
}

// ValidateAgentList validates a non-empty list of agent names from a config file.
func ValidateAgentList(agents []string) ([]string, error) {
	if len(agents) == 0 {
		return nil, errors.New("agents must not be empty")
	}

	seen := make(map[string]bool)
	var out []string
	for _, item := range agents {
		if strings.TrimSpace(item) == "" {
			return nil, fmt.Errorf("unknown agent %q (supported: claude, cursor, codex, antigravity)", item)
		}
		parsed, err := ParseAgentNames(item)
		if err != nil {
			return nil, err
		}
		for _, name := range parsed {
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out, nil
}

// ValidateSyncDefaults validates all configured fields in d using the same validators as CLI flags.
func ValidateSyncDefaults(d *SyncDefaults, sourcePath string) error {
	if d == nil {
		return nil
	}
	if d.Scope != nil {
		if _, err := ValidateScope(*d.Scope); err != nil {
			return fmt.Errorf("invalid config %q: %w", sourcePath, err)
		}
	}
	if d.Agents != nil {
		if _, err := ValidateAgentList(*d.Agents); err != nil {
			return fmt.Errorf("invalid config %q: %w", sourcePath, err)
		}
	}
	if d.Branch != nil {
		if b := strings.TrimSpace(*d.Branch); b != "" {
			if err := ValidateBranch(b); err != nil {
				return fmt.Errorf("invalid config %q: %w", sourcePath, err)
			}
		}
	}
	if d.Source != nil {
		if s := strings.TrimSpace(*d.Source); s != "" {
			if _, err := ParseSource(s, ""); err != nil {
				return fmt.Errorf("invalid config %q: %w", sourcePath, err)
			}
		}
	}
	return nil
}

// ApplySyncDefaults overlays non-nil fields from layer onto dst.
// Caller should validate layer with ValidateSyncDefaults first.
func ApplySyncDefaults(dst *ResolvedSyncDefaults, layer *SyncDefaults) error {
	if dst == nil || layer == nil {
		return nil
	}
	if layer.Scope != nil {
		scope, err := ValidateScope(*layer.Scope)
		if err != nil {
			return err
		}
		dst.Scope = scope
	}
	if layer.Agents != nil {
		agents, err := ValidateAgentList(*layer.Agents)
		if err != nil {
			return err
		}
		dst.Agents = agents
	}
	if layer.Profile != nil {
		dst.Profile = strings.TrimSpace(*layer.Profile)
	}
	if layer.ProjectName != nil {
		dst.ProjectName = strings.TrimSpace(*layer.ProjectName)
	}
	if layer.Exclude != nil {
		dst.Exclude = *layer.Exclude
	}
	if layer.NoProjectMemory != nil {
		dst.NoProjectMemory = *layer.NoProjectMemory
	}
	if layer.Source != nil {
		dst.Source = strings.TrimSpace(*layer.Source)
	}
	if layer.Branch != nil {
		dst.Branch = strings.TrimSpace(*layer.Branch)
	}
	return nil
}

// LoadSyncDefaultsFile reads, strictly decodes, and validates a standalone JSON sync config file.
// When rejectSymlink is true, symlinks are refused to protect against untrusted repository links.
func LoadSyncDefaultsFile(path string, rejectSymlink bool) (*SyncDefaults, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if rejectSymlink && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("read config %q: refusing to load symlinked config file", path)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("read config %q: %w", path, err)
		}
	}
	if info.IsDir() {
		return nil, fmt.Errorf("read config %q: path is a directory", path)
	}
	if info.Size() > maxSyncConfigBytes {
		return nil, fmt.Errorf("read config %q: file size %d exceeds maximum %d bytes", path, info.Size(), maxSyncConfigBytes)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}

	var defaults SyncDefaults
	if err := decodeStrictJSON(data, path, &defaults); err != nil {
		return nil, err
	}
	if err := ValidateSyncDefaults(&defaults, path); err != nil {
		return nil, err
	}
	return &defaults, nil
}

// ResolveSyncDefaults merges sync defaults in strict precedence order:
//  1. Hardcoded defaults
//  2. Global sync_defaults from $RELIC_HOME/config.json
//  3. Either explicitConfigPath (when non-empty, failing if missing) OR
//     <projectDir>/.relic/config.json followed by <projectDir>/.relic/config.local.json (when present).
func ResolveSyncDefaults(global *SyncDefaults, projectDir, explicitConfigPath string) (ResolvedSyncDefaults, error) {
	resolved := DefaultResolvedSyncDefaults()

	if global != nil {
		globalPath, _ := ConfigPath()
		if globalPath == "" {
			globalPath = "config.json"
		}
		if err := ValidateSyncDefaults(global, globalPath); err != nil {
			return ResolvedSyncDefaults{}, err
		}
		if err := ApplySyncDefaults(&resolved, global); err != nil {
			return ResolvedSyncDefaults{}, err
		}
	}

	if strings.TrimSpace(explicitConfigPath) != "" {
		explicit, err := LoadSyncDefaultsFile(explicitConfigPath, false)
		if err != nil {
			if os.IsNotExist(err) {
				return ResolvedSyncDefaults{}, fmt.Errorf("config file %q not found", explicitConfigPath)
			}
			return ResolvedSyncDefaults{}, err
		}
		if err := ApplySyncDefaults(&resolved, explicit); err != nil {
			return ResolvedSyncDefaults{}, err
		}
		return resolved, nil
	}

	if strings.TrimSpace(projectDir) == "" {
		return resolved, nil
	}

	for _, rel := range []string{ProjectConfigRelPath, LocalConfigRelPath} {
		cfgPath := filepath.Join(projectDir, filepath.FromSlash(rel))
		layer, err := LoadSyncDefaultsFile(cfgPath, true)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return ResolvedSyncDefaults{}, err
		}
		if err := ApplySyncDefaults(&resolved, layer); err != nil {
			return ResolvedSyncDefaults{}, err
		}
	}

	return resolved, nil
}

func decodeStrictJSON(data []byte, path string, dst any) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("parse config %q: empty JSON file", path)
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("parse config %q: expected JSON object, got null", path)
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if strings.Contains(err.Error(), `json: unknown field "allow_scripts"`) {
			return fmt.Errorf("parse config %q: \"allow_scripts\" is not allowed in config files for security reasons; pass --allow-scripts explicitly on the CLI", path)
		}
		if strings.Contains(err.Error(), `json: unknown field "force"`) {
			return fmt.Errorf("parse config %q: \"force\" is not allowed in config files for security reasons; pass --force explicitly on the CLI", path)
		}
		return fmt.Errorf("parse config %q: %w", path, err)
	}

	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("parse config %q: unexpected trailing data after JSON object", path)
	}
	return nil
}
