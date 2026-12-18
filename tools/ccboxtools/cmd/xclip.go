package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge/xclip"
)

var xclipCmd = &cobra.Command{
	Use:                "xclip",
	Short:              "Read a PNG from the host clipboard",
	Hidden:             true,
	DisableFlagParsing: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		command, err := xclip.Parse(args)
		if err != nil {
			return err
		}
		data, err := command.Run(cmd.Context(), xclip.URL, xclip.TokenPath)
		if err != nil {
			return err
		}
		_, err = cmd.OutOrStdout().Write(data)
		return err
	},
}
