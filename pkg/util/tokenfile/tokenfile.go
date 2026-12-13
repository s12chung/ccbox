// Package tokenfile manages bearer tokens shared through read-only directory binds.
package tokenfile

import (
	"crypto/rand"
	"encoding/base64"

	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
)

// Hold atomically publishes a fresh token and locks its inode until Release.
// Callers must serialize server lifetimes: replacing a file bypasses its old lock.
// The file uses osutil.File so a different UID can read the bind.
func Hold(path string) (string, *flock.Lock, error) {
	data, err := generate()
	if err != nil {
		return "", nil, err
	}
	if err := osutil.AtomicWriteFile(path, data); err != nil {
		return "", nil, err
	}
	lock, err := flock.TryEx(path)
	if err != nil {
		return "", nil, err
	}
	return string(data), lock, nil
}

func generate() ([]byte, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	return base64.RawURLEncoding.AppendEncode(nil, secret[:]), nil
}
