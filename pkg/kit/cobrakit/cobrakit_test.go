package cobrakit

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDupCmd(t *testing.T) {
	ls := &cobra.Command{Use: "ls [name]", Aliases: []string{"list"}}
	ps := DupCmd(ls, "ps", "status", "processes")

	assert.NotSame(t, ls, ps)
	assert.Equal(t, "ps", ps.Use)
	assert.Equal(t, []string{"status", "processes"}, ps.Aliases)
}

func TestWithinCmd(t *testing.T) {
	sub, subSub := &cobra.Command{Use: "sub"}, &cobra.Command{Use: "subsub"}
	root := &cobra.Command{Use: "root"}
	root.AddCommand(sub)
	sub.AddCommand(subSub)

	strangerSub := &cobra.Command{Use: "strangersub"}
	stranger := &cobra.Command{Use: "stranger"}
	stranger.AddCommand(strangerSub)

	tests := []struct {
		name string
		cmd  *cobra.Command
		want bool
	}{
		{name: "the command itself", cmd: root, want: true},
		{name: "a subcommand", cmd: sub, want: true},
		{name: "a subcommand's subcommand", cmd: subSub, want: true},
		{name: "an unrelated command", cmd: stranger, want: false},
		{name: "an unrelated command's subcommand", cmd: strangerSub, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, WithinCmd(tt.cmd, root))
		})
	}
}

func TestAddGroupedCommands(t *testing.T) {
	// alphabetical order differs from registration, so view order is observable
	first, second := &cobra.Command{Use: "zeta"}, &cobra.Command{Use: "alpha"}
	third, fourth := &cobra.Command{Use: "mud"}, &cobra.Command{Use: "aardvark"}
	root := &cobra.Command{Use: "root"}

	AddGroupedCommands(root, []Group{
		{ID: "one", Title: "One:", Cmds: []*cobra.Command{first, second}},
		{ID: "two", Title: "Two:", Cmds: []*cobra.Command{third, fourth}},
	})

	groups := root.Groups()
	require.Len(t, groups, 2)
	assert.Equal(t, "One:", groups[0].Title)
	assert.Equal(t, "Two:", groups[1].Title)

	cmds := root.Commands()
	names := make([]string, 0, len(cmds))
	for _, c := range cmds {
		names = append(names, c.Name())
	}
	assert.Equal(t, []string{"zeta", "alpha", "mud", "aardvark"}, names)
	assert.Equal(t, "one", first.GroupID)
	assert.Equal(t, "two", fourth.GroupID)
}
