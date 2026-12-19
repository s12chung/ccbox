package cmd

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/dmap"
	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

var proxyCmd = &cobra.Command{
	Use:   "proxy",
	Short: "Manage the devbox's egress wall",
}

var proxyReloadCmd = &cobra.Command{
	Use:   "reload",
	Short: "Reload the allowlist for all running proxied devboxes in this project",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		f := configFlags()
		f.VNC = true // Include the GUI app even when headless is the default.
		vncConfig, err := cfg.Load(config.ProjectDir(), f)
		if err != nil {
			return err
		}

		if vncConfig.Proxy == nil {
			return errors.New("cannot reload the allowlist: proxy disabled in config")
		}
		running, err := docker.IsAnyDevboxRunning(dock.MustNewCtxD(cmd.Context()), dmap.ProxiedDevboxNames(config.ProjectDir()))
		if err != nil {
			return err
		}
		if !running {
			return errors.New("no proxied devbox running; boot one with `ccbox run` or `ccbox exec`")
		}
		return reloadProxies(vncConfig)
	},
}

func init() { proxyCmd.AddCommand(proxyReloadCmd) }

func reloadProxies(vncConfig *cfg.Config) error {
	headless := *vncConfig
	headless.VNC = nil
	for _, variant := range []*cfg.Config{&headless, vncConfig} {
		proxy := dmap.NewProxyMap(variant)
		changed, err := proxy.Refresh()
		if err != nil {
			return err
		}
		log.Infof("%s:", proxy.DevboxName())
		reportReload(changed)
	}
	return nil
}

func reportReload(changed string) {
	if changed == "" {
		log.Info("allow list reloaded: no changes")
		return
	}
	log.Info("allow list reloaded:\n" + changed)
}
