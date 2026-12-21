package cmd

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/cobrakit"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var containerCmd = &cobra.Command{
	Use:   "container",
	Short: "Manage devbox containers",
}

var containerLsCmd = cobrakit.DupCmd(psCmd, "ls")

var containerCleanCmd = &cobra.Command{
	Use:   cleanCmdUse,
	Short: "Remove this project's devbox containers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		deleted, err := docker.ContainerClean(dock.MustNewCtxD(cmd.Context()), config.ProjectDir())
		if len(deleted) == 0 {
			log.Info("no ccbox containers deleted")
		} else {
			log.Info("DELETED CONTAINER\n" + strings.Join(deleted, "\n"))
		}
		return err
	},
}

func init() { containerCmd.AddCommand(containerLsCmd, containerCleanCmd) }
