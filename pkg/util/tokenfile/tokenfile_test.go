package tokenfile

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
)

func TestHold_Rotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "token")
	var previous string
	for range 2 {
		token, lock, err := Hold(path)
		require.NoError(t, err)
		assert.True(t, flock.Held(path))

		data, err := os.ReadFile(path) // #nosec G304 -- the test's own file
		require.NoError(t, err)
		assert.Equal(t, string(data), token)
		assert.NotEqual(t, token, previous)

		secret, err := base64.RawURLEncoding.Strict().DecodeString(token)
		require.NoError(t, err)
		assert.Len(t, secret, 32)

		require.NoError(t, lock.Release())
		assert.False(t, flock.Held(path))
		previous = token
	}
}

func TestHold_BlockedPath(t *testing.T) {
	_, _, err := Hold(t.TempDir())
	require.Error(t, err)
}
