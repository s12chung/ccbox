package docker

import (
	"io"
	"net"
	"os"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/errs"
)

// ExecOptions is the exec session's workload for the devbox's entrypoint to run.
type ExecOptions struct {
	RunOptions RunOptions // the devbox the session execs in

	Cmd []string // the session's exec argv, under its wrapper
}

// Exec boots into the devbox, then execs the session wired to the local terminal
func Exec(ctxD *dock.CtxD, o ExecOptions) error {
	return withHeldDevbox(ctxD, o.RunOptions, func(ctxD *dock.CtxD) error {
		return errs.Swallow(dock.ExecInteractive(ctxD, o.RunOptions.Name, o.Cmd), net.ErrClosed, os.ErrClosed, io.ErrClosedPipe)
	})
}
