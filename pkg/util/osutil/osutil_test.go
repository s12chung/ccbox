package osutil

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadNoFollow(t *testing.T) {
	testNoFollow(t, ReadNoFollow, func(t *testing.T, body []byte) {
		assert.Equal(t, "inside", string(body))
	})
}

func TestOpenNoFollow(t *testing.T) {
	testNoFollow(t, OpenNoFollow, func(t *testing.T, file *os.File) {
		body, err := io.ReadAll(file)
		require.NoError(t, err)
		assert.Equal(t, "inside", string(body))
		require.NoError(t, file.Close(), "the caller owns the returned file")
	})
}

func testNoFollow[T any](t *testing.T, read func(string) (T, error), assertOut func(*testing.T, T)) {
	t.Helper()
	parent := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(filepath.Join(parent, "regular"), []byte("inside"), File))
	require.NoError(t, os.WriteFile(outside, []byte("outside"), File))
	require.NoError(t, os.Symlink(outside, filepath.Join(parent, "symlink")))
	require.NoError(t, os.Mkdir(filepath.Join(parent, "directory"), Dir))

	out, err := read(filepath.Join(parent, "regular"))
	require.NoError(t, err)
	assertOut(t, out)

	for _, name := range []string{"missing", "symlink", "directory"} {
		t.Run(name, func(t *testing.T) {
			value, err := read(filepath.Join(parent, name))
			require.Error(t, err)
			assert.Nil(t, value)
		})
	}
}

func TestMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(path, nil, File))

	assert.False(t, Missing(path))
	assert.False(t, Missing(dir), "dirs count as existing")
	assert.True(t, Missing(filepath.Join(dir, "missing")))
	assert.True(t, Missing(filepath.Join(dir, "no-dir", "missing")))
}

func TestDirEmpty(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	afile := filepath.Join(dir, "afile")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "populated/entry"), Dir))
	require.NoError(t, os.WriteFile(afile, nil, File))

	assert.True(t, DirEmpty(filepath.Join(dir, "missing")), "a missing dir counts as empty")
	assert.True(t, DirEmpty(filepath.Join(dir, "no-dir", "missing")))
	assert.True(t, DirEmpty(empty))
	assert.False(t, DirEmpty(filepath.Join(dir, "populated")))
	assert.False(t, DirEmpty(dir), "any entry counts")
	assert.False(t, DirEmpty(afile), "a file reads as full")
}

func TestDirs_Present(t *testing.T) {
	dir := statTree(t)

	tests := []struct {
		name string
		dirs []string
		want []string
	}{
		{"all present, in order", []string{"present", "present/nested"}, []string{"present", "present/nested"}},
		{"absent drops out", []string{"missing", "present"}, []string{"present"}},
		{"a file doesn't count", []string{"afile", "present"}, []string{"present"}},
		{"nothing present", []string{"missing", "also-missing"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, DirsPresent(dir, tt.dirs))
		})
	}
}

func TestFiles_Present(t *testing.T) {
	dir := statTree(t)

	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{"present stays, absent drops out", []string{"missing", "afile"}, []string{"afile"}},
		{"a dir doesn't count", []string{"present", "afile"}, []string{"afile"}},
		{"nothing present", []string{"missing", "present"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, FilesPresent(dir, tt.paths))
		})
	}
}

func TestPaths_Present(t *testing.T) {
	dir := statTree(t)

	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{"all present, in order", []string{"present", "afile", "present/nested"}, []string{"present", "afile", "present/nested"}},
		{"absent drops out", []string{"missing", "present"}, []string{"present"}},
		{"nothing present", []string{"missing", "also-missing"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, PathsPresent(dir, tt.paths))
		})
	}
}

func TestPickLayer(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	require.NoError(t, os.WriteFile(first, nil, File))
	require.NoError(t, os.WriteFile(second, nil, File))

	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{"first present wins", []string{first, second}, first},
		{"absent falls through", []string{filepath.Join(dir, "missing"), second}, second},
		{"nothing present", []string{filepath.Join(dir, "missing"), filepath.Join(dir, "also-missing")}, ""},
		{"no paths", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, PickLayer(tt.paths...))
		})
	}
}

func TestIsSymlinkTo(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(target, link))
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, File))

	assert.True(t, IsSymlinkTo(link, target))
	assert.False(t, IsSymlinkTo(link, filepath.Join(dir, "elsewhere")), "a symlink elsewhere")
	assert.False(t, IsSymlinkTo(file, target), "a regular file")
	assert.False(t, IsSymlinkTo(filepath.Join(dir, "missing"), target), "a missing path")
}

func TestSafeSymlink(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(t *testing.T, dir string) string // writes the pre-state, returns the path to link
		target     string                                // the symlink's target
		err        bool                                  // whether the link errs
		createdDir string                                // non-empty: dir the link creates, asserted with Dir perms
	}{
		{
			name:       "creates the parent dir",
			setup:      func(_ *testing.T, dir string) string { return filepath.Join(dir, "missing/parent/link") },
			target:     "missing/target",
			createdDir: "missing/parent",
		},
		{
			name: "errs when the path exists",
			setup: func(t *testing.T, dir string) string {
				path := filepath.Join(dir, "file")
				require.NoError(t, os.WriteFile(path, nil, File))
				return path
			},
			target: "target",
			err:    true,
		},
		{
			name: "errs when the parent is a file",
			setup: func(t *testing.T, dir string) string {
				parent := filepath.Join(dir, "afile")
				require.NoError(t, os.WriteFile(parent, nil, File))
				return filepath.Join(parent, "link")
			},
			target: "target",
			err:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := tt.setup(t, dir)

			err := SafeSymlink(path, tt.target)
			if tt.err {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			assert.True(t, IsSymlinkTo(path, tt.target), "the symlink is created at the path")

			if tt.createdDir != "" {
				created, err := os.Stat(filepath.Join(dir, tt.createdDir))
				require.NoError(t, err)
				assert.Equal(t, Dir, created.Mode().Perm())
			}
		})
	}
}

func TestSafeWriteFile(t *testing.T)   { testWriteFile(t, SafeWriteFile) }
func TestAtomicWriteFile(t *testing.T) { testWriteFile(t, AtomicWriteFile) }

// testWriteFile runs the writers' shared contract: File perms, parent-dir creation and
// overwrite, no leftovers in the target dir
func testWriteFile(t *testing.T, write func(path string, body []byte) error) {
	tests := []struct {
		name       string
		setup      func(t *testing.T, dir string) string // writes the pre-state, returns the path to write
		body       string
		err        bool   // whether the write errs
		createdDir string // non-empty: dir the write creates, asserted with Dir perms
	}{
		{
			name:       "creates the parent dir",
			setup:      func(_ *testing.T, dir string) string { return filepath.Join(dir, "missing/parent/file") },
			body:       "body",
			createdDir: "missing/parent",
		},
		{
			name: "overwrites an existing file",
			setup: func(t *testing.T, dir string) string {
				path := filepath.Join(dir, "file")
				require.NoError(t, os.WriteFile(path, []byte("old"), File))
				return path
			},
			body: "new",
		},
		{
			name: "errs when the parent is a file",
			setup: func(t *testing.T, dir string) string {
				parent := filepath.Join(dir, "afile")
				require.NoError(t, os.WriteFile(parent, nil, File))
				return filepath.Join(parent, "file")
			},
			body: "body",
			err:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := tt.setup(t, dir)

			err := write(path, []byte(tt.body))
			if tt.err {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			body, err := os.ReadFile(path) // #nosec G304 -- the test's own path
			require.NoError(t, err)
			assert.Equal(t, tt.body, string(body))

			file, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, File, file.Mode().Perm(), "the temp file's 0600 does not leak")

			if tt.createdDir != "" {
				created, err := os.Stat(filepath.Join(dir, tt.createdDir))
				require.NoError(t, err)
				assert.Equal(t, Dir, created.Mode().Perm())
			}

			// no temp file is left behind for a globbing reader to trip on
			entries, err := os.ReadDir(filepath.Dir(path))
			require.NoError(t, err)
			assert.Len(t, entries, 1, "only the written file remains")
		})
	}
}

func TestClearDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir")

	// a missing dir is already clean
	require.NoError(t, ClearDir(dir))

	require.NoError(t, SafeWriteFile(filepath.Join(dir, "file"), nil))
	require.NoError(t, SafeWriteFile(filepath.Join(dir, "sub/nested"), nil))

	require.NoError(t, ClearDir(dir))

	require.True(t, Present(dir), "the dir itself stays")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestExpandHome(t *testing.T) {
	assert.Equal(t, "/home/me/x", ExpandHome("~/x", "/home/me"))
	assert.Equal(t, "/home/me/x/y", ExpandHome("~/x/y", "/home/me"))
	assert.Equal(t, "/abs/x", ExpandHome("/abs/x", "/home/me"))
	assert.Equal(t, "relative/x", ExpandHome("relative/x", "/home/me"))
	assert.Equal(t, "~x", ExpandHome("~x", "/home/me"), "only the ~/ prefix resolves")
}

func TestPruneImplied(t *testing.T) {
	tests := []struct {
		name string
		dirs []string
		want []string
	}{
		{
			name: "a deeper dir implies its ancestors",
			dirs: []string{"/a", "/a/b", "/a/b/c"},
			want: []string{"/a/b/c"},
		},
		{
			name: "deeper siblings imply their shared ancestors, unrelated dirs stay",
			dirs: []string{
				"/home/x/.config/mycli", "/home/x/.config/mycli/sub", "/home/x/.config/mycli/sub/deep",
				"/home/x/.other", "/home/x/.zcode/v2",
			},
			want: []string{"/home/x/.config/mycli/sub/deep", "/home/x/.other", "/home/x/.zcode/v2"},
		},
		{
			name: "a string prefix is not a path prefix",
			dirs: []string{"/a/b", "/a/bc"},
			want: []string{"/a/b", "/a/bc"},
		},
		{
			name: "a string-prefix sibling between an ancestor and its deeper dir doesn't save the ancestor",
			dirs: []string{"/a", "/a-b", "/a/x"},
			want: []string{"/a-b", "/a/x"},
		},
		{
			name: "a string-prefix sibling of a kept dir is kept too",
			dirs: []string{"/a/x", "/a/x!", "/a/y"},
			want: []string{"/a/x", "/a/x!", "/a/y"},
		},
		{
			name: "duplicates drop around implied dirs",
			dirs: []string{"/a", "/a", "/a/b", "/a/b", "/a/c", "/a/c"},
			want: []string{"/a/b", "/a/c"},
		},
		{
			name: "a lone dir returns as-is",
			dirs: []string{"/a/b"},
			want: []string{"/a/b"},
		},
		{"no dirs", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PruneImplied(tt.dirs)
			assert.Equal(t, tt.want, got)
			assert.True(t, slices.IsSorted(got), "the output stays sorted")
		})
	}
}

func TestBlockedCloser(t *testing.T) {
	wc := BlockedCloser(os.Stdout)
	require.NoError(t, wc.Close(), "the no-op Close never fails")
}

// statTree writes a dir holding a nested dir and a file, for the present filters
func statTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "present/nested"), Dir))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "afile"), nil, File))
	return dir
}
