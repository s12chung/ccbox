// Package shims installs the host bridge commands enabled for a devbox.
package shims

import (
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xclip"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xdgopen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

type shim struct {
	isEnabled bool
	install   func() error
}

// Install exposes the enabled commands on the devbox's PATH.
func Install(config pkginfo.RunConfig) error {
	shims := []shim{
		{config.IsImageClipboardEnabled, xclip.InstallShim},
		{config.IsURIHandlingEnabled, xdgopen.InstallShim},
	}
	for _, s := range shims {
		if !s.isEnabled {
			continue
		}
		if err := s.install(); err != nil {
			return err
		}
	}
	return nil
}
