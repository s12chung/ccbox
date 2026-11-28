// Package build compiles the ccboxtools nested module with the canonical
// build — shared by make (tools/toolsbuild) and `ccbox doctor tools`.
package build

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/s12chung/ccbox/pkg/util/osutil"
)

// Build compiles the ccboxtools main package into relOutPath for linux/<goarch>.
// It must run from the repo root (the project dir).
func Build(ctx context.Context, goarch, relOutPath string) error {
	abs, err := filepath.Abs(relOutPath)
	if err != nil {
		return err
	}
	out, err := buildCmd(ctx, goarch, abs).CombinedOutput()
	if err != nil {
		return fmt.Errorf("go build tools/ccboxtools: %w\n%s", err, out)
	}
	return nil
}

func buildCmd(ctx context.Context, goarch, outPath string) *exec.Cmd {
	// #nosec G204 -- goarch/outPath come from make/doctor, not user input
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w", "-o", outPath, ".")
	cmd.Dir = "tools/ccboxtools" // relative to the project dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+goarch)
	return cmd
}

// embeddedPath is the path ccbox's main.go embeds the binary from
const embeddedPath = "dist/ccboxtools"

// overlay is the `go build -overlay` JSON: Replace maps the go:embed path to the file that replaces it
type overlay struct {
	Replace map[string]string `json:"Replace"` //nolint:tagliatelle // go's overlay format, not snake_case
}

// WriteOverlay writes the `go build -overlay` JSON at relOutPath+".overlay.json",
// replacing go:embed's embeddedPath with relOutPath
func WriteOverlay(relOutPath string) error {
	embedded, err := filepath.Abs(embeddedPath)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(relOutPath)
	if err != nil {
		return err
	}
	body, err := json.Marshal(overlay{Replace: map[string]string{embedded: out}})
	if err != nil {
		return err
	}
	return osutil.AtomicWriteFile(relOutPath+".overlay.json", body)
}
