package permsutil

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewPathPerms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "path")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	require.NoError(t, os.Chmod(path, 0o762)) //nolint:gosec // permission fixture
	info, err := os.Stat(path)
	require.NoError(t, err)
	stat, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)

	perms, err := NewPathPerms(path)

	require.NoError(t, err)
	assert.Equal(t, stat.Uid, perms.UID)
	assert.Equal(t, stat.Gid, perms.GID)
	assert.True(t, perms.IsGroupWritable)
	assert.True(t, perms.IsWorldWritable)
}
