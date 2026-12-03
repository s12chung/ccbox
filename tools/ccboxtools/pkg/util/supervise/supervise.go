// Package supervise watches child processes: when one dies, it's brought back
// after a backoff. Run returns on the ctx's cancel.
package supervise

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/proc"
)

// The respawn backoff: double per death, capped, reset by a durable run.
const (
	respawnBase   = time.Second
	respawnMax    = 30 * time.Second
	respawnResets = time.Minute // alive this long → the next death restarts the backoff
)

// Run starts svcs in order, calls afterStart when set — a failed one fails the
// run — then supervises them until the ctx's cancel. SIGCHLD wakes it as
// children die.
func Run(ctx context.Context, afterStart func() error, svcs ...*Service) error {
	for _, svc := range svcs {
		if err := svc.Start(ctx); err != nil {
			return err
		}
	}
	if afterStart != nil {
		if err := afterStart(); err != nil {
			return err
		}
	}

	sig := make(chan os.Signal, 1)
	sig <- syscall.SIGCHLD              // force the initial reap
	signal.Notify(sig, syscall.SIGCHLD) // child state changed
	defer signal.Stop(sig)

	failure := failureChan(ctx, svcs)
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-failure:
			return err
		case <-sig:
			if err := reapAll(ctx, svcs); err != nil {
				return err
			}
		}
	}
}

func failureChan(ctx context.Context, svcs []*Service) <-chan error {
	failure := make(chan error, len(svcs))
	for _, svc := range svcs {
		if svc.Failure == nil {
			continue
		}
		go func() {
			select {
			case err := <-svc.Failure:
				failure <- err
			case <-ctx.Done():
			}
		}()
	}
	return failure
}

// reapAll drains every exited child without blocking, adopting each into its
// service — docker exec's re-parented zombies included.
func reapAll(ctx context.Context, svcs []*Service) error {
	for {
		status, pid := proc.ReapOne()
		if pid <= 0 {
			return nil
		}
		svc := adoptService(svcs, pid)
		if svc == nil { // parent may have children that are not services
			continue
		}
		if !svc.Restart {
			select {
			case <-ctx.Done(): // depending on cmd ctx to be the same that actually kills the cmd
				return nil
			default:
			}
			if status.Exited() {
				return fmt.Errorf("%s exited with status %d", svc.Name, status.ExitStatus())
			}
			return fmt.Errorf("%s exited from signal %s", svc.Name, status.Signal())
		}
		svc.reap(ctx)
	}
}

func adoptService(svcs []*Service, pid int) *Service {
	for _, svc := range svcs {
		svc.mu.Lock()
		if svc.cmd != nil && svc.cmd.Process.Pid == pid {
			svc.cmd = nil
			svc.mu.Unlock()
			return svc
		}
		svc.mu.Unlock()
	}
	return nil
}

// Service is a supervised child brought up and kept up: forked at boot,
// respawned with a backoff on death.
type Service struct {
	Name       string
	Restart    bool
	Failure    <-chan error
	CmdToStart func(ctx context.Context) (*exec.Cmd, error)
	// Ready awaits the forked child's readiness.
	Ready func(ctx context.Context, cmd *exec.Cmd) error

	mu        sync.Mutex
	cmd       *exec.Cmd
	startedAt time.Time
	fails     int
}

// Start forks the service's child and awaits it, recording it only once ready.
func (r *Service) Start(ctx context.Context) error {
	cmd, err := r.CmdToStart(ctx)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("fork %s: %w", r.Name, err)
	}
	if r.Ready != nil {
		if err := r.Ready(ctx, cmd); err != nil {
			return errors.Join(err, cmd.Process.Kill(), cmd.Wait())
		}
	}
	r.mu.Lock()
	r.cmd, r.startedAt = cmd, time.Now()
	r.mu.Unlock()
	return nil
}

// reap respawns this service after a backoff.
func (r *Service) reap(ctx context.Context) {
	r.mu.Lock()
	if time.Since(r.startedAt) >= respawnResets {
		r.fails = 0
	}
	delay := r.backoffLocked()
	r.mu.Unlock()

	go r.respawn(ctx, delay)
}

// respawn keeps the service up: wait out each backoff, fork, retry until it
// sticks — a failing respawn degrades the caller without killing it.
func (r *Service) respawn(ctx context.Context, delay time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		err := r.Start(ctx)
		if err == nil {
			return
		}
		log.Warnf("%s respawn failed: %v", r.Name, err)
		delay = r.backoff()
	}
}

func (r *Service) backoff() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.backoffLocked()
}

func (r *Service) backoffLocked() time.Duration {
	r.fails++
	return min(respawnMax, respawnBase<<min(r.fails-1, 16))
}
