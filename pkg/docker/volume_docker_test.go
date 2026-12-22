//go:build docker

package docker

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func testVolume(t *testing.T, ctxD *dock.CtxD, projectDir, name string) {
	t.Helper()
	labels := defaultLabels(projectDir)
	labels["ccbox.test.run"] = name
	_, err := ctxD.D.VolumeCreate(ctxD.Ctx, volume.CreateOptions{Name: name, Labels: labels})
	require.NoError(t, err)
	cleanupTestVolume(t, ctxD, name)
}

func cleanupTestVolume(t *testing.T, ctxD *dock.CtxD, name string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := ctxD.D.VolumeRemove(ctx, name, false)
		if !errdefs.IsNotFound(err) {
			require.NoError(t, err)
		}
	})
}

func TestVolumeStatuses(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	otherDir, otherName, _ := testProject(t)
	testVolume(t, ctxD, otherDir, otherName)

	projectDir, name, _ := testProject(t)
	cache, empty := name+"-cache", name+"-empty"
	testVolume(t, ctxD, projectDir, empty)
	testVolume(t, ctxD, projectDir, cache)
	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image: dock.TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-ec", "echo hello > /cache/data"},
	}, &container.HostConfig{NetworkMode: "none", Binds: []string{cache + ":/cache"}})
	require.NoError(t, dock.RunToExit(ctxD, id, io.Discard))

	// Docker can share a concurrent disk-usage scan that predates the write.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		statuses, err := VolumeStatuses(ctxD, VolumeOptions{ProjectDir: projectDir})
		require.NoError(c, err)
		require.Len(c, statuses, 2)
		assert.Equal(c, cache, statuses[0].Name)
		assert.Equal(c, empty, statuses[1].Name)
		assert.GreaterOrEqual(c, statuses[1].Size, int64(0))
		assert.Greater(c, statuses[0].Size, statuses[1].Size)
	}, 5*time.Second, 50*time.Millisecond)
}

func TestVolumeClean_BusyVolume(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	otherDir, otherName, _ := testProject(t)
	testVolume(t, ctxD, otherDir, otherName)

	projectDir, name, _ := testProject(t)
	busy, free := name+"-busy", name+"-free"
	testVolume(t, ctxD, projectDir, busy)
	testVolume(t, ctxD, projectDir, free)
	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image: dock.TestBusyBox(t, ctxD),
	}, &container.HostConfig{NetworkMode: "none", Binds: []string{busy + ":/data"}})

	opts := VolumeOptions{ProjectDir: projectDir}
	deleted, err := VolumeClean(ctxD, opts)
	require.ErrorIs(t, err, errdefs.ErrConflict)
	require.Len(t, deleted, 1)
	assert.Equal(t, free, deleted[0].Name)
	_, err = ctxD.D.VolumeInspect(ctxD.Ctx, free)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	_, err = ctxD.D.VolumeInspect(ctxD.Ctx, busy)
	require.NoError(t, err)

	require.NoError(t, ctxD.D.ContainerRemove(ctxD.Ctx, id, container.RemoveOptions{}))
	deleted, err = VolumeClean(ctxD, opts)
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Equal(t, busy, deleted[0].Name)
	_, err = ctxD.D.VolumeInspect(ctxD.Ctx, busy)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	_, err = ctxD.D.VolumeInspect(ctxD.Ctx, otherName)
	require.NoError(t, err)
}
