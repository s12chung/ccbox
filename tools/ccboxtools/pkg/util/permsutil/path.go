// Package permsutil reads filesystem ownership and permissions.
package permsutil

import (
	"errors"
	"os"
	"syscall"
)

// PathPerms is a path's ownership and shared-write posture.
type PathPerms struct {
	UID             uint32
	GID             uint32
	IsGroupWritable bool
	IsWorldWritable bool
}

// NewPathPerms reads path's ownership and shared-write posture.
func NewPathPerms(path string) (PathPerms, error) {
	info, err := os.Stat(path)
	if err != nil {
		return PathPerms{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return PathPerms{}, errors.New("ownership unavailable")
	}
	return PathPerms{
		UID:             stat.Uid,
		GID:             stat.Gid,
		IsGroupWritable: info.Mode().Perm()&0o020 != 0,
		IsWorldWritable: info.Mode().Perm()&0o002 != 0,
	}, nil
}
