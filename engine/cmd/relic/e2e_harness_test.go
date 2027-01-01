package main

import (
	"debug/buildinfo"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

var (
	e2eBinOnce sync.Once
	e2eBinDir  string
	e2eBinPath string
	e2eBinErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if e2eBinDir != "" {
		_ = os.RemoveAll(e2eBinDir)
	}
	os.Exit(code)
}

func relicBuildArgs(binPath string, race bool) []string {
	args := []string{"build"}
	if race {
		args = append(args, "-race")
	}
	return append(args, "-o", binPath, ".")
}

func e2eRelicBinary(t *testing.T) string {
	t.Helper()
	e2eBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "relic-e2e-bin-*")
		if err != nil {
			e2eBinErr = fmt.Errorf("create temp dir for e2e binary: %w", err)
			return
		}

		binName := "relic"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		bin := filepath.Join(dir, binName)

		cmd := exec.Command("go", relicBuildArgs(bin, e2eRaceEnabled)...)
		cmd.Env = stripEnvKeys(os.Environ(), "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE")
		if out, err := cmd.CombinedOutput(); err != nil {
			_ = os.RemoveAll(dir)
			e2eBinErr = fmt.Errorf("build relic binary for e2e tests: %w\n%s", err, string(out))
			return
		}

		e2eBinDir = dir
		e2eBinPath = bin
	})
	if e2eBinErr != nil {
		t.Fatalf("e2eRelicBinary: %v", e2eBinErr)
	}
	return e2eBinPath
}

func stripEnvKeys(base []string, keys ...string) []string {
	skip := make(map[string]bool, len(keys))
	for _, k := range keys {
		skip[strings.ToUpper(k)] = true
	}

	out := make([]string, 0, len(base))
	for _, kv := range base {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if skip[strings.ToUpper(key)] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func isolatedSubprocessEnv(homeDir, relicHome string) []string {
	return filterSubprocessEnv(os.Environ(), homeDir, relicHome)
}

func filterSubprocessEnv(base []string, homeDir, relicHome string) []string {
	out := stripEnvKeys(base,
		"HOME",
		"USERPROFILE",
		"HOMEDRIVE",
		"HOMEPATH",
		"RELIC_HOME",
		"XDG_CONFIG_HOME",
		"GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_INDEX_FILE",
		"GIT_TERMINAL_PROMPT",
	)
	return append(out,
		"HOME="+homeDir,
		"USERPROFILE="+homeDir,
		"RELIC_HOME="+relicHome,
		"GIT_TERMINAL_PROMPT=0",
	)
}

func TestRelicBuildArgs(t *testing.T) {
	gotNoRace := relicBuildArgs("/tmp/relic", false)
	wantNoRace := []string{"build", "-o", "/tmp/relic", "."}
	if !slices.Equal(gotNoRace, wantNoRace) {
		t.Fatalf("relicBuildArgs(..., false) = %v, want %v", gotNoRace, wantNoRace)
	}

	gotRace := relicBuildArgs("/tmp/relic", true)
	wantRace := []string{"build", "-race", "-o", "/tmp/relic", "."}
	if !slices.Equal(gotRace, wantRace) {
		t.Fatalf("relicBuildArgs(..., true) = %v, want %v", gotRace, wantRace)
	}
}

func TestIsolatedSubprocessEnv(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "isolated-home")
	relicHome := filepath.Join(t.TempDir(), "isolated-relic-home")

	t.Run("strips mixed-case host variables and sets isolated values", func(t *testing.T) {
		base := []string{
			"PATH=/usr/bin:/bin",
			"KEEP_ME=hello=world",
			"HOME=/host/home",
			"Home=/host/mixed-home",
			"userprofile=/host/profile",
			"HomeDrive=C:",
			"homepath=\\Users\\host",
			"relic_home=/host/relic",
			"RELIC_HOME=/host/relic-upper",
			"xdg_config_home=/host/xdg",
			"XDG_CONFIG_HOME=/host/xdg-upper",
			"git_dir=/host/.git",
			"GIT_DIR=/host/upper/.git",
			"Git_Work_Tree=/host/worktree",
			"git_index_file=/host/.git/index",
			"git_terminal_prompt=1",
			"MALFORMED_NO_EQUALS",
		}

		got := filterSubprocessEnv(base, homeDir, relicHome)

		counts := make(map[string]int)
		vals := make(map[string]string)
		for _, kv := range got {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				t.Fatalf("unexpected malformed entry %q", kv)
			}
			upper := strings.ToUpper(k)
			counts[upper]++
			vals[k] = v
		}

		for _, stripped := range []string{"HOMEDRIVE", "HOMEPATH", "XDG_CONFIG_HOME", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
			if counts[stripped] != 0 {
				t.Errorf("expected %s to be stripped, but found %d entry(ies) in %v", stripped, counts[stripped], got)
			}
		}

		wantIsolated := map[string]string{
			"HOME":                homeDir,
			"USERPROFILE":         homeDir,
			"RELIC_HOME":          relicHome,
			"GIT_TERMINAL_PROMPT": "0",
			"PATH":                "/usr/bin:/bin",
			"KEEP_ME":             "hello=world",
		}
		for k, want := range wantIsolated {
			if counts[k] != 1 {
				t.Errorf("expected exactly 1 entry for %s, got %d in %v", k, counts[k], got)
			}
			if vals[k] != want {
				t.Errorf("%s = %q, want %q", k, vals[k], want)
			}
		}
	})

	t.Run("isolates live process environment", func(t *testing.T) {
		t.Setenv("HOME", "/host/live-home")
		t.Setenv("RELIC_HOME", "/host/live-relic")
		t.Setenv("XDG_CONFIG_HOME", "/host/live-xdg")
		t.Setenv("GIT_DIR", "/host/live-git-dir")
		t.Setenv("GIT_WORK_TREE", "/host/live-git-tree")
		t.Setenv("GIT_INDEX_FILE", "/host/live-git-index")
		t.Setenv("GIT_TERMINAL_PROMPT", "1")
		t.Setenv("RELIC_TEST_PASSTHROUGH", "preserved")

		got := isolatedSubprocessEnv(homeDir, relicHome)
		envMap := make(map[string]string, len(got))
		for _, kv := range got {
			k, v, ok := strings.Cut(kv, "=")
			if ok {
				envMap[strings.ToUpper(k)] = v
			}
		}

		if envMap["HOME"] != homeDir {
			t.Errorf("HOME = %q, want %q", envMap["HOME"], homeDir)
		}
		if envMap["USERPROFILE"] != homeDir {
			t.Errorf("USERPROFILE = %q, want %q", envMap["USERPROFILE"], homeDir)
		}
		if envMap["RELIC_HOME"] != relicHome {
			t.Errorf("RELIC_HOME = %q, want %q", envMap["RELIC_HOME"], relicHome)
		}
		if envMap["GIT_TERMINAL_PROMPT"] != "0" {
			t.Errorf("GIT_TERMINAL_PROMPT = %q, want %q", envMap["GIT_TERMINAL_PROMPT"], "0")
		}
		for _, stripped := range []string{"XDG_CONFIG_HOME", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "HOMEDRIVE", "HOMEPATH"} {
			if v, ok := envMap[stripped]; ok {
				t.Errorf("expected %s to be absent, got %q", stripped, v)
			}
		}
		if envMap["RELIC_TEST_PASSTHROUGH"] != "preserved" {
			t.Errorf("RELIC_TEST_PASSTHROUGH = %q, want %q", envMap["RELIC_TEST_PASSTHROUGH"], "preserved")
		}
	})
}

func TestE2ERelicBinary_RaceFlagAndReuse(t *testing.T) {
	first := e2eRelicBinary(t)
	second := e2eRelicBinary(t)
	if first != second {
		t.Fatalf("e2eRelicBinary returned different paths: %q vs %q", first, second)
	}

	info, err := buildinfo.ReadFile(first)
	if err != nil {
		t.Fatalf("buildinfo.ReadFile(%q): %v", first, err)
	}

	gotRace := false
	for _, setting := range info.Settings {
		if setting.Key == "-race" && setting.Value == "true" {
			gotRace = true
			break
		}
	}
	if gotRace != e2eRaceEnabled {
		t.Fatalf("compiled e2e binary -race=%v, want %v", gotRace, e2eRaceEnabled)
	}
}
