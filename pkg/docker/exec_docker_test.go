//go:build docker

package docker

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/errs"
)

func TestExec_CommandFailure(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	opts.Env = map[string]string{"STATUS": "23"}

	err := Exec(ctxD, ExecOptions{RunOptions: opts, Cmd: []string{"sh", "-c", `exit "$STATUS"`}})
	require.ErrorIs(t, err, errs.Exit(23))
	assertDevboxRemoved(t, ctxD, opts.Name)
}

func TestExec_ReusesRunningDevbox(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := holdTestDevbox(t, ctxD)
	original, err := dock.InspectRunning(ctxD, opts.Name)
	require.NoError(t, err)

	require.NoError(t, Exec(ctxD, ExecOptions{
		RunOptions: opts,
		Cmd:        []string{"sh", "-c", `printf '%s' "$1" > /tmp/result`, "sh", "one argument"},
	}))

	_, err = dock.InspectRunning(ctxD, original.ID)
	require.NoError(t, err, "the original session still holds the devbox")
	result, err := dock.CopyFileFrom(ctxD, original.ID, "/tmp/result")
	require.NoError(t, err)
	assert.Equal(t, "one argument", string(result))
}

func TestExec_Conflict(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := holdTestDevbox(t, ctxD)
	conflict := errors.New("incompatible devbox")
	opts.ConflictErr = func(string, RunSpec, RunSpec) error { return conflict }

	err := Exec(ctxD, ExecOptions{RunOptions: opts, Cmd: []string{"true"}})
	require.ErrorIs(t, err, conflict)
	_, err = dock.InspectRunning(ctxD, opts.Name)
	require.NoError(t, err, "a rejected exec must not stop the existing session")
}

func TestExec_ConcurrentFirstSessions(t *testing.T) {
	ctxD := dock.TestCtxD(t)
	opts := testRunOptions(t, ctxD)
	opts.ConflictErr = func(string, RunSpec, RunSpec) error { return nil }

	// The first command waits for the second. They can only communicate if
	// both sessions are alive in the same devbox.
	const exchange = `
		if mkfifo /tmp/ready 2>/dev/null; then
			read -r message < /tmp/ready && test "$message" = ready
		else
			test -p /tmp/ready && echo ready > /tmp/ready
		fi
	`
	done := make(chan error, 2)
	for range 2 {
		go func() {
			done <- Exec(ctxD, ExecOptions{
				RunOptions: opts,
				Cmd:        []string{"timeout", "5", "sh", "-c", exchange},
			})
		}()
	}
	require.NoError(t, errors.Join(<-done, <-done))
	assertDevboxRemoved(t, ctxD, opts.Name)
}
