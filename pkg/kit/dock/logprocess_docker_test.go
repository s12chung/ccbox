//go:build docker

package dock

import (
	"bytes"
	"context"
	"io"
	"net/http/httptrace"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/creack/pty"
	"github.com/docker/docker/api/types/container"
	"github.com/moby/term"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/stream"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/errs"
)

func TestRunToExit_NonzeroExit(t *testing.T) {
	ctxD := TestCtxD(t)
	id := testContainerRand(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-c", "echo stdout; echo stderr >&2; exit 17"},
	}, &container.HostConfig{NetworkMode: "none"})

	var logs bytes.Buffer
	err := RunToExit(ctxD, id, &logs)
	t.Logf("container %s: %.512s", id, logs.String())
	require.EqualError(t, err, "container exited 17")
	assert.ElementsMatch(t, []string{"stdout", "stderr"}, strings.Fields(logs.String()))
}

func TestExecInteractive_ExitCode(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"tail", "-f", "/dev/null"},
	}, &container.HostConfig{NetworkMode: "none"})

	err := ExecInteractive(ctxD, id, []string{"sh", "-c", "exit 17"})
	require.ErrorIs(t, err, errs.Exit(17))
	require.NoError(t, ExecInteractive(ctxD, id, []string{"true"}), "the next exec can reuse the container")
}

func TestExecInteractive_Streams(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"tail", "-f", "/dev/null"},
	}, &container.HostConfig{NetworkMode: "none"})

	t.Run("Pipe", func(t *testing.T) {
		stdout, stderr := runExecInteractive(t, ctxD, id, strings.NewReader("hello\n"))
		assert.Contains(t, stdout, "out:hello")
		assert.Equal(t, "err", stderr)
	})
	t.Run("TTY", func(t *testing.T) {
		master, tty, err := pty.Open()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, master.Close()) })
		t.Cleanup(func() { require.NoError(t, tty.Close()) })
		before, err := term.SaveState(tty.Fd())
		require.NoError(t, err)

		_, err = master.WriteString("hello\n")
		require.NoError(t, err)
		stdout, stderr := runExecInteractive(t, ctxD, id, tty)
		assert.Contains(t, stdout, "out:helloerr")
		assert.Empty(t, stderr)

		after, err := term.SaveState(tty.Fd())
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
}

// runExecInteractive reruns the test binary in a child process because
// ExecInteractive's stdin reader can outlive the exec.
func runExecInteractive(t *testing.T, ctxD *CtxD, id string, stdin io.Reader) (string, string) {
	t.Helper()
	cmd := exec.CommandContext(ctxD.Ctx, os.Args[0], "-test.run=^TestExecInteractiveSubprocess$") // #nosec G204,G702 -- re-execs the test binary itself
	cmd.Env = append(os.Environ(), "CCBOX_TEST_EXEC_CONTAINER="+id)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = stdin, &stderr
	stdout, err := cmd.Output()
	require.NoError(t, err, "child output:\n%s%s", stdout, stderr.String())
	return string(stdout), stderr.String()
}

// TestExecInteractiveSubprocess runs in the child process started by runExecInteractive.
func TestExecInteractiveSubprocess(t *testing.T) {
	id := os.Getenv("CCBOX_TEST_EXEC_CONTAINER")
	if id == "" {
		t.Skip("subprocess only")
	}
	require.NoError(t, ExecInteractive(TestCtxD(t), id, []string{
		"sh", "-c",
		`read line; printf "out:%s" "$line"; printf err >&2`,
	}))
}

func TestAwaitLogMarker_LiveAndReplayed(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image:     TestBusyBox(t, ctxD),
		Cmd:       []string{"sh", "-c", "echo waiting; exec cat"},
		OpenStdin: true,
	}, &container.HostConfig{NetworkMode: "none"})
	stdin := testStdin(t, ctxD, id)

	// Let cat print READY only once the daemon starts responding to the log request.
	ctx := httptrace.WithClientTrace(ctxD.Ctx, &httptrace.ClientTrace{GotFirstResponseByte: func() {
		_, err := stdin.Write([]byte("READY\n"))
		assert.NoError(t, err)
	}})

	require.NoError(t, AwaitLogMarker(&CtxD{Ctx: ctx, D: ctxD.D}, id, "READY"))
	require.NoError(t, AwaitLogMarker(ctxD, id, "READY"), "the second wait replays the same marker")

	info, err := ctxD.D.ContainerInspect(ctxD.Ctx, id)
	require.NoError(t, err)
	assert.True(t, info.State.Running)
}

func TestAwaitLogMarker_ExitedBeforeMarker(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-c", "echo startup failed >&2; exit 1"},
	}, &container.HostConfig{NetworkMode: "none"})

	err := AwaitLogMarker(ctxD, id, "READY")
	require.ErrorContains(t, err, "startup failed")
}

func TestAwaitLogMarker_Canceled(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-c", "echo waiting; exec tail -f /dev/null"},
	}, &container.HostConfig{NetworkMode: "none"})

	ctx, cancel := context.WithCancel(ctxD.Ctx)
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotFirstResponseByte: cancel})

	err := AwaitLogMarker(&CtxD{Ctx: ctx, D: ctxD.D}, id, "READY")
	require.ErrorIs(t, err, context.Canceled)

	info, err := ctxD.D.ContainerInspect(ctxD.Ctx, id)
	require.NoError(t, err)
	assert.True(t, info.State.Running)
}

func TestStreamLogs_FollowsAfterReady(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image:     TestBusyBox(t, ctxD),
		Cmd:       []string{"sh", "-c", "echo READY; head -n 1 >&2"},
		OpenStdin: true,
	}, &container.HostConfig{NetworkMode: "none"})
	stdin := testStdin(t, ctxD, id)

	var logs bytes.Buffer
	ended := make(chan struct{})
	require.NoError(t, StreamLogs(ctxD, id, stream.Options{
		Writers:   []io.Writer{&logs},
		ReadyWait: &stream.ReadyWait{Marker: "READY"},
		OnEnd:     func() error { close(ended); return nil },
	}))

	_, err := stdin.Write([]byte("done\n"))
	require.NoError(t, err)
	select {
	case <-ended:
		assert.Equal(t, "READY\ndone\n", logs.String())
	case <-ctxD.Ctx.Done():
		t.Fatal(ctxD.Ctx.Err())
	}
}

func TestFollowLogs_UnterminatedLine(t *testing.T) {
	ctxD := TestCtxD(t)
	id := startTestContainer(t, ctxD, &container.Config{
		Image: TestBusyBox(t, ctxD),
		Cmd:   []string{"printf", "first\nlast"},
	}, &container.HostConfig{NetworkMode: "none"})

	logs, err := FollowLogs(ctxD, id)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, logs.Close()) })

	got, err := io.ReadAll(logs)
	require.NoError(t, err)
	assert.Equal(t, "first\nlast", string(got))
}
