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

func TestStartDetached(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "child.log")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 2 {
		cmd, err := StartDetached(ctx, path, "sh", "-c", "printf child >&2")
		require.NoError(t, err)
		require.NoError(t, cmd.Wait())
		assert.True(t, cmd.SysProcAttr.Setsid)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- test log under t.TempDir()
	require.NoError(t, err)
	assert.Equal(t, "childchild", string(data))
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

func TestLimitedOutput(t *testing.T) {
	cmd := LimitedOutput(t.Context(), 3, "sh", "-c", "printf abc; printf def >&2")
	stdout, err := cmd.Output()
	require.NoError(t, err)
	assert.Equal(t, []byte("abc"), stdout)
}

func TestLimitedCmd_Run_ExitError(t *testing.T) {
	cmd := LimitedOutput(t.Context(), 16, "sh", "-c", "printf private >&2; exit 1")
	err := cmd.Run()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, []byte("private"), exitErr.Stderr)
	assert.NotContains(t, err.Error(), "private")
}

func TestLimitedCmd_Output_Overflow(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"Stdout", "printf abcd"},
		{"Stderr", "printf abcd >&2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := LimitedOutput(t.Context(), 3, "sh", "-c", tc.script)
			data, err := cmd.Output()
			require.ErrorContains(t, err, "exceeds 3 bytes")
			assert.LessOrEqual(t, len(data), 3)
		})
	}
}

func TestBuffer_Write_Boundary(t *testing.T) {
	out := buffer{limit: 1}
	n, err := out.Write([]byte("x"))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = out.Write([]byte("y"))
	require.Error(t, err)
	assert.Zero(t, n)
}
