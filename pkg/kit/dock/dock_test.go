package dock

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCtxD_BackgroundedCtx(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	d, err := client.NewClientWithOpts()
	require.NoError(t, err)
	ctxD := &CtxD{Ctx: ctx, D: d}

	bg := ctxD.BackgroundedCtx()
	cancel()
	assert.Same(t, d, bg.D)
	assert.NoError(t, bg.Ctx.Err())
}

func TestHasSecurityOption(t *testing.T) {
	tests := []struct {
		name    string
		options []string
		want    bool
	}{
		{"exact", []string{"name=apparmor"}, true},
		{"attributes", []string{"name=apparmor,profile=default"}, true},
		{"absent", []string{"name=seccomp,profile=builtin"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctxD := securityOptionsCtxD(t, http.StatusOK, tt.options)

			got, err := HasSecurityOption(ctxD, "apparmor")

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestHasSecurityOption_Errors(t *testing.T) {
	ctxD := securityOptionsCtxD(t, http.StatusInternalServerError, nil)

	_, err := HasSecurityOption(ctxD, "apparmor")

	require.ErrorContains(t, err, "inspect Docker security options")
}

func TestRefuseHeldPorts_Free(t *testing.T) {
	ctxD, err := NewCtxD(t.Context())
	require.NoError(t, err)

	li, port := loopbackPort(t)
	require.NoError(t, li.Close()) // free the port for the probe

	bindings := nat.PortMap{nat.Port(port + "/tcp"): []nat.PortBinding{{HostPort: port}}}
	assert.NoError(t, RefuseHeldPorts(ctxD, bindings))
}

func TestRefuseHeldPorts_Held(t *testing.T) {
	ctxD, err := NewCtxD(t.Context())
	require.NoError(t, err)

	li, port := loopbackPort(t)
	t.Cleanup(func() { require.NoError(t, li.Close()) })

	// a plain listener holds the port — the daemon finds no container to name, so
	// the error blames the port alone
	bindings := nat.PortMap{nat.Port(port + "/tcp"): []nat.PortBinding{{HostPort: port}}}
	err = RefuseHeldPorts(ctxD, bindings)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "127.0.0.1:"+port)
	assert.Contains(t, err.Error(), "already taken")
}

func securityOptionsCtxD(t *testing.T, status int, options []string) *CtxD {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1.51/info", r.URL.Path)
		w.WriteHeader(status)
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"SecurityOptions": options}))
	}))
	t.Cleanup(server.Close)
	d, err := client.NewClientWithOpts(client.WithHost(server.URL), client.WithVersion("1.51"))
	require.NoError(t, err)
	return &CtxD{Ctx: t.Context(), D: d}
}

// loopbackPort opens a listener on a random loopback port — the caller owns closing it
func loopbackPort(t *testing.T) (net.Listener, string) {
	t.Helper()
	li, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(li.Addr().String())
	require.NoError(t, err)
	return li, port
}
