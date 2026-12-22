//go:build docker

package docker

import (
	"crypto/rand"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestDevboxStatuses(t *testing.T) {
	testutil.Home(t)
	ctxD := dock.TestCtxD(t)
	projectDir, name, vncName := testProject(t)
	startTestDevbox(t, ctxD, t.TempDir(), "ccbox-test-"+rand.Text())

	t.Run("NoVariants", func(t *testing.T) {
		statuses, err := DevboxStatuses(ctxD, projectDir)
		require.NoError(t, err)
		assert.Empty(t, statuses)
	})
	t.Run("ProjectVariants", func(t *testing.T) {
		startTestDevbox(t, ctxD, projectDir, name)
		id := startTestDevbox(t, ctxD, projectDir, vncName)
		require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, id, container.StopOptions{Signal: "SIGKILL"}))

		noop := func() error { return nil }
		leave, err := flock.MultiFlock{Dir: HoldersDir(name)}.Join(noop, noop, nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, leave()) })

		statuses, err := DevboxStatuses(ctxD, projectDir)
		require.NoError(t, err)
		assert.Equal(t, []DevboxStatus{
			{Name: name, State: "running", Execs: 1},
			{Name: vncName, State: "exited"},
		}, statuses)
	})
}
