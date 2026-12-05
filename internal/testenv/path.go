package testenv

import (
	"path/filepath"
	"testing"
)

// ResolvedPath returns the expected physical path of an existing test fixture.
// The system's temp directory can itself contain a symlink (e.g. /var on macOS).
func ResolvedPath(t testing.TB, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve fixture path %q: %v", path, err)
	}
	return resolved
}
