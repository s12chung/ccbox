package prompt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/models/modelset"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/size"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.MainHome(m, func() {
		modelset.SetUserConfigDir(userdir.ConfigDir()) // the dir cached at init, before HOME moved
		// the embedded clis alone — a fresh user's set
		cli.Load()
	}))
}

func TestProjectDirSize(t *testing.T) {
	dir := t.TempDir()

	// stubDirOver pins dirOver's answer for ProjectDirSize
	stubDirOver := func(t *testing.T, over bool) {
		t.Helper()
		dirOver = func(string, int64) (bool, error) { return over, nil }
		t.Cleanup(func() { dirOver = size.DirOver })
	}
	// confirmed reads the recorded dirs
	confirmed := func(t *testing.T) map[string]bool {
		t.Helper()
		c, err := confirmProjectDir()
		require.NoError(t, err)
		return c.ProjectDirs
	}
	// recordDir pre-records dir, like a past run's yes
	recordDir := func(t *testing.T, dir string) {
		t.Helper()
		c, err := confirmProjectDir()
		require.NoError(t, err)
		require.NoError(t, c.saveProjectDir(dir))
	}

	t.Run("under limit passes quietly and is recorded", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, false)
		testutil.Stdin(t, "n\n") // a prompt would read this no and abort

		require.NoError(t, ProjectDirSize(dir))
		assert.True(t, confirmed(t)[dir])
	})

	t.Run("yes is recorded", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, true)
		testutil.Stdin(t, "y\n")

		require.NoError(t, ProjectDirSize(dir))
		assert.True(t, confirmed(t)[dir])
	})

	t.Run("recorded yes passes quietly", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, true)
		recordDir(t, dir)
		testutil.Stdin(t, "n\n") // a prompt would read this no and abort

		require.NoError(t, ProjectDirSize(dir))
	})

	t.Run("no aborts", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, true)
		testutil.Stdin(t, "n\n")

		err := ProjectDirSize(dir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "wasn't confirmed")
		assert.Contains(t, err.Error(), "~/.ccbox/tmp/confirmed-project-dirs.json")
	})

	t.Run("eof reads as no", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, true)
		testutil.Stdin(t, "")

		require.Error(t, ProjectDirSize(dir))
	})

	t.Run("broken confirmation record errors", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		stubDirOver(t, true)
		require.NoError(t, os.MkdirAll(filepath.Dir(projectDirConfirmPath()), osutil.Dir))
		require.NoError(t, os.WriteFile(projectDirConfirmPath(), []byte("{"), osutil.File))

		require.Error(t, ProjectDirSize(dir))
	})

	t.Run("sizing error propagates", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		dirOver = func(string, int64) (bool, error) { return false, os.ErrPermission }
		t.Cleanup(func() { dirOver = size.DirOver })

		require.ErrorIs(t, ProjectDirSize(dir), os.ErrPermission)
	})
}

func TestProjectDirConfirmPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	assert.Equal(t, filepath.Join(userdir.Tmp(), "confirmed-project-dirs.json"), projectDirConfirmPath())
}

func TestConfirmProjectDir(t *testing.T) {
	t.Run("missing file is nothing confirmed", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())

		c, err := confirmProjectDir()
		require.NoError(t, err)
		assert.Empty(t, c.ProjectDirs)
	})

	t.Run("reads the recorded dirs", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		var recorded projectDirConfirm
		require.NoError(t, recorded.saveProjectDir("/repo/a"))
		require.NoError(t, recorded.saveProjectDir("/repo/b"))

		c, err := confirmProjectDir()
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"/repo/a": true, "/repo/b": true}, c.ProjectDirs)
		assert.FileExists(t, projectDirConfirmPath())
	})

	t.Run("array format errors", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		require.NoError(t, os.MkdirAll(filepath.Dir(projectDirConfirmPath()), osutil.Dir))
		require.NoError(t, os.WriteFile(projectDirConfirmPath(), []byte(`{"project_dirs":["/repo"]}`), osutil.File))

		_, err := confirmProjectDir()
		require.Error(t, err)
	})

	t.Run("broken json errors", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		require.NoError(t, os.MkdirAll(filepath.Dir(projectDirConfirmPath()), osutil.Dir))
		require.NoError(t, os.WriteFile(projectDirConfirmPath(), []byte("{"), osutil.File))

		_, err := confirmProjectDir()
		require.Error(t, err)
	})
}

func TestHarnessCLI(t *testing.T) {
	clis := []cli.CLI{{PkgInfo: pkginfo.PkgInfo{Name: "pi"}}}

	t.Run("picked name is returned", func(t *testing.T) {
		stubRun(t, cliModel{clis[0]}, nil)

		name, err := HarnessCLI(clis)
		require.NoError(t, err)
		assert.Equal(t, "pi", name)
	})

	t.Run("no picker answer errors", func(t *testing.T) {
		stubRun(t, cliModel{}, nil)

		_, err := HarnessCLI(clis)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no harness CLI selected")
	})
}

// stubRun pins runFn's answer into its one response pointer
func stubRun[A any](t *testing.T, answer A, err error) {
	t.Helper()
	runFn = func(_ pick.Runner, ptrs ...any) error {
		p, ok := ptrs[0].(*A)
		require.True(t, ok)
		*p = answer
		return err
	}
	t.Cleanup(func() { runFn = pick.Runner.Run })
}
