// Package cobrakit contains cobra helpers
package cobrakit

import "github.com/spf13/cobra"

// DupCmd shallow-copies a leaf command with a new usage string and optional aliases.
// Call it before registering the command or configuring flags to avoid sharing Cobra state.
func DupCmd(cmd *cobra.Command, use string, aliases ...string) *cobra.Command {
	dup := *cmd
	dup.Use = use
	dup.Aliases = aliases
	return &dup
}

// WithinCmd reports whether cmd is c or any of its subcommands
func WithinCmd(cmd, c *cobra.Command) bool {
	for cur := cmd; cur != nil; cur = cur.Parent() {
		if cur == c {
			return true
		}
	}
	return false
}

// Group is a titled help-view section of commands
type Group struct {
	ID    string
	Title string
	Cmds  []*cobra.Command
}

// AddGroupedCommands adds the groups and commands in view order: sections and
// their commands render as given
func AddGroupedCommands(root *cobra.Command, groups []Group) {
	cobra.EnableCommandSorting = false // package-wide: subcommand lists render in registration order too
	var count int
	for _, group := range groups {
		count += len(group.Cmds)
	}
	cmds := make([]*cobra.Command, 0, count)
	for _, group := range groups {
		root.AddGroup(&cobra.Group{ID: group.ID, Title: group.Title})
		for _, c := range group.Cmds {
			c.GroupID = group.ID
			cmds = append(cmds, c)
		}
	}
	root.AddCommand(cmds...)
}
