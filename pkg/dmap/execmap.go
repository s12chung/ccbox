package dmap

import (
	"strings"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/models/cli"
)

// ExecMode is the exec session's mode: a shell's argv, or the CLI's own launch
type ExecMode struct {
	Shell bool // true execs Args (bare: bash); false launches the CLI's cmd
	Args  []string
}

// ExecMap maps the exec session's mode to the docker pkg exec options
type ExecMap struct {
	cli cli.CLI
}

// NewExecMap returns a new ExecMap
func NewExecMap(c cli.CLI) *ExecMap { return &ExecMap{cli: c} }

// Options returns the Docker exec options for mode.
func (em *ExecMap) Options(runOptions docker.RunOptions, mode ExecMode) docker.ExecOptions {
	return docker.ExecOptions{RunOptions: runOptions, Cmd: em.cmd(mode)}
}

func (em *ExecMap) cmd(mode ExecMode) []string {
	var argv []string
	if mode.Shell {
		argv = mode.Args
		if len(argv) == 0 {
			argv = []string{"bash"}
		}
	} else {
		argv = strings.Fields(em.cli.Cmd)
	}
	return append([]string{"ccboxtools", "entrypoint", "exec", "--"}, argv...)
}
