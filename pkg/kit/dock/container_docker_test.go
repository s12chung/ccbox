//go:build docker

package dock

import (
	"io"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/require"
)

func startTestContainer(t *testing.T, ctxD *CtxD, config *container.Config, hostConfig *container.HostConfig) string {
	t.Helper()
	id := testContainerRand(t, ctxD, config, hostConfig)
	require.NoError(t, ctxD.D.ContainerStart(ctxD.Ctx, id, container.StartOptions{}))
	return id
}

func testStdin(t *testing.T, ctxD *CtxD, id string) io.Writer {
	t.Helper()
	stdin, err := ctxD.D.ContainerAttach(ctxD.Ctx, id, container.AttachOptions{Stream: true, Stdin: true})
	require.NoError(t, err)
	t.Cleanup(stdin.Close)
	return stdin.Conn
}
