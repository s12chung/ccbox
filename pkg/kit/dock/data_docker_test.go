//go:build docker

package dock

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runTestContainerToExit(t *testing.T, ctxD *CtxD, script string, binds ...string) string {
	t.Helper()
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-ec", script},
	}, &container.HostConfig{NetworkMode: "none", Binds: binds})
	status, errs := ctxD.D.ContainerWait(ctxD.Ctx, id, container.WaitConditionNotRunning)
	select {
	case result := <-status:
		require.Zero(t, result.StatusCode)
	case err := <-errs:
		t.Fatal(err)
	}
	return id
}

func TestCopyFileFrom(t *testing.T) {
	ctxD := TestCtxD(t)
	id := runTestContainerToExit(t, ctxD, `printf 'a\000\377\n' > /tmp/data && touch /tmp/empty`)

	t.Run("Binary", func(t *testing.T) {
		got, err := CopyFileFrom(ctxD, id, "/tmp/data")
		require.NoError(t, err)
		assert.Equal(t, []byte{'a', 0, 0xff, '\n'}, got)
	})
	t.Run("Empty", func(t *testing.T) {
		got, err := CopyFileFrom(ctxD, id, "/tmp/empty")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("Missing", func(t *testing.T) {
		got, err := CopyFileFrom(ctxD, id, "/tmp/missing")
		require.ErrorIs(t, err, errdefs.ErrNotFound)
		assert.Nil(t, got)
	})
}

func TestCopyDirFrom(t *testing.T) {
	ctxD := TestCtxD(t)
	id := runTestContainerToExit(t, ctxD, `
		mkdir -p /tmp/tree/nested /tmp/tree/empty
		printf root > /tmp/tree/data
		printf '\000\377' > /tmp/tree/nested/data
		ln -s data /tmp/tree/link
	`)

	t.Run("Nested", func(t *testing.T) {
		got, err := CopyDirFrom(ctxD, id, "/tmp/tree")
		require.NoError(t, err)
		assert.Equal(t, map[string][]byte{
			"data":        []byte("root"),
			"nested/data": {0, 0xff},
		}, got)
	})
	t.Run("Empty", func(t *testing.T) {
		got, err := CopyDirFrom(ctxD, id, "/tmp/tree/empty")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("Missing", func(t *testing.T) {
		got, err := CopyDirFrom(ctxD, id, "/tmp/missing")
		require.ErrorIs(t, err, errdefs.ErrNotFound)
		assert.Nil(t, got)
	})
}

func testVolumeName(t *testing.T, ctxD *CtxD) string {
	t.Helper()
	name := "ccbox-test-" + rand.Text()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Removal must succeed without forcing: no helper may still hold the volume.
		err := ctxD.D.VolumeRemove(ctx, name, false)
		if !errdefs.IsNotFound(err) {
			require.NoError(t, err)
		}
	})
	return name
}

func testVolume(t *testing.T, ctxD *CtxD) *volume.Volume {
	t.Helper()
	name := testVolumeName(t, ctxD)
	vol, err := ctxD.D.VolumeCreate(ctxD.Ctx, volume.CreateOptions{
		Name:   name,
		Labels: map[string]string{"ccbox.test.run": name},
	})
	require.NoError(t, err)
	return &vol
}

func TestVolumeSizes(t *testing.T) {
	ctxD := TestCtxD(t)
	data, other := testVolume(t, ctxD), testVolume(t, ctxD)
	missing := &volume.Volume{Name: "ccbox-missing-" + rand.Text()}
	runTestContainerToExit(t, ctxD, `echo hello > /data/file`, data.Name+":/data")

	// Docker can share a concurrent disk-usage scan that predates the write.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		sizes, err := VolumeSizes(ctxD, []*volume.Volume{data, missing})
		require.NoError(c, err)
		assert.Positive(c, sizes[data.Name])
		assert.Equal(c, int64(-1), sizes[missing.Name])
		assert.NotContains(c, sizes, other.Name)
	}, 5*time.Second, 50*time.Millisecond)
}

func TestEnsureOwnedVolumes(t *testing.T) {
	ctxD := TestCtxD(t)
	image := TestBusyBox(t, ctxD)
	existing, fresh := testVolume(t, ctxD), testVolumeName(t, ctxD)
	runTestContainerToExit(t, ctxD, `chown 101:102 /old; echo keep > /old/data`, existing.Name+":/old")

	const check = `
		test "$(stat -c %u:%g /old)" = 101:102
		test "$(stat -c %u:%g /new)" = 201:202
		test "$(cat /old/data)" = keep
	`
	binds := []string{existing.Name + ":/old", fresh + ":/new"}

	// Both cases need the initial ownership so the repeat case can run on its own.
	labels := map[string]string{"ccbox.test.run": fresh}
	vols := []OwnedVolume{{Name: existing.Name}, {Name: fresh, Labels: labels}}
	require.NoError(t, EnsureOwnedVolumes(ctxD, image, Ownership{UID: "201", GID: "202"}, vols))

	t.Run("OnlyFreshVolumeChowned", func(t *testing.T) {
		vol, err := ctxD.D.VolumeInspect(ctxD.Ctx, fresh)
		require.NoError(t, err)
		assert.Equal(t, labels, vol.Labels)
		runTestContainerToExit(t, ctxD, check, binds...)
	})
	t.Run("RepeatPreservesOwnershipAndData", func(t *testing.T) {
		runTestContainerToExit(t, ctxD, `echo saved > /new/data`, fresh+":/new")

		require.NoError(t, EnsureOwnedVolumes(ctxD, image, Ownership{UID: "301", GID: "302"}, vols))
		runTestContainerToExit(t, ctxD, check+`test "$(cat /new/data)" = saved`, binds...)
	})
}
