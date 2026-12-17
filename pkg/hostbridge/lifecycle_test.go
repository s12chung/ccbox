package hostbridge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/fcntl"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/tokenfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

const (
	testAddr = "127.0.0.1:" + pkginfo.ClipboardPort
	// Tests use the environment to tell the server subprocess how to behave without adding test flags to start.
	serviceMode = "CCBOX_TEST_CLIPBOARD_MODE"
)

// Join runs `hostbridge.test clipboard-server` to start the server because os.Executable() returns the test binary.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "clipboard-server" {
		os.Args[1] = "-test.run=^TestClipboardServerSubprocess$"
	}
	os.Exit(m.Run())
}

func TestClipboardServerSubprocess(t *testing.T) {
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

		listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", testAddr)
		require.NoError(t, err)
		routes := fakeRoutes(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte("clipboard"))
			assert.NoError(t, err)
		})
		srv := &http.Server{Handler: newRouteGroup(routes, fixtureToken(t)).router(), ReadHeaderTimeout: readTimeout}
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

	token, err := os.ReadFile(TokenPath())
	require.NoError(t, err)
	body, err := httputil.Body(t.Context(), &http.Client{Timeout: time.Second}, "http://"+testAddr+"/clipboard",
		http.Header{"Authorization": {"Bearer " + string(token)}})
	require.NoError(t, err)
	assert.Equal(t, "clipboard", string(body))
	require.NoError(t, leave())
	assertStopped(t)
}

func TestJoin_Heal(t *testing.T) {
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
	for range 2 {
		leave, err := Join(t.Context())
		require.NoError(t, err)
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
					ReadHeaderTimeout: readTimeout,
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
			assert.False(t, checkReadyNoErr(t))
			fixtureToken(t)
			assert.Equal(t, tt.isReady, checkReadyNoErr(t))
		})
	}
}

func fixtureToken(t *testing.T) string {
	t.Helper()
	token, lock, err := tokenfile.Hold(TokenPath())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, lock.Release()) })
	return token
}

func setServerEnvironment(t *testing.T) {
	t.Helper()
	require.NoError(t, testListener(t).Close())
	testutil.Home(t)
	t.Setenv(serviceMode, "server")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Cleanup(func() { require.NoError(t, pidfile.Kill(serverPIDFile())) })
}

func assertStopped(t *testing.T) {
	t.Helper()
	require.NoFileExists(t, serverPIDFile())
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
		t.Skip("clipboard port already in use")
	}
	require.NoError(t, err)
	return l
}
