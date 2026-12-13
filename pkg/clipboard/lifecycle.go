package clipboard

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
	holdersDir       = "clipboard-holders"
	lifecycleTimeout = 5 * time.Second
	lifecyclePoll    = 50 * time.Millisecond
)

// Join holds the user's clipboard server until the returned leave function runs.
func Join(ctx context.Context) (func() error, error) {
	leave, _, err := flock.MultiFlock{Dir: filepath.Join(userdir.Tmp(), holdersDir)}.JoinOrHeal(
		func() (bool, error) { return checkReady(ctx) },
		func() error { return start(ctx) },
		func() error { return pidfile.Kill(serverPIDFile()) },
	)
	if err != nil {
		return nil, fmt.Errorf("join clipboard server: %w", err)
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
	cmd, err := cmdgen.StartDetached(ctx, logPath(), exe, "clipboard-server")
	if err != nil {
		return err
	}

	child, ctx := errgroup.WithContext(ctx)
	child.Go(func() error {
		return errors.Join(fmt.Errorf("clipboard server exited before readiness; see %s", logPath()), cmd.Wait())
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
	body, err := httputil.BodyLimit(ctx, healthClient, "http://127.0.0.1:"+pkginfo.ClipboardPort+"/healthz", nil, len(healthzReady))
	return err == nil && string(body) == healthzReady && flock.Held(TokenPath()), ctx.Err()
}

// TokenDir is dedicated to the read-only clipboard bind. Keep it across server restarts.
func TokenDir() string { return filepath.Join(userdir.Tmp(), "clipboard") }

// TokenPath is the server's bearer token inside the shared directory.
func TokenPath() string { return filepath.Join(TokenDir(), pkginfo.ClipboardTokenFile) }

func serverPIDFile() string { return filepath.Join(userdir.Tmp(), "clipboard.pid") }

func logPath() string { return filepath.Join(userdir.Dir(), "logs", "clipboard.log") }
