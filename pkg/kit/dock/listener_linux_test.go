package dock

import (
	"net"
	"testing"

	"github.com/docker/docker/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestListenHost_DiscoveryFailure(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix://"+t.TempDir()+"/missing.sock")
	listeners, err := ListenHost(t.Context(), "0")
	cleanupListeners(t, listeners)
	require.Error(t, err)
	assert.Nil(t, listeners)
}

func TestNewGateway(t *testing.T) {
	for _, tc := range []struct {
		name, driver, device, ip, invalidField string
	}{
		{"custom bridge", "bridge", "br-test", "192.168.40.1", ""},
		{"wrong driver", "overlay", "br-test", "192.168.40.1", "Driver"},
		{"missing interface", "bridge", "", "192.168.40.1", "Device"},
		{"long interface", "bridge", "0123456789abcdef", "192.168.40.1", "Device"},
		{"embedded NUL", "bridge", "br\x00test", "192.168.40.1", "Device"},
		{"missing gateway", "bridge", "br-test", "", "Address"},
		{"wildcard", "bridge", "br-test", "0.0.0.0", "Address"},
		{"invalid", "bridge", "br-test", "bad", "Address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, err := newGateway(network.Inspect{
				Driver:  tc.driver,
				Options: map[string]string{"com.docker.network.bridge.name": tc.device},
				IPAM:    network.IPAM{Config: []network.IPAMConfig{{Gateway: "fd00::1"}, {Gateway: tc.ip}}},
			}, "8080")
			if tc.invalidField != "" {
				require.ErrorContains(t, err, tc.invalidField)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, gateway{Driver: "bridge", Device: "br-test", Address: "192.168.40.1:8080"}, g)
		})
	}
}

func TestGateway_Listen(t *testing.T) {
	t.Run("missing device", func(t *testing.T) {
		l, err := (gateway{Device: "no-such-ccbox", Address: "127.0.0.1:0"}).listen(t.Context())
		require.Error(t, err)
		assert.Nil(t, l)
	})
	t.Run("address in use", func(t *testing.T) {
		var lc net.ListenConfig
		occupied, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		defer func() { require.NoError(t, occupied.Close()) }()

		l, err := (gateway{Device: "lo", Address: occupied.Addr().String()}).listen(t.Context())
		require.ErrorIs(t, err, unix.EADDRINUSE)
		assert.Nil(t, l)
	})
}
