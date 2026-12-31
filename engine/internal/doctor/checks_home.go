package doctor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/NCG77/relic/engine/internal/config"
)

func (a *auditContext) checkRelicHome() (*config.Config, *config.SyncState, bool) {
	info, err := os.Lstat(a.relicHome)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("relic-home", SeverityWarn, a.relicHome, "RELIC_HOME directory does not exist yet", "Run `relic use <github-url-or-local-path>` to initialize configuration.")
			return nil, nil, false
		}
		a.add("relic-home", SeverityFail, a.relicHome, fmt.Sprintf("cannot inspect RELIC_HOME: %v", err), "Verify RELIC_HOME path and permissions.")
		return nil, nil, false
	}

	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", a.relicHome)
		if _, statErr := os.Stat(a.relicHome); statErr != nil {
			return nil, nil, false
		}
	} else if !info.IsDir() {
		a.add("relic-home", SeverityFail, a.relicHome, "RELIC_HOME exists but is not a directory", "Point RELIC_HOME to a directory path.")
		return nil, nil, false
	}

	if _, err := os.ReadDir(a.relicHome); err != nil {
		a.add("relic-home", SeverityFail, a.relicHome, fmt.Sprintf("RELIC_HOME directory is not readable: %v", err), "Check directory permissions on RELIC_HOME.")
		return nil, nil, false
	}

	a.add("relic-home", SeverityPass, a.relicHome, "RELIC_HOME directory is accessible", "")

	// Scan RELIC_HOME for broken or unexpected symlinks.
	if found := a.scanDirSymlinks("symlinks", a.relicHome); found == 0 {
		a.add("symlinks", SeverityPass, a.relicHome, "no broken or unexpected symlinks in RELIC_HOME", "")
	}

	cfg := a.loadConfigReadOnly(filepath.Join(a.relicHome, "config.json"))
	syncState := a.loadSyncStateReadOnly(filepath.Join(a.relicHome, "sync-state.json"))
	return cfg, syncState, true
}

func (a *auditContext) loadConfigReadOnly(path string) *config.Config {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			a.add("relic-home", SeverityWarn, path, "config.json not found (no brain configured yet)", "Run `relic use <github-url-or-local-path>` to register a brain.")
			return &config.Config{Brains: make(map[string]config.BrainEntry)}
		}
		a.add("relic-home", SeverityFail, path, fmt.Sprintf("cannot inspect config.json: %v", err), "")
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", path)
		return nil
	}
	if info.IsDir() {
		a.add("relic-home", SeverityFail, path, "config.json is a directory instead of a regular file", "")
		return nil
	}
	if info.Size() > maxAuditFileBytes {
		a.add("relic-home", SeverityFail, path, fmt.Sprintf("config.json exceeds %d-byte safety limit", maxAuditFileBytes), "")
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		a.add("relic-home", SeverityFail, path, fmt.Sprintf("failed to read config.json: %v", err), "")
		return nil
	}
	var cfg config.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		a.add("relic-home", SeverityFail, path, fmt.Sprintf("config.json is malformed JSON: %v", err), "Fix or recreate config.json via `relic use`.")
		return nil
	}
	if cfg.Brains == nil {
		cfg.Brains = make(map[string]config.BrainEntry)
	}
	a.add("relic-home", SeverityPass, path, fmt.Sprintf("config.json valid (%d registered brain(s))", len(cfg.Brains)), "")
	return &cfg
}

func (a *auditContext) loadSyncStateReadOnly(path string) *config.SyncState {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &config.SyncState{Targets: make(map[string]config.SyncRecord)}
		}
		a.add("sync-state", SeverityFail, path, fmt.Sprintf("cannot inspect sync-state.json: %v", err), "")
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		a.recordSymlink("symlinks", path)
		return nil
	}
	if info.IsDir() {
		a.add("sync-state", SeverityFail, path, "sync-state.json is a directory instead of a regular file", "")
		return nil
	}
	if info.Size() > maxAuditFileBytes {
		a.add("sync-state", SeverityFail, path, fmt.Sprintf("sync-state.json exceeds %d-byte safety limit", maxAuditFileBytes), "")
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		a.add("sync-state", SeverityFail, path, fmt.Sprintf("failed to read sync-state.json: %v", err), "")
		return nil
	}
	var st config.SyncState
	if err := json.Unmarshal(data, &st); err != nil {
		a.add("sync-state", SeverityFail, path, fmt.Sprintf("sync-state.json is malformed JSON: %v", err), "Repair or remove the corrupted sync-state.json and re-run `relic sync`.")
		return nil
	}
	if st.Targets == nil {
		st.Targets = make(map[string]config.SyncRecord)
	}
	a.add("sync-state", SeverityPass, path, fmt.Sprintf("sync-state.json valid (%d tracked target(s))", len(st.Targets)), "")
	return &st
}
