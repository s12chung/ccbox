package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xclip"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xdgopen"
)

var shimCmd = &cobra.Command{Use: "shim", Short: "Run a host bridge shim", Hidden: true}

func init() {
	shimCmd.AddCommand(
		newShimCmd("xclip", "Read a PNG from the host clipboard", xclip.Parse),
		newShimCmd("xdg-open", "Forward a URI to the host", xdgopen.Parse),
	)
}

func newShimCmd(use, short string, parse hostbridge.Parser) *cobra.Command {
	return &cobra.Command{
		Use:                use,
		Short:              short,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return parse.Run(cmd.Context(), args, cmd.OutOrStdout())
		},
	}
}
