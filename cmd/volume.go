package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
)

var volumeCmd = &cobra.Command{
	Use:   "volume",
	Short: "Manage ccbox volumes",
}

var (
	volumeCleanOptions docker.VolumeCleanOptions
	volumeCleanCmd     = &cobra.Command{
		Use:   "clean",
		Short: "Remove project volumes by default",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := volumeCleanOptions
			opts.ProjectDir = config.ProjectDir()
			return docker.VolumeClean(dock.MustNewCtxD(cmd.Context()), opts)
		},
	}
)

func init() {
	f := volumeCleanCmd.Flags()
	f.BoolVar(&volumeCleanOptions.Global, "global", false, "remove only shared global ccbox volumes")
	f.BoolVar(&volumeCleanOptions.All, "all", false, "remove ccbox volumes for all projects, including shared global volumes")
	volumeCleanCmd.MarkFlagsMutuallyExclusive("global", "all")

	volumeCmd.AddCommand(volumeCleanCmd)
}
