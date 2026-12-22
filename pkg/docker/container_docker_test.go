//go:build docker

package docker

import (
	"testing"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestContainerClean(t *testing.T) {
	ctxD := dock.TestCtxD(t)

	otherDir, otherName, _ := testProject(t)
	otherID := startTestDevbox(t, ctxD, otherDir, otherName)

	projectDir, name, vncName := testProject(t)
	runningID := startTestDevbox(t, ctxD, projectDir, name)
	stoppedID := startTestDevbox(t, ctxD, projectDir, vncName)
	require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, stoppedID, container.StopOptions{Signal: "SIGKILL"}))

	deleted, err := ContainerClean(ctxD, projectDir)
	require.NoError(t, err)
	assert.Equal(t, []string{name, vncName}, deleted)
	for _, id := range []string{runningID, stoppedID} {
		_, err := ctxD.D.ContainerInspect(ctxD.Ctx, id)
		require.ErrorIs(t, err, errdefs.ErrNotFound)
	}

	deleted, err = ContainerClean(ctxD, projectDir)
	require.NoError(t, err)
	assert.Empty(t, deleted)

	other, err := ctxD.D.ContainerInspect(ctxD.Ctx, otherID)
	require.NoError(t, err)
	assert.True(t, other.State.Running)
}
