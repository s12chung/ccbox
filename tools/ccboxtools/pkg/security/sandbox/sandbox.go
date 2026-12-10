// Package sandbox isolates and drops boot work and sessions.
package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/mountns"
)

const (
	ccboxBin = "/usr/local/bin/ccboxtools"

	dropUser   = "ccbox" // the image's unprivileged user (1000)
	rootUser   = "0"
	unshareBin = "unshare"
	// dropHome is the drop target's home — the boot's env says HOME=/root, a dir
	// the dropped process can't even enter.
	dropHome = "/home/" + dropUser
)

// Drop protects the mount namespace, then permanently drops to the workload
// identity and execs argv.
func Drop(argv []string) error {
	if len(argv) == 0 {
		return errors.New("no command to drop")
	}
	if err := mountns.Protect(); err != nil {
		return err
	}
	chain := identity.Drop(dropUser, argv...)
	return (cmdgen.SyscallCmd{Bin: chain[0], Args: chain[1:]}).Run()
}

var namespacePrefix = []string{
	unshareBin,
	"--pid", "--fork", // argv runs as the new namespace's first process — its /proc shows it alone
	"--mount-proc",          // the fresh procfs over /proc — the container's shows every session
	"--ipc",                 // fresh SysV IPC and mqueues — a same-uid channel the pidns can't cover
	"--propagation=private", // the session's mounts don't propagate to or from the host
	"--kill-child",          // killing the exec kills the session with it
	"--",
}

// IsolatedArgv wraps argv as an isolated, dropped process, entering the egress wall when enabled.
func IsolatedArgv(argv ...string) []string {
	return isolatedArgv(slices.Concat([]string{ccboxBin, "drop", "--"}, argv))
}

// RestrictedRootArgv wraps argv in the same namespaces while retaining uid/gid 0
// under the shared irreversible credential policy.
func RestrictedRootArgv(argv ...string) []string {
	return isolatedArgv(identity.Drop(rootUser, argv...))
}

func isolatedArgv(argv []string) []string {
	argv = slices.Concat(namespacePrefix, argv)
	if proxy.Proxied() {
		argv = append(proxy.NetworkChain(), argv...)
	}
	return argv
}

// IsolatedCmd returns an isolated command wired to this process's stdio.
func IsolatedCmd(ctx context.Context, argv ...string) (*exec.Cmd, error) {
	argv = IsolatedArgv(argv...)
	cmd := cmdgen.Stdio(ctx, argv[0], argv[1:]...)
	// the drop changes credentials only — the env still says HOME=/root
	cmd.Env = append(slices.Clone(os.Environ()), "HOME="+dropHome)
	return cmd, nil
}

// RestrictedRootCmd returns a root-retaining isolated command wired to stdio.
func RestrictedRootCmd(ctx context.Context, argv ...string) (*exec.Cmd, error) {
	argv = RestrictedRootArgv(argv...)
	return cmdgen.Stdio(ctx, argv[0], argv[1:]...), nil
}
