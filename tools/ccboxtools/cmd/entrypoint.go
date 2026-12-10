package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/entrypoint"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
)

var entrypointCmd = &cobra.Command{
	Use:   "entrypoint",
	Short: "Enter the container boot or an exec session",
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := rootCmd.PersistentPreRunE(cmd, args); err != nil {
			return err
		}
		return identity.VerifyEntrypoint(cmd.Context(), proxy.Proxied())
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		return entrypoint.Run(cmd.Context(), vncInfo)
	},
}

var entrypointExecCmd = cmdWithExec(cmdWithExecParams{
	Use:   "exec [--] [command...]",
	Short: "Enter an isolated, dropped exec session",
	Run:   entrypoint.Exec,
})

func init() { entrypointCmd.AddCommand(entrypointExecCmd) }
