package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldSkipSymlinkError(t *testing.T) {
	tests := []struct {
		name       string
		goos       string
		ciEnv      string
		requireEnv string
		wantSkip   bool
	}{
		{name: "local windows without env skips", goos: "windows", ciEnv: "", requireEnv: "", wantSkip: true},
		{name: "windows CI=true fails", goos: "windows", ciEnv: "true", requireEnv: "", wantSkip: false},
		{name: "windows CI=TRUE fails", goos: "windows", ciEnv: "TRUE", requireEnv: "", wantSkip: false},
		{name: "windows RELIC_REQUIRE_SYMLINKS=1 fails", goos: "windows", ciEnv: "", requireEnv: "1", wantSkip: false},
		{name: "windows both set fails", goos: "windows", ciEnv: "true", requireEnv: "1", wantSkip: false},
		{name: "linux local fails", goos: "linux", ciEnv: "", requireEnv: "", wantSkip: false},
		{name: "darwin local fails", goos: "darwin", ciEnv: "", requireEnv: "", wantSkip: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldSkipSymlinkError(tc.goos, tc.ciEnv, tc.requireEnv); got != tc.wantSkip {
				t.Fatalf("shouldSkipSymlinkError(%q, %q, %q) = %v, want %v", tc.goos, tc.ciEnv, tc.requireEnv, got, tc.wantSkip)
			}
		})
	}
}

func TestRequireSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	RequireSymlink(t, target, link)

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("Lstat(%q) failed: %v", link, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %q to be a symlink", link)
	}
}
