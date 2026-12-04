package cmd

import (
	"context"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/sandbox"
)

var dropCmd = cmdWithExec(cmdWithExecParams{
	Use:   "drop [--] [command...]",
	Short: "Protect a session's mounts, drop privileges, and exec its command",
	Run: func(_ context.Context, args []string) error {
		return sandbox.Drop(args)
	},
})

func init() {
	dropCmd.Hidden = true
	rootCmd.AddCommand(dropCmd)
}
