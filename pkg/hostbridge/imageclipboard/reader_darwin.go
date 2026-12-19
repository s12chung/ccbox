package imageclipboard

import (
	"context"
	_ "embed"
	"strconv"
	"time"
)

//go:embed pasteboard.js
var pasteboardJS string

func toolForOS() tool { return pasteboard{maxBytes: maxOutputBytes} }

type pasteboard struct {
	name     string
	maxBytes int
}

func (p pasteboard) listFormats(ctx context.Context) ([]byte, error) {
	return runJXA(ctx, pasteboardJS, p.name, "probe")
}

func (p pasteboard) readPNG(ctx context.Context) ([]byte, error) {
	data, err := runJXA(ctx, pasteboardJS, p.name, "read", strconv.Itoa(p.maxBytes))
	if len(data) == 0 {
		return nil, err
	}
	return data, err
}

func runJXA(ctx context.Context, script string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args = append([]string{"-l", "JavaScript", "-e", script}, args...)
	return run(ctx, "/usr/bin/osascript", args...)
}
