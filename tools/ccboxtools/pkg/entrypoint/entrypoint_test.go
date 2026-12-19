package entrypoint

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.MainHome(m, nil))
}

func TestSandboxExec(t *testing.T) {
	t.Setenv(pkginfo.EnvVar, "") // nothing to hold — a devbox's own env would otherwise
	tests := []struct {
		name    string
		argv    []string
		wantErr string
	}{
		{"empty", nil, "no command to exec"},
		{"missing binary", []string{"ccbox-definitely-not-a-binary"}, "exec ccbox-definitely-not-a-binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := SandboxExec(t.Context(), tt.argv)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestHoldForExec(t *testing.T) {
	t.Setenv(pkginfo.EnvVar, "")
	require.NoError(t, holdForExec(), "a landing whose env names no cli has no version to hold")

	t.Setenv(pkginfo.EnvVar, `{"name":`)
	err := holdForExec()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "pkginfo: parse")
}

func TestPortBindingsAndGateway_HostBridge(t *testing.T) {
	for _, tt := range []struct {
		name                        string
		imageClipboard, uriHandling bool
		gateway                     []string
		want                        []uint16
	}{
		{"neither", false, false, []string{"5432"}, []uint16{5432}},
		{"image clipboard only", true, false, nil, []uint16{22269}},
		{"URI handling only", false, true, nil, []uint16{22269}},
		{"both", true, true, []string{"5432"}, []uint16{5432, 22269}},
		{"already configured", true, true, []string{"22269", "5432"}, []uint16{22269, 5432}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := pkginfo.RunConfig{
				IsImageClipboardEnabled: tt.imageClipboard,
				IsURIHandlingEnabled:    tt.uriHandling,
				HostGatewayTCP:          tt.gateway,
			}

			bindings, gateway, err := portBindingsAndGateway(config, true)
			require.NoError(t, err)
			assert.Equal(t, []uint16{pkginfo.VNCPort}, bindings)
			assert.Equal(t, tt.want, gateway)
		})
	}
}

func TestPortBindingsAndGateway(t *testing.T) {
	tests := []struct {
		name         string
		bound        []string
		gateway      []string
		serveVNC     bool
		wantBindings []uint16
		wantGateway  []uint16
		wantErr      bool
	}{
		{"no ports, no vnc", nil, nil, false, nil, nil, false},
		{"vnc only", nil, nil, true, []uint16{pkginfo.VNCPort}, nil, false},
		{"bound only", []string{"3000", "7200"}, nil, false, []uint16{3000, 7200}, nil, false},
		{"bound and vnc", []string{"3000", "7200"}, nil, true, []uint16{3000, 7200, pkginfo.VNCPort}, nil, false},
		{"bound vnc port", []string{"3000", "5900"}, nil, true, []uint16{3000, 5900}, nil, false},
		{"gateway ports", nil, []string{"5432"}, false, nil, []uint16{5432}, false},
		{"bound and gateway", []string{"3000"}, []string{"5432", "6379"}, false, []uint16{3000}, []uint16{5432, 6379}, false},
		{"garbage", []string{"3000", "http"}, nil, false, nil, nil, true},
		{"garbage gateway", nil, []string{"http"}, false, nil, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := pkginfo.RunConfig{CLIVersion: pkginfo.LatestVersion, PortBindingsTCP: tt.bound, HostGatewayTCP: tt.gateway}

			portBindings, gatewayPorts, err := portBindingsAndGateway(config, tt.serveVNC)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantBindings, portBindings)
			assert.Equal(t, tt.wantGateway, gatewayPorts)
		})
	}
}
