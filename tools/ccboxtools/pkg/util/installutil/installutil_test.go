package installutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readLink(t *testing.T, path string) string {
	t.Helper()
	target, err := os.Readlink(path)
	require.NoError(t, err)
	return target
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestSharedMode(t *testing.T) {
	assert.Equal(t, os.FileMode(0o755), SharedMode(os.ModeDir|0o700))
	assert.Equal(t, os.FileMode(0o755), SharedMode(0o100))
	assert.Equal(t, os.FileMode(0o644), SharedMode(0o600))
}

func TestNormalizeTree(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	require.NoError(t, os.Mkdir(dir, 0o700))
	execPath := filepath.Join(dir, "exec")
	filePath := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(execPath, nil, 0o600))
	require.NoError(t, os.Chmod(execPath, 0o700)) // #nosec G302 -- executable fixture
	require.NoError(t, os.WriteFile(filePath, nil, 0o600))
	target := filepath.Join(t.TempDir(), "target")
	require.NoError(t, os.WriteFile(target, nil, 0o600))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(target, link))

	require.NoError(t, NormalizeTree(root))

	assert.Equal(t, os.FileMode(0o755), mode(t, dir))
	assert.Equal(t, os.FileMode(0o755), mode(t, execPath))
	assert.Equal(t, os.FileMode(0o644), mode(t, filePath))
	assert.Equal(t, os.FileMode(0o600), mode(t, target), "symlink target is not followed")
	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info.Mode().Perm()
}

func TestSafeMkdir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dir")
	require.NoError(t, os.MkdirAll(p, DirMode))
	require.NoError(t, os.WriteFile(filepath.Join(p, "stale"), nil, DirMode)) // #nosec G306 -- disposable fixture under t.TempDir()

	require.NoError(t, SafeMkdir(p)) // recreated over the existing dir

	entries, err := os.ReadDir(p)
	require.NoError(t, err)
	assert.Empty(t, entries) // stale content wiped
}

func TestSafeMv(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	require.NoError(t, os.MkdirAll(src, DirMode))
	dest := filepath.Join(root, "dest")
	require.NoError(t, os.MkdirAll(dest, DirMode))
	require.NoError(t, os.WriteFile(filepath.Join(dest, "stale"), nil, DirMode)) // #nosec G306 -- disposable fixture under t.TempDir()

	require.NoError(t, SafeMv(src, dest))

	require.DirExists(t, dest)
	entries, err := os.ReadDir(dest)
	require.NoError(t, err)
	assert.Empty(t, entries) // dest's old content replaced by src
}

func TestReplaceSymlink(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")

	require.NoError(t, ReplaceSymlink("a", link))
	assert.Equal(t, "a", readLink(t, link))

	require.NoError(t, ReplaceSymlink("b", link))
	assert.Equal(t, "b", readLink(t, link))
	assert.NoFileExists(t, link+".tmp")
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"1.0.0", "2.0.0", "3.0.0", ".tmp-4.0.0"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name), DirMode))
	}

	// 1.0.0 stands in for another devbox's held version
	require.NoError(t, Prune(dir, "2.0.0", func(version string) bool {
		return version == "1.0.0"
	}))

	// only the kept and held versions stay; everything else goes, .tmp leftovers included
	assert.Equal(t, []string{"1.0.0", "2.0.0"}, entryNames(t, dir))
}
