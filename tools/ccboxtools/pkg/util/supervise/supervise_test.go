package supervise

import (
	"context"
	"errors"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun_AfterStart_AfterSvcsStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	gate := make(chan struct{})
	svc := &Service{
		Name:       "test",
		Restart:    true,
		CmdToStart: startTrue,
		Ready: func(context.Context, *exec.Cmd) error {
			<-gate
			return nil
		},
	}
	var fired atomic.Bool
	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, func() error { fired.Store(true); return nil }, svc) }()

	assert.Never(t, fired.Load,
		100*time.Millisecond, 10*time.Millisecond, "afterStart fired while the service's gate was pending")

	close(gate)
	assert.Eventually(t, fired.Load, 5*time.Second, 10*time.Millisecond,
		"afterStart fires once every service has started")

	cancel()
	require.NoError(t, <-runErr)
}

func TestRun_AfterStart_ErrorFailsRun(t *testing.T) {
	svc := &Service{Name: "test", CmdToStart: startSleep}
	wantErr := errors.New("boom")

	err := Run(t.Context(), func() error { return wantErr }, svc)

	require.ErrorIs(t, err, wantErr)
}

func TestRun_ServiceFailureFailsRun(t *testing.T) {
	failure := make(chan error, 1)
	wantErr := errors.New("boom")
	var cmd *exec.Cmd
	svc := &Service{
		Name: "test", Failure: failure,
		CmdToStart: func(ctx context.Context) (*exec.Cmd, error) {
			cmd, _ = startSleep(ctx)
			return cmd, nil
		},
	}

	err := Run(t.Context(), func() error { failure <- wantErr; return nil }, svc)

	require.ErrorIs(t, err, wantErr)
	require.NoError(t, cmd.Process.Kill())
	require.Error(t, cmd.Wait())
}

func TestRun_NonRestartingServiceExitFailsRun(t *testing.T) {
	var spawns atomic.Int32
	svc := &Service{
		Name:    "required",
		Restart: false,
		CmdToStart: func(context.Context) (*exec.Cmd, error) {
			spawns.Add(1)
			return exec.Command("false"), nil //nolint:gosec,noctx // exercise a failing child
		},
	}

	err := Run(t.Context(), nil, svc)

	require.ErrorContains(t, err, "required exited with status 1")
	assert.EqualValues(t, 1, spawns.Load(), "the service was not restarted")
}

func TestRun_RespawnsDeadChild(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	// each child dies at once, so only Run's SIGCHLD loop can raise the count
	var spawns atomic.Int32
	svc := &Service{
		Name: "test", Restart: true,
		CmdToStart: func(ctx context.Context) (*exec.Cmd, error) {
			spawns.Add(1)
			return startTrue(ctx)
		},
	}
	require.NoError(t, svc.Start(ctx)) // like the entrypoint's tproxy: the service runs before the supervise

	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, nil, svc) }()

	assert.Eventually(t, func() bool { return spawns.Load() >= 2 },
		10*time.Second, 10*time.Millisecond, "the dead child was respawned")

	cancel()
	select {
	case err := <-runErr:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return on the ctx's cancel")
	}
}

func TestService_Backoff(t *testing.T) {
	r := &Service{Name: "test"}

	assert.Equal(t, respawnBase, r.backoff(), "the first death retries after the base delay")
	assert.Equal(t, 2*respawnBase, r.backoff(), "the next doubles")
	for range 30 {
		r.backoff()
	}
	assert.Equal(t, respawnMax, r.backoff(), "capped")
}

func TestService_Start_FailedReady(t *testing.T) {
	r := &Service{
		Name:       "test",
		CmdToStart: startTrue,
		Ready:      func(context.Context, *exec.Cmd) error { return errors.New("boom") },
	}

	err := r.Start(t.Context())

	require.Error(t, err)
	assert.Zero(t, pidOf(r))
}

func TestService_Reap_Respawns(t *testing.T) {
	r := &Service{Name: "test", Restart: true, CmdToStart: startTrue}
	require.NoError(t, r.Start(t.Context()))
	pid := pidOf(r)
	require.NotZero(t, pid)

	assert.Nil(t, adoptService([]*Service{r}, pid+1)) // another child's pid is not ours
	assert.Equal(t, pid, pidOf(r))

	assert.Same(t, r, adoptService([]*Service{r}, pid))
	r.reap(t.Context())
	assert.Zero(t, pidOf(r))
	assert.Eventually(t, func() bool {
		return pidOf(r) != 0 && pidOf(r) != pid
	}, 5*time.Second, 10*time.Millisecond, "respawned after the backoff")
}

func TestService_Reap_ResetsBackoff(t *testing.T) {
	r := &Service{Name: "test", Restart: true, CmdToStart: startTrue}
	require.NoError(t, r.Start(t.Context()))
	r.mu.Lock()
	r.fails = 3                                  // a child that's been flapping
	r.startedAt = time.Now().Add(-respawnResets) // ...but ran durable this time
	r.mu.Unlock()

	assert.Same(t, r, adoptService([]*Service{r}, pidOf(r)))
	r.reap(t.Context())
	r.mu.Lock()
	assert.Equal(t, 1, r.fails, "the durable run reset the flap count; reap's own death counts once")
	r.mu.Unlock()
}

func TestService_Reap_RetriesFailedRespawns(t *testing.T) {
	// the respawn's first spawn fails: the retry must keep the service down, not the boot
	var fails atomic.Int32
	r := &Service{Name: "test", Restart: true, CmdToStart: startTrue}
	require.NoError(t, r.Start(t.Context()))
	r.CmdToStart = func(ctx context.Context) (*exec.Cmd, error) {
		if fails.Add(1) == 1 {
			return nil, errors.New("boom")
		}
		return startTrue(ctx)
	}

	assert.Same(t, r, adoptService([]*Service{r}, pidOf(r)))
	r.reap(t.Context())

	assert.Eventually(t, func() bool { return fails.Load() >= 2 && pidOf(r) != 0 },
		10*time.Second, 10*time.Millisecond, "the failed respawn was retried until it stuck")
}

func TestService_Reap_RetriesFailedReady(t *testing.T) {
	// the respawn's first Ready fails: the retry must keep the service down, not the boot
	var fails atomic.Int32
	r := &Service{Name: "test", Restart: true, CmdToStart: startTrue}
	require.NoError(t, r.Start(t.Context()))
	r.Ready = func(context.Context, *exec.Cmd) error {
		if fails.Add(1) == 1 {
			return errors.New("boom")
		}
		return nil
	}

	assert.Same(t, r, adoptService([]*Service{r}, pidOf(r)))
	r.reap(t.Context())

	assert.Eventually(t, func() bool { return fails.Load() >= 2 && pidOf(r) != 0 },
		10*time.Second, 10*time.Millisecond, "the failed respawn was retried until it stuck")
}

// startTrue constructs the tests' throwaway child — Start forks it.
func startTrue(_ context.Context) (*exec.Cmd, error) {
	return exec.Command("true"), nil //nolint:gosec,noctx // the tests' throwaway child
}

// startSleep constructs the tests' throwaway child that lives — Start forks it.
func startSleep(_ context.Context) (*exec.Cmd, error) {
	return exec.Command("sleep", "30"), nil //nolint:gosec,noctx // the tests' throwaway child
}

// pidOf is the service's child's pid, 0 when it isn't running — the tests'
// window onto the unexported cmd.
func pidOf(r *Service) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return 0
	}
	return r.cmd.Process.Pid
}
