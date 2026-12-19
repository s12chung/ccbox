package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/cobrakit"
	"github.com/s12chung/ccbox/pkg/kit/dock"
)

var containerCmd = &cobra.Command{
	Use:   "container",
	Short: "Manage devbox containers",
}

var containerLsCmd = cobrakit.DupCmd(psCmd, "ls")

var containerCleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove this project's devbox containers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return docker.ContainerClean(dock.MustNewCtxD(cmd.Context()), config.ProjectDir())
	},
}

func init() { containerCmd.AddCommand(containerLsCmd, containerCleanCmd) }
