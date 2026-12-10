package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/entrypoint"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/proxy"
)

// The sandbox subcommands run inside the container, re-exec'd by the boot and by
// exec sessions — users don't type them.
var sandboxCmd = &cobra.Command{
	Use:    "sandbox",
	Short:  "Enter isolated, dropped container processes",
	Hidden: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := rootCmd.PersistentPreRunE(cmd, args); err != nil {
			return err
		}
		if err := identity.VerifyAndResetDrop(false); err != nil {
			return err
		}
		if proxy.Proxied() {
			return proxy.RequireNetNS()
		}
		return nil
	},
}

var sandboxExecCmd = cmdWithExec(cmdWithExecParams{
	Use:   "exec [--] [command...]",
	Short: "Exec a dropped session command",
	Run:   entrypoint.SandboxExec,
})

var sandboxDesktopCmd = &cobra.Command{
	Use:   "desktop",
	Short: "Exec the dropped desktop session",
	RunE:  func(_ *cobra.Command, _ []string) error { return entrypoint.ExecDesktop(vncInfo) },
}

func init() { sandboxCmd.AddCommand(sandboxExecCmd, sandboxDesktopCmd) }
