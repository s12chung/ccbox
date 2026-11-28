// Command toolsbuild builds the ccboxtools binary with the canonical flags (pkg/build).
// It can't be a ccbox subcommand: ccbox embeds the binary it builds.
package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/signal"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/toolsbuild/pkg/build"
)

func main() {
	goarch := flag.String("goarch", "", "image arch of the ccboxtools binary (required)")
	out := flag.String("o", "", "output path (required)")
	isOverlay := flag.Bool("overlay", false,
		"also write a go build -overlay at <o>.overlay.json so ccbox's go:embed reads <o> instead of dist/ccboxtools")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	if err := run(ctx, stop, *goarch, *out, *isOverlay); err != nil {
		log.Errorf("%v", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, stop context.CancelFunc, goarch, out string, isOverlay bool) error {
	defer stop()

	if goarch == "" || out == "" {
		return errors.New("both -goarch and -o are required")
	}
	if err := build.Build(ctx, goarch, out); err != nil || !isOverlay {
		return err
	}
	return build.WriteOverlay(out)
}
