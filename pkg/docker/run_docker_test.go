//go:build docker

package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestIsDevboxRunning(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	projectDir, name, vncName := testProject(t)
	startTestDevbox(t, ctxD, projectDir, name)

	t.Run("StoppedVariant", func(t *testing.T) {
		id := startTestDevbox(t, ctxD, projectDir, vncName)
		require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, id, container.StopOptions{Signal: "SIGKILL"}))

		running, err := IsDevboxRunning(ctxD, RunOptions{Name: vncName})
		require.NoError(t, err)
		assert.False(t, running)
	})
	t.Run("MissingConflictCheck", func(t *testing.T) {
		running, err := IsDevboxRunning(ctxD, RunOptions{Name: name})
		require.ErrorContains(t, err, "ConflictErr")
		assert.False(t, running)
	})
	t.Run("Reusable", func(t *testing.T) {
		var asked RunSpec
		running, err := IsDevboxRunning(ctxD, RunOptions{
			Name:           name,
			RunHostOptions: RunHostOptions{ProjectDir: projectDir},
			Proxy:          &ProxyOptions{},
			ConflictErr: func(_ string, spec, _ RunSpec) error {
				asked = spec
				return nil
			},
		})
		require.NoError(t, err)
		assert.True(t, running)
		assert.True(t, asked.HasProxy)
	})
	t.Run("Conflict", func(t *testing.T) {
		otherDir := t.TempDir()
		conflict := errors.New("conflict")
		running, err := IsDevboxRunning(ctxD, RunOptions{
			Name:           name,
			RunHostOptions: RunHostOptions{ProjectDir: otherDir},
			Env:            map[string]string{"MODE": "asked"},
			ConflictErr: func(gotName string, asked, installed RunSpec) error {
				assert.Equal(t, name, gotName)
				assert.Equal(t, RunSpec{ProjectDir: otherDir, Env: []string{"MODE=asked"}}, asked)
				assert.Equal(t, projectDir, installed.ProjectDir)
				assert.True(t, installed.HasProxy)
				assert.Contains(t, installed.Env, "MODE=installed")
				return conflict
			},
		})
		require.ErrorIs(t, err, conflict)
		assert.False(t, running)
	})
}

func TestIsAnyDevboxRunning(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	projectDir, name, vncName := testProject(t)
	startTestDevbox(t, ctxD, projectDir, vncName)
	id := startTestDevbox(t, ctxD, projectDir, name)
	require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, id, container.StopOptions{Signal: "SIGKILL"}))

	tests := []struct {
		name  string
		names []string
		want  bool
	}{
		{"RunningFirst", []string{vncName, name}, true},
		{"RunningLast", []string{name, vncName}, true},
		{"RunningNotListed", []string{name, name + "-plain"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			running, err := IsAnyDevboxRunning(ctxD, tt.names)
			require.NoError(t, err)
			assert.Equal(t, tt.want, running)
		})
	}
	t.Run("InspectError", func(t *testing.T) {
		cancelled := *ctxD
		ctx, cancel := context.WithCancel(ctxD.Ctx)
		cancel()
		cancelled.Ctx = ctx

		running, err := IsAnyDevboxRunning(&cancelled, []string{vncName})
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, running)
	})
}
