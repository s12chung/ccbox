// Package xclip serves the image-only subset of xclip used by headless CLIs.
package xclip

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/pngutil"
)

const (
	// URL is the devbox's clipboard endpoint on the host gateway.
	URL         = "http://" + pkginfo.HostGatewayHost + ":" + pkginfo.ClipboardPort + "/clipboard"
	pngTarget   = "image/png"
	maxPNGBytes = 20 << 20
)

// Command returns the complete stdout for a read against the clipboard URL.
type Command interface {
	Run(ctx context.Context, url string) ([]byte, error)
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
	case pngTarget:
		return readPNGCmd{}, nil
	default:
		return nil, errors.New("unsupported clipboard target")
	}
}

type listFormatsCmd struct{}

func (listFormatsCmd) Run(ctx context.Context, url string) ([]byte, error) {
	if _, err := requestPNG(ctx, http.MethodHead, url); err != nil {
		return nil, err
	}
	return []byte(pngTarget + "\n"), nil
}

type readPNGCmd struct{}

func (readPNGCmd) Run(ctx context.Context, url string) ([]byte, error) {
	data, err := requestPNG(ctx, http.MethodGet, url)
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

func requestPNG(ctx context.Context, method, url string) ([]byte, error) {
	resp, err := httputil.RequestOK(ctx, &bridgeClient, method, url, nil)
	if err != nil {
		return nil, err
	}
	defer func() { log.WarnErr("close clipboard response", resp.Body.Close()) }()
	if resp.Header.Get("Content-Type") != pngTarget {
		return nil, errors.New("no clipboard PNG")
	}
	return httputil.ReadBodyLimit(resp.Body, maxPNGBytes)
}
