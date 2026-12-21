// Package cmd holds the ccbox cobra commands. It is thin: each command gathers
// config and calls one pkg/docker operation.
package cmd

import (
	"context"
	"embed"
	"os"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/dmap/share"
	"github.com/s12chung/ccbox/pkg/dockerfile"
	"github.com/s12chung/ccbox/pkg/kit/cobrakit"
	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/models/cli/clitmpl"
	"github.com/s12chung/ccbox/pkg/models/provider"
	"github.com/s12chung/ccbox/pkg/models/runtime"
	"github.com/s12chung/ccbox/pkg/prompt"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/flagptr"
	"github.com/s12chung/ccbox/pkg/util/must"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/errs"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// embedBuildContext is injected from main — package main can't be imported; it holds
// the Dockerfile and docker/*, the build context
var embedBuildContext embed.FS

var flags struct {
	CLI             *string
	PortBindingsTCP *string
	HostGatewayTCP  *string
	VNC             bool
	NoProxy         bool
}

// loaded once together before any command runs
var (
	config       *cfg.Config          // layered config (user < project < flags)
	miseRuntimes runtime.MiseRuntimes // the picked mise config's runtime selection
	miseState    struct {             // the run's mise-config state
		isProjectLevel    bool // whether the project carries its own mise config
		isUserLevelSeeded bool // whether this run seeded the user mise config
	}
)

var rootCmd = &cobra.Command{
	Use:           "ccbox",
	Short:         "Run your harness CLI in a hardened Docker devbox, booting it if needed",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return execSession(cmd.Context(), execMode)
	},
	PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
		if cmd == hostBridgeServerCmd || cobrakit.WithinCmd(cmd, doctorCmd) {
			return nil // Internal commands skip project config and interactive seeding
		}

		provider.Load() // before cli.Load: AllowDomains's firm rule and expansion depends on loaded providers
		runtime.Load()  // before rootSeed's picker and cfg.Load, which read runtime.All() and the aliases
		cli.Load()      // before rootSeed's picker and cfg.Load, which read cli.Names()
		if cmd.CalledAs() == cobra.ShellCompRequestCmd || cmd.CalledAs() == cobra.ShellCompNoDescRequestCmd {
			return nil
		}
		// Called by goreleaser for brew installs headlessly, where seeding/loading breaks
		for cur := cmd; cur != nil; cur = cur.Parent() {
			if cur.Name() == "completion" {
				return nil
			}
		}

		if err := rootSeed(cmd.Context()); err != nil {
			return err
		}
		var err error
		config, err = cfg.Load(mustGetwd(), configFlags())
		if err != nil {
			return err
		}
		miseRuntimes, err = runtime.FromMiseConfig(config.ProjectDir())
		if err != nil {
			return err
		}
		miseState.isProjectLevel = osutil.Present(mise.ProjectConfigPath(config.ProjectDir()))
		return prompt.ProjectDirSize(config.ProjectDir())
	},
}

func configFlags() cfg.Flags {
	return cfg.Flags{
		CLI:             flags.CLI,
		VNC:             flags.VNC,
		PortBindingsTCP: flags.PortBindingsTCP,
		HostGatewayTCP:  flags.HostGatewayTCP,
		NoProxy:         flags.NoProxy,
	}
}

// Execute runs the CLI
func Execute(buildContext embed.FS, version string) error {
	embedBuildContext = buildContext
	rootCmd.Version = version                                                    // build version
	return errs.Swallow(rootCmd.Execute(), prompt.ErrDeclined, pick.ErrCanceled) // these are not errors
}

func init() {
	// see run.go's init for more flags set for rootCmd
	pf := rootCmd.PersistentFlags()
	pf.Var(flagptr.String(&flags.CLI), "cli", "override the harness CLI set in .ccbox.yaml: name alone means latest, or name@version")
	pf.Var(flagptr.String(&flags.PortBindingsTCP), "port-bindings-tcp", "bind the devbox's tcp ports on localhost at the same port (comma-separated)")
	pf.Var(flagptr.String(&flags.HostGatewayTCP), "host-gateway-tcp", "let the devbox reach host tcp ports at host.docker.internal (comma-separated)")
	// unreachable error: "cli" is registered above
	must.Do(rootCmd.RegisterFlagCompletionFunc("cli", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		// a closure, so that cli.Load() runs first in PersistentPreRunE
		return cli.Names(), cobra.ShellCompDirectiveNoFileComp
	}))

	// remove "help" command to avoid confusion with --help: https://github.com/spf13/cobra/issues/587
	rootCmd.SetHelpCommand(&cobra.Command{Hidden: true})
	cobrakit.AddGroupedCommands(rootCmd, []cobrakit.Group{
		{ID: "session", Title: "Session:", Cmds: []*cobra.Command{execCmd, runCmd, psCmd, proxyCmd}},
		{ID: "resource", Title: "Resource:", Cmds: []*cobra.Command{buildCmd, containerCmd, imageCmd, volumeCmd}},
		{ID: "config", Title: "Config:", Cmds: []*cobra.Command{configCmd, miseCmd}},
		{ID: "other", Title: "Other:", Cmds: []*cobra.Command{doctorCmd, hostBridgeServerCmd}},
	})
}

// rootSeed seeds the user-level harness state if missing
func rootSeed(ctx context.Context) error {
	if err := share.SafeSeedAgentsMd(); err != nil {
		return err
	}
	if err := share.SafeSeedSkills(); err != nil {
		return err
	}
	if err := clitmpl.SafeSeedUserDir(); err != nil {
		return err
	}
	if err := provider.SafeSeedUserDir(); err != nil {
		return err
	}
	if err := runtime.SafeSeedUserDir(); err != nil {
		return err
	}
	if err := safeSeedUserConfig(ctx); err != nil {
		return err
	}
	var err error
	miseState.isUserLevelSeeded, err = seedMiseConfig(ctx, mise.UserConfigPath())
	return err
}

// safeSeedUserConfig seeds the user-level config template if missing
func safeSeedUserConfig(ctx context.Context) error {
	path := cfg.UserConfigFile()
	if osutil.Present(path) {
		return nil // the file already existed: no seed, so no prompt, no log
	}
	cliName, err := prompt.HarnessCLI(cli.All())
	if err != nil {
		return err
	}

	log.Info("fetching latest image tags to pin")
	refs, err := dockerfile.LatestImages(ctx)
	if err != nil {
		return err
	}
	if err := cfg.SeedConfig(path, cliName, refs); err != nil {
		return err
	}
	log.Infof("seeded config at: %s", userdir.Tilde(path))
	return nil
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return wd
}
