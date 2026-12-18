// Package xclip serves the image-only subset of xclip used by headless CLIs.
package xclip

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/installutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/pngutil"
)

const (
	pngFormat   = "image/png"
	maxPNGBytes = 20 << 20
)

// InstallShim exposes xclip on this devbox's PATH, outside the shared CLI volume.
func InstallShim() error {
	return installutil.ReplaceSymlink("/opt/ccbox/shims/xclip", "/opt/ccbox/bin/xclip")
}

// Command returns the complete stdout for a clipboard read.
type Command interface {
	Run(ctx context.Context) ([]byte, error)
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

var client = hostbridge.NewClient("clipboard")

type listFormatsCmd struct{}

func (listFormatsCmd) Run(ctx context.Context) ([]byte, error) {
	if _, err := client.Request(ctx, http.MethodHead, "/clipboard", nil, readPNG); err != nil {
		return nil, err
	}
	return []byte(pngFormat + "\n"), nil
}

type readPNGCmd struct{}

func (readPNGCmd) Run(ctx context.Context) ([]byte, error) {
	data, err := client.Request(ctx, http.MethodGet, "/clipboard", nil, readPNG)
	if err != nil {
		return nil, err
	}
	if err := pngutil.Validate(data); err != nil {
		return nil, err
	}
	return data, nil
}

func readPNG(r *http.Response) ([]byte, error) {
	if r.Header.Get("Content-Type") != pngFormat {
		return nil, errors.New("no clipboard PNG")
	}
	return httputil.ReadBodyLimit(r.Body, maxPNGBytes)
}
