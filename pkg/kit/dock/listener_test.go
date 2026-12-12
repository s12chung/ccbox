package dock

import (
	"net"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListenHost_Shared(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only Docker Desktop shares loopback")
	}

	listeners, err := ListenHost(t.Context(), "0")
	cleanupListeners(t, listeners)
	require.NoError(t, err)
	require.Len(t, listeners, 1)

	host, _, err := net.SplitHostPort(listeners[0].Addr().String())
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1", host)
}

func TestListenHost_LoopbackInUse(t *testing.T) {
	var lc net.ListenConfig
	local, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, local.Close()) }()
	_, port, err := net.SplitHostPort(local.Addr().String())
	require.NoError(t, err)

	listeners, err := ListenHost(t.Context(), port)
	cleanupListeners(t, listeners)
	require.Error(t, err)
	assert.Nil(t, listeners)
}

func cleanupListeners(t *testing.T, listeners []net.Listener) {
	t.Helper()
	for _, listener := range listeners {
		t.Cleanup(func() { assert.NoError(t, listener.Close()) })
	}
}
