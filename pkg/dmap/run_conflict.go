package dmap

import (
	"fmt"
	"slices"
	"strings"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/ptrx"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

// runConflictErr refuses the run when a devbox under the run's own name is already
// running off diverging flags + config
func runConflictErr(name string, run, own docker.RunSpec) error {
	asked, err := parseAsks(run)
	if err != nil {
		return fmt.Errorf("run env: %w", err)
	}
	installed, err := parseAsks(own)
	if err != nil {
		return fmt.Errorf("devbox env: %w", err)
	}
	if divergences := installed.divergencesFrom(asked); len(divergences) > 0 {
		return fmt.Errorf("devbox %s is already running for this project, %s — exit its session or `docker rm -f %s`",
			name, strings.Join(divergences, " and "), name)
	}
	return nil
}

// devboxAsks are what a run asks of its devbox, which a running one must match to be reused
type devboxAsks struct {
	projectDir string
	hasProxy   bool
	env        envAsks
}

// divergencesFrom names where the devbox's asks differ from the run's, in the run's voice
func (own devboxAsks) divergencesFrom(asked devboxAsks) []string {
	var divergences []string
	if own.projectDir != asked.projectDir {
		divergences = append(divergences, "not matching the project label")
	}
	if own.hasProxy != asked.hasProxy {
		if asked.hasProxy {
			divergences = append(divergences, "with the proxy")
		} else {
			divergences = append(divergences, "without the proxy")
		}
	}
	return append(divergences, own.env.divergencesFrom(asked.env)...)
}

// envAsks are the asks carried through the devbox's env entries
type envAsks struct {
	boundTCP                []string // sorted: a port list's order carries no meaning
	gatewayTCP              []string // sorted: a port list's order carries no meaning
	isImageClipboardEnabled bool
	isURIHandlingEnabled    bool
	cli                     appAsk
	guiApp                  appAsk
}

// divergencesFrom names where the devbox's env-carried asks differ from the run's, in the run's voice
func (own envAsks) divergencesFrom(asked envAsks) []string {
	var divergences []string
	if !slices.Equal(own.boundTCP, asked.boundTCP) {
		divergences = append(divergences, fmt.Sprintf("published %s (command asks %s)",
			portsCSV(own.boundTCP), portsCSV(asked.boundTCP)))
	}
	if !slices.Equal(own.gatewayTCP, asked.gatewayTCP) {
		divergences = append(divergences, fmt.Sprintf("opened host gateway %s (command asks %s)",
			portsCSV(own.gatewayTCP), portsCSV(asked.gatewayTCP)))
	}
	if own.isImageClipboardEnabled != asked.isImageClipboardEnabled {
		divergences = append(divergences, sharingConflict("image clipboard sharing", asked.isImageClipboardEnabled))
	}
	if own.isURIHandlingEnabled != asked.isURIHandlingEnabled {
		divergences = append(divergences, sharingConflict("URI handling", asked.isURIHandlingEnabled))
	}
	divergences = append(divergences, own.cli.divergencesFrom("cli", asked.cli)...)
	divergences = append(divergences, own.guiApp.divergencesFrom("gui app", asked.guiApp)...)
	return divergences
}

func sharingConflict(name string, isEnabled bool) string {
	if isEnabled {
		return name + " disabled (command asks enabled)"
	}
	return name + " enabled (command asks disabled)"
}

// portsCSV renders the ports ascending — "3000, 5900"; "none" without any
func portsCSV(ports []string) string {
	if len(ports) == 0 {
		return "none"
	}
	return strings.Join(slicex.SortNumbers(ports), ", ")
}

// appAsk is an app's name and version — an empty name asks for none
type appAsk struct{ name, version string }

// divergencesFrom names where own's app differs from asked's, kind naming the app
func (a appAsk) divergencesFrom(kind string, asked appAsk) []string {
	var divergences []string
	if a.version != asked.version {
		divergences = append(divergences, fmt.Sprintf("%s version %s (command asks %s)", kind, noneIfEmpty(a.version), noneIfEmpty(asked.version)))
	}
	if a.name != asked.name {
		divergences = append(divergences, fmt.Sprintf("installed %s %s (command asks %s)", kind, noneIfEmpty(a.name), noneIfEmpty(asked.name)))
	}
	return divergences
}

func noneIfEmpty(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func parseAsks(spec docker.RunSpec) (devboxAsks, error) {
	env, err := parseEnvAsks(spec.Env)
	if err != nil {
		return devboxAsks{}, err
	}
	return devboxAsks{env: env, projectDir: spec.ProjectDir, hasProxy: spec.HasProxy}, nil
}

// parseEnvAsks reads the env-carried asks off a container env's entries
func parseEnvAsks(env []string) (envAsks, error) {
	config, err := pkginfo.RunConfigFromJSON(dock.EnvEntry(env, pkginfo.RunConfigEnvVar))
	if err != nil {
		return envAsks{}, err
	}
	info, err := pkginfo.FromJSON(dock.EnvEntry(env, pkginfo.EnvVar))
	if err != nil {
		return envAsks{}, err
	}
	guiApp, err := guiAppAsk(config, dock.EnvEntry(env, pkginfo.VNCConfigEnvVar))
	if err != nil {
		return envAsks{}, err
	}
	return envAsks{
		boundTCP:                slicex.SortNumbers(config.PortBindingsTCP),
		gatewayTCP:              slicex.SortNumbers(config.HostGatewayTCP),
		isImageClipboardEnabled: config.IsImageClipboardEnabled,
		isURIHandlingEnabled:    config.IsURIHandlingEnabled,
		cli:                     appAsk{name: info.Name, version: config.CLIVersion},
		guiApp:                  guiApp,
	}, nil
}

// guiAppAsk reads the GUI app's ask — the name off the VNCConfigEnvVar body, the
// version off the run config; none without a gui_app
func guiAppAsk(config pkginfo.RunConfig, vncConfig string) (appAsk, error) {
	if vncConfig == "" {
		return appAsk{}, nil
	}
	info, err := pkginfo.VNCInfoFromJSON(vncConfig)
	if err != nil {
		return appAsk{}, err
	}
	if info.GUIApp == nil {
		return appAsk{}, nil
	}
	return appAsk{name: info.GUIApp.Name, version: ptrx.Deref(config.GUIAppVersion)}, nil
}
