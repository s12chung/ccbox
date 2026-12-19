//go:build !darwin && !linux

package imageclipboard

import "errors"

func toolForOS() tool {
	return unavailableTool{errors.New("clipboard image reads are not supported on this host")}
}
