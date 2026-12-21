package cmd

import (
	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/printutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var psCmd = &cobra.Command{
	Use:   "ps",
	Short: "List this project's devboxes and their live sessions",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		statuses, err := docker.DevboxStatuses(dock.MustNewCtxD(cmd.Context()), config.ProjectDir())
		if err != nil {
			return err
		}
		return printDevboxStatuses(statuses)
	},
}

// printDevboxStatuses prints the statuses as a docker ps-style table
func printDevboxStatuses(statuses []docker.DevboxStatus) error {
	if len(statuses) == 0 {
		log.Info("no devboxes for this project — boot one with `ccbox run` or `ccbox exec`")
		return nil
	}

	rows := printutil.NewTable("NAME", "STATE", "EXECS")
	for _, s := range statuses {
		name := s.Name
		if s.Foreground {
			name += " (foregrounded)"
		}
		rows.Row(name, s.State, s.Execs)
	}
	return rows.Print()
}
