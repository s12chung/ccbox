// Package pidfile identifies a running process by the lock it holds on an empty file.
package pidfile

import (
	"errors"
	"os"

	"github.com/s12chung/ccbox/pkg/util/fcntl"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// Hold identifies this process as the owner until the file closes.
func Hold(path string) (*os.File, error) { return fcntl.TryEx(path) }

// Kill stops the lock owner, waits for the lock to be released, then removes the file.
// Callers must prevent another process from taking the lock between release and removal.
func Kill(path string) error {
	f, err := osutil.OpenNoFollow(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer log.Defer("close PID file", f.Close)

	proc, err := fcntl.OwnerProcess(f)
	if err != nil {
		return err
	}
	if proc == nil {
		return os.Remove(path)
	}

	defer log.Defer("release process", proc.Release)
	if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	if err := fcntl.Wait(f); err != nil {
		return err
	}
	return os.Remove(path)
}
