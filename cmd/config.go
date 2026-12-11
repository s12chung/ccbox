package cmd

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/dockerfile"
	"github.com/s12chung/ccbox/pkg/kit/globkit"
	"github.com/s12chung/ccbox/pkg/models/provider"
	"github.com/s12chung/ccbox/pkg/models/runtime"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/printutil"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/pkg/util/term"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Print the effective .ccbox.yaml, merged from the user and project configs and the flags",
	RunE: func(_ *cobra.Command, _ []string) error {
		return printConfig()
	},
}

// printConfig prints the effective .ccbox.yaml, with the loaded paths and the guard mounts' run effects
func printConfig() error {
	log.Info("# Run `ccbox config aliases` for the alias expansions")
	printLoadedPaths()
	if !confirmReadOnlyPaths() {
		return nil
	}
	out, err := yaml.Marshal(config)
	if err != nil {
		return err
	}
	log.Info(strings.TrimRight(string(out), "\n"))
	printGuardMountWarnings()
	return nil
}

// printLoadedPaths lists the config files loaded and not loaded, in load order
func printLoadedPaths() {
	loaded, notLoaded := cfg.LoadedPaths(config.ProjectDir())
	log.Info("\n# Config files, in load order:")
	for _, path := range loaded {
		log.Infof("#   %s", userdir.Tilde(path))
	}
	for _, path := range notLoaded {
		log.Infof("#   %s (not loaded)", userdir.Tilde(path))
	}
	log.Info("")
}

// confirmReadOnlyPaths asks before printing when read_only_globs matched globkit.MatchLimit
// paths or more — a stray `ccbox config` at home or / globs into everywhere.
func confirmReadOnlyPaths() bool {
	if !config.ManyReadOnlyMatches() {
		return true
	}
	question := fmt.Sprintf("read_only_globs matched %d+ paths in %s; print the config anyway?",
		globkit.MatchLimit, userdir.Tilde(config.ProjectDir()))
	if term.Confirm(question) {
		return true
	}
	log.Info("config aborted")
	return false
}

// printGuardMountWarnings prints what the guard mounts will do at run. Mask paths and bind
// hosts are present-checked; globs can't be, so all the globs are shown.
func printGuardMountWarnings() {
	tmpfsMasks := config.TmpfsMasksAbsent()
	volumeMasks := config.VolumeMasksAbsent()
	globs := config.ReadOnlyGlobs
	binds := config.ReadOnlyBindsAbsent()
	if len(tmpfsMasks) > 0 || len(volumeMasks) > 0 || len(globs) > 0 || len(binds) > 0 {
		log.Info("")
	}
	if len(tmpfsMasks) > 0 {
		log.Infof("# tmpfs_masks not in project, not masked: %s", strings.Join(tmpfsMasks, ", "))
	}
	if len(volumeMasks) > 0 {
		log.Infof("# volume_masks not in project, not masked: %s", strings.Join(volumeMasks, ", "))
	}
	if len(globs) > 0 {
		log.Infof("# read_only_globs matches re-mount read-only at run: %s", strings.Join(globs, ", "))
	}
	if len(binds) > 0 {
		log.Infof("# read_only_binds not on host, not mounted: %s", strings.Join(slices.Sorted(maps.Keys(binds)), ", "))
	}
}

var configInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Write a starter .ccbox.yaml template to fill in",
	RunE: func(_ *cobra.Command, _ []string) error {
		dir := config.ProjectDir()
		if err := cfg.Init(dir); err != nil {
			return err
		}
		log.Infof("wrote %s", cfg.ProjectConfigFile(dir))
		return nil
	},
}

var configAliasesCmd = &cobra.Command{
	Use:   "aliases",
	Short: "Print the domains each allowlist alias (ccbox-*) expands to",
	RunE: func(_ *cobra.Command, _ []string) error {
		printutil.PrintSections(aliasSections())
		log.Info("")
		log.Infof("# %s: the providers above, combined", provider.AllProvidersAlias)
		log.Infof("# %s: the runtimes above, combined", runtime.AllRuntimesAlias)
		return nil
	},
}

// aliasSections are `ccbox config aliases`' sections: every ccbox- alias's
// expansion, in print order
func aliasSections() []printutil.Section {
	return slices.Concat(
		[]printutil.Section{
			{Header: cfg.DefaultsAlias + ":"},
			{Header: "proxy.allowlist:", Items: cfg.AllowlistDefaults(), Depth: 1},
		},
		[]printutil.Section{{
			Header: cfg.SetHarnessAlias + " (cli " + config.CLIName() +
				"; a --vnc load adds the desktop's GUI app):",
			Items: config.SetHarnessDomains(),
		}},
		slicex.Map(provider.Set().All(), func(p provider.Provider) printutil.Section {
			return printutil.Section{Header: p.Alias() + ":", Items: p.Domains}
		}),
		slicex.Map(runtime.All(), func(r runtime.Runtime) printutil.Section {
			return printutil.Section{Header: r.Alias() + ":", Items: r.Domains}
		}),
	)
}

var configImagesCmd = &cobra.Command{
	Use:   "images",
	Short: "Manage the devbox build images",
}

var configImagesLatestCmd = &cobra.Command{
	Use:   "latest",
	Short: "Print the latest image pins as config YAML",
	RunE: func(cmd *cobra.Command, _ []string) error {
		images, err := dockerfile.LatestImages(cmd.Context())
		if err != nil {
			return err
		}
		out, err := cfg.ImagesYAML(images)
		if err != nil {
			return err
		}
		log.Info(out)
		return nil
	},
}

func init() {
	configImagesCmd.AddCommand(configImagesLatestCmd)
	configCmd.AddCommand(configInitCmd, configImagesCmd, configAliasesCmd)
}
