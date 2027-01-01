package skill

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIsBlockedScriptFile(t *testing.T) {
	dir := t.TempDir()

	writeBytes := func(rel string, data []byte, mode os.FileMode) string {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, mode); err != nil {
			t.Fatal(err)
		}
		return full
	}

	safeCases := []struct {
		rel  string
		data []byte
	}{
		{rel: "assets/summary-template.md", data: []byte("# Summary\n")},
		{rel: "references/doc-style.md", data: []byte("## Style\n")},
		{rel: "data/config.json", data: []byte(`{"ok":true}`)},
		{rel: "data/config.yaml", data: []byte("ok: true\n")},
		{rel: "data/config.toml", data: []byte("ok = true\n")},
		{rel: "data/table.csv", data: []byte("a,b\n1,2\n")},
		{rel: "assets/logo.png", data: []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}},
		{rel: "assets/icon.svg", data: []byte("<svg></svg>\n")},
		{rel: "LICENSE", data: []byte("MIT License\n")},
	}
	for _, tc := range safeCases {
		p := writeBytes(tc.rel, tc.data, 0o644)
		blocked, err := IsBlockedScriptFile(p, 0o644)
		if err != nil {
			t.Fatalf("IsBlockedScriptFile(%q) error: %v", tc.rel, err)
		}
		if blocked {
			t.Errorf("IsBlockedScriptFile(%q) = true, want false", tc.rel)
		}
	}

	blockedCases := []struct {
		rel  string
		data []byte
		mode os.FileMode
	}{
		{rel: "bad.sh", data: []byte("echo hi\n"), mode: 0o644},
		{rel: "bad.py", data: []byte("print(1)\n"), mode: 0o644},
		{rel: ".relic-managed", data: []byte("managed-by: relic\n"), mode: 0o644},
		{rel: "exec.txt", data: []byte("hello\n"), mode: 0o755},
		{rel: "shebang.txt", data: []byte("#!/bin/sh\necho hi\n"), mode: 0o644},
		{rel: "bom-shebang.txt", data: append([]byte{0xef, 0xbb, 0xbf}, []byte("#!/usr/bin/env bash\n")...), mode: 0o644},
		{rel: "elf.txt", data: []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01}, mode: 0o644},
		{rel: "pe.txt", data: []byte{'M', 'Z', 0x90, 0x00}, mode: 0o644},
		{rel: "macho.txt", data: []byte{0xcf, 0xfa, 0xed, 0xfe, 0x00}, mode: 0o644},
		{rel: "archive.txt", data: []byte{'P', 'K', 0x03, 0x04, 0x14}, mode: 0o644},
	}
	for _, tc := range blockedCases {
		p := writeBytes(tc.rel, tc.data, tc.mode)
		blocked, err := IsBlockedScriptFile(p, tc.mode)
		if err != nil {
			t.Fatalf("IsBlockedScriptFile(%q) error: %v", tc.rel, err)
		}
		if !blocked {
			t.Errorf("IsBlockedScriptFile(%q) = false, want true", tc.rel)
		}
	}

	if _, err := IsBlockedScriptFile(filepath.Join(dir, "missing.txt"), 0o644); err == nil {
		t.Fatal("expected error for missing allowlisted file")
	}
}

func TestCollectSafeSkillFiles_And_ListSafeCompanionFiles(t *testing.T) {
	skillDir := filepath.Join(t.TempDir(), "change-summary")
	write := func(rel string, data []byte, mode os.FileMode) {
		t.Helper()
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, mode); err != nil {
			t.Fatal(err)
		}
	}

	write("SKILL.md", []byte("---\nname: change-summary\ndescription: Test.\n---\n\n# Body\n"), 0o644)
	write("assets/summary-template.md", []byte("## Summary\n"), 0o644)
	write("references/doc-style.md", []byte("# Doc Style\n"), 0o644)
	write("assets/diagram.png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o644)
	write("scripts/run.sh", []byte("#!/bin/sh\necho hi\n"), 0o644)
	write("SCRIPTS/nested.md", []byte("# ignored inside scripts\n"), 0o644)
	write("assets/disallowed.py", []byte("print('nope')\n"), 0o644)
	write("assets/shebang.txt", []byte("#!/bin/sh\n"), 0o644)
	write("assets/exec.md", []byte("# exec\n"), 0o755)
	if info, err := os.Stat(filepath.Join(skillDir, "assets", "exec.md")); err == nil && info.Mode()&0o111 == 0 {
		// Platforms without POSIX executable mode bits (e.g., Windows) do not preserve 0o755.
		if err := os.Remove(filepath.Join(skillDir, "assets", "exec.md")); err != nil {
			t.Fatal(err)
		}
	}

	collected, err := CollectSafeSkillFiles(skillDir)
	if err != nil {
		t.Fatalf("CollectSafeSkillFiles() error: %v", err)
	}
	wantCollected := []string{
		"SKILL.md",
		"assets/diagram.png",
		"assets/summary-template.md",
		"references/doc-style.md",
	}
	if !slices.Equal(collected, wantCollected) {
		t.Fatalf("CollectSafeSkillFiles() = %v, want %v", collected, wantCollected)
	}

	companions, err := ListSafeCompanionFiles(skillDir)
	if err != nil {
		t.Fatalf("ListSafeCompanionFiles() error: %v", err)
	}
	wantCompanions := []string{
		"assets/diagram.png",
		"assets/summary-template.md",
		"references/doc-style.md",
	}
	if !slices.Equal(companions, wantCompanions) {
		t.Fatalf("ListSafeCompanionFiles() = %v, want %v", companions, wantCompanions)
	}

	// Adding a symlink causes CollectSafeSkillFiles to reject it, while ListSafeCompanionFiles omits it.
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	symPath := filepath.Join(skillDir, "assets", "escape.md")
	if err := os.Symlink(outside, symPath); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	if _, err := CollectSafeSkillFiles(skillDir); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("CollectSafeSkillFiles() with symlink error = %v, want symlink error", err)
	}
	companionsAfterSym, err := ListSafeCompanionFiles(skillDir)
	if err != nil {
		t.Fatalf("ListSafeCompanionFiles() with symlink error: %v", err)
	}
	if !slices.Equal(companionsAfterSym, wantCompanions) {
		t.Fatalf("ListSafeCompanionFiles() with symlink = %v, want %v", companionsAfterSym, wantCompanions)
	}
}

func TestReadSafeCompanionFile(t *testing.T) {
	brainDir := t.TempDir()
	skillDir := filepath.Join(brainDir, "skills", "change-summary")
	write := func(rel string, data []byte, mode os.FileMode) {
		t.Helper()
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, mode); err != nil {
			t.Fatal(err)
		}
	}

	const templateContent = "## Summary\n\n- Intent\n"
	write("SKILL.md", []byte("---\nname: change-summary\ndescription: Test.\n---\n\n# Body\n"), 0o644)
	write("assets/summary-template.md", []byte(templateContent), 0o644)
	write("assets/icon.svg", []byte("<svg></svg>\n"), 0o644)
	write("LICENSE", []byte("MIT\n"), 0o644)
	write("assets/logo.png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o644)
	write("scripts/run.md", []byte("# script doc\n"), 0o644)
	write("assets/script.sh", []byte("echo hi\n"), 0o644)
	write("assets/shebang.txt", []byte("#!/bin/sh\necho hi\n"), 0o644)
	write("assets/elf.txt", []byte{0x7f, 'E', 'L', 'F', 0x02}, 0o644)
	write("assets/exec.md", []byte("# exec\n"), 0o755)
	write("assets/bad-utf8.txt", []byte{0xff, 0xfe, 0xfd}, 0o644)
	write("assets/nul.txt", []byte("hello\x00world"), 0o644)
	write("assets/huge.md", make([]byte, MaxMarkdownBytes+1), 0o644)

	got, err := ReadSafeCompanionFile(brainDir, skillDir, "assets/summary-template.md")
	if err != nil {
		t.Fatalf("ReadSafeCompanionFile(summary-template.md) error: %v", err)
	}
	if got != templateContent {
		t.Fatalf("got %q, want %q", got, templateContent)
	}

	if svg, err := ReadSafeCompanionFile(brainDir, skillDir, "assets/icon.svg"); err != nil || svg != "<svg></svg>\n" {
		t.Fatalf("ReadSafeCompanionFile(icon.svg) = %q, %v", svg, err)
	}
	if lic, err := ReadSafeCompanionFile(brainDir, skillDir, "LICENSE"); err != nil || lic != "MIT\n" {
		t.Fatalf("ReadSafeCompanionFile(LICENSE) = %q, %v", lic, err)
	}

	errCases := []struct {
		name       string
		relPath    string
		wantSubstr string
	}{
		{name: "empty", relPath: "   ", wantSubstr: "must not be empty"},
		{name: "absolute", relPath: "/etc/passwd", wantSubstr: "relative"},
		{name: "traversal", relPath: "../SKILL.md", wantSubstr: "traversal"},
		{name: "nested traversal", relPath: "assets/../../AGENTS.md", wantSubstr: "traversal"},
		{name: "backslash traversal", relPath: `assets\..\..\AGENTS.md`, wantSubstr: "traversal"},
		{name: "scripts dir", relPath: "scripts/run.md", wantSubstr: "scripts/"},
		{name: "binary image", relPath: "assets/logo.png", wantSubstr: "binary image"},
		{name: "disallowed ext", relPath: "assets/script.sh", wantSubstr: "disallowed"},
		{name: "shebang header", relPath: "assets/shebang.txt", wantSubstr: "executable header"},
		{name: "elf header", relPath: "assets/elf.txt", wantSubstr: "executable header"},
		{name: "bad utf8", relPath: "assets/bad-utf8.txt", wantSubstr: "UTF-8"},
		{name: "nul byte", relPath: "assets/nul.txt", wantSubstr: "UTF-8"},
		{name: "oversized", relPath: "assets/huge.md", wantSubstr: "maximum size"},
		{name: "directory", relPath: "assets", wantSubstr: "directory"},
		{name: "missing", relPath: "assets/missing.md", wantSubstr: "not found"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadSafeCompanionFile(brainDir, skillDir, tc.relPath); err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("ReadSafeCompanionFile(%q) error = %v, want substring %q", tc.relPath, err, tc.wantSubstr)
			}
		})
	}

	// Executable bit check (skip on platforms where chmod 0o755 isn't reflected in mode bits).
	if info, err := os.Stat(filepath.Join(skillDir, "assets", "exec.md")); err == nil && info.Mode()&0o111 != 0 {
		if _, err := ReadSafeCompanionFile(brainDir, skillDir, "assets/exec.md"); err == nil || !strings.Contains(err.Error(), "executable") {
			t.Fatalf("ReadSafeCompanionFile(exec.md) error = %v, want executable error", err)
		}
	}

	// Symlink file and symlink directory checks.
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(skillDir, "assets", "link.md")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := ReadSafeCompanionFile(brainDir, skillDir, "assets/link.md"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("ReadSafeCompanionFile(assets/link.md) error = %v, want symlink error", err)
	}

	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "note.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(skillDir, "linked-dir")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := ReadSafeCompanionFile(brainDir, skillDir, "linked-dir/note.md"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("ReadSafeCompanionFile(linked-dir/note.md) error = %v, want symlink error", err)
	}
}
