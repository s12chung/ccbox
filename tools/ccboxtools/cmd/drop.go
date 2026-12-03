package cmd

import (
	"context"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
)

var dropCmd = cmdWithExec(cmdWithExecParams{
	Use:   "drop [--] [command...]",
	Short: "Set a proxied session's mounts, drop privileges, and exec its command",
	Run: func(_ context.Context, args []string) error {
		return proxy.DropSession(args)
	},
})

func init() {
	dropCmd.Hidden = true
	rootCmd.AddCommand(dropCmd)
}
