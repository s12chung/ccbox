package urihandling

import (
	"context"
	"errors"
	"os/exec"
)

type opener string

func (bin opener) open(ctx context.Context, uri string) error {
	if bin == "" {
		return errors.New("URI handling is not supported on this host")
	}
	// Leave both streams disconnected: launcher diagnostics can include the URI.
	cmd := exec.CommandContext(ctx, string(bin), uri) // #nosec G204 -- fixed launcher, one URI argument, no shell.
	err := cmd.Run()
	return errors.Join(ctx.Err(), err)
}
