//go:build docker

package docker

import (
	"testing"
	"testing/fstest"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestBuild(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	projectDir, name, _ := testProject(t)
	tag := ImageFor(projectDir, false)
	dock.SafeRemoveTestImage(t, ctxD, tag)

	const dockerfile = `
FROM scratch AS devbox
ARG MODE
LABEL test.mode=$MODE
COPY payload /payload

FROM scratch AS other
`
	contextFS := fstest.MapFS{
		"Dockerfile": {Data: []byte(dockerfile)},
		"payload":    {Data: []byte("test")},
	}
	require.NoError(t, Build(ctxD.Ctx, contextFS, BuildOptions{
		Tag:             tag,
		Target:          "devbox",
		BuildArgs:       map[string]string{"MODE": "plain"},
		ImageProjectDir: projectDir,
	}))

	img, err := ctxD.D.ImageInspect(ctxD.Ctx, tag)
	require.NoError(t, err)
	assert.Subset(t, img.Config.Labels, defaultLabels(projectDir))
	assert.Equal(t, "plain", img.Config.Labels["test.mode"])

	// Inspect the scratch image's files without starting the container.
	id := dock.TestContainer(t, ctxD, name, &container.Config{
		Image: tag,
		Cmd:   []string{"/payload"},
	}, &container.HostConfig{NetworkMode: "none"})
	payload, err := dock.CopyFileFrom(ctxD, id, "/payload")
	require.NoError(t, err)
	assert.Equal(t, contextFS["payload"].Data, payload)
}

func TestBuild_Failure(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	_, tag, _ := testImageProject(t)
	dock.SafeRemoveTestImage(t, ctxD, tag)

	contextFS := fstest.MapFS{
		"Dockerfile": {Data: []byte("FROM scratch\nCOPY missing-file /payload\n")},
	}
	err := Build(ctxD.Ctx, contextFS, BuildOptions{Tag: tag})
	require.ErrorContains(t, err, "missing-file")
}
