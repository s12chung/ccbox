package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/kit/tinyproxy"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/pkg/util/stream"
	"github.com/s12chung/ccbox/pkg/util/term"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/identity"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/errs"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/logmux"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/seccomputil"
)

// RunOptions configures the devbox run and its holder session.
type RunOptions struct {
	RunHostOptions

	Proxy *ProxyOptions // the run's egress wall; nil runs plain

	Name     string // the devbox's fixed container name
	Tag      string
	Env      map[string]string // container env minus the proxy vars
	ServeVNC bool

	ConflictErr func(name string, asked, installed RunSpec) error

	// PortBindingsTCP publishes each port on localhost, host port = container port,
	// beside the desktop's own binding
	PortBindingsTCP []string

	// HasHostGateway makes host.docker.internal resolve and bypass the HTTP proxy.
	HasHostGateway bool

	// HoldHost acquires the session's host resources before the devbox hold.
	HoldHost func(context.Context) (func() error, error)

	HoldersDir string      // the host dir of the devbox's holder flock entries
	LogFile    string      // the host file the devbox's own log lines append to
	Foreground *Foreground // the run's live view of the devbox's logs; nil for the exec sessions
}

// RunSpec describes a requested or running devbox for reuse checks.
type RunSpec struct {
	ProjectDir string
	HasProxy   bool
	Env        []string
}

// RunHostOptions is everything mounted into the devbox
type RunHostOptions struct {
	ProjectDir     string
	WorkspaceMount string
	Mounts         []Mount
	TmpfsPaths     []string
}

// Foreground streams the devbox's logs
type Foreground struct {
	Writer io.Writer
	wait   foregroundWait
}

// foregroundWait ends the foreground run once, whether boot streaming or log
// following stops first.
type foregroundWait struct {
	done chan struct{}
	once sync.Once
}

func newForegroundWait() foregroundWait { return foregroundWait{done: make(chan struct{})} }

func (w *foregroundWait) Stop() { w.once.Do(func() { close(w.done) }) }

func (o RunOptions) streamOptions() (stream.Options, error) {
	devboxFile, err := osutil.OpenAppend(o.LogFile)
	if err != nil {
		return stream.Options{}, err
	}
	var clean klean.Joiner
	clean.Push("close the devbox's log file", devboxFile.Close)

	opts := stream.Options{Writers: []io.Writer{devboxFile}, OnEnd: clean.Run}

	if o.Proxy != nil {
		proxyFile, err := osutil.OpenAppend(o.Proxy.LogFile)
		if err != nil {
			return stream.Options{}, errors.Join(err, clean.Run())
		}
		clean.Push("close the proxy's log file", proxyFile.Close)
		demuxer := &logmux.Demuxer{Writers: map[string]io.Writer{
			"":                   devboxFile,
			pkginfo.ProxyMuxName: proxyFile,
		}}
		clean.Push("file the stream's torn tail", demuxer.Flush)

		opts.Writers = []io.Writer{demuxer}
	}

	opts.ReadyWait = &stream.ReadyWait{Marker: pkginfo.ReadyMarker}
	if o.Foreground == nil {
		opts.ReadyWait.Screen = term.NewColorWriter(os.Stdout, tinyproxy.LevelColor)
	}

	if o.Foreground != nil {
		opts.Writers = append(opts.Writers, term.NewColorWriter(o.Foreground.Writer, tinyproxy.LevelColor))
		clean.Push("close the run's foreground wait", func() error {
			o.Foreground.wait.Stop()
			return nil
		})
	}
	return opts, nil
}

// Run boots the devbox detached, streaming its logs to the foreground until interrupted
func Run(ctxD *dock.CtxD, o RunOptions) error {
	if o.Foreground == nil {
		return errors.New("RunOptions.Foreground is required: the run streams the devbox's logs to it")
	}
	o.Foreground.wait = newForegroundWait()
	return withHeldDevbox(ctxD, o, func(ctxD *dock.CtxD) error {
		// mark is never held without its run's holder entry — otherwise, ps reads Execs as -1
		release, err := takeForegroundMark(o)
		if err != nil {
			return err
		}
		defer log.Defer("release the foreground mark", release)

		select {
		case <-ctxD.Ctx.Done():
		case <-o.Foreground.wait.done: // the stream ends with the container
		}
		return nil
	})
}

// withHeldDevbox releases the session's holder on return; a caught signal also
// ends an in-progress boot
func withHeldDevbox(ctxD *dock.CtxD, o RunOptions, use func(*dock.CtxD) error) error {
	parent := ctxD.Ctx
	ctx, stopSignals := signal.NotifyContext(parent, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	ctxD = &dock.CtxD{Ctx: ctx, D: ctxD.D}

	leave, err := holdDevbox(ctxD, o)
	if err != nil {
		if ctx.Err() != nil && parent.Err() == nil {
			return nil // a caught signal is a successful shutdown
		}
		return err
	}
	defer log.Defer("devbox leave", leave)

	watchDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			log.WarnErr("devbox leave", leave())
		case <-watchDone:
		}
	}()
	defer close(watchDone)

	return use(ctxD)
}

// holdDevbox joins the devbox's holder session, ensuring the boot is up
func holdDevbox(ctxD *dock.CtxD, o RunOptions) (_ func() error, err error) {
	var clean klean.Joiner
	defer func() { err = errs.JoinOnErr(err, clean.Run) }()
	if o.HoldHost != nil {
		release, err := o.HoldHost(ctxD.Ctx)
		if err != nil {
			return nil, err
		}
		clean.Push("release host resources", release)
	}

	leaveDevbox, created, err := flock.MultiFlock{Dir: o.HoldersDir}.JoinOrHeal(
		func() (bool, error) {
			own, err := claimDevbox(ctxD, o)
			return own != nil, err
		},
		func() error { return createDevbox(ctxD, o) },
		func() error { return stopDevbox(ctxD, o) },
	)
	if err != nil {
		return nil, err
	}
	clean.Push("leave devbox", klean.SwallowErr(leaveDevbox, flock.ErrNotLast))

	// leave is idempotent: the session's end and its kill/hangup both fire it
	var once sync.Once
	leave := func() error {
		var leaveErr error
		once.Do(func() { leaveErr = clean.Run() })
		return leaveErr
	}

	if err = dock.AwaitLogMarker(ctxD, o.Name, pkginfo.ReadyMarker); err != nil {
		return nil, err
	}
	if o.Proxy != nil {
		if err = o.Proxy.OnRefresh(); err != nil {
			return nil, err
		}
	}
	if !created { // handles case for `ccbox/ccbox exec` then get foreground via. ccbox proxy/run
		if err = streamLogs(ctxD, o.Name, o.Foreground); err != nil {
			return nil, err
		}
	}
	return leave, nil
}

// takeForegroundMark takes the devbox's foreground mark — only one foreground
// run streams its logs
func takeForegroundMark(o RunOptions) (func() error, error) {
	mark, err := flock.TryEx(foregroundMarkPath(o.HoldersDir))
	if errors.Is(err, flock.ErrHeld) {
		return nil, fmt.Errorf("devbox %s is already in the foreground — tail its log file instead: %s",
			o.Name, userdir.Tilde(o.LogFile))
	}
	if err != nil {
		return nil, err
	}
	return mark.Release, nil
}

// foregroundMarkPath is the foreground mark's file — the holder sweep counts
// only holder- files, so the mark sits there uncounted
func foregroundMarkPath(holdersDir string) string { return filepath.Join(holdersDir, "foreground") }

// streamLogs tails the container's logs to fg; a nil fg is a no-op.
func streamLogs(ctxD *dock.CtxD, name string, fg *Foreground) error {
	if fg == nil {
		return nil
	}
	logs, err := dock.FollowLogs(ctxD, name)
	if err != nil {
		return err
	}
	w := term.NewColorWriter(fg.Writer, tinyproxy.LevelColor)
	go func() {
		_, copyErr := io.Copy(w, logs)
		fg.wait.Stop()

		closeErr := logs.Close()
		if ctxD.Ctx.Err() != nil { // a caught signal is a successful shutdown
			copyErr = nil
			closeErr = nil
		}
		log.WarnErr("close devbox logs", errors.Join(
			errs.Swallow(copyErr, io.ErrClosedPipe, os.ErrClosed, net.ErrClosed), closeErr))
	}()
	return nil
}

// createDevbox starts the devbox fresh, streaming its logs to the run's views;
// a failed create tears the half-boot down, leaving nothing behind
func createDevbox(ctxD *dock.CtxD, o RunOptions) (err error) {
	defer func() {
		err = errs.JoinOnErr(err, func() error { return stopDevbox(ctxD, o) })
	}()

	if err = startDevbox(ctxD, o); err != nil {
		return err
	}
	opts, err := o.streamOptions()
	if err != nil {
		return err
	}
	return dock.StreamLogs(ctxD, o.Name, opts)
}

// IsDevboxRunning reports whether the run's own devbox is running
func IsDevboxRunning(ctxD *dock.CtxD, o RunOptions) (bool, error) {
	own, err := claimDevbox(ctxD, o)
	return own != nil, err
}

// IsAnyDevboxRunning reports whether any of the named devboxes is running
func IsAnyDevboxRunning(ctxD *dock.CtxD, names []string) (bool, error) {
	for _, name := range names {
		_, err := dock.InspectRunning(ctxD, name)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, dock.ErrNotRunning) {
			return false, err
		}
	}
	return false, nil
}

// claimDevbox returns the run's own running devbox, nil when none is running —
// one running devbox per variant
func claimDevbox(ctxD *dock.CtxD, o RunOptions) (*container.InspectResponse, error) {
	own, err := dock.InspectRunning(ctxD, o.Name)
	if err = errs.Swallow(err, dock.ErrNotRunning); err != nil {
		return nil, err
	}
	if own != nil {
		if o.ConflictErr == nil {
			return nil, errors.New("RunOptions.ConflictErr is required to reuse a running devbox")
		}
		asked := RunSpec{ProjectDir: o.ProjectDir, HasProxy: o.Proxy != nil, Env: dock.SortedEnv(o.Env)}
		installed := RunSpec{
			ProjectDir: own.Config.Labels[ccboxProjectLabelKey],
			HasProxy:   own.Config.Labels[ccboxHasProxyLabelKey] == trueVolValue,
			Env:        own.Config.Env,
		}
		if err = o.ConflictErr(o.Name, asked, installed); err != nil {
			return nil, err
		}
	}
	return own, nil
}

// startDevbox replaces any stale devbox with a fresh one off the run's options
func startDevbox(ctxD *dock.CtxD, o RunOptions) error {
	if err := dock.EnsureImageExists(ctxD, o.Tag); err != nil {
		return err
	}
	// Clear any stale devbox container so the fixed name is free.
	_ = ctxD.D.ContainerRemove(ctxD.Ctx, o.Name, container.RemoveOptions{Force: true})

	if o.Proxy != nil {
		if err := o.Proxy.BeforeStart(); err != nil {
			return err
		}
	}

	hasAppArmor, err := dock.HasSecurityOption(ctxD, "apparmor")
	if err != nil {
		return err
	}
	hostConfig, err := runHostConfig(ctxD, o, hasAppArmor)
	if err != nil {
		return err
	}
	resp, err := ctxD.D.ContainerCreate(ctxD.Ctx, runConfig(o), hostConfig, nil, nil, o.Name)
	if err != nil {
		return err
	}
	return ctxD.D.ContainerStart(ctxD.Ctx, resp.ID, container.StartOptions{})
}

const (
	// desktopVNCPort is the port a run's desktop serves VNC on — the stock RFB port;
	// macOS Screen Sharing only takes it without the display number
	desktopVNCPort = "5900"
	// ipForwardSysctl pins the devbox netns's forwarding off; the container's /proc/sys is read-only
	ipForwardSysctl = "net.ipv4.ip_forward"
)

// refuseHeldPorts is a var so tests can stub it.
var refuseHeldPorts = dock.RefuseHeldPorts

func runHostConfig(ctxD *dock.CtxD, hostOptions RunOptions, hasAppArmor bool) (*container.HostConfig, error) {
	if err := ensureMounts(ctxD, hostOptions.Tag, hostOptions.ProjectDir, hostOptions.Mounts); err != nil {
		return nil, err
	}
	seccompOpt, err := seccomputil.BootOpt()
	if err != nil {
		return nil, err
	}
	securityOpts := []string{"no-new-privileges"}
	if hasAppArmor {
		securityOpts = append(securityOpts, "apparmor=unconfined") // docker-default blocks the mount setup
	}

	hostConfig := &container.HostConfig{
		CapAdd:      identity.RunCapNames(),
		CapDrop:     []string{"ALL"},
		SecurityOpt: append(securityOpts, seccompOpt),
		Binds:       mountSpecs(hostOptions.Mounts),
		Tmpfs:       tmpfsMap(hostOptions.TmpfsPaths),
	}
	if hostOptions.Proxy != nil {
		hostConfig.CapAdd = identity.ProxiedRunCapNames()
		hostConfig.Sysctls = map[string]string{ipForwardSysctl: "0"}
	}

	ports := slices.Clone(hostOptions.PortBindingsTCP)
	if hostOptions.ServeVNC {
		ports = append(ports, desktopVNCPort)
	}
	hostConfig.PortBindings = slicex.ToMap(ports, func(port string) (nat.Port, []nat.PortBinding) {
		return nat.Port(port + "/tcp"), []nat.PortBinding{{HostIP: "127.0.0.1", HostPort: port}}
	})
	if err := refuseHeldPorts(ctxD, hostConfig.PortBindings); err != nil {
		return nil, err
	}
	if hostOptions.HasHostGateway {
		// host.docker.internal resolves to the host's bridge address — the plain run
		// routes it direct, the egress wall's rows forward the asked ports
		hostConfig.ExtraHosts = []string{pkginfo.HostGatewayHost + ":host-gateway"}
	}
	return hostConfig, nil
}

func runConfig(o RunOptions) *container.Config {
	cfg := &container.Config{
		Image:      o.Tag,
		User:       "root", // `docker run` needs root to set up boot before dropping privileges
		Labels:     map[string]string{ccboxProjectLabelKey: o.ProjectDir},
		WorkingDir: o.WorkspaceMount,
		Env:        envString(o.Env, o.Proxy != nil, o.HasHostGateway),
	}
	if o.Proxy != nil {
		cfg.Labels[ccboxHasProxyLabelKey] = trueVolValue
	}
	return cfg
}

// stopDevbox tears the devbox down detached, so a cancelled caller's ctx can't block
// the cleanups; already-clean pieces are no error
func stopDevbox(ctxD *dock.CtxD, o RunOptions) error {
	ctxD = ctxD.BackgroundedCtx()
	timeout := 5
	err := ctxD.D.ContainerStop(ctxD.Ctx, o.Name, container.StopOptions{Timeout: &timeout})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	err = ctxD.D.ContainerRemove(ctxD.Ctx, o.Name, container.RemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	if o.Proxy != nil {
		return o.Proxy.OnStop()
	}
	return nil
}
