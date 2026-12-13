package pidfile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
)

func TestHold_CreatesEmptyFile(t *testing.T) {
	f, err := Hold(filepath.Join(t.TempDir(), "tmp", "server.pid"))

	require.NoError(t, err)
	info, err := f.Stat()
	require.NoError(t, err)
	require.Zero(t, info.Size())
	require.NoError(t, f.Close())
}

func TestKill_LockedFile(t *testing.T) {
	path, done := runChildHolderProcess(t)

	require.NoError(t, Kill(path))
	require.NoFileExists(t, path)
	requireKilled(t, done)
}

// runChildHolderProcess uses cmdgen to rerun the test binary as the PID file owner.
func runChildHolderProcess(t *testing.T) (string, <-chan error) {
	t.Helper()
	dir := t.TempDir()
	cmd := cmdgen.Stdio(t.Context(), os.Args[0], "-test.run=^TestLockOwnerSubprocess$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PIDFILE_TEST_OWNER=1")
	require.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	// The PID file exists before Hold acquires the lock, so wait for the child's ready marker.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.FileExists(c, filepath.Join(dir, "ready"))
	}, 3*time.Second, 10*time.Millisecond)

	return filepath.Join(dir, "server.pid"), done
}

func requireKilled(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		status, ok := exit.Sys().(syscall.WaitStatus)
		require.True(t, ok)
		assert.Equal(t, syscall.SIGKILL, status.Signal())
	case <-time.After(3 * time.Second):
		t.Fatal("owner still running after Kill")
	}
}

func TestKill_RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	path := filepath.Join(dir, "server.pid")
	require.NoError(t, os.WriteFile(target, []byte("untouched"), osutil.SecretFile))
	require.NoError(t, os.Symlink(target, path))

	require.ErrorIs(t, Kill(path), syscall.ELOOP)

	link, err := os.Readlink(path)
	require.NoError(t, err)
	assert.Equal(t, target, link)
	data, err := os.ReadFile(target) // #nosec G304 -- fixed name under t.TempDir()
	require.NoError(t, err)
	assert.Equal(t, "untouched", string(data))
}

func TestKill_MissingFile(t *testing.T) {
	require.NoError(t, Kill(filepath.Join(t.TempDir(), "missing.pid")))
}

func TestKill_UnlockedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.pid")
	pid := []byte(strconv.Itoa(os.Getpid())) // PID in file is not ownership, even if process is live
	require.NoError(t, os.WriteFile(path, pid, osutil.SecretFile))

	require.NoError(t, Kill(path))

	require.NoFileExists(t, path)
}

// TestLockOwnerSubprocess runs in the child process started by runChildHolderProcess.
func TestLockOwnerSubprocess(t *testing.T) {
	if os.Getenv("PIDFILE_TEST_OWNER") != "1" {
		t.Skip("subprocess only")
	}
	f, err := Hold("server.pid")
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	require.NoError(t, os.WriteFile("ready", nil, osutil.SecretFile))
	time.Sleep(time.Minute) // Keep the lock until the parent kills us.
}
