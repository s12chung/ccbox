package sandbox

import (
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
)

func TestDrop_Empty(t *testing.T) {
	err := Drop(nil)

	require.EqualError(t, err, "no command to drop")
}

func TestIsolatedArgv(t *testing.T) {
	t.Setenv("http_proxy", "http://proxy")
	assert.Equal(t,
		append(proxy.NetworkChain(),
			"unshare",
			"--pid", "--fork", "--mount-proc", "--ipc", "--propagation=private", "--kill-child",
			"--",
			ccboxBin, "drop", "--",
			"/usr/local/bin/ccboxtools", "sandbox", "child"),
		IsolatedArgv("/usr/local/bin/ccboxtools", "sandbox", "child"),
	)

	// a second call must not bleed argv into the shared chain
	first := IsolatedArgv("one")
	second := IsolatedArgv("two")
	assert.Equal(t, []string{"two"}, second[len(first)-1:], "argv aliases the chain")
}

func TestIsolatedArgv_NoProxy(t *testing.T) {
	t.Setenv("http_proxy", "")

	assert.Equal(t, slices.Concat(namespacePrefix, []string{ccboxBin, "drop", "--", "command"}), IsolatedArgv("command"))
}

func TestRestrictedRootArgv(t *testing.T) {
	t.Setenv("http_proxy", "http://proxy")

	assert.Equal(t, slices.Concat(proxy.NetworkChain(), namespacePrefix, []string{
		"setpriv",
		"--reuid=0", "--regid=0", "--clear-groups",
		"--inh-caps=-all", "--ambient-caps=-all", "--bounding-set=-all",
		"--seccomp-filter=/run/ccbox/drop-filter.bpf", "--no-new-privs", "--",
		ccboxBin, "child", "install",
	}), RestrictedRootArgv(ccboxBin, "child", "install"))
}

func TestIsolatedCmd(t *testing.T) {
	t.Setenv("http_proxy", "http://proxy")
	cmd, err := IsolatedCmd(t.Context(), "/usr/local/bin/desktop")
	require.NoError(t, err)

	assert.Equal(t, slices.Concat(proxy.NetworkChain(), namespacePrefix,
		[]string{ccboxBin, "drop", "--", "/usr/local/bin/desktop"}), cmd.Args)
	assert.Contains(t, cmd.Env, "HOME="+dropHome,
		"the boot's HOME=/root is unwritable for the dropped process: re-aim it at the drop target's home")
	assert.Same(t, os.Stdout, cmd.Stdout)
	assert.Same(t, os.Stderr, cmd.Stderr)
}
