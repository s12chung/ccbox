package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/hostbridge"
	"github.com/s12chung/ccbox/pkg/hostbridge/clipboard"
)

var clipboardServerCmd = &cobra.Command{
	Use:    "clipboard-server",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return hostbridge.Serve(cmd.Context(), clipboard.NewRoutes().SetRoutes)
	},
}
