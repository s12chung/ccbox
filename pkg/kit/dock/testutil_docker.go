//go:build docker

package dock

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/term"
)

// TestCtxD opens a Docker client with a bounded context for the test.
func TestCtxD(t *testing.T) *CtxD {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)

	ctxD, err := NewCtxD(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ctxD.D.Close()) })
	return ctxD
}

// TestCtxDWithCancel shares the client but lets the test cancel just the child context.
func TestCtxDWithCancel(t *testing.T, ctxD *CtxD) (*CtxD, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctxD.Ctx)
	t.Cleanup(cancel)
	return &CtxD{Ctx: ctx, D: ctxD.D}, cancel
}

// TestBusyBox uses the BusyBox 1.37.0 multi-arch index. Prefetch with `docker pull <ref>`.
func TestBusyBox(t *testing.T, ctxD *CtxD) string {
	t.Helper()
	const ref = "busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028"
	_, err := ctxD.D.ImageInspect(ctxD.Ctx, ref)
	if !errdefs.IsNotFound(err) {
		require.NoError(t, err)
		return ref
	}

	pull, err := ctxD.D.ImagePull(ctxD.Ctx, ref, image.PullOptions{})
	require.NoError(t, err)
	defer func() { require.NoError(t, pull.Close()) }()
	require.NoError(t, term.DisplayProgress(pull))
	return ref
}

// TestImage commits a disposable image and returns its ID.
func TestImage(t *testing.T, ctxD *CtxD, tag string, config *container.Config) string {
	t.Helper()
	id := testContainerRand(t, ctxD, config, &container.HostConfig{NetworkMode: "none"})
	return CommitTestImage(t, ctxD, id, tag)
}

// CommitTestImage commits a prepared test container and registers image removal.
func CommitTestImage(t *testing.T, ctxD *CtxD, id, tag string) string {
	t.Helper()
	// Commit to get a new ID. Retagging the base image would make unrelated
	// containers count as users of the test image.
	img, err := ctxD.D.ContainerCommit(ctxD.Ctx, id, container.CommitOptions{Reference: tag})
	require.NoError(t, err)
	SafeRemoveTestImage(t, ctxD, img.ID)
	return img.ID
}

// SafeRemoveTestImage registers removal of a test image by ID or tag.
func SafeRemoveTestImage(t *testing.T, ctxD *CtxD, ref string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := ctxD.D.ImageRemove(ctx, ref, image.RemoveOptions{})
		if !errdefs.IsNotFound(err) {
			require.NoError(t, err)
		}
	})
}

func testContainerRand(t *testing.T, ctxD *CtxD, config *container.Config, hostConfig *container.HostConfig) string {
	t.Helper()
	return TestContainer(t, ctxD, "ccbox-test-"+rand.Text(), config, hostConfig)
}

// TestContainer creates a stopped container and registers its removal.
func TestContainer(t *testing.T, ctxD *CtxD, name string, config *container.Config, hostConfig *container.HostConfig) string {
	t.Helper()
	if config.Labels == nil {
		config.Labels = make(map[string]string)
	}
	config.Labels["ccbox.test.run"] = name

	resp, err := ctxD.D.ContainerCreate(ctxD.Ctx, config, hostConfig, nil, nil, name)
	require.NoError(t, err)
	SafeRemoveTestContainer(t, ctxD, resp.ID)
	return resp.ID
}

// SafeRemoveTestContainer registers removal of a test container by ID or name.
func SafeRemoveTestContainer(t *testing.T, ctxD *CtxD, idOrName string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := ctxD.D.ContainerRemove(ctx, idOrName, container.RemoveOptions{Force: true})
		if !errdefs.IsNotFound(err) {
			require.NoError(t, err)
		}
	})
}
