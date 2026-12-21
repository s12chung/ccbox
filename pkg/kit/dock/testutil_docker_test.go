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

func testCtxD(t *testing.T) *CtxD {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)

	ctxD, err := NewCtxD(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ctxD.D.Close()) })
	return ctxD
}

// testBusyBox uses the BusyBox 1.37.0 multi-arch index. Prefetch with `docker pull <ref>`.
func testBusyBox(t *testing.T, ctxD *CtxD) string {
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

func testContainer(t *testing.T, ctxD *CtxD, config *container.Config, hostConfig *container.HostConfig) string {
	t.Helper()
	name := "ccbox-test-" + rand.Text()
	if config.Labels == nil {
		config.Labels = make(map[string]string)
	}
	config.Labels["ccbox.test.run"] = name

	resp, err := ctxD.D.ContainerCreate(ctxD.Ctx, config, hostConfig, nil, nil, name)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, ctxD.D.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true}))
	})
	return resp.ID
}
