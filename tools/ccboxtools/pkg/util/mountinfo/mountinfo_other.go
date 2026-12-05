//go:build !linux

package mountinfo

import "errors"

func isReadOnly(string) (bool, error) {
	return false, errors.New("mount info requires linux")
}
