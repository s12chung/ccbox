//go:build docker

package docker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
)

func runInForeground(t *testing.T, ctxD *dock.CtxD, opts RunOptions, output io.Writer) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctxD.Ctx)
	runCtxD := &dock.CtxD{Ctx: ctx, D: ctxD.D}
	opts.Foreground = &Foreground{Writer: output}
	done := make(chan error, 1)
	go func() { done <- Run(runCtxD, opts) }()

	// Wait until Run finishes booting before interrupting it.
	mark := foregroundMarkPath(opts.HoldersDir)
	assert.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.FileExists(c, mark)
	}, 5*time.Second, 10*time.Millisecond)
	return cancel, done
}

func runSafelyInForeground(t *testing.T, ctxD *dock.CtxD, opts RunOptions, output io.Writer) <-chan error {
	t.Helper()
	cancel, done := runInForeground(t, ctxD, opts, output)
	t.Cleanup(cancel)
	return done
}

func assertDevboxRemoved(t *testing.T, ctxD *dock.CtxD, name string) {
	t.Helper()
	_, err := ctxD.D.ContainerInspect(ctxD.Ctx, name)
	assert.True(t, errdefs.IsNotFound(err), "expected devbox %s to be removed, got %v", name, err)
}

func TestRun(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	stoppedID := dock.TestContainer(t, ctxD, opts.Name,
		&container.Config{Image: opts.Tag}, &container.HostConfig{NetworkMode: "none"})

	var foreground bytes.Buffer
	cancel, done := runInForeground(t, ctxD, opts, &foreground)

	t.Run("ReplacesStoppedDevbox", func(t *testing.T) {
		running, err := ctxD.D.ContainerInspect(ctxD.Ctx, opts.Name)
		require.NoError(t, err)
		assert.NotEqual(t, stoppedID, running.ID)
	})

	cancel()
	require.NoError(t, <-done)

	t.Run("StreamsLogs", func(t *testing.T) {
		assert.Contains(t, foreground.String(), pkginfo.ReadyMarker)
		logContents, err := os.ReadFile(opts.LogFile)
		require.NoError(t, err)
		assert.Contains(t, string(logContents), pkginfo.ReadyMarker)
	})
	t.Run("Cancel", func(t *testing.T) {
		held, err := isForegrounded(foregroundMarkPath(opts.HoldersDir))
		require.NoError(t, err)
		assert.False(t, held, "Run should release the foreground mark")
		assertDevboxRemoved(t, ctxD, opts.Name)
	})
}

func TestRun_DevboxExits(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)

	done := runSafelyInForeground(t, ctxD, opts, io.Discard)
	require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, opts.Name, container.StopOptions{}))
	require.NoError(t, <-done)
	require.NoError(t, ctxD.Ctx.Err(), "Run should return when the log stream ends")
}

func holdTestDevbox(t *testing.T, ctxD *dock.CtxD) RunOptions {
	t.Helper()
	opts := testRunOptions(t, ctxD)
	leave, err := holdDevbox(ctxD, opts)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, leave()) })
	opts.ConflictErr = func(string, RunSpec, RunSpec) error { return nil }
	return opts
}

func TestRun_ReplaysExistingLogs(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := holdTestDevbox(t, ctxD)
	var foreground bytes.Buffer

	done := runSafelyInForeground(t, ctxD, opts, &foreground)
	require.NoError(t, ctxD.D.ContainerStop(ctxD.Ctx, opts.Name, container.StopOptions{}))
	require.NoError(t, <-done)
	assert.Contains(t, foreground.String(), pkginfo.ReadyMarker)
}

func TestRun_ReusesRunningDevbox(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := holdTestDevbox(t, ctxD)
	original, err := ctxD.D.ContainerInspect(ctxD.Ctx, opts.Name)
	require.NoError(t, err)

	cancel, done := runInForeground(t, ctxD, opts, io.Discard)
	cancel()
	require.NoError(t, <-done)

	remaining, err := ctxD.D.ContainerInspect(ctxD.Ctx, opts.Name)
	require.NoError(t, err)
	assert.Equal(t, original.ID, remaining.ID)
	assert.True(t, remaining.State.Running)
}

func TestRun_LogOpenFailure(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	opts.Foreground = &Foreground{Writer: io.Discard}
	opts.LogFile = t.TempDir() // A directory cannot be opened for append.

	require.ErrorContains(t, Run(ctxD, opts), opts.LogFile)
	assertDevboxRemoved(t, ctxD, opts.Name)
}

func TestRun_ProxyCallbacks(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	var calls []string
	opts.Proxy = &ProxyOptions{
		LogFile:     opts.LogFile + ".proxy",
		BeforeStart: func() error { calls = append(calls, "start"); return nil },
		OnRefresh:   func() error { calls = append(calls, "refresh"); return nil },
		OnStop:      func() error { calls = append(calls, "stop"); return nil },
	}

	leave, err := holdDevbox(ctxD, opts)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, leave())
		assert.Equal(t, []string{"start", "refresh", "refresh", "stop"}, calls)
	}()
	assert.Equal(t, []string{"start", "refresh"}, calls)

	opts.ConflictErr = func(string, RunSpec, RunSpec) error { return nil }
	cancel, done := runInForeground(t, ctxD, opts, io.Discard)
	cancel()
	require.NoError(t, <-done)
	assert.Equal(t, []string{"start", "refresh", "refresh"}, calls)
}

func TestRun_CallbackFailures(t *testing.T) {
	failure := errors.New("proxy failed")
	for _, tt := range []struct {
		name        string
		beforeStart error
		onRefresh   error
	}{
		{"BeforeStart", failure, nil},
		{"OnRefresh", nil, failure},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctxD := dock.TestCtxD(t)
			opts := testRunOptions(t, ctxD)
			opts.Foreground = &Foreground{Writer: io.Discard}
			stops := 0
			opts.Proxy = &ProxyOptions{
				LogFile:     opts.LogFile + ".proxy",
				BeforeStart: func() error { return tt.beforeStart },
				OnRefresh:   func() error { return tt.onRefresh },
				OnStop:      func() error { stops++; return nil },
			}

			require.ErrorIs(t, Run(ctxD, opts), failure)
			assert.Equal(t, 1, stops)
			assertDevboxRemoved(t, ctxD, opts.Name)
		})
	}
}

func TestRun_ConcurrentForeground(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	var reuseChecks atomic.Int32
	opts.ConflictErr = func(string, RunSpec, RunSpec) error {
		reuseChecks.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(ctxD.Ctx)
	runCtxD := &dock.CtxD{Ctx: ctx, D: ctxD.D}
	start := make(chan struct{})
	done := make(chan error, 2)
	// Two Run() processes
	for range 2 {
		go func(opts RunOptions) {
			opts.Foreground = &Foreground{Writer: io.Discard}
			<-start
			// The run that can't acquire the foreground lock returns first; the other waits for cancellation
			done <- Run(runCtxD, opts)
		}(opts)
	}
	close(start)

	failedLockAcquirer := <-done
	_, err := dock.InspectRunning(ctxD, opts.Name)
	cancel() // cancel acquiredLockFirst's Run()
	acquiredLockFirst := <-done

	require.ErrorContains(t, failedLockAcquirer, "already in the foreground")
	require.NoError(t, err, "the rejected run must not stop the other run's devbox")
	require.NoError(t, acquiredLockFirst)
	assert.Equal(t, int32(1), reuseChecks.Load(), "one run creates the devbox, the other checks it for reuse")
	assertDevboxRemoved(t, ctxD, opts.Name)
}

func TestRun_SIGTERM(t *testing.T) {
	for _, tt := range []struct {
		name    string
		message string
	}{
		{"DuringBoot", "still booting"},
		{"Foreground", pkginfo.ReadyMarker},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctxD := dock.TestCtxD(t)
			opts := testRunOptions(t, ctxD)
			child, done := runChildProcess(t, ctxD, opts, tt.message)

			assert.EventuallyWithT(t, func(c *assert.CollectT) {
				if tt.message == pkginfo.ReadyMarker {
					assert.FileExists(c, foregroundMarkPath(opts.HoldersDir))
					return
				}
				logs, err := os.ReadFile(opts.LogFile)
				require.NoError(c, err)
				assert.Contains(c, string(logs), tt.message)
			}, 5*time.Second, 10*time.Millisecond)

			require.NoError(t, child.Signal(syscall.SIGTERM))
			require.NoError(t, <-done)
			assertDevboxRemoved(t, ctxD, opts.Name)
		})
	}
}

func runChildProcess(t *testing.T, ctxD *dock.CtxD, opts RunOptions, message string) (*os.Process, <-chan error) {
	t.Helper()
	cmd := cmdgen.Stdio(ctxD.Ctx, os.Args[0], "-test.run=^TestRunSubprocess$")
	cmd.Env = append(os.Environ(),
		"CCBOX_TEST_RUN_NAME="+opts.Name,
		"CCBOX_TEST_RUN_PROJECT="+opts.ProjectDir,
		"CCBOX_TEST_RUN_MESSAGE="+message,
	)
	require.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return cmd.Process, done
}

// TestRunSubprocess runs in the child process started by runChildProcess.
func TestRunSubprocess(t *testing.T) {
	name := os.Getenv("CCBOX_TEST_RUN_NAME")
	if name == "" {
		t.Skip("subprocess only")
	}
	opts := devboxTestOptions(os.Getenv("CCBOX_TEST_RUN_PROJECT"), name)
	opts.Env = map[string]string{"BOOT_MESSAGE": os.Getenv("CCBOX_TEST_RUN_MESSAGE")}
	opts.Foreground = &Foreground{Writer: io.Discard}
	require.NoError(t, Run(dock.TestCtxD(t), opts))
}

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
