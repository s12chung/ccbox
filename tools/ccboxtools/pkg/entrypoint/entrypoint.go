// Package entrypoint contains all the main ccboxtools cmds called directly from the host ccbox bin
package entrypoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/guiapp"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xclip"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/install"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/sandbox"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/supervise"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/vnc"
)

// Run hardens the privileged boot, starts boot work as the workload user, and
// supervises the variant's services.
func Run(ctx context.Context, vncInfo *pkginfo.VNCInfo) error {
	isProxied := proxy.Proxied()
	if err := identity.Harden(); err != nil {
		return err
	}
	pkgDir, err := install.FromEnv()
	if err != nil {
		return err
	}

	config, err := pkginfo.RunConfigFromEnv()
	if err != nil {
		return err
	}
	if config.IsClipboardEnabled {
		if err := xclip.InstallShim(); err != nil {
			return err
		}
	}

	forkChild := func() error { return sandbox.ForkChild(ctx) }
	var svcs []*supervise.Service
	if isProxied {
		portBindings, gatewayPorts, err := portBindingsAndGateway(config, vncInfo != nil)
		if err != nil {
			return err
		}
		tproxy, err := proxy.CreateNetwork(ctx, portBindings, gatewayPorts, forkChild)
		if err != nil {
			return err
		}
		svcs = append(svcs, tproxy)
	} else if err := forkChild(); err != nil {
		return err
	}
	if vncInfo != nil {
		desktopSvcs, err := vnc.Serve()
		if err != nil {
			return err
		}
		svcs = append(svcs, desktopSvcs...)
	}
	releaseHold := func() error { return nil }
	defer func() { log.Defer("release held version", releaseHold) }()
	return supervise.Run(ctx, func() error {
		release, err := pkgDir.Hold() // guiapp.Hold() is called from `ccboxtools sandbox desktop`
		if err != nil {
			return err
		}
		releaseHold = release
		log.Info(pkginfo.ReadyMarker)
		return nil
	}, svcs...)
}

func portBindingsAndGateway(config pkginfo.RunConfig, serveVNC bool) ([]uint16, []uint16, error) {
	portBindings, err := config.BoundPorts()
	if err != nil {
		return nil, nil, err
	}
	if serveVNC && !slices.Contains(portBindings, pkginfo.VNCPort) {
		portBindings = append(portBindings, pkginfo.VNCPort)
	}
	if config.IsClipboardEnabled && !slices.Contains(config.HostGatewayTCP, pkginfo.HostBridgePort) {
		config.HostGatewayTCP = append(slices.Clip(config.HostGatewayTCP), pkginfo.HostBridgePort)
	}
	gatewayPorts, err := config.GatewayPorts()
	if err != nil {
		return nil, nil, err
	}
	return portBindings, gatewayPorts, nil
}

// RunChild proves the optional egress wall, then installs every shared package.
func RunChild(ctx context.Context, vncInfo *pkginfo.VNCInfo) error {
	if err := sandbox.ValidateChild(ctx); err != nil {
		return err
	}

	pkgDir, err := install.FromEnv()
	if err != nil {
		return err
	}
	if err := pkgDir.Settle(ctx); err != nil {
		return err
	}

	if vncInfo != nil && vncInfo.GUIApp != nil {
		pkgDir, err := guiapp.PkgDir(*vncInfo.GUIApp)
		if err != nil {
			return err
		}
		if err := pkgDir.Settle(ctx); err != nil {
			return fmt.Errorf("guiapp: %w", err)
		}
	}
	return nil
}

// Exec launches argv as an isolated, dropped session, inside the egress wall
// when enabled.
func Exec(_ context.Context, argv []string) error {
	chain, err := cmdgen.SelfArgv("sandbox", "exec", "--")
	if err != nil {
		return err
	}
	chain = append(chain, argv...)
	chain = sandbox.IsolatedArgv(chain...)
	return (cmdgen.SyscallCmd{Bin: chain[0], Args: chain[1:]}).Run()
}

// SandboxExec replaces the landing with argv, preserving its pid, TTY, and CLI
// version hold. Called from `ccboxtools entrypoint exec` -> Exec above.
func SandboxExec(_ context.Context, argv []string) error {
	if len(argv) == 0 {
		return errors.New("no command to exec")
	}
	if err := holdForExec(); err != nil {
		return err
	}
	if err := (cmdgen.SyscallCmd{Bin: argv[0], Args: argv[1:]}).Run(); err != nil {
		return fmt.Errorf("exec %s: %w", argv[0], err)
	}
	return nil
}

// holdForExec keeps the CLI version alive if the session outlives PID 1's hold.
func holdForExec() error {
	if os.Getenv(pkginfo.EnvVar) == "" {
		return nil
	}
	pkgDir, err := install.FromEnv()
	if err != nil {
		return err
	}
	return pkgDir.HoldExec()
}

// ExecDesktop sets up the GUI app, signals readiness, and replaces the landing
// with the desktop session while holding the app version.
func ExecDesktop(vncInfo *pkginfo.VNCInfo) error {
	cmd, err := vnc.SetupDesktop(vncInfo)
	if err != nil {
		return err
	}
	if vncInfo != nil && vncInfo.GUIApp != nil {
		if err := guiapp.HoldExec(*vncInfo.GUIApp); err != nil {
			return err
		}
	}
	if err := vnc.SendReady(); err != nil {
		return fmt.Errorf("vnc requested: %w", err)
	}
	if err := cmd.SyscallCmd().Run(); err != nil {
		return fmt.Errorf("vnc requested: %w", err)
	}
	return nil
}
