package cfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/s12chung/ccbox/pkg/cfg/expand"
	"github.com/s12chung/ccbox/pkg/kit/globkit"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/models/guiapp"
	"github.com/s12chung/ccbox/pkg/models/provider"
	"github.com/s12chung/ccbox/pkg/models/runtime"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/mapx"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

// Config is the loaded .ccbox.yaml
type Config struct {
	CLIRef         string            // the coding CLI to install + launch, as name@version
	Images         Images            // the devbox image's FROM refs
	DefaultVariant *DefaultVariant   // the default variant ask's section — the devbox the config's own ask boots
	HostGateway    *HostGateway      // the host tcp ports' section; nil names no ports
	VNC            *VNC              // the desktop's session: its GUI app; nil on a headless run
	TmpfsMasks     []string          // project-relative paths to mask with a writable tmpfs
	VolumeMasks    []string          // project-relative dirs to mask with a persistent per-project volume
	ReadOnlyGlobs  []string          // project-relative globs to re-mount read-only
	ReadOnlyBinds  map[string]string // host path → container mount path, bound read-only
	Share          Share             // host resources available across sessions
	Proxy          *Proxy            // the egress wall's section; nil runs without it

	projectDir string

	// cache the allowlist's alias expansion and the read_only_binds' path resolutions
	expandedReadOnlyBinds map[string]string
	expandedAllowlist     []string
}

// Share selects host resources available to every session in the devbox.
type Share struct {
	Env            []string
	ImageClipboard bool
	URIHandling    *URIHandling
}

// URIHandling controls access to the host's non-file URI handlers.
type URIHandling struct{}

// HasHostBridge reports whether any shared resource needs the host bridge.
func (s Share) HasHostBridge() bool { return s.ImageClipboard || s.URIHandling != nil }

// VNC is the desktop's session: the GUI app it installs and launches. A nil VNC
// runs headless — the GUI app resolvers panic unless Config.HasGUIApp.
type VNC struct {
	// GUIAppRef is the GUI app to install + launch, as name@version; nil means no GUI app
	GUIAppRef *string
}

// GUIAppName is the GUIAppRef's app.
func (v *VNC) GUIAppName() string {
	name, _, _ := strings.Cut(*v.GUIAppRef, "@")
	return name
}

// GUIAppVersion is the GUIAppRef's version — "latest" or an exact one.
func (v *VNC) GUIAppVersion() *string {
	_, version, _ := strings.Cut(*v.GUIAppRef, "@")
	return &version
}

// GUIApp resolves the GUIAppRef's app.
func (v *VNC) GUIApp() *guiapp.GUIApp { return guiapp.MustFor(v.GUIAppName()) }

// InfoJSON renders the desktop's session as the VNCConfigEnvVar JSON — {} without a GUI app.
func (v *VNC) InfoJSON() (string, error) {
	var info pkginfo.VNCInfo
	if v.GUIAppRef != nil {
		info.GUIApp = &v.GUIApp().GUIPkgInfo
	}
	body, err := json.Marshal(info)
	if err != nil {
		return "", fmt.Errorf("vnc config: %w", err)
	}
	return string(body), nil
}

// DefaultVariant is the default variant ask's section — the devbox the config's
// own ask boots. A nil section binds no ports.
type DefaultVariant struct {
	// PortBindings binds tcp ports on localhost, container port = host port
	PortBindings PortBindings
}

// PortBindings is the tcp port bindings' section.
type PortBindings struct {
	// TCP is the ports to bind on localhost
	TCP []string
}

// HostGateway is the host tcp ports' section — what the devbox may reach on the
// host. A nil section names no ports.
type HostGateway struct {
	// TCP is the host ports to reach at host.docker.internal
	TCP []string
}

// Proxy is the egress wall's section — the seeded file carries the on default. A
// nil Proxy runs without it.
type Proxy struct {
	// Allowlist is the domains the egress wall lets through; each entry also matches
	// all its subdomains
	Allowlist []string
}

// Images pins the Dockerfile.tmpl's FROM image refs
type Images struct {
	Base string `yaml:"base"` // the base stage's ref — debian's trixie snapshot slim
	Mise string `yaml:"mise"` // the mise stage's ref — ghcr.io/jdx/mise's release tag
}

type imagesConfig struct {
	Images Images `yaml:"images"`
}

// ImagesYAML renders image pins as a config section.
func ImagesYAML(images Images) (string, error) {
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(imagesConfig{Images: images}); err != nil {
		return "", err
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// ProjectDir is the project dir the config was loaded from
func (c *Config) ProjectDir() string { return c.projectDir }

// IsVNC reports whether the run serves the desktop — the vnc section's presence.
func (c *Config) IsVNC() bool { return c.VNC != nil }

// HasGUIApp reports whether the run installs + launches a GUI app — the vnc
// section naming one.
func (c *Config) HasGUIApp() bool { return c.IsVNC() && c.VNC.GUIAppRef != nil }

// isDefaultVariant returns true if the resolved VNC and Proxy enabledness matches filesConfig
func (c *Config) isDefaultVariant(filesConfig Config) bool {
	return c.IsVNC() == filesConfig.IsVNC() && (c.Proxy != nil) == (filesConfig.Proxy != nil)
}

// CLIName is the CLIRef's cli.
func (c *Config) CLIName() string {
	name, _, _ := strings.Cut(c.CLIRef, "@")
	return name
}

// CLIVersion is the CLIRef's version — "latest" or an exact one.
func (c *Config) CLIVersion() string {
	_, version, _ := strings.Cut(c.CLIRef, "@")
	return version
}

// CLI resolves the config's cli to its cli.CLI; MustFor is infallible for a
// loaded config
func (c *Config) CLI() cli.CLI { return cli.MustFor(c.CLIName()) }

// PortBindingsTCP is the run's tcp ports to bind — nil off the default variant's ask
func (c *Config) PortBindingsTCP() []string {
	if c.DefaultVariant == nil {
		return nil
	}
	return c.DefaultVariant.PortBindings.TCP
}

// HostGatewayTCP is the host tcp ports the devbox may reach — nil without the section
func (c *Config) HostGatewayTCP() []string {
	if c.HostGateway == nil {
		return nil
	}
	return c.HostGateway.TCP
}

// HasHostGateway reports whether the devbox needs host.docker.internal
func (c *Config) HasHostGateway() bool { return len(c.HostGatewayTCP()) > 0 || c.Share.HasHostBridge() }

// TmpfsMasksPresent filters TmpfsMasks to the paths present in the project
func (c *Config) TmpfsMasksPresent() []string { return osutil.PathsPresent(c.projectDir, c.TmpfsMasks) }

// TmpfsMasksAbsent filters TmpfsMasks to the paths NOT present in the project
func (c *Config) TmpfsMasksAbsent() []string {
	return slicex.Minus(c.TmpfsMasks, osutil.PathsPresent(c.projectDir, c.TmpfsMasks))
}

// TmpfsMasksDirs filters TmpfsMasks to the dirs present in the project
func (c *Config) TmpfsMasksDirs() []string { return osutil.DirsPresent(c.projectDir, c.TmpfsMasks) }

// TmpfsMasksFiles filters TmpfsMasks to the files present in the project
func (c *Config) TmpfsMasksFiles() []string { return osutil.FilesPresent(c.projectDir, c.TmpfsMasks) }

// VolumeMasksPresent filters VolumeMasks to the dirs present in the project
func (c *Config) VolumeMasksPresent() []string {
	return osutil.DirsPresent(c.projectDir, c.VolumeMasks)
}

// VolumeMasksAbsent filters VolumeMasks to the dirs NOT present in the project
func (c *Config) VolumeMasksAbsent() []string {
	return slicex.Minus(c.VolumeMasks, osutil.DirsPresent(c.projectDir, c.VolumeMasks))
}

func (c *Config) readOnlyGlobsMatchers() []globkit.Matcher {
	globs := make([]globkit.Matcher, 0, len(c.ReadOnlyGlobs))
	for _, g := range c.ReadOnlyGlobs {
		globs = append(globs, globkit.DoubleStarRooted(g))
	}
	return globs
}

// ReadOnlyPathsPresent matches ReadOnlyGlobs against the project to actual paths,
// minus masked paths and covered matches — a kept match covers the matches under it
func (c *Config) ReadOnlyPathsPresent() []string {
	covered := map[string]bool{}
	for _, mask := range slices.Concat(c.TmpfsMasks, c.VolumeMasks) {
		covered[mask] = true
	}
	var paths []string
	for _, match := range globkit.WalkMatches(c.projectDir, c.readOnlyGlobsMatchers()...) {
		dir := match
		for dir != "." && !covered[dir] {
			dir = filepath.Dir(dir)
		}
		if dir != "." {
			continue // a mask or a kept match covers it
		}
		covered[match] = true
		paths = append(paths, match)
	}
	slices.Sort(paths)
	return paths
}

// ManyReadOnlyMatches reports whether ReadOnlyPathsPresent() matches globkit.MatchLimit
// paths or more
func (c *Config) ManyReadOnlyMatches() bool {
	return globkit.ManyMatches(c.projectDir, c.readOnlyGlobsMatchers()...)
}

// ReadOnlyBindsExpanded resolves the raw binds to host path → container mount path.
func (c *Config) ReadOnlyBindsExpanded() map[string]string {
	if c.expandedReadOnlyBinds == nil {
		expanded := make(map[string]string, len(c.ReadOnlyBinds))
		for host, mount := range c.ReadOnlyBinds {
			expanded[osutil.ExpandHome(host, userdir.MustHome())] = osutil.ExpandHome(mount, pkginfo.ContainerHome)
		}
		c.expandedReadOnlyBinds = mapx.NilIfEmpty(expanded)
	}
	return c.expandedReadOnlyBinds
}

// ReadOnlyBindsPresent filters ReadOnlyBindsExpanded() to the host paths present on disk
func (c *Config) ReadOnlyBindsPresent() map[string]string {
	return presentKeys(c.ReadOnlyBindsExpanded())
}

// ReadOnlyBindsAbsent filters ReadOnlyBindsExpanded() to the host paths NOT present on disk
func (c *Config) ReadOnlyBindsAbsent() map[string]string {
	return absentKeys(c.ReadOnlyBindsExpanded(), c.ReadOnlyBindsPresent())
}

// AllowlistExpanded expands Proxy.Allowlist's aliases in place
func (c *Config) AllowlistExpanded() []string {
	if c.expandedAllowlist == nil {
		expansions := map[string][]string{
			DefaultsAlias:   AllowlistDefaults(),
			SetHarnessAlias: c.SetHarnessDomains(),
		}
		for _, alias := range slices.Concat(provider.Set().Aliases(), runtime.Set().Aliases()) {
			expansions[alias] = expandDomain(alias)
		}
		c.expandedAllowlist = expand.Slice(c.Proxy.Allowlist, expansions)
	}
	return c.expandedAllowlist
}

// SetHarnessDomains is what SetHarnessAlias expands to on the config: the selected
// CLI's egress domains, its provider aliases expanded, plus the GUI app's download
// domains on a vnc load — only a desktop run downloads the app.
func (c *Config) SetHarnessDomains() []string {
	var domains []string
	for _, d := range c.CLI().Setup.Proxied.AllowDomains {
		domains = append(domains, expandDomain(d)...)
	}
	if c.HasGUIApp() {
		domains = append(domains, c.VNC.GUIApp().Setup.Proxied.AllowDomains...)
	}
	return domains
}

// allowlistAliases lists every allowlist alias: the providers' and runtimes' plus the
// expansion aliases
func allowlistAliases() []string {
	return slices.Concat(provider.Set().Aliases(), runtime.Set().Aliases(), []string{DefaultsAlias, SetHarnessAlias})
}

// expandDomain resolves one entry: a provider or runtime alias to its table domains,
// else the raw domain
func expandDomain(entry string) []string {
	for _, resolve := range []func(string) ([]string, bool){provider.Set().DomainsFor, runtime.Set().DomainsFor} {
		if domains, ok := resolve(entry); ok {
			return domains
		}
	}
	return []string{entry}
}

// MarshalYAML renders the effective config back in the input view's yaml-facing
// shape — what `ccbox config` prints.
func (c *Config) MarshalYAML() (any, error) {
	out := config{
		CLIRef:         new(c.CLIRef),
		Images:         new(images(c.Images)),
		DefaultVariant: c.marshalDefaultVariant(),
		HostGateway:    c.marshalHostGateway(),
		TmpfsMasks:     new(c.TmpfsMasksPresent()),
		VolumeMasks:    new(c.VolumeMasksPresent()),
		ReadOnlyGlobs:  new(c.ReadOnlyPathsPresent()),
		ReadOnlyBinds:  new(c.ReadOnlyBindsPresent()),
		Share: &share{
			Env:            new(c.Share.Env),
			ImageClipboard: new(c.Share.ImageClipboard),
		},
	}
	if c.IsVNC() {
		out.VNC = &vnc{Enabled: new(true), GUIAppRef: c.VNC.GUIAppRef}
	}
	if c.Share.URIHandling != nil {
		out.Share.URIHandling = &uriHandling{Enabled: new(true)}
	}
	if c.Proxy != nil {
		out.Proxy = &proxy{Enabled: new(true), Allowlist: c.Proxy.Allowlist}
	}
	return out, nil
}

// marshalDefaultVariant renders the section the default ask binds, omitted when it
// binds no ports
func (c *Config) marshalDefaultVariant() *defaultVariant {
	if c.DefaultVariant == nil || len(c.DefaultVariant.PortBindings.TCP) == 0 {
		return nil
	}
	return &defaultVariant{PortBindings: &portBindings{TCP: strings.Join(c.DefaultVariant.PortBindings.TCP, ",")}}
}

// marshalHostGateway renders the section, omitted when it names no ports
func (c *Config) marshalHostGateway() *hostGateway {
	if len(c.HostGatewayTCP()) == 0 {
		return nil
	}
	return &hostGateway{TCP: strings.Join(c.HostGatewayTCP(), ",")}
}

// RunConfigJSON renders the config's asks as the RunConfigEnvVar JSON
func (c *Config) RunConfigJSON() (string, error) {
	var guiAppVersion *string
	if c.HasGUIApp() {
		guiAppVersion = c.VNC.GUIAppVersion()
	}
	body, err := json.Marshal(pkginfo.RunConfig{
		CLIVersion:              c.CLIVersion(),
		GUIAppVersion:           guiAppVersion,
		PortBindingsTCP:         c.PortBindingsTCP(),
		HostGatewayTCP:          c.HostGatewayTCP(),
		IsImageClipboardEnabled: c.Share.ImageClipboard,
		IsURIHandlingEnabled:    c.Share.URIHandling != nil,
	})
	if err != nil {
		return "", fmt.Errorf("run config: %w", err)
	}
	return string(body), nil
}

// presentKeys filters binds to the keys present on disk, file or dir
func presentKeys(binds map[string]string) map[string]string {
	present := make(map[string]string, len(binds))
	for key, value := range binds {
		if _, err := os.Stat(key); err == nil { // #nosec G703 -- key is the user's own path
			present[key] = value
		}
	}
	return mapx.NilIfEmpty(present)
}

// absentKeys filters binds to the keys missing from present
func absentKeys(binds, present map[string]string) map[string]string {
	absent := make(map[string]string, len(binds))
	for key, value := range binds {
		if _, ok := present[key]; !ok {
			absent[key] = value
		}
	}
	return mapx.NilIfEmpty(absent)
}
