package cmd

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/dmap"
	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/dockerfile"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/prompt"
)

var buildCmd = &cobra.Command{
	Use:   "build",
	Short: "Build the devbox image",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := prompt.ConfirmBuild(miseState.isUserLevelSeeded); err != nil {
			return err
		}
		return build(cmd.Context(), buildVNC)
	},
}

// buildVNC is `build --vnc`: the image's desktop variant
var buildVNC bool

func init() {
	buildCmd.Flags().BoolVar(&buildVNC, "vnc", false, "build the --vnc variant's image (experimental)")
}

// build builds the image variant the mode asks for; `run` calls it too
func build(ctx context.Context, serveVNC bool) error {
	projectDir := config.ProjectDir()
	images := config.Images

	for _, path := range []string{mise.ProjectConfigPath(projectDir), mise.UserConfigPath()} {
		if err := mise.Lock(ctx, images.Mise, path, mise.LockOptions{SkipFresh: true}); err != nil {
			return err
		}
	}
	buildContext, err := mise.BuildFS(embedBuildContext, projectDir)
	if err != nil {
		return err
	}
	buildContext, err = dockerfile.PatchFS(buildContext, miseRuntimes, images)
	if err != nil {
		return err
	}

	buildMap := dmap.NewBuildMap(projectDir, miseState.isProjectLevel, serveVNC)
	return docker.Build(ctx, buildContext, buildMap.Options())
}
