//go:build docker

package docker

import (
	"bytes"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestEnsureMounts(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	projectDir, name, _ := testProject(t)
	project, global, custom := name+"-project", name+"-global", name+"-custom"
	for _, vol := range []string{project, global, custom} {
		cleanupTestVolume(t, ctxD, vol)
	}

	image := dock.TestBusyBox(t, ctxD)
	mounts := []Mount{
		NewVolume(project, "/project"),
		NewVolume(global, "/global").Global(),
		NewVolume(custom, "/custom").OwnedBy("101", "102"),
	}
	require.NoError(t, ensureMounts(ctxD, image, projectDir, mounts))

	for vol, dir := range map[string]string{project: projectDir, global: "", custom: projectDir} {
		info, err := ctxD.D.VolumeInspect(ctxD.Ctx, vol)
		require.NoError(t, err)
		assert.Equal(t, defaultLabels(dir), info.Labels, vol)
	}

	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image: image,
		Cmd:   []string{"stat", "-c", "%n %u:%g", "/project", "/global", "/custom"},
	}, &container.HostConfig{NetworkMode: "none", Binds: mountSpecs(mounts)})
	var logs bytes.Buffer
	require.NoError(t, dock.RunToExit(ctxD, id, &logs))
	assert.Equal(t, "/project 1000:1000\n/global 1000:1000\n/custom 101:102\n", logs.String())
}
