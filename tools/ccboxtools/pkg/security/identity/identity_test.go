package identity

import (
	"context"
	"errors"
	"os"
	"os/user"
	"slices"
	"testing"

	"github.com/moby/profiles/seccomp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/permsutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/proc"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/seccomputil"
)

func TestRunCapNames(t *testing.T) {
	assert.Equal(t, []string{"KILL", "SETGID", "SETUID", "SETPCAP", "SYS_ADMIN"}, RunCapNames())
}

func TestProxiedRunCapNames(t *testing.T) {
	assert.Equal(t, []string{"KILL", "SETGID", "SETUID", "SETPCAP", "NET_ADMIN", "SYS_ADMIN"}, ProxiedRunCapNames())
	assert.False(t, proc.CapSet{Lo: proxiedRunCaps}.Has(1<<capNetBindService))
}

func TestDrop(t *testing.T) {
	// the full drop, every row load-bearing: the bounding set closes regaining,
	// the seccomp filter restores the cap-gated denials, no_new_privs closes
	// setuid/file-cap grants
	assert.Equal(t,
		[]string{
			"setpriv",
			"--reuid=tinyproxy", "--regid=tinyproxy", "--clear-groups",
			"--inh-caps=-all", "--ambient-caps=-all", "--bounding-set=-all",
			"--seccomp-filter=" + DropFilterPath,
			"--no-new-privs", "--",
			"sh",
		},
		Drop("tinyproxy", "sh"),
	)
}

func TestBudgetCapNames_RefusesUnnamedBit(t *testing.T) {
	assert.Panics(t, func() { budgetCapNames(1 << 3) },
		"a budgeted bit without a name would silently shrink the host's CapAdd")
}

func TestVerifyEntrypoint_RefusesNonRootBoot(t *testing.T) {
	t.Setenv("PATH", privilegedPATH)
	for _, isProxied := range []bool{false, true} {
		err := VerifyEntrypoint(t.Context(), isProxied)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "requires root")
	}
}

func TestVerifyEntrypoint_RefusesUnsafePATHFirst(t *testing.T) {
	t.Setenv("PATH", "/home/ccbox/.local/bin:"+privilegedPATH)
	err := VerifyEntrypoint(t.Context(), false)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "privileged PATH must start with")
}

func TestVerifyPrivilegedPATH(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"system path", privilegedPATH, false},
		{"workload paths follow", privilegedPATH + ":/home/ccbox/.local/bin", false},
		{"workload path leads", "/home/ccbox/.local/bin:" + privilegedPATH, true},
		{"system path reordered", "/usr/bin:/usr/local/bin:/usr/sbin:/sbin:/bin", true},
		{"empty", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PATH", tt.path)
			err := verifyPrivilegedPATH()

			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "privileged PATH must start with")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestInstallRootsValidator(t *testing.T) {
	tests := []struct {
		name    string
		uid     uint32
		gid     uint32
		mode    os.FileMode
		wantErr string
	}{
		{"safe", 0, 0, 0o755, ""},
		{"uid", 1000, 0, 0o755, "UID"},
		{"gid", 0, 1000, 0o755, "GID"},
		{"group writable", 0, 0, 0o775, "IsGroupWritable"},
		{"world writable", 0, 0, 0o757, "IsWorldWritable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			perms := permsutil.PathPerms{
				UID:             tt.uid,
				GID:             tt.gid,
				IsGroupWritable: tt.mode&0o020 != 0,
				IsWorldWritable: tt.mode&0o002 != 0,
			}

			err := installRootsValidator.ValidateAny(perms).ToNil()
			if tt.wantErr == "" {
				assert.Nil(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestVerifyUserNSDenied_Unshare(t *testing.T) {
	tests := []struct {
		name    string
		denied  bool
		err     error
		wantErr string
	}{
		{"denied", true, nil, ""},
		{"permitted", false, nil, "unprivileged user namespaces are permitted"},
		{"probe failed", false, errors.New("boom"), "verify unshare denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubProbes(t, false)
			orig := probeUnshare
			probeUnshare = func(context.Context) (bool, error) { return tt.denied, tt.err }
			t.Cleanup(func() { probeUnshare = orig })

			err := verifyUserNSDenied(t.Context())

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestVerifyUserNSDenied_RawProbes(t *testing.T) {
	perProbe := func(name, wantErr string, fn func() (bool, error)) func(*testing.T) {
		return func(t *testing.T) {
			stubProbes(t, false)
			orig := postureProbes
			postureProbes = []postureProbe{{name, fn}}
			t.Cleanup(func() { postureProbes = orig })

			err := verifyUserNSDenied(t.Context())

			if wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), wantErr)
		}
	}
	for _, probe := range postureProbes {
		t.Run(probe.name+" denied", perProbe(probe.name, "", func() (bool, error) { return true, nil }))
		t.Run(probe.name+" permitted", perProbe(probe.name, probe.name+" is permitted", func() (bool, error) { return false, nil }))
		t.Run(probe.name+" failed", perProbe(probe.name, "verify "+probe.name+" denied", func() (bool, error) { return false, errors.New("boom") }))
	}
}

// stubProbes stubs every posture probe: the userns ones to usernsPermitted,
// io_uring denied, all reporting no error.
func stubProbes(t *testing.T, usernsPermitted bool) {
	t.Helper()
	origUnshare := probeUnshare
	probeUnshare = func(context.Context) (bool, error) { return !usernsPermitted, nil }
	t.Cleanup(func() { probeUnshare = origUnshare })
	origProbes := postureProbes
	postureProbes = []postureProbe{
		{"clone", func() (bool, error) { return !usernsPermitted, nil }},
		{"clone3", func() (bool, error) { return !usernsPermitted, nil }},
		{"io_uring_setup", func() (bool, error) { return true, nil }},
	}
	t.Cleanup(func() { postureProbes = origProbes })
}

func TestVerifyAndResetDrop_ResetsHome(t *testing.T) {
	// the drop re-pins HOME: docker set it for the arrival's original user — root
	// on an egress wall boot — and setpriv changes the uid but not the env
	t.Setenv("HOME", "/root")
	readStatus = func() (*proc.Status, error) {
		return &proc.Status{
			UID:        [4]int{1000, 1000, 1000, 1000},
			GID:        [4]int{1000, 1000, 1000, 1000},
			NoNewPrivs: true,
		}, nil
	}
	t.Cleanup(func() { readStatus = proc.ReadStatus })

	require.NoError(t, VerifyAndResetDrop(false))

	u, err := user.Current()
	require.NoError(t, err)
	assert.Equal(t, u.HomeDir, os.Getenv("HOME"))
}

func TestVerifyAndResetDrop_RefusesFailedDrop(t *testing.T) {
	// a refused arrival mutates nothing: the reset only follows a proven drop
	t.Setenv("HOME", "/root")
	readStatus = func() (*proc.Status, error) {
		return &proc.Status{UID: [4]int{0, 0, 0, 0}, NoNewPrivs: false}, nil
	}
	t.Cleanup(func() { readStatus = proc.ReadStatus })

	err := VerifyAndResetDrop(false)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "want uid 1000")
	assert.Equal(t, "/root", os.Getenv("HOME"))
}

func TestVerifyAndResetDrop_RootResetsHome(t *testing.T) {
	t.Setenv("HOME", "/unexpected")
	readStatus = func() (*proc.Status, error) {
		return &proc.Status{NoNewPrivs: true}, nil
	}
	t.Cleanup(func() { readStatus = proc.ReadStatus })

	require.NoError(t, VerifyAndResetDrop(true))

	u, err := user.Current()
	require.NoError(t, err)
	assert.Equal(t, u.HomeDir, os.Getenv("HOME"))
}

func TestVerifyAndResetDrop_RootRefusesFailedDrop(t *testing.T) {
	t.Setenv("HOME", "/unexpected")
	readStatus = func() (*proc.Status, error) {
		return &proc.Status{UID: [4]int{1000, 1000, 1000, 1000}, NoNewPrivs: true}, nil
	}
	t.Cleanup(func() { readStatus = proc.ReadStatus })

	err := VerifyAndResetDrop(true)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "want uid 0")
	assert.Equal(t, "/unexpected", os.Getenv("HOME"))
}

func TestDropFilterNames_IsSubsetOfBootProfile(t *testing.T) {
	profile, err := seccomputil.BootProfile()
	require.NoError(t, err)
	budget := map[string]bool{}
	for _, name := range ProxiedRunCapNames() {
		budget["CAP_"+name] = true
	}
	inBudget := func(capName string) bool { return budget[capName] }

	dropFilter := dropFilterNames
	for _, rule := range profile.Syscalls {
		if rule.Includes == nil || !slices.ContainsFunc(rule.Includes.Caps, inBudget) {
			continue
		}
		for _, name := range rule.Names {
			// umount is left to the kernel's cap check — see dropFilterNames
			if name == "umount" {
				continue
			}
			assert.Contains(t, dropFilter, name, "the drop filter must deny the budget-gated %s", name)
		}
	}
}

func TestDropFilterNames_IsSubsetOfDefaultProfile(t *testing.T) {
	profile, err := seccomputil.DefaultProfile()
	require.NoError(t, err)

	for _, name := range dropFilterNames {
		gated := slices.ContainsFunc(profile.Syscalls, func(rule *seccomp.Syscall) bool {
			return rule.Includes != nil && slices.Contains(rule.Names, name)
		})
		assert.True(t, gated, "%s is not cap-gated in the default profile — denying it would break a capless workload", name)
	}
}
