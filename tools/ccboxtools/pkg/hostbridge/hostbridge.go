// Package hostbridge sends authenticated shim requests to the host gateway.
package hostbridge

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/installutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// InstallShim exposes a bundled shim on this devbox's PATH, outside the shared CLI volume.
func InstallShim(name string) error {
	return installutil.ReplaceSymlink("/opt/ccbox/shims/"+name, "/opt/ccbox/bin/"+name)
}

// Command returns the shim's complete stdout, or nil for silent success.
type Command interface {
	Run(ctx context.Context) ([]byte, error)
}

// Parser maps a shim's arguments to a command.
type Parser func(args []string) (Command, error)

// Run writes output only after the command succeeds.
func (p Parser) Run(ctx context.Context, args []string, stdout io.Writer) error {
	command, err := p(args)
	if err != nil {
		return err
	}
	data, err := command.Run(ctx)
	if err != nil || len(data) == 0 {
		return err
	}
	_, err = stdout.Write(data)
	return err
}

var httpClient = http.Client{
	Transport:     &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 16 << 10},
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Client authenticates requests for one host bridge capability.
type Client struct {
	Capability string
	BaseURL    string
	Mount      string
}

// NewClient targets the devbox's host gateway.
func NewClient(capability string) *Client {
	return &Client{
		Capability: capability,
		BaseURL:    "http://" + pkginfo.HostGatewayHost + ":" + pkginfo.HostBridgePort,
		Mount:      pkginfo.HostBridgeMount,
	}
}

// Request sends a slash-prefixed path relative to the capability.
// It calls f on HTTP 200 and closes the response after f returns.
// Pass nil for f when only the status matters.
func (c *Client) Request(ctx context.Context, method, path string, body io.Reader, f func(*http.Response) ([]byte, error)) ([]byte, error) {
	tokenPath := filepath.Join(c.Mount, c.Capability, pkginfo.HostBridgeTokenFile)
	token, err := os.ReadFile(tokenPath) // #nosec G304 -- fixed read-only bind
	if err != nil {
		return nil, err
	}
	headers := http.Header{"Authorization": {"Bearer " + string(token)}}
	resp, err := httputil.RequestOK(ctx, &httpClient, method, c.BaseURL+"/"+c.Capability+path, headers, body)
	if err != nil {
		return nil, err
	}
	defer func() { log.WarnErr("close host bridge response", resp.Body.Close()) }()
	if f == nil {
		return nil, nil
	}
	return f(resp)
}
