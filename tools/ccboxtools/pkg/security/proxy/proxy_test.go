package proxy

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsolatedArgv(t *testing.T) {
	t.Setenv(proxyEnv, "http://proxy")
	assert.Equal(t,
		[]string{
			"nsenter", "--net=" + netnsPath, "--",
			"unshare",
			"--pid", "--fork", "--mount-proc", "--ipc", "--propagation=private", "--kill-child",
			"--",
			ccboxBin, "drop", "--",
			"/usr/local/bin/ccboxtools", "sandbox", "child",
		},
		IsolatedArgv("/usr/local/bin/ccboxtools", "sandbox", "child"),
	)

	// a second call must not bleed argv into the shared chain
	first := IsolatedArgv("one")
	second := IsolatedArgv("two")
	assert.Equal(t, []string{"two"}, second[len(first)-1:], "argv aliases the chain")
}

func TestIsolatedCmd(t *testing.T) {
	t.Setenv(proxyEnv, "http://proxy")
	cmd, err := IsolatedCmd(t.Context(), "/usr/local/bin/desktop")
	require.NoError(t, err)

	assert.Equal(t, append(NetworkChain(), SessionChain("/usr/local/bin/desktop")...), cmd.Args)
	assert.Contains(t, cmd.Env, "HOME="+dropHome,
		"the boot's HOME=/root is unwritable for the dropped process: re-aim it at the drop target's home")
	assert.Same(t, os.Stdout, cmd.Stdout)
	assert.Same(t, os.Stderr, cmd.Stderr)
}

func TestSameNetNS(t *testing.T) {
	// the verdict is keyed to the environment — an egress-walled devbox sits in the
	// pinned netns, anything else doesn't — so compare against the files directly
	// (a missing procfs just means not in the netns, like SameNetNS reads it)
	self, selfErr := os.Stat("/proc/self/ns/net")
	pinned, pinnedErr := os.Stat(netnsPath)
	inNetns := selfErr == nil && pinnedErr == nil && os.SameFile(self, pinned)
	assert.Equal(t, inNetns, SameNetNS())
}

func TestRequireNetNS(t *testing.T) {
	// in an egress-walled devbox the test process itself sits in the pinned
	// netns: both verdicts are correct, keyed to the live environment
	if SameNetNS() {
		require.NoError(t, RequireNetNS())
		return
	}
	err := RequireNetNS()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not in the egress wall's netns")
}
