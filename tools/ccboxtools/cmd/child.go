package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/entrypoint"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
)

var childCmd = &cobra.Command{
	Use:    "child",
	Short:  "Run internal child processes",
	Hidden: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := rootCmd.PersistentPreRunE(cmd, args); err != nil {
			return err
		}
		if err := identity.VerifyAndResetDrop(true); err != nil {
			return err
		}
		if proxy.Proxied() {
			return proxy.RequireNetNS()
		}
		return nil
	},
}

var childInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install shared CLI and GUI packages",
	RunE:  func(cmd *cobra.Command, _ []string) error { return entrypoint.RunChild(cmd.Context(), vncInfo) },
}

func init() { childCmd.AddCommand(childInstallCmd) }
