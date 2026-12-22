package docker

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/stream"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/logmux"
)

func TestHoldDevbox_HoldHostReleaseCalledOnFail(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(blocked, nil, osutil.File))

	var releases int
	_, err := holdDevbox(&dock.CtxD{Ctx: t.Context()}, RunOptions{
		HoldersDir: blocked,
		HoldHost: func(context.Context) (func() error, error) {
			return func() error { releases++; return nil }, nil
		},
	})

	require.Error(t, err)
	assert.Equal(t, 1, releases)
}

func TestForegroundWait_Stop_Concurrent(t *testing.T) {
	wait := newForegroundWait()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(wait.Stop)
	}
	wg.Wait()

	select {
	case <-wait.done:
	default:
		t.Fatal("stop must close the foreground wait")
	}
}

func TestRunOptions_StreamOptions(t *testing.T) {
	var foreground bytes.Buffer
	withForeground := func(o RunOptions) RunOptions {
		o.Foreground = &Foreground{Writer: &foreground, wait: newForegroundWait()}
		return o
	}
	tests := []struct {
		name string
		o    RunOptions
	}{
		{name: "PlainHolders", o: withForeground(RunOptions{})},
		{name: "WalledHolders", o: withForeground(RunOptions{Proxy: &ProxyOptions{}})},
		{name: "WalledSession", o: RunOptions{Proxy: &ProxyOptions{}}},
		{name: "PlainSession", o: RunOptions{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, proxyLog := withLogFiles(t, tt.o)
			opts, err := o.streamOptions()
			require.NoError(t, err)
			assertWait(t, o, opts.ReadyWait)
			assertWriters(t, &foreground, o, opts.Writers)
			assertFiles(t, o, proxyLog, opts)
		})
	}
}

// withLogFiles aims o's log files at a test dir, yielding the proxy's path —
// set on o's options only with the egress wall, so a plain run's read finds no file
func withLogFiles(t *testing.T, o RunOptions) (RunOptions, string) {
	t.Helper()
	dir := t.TempDir()
	o.LogFile = filepath.Join(dir, "devbox.log")
	proxyLog := filepath.Join(dir, "proxy.log")
	if o.Proxy != nil {
		o.Proxy.LogFile = proxyLog
	}
	return o, proxyLog
}

// assertWait checks the ready wait: every run waits its boot's marker and
// its screen is only for the session holding no foreground view
func assertWait(t *testing.T, o RunOptions, wait *stream.ReadyWait) {
	t.Helper()
	require.NotNil(t, wait)
	assert.Equal(t, pkginfo.ReadyMarker, wait.Marker)
	if o.Foreground != nil {
		assert.Nil(t, wait.Screen, "the holders' foreground view needs no wait screen")
	} else {
		assert.NotNil(t, wait.Screen, "the session's wait view colors stdout")
	}
}

// assertWriters checks the stream's sinks: the file sink first, the holders'
// foreground view appended
func assertWriters(t *testing.T, fg io.Writer, o RunOptions, writers []io.Writer) {
	t.Helper()
	if o.Foreground != nil {
		require.Len(t, writers, 2, "the file sink and the holders' foreground view")
		assert.Same(t, fg, writers[1])
		return
	}
	assert.Len(t, writers, 1, "the plain session streams the file sink alone")
}

// assertFiles writes a boot line — and with the egress wall, a muxed tinyproxy line —
// through the stream's sink, then checks the OnEnd'd files: the boot's lines
// file whole, tinyproxy's tag-stripped, no proxy file without the egress wall
func assertFiles(t *testing.T, o RunOptions, proxyLog string, opts stream.Options) {
	t.Helper()
	_, err := opts.Writers[0].Write([]byte("boot: installing\n"))
	require.NoError(t, err)
	if o.Proxy != nil {
		muxed := &bytes.Buffer{}
		_, err = logmux.NewMuxer(pkginfo.ProxyMuxName, muxed).Write([]byte("INFO listening\n"))
		require.NoError(t, err)
		_, err = opts.Writers[0].Write(muxed.Bytes())
		require.NoError(t, err)
	}
	require.NoError(t, opts.OnEnd(), "the stream's cleanup runs clean")

	bootBody, err := os.ReadFile(o.LogFile) // #nosec G304 -- the test's own log file
	require.NoError(t, err)
	assert.Equal(t, "boot: installing\n", string(bootBody))
	proxyBody, err := os.ReadFile(proxyLog) // #nosec G304 -- the test's own log file
	if o.Proxy != nil {
		require.NoError(t, err)
		assert.Equal(t, "INFO listening\n", string(proxyBody), "tinyproxy's lines file without their tag")
	} else {
		assert.ErrorIs(t, err, fs.ErrNotExist, "no proxy file without the egress wall")
	}
}

func TestRun_MissingForeground(t *testing.T) {
	require.ErrorContains(t, Run(nil, RunOptions{}), "RunOptions.Foreground is required")
}

func TestTakeForegroundMark_Held(t *testing.T) {
	o := RunOptions{
		Name:       "ccbox-proj",
		HoldersDir: t.TempDir(),
		LogFile:    "/home/me/.ccbox/logs/proj/devbox.log",
	}
	release, err := takeForegroundMark(o)
	require.NoError(t, err)
	defer func() { require.NoError(t, release()) }()

	_, err = takeForegroundMark(o)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ccbox-proj is already in the foreground")
}

func TestTakeForegroundMark_Release(t *testing.T) {
	o := RunOptions{HoldersDir: t.TempDir()}
	release, err := takeForegroundMark(o)
	require.NoError(t, err)
	require.NoError(t, release())

	foreground, err := isForegrounded(foregroundMarkPath(o.HoldersDir))
	require.NoError(t, err)
	assert.False(t, foreground, "a released mark foregrounds no one")
}

func TestForegroundMarkPath(t *testing.T) {
	assert.Equal(t, filepath.Join("holders", "foreground"), foregroundMarkPath("holders"),
		"the mark sits in the holders dir, swept around by its holder entries")
}

func TestRunConfig(t *testing.T) {
	tests := []struct {
		name string
		opts RunOptions
		want *container.Config
	}{
		{
			name: "Base",
			opts: RunOptions{
				RunHostOptions: RunHostOptions{
					ProjectDir:     "/host/proj",
					WorkspaceMount: "/home/ccbox/proj",
				},
				Tag: "ccbox:latest",
				Env: map[string]string{"GH_TOKEN": "gh", "GOFLAGS": "-mod=mod"},
			},
			want: &container.Config{
				Image:      "ccbox:latest",
				User:       "root",
				Labels:     map[string]string{"ccbox": "true", "ccbox.project": "/host/proj"},
				WorkingDir: "/home/ccbox/proj",
				Env: []string{
					"GH_TOKEN=gh",
					"GOFLAGS=-mod=mod",
				},
			},
		},
		{
			name: "EgressWall",
			opts: RunOptions{
				RunHostOptions: RunHostOptions{
					ProjectDir:     "/host/proj",
					WorkspaceMount: "/home/ccbox/proj",
				},
				Proxy: &ProxyOptions{},
				Tag:   "ccbox:latest",
				Env:   map[string]string{"GH_TOKEN": "gh"},
			},
			want: &container.Config{
				Image: "ccbox:latest",
				User:  "root",
				Labels: map[string]string{
					"ccbox":               "true",
					"ccbox.project":       "/host/proj",
					ccboxHasProxyLabelKey: trueLabelValue,
				},
				WorkingDir: "/home/ccbox/proj",
				Env: []string{
					"GH_TOKEN=gh",
					// last: they override user settings, aimed at the fixed parent veth IP
					"http_proxy=http://" + pkginfo.ProxyAddr + ":" + strconv.Itoa(pkginfo.ProxyPort),
					"https_proxy=http://" + pkginfo.ProxyAddr + ":" + strconv.Itoa(pkginfo.ProxyPort),
					"no_proxy=localhost,127.0.0.1,::1",
					"NO_PROXY=localhost,127.0.0.1,::1",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, runConfig(tt.opts))
		})
	}
}

func TestRunHostConfig(t *testing.T) {
	opts := RunOptions{
		RunHostOptions: RunHostOptions{
			ProjectDir: "/host/proj",
			// /dev/null over a workspace file: a file mask, read-write like any bind
			Mounts:     []Mount{NewBind("/host/proj", "/home/ccbox/proj"), NewBind("/dev/null", "/home/ccbox/proj/notes.txt")},
			TmpfsPaths: []string{"/home/ccbox/.cache"},
		},
	}

	hostConfig, err := runHostConfig(nil, opts, false)

	require.NoError(t, err)
	assert.Empty(t, hostConfig.NetworkMode, "the devbox uses the engine's default bridge")
	assert.Equal(t, []string{"ALL"}, []string(hostConfig.CapDrop))
	assert.Equal(t, identity.RunCapNames(), []string(hostConfig.CapAdd))
	assert.Equal(t, []string{"/host/proj:/home/ccbox/proj", "/dev/null:/home/ccbox/proj/notes.txt"}, hostConfig.Binds)
	assert.Equal(t, map[string]string{"/home/ccbox/.cache": tmpfsOpts}, hostConfig.Tmpfs)
	assert.Empty(t, hostConfig.PortBindings, "the headless run serves no desktop: it claims no host port")
	require.Len(t, hostConfig.SecurityOpt, 2)
	assert.Equal(t, "no-new-privileges", hostConfig.SecurityOpt[0])
	assert.True(t, strings.HasPrefix(hostConfig.SecurityOpt[1], "seccomp="))
	assert.Empty(t, hostConfig.Sysctls)
}

func TestRunHostConfig_AppArmor(t *testing.T) {
	hostConfig, err := runHostConfig(nil, RunOptions{}, true)

	require.NoError(t, err)
	require.Len(t, hostConfig.SecurityOpt, 3)
	assert.Equal(t, "no-new-privileges", hostConfig.SecurityOpt[0])
	assert.Equal(t, "apparmor=unconfined", hostConfig.SecurityOpt[1])
	assert.True(t, strings.HasPrefix(hostConfig.SecurityOpt[2], "seccomp="))
}

func TestRunHostConfig_VNC(t *testing.T) {
	// hermetic to this machine's port state: the run assumes the VNC port free
	refuseHeldPorts = func(*dock.CtxD, nat.PortMap) error { return nil }
	t.Cleanup(func() { refuseHeldPorts = dock.RefuseHeldPorts })

	opts := RunOptions{ServeVNC: true}

	hostConfig, err := runHostConfig(nil, opts, false)

	require.NoError(t, err)
	assert.Equal(t, nat.PortMap{
		desktopVNCPort + "/tcp": {{HostIP: "127.0.0.1", HostPort: desktopVNCPort}},
	}, hostConfig.PortBindings, "the desktop serves the host's loopback, with or without the egress wall")
}

func TestRunHostConfig_EgressWall(t *testing.T) {
	opts := RunOptions{
		Proxy: &ProxyOptions{},
	}

	hostConfig, err := runHostConfig(nil, opts, false)

	require.NoError(t, err)
	// the proxied devbox's run budget, exact-matched by the entrypoint's verify
	assert.Equal(t, identity.ProxiedRunCapNames(), []string(hostConfig.CapAdd))
	assert.Equal(t, []string{"ALL"}, []string(hostConfig.CapDrop))
	assert.Equal(t, map[string]string{ipForwardSysctl: "0"}, hostConfig.Sysctls)
	assert.Empty(t, hostConfig.PortBindings, "the proxied headless run serves no desktop: it claims no host port")
	require.Len(t, hostConfig.SecurityOpt, 2, "every devbox mounts the seccomp profile")
}

func TestRunHostConfig_EgressWall_VNC(t *testing.T) {
	// hermetic to this machine's port state: the run assumes the VNC port free
	refuseHeldPorts = func(*dock.CtxD, nat.PortMap) error { return nil }
	t.Cleanup(func() { refuseHeldPorts = dock.RefuseHeldPorts })

	opts := RunOptions{
		Proxy:    &ProxyOptions{},
		ServeVNC: true,
	}

	hostConfig, err := runHostConfig(nil, opts, false)

	require.NoError(t, err)
	assert.Equal(t, identity.ProxiedRunCapNames(), []string(hostConfig.CapAdd), "the egress wall's budget stands beside the desktop's port")
	assert.Equal(t, map[string]string{ipForwardSysctl: "0"}, hostConfig.Sysctls)
	assert.Equal(t, nat.PortMap{
		desktopVNCPort + "/tcp": {{HostIP: "127.0.0.1", HostPort: desktopVNCPort}},
	}, hostConfig.PortBindings, "the egress wall seals egress, not the published port: the desktop serves the host's loopback")
}

func TestRunHostConfig_PortBindings(t *testing.T) {
	// hermetic to this machine's port state: the run assumes published ports free
	refuseHeldPorts = func(*dock.CtxD, nat.PortMap) error { return nil }
	t.Cleanup(func() { refuseHeldPorts = dock.RefuseHeldPorts })

	loopback := func(port string) []nat.PortBinding {
		return []nat.PortBinding{{HostIP: "127.0.0.1", HostPort: port}}
	}
	tests := []struct {
		name string
		o    RunOptions
		want nat.PortMap
	}{
		{"headless and proxied variants claim none", RunOptions{Proxy: &ProxyOptions{}}, nat.PortMap{}},
		{
			"the user's ports alone",
			RunOptions{PortBindingsTCP: []string{"3000", "7200"}},
			nat.PortMap{"3000/tcp": loopback("3000"), "7200/tcp": loopback("7200")},
		},
		{
			"the desktop's binding stands beside the user's ports",
			RunOptions{ServeVNC: true, PortBindingsTCP: []string{"3000"}},
			nat.PortMap{desktopVNCPort + "/tcp": loopback(desktopVNCPort), "3000/tcp": loopback("3000")},
		},
		{
			"a 5900 publish collapses into the desktop's identical binding",
			RunOptions{ServeVNC: true, PortBindingsTCP: []string{desktopVNCPort}},
			nat.PortMap{desktopVNCPort + "/tcp": loopback(desktopVNCPort)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hostConfig, err := runHostConfig(nil, tt.o, false)
			require.NoError(t, err)
			assert.Equal(t, tt.want, hostConfig.PortBindings)
		})
	}
}

func TestRunHostConfig_HostGateway(t *testing.T) {
	entry := []string{pkginfo.HostGatewayHost + ":host-gateway"}
	tests := []struct {
		name string
		o    RunOptions
		want []string
	}{
		{"no ask, no entry", RunOptions{}, nil},
		{"the ask writes the hosts entry on a plain run", RunOptions{HasHostGateway: true}, entry},
		{"and on a proxied one", RunOptions{Proxy: &ProxyOptions{}, HasHostGateway: true}, entry},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hostConfig, err := runHostConfig(nil, tt.o, false)
			require.NoError(t, err)
			assert.Equal(t, tt.want, hostConfig.ExtraHosts)
		})
	}
}
