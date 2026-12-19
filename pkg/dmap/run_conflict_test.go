package dmap

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/util/must"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

func TestConflictErr(t *testing.T) {
	plain, proxy := plainRun(), proxyRun()
	unlabeled := plain
	unlabeled.ProjectDir = ""
	invalid := plain.withRunConfig("{")
	_, unreadable := pkginfo.RunConfigFromJSON("{")
	require.Error(t, unreadable)

	tests := []struct {
		name string
		o, c testRun
		want string
	}{
		{"Plain", plain, plain, ""},
		{"Proxy", proxy, proxy, ""},
		{"UnlabeledPreLabel", plain, unlabeled, conflict("not matching the project label")},
		{"UnlabeledPreLabel_Proxy", proxy, unlabeled, conflict("not matching the project label and with the proxy")},
		{"DifferingProxy", plain, proxy, conflict("without the proxy")},
		{"UnreadableRunEnv", invalid, plain, "run env: " + unreadable.Error()},
		{"UnreadableEnv", plain, invalid, "devbox env: " + unreadable.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runConflictErr("ccbox-proj", docker.RunSpec(tt.o), docker.RunSpec(tt.c))
			if tt.want == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.want)
			}
		})
	}
}

func TestConflictErr_EnvAsks(t *testing.T) {
	hostbridgePorts := []string{pkginfo.HostBridgePort}
	shareImageClipboard := plainRun().withRunConfig(body(pkginfo.RunConfig{
		CLIVersion: pkginfo.LatestVersion, HostGatewayTCP: hostbridgePorts, IsImageClipboardEnabled: true,
	}))
	shareURI := plainRun().withRunConfig(body(pkginfo.RunConfig{
		CLIVersion: pkginfo.LatestVersion, HostGatewayTCP: hostbridgePorts, IsURIHandlingEnabled: true,
	}))
	shareBoth := plainRun().withRunConfig(body(pkginfo.RunConfig{
		CLIVersion: pkginfo.LatestVersion, HostGatewayTCP: hostbridgePorts, IsImageClipboardEnabled: true, IsURIHandlingEnabled: true,
	}))

	tests := []struct {
		name string
		o, c testRun
		want string // empty: the devbox answers the run's asks
	}{
		{
			name: "Ports",
			o:    plainRun().withPorts("3000", "7200"),
			c:    plainRun().withPorts("3000", "7200"),
		},
		{
			name: "DifferingPorts",
			o:    plainRun().withPorts("3000"),
			c:    plainRun(),
			want: conflict("published none (command asks 3000)"),
		},
		{
			name: "SwappedPorts",
			o:    plainRun().withPorts("3000"),
			c:    plainRun().withPorts("9700", "12345"),
			want: conflict("published 9700, 12345 (command asks 3000)"),
		},
		{
			name: "HostGateway",
			o:    plainRun().withHostGateway("5432"),
			c:    plainRun().withHostGateway("5432"),
		},
		{
			name: "HostGatewayOrderless",
			o:    plainRun().withHostGateway("5432", "6379"),
			c:    plainRun().withHostGateway("6379", "5432"),
		},
		{
			name: "DifferingHostGateway",
			o:    plainRun().withHostGateway("3306"),
			c:    plainRun().withHostGateway("5432", "6379"),
			want: conflict("opened host gateway 5432, 6379 (command asks 3306)"),
		},
		{name: "ImageClipboardEnabled", o: shareImageClipboard, c: shareImageClipboard},
		{
			name: "ImageClipboardAgainstManualGateway",
			o:    shareImageClipboard,
			c:    plainRun().withHostGateway(hostbridgePorts...),
			want: conflict("image clipboard sharing disabled (command asks enabled)"),
		},
		{
			name: "ManualGatewayAgainstImageClipboard",
			o:    plainRun().withHostGateway(hostbridgePorts...),
			c:    shareImageClipboard,
			want: conflict("image clipboard sharing enabled (command asks disabled)"),
		},
		{name: "URIHandlingEnabled", o: shareURI, c: shareURI},
		{name: "BothEnabled", o: shareBoth, c: shareBoth},
		{
			name: "EnableURIHandling", o: shareBoth, c: shareImageClipboard,
			want: conflict("URI handling disabled (command asks enabled)"),
		},
		{
			name: "DisableURIHandling", o: shareImageClipboard, c: shareBoth,
			want: conflict("URI handling enabled (command asks disabled)"),
		},
		{
			name: "ImageClipboardAgainstURIHandling", o: shareImageClipboard, c: shareURI,
			want: conflict("image clipboard sharing disabled (command asks enabled) and URI handling enabled (command asks disabled)"),
		},
		{
			name: "URIHandlingAgainstImageClipboard", o: shareURI, c: shareImageClipboard,
			want: conflict("image clipboard sharing enabled (command asks disabled) and URI handling disabled (command asks enabled)"),
		},
		{
			name: "CLI",
			o:    plainRun().withCLIEnv("pi", "0.9.2"),
			c:    plainRun().withCLIEnv("pi", "0.9.2"),
		},
		{
			name: "DifferingCLIVersion",
			o:    plainRun().withCLIEnv("pi", "0.9.2"),
			c:    plainRun(),
			want: conflict("cli version latest (command asks 0.9.2)"),
		},
		{
			name: "DifferingCLIName",
			o:    plainRun().withCLIEnv("claude", pkginfo.LatestVersion),
			c:    plainRun(),
			want: conflict("installed cli pi (command asks claude)"),
		},
		{
			name: "GUIApp",
			o:    plainRun().withGUIAppEnv("ide", "1.2.3"),
			c:    plainRun().withGUIAppEnv("ide", "1.2.3"),
		},
		{
			name: "DifferingGUIAppVersion",
			o:    plainRun().withGUIAppEnv("ide", "1.2.3"),
			c:    plainRun().withGUIAppEnv("ide", pkginfo.LatestVersion),
			want: conflict("gui app version latest (command asks 1.2.3)"),
		},
		{
			name: "DifferingGUIAppName",
			o:    plainRun().withGUIAppEnv("other", pkginfo.LatestVersion),
			c:    plainRun().withGUIAppEnv("ide", pkginfo.LatestVersion),
			want: conflict("installed gui app ide (command asks other)"),
		},
		{
			name: "GUIAppAgainstNone",
			o:    plainRun().withGUIAppEnv("ide", pkginfo.LatestVersion),
			c:    labeledRun(false, pkginfo.VNCConfigEnvVar+"={}"),
			want: conflict("gui app version none (command asks latest) and installed gui app none (command asks ide)"),
		},
		{
			name: "NoneAgainstGUIApp",
			o:    plainRun(),
			c:    plainRun().withGUIAppEnv("ide", pkginfo.LatestVersion),
			want: conflict("gui app version latest (command asks none) and installed gui app ide (command asks none)"),
		},
		{
			name: "ProxyAndPorts",
			o:    proxyRun().withPorts("3000"),
			c:    plainRun(),
			want: conflict("with the proxy and published none (command asks 3000)"),
		},
		{
			name: "ProxyAndHostGateway",
			o:    proxyRun().withHostGateway("3306"),
			c:    plainRun(),
			want: conflict("with the proxy and opened host gateway none (command asks 3306)"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runConflictErr("ccbox-proj", docker.RunSpec(tt.o), docker.RunSpec(tt.c))
			if tt.want == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.want)
			}
		})
	}
}

func conflict(divergences string) string {
	return "devbox ccbox-proj is already running for this project, " + divergences + " — exit its session or `docker rm -f ccbox-proj`"
}

type testRun docker.RunSpec

func plainRun() testRun { return labeledRun(false) }
func proxyRun() testRun { return labeledRun(true) }

func labeledRun(hasProxy bool, env ...string) testRun {
	return testRun{
		ProjectDir: "/host/proj",
		HasProxy:   hasProxy,
		Env:        slices.Concat(env, []string{pkginfo.EnvVar + "=" + freshPkgInfo, pkginfo.RunConfigEnvVar + "=" + freshRunConfig}),
	}
}

func (o testRun) withPorts(ports ...string) testRun {
	return o.withRunConfig(body(pkginfo.RunConfig{CLIVersion: pkginfo.LatestVersion, PortBindingsTCP: ports}))
}

func (o testRun) withHostGateway(ports ...string) testRun {
	return o.withRunConfig(runConfigBody(pkginfo.LatestVersion, ports))
}

func (o testRun) withCLIEnv(name, version string) testRun {
	o = o.withRunConfig(runConfigBody(version, nil))
	o.Env = append([]string{pkginfo.EnvVar + "=" + cliBody(name)}, o.Env...)
	return o
}

func (o testRun) withGUIAppEnv(name, version string) testRun {
	app := pkginfo.GUIPkgInfo{PkgInfo: pkginfo.PkgInfo{Name: name, Npm: &pkginfo.Npm{Package: "a"}}}
	o = o.withRunConfig(body(pkginfo.RunConfig{CLIVersion: pkginfo.LatestVersion, GUIAppVersion: &version}))
	o.Env = append([]string{pkginfo.VNCConfigEnvVar + "=" + body(pkginfo.VNCInfo{GUIApp: &app})}, o.Env...)
	return o
}

func (o testRun) withRunConfig(body string) testRun {
	o.Env = append([]string{pkginfo.RunConfigEnvVar + "=" + body}, o.Env...)
	return o
}

// cliBody renders a CLI_PKGINFO env body in the host's shape
func cliBody(name string) string {
	return body(pkginfo.PkgInfo{Name: name, Npm: &pkginfo.Npm{Package: "a"}})
}

// body renders a pkginfo env body in the host's shape
func body[T any](v T) string { return string(must.Get(json.Marshal(v))) }

var (
	freshPkgInfo   = cliBody("pi")
	freshRunConfig = runConfigBody(pkginfo.LatestVersion, nil)
)

// runConfigBody renders a CCBOX_CONFIG env body in the host's shape
func runConfigBody(version string, gateway []string) string {
	return body(pkginfo.RunConfig{CLIVersion: version, HostGatewayTCP: gateway})
}
