package sandbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/handshake"
)

const readyTimeout = time.Minute

// ForkChild completes shared package installation under restricted root before
// boot continues.
func ForkChild(ctx context.Context) error {
	ready, err := handshake.New()
	if err != nil {
		return err
	}
	defer ready.Close()
	argv, err := cmdgen.SelfArgv("child", "install")
	if err != nil {
		return err
	}
	cmd, err := RestrictedRootCmd(ctx, argv...)
	if err != nil {
		return err
	}
	cmd.ExtraFiles = ready.Files()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("fork boot child: %w", err)
	}
	ready.Spawned() // the parent never writes the boot child's end
	if err := ready.AwaitReady(ctx, readyTimeout); err != nil {
		return errors.Join(err, cmd.Process.Kill(), cmd.Wait())
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("boot child: %w", err)
	}
	return nil
}

// validateProxy is a variable so tests can isolate child readiness from live egress-wall probes.
var validateProxy = proxy.Validate

// ValidateChild proves the egress wall when enabled, then signals the parent.
func ValidateChild(ctx context.Context) error {
	if proxy.Proxied() {
		if err := validateProxy(ctx); err != nil {
			return err
		}
	}
	ready := handshake.ForChild()
	defer ready.Close()
	return ready.SendReady()
}
