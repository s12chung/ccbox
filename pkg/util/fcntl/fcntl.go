// Package fcntl anchors kernel fcntl(2) locks on empty lockfiles — the kernel
// reports the holder's PID and releases the lock when the holder dies.
package fcntl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/s12chung/ccbox/pkg/util/osutil"
)

// TryEx takes a non-blocking exclusive lock at path — closing any descriptor
// for the file in the holding process releases the lock
func TryEx(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), osutil.Dir); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, osutil.SecretFile) // #nosec G304 -- caller's lock file
	if err != nil {
		return nil, err
	}
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// Owner returns the exclusive holder's PID — zero unless held by another process
func Owner(f *os.File) (int, error) {
	lock := unix.Flock_t{Type: unix.F_RDLCK}
	if err := unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock); err != nil || lock.Type == unix.F_UNLCK {
		return 0, err
	}
	if lock.Pid <= 1 {
		return 0, fmt.Errorf("%s: invalid lock owner %d", f.Name(), lock.Pid)
	}
	return int(lock.Pid), nil
}

// OwnerProcess returns the exclusive holder, nil unless held by another
// process — the caller must Release the returned process
func OwnerProcess(f *os.File) (*os.Process, error) {
	pid, err := Owner(f)
	if err != nil || pid == 0 {
		return nil, err
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil, err
	}
	// the PID may have been reused before FindProcess got the handle
	current, err := Owner(f)
	if err != nil || current != pid {
		if current != 0 {
			err = fmt.Errorf("%s: lock owner changed from %d to %d", f.Name(), pid, current)
		}
		return nil, errors.Join(err, proc.Release())
	}
	return proc, nil
}

// Wait takes a blocking shared lock on f, waiting out the exclusive holder
func Wait(f *os.File) error {
	return unix.FcntlFlock(f.Fd(), unix.F_SETLKW, &unix.Flock_t{Type: unix.F_RDLCK})
}
