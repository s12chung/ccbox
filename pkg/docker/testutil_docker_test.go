//go:build docker

package docker

import (
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

func testProject(t *testing.T) (string, string, string) {
	t.Helper()
	name := "ccbox-test-" + rand.Text()
	return t.TempDir(), name, name + "-vnc"
}

func testRunOptions(t *testing.T, ctxD *dock.CtxD) RunOptions {
	t.Helper()
	projectDir, name, _ := testProject(t)
	opts := devboxTestOptions(projectDir, name)
	const entrypoint = `
		trap 'exit 0' TERM
		echo "${BOOT_MESSAGE:-$1}"
		sleep 60 & wait
	`
	dock.TestImage(t, ctxD, opts.Tag, &container.Config{
		Image:      dock.TestBusyBox(t, ctxD),
		Entrypoint: []string{"sh", "-c", entrypoint, "sh", pkginfo.ReadyMarker},
	})
	dock.SafeRemoveTestContainer(t, ctxD, name)
	return opts
}

func devboxTestOptions(projectDir, name string) RunOptions {
	return RunOptions{
		RunHostOptions: RunHostOptions{ProjectDir: projectDir},
		Name:           name,
		Tag:            ImageFor(projectDir, false),
		HoldersDir:     filepath.Join(projectDir, "holders"),
		LogFile:        filepath.Join(projectDir, "devbox.log"),
	}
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
