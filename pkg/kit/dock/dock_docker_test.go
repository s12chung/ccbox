//go:build docker

package dock

import (
	"context"
	"crypto/rand"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/go-connections/nat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHasSecurityOption(t *testing.T) {
	ctxD := TestCtxD(t)
	info, err := ctxD.D.Info(ctxD.Ctx)
	require.NoError(t, err)
	opts, err := system.DecodeSecurityOptions(info.SecurityOptions)
	require.NoError(t, err)

	for _, opt := range opts {
		found, err := HasSecurityOption(ctxD, opt.Name)
		require.NoError(t, err)
		assert.True(t, found, opt.Name)
	}

	found, err := HasSecurityOption(ctxD, "appar")
	require.NoError(t, err)
	assert.False(t, found, "a prefix of apparmor is not the option name")
}

func TestEnsureImageExists_LocalTag(t *testing.T) {
	ctxD := TestCtxD(t)
	ref := "127.0.0.1:1/ccbox-test:" + rand.Text()
	require.Error(t, EnsureImageExists(ctxD, ref), "the tag cannot be pulled")

	require.NoError(t, ctxD.D.ImageTag(ctxD.Ctx, TestBusyBox(t, ctxD), ref))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := ctxD.D.ImageRemove(ctx, ref, image.RemoveOptions{})
		require.NoError(t, err)
	})

	require.NoError(t, EnsureImageExists(ctxD, ref))
}

func TestImagesInUse(t *testing.T) {
	ctxD := TestCtxD(t)
	imageID := TestImage(t, ctxD, "", &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"tail", "-f", "/dev/null"},
	})

	t.Run("Unused", func(t *testing.T) {
		inUse, err := ImagesInUse(ctxD)
		require.NoError(t, err)
		assert.NotContains(t, inUse, imageID)
	})

	id := startTestContainer(t, ctxD, &container.Config{Image: imageID}, &container.HostConfig{NetworkMode: "none"})
	t.Run("Running", func(t *testing.T) {
		inUse, err := ImagesInUse(ctxD)
		require.NoError(t, err)
		assert.True(t, inUse[imageID])
	})
	t.Run("Stopped", func(t *testing.T) {
		require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, id, container.StopOptions{Signal: "SIGKILL"}))

		inUse, err := ImagesInUse(ctxD)
		require.NoError(t, err)
		assert.True(t, inUse[imageID])
	})
}

func TestInspectRunning(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"tail", "-f", "/dev/null"},
	}, &container.HostConfig{NetworkMode: "none"})

	t.Run("Running", func(t *testing.T) {
		info, err := InspectRunning(ctxD, id)
		require.NoError(t, err)
		require.NotNil(t, info)
		assert.Equal(t, id, info.ID)
	})
	t.Run("Stopped", func(t *testing.T) {
		require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, id, container.StopOptions{Signal: "SIGKILL"}))

		info, err := InspectRunning(ctxD, id)
		require.ErrorIs(t, err, ErrNotRunning)
		assert.Nil(t, info)
	})
}

func TestInspectRunning_Missing(t *testing.T) {
	_, err := InspectRunning(TestCtxD(t), "ccbox-missing-"+rand.Text())
	require.ErrorIs(t, err, ErrNotRunning)
}

func TestRefuseHeldPorts_Published(t *testing.T) {
	ctxD := TestCtxD(t)
	const port = "8080/tcp"
	id := startTestContainer(t, ctxD, &container.Config{
		Image:        TestBusyBox(t, ctxD),
		Cmd:          []string{"httpd", "-f", "-p", "8080"},
		ExposedPorts: nat.PortSet{port: {}},
	}, &container.HostConfig{PortBindings: nat.PortMap{port: {{HostIP: "127.0.0.1"}}}})
	info, err := ctxD.D.ContainerInspect(ctxD.Ctx, id)
	require.NoError(t, err)
	bindings := info.NetworkSettings.Ports
	require.Len(t, bindings[port], 1)

	binding := bindings[port][0]
	addr := net.JoinHostPort(binding.HostIP, binding.HostPort)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		conn, err := (&net.Dialer{}).DialContext(ctxD.Ctx, "tcp", addr)
		require.NoError(c, err)
		assert.NoError(c, conn.Close())
	}, 5*time.Second, 50*time.Millisecond)

	err = RefuseHeldPorts(ctxD, bindings)
	require.ErrorContains(t, err, addr+" is held by "+strings.TrimPrefix(info.Name, "/"))

	require.NoError(t, ctxD.D.ContainerRemove(ctxD.Ctx, id, container.RemoveOptions{Force: true}))
	// On macOS the host port forwarder can outlive ContainerRemove.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.NoError(c, RefuseHeldPorts(ctxD, bindings))
	}, 5*time.Second, 50*time.Millisecond)
}
