package cmd

import (
	"errors"

	"github.com/docker/go-units"
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/printutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var volumeCmd = &cobra.Command{
	Use:   "volume",
	Short: "Manage ccbox volumes",
}

var volumeLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List project volumes and their sizes by default",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		statuses, err := docker.VolumeStatuses(dock.MustNewCtxD(cmd.Context()), volumeOptions())
		if err != nil {
			return err
		}
		if len(statuses) == 0 {
			log.Info("no ccbox volumes in this scope")
			return nil
		}
		return printVolumeStatuses("NAME", statuses)
	},
}

var volumeCleanCmd = &cobra.Command{
	Use:   cleanCmdUse,
	Short: "Remove project volumes by default",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		deleted, err := docker.VolumeClean(dock.MustNewCtxD(cmd.Context()), volumeOptions())
		if len(deleted) == 0 {
			log.Info("no ccbox volumes deleted")
			return err
		}
		return errors.Join(err, printVolumeStatuses("DELETED VOLUME", deleted))
	},
}

func printVolumeStatuses(header string, statuses []docker.VolumeStatus) error {
	rows := printutil.NewTable(header, "SIZE")
	for _, s := range statuses {
		size := "N/A"
		if s.Size >= 0 {
			size = units.HumanSize(float64(s.Size))
		}
		rows.Row(s.Name, size)
	}
	return rows.Print()
}

var volumeFlags docker.VolumeOptions

func volumeOptions() docker.VolumeOptions {
	opts := volumeFlags
	opts.ProjectDir = config.ProjectDir()
	return opts
}

func init() {
	f := volumeCmd.PersistentFlags()
	f.BoolVar(&volumeFlags.Global, "global", false, "only shared global ccbox volumes")
	f.BoolVar(&volumeFlags.All, "all", false, "ccbox volumes for all projects, including shared global volumes")
	volumeCmd.MarkFlagsMutuallyExclusive("global", "all")

	volumeCmd.AddCommand(volumeLsCmd, volumeCleanCmd)
}
