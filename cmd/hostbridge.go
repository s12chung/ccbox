package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/hostbridge"
)

var hostBridgeServerCmd = &cobra.Command{
	Use:    "hostbridge-server",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE:   func(cmd *cobra.Command, _ []string) error { return hostbridge.Serve(cmd.Context()) },
}
