package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repoRoot resolves this file's location up to the repo root, since go test
// runs from the package dir
func repoRoot(t *testing.T) string {
	t.Helper()

	_, this, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(this), "..", "..", "..", "..") // tools/toolsbuild/pkg/build → repo root
}

func TestBuildCmd(t *testing.T) {
	cmd := buildCmd(context.Background(), "arm64", "/tmp/roots/out/ccboxtools")

	assert.Equal(t, []string{
		"go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w", "-o", "/tmp/roots/out/ccboxtools", ".",
	}, cmd.Args)
	assert.Equal(t, "tools/ccboxtools", cmd.Dir)
	assert.Equal(t, append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=arm64"), cmd.Env)
}

func TestBuild(t *testing.T) {
	t.Chdir(repoRoot(t))

	out := filepath.Join(t.TempDir(), "ccboxtools")
	require.NoError(t, Build(context.Background(), runtime.GOARCH, out))

	info, err := os.Stat(out)
	require.NoError(t, err)
	assert.Positive(t, info.Size())
}

func TestBuild_CompileError(t *testing.T) {
	t.Chdir(repoRoot(t))

	// an unknown arch fails the build
	err := Build(context.Background(), "badarch", filepath.Join(t.TempDir(), "ccboxtools"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "go build tools/ccboxtools")
}

func TestWriteOverlay(t *testing.T) {
	out := filepath.Join(t.TempDir(), "ccboxtools")

	require.NoError(t, WriteOverlay(out))

	body, err := os.ReadFile(out + ".overlay.json") // #nosec G304 -- the test's own temp dir
	require.NoError(t, err)
	embedded, err := filepath.Abs(embeddedPath)
	require.NoError(t, err)
	assert.JSONEq(t, fmt.Sprintf(`{"Replace":{%q:%q}}`, embedded, out), string(body))
}
