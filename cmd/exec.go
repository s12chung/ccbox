package cmd

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/dmap"
	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/prompt"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var execMode dmap.ExecMode

// execCmd execs a command in the devbox container; bare, it drops into a shell
var execCmd = &cobra.Command{
	Use:                   "exec [command...]",
	Short:                 "Exec a command in the devbox, or shell in when no command is given",
	Args:                  cobra.ArbitraryArgs,
	DisableFlagsInUseLine: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		execMode.Shell, execMode.Args = true, args
		return execSession(cmd.Context(), execMode)
	},
}

// execSession boots the devbox if it isn't up, then execs the session in it — the
// egress wall per the config and --no-proxy
func execSession(ctx context.Context, mode dmap.ExecMode) error {
	var proxyOptions *docker.ProxyOptions
	if config.Proxy != nil {
		proxyOptions = dmap.NewProxyMap(config).Options(reportReload)
	}
	runOptions, clean, err := prepareRun(proxyOptions)
	if err != nil {
		return err
	}
	defer log.Defer("clean run files", clean)

	ctxD := dock.MustNewCtxD(ctx)
	running, err := docker.IsDevboxRunning(ctxD, runOptions)
	if err != nil {
		return err
	}
	if !running {
		if err := prompt.ConfirmExec(miseState.isUserLevelSeeded); err != nil {
			return err
		}
		if err := build(ctx, config.IsVNC()); err != nil {
			return err
		}
	}
	//nolint:contextcheck // ctxD carries ctx; docker derives its signal-aware child
	return docker.Exec(ctxD, dmap.NewExecMap(config.CLI()).Options(runOptions, mode, proxyOptions != nil))
}

func init() {
	for _, c := range []*cobra.Command{rootCmd, execCmd} {
		rf := c.Flags()
		rf.BoolVar(&flags.NoProxy, "no-proxy", false, "run without the egress wall: direct network access")
	}
	execCmd.Flags().SetInterspersed(false)
}
