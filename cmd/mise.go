package cmd

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/kit/misekit"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/prompt"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var miseCmd = &cobra.Command{
	Use:   "mise",
	Short: "Manage the devbox's mise config",
}

var miseUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update the mise config's tool selection",
	RunE:  func(cmd *cobra.Command, _ []string) error { return miseUpdate(cmd.Context()) },
}

// miseUpdate re-picks the target config's tools — the current selection
// pre-filled — then syncs the pick into the config's regions, existing pins
// preserved
func miseUpdate(ctx context.Context) error {
	path, err := mise.TargetConfigPath(config.ProjectDir(), miseFlags.userAsk)
	if err != nil {
		return err
	}
	state, err := mise.ReadToolState(path)
	if err != nil {
		return err
	}
	configSet, err := promptConfigSet(ctx, path, state)
	if err != nil {
		return err
	}
	return mise.Sync(path, configSet)
}

var miseInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Pick the project's tools and write a starter mise.toml",
	RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := seedMiseConfig(cmd.Context(), mise.ProjectConfigPath(config.ProjectDir()))
		return err
	},
}

var miseLockCmd = &cobra.Command{
	Use:   "lock",
	Short: "Generate the mise config's lockfile",
	RunE:  func(cmd *cobra.Command, _ []string) error { return miseLock(cmd.Context()) },
}

func miseLock(ctx context.Context) error {
	path, err := mise.TargetConfigPath(config.ProjectDir(), miseFlags.userAsk)
	if err != nil {
		return err
	}
	return mise.Lock(ctx, config.Images.Mise, path, miseFlags.lockOptions)
}

var miseFlags struct {
	userAsk     bool
	lockOptions mise.LockOptions
}

func init() {
	miseCmd.AddCommand(miseInitCmd, miseLockCmd, miseUpdateCmd)

	miseUpdateCmd.Flags().BoolVar(&miseFlags.userAsk, "user", false, "target the user-level config (~/.ccbox/mise.toml)")
	miseLockCmd.Flags().BoolVar(&miseFlags.userAsk, "user", false, "target the user-level config (~/.ccbox/mise.toml)")
	miseLockCmd.Flags().BoolVar(&miseFlags.lockOptions.Bump, "bump", false, "re-resolve the config's locked versions")
	miseLockCmd.Flags().BoolVar(&miseFlags.lockOptions.DryRun, "dry-run", false, "preview the resolution, writing nothing")
}

// seedMiseConfig seeds path with the mise tools picker's pick when path is
// missing — an existing config is never touched. Reports whether it seeded.
func seedMiseConfig(ctx context.Context, path string) (bool, error) {
	if osutil.Present(path) {
		return false, nil
	}
	configSet, err := promptConfigSet(ctx, path, mise.SeedToolState())
	if err != nil {
		return false, err
	}
	if err := mise.SeedConfig(path, configSet); err != nil {
		return false, err
	}
	log.Infof("seeded mise config at: %s", userdir.Tilde(path))
	return true, nil
}

// promptConfigSet picks the mise tools and resolves their pins — the pick
// fetched off each source's latests
func promptConfigSet(ctx context.Context, savePath string, state mise.ToolState) (mise.ConfigSet, error) {
	state.VersionFunc = misekit.LatestVersion
	tools, packages, err := prompt.MiseTools(savePath, state)
	if err != nil {
		return mise.ConfigSet{}, err
	}

	log.Infof("fetching latest tool versions to define %s constraints", mise.ConfigName)
	resolved, err := mise.ResolvedTools(ctx, tools, state)
	if err != nil {
		return mise.ConfigSet{}, err
	}
	return mise.ConfigSet{Tools: resolved, Packages: packages}, nil
}
