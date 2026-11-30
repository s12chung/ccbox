// Package size measures filesystem sizes.
package size

import (
	"errors"
	"io/fs"
	"path/filepath"
)

// DirOver reports whether dir exceeds limit, excluding .git contents and symlink
// targets.
func DirOver(dir string, limit int64) (bool, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > limit {
			return fs.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return total > limit, err
}
