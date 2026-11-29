package prompt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/util/osutil"
)

func TestLoadConfirm(t *testing.T) {
	t.Run("missing file is nothing confirmed", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())

		c, err := loadConfirm()
		require.NoError(t, err)
		assert.Empty(t, c.ProjectDirs)
	})

	t.Run("reads the recorded dirs", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		var recorded confirm
		require.NoError(t, recorded.saveProjectDir("/repo/a"))
		require.NoError(t, recorded.saveProjectDir("/repo/b"))

		c, err := loadConfirm()
		require.NoError(t, err)
		assert.Equal(t, []string{"/repo/a", "/repo/b"}, c.ProjectDirs)
	})

	t.Run("broken json errors", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		require.NoError(t, os.MkdirAll(filepath.Dir(confirmPath()), osutil.Dir))
		require.NoError(t, os.WriteFile(confirmPath(), []byte("{"), osutil.File))

		_, err := loadConfirm()
		require.Error(t, err)
	})
}

func TestConfirmExec(t *testing.T) {
	t.Run("headless or yes proceeds", func(t *testing.T) {
		require.NoError(t, ConfirmExec(true))
		stubRun(t, pick.YesNo(true), nil)
		require.NoError(t, ConfirmExec(true))
	})

	t.Run("no fresh seed skips the ask", func(t *testing.T) {
		stubRun(t, pick.YesNo(false), assert.AnError) // would error if asked
		require.NoError(t, ConfirmExec(false))
	})

	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "no is declined", wantErr: ErrDeclined},
		{name: "quit is declined", err: pick.ErrCanceled, wantErr: ErrDeclined},
		{name: "run error is", err: os.ErrPermission, wantErr: os.ErrPermission},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubRun(t, pick.YesNo(false), tt.err)
			require.ErrorIs(t, ConfirmExec(true), tt.wantErr)
		})
	}
}
