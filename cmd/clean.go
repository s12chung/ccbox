package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove devbox containers or volumes",
}

var cleanContainersCmd = &cobra.Command{
	Use:   "containers",
	Short: "Remove this project's devbox containers",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return docker.ContainerClean(dock.MustNewCtxD(cmd.Context()), config.ProjectDir())
	},
}

var (
	volumeCleanOptions docker.VolumeCleanOptions
	cleanVolumesCmd    = &cobra.Command{
		Use:   "volumes",
		Short: "Remove this project's volumes by default",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := volumeCleanOptions
			opts.ProjectDir = config.ProjectDir()
			return docker.VolumeClean(dock.MustNewCtxD(cmd.Context()), opts)
		},
	}
)

func init() {
	f := cleanVolumesCmd.Flags()
	f.BoolVar(&volumeCleanOptions.Global, "global", false, "remove only shared global ccbox volumes")
	f.BoolVar(&volumeCleanOptions.All, "all", false, "remove ccbox volumes for all projects, including shared global volumes")
	cleanVolumesCmd.MarkFlagsMutuallyExclusive("global", "all")

	cleanCmd.AddCommand(cleanContainersCmd, cleanVolumesCmd)
}
