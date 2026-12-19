package imageclipboard

import (
	"bytes"
	"context"
	"errors"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/pngutil"
)

const (
	maxOutputBytes = 20 << 20
	pngFormat      = "image/png"
)

// A tool returns newline-separated formats and raw PNG bytes, or nil if the clipboard has no image.
type tool interface {
	listFormats(ctx context.Context) ([]byte, error)
	readPNG(ctx context.Context) ([]byte, error)
}

type toolReader struct{ tool tool }

func (r toolReader) HasImage(ctx context.Context) (bool, error) {
	return hasPNG(r.tool.listFormats(ctx))
}

func hasPNG(data []byte, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	for format := range bytes.SplitSeq(data, []byte("\n")) {
		if string(format) == pngFormat {
			return true, nil
		}
	}
	return false, nil
}

func (r toolReader) ReadPNG(ctx context.Context) ([]byte, error) {
	data, err := r.tool.readPNG(ctx)
	if err != nil || data == nil {
		return nil, err
	}
	if err := pngutil.Validate(data); err != nil {
		return nil, err
	}
	return data, nil
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := cmdgen.LimitedOutput(ctx, maxOutputBytes, name, args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C") // Keep empty-selection diagnostics independent of the host locale.
	data, err := cmd.Output()
	return data, errors.Join(ctx.Err(), err)
}

// An unavailable clipboard should fail reads, not server startup.
//
//nolint:unused // Only non-Darwin hosts need this fallback.
type unavailableTool struct{ err error }

func (t unavailableTool) listFormats(context.Context) ([]byte, error) { return nil, t.err } //nolint:unused,unparam
func (t unavailableTool) readPNG(context.Context) ([]byte, error)     { return nil, t.err } //nolint:unused,unparam
