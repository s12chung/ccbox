package dial

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpen_ClosesConnection(t *testing.T) {
	tests := []struct {
		name        string
		isCanceled  bool
		deadlineErr error
	}{
		{"teardown", false, nil},
		{"context canceled", true, nil},
		{"set deadline error", false, errors.New("deadline")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, peer := net.Pipe()
			t.Cleanup(func() { require.NoError(t, peer.Close()) })
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			t.Cleanup(cancel)

			dialedConn := client
			if tt.deadlineErr != nil {
				dialedConn = deadlineErrorConn{Conn: client, err: tt.deadlineErr}
			}

			conn, clean, err := Open(ctx, dialFunc(func(context.Context, string, string) (net.Conn, error) {
				return dialedConn, nil
			}), "tcp", "example.test:443")

			if tt.deadlineErr != nil {
				require.ErrorIs(t, err, tt.deadlineErr)
				assert.Nil(t, conn)
				require.NoError(t, clean())
				requireConnectionClosed(t, peer)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, conn)
			requireConnectionOpen(t, peer)

			if tt.isCanceled {
				cancel()
				t.Cleanup(func() { require.NoError(t, clean()) })
			} else {
				require.NoError(t, clean())
			}
			requireConnectionClosed(t, peer)
		})
	}
}

func TestOpen_Error(t *testing.T) {
	wantErr := errors.New("open")

	conn, clean, err := Open(t.Context(), dialFunc(func(context.Context, string, string) (net.Conn, error) {
		return nil, wantErr
	}), "tcp", "example.test:443")

	require.ErrorIs(t, err, wantErr)
	assert.Nil(t, conn)
	require.NoError(t, clean())
}

func TestAwaitListen_Listening(t *testing.T) {
	if runtime.GOOS != "linux" {
		// listening() is procfs: the connect-free gate has no off-Linux equiv
		t.Skip("skipping off Linux")
	}
	require.NoError(t, AwaitListen(t.Context(), 0, listenPort(t), 5*time.Second))
}

func TestAwaitListen_PidListening(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("skipping off Linux")
	}
	// the pid is this test's own: a real listener under /proc/<pid>/net proves
	// the pid-scoped read without a fork into another netns
	self, err := os.FindProcess(os.Getpid())
	require.NoError(t, err)

	require.NoError(t, AwaitListen(t.Context(), self.Pid, listenPort(t), 5*time.Second))
}

func TestAwaitListen_Deadline(t *testing.T) {
	// a port that just closed: procfs shows no LISTEN on it
	err := AwaitListen(t.Context(), 0, closedPort(t), 10*time.Millisecond)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "never listened")
}

func TestAwaitListen_Cancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := AwaitListen(ctx, 0, 1, time.Second)

	require.ErrorIs(t, err, context.Canceled)
}

// closedPort opens a loopback listener and closes it, answering its port —
// procfs shows no LISTEN on it.
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, portStr, err := net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	require.NoError(t, l.Close())
	return port
}

// listenPort opens a loopback listener and answers its port — the helper the
// noctx lint asks for.
func listenPort(t *testing.T) int {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, l.Close()) })
	_, portStr, err := net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	return port
}

func requireConnectionOpen(t *testing.T, conn net.Conn) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(10*time.Millisecond)))

	_, err := conn.Read(make([]byte, 1))
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.NoError(t, conn.SetReadDeadline(time.Time{}))
}

func requireConnectionClosed(t *testing.T, conn net.Conn) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		_, err := conn.Read(make([]byte, 1))
		result <- err
	}()

	select {
	case err := <-result:
		require.ErrorIs(t, err, io.EOF)
	case <-time.After(time.Second):
		require.Fail(t, "connection remained open")
	}
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

func (f dialFunc) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

type deadlineErrorConn struct {
	net.Conn

	err error
}

func (c deadlineErrorConn) SetDeadline(time.Time) error { return c.err }
