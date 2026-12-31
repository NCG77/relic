package testutil

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// RequireSymlink creates a symbolic link from link to target.
// If symlink creation fails, the test fails when running in CI, when
// RELIC_REQUIRE_SYMLINKS=1 is set, or on non-Windows platforms.
// It skips only on local unprivileged Windows runs.
func RequireSymlink(t testing.TB, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		ciEnv := os.Getenv("CI")
		reqEnv := os.Getenv("RELIC_REQUIRE_SYMLINKS")
		if shouldSkipSymlinkError(runtime.GOOS, ciEnv, reqEnv) {
			t.Skipf("symlink creation unavailable on local Windows without symlink privilege: %v", err)
		}
		t.Fatalf("os.Symlink(%q, %q) failed (CI=%q RELIC_REQUIRE_SYMLINKS=%q): %v", target, link, ciEnv, reqEnv, err)
	}
}

func shouldSkipSymlinkError(goos, ciEnv, requireEnv string) bool {
	if goos != "windows" {
		return false
	}
	if isTruthyEnv(ciEnv) || isTruthyEnv(requireEnv) {
		return false
	}
	return true
}

func isTruthyEnv(val string) bool {
	trimmed := strings.TrimSpace(val)
	return trimmed == "1" || strings.EqualFold(trimmed, "true")
}
