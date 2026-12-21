package cmd

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var imageCmd = &cobra.Command{
	Use:   "image",
	Short: "Manage ccbox images",
}

var imageLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List project images by default",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		statuses, err := docker.ImageStatuses(dock.MustNewCtxD(cmd.Context()), imageOptions())
		if err != nil {
			return err
		}
		if len(statuses) == 0 {
			log.Info("no ccbox images in this scope")
			return nil
		}
		return printImageStatuses("", statuses)
	},
}

var imageCleanCmd = &cobra.Command{
	Use:   cleanCmdUse,
	Short: "Remove unused project images by default",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		deleted, err := docker.ImageClean(dock.MustNewCtxD(cmd.Context()), imageOptions())
		if len(deleted) == 0 {
			log.Info("no ccbox images deleted")
			return err
		}
		return errors.Join(err, printImageStatuses("deleted", deleted))
	},
}

func printImageStatuses(action string, statuses []docker.ImageStatus) error {
	out := &bytes.Buffer{}
	rows := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(rows, "IMAGE ID\tTAGS\tSTATUS"); err != nil {
		return err
	}
	for _, s := range statuses {
		if _, err := fmt.Fprintf(rows, "%s\t%s\t%s\n", s.ID, cmp.Or(strings.Join(s.Tags, ", "), "<none>"), cmp.Or(s.SkipReason, action)); err != nil {
			return err
		}
	}
	if err := rows.Flush(); err != nil {
		return err
	}
	for line := range strings.Lines(out.String()) {
		log.Info(strings.TrimRight(line, " \n"))
	}
	return nil
}

var imageFlags docker.ImageOptions

func imageOptions() docker.ImageOptions {
	opts := imageFlags
	opts.ProjectDir = config.ProjectDir()
	return opts
}

func init() {
	f := imageCmd.PersistentFlags()
	f.BoolVar(&imageFlags.Global, "global", false, "only shared global ccbox images")
	f.BoolVar(&imageFlags.All, "all", false, "ccbox images for all projects, including shared global images")
	imageCmd.MarkFlagsMutuallyExclusive("global", "all")

	imageCmd.AddCommand(imageLsCmd, imageCleanCmd)
}
