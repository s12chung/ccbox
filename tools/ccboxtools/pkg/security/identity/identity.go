// Package identity is the workload's unprivileged identity: the boot's start
// budget, the seccomp posture it demands, every start's arrival proof, and the
// one-way drop.
package identity

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/s12chung/firm"
	"github.com/s12chung/firm/rule"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cbpf"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/kernel"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/permsutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/proc"
)

const (
	ccboxID = 1000 // the unprivileged UID and GID every start lands on, matching the image's useradd/groupadd

	capKill     = 5
	capSetGID   = 6
	capSetUID   = 7
	capSetPCAP  = 8
	capNetAdmin = 12
	capSysAdmin = 21

	capNetBindService = 10 // never in the budget: the egress wall's ports need no privilege

	// runCaps is the minimum privileged boot budget shared by every variant.
	runCaps        uint64 = 1<<capKill | 1<<capSetGID | 1<<capSetUID | 1<<capSetPCAP | 1<<capSysAdmin
	proxiedRunCaps        = runCaps | 1<<capNetAdmin

	// the procfs remount's Linux wire numbers, as consts so the host binary builds on
	// every platform — the MS_* flags are not in syscall outside linux
	msRemount uintptr = 32
	msNoSuid  uintptr = 2
	msNoDev   uintptr = 4
	msNoExec  uintptr = 8

	setprivBin     = "setpriv" // runs the drop
	privilegedPATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

	clisRoot = "/opt/ccbox/clis"
	appsRoot = "/opt/ccbox/apps"
)

// capNames names each budgeted cap bit, in the form docker's CapAdd takes.
var capNames = map[int]string{
	capKill: "KILL", capSetGID: "SETGID", capSetUID: "SETUID",
	capSetPCAP: "SETPCAP", capNetAdmin: "NET_ADMIN", capSysAdmin: "SYS_ADMIN",
}

// RunCapNames returns Docker's cap names for the boot budget every variant shares.
func RunCapNames() []string { return budgetCapNames(runCaps) }

// ProxiedRunCapNames returns Docker's cap names for the egress wall boot budget.
func ProxiedRunCapNames() []string { return budgetCapNames(proxiedRunCaps) }

// Drop wraps argv in the setpriv drop to user — the one-way credential drop
// plus the seccomp backstop writeDropFilter places.
func Drop(user string, argv ...string) []string {
	return slices.Concat(
		[]string{
			// the drop runs in setpriv, not Go — credentials are per-thread, so Go
			// can't drop them reliably
			setprivBin,
			"--reuid=" + user, "--regid=" + user, "--clear-groups",
			"--inh-caps=-all", "--ambient-caps=-all",
			"--bounding-set=-all",                // no exec can ever regain a cap
			"--seccomp-filter=" + DropFilterPath, // the boot's deny-list cBPF
			"--no-new-privs", "--",
		},
		argv,
	)
}

// budgetCapNames renders a budget's bits as cap names.
func budgetCapNames(caps uint64) []string {
	names := make([]string, 0, bits.OnesCount64(caps))
	for bit := range bits.Len64(caps) {
		if caps&(1<<bit) == 0 {
			continue
		}
		name, ok := capNames[bit]
		if !ok {
			panic(fmt.Sprintf("identity: cap bit %d is budgeted but has no name", bit))
		}
		names = append(names, name)
	}
	return names
}

// VerifyEntrypoint proves the privileged boot's root budget and seccomp posture.
func VerifyEntrypoint(ctx context.Context, isProxied bool) error {
	if err := verifyPrivilegedPATH(); err != nil {
		return err
	}
	if err := verifyBootRequirements(ctx, isProxied); err != nil {
		return err
	}
	return verifyInstallRoots()
}

// Harden lays down the root-only hardening while the budget holds — the
// dropped starts inherit it.
func Harden() error {
	if err := hardenProcfs(); err != nil {
		return err
	}
	return writeDropFilter()
}

// hardenProcfs remounts /proc with hidepid=2, hiding the boot's other users from
// the dropped workload — it must precede any workload, while SYS_ADMIN is held.
func hardenProcfs() error {
	const (
		target = "/proc"
		data   = "hidepid=2"
		// the image's procfs defaults, re-asserted so the remount sheds none
		flags = msRemount | msNoSuid | msNoDev | msNoExec
	)
	if err := kernel.Mount(target, flags, data); err != nil {
		return fmt.Errorf("procfs hardening: remount %s %s: %w", target, data, err)
	}
	return nil
}

func verifyPrivilegedPATH() error {
	path := os.Getenv("PATH")
	if path != privilegedPATH && !strings.HasPrefix(path, privilegedPATH+":") {
		return fmt.Errorf("privileged PATH must start with %s (got %s)", privilegedPATH, path)
	}
	return nil
}

// verifyBootRequirements verifies root with exactly the variant's budget.
func verifyBootRequirements(ctx context.Context, isProxied bool) error {
	if os.Getuid() != 0 || os.Geteuid() != 0 {
		return fmt.Errorf("boot requires root (got uid %d euid %d)", os.Getuid(), os.Geteuid())
	}
	caps := runCaps
	if isProxied {
		caps = proxiedRunCaps
	}
	st, err := proc.ReadStatus()
	if err != nil {
		return err
	}
	if !st.CapPrm.Equal(caps) || !st.CapEff.Equal(caps) || !st.CapBnd.Equal(caps) {
		return fmt.Errorf("caps mismatch: CapPrm %s CapEff %s CapBnd %s, want exactly %#x", st.CapPrm, st.CapEff, st.CapBnd, caps)
	}
	return verifyUserNSDenied(ctx)
}

var installRootsValidator = firm.Fields[permsutil.PathPerms](firm.RuleMap{
	"UID":             {rule.Equal[uint32]{To: 0}},
	"GID":             {rule.Equal[uint32]{To: 0}},
	"IsGroupWritable": {rule.Equal[bool]{To: false}},
	"IsWorldWritable": {rule.Equal[bool]{To: false}},
})

func verifyInstallRoots() error {
	for _, path := range []string{clisRoot, appsRoot} {
		perms, err := permsutil.NewPathPerms(path)
		if err != nil {
			return fmt.Errorf("installation root %s: %w", path, err)
		}
		if err := installRootsValidator.ValidateAny(perms).ToNil(); err != nil {
			return fmt.Errorf("installation root %s: %w", path, err)
		}
	}
	return nil
}

// probeUnshare is the userNS proof's unshare probe — a var so tests can stub it.
var probeUnshare = kernel.UnshareUserNS

// postureProbe is one raw-syscall leg of the posture proof.
type postureProbe struct {
	name   string
	denied func() (bool, error)
}

// postureProbes are the raw-syscall legs after the unshare probe — a var so
// tests can stub them.
var postureProbes = []postureProbe{
	{"clone", kernel.CloneUserNS},
	{"clone3", kernel.Clone3UserNS},
	{"io_uring_setup", kernel.IoUringSetup},
}

// verifyUserNSDenied proves the seccomp posture: every probe must land on the
// profile's denial — anything else refuses the start.
func verifyUserNSDenied(ctx context.Context) error {
	denied, err := probeUnshare(ctx)
	switch {
	case err != nil:
		return fmt.Errorf("verify unshare denied: %w", err)
	case !denied:
		return errors.New("unprivileged user namespaces are permitted — the seccomp profile must deny CLONE_NEWUSER")
	}
	for _, probe := range postureProbes {
		denied, err := probe.denied()
		switch {
		case err != nil:
			return fmt.Errorf("verify %s denied: %w", probe.name, err)
		case !denied:
			return fmt.Errorf("%s is permitted — the seccomp profile must deny it", probe.name)
		}
	}
	return nil
}

// readStatus is a var so tests can stub it.
var readStatus = proc.ReadStatus

// VerifyAndResetDrop proves the drop and resets HOME to it.
func VerifyAndResetDrop(isRoot bool) error {
	st, err := readStatus()
	if err != nil {
		return err
	}
	id := ccboxID
	if isRoot {
		id = 0
	}
	if err := proc.VerifyDrop(st, id, id); err != nil {
		return err
	}
	return resetHomeCache()
}

func resetHomeCache() error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	if u.HomeDir != "" {
		return os.Setenv("HOME", u.HomeDir)
	}
	return nil
}

// DropFilterPath is the file writeDropFilter places the drop filter at —
// Drop's setpriv reads it.
const (
	DropFilterPath                 = "/run/ccbox/drop-filter.bpf"
	dropFilterDirMode  os.FileMode = 0o700 // root-only: the workload never reads or forges it
	dropFilterFileMode os.FileMode = 0o400
)

// dropFilterNames is the drop filter's deny list: the default profile's
// cap-gated names.
var dropFilterNames = []string{
	"bpf", "fanotify_init", "fsconfig", "fsmount", "fsopen",
	"fspick", "lookup_dcookie", "lsm_get_self_attr", "lsm_list_modules",
	"lsm_set_self_attr", "mount", "mount_setattr", "move_mount",
	"open_by_handle_at", // its cap is not in the boot budget
	"open_tree", "perf_event_open", "quotactl",
	"quotactl_fd", "setdomainname", "sethostname", "setns", "syslog",
	// umount is out — no const on every build arch; the kernel's cap check is
	// its backstop
	"umount2", "unshare",
}

// writeDropFilter writes the drop's seccomp backstop — the boot runs it while
// root, before Drop's setpriv stacks it.
func writeDropFilter() error {
	prog, err := cbpf.RenderDenyList(dropFilterNames)
	if err != nil {
		return fmt.Errorf("drop filter: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(DropFilterPath), dropFilterDirMode); err != nil {
		return err
	}
	return os.WriteFile(DropFilterPath, prog, dropFilterFileMode)
}
