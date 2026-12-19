package hostbridge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/fcntl"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/tokenfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

const (
	testAddr = "127.0.0.1:" + pkginfo.HostBridgePort
	// Tests use the environment to tell the server subprocess how to behave without adding test flags to start.
	serviceMode = "CCBOX_TEST_HOSTBRIDGE_MODE"
)

// Join runs `hostbridge.test hostbridge-server` to start the server because os.Executable() returns the test binary.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "hostbridge-server" {
		os.Args[1] = "-test.run=^TestHostBridgeServerSubprocess$"
	}
	os.Exit(m.Run())
}

func TestHostBridgeServerSubprocess(t *testing.T) {
	switch mode := os.Getenv(serviceMode); mode {
	case "fail":
		_, err := os.Stderr.WriteString("fixture failure")
		require.NoError(t, err)
	case "server", "timeout":
		pid, err := pidfile.Hold(serverPIDFile())
		require.NoError(t, err)
		defer func() { require.NoError(t, pid.Close()) }()
		if mode == "timeout" {
			time.Sleep(time.Minute)
			return
		}

		useFakeRoutes(t)
		var groups []routeGroup
		for name, setRoutes := range allCapMap {
			g, release, err := newRouteGroup(name, setRoutes)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, release()) })
			groups = append(groups, g)
		}
		listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", testAddr)
		require.NoError(t, err)
		srv := &http.Server{Handler: router(groups...), ReadHeaderTimeout: requestTimeout}
		require.NoError(t, srv.Serve(listener))
	default:
		t.Skip("subprocess only")
	}
}

func TestJoin_OutlivesContext(t *testing.T) {
	setServerEnvironment(t)
	ctx, cancel := context.WithCancel(t.Context())
	leave, err := Join(ctx)
	cancel()
	require.NoError(t, err)

	token, err := os.ReadFile(ImageClipboard.tokenPath())
	require.NoError(t, err)
	body, err := httputil.Body(t.Context(), &http.Client{Timeout: time.Second}, "http://"+testAddr+"/image-clipboard",
		http.Header{"Authorization": {"Bearer " + string(token)}})
	require.NoError(t, err)
	assert.Equal(t, "image-clipboard", string(body))
	require.NoError(t, leave())
	assertStopped(t)
}

func TestJoin_Concurrent(t *testing.T) {
	setServerEnvironment(t)
	var group errgroup.Group
	var leaves [4]func() error
	for i := range leaves {
		group.Go(func() error {
			leave, err := Join(t.Context())
			leaves[i] = leave
			return err
		})
	}
	require.NoError(t, group.Wait())

	pid := serverPID(t)
	tokens := bridgeTokens(t)
	assert.NotEqual(t, tokens[ImageClipboard], tokens[URIHandling], "each capability must have its own token")

	leaveLate, err := Join(t.Context())
	require.NoError(t, err)
	assert.Equal(t, tokens, bridgeTokens(t), "joining a running bridge must not rotate existing tokens")
	require.NoError(t, leaveLate())

	for i, leave := range leaves {
		assert.Equal(t, len(leaves)-i, holderCount(t))
		assert.Equal(t, tokens, bridgeTokens(t), "leaving a running bridge must not rotate existing tokens")
		require.Equal(t, pid, serverPID(t))
		require.True(t, checkReadyNoErr(t))
		require.NoError(t, leave(), "holder %d", i)
	}
	assertStopped(t)
}

func holderCount(t *testing.T) int {
	t.Helper()
	holders := flock.MultiFlock{Dir: filepath.Join(userdir.Tmp(), holdersDir)}
	unlock, count, err := holders.Clean()
	require.NoError(t, err)
	require.NoError(t, unlock())
	return count
}

func TestJoin_HealsDeadServer(t *testing.T) {
	setServerEnvironment(t)
	leaveOriginal, err := Join(t.Context())
	require.NoError(t, err)
	require.NoError(t, syscall.Kill(serverPID(t), syscall.SIGKILL))
	require.Eventually(t, func() bool { return !checkReadyNoErr(t) }, 3*time.Second, lifecyclePoll)

	leaveReplacement, err := Join(t.Context())
	require.NoError(t, err)
	require.NoError(t, leaveOriginal())
	require.True(t, checkReadyNoErr(t))
	require.NoError(t, leaveReplacement())
	assertStopped(t)
}

func TestJoin_ImmediateRejoin(t *testing.T) {
	setServerEnvironment(t)
	var previous map[capability]string
	for range 2 {
		leave, err := Join(t.Context())
		require.NoError(t, err)
		tokens := bridgeTokens(t)
		for name, token := range tokens {
			assert.NotEqual(t, previous[name], token, "restarting the bridge must rotate the %s token", name)
		}
		previous = tokens
		require.NoError(t, leave())
	}
	assertStopped(t)
}

func TestJoin_ReplacesOrphan(t *testing.T) {
	setServerEnvironment(t)
	require.NoError(t, start(t.Context()))
	stale := serverPID(t)

	leave, err := Join(t.Context())
	require.NoError(t, err)
	assert.NotEqual(t, stale, serverPID(t))
	require.NoError(t, leave())
	assertStopped(t)
}

func TestStart_Failure(t *testing.T) {
	t.Run("LogPathBlocked", func(t *testing.T) {
		testutil.Home(t)
		require.NoError(t, os.MkdirAll(logPath(), osutil.Dir))

		require.ErrorIs(t, start(t.Context()), syscall.EISDIR)

		require.NoFileExists(t, serverPIDFile())
	})

	t.Run("EarlyExit", func(t *testing.T) {
		setServerEnvironment(t)
		t.Setenv(serviceMode, "fail")

		require.ErrorContains(t, start(t.Context()), "exited before readiness")

		require.NoFileExists(t, serverPIDFile())
		data, err := os.ReadFile(logPath())
		require.NoError(t, err)
		assert.Contains(t, string(data), "fixture failure")
	})

	t.Run("PortConflict", func(t *testing.T) {
		setServerEnvironment(t)
		conflictingListener := testListener(t)
		t.Cleanup(func() { require.NoError(t, conflictingListener.Close()) })

		require.ErrorContains(t, start(t.Context()), "exited before readiness")

		require.NoFileExists(t, serverPIDFile())
		for name := range allCapMap {
			assert.False(t, flock.Held(name.tokenPath()))
		}
	})

	t.Run("Timeout", func(t *testing.T) {
		setServerEnvironment(t)
		t.Setenv(serviceMode, "timeout")
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()

		require.ErrorIs(t, start(ctx), context.DeadlineExceeded)

		require.NoFileExists(t, serverPIDFile())
	})
}

func TestCheckReady(t *testing.T) {
	t.Run("Canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		ready, err := checkReady(ctx)

		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, ready)
	})

	t.Run("NotListening", func(t *testing.T) {
		require.NoError(t, testListener(t).Close())
		assert.False(t, checkReadyNoErr(t))
	})

	tests := []struct {
		name    string
		status  int
		body    string
		isReady bool
	}{
		{"Ready", http.StatusOK, healthzReady, true},
		{"WrongStatus", http.StatusCreated, healthzReady, false},
		{"Redirect", http.StatusFound, healthzReady, false},
		{"TrailingNewline", http.StatusOK, healthzReady + "\n", false},
		{"Empty", http.StatusOK, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := &httptest.Server{
				Listener: testListener(t),
				Config: &http.Server{
					ReadHeaderTimeout: requestTimeout,
					Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						assert.Equal(t, http.MethodGet, r.Method)
						assert.Equal(t, "/healthz", r.URL.Path)
						if tt.status == http.StatusFound {
							w.Header().Set("Location", "/other")
						}
						w.WriteHeader(tt.status)
						_, err := w.Write([]byte(tt.body))
						assert.NoError(t, err)
					}),
				},
			}
			srv.Start()
			defer srv.Close()
			testutil.Home(t)
			useFakeRoutes(t)
			for name := range allCapMap {
				assert.False(t, checkReadyNoErr(t))
				_, lock, err := tokenfile.Hold(name.tokenPath())
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, lock.Release()) })
			}
			assert.Equal(t, tt.isReady, checkReadyNoErr(t))
		})
	}
}

func TestCapability_TokenPath(t *testing.T) {
	testutil.Home(t)
	assert.Equal(t, filepath.Join(userdir.Tmp(), "hostbridge", "image-clipboard", "token"), ImageClipboard.tokenPath())
	assert.Equal(t, filepath.Join(userdir.Tmp(), "hostbridge", "uri-handling", "token"), URIHandling.tokenPath())
}

func bridgeTokens(t *testing.T) map[capability]string {
	t.Helper()
	tokens := map[capability]string{}
	for name := range allCapMap {
		body, err := os.ReadFile(name.tokenPath())
		require.NoError(t, err)
		tokens[name] = string(body)
	}
	return tokens
}

func useFakeRoutes(t *testing.T) {
	t.Helper()
	original := allCapMap
	t.Cleanup(func() { allCapMap = original })
	allCapMap = capabilityMap{}
	for _, name := range []capability{ImageClipboard, URIHandling} {
		allCapMap[name] = fakeRoutes("/", func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(name))
			assert.NoError(t, err)
		})
	}
}

func setServerEnvironment(t *testing.T) {
	t.Helper()
	useFakeRoutes(t)
	require.NoError(t, testListener(t).Close())
	testutil.Home(t)
	t.Setenv(serviceMode, "server")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Cleanup(func() { require.NoError(t, pidfile.Kill(serverPIDFile())) })
}

func assertStopped(t *testing.T) {
	t.Helper()
	require.NoFileExists(t, serverPIDFile())
	for name := range allCapMap {
		assert.False(t, flock.Held(name.tokenPath()))
	}
	assert.False(t, checkReadyNoErr(t))
}

func serverPID(t *testing.T) int {
	t.Helper()
	f, err := osutil.OpenNoFollow(serverPIDFile())
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	pid, err := fcntl.Owner(f)
	require.NoError(t, err)
	require.Greater(t, pid, 1)
	return pid
}

func checkReadyNoErr(t *testing.T) bool {
	t.Helper()
	ready, err := checkReady(t.Context())
	assert.NoError(t, err)
	return ready
}

func testListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", testAddr)
	if errors.Is(err, syscall.EADDRINUSE) {
		t.Skip("host bridge port already in use")
	}
	require.NoError(t, err)
	return l
}
