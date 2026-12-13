package fcntl

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
)

func TestTryEx_RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	require.NoError(t, os.Symlink(filepath.Join(dir, "target"), path))

	f, err := TryEx(path)
	require.ErrorIs(t, err, unix.ELOOP)
	assert.Nil(t, f)
}

func TestOwnerProcess_ReturnsNilForSameProcess(t *testing.T) {
	f, err := TryEx(filepath.Join(t.TempDir(), "nested", "lock"))
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()

	proc, err := OwnerProcess(f)
	require.NoError(t, err)
	assert.Nil(t, proc)
}

func TestOwnerProcess_ClosedFile(t *testing.T) {
	f, err := TryEx(filepath.Join(t.TempDir(), "lock"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	proc, err := OwnerProcess(f)
	require.ErrorIs(t, err, unix.EBADF)
	assert.Nil(t, proc)
}

func TestWait_ClosedFile(t *testing.T) {
	f, err := TryEx(filepath.Join(t.TempDir(), "lock"))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	require.ErrorIs(t, Wait(f), unix.EBADF)
}

func TestWait_BlocksUntilOwnerExits(t *testing.T) {
	// The parent keeps the empty lockfile open while the child locks it by path.
	f, err := os.Create(filepath.Join(t.TempDir(), "lock")) // #nosec G304 -- fixed name under t.TempDir()
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	pid, release := runChildHolderProcess(t, f)

	// The parent should see the child as the lock owner.
	proc, err := OwnerProcess(f)
	require.NoError(t, err)
	require.NotNil(t, proc)
	assert.Equal(t, pid, proc.Pid)
	require.NoError(t, proc.Release())

	// A competing exclusive lock should fail immediately.
	other, err := TryEx(f.Name())
	require.Error(t, err)
	assert.True(t, errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EACCES), "%v", err)
	assert.Nil(t, other)

	// A shared lock should block until the child exits.
	done := make(chan error, 1)
	go func() { done <- Wait(f) }()
	requireBlocked(t, done)
	release()
	requireCompleted(t, done)
}

func requireBlocked(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("Wait returned while held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
}

func requireCompleted(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("Wait still blocked after holder exited")
	}
}

// runChildHolderProcess uses cmdgen to start a child process that holds the lock.
func runChildHolderProcess(t *testing.T, f *os.File) (int, func()) {
	t.Helper()
	cmd := cmdgen.Stdio(t.Context(), os.Args[0], "-test.run=^TestLockOwnerSubprocess$")
	cmd.Dir, cmd.Stdin = filepath.Dir(f.Name()), nil
	cmd.Env = append(os.Environ(), "FCNTL_TEST_HOLDER=1")
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	release := sync.OnceFunc(func() {
		assert.NoError(t, stdin.Close())
		assert.NoError(t, cmd.Wait())
	})
	t.Cleanup(release)
	require.Eventually(t, func() bool {
		pid, err := Owner(f)
		return assert.NoError(t, err) && pid == cmd.Process.Pid
	}, 3*time.Second, 10*time.Millisecond)
	return cmd.Process.Pid, release
}

// TestLockOwnerSubprocess runs in the child process started by runChildHolderProcess.
func TestLockOwnerSubprocess(t *testing.T) {
	if os.Getenv("FCNTL_TEST_HOLDER") != "1" {
		t.Skip("subprocess only")
	}
	f, err := TryEx("lock")
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
	runtime.KeepAlive(f) // Leave the lock for the kernel to release on exit.
}
