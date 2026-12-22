//go:build docker

package docker

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func testMiseImage(t *testing.T, ctxD *dock.CtxD, fixtures string) string {
	t.Helper()
	projectDir, name, _ := testProject(t)
	const install = `
		mkdir -p /usr/local/bin
		cp /fixtures/mise.sh /usr/local/bin/mise
		chmod +x /usr/local/bin/mise
	`
	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image: dock.TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-ec", install},
	}, &container.HostConfig{
		NetworkMode: "none",
		Binds:       []string{NewBind(fixtures, "/fixtures").ReadOnly().spec()},
	})
	require.NoError(t, dock.RunToExit(ctxD, id, io.Discard))
	return dock.CommitTestImage(t, ctxD, id, ImageFor(projectDir, false))
}

func TestGenerateMiseLock(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	fixtures, err := filepath.Abs("testdata")
	require.NoError(t, err)
	image := testMiseImage(t, ctxD, fixtures)
	configPath := filepath.Join(fixtures, "mise.toml")

	generate := func(args ...string) (MiseLock, error) {
		return GenerateMiseLock(ctxD, MiseLockOptions{Image: image, ConfigPath: configPath, Args: args})
	}

	t.Run("LockAndSidecars", func(t *testing.T) {
		result, err := generate("--bump")
		require.NoError(t, err)

		// The fake mise records its inputs in the returned lockfile.
		want, err := os.ReadFile("testdata/TestGenerateMiseLock.golden")
		require.NoError(t, err)
		assert.Equal(t, string(want), string(result.Lock))
		assert.Equal(t, map[string][]byte{"npm/node.lock": []byte("dependencies\n")}, result.Sidecars)
	})
	t.Run("NoSidecars", func(t *testing.T) {
		result, err := generate("--no-sidecars")
		require.NoError(t, err)
		assert.NotEmpty(t, result.Lock)
		assert.Equal(t, map[string][]byte{}, result.Sidecars)
	})
	t.Run("DryRun", func(t *testing.T) {
		result, err := GenerateMiseLock(ctxD, MiseLockOptions{Image: image, ConfigPath: configPath, DryRun: true})
		require.NoError(t, err)
		assert.Equal(t, MiseLock{}, result)
	})
	t.Run("CommandFailure", func(t *testing.T) {
		_, err := generate("--fail")
		require.ErrorContains(t, err, "resolution failed")
	})
	t.Run("MissingLockfile", func(t *testing.T) {
		_, err := generate("--no-lock")
		require.ErrorContains(t, err, "mise lock wrote no lockfile")
		require.ErrorContains(t, err, "nothing written")
	})
}
