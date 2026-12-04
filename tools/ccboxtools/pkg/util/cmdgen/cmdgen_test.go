package cmdgen

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelfArgv(t *testing.T) {
	self, err := os.Executable()
	require.NoError(t, err)

	argv, err := SelfArgv("sandbox", "child")

	require.NoError(t, err)
	assert.Equal(t, []string{self, "sandbox", "child"}, argv)
}

func TestStdio(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	cmd := Stdio(ctx, "sh", "-c", "exit 0")

	assert.Equal(t, "sh", filepath.Base(cmd.Path))
	assert.Equal(t, []string{"sh", "-c", "exit 0"}, cmd.Args)
	assert.Same(t, os.Stdin, cmd.Stdin)
	assert.Same(t, os.Stdout, cmd.Stdout)
	assert.Same(t, os.Stderr, cmd.Stderr)
}

func TestSyscallCmd_Run_ErrorsWithoutBin(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no bin on PATH

	err := SyscallCmd{Bin: "ccbox-definitely-not-a-binary"}.Run()

	require.ErrorIs(t, err, exec.ErrNotFound)
}
