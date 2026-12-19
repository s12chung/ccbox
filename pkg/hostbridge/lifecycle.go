package hostbridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/wait"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
)

const (
	holdersDir       = "hostbridge-holders"
	lifecycleTimeout = 5 * time.Second
	lifecyclePoll    = 50 * time.Millisecond
)

// Join holds the user's host bridge until the returned leave function runs.
func Join(ctx context.Context) (func() error, error) {
	leave, _, err := flock.MultiFlock{Dir: filepath.Join(userdir.Tmp(), holdersDir)}.JoinOrHeal(
		func() (bool, error) { return checkReady(ctx) },
		func() error { return start(ctx) },
		func() error { return pidfile.Kill(serverPIDFile()) },
	)
	if err != nil {
		return nil, fmt.Errorf("join host bridge: %w", err)
	}
	return klean.SwallowErr(leave, flock.ErrNotLast), nil
}

func start(ctx context.Context) error {
	if err := pidfile.Kill(serverPIDFile()); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd, err := cmdgen.StartDetached(ctx, logPath(), exe, "hostbridge-server")
	if err != nil {
		return err
	}

	child, ctx := errgroup.WithContext(ctx)
	child.Go(func() error {
		return errors.Join(fmt.Errorf("host bridge exited before readiness; see %s", logPath()), cmd.Wait())
	})
	if err := wait.PollUntilContextTimeout(ctx, lifecyclePoll, lifecycleTimeout, checkReady); err != nil {
		return errors.Join(err, cmd.Process.Kill(), child.Wait(), pidfile.Kill(serverPIDFile()))
	}
	return nil
}

var healthClient = &http.Client{
	Timeout:       300 * time.Millisecond,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func checkReady(ctx context.Context) (bool, error) {
	body, err := httputil.BodyLimit(ctx, healthClient, "http://127.0.0.1:"+pkginfo.HostBridgePort+"/healthz", nil, len(healthzReady))
	return err == nil && string(body) == healthzReady && allCapMap.allTokensHeld(), ctx.Err()
}

type capability string

const (
	// ImageClipboard grants access to host clipboard images.
	ImageClipboard capability = "image-clipboard"
	// URIHandling grants access to the host's registered URI handlers.
	URIHandling capability = "uri-handling"
)

// TokenDir stays bound across restarts so devboxes see replacement tokens.
func (c capability) TokenDir() string { return filepath.Join(userdir.Tmp(), "hostbridge", string(c)) }

func (c capability) tokenPath() string {
	return filepath.Join(c.TokenDir(), pkginfo.HostBridgeTokenFile)
}

func serverPIDFile() string { return filepath.Join(userdir.Tmp(), "hostbridge.pid") }

func logPath() string { return filepath.Join(userdir.Logs(), "hostbridge.log") }
