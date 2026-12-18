// Package xclip serves the image-only subset of xclip used by headless CLIs.
package xclip

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/installutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/pngutil"
)

const (
	// URL is the devbox's clipboard endpoint on the host gateway.
	URL = "http://" + pkginfo.HostGatewayHost + ":" + pkginfo.HostBridgePort + "/clipboard"
	// TokenPath is the bearer token in the read-only clipboard bind.
	TokenPath   = pkginfo.ClipboardMount + "/" + pkginfo.HostBridgeTokenFile
	pngFormat   = "image/png"
	maxPNGBytes = 20 << 20
)

// InstallShim exposes xclip on this devbox's PATH, outside the shared CLI volume.
func InstallShim() error {
	return installutil.ReplaceSymlink("/opt/ccbox/shims/xclip", "/opt/ccbox/bin/xclip")
}

// Command returns the complete stdout for a clipboard read.
type Command interface {
	Run(ctx context.Context, url, tokenPath string) ([]byte, error)
}

// Parse maps xclip arguments to a format probe or a PNG read.
func Parse(args []string) (Command, error) {
	fs := flag.NewFlagSet("xclip", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	selection := fs.String("selection", "", "")
	output := fs.Bool("o", false, "")
	target := fs.String("t", "", "")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || *selection != "clipboard" || !*output {
		return nil, errors.New("expected a clipboard selection read")
	}

	switch *target {
	case "TARGETS":
		return listFormatsCmd{}, nil
	case pngFormat:
		return readPNGCmd{}, nil
	default:
		return nil, errors.New("unsupported clipboard target")
	}
}

type listFormatsCmd struct{}

func (listFormatsCmd) Run(ctx context.Context, url, tokenPath string) ([]byte, error) {
	if _, err := requestPNG(ctx, http.MethodHead, url, tokenPath); err != nil {
		return nil, err
	}
	return []byte(pngFormat + "\n"), nil
}

type readPNGCmd struct{}

func (readPNGCmd) Run(ctx context.Context, url, tokenPath string) ([]byte, error) {
	data, err := requestPNG(ctx, http.MethodGet, url, tokenPath)
	if err != nil {
		return nil, err
	}
	if err := pngutil.Validate(data); err != nil {
		return nil, err
	}
	return data, nil
}

var bridgeClient = http.Client{
	Transport:     &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 16 << 10},
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func requestPNG(ctx context.Context, method, url, tokenPath string) ([]byte, error) {
	token, err := os.ReadFile(tokenPath) // #nosec G304 -- fixed read-only bind
	if err != nil {
		return nil, err
	}
	headers := http.Header{"Authorization": {"Bearer " + string(token)}}
	resp, err := httputil.RequestOK(ctx, &bridgeClient, method, url, headers)
	if err != nil {
		return nil, err
	}
	defer func() { log.WarnErr("close clipboard response", resp.Body.Close()) }()
	if resp.Header.Get("Content-Type") != pngFormat {
		return nil, errors.New("no clipboard PNG")
	}
	return httputil.ReadBodyLimit(resp.Body, maxPNGBytes)
}
