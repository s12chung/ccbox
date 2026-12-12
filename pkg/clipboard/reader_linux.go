package clipboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func toolForOS() tool {
	switch {
	case os.Getenv("WAYLAND_DISPLAY") != "":
		return wlPaste{}
	case os.Getenv("DISPLAY") != "":
		return xclip{}
	default:
		return unavailableTool{errors.New("clipboard requires a graphical session (WAYLAND_DISPLAY or DISPLAY)")}
	}
}

type wlPaste struct{}

func (w wlPaste) listFormats(ctx context.Context) ([]byte, error) {
	return w.read(ctx, "--list-types")
}

func (w wlPaste) readPNG(ctx context.Context) ([]byte, error) {
	return w.read(ctx, "--no-newline", "--type", pngFormat)
}

func (wlPaste) read(ctx context.Context, args ...string) ([]byte, error) {
	data, err := run(ctx, "wl-paste", args...)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w; install wl-clipboard on the host", err)
	}
	if isEmptySelection(err, "Nothing is copied") {
		return nil, nil
	}
	return data, err
}

type xclip struct{}

func (x xclip) listFormats(ctx context.Context) ([]byte, error) {
	return x.read(ctx, "TARGETS")
}

func (x xclip) readPNG(ctx context.Context) ([]byte, error) {
	return x.read(ctx, pngFormat)
}

func (xclip) read(ctx context.Context, target string) ([]byte, error) {
	data, err := run(ctx, "xclip", "-selection", "clipboard", "-o", "-t", target)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w; install xclip on the host", err)
	}
	if isEmptySelection(err, "Error: target "+target+" not available") {
		return nil, nil
	}
	return data, err
}

func isEmptySelection(err error, diagnostic string) bool {
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	return ok && exitErr.ExitCode() == 1 && strings.TrimSpace(string(exitErr.Stderr)) == diagnostic
}
