//go:build docker

package docker

import (
	"crypto/rand"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func testProject(t *testing.T) (string, string, string) {
	t.Helper()
	name := "ccbox-test-" + rand.Text()
	return t.TempDir(), name, name + "-vnc"
}

func startTestDevbox(t *testing.T, ctxD *dock.CtxD, projectDir, name string) string {
	t.Helper()
	labels := defaultLabels(projectDir)
	labels[ccboxHasProxyLabelKey] = trueLabelValue
	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image:  dock.TestBusyBox(t, ctxD),
		Cmd:    []string{"sleep", "60"},
		Env:    []string{"MODE=installed"},
		Labels: labels,
	}, &container.HostConfig{NetworkMode: "none"})
	require.NoError(t, ctxD.D.ContainerStart(ctxD.Ctx, id, container.StartOptions{}))
	return id
}
