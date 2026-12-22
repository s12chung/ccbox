//go:build docker

package docker

import (
	"crypto/rand"
	"testing"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// Keep the project path short because ImageFor embeds it in the tag.
func testImageProject() (string, string, string) {
	dir := "/ccbox-test-" + rand.Text()
	return dir, ImageFor(dir, false), ImageFor(dir, true)
}

func createImage(t *testing.T, ctxD *dock.CtxD, projectDir, tag string) string {
	t.Helper()
	return dock.TestImage(t, ctxD, tag, &container.Config{
		Image:  dock.TestBusyBox(t, ctxD),
		Labels: defaultLabels(projectDir),
	})
}

func createUsedImage(t *testing.T, ctxD *dock.CtxD, projectDir, tag string) string {
	t.Helper()
	id := createImage(t, ctxD, projectDir, tag)
	dock.TestContainer(t, ctxD, "ccbox-test-"+rand.Text(), &container.Config{
		Image: id,
	}, &container.HostConfig{NetworkMode: "none"})
	return id
}

func TestImageStatuses(t *testing.T) {
	ctxD := dock.TestCtxD(t)

	otherDir, otherTag, _ := testImageProject()
	createImage(t, ctxD, otherDir, otherTag)

	projectDir, tag, _ := testImageProject()
	opts := ImageOptions{ProjectDir: projectDir}

	t.Run("Unused", func(t *testing.T) {
		id := createImage(t, ctxD, projectDir, tag)

		statuses, err := ImageStatuses(ctxD, opts)
		require.NoError(t, err)
		assert.Equal(t, []ImageStatus{{ID: id, Tags: []string{tag}}}, statuses)
	})
	t.Run("InUse", func(t *testing.T) {
		id := createUsedImage(t, ctxD, projectDir, tag)

		statuses, err := ImageStatuses(ctxD, opts)
		require.NoError(t, err)
		assert.Equal(t, []ImageStatus{{ID: id, Tags: []string{tag}, SkipReason: "in use"}}, statuses)
	})
}

func TestImageClean(t *testing.T) {
	ctxD := dock.TestCtxD(t)

	projectDir, unusedTag, inUseTag := testImageProject()
	unrelatedTag := "ccbox-test:" + rand.Text()
	createImage(t, ctxD, projectDir, unrelatedTag)

	otherDir, otherTag, _ := testImageProject()
	createImage(t, ctxD, otherDir, otherTag)

	createUsedImage(t, ctxD, projectDir, inUseTag)
	unusedID := createImage(t, ctxD, projectDir, unusedTag)

	deleted, err := ImageClean(ctxD, ImageOptions{ProjectDir: projectDir})
	require.NoError(t, err)
	assert.Equal(t, []ImageStatus{{ID: unusedID, Tags: []string{unusedTag}}}, deleted)
	_, err = ctxD.D.ImageInspect(ctxD.Ctx, unusedID)
	require.ErrorIs(t, err, errdefs.ErrNotFound)

	for _, tag := range []string{inUseTag, unrelatedTag, otherTag} {
		_, err := ctxD.D.ImageInspect(ctxD.Ctx, tag)
		require.NoError(t, err, tag)
	}
}
