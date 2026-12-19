package dockerfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/models/runtime"
	"github.com/s12chung/ccbox/pkg/util/osutil"
)

// testImages pins the FROM refs the goldens render
var testImages = cfg.Images{Base: "debian:trixie-slim", Mise: "ghcr.io/jdx/mise:2026.10.12"}

// allSelection selects every runtime: the render matches the all-runtimes image,
// byte for byte.
func allSelection(t *testing.T) []runtime.Runtime {
	t.Helper()
	return runtime.MiseRuntimes(runtime.All())
}

// goSelection reads the go-only config's selection — the subset ccbox build
// composes for a project pinning go alone
func goSelection(t *testing.T) runtime.MiseRuntimes {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(mise.ProjectConfigPath(dir), []byte("[tools]\ngo = \"1.26\"\n"), osutil.File))
	selected, err := runtime.FromMiseConfig(dir)
	require.NoError(t, err)
	return selected
}

// TestRegions pins each generated region's render.
func TestRegions(t *testing.T) {
	tests := []struct {
		name   string
		render func(regions) string
		want   string
	}{
		{"buildDeps", regions.AptBuildDeps, ""},
		{
			"buildEnv", regions.EnvBuildDeps,
			"    export CARGO_HOME=/usr/local/share/mise/cargo; \\\n    export RUSTUP_HOME=/usr/local/share/mise/rustup; \\\n",
		},
		{"systemPATHDirs", func(r regions) string { return r.PATHDirs(true) }, ":/usr/local/share/mise/cargo/bin"},
		{"userPATHDirs", func(r regions) string { return r.PATHDirs(false) }, ":/home/ccbox/go/bin:/home/ccbox/.npm-global/bin:/home/ccbox/.cargo/bin"},
		{
			"envVars", regions.EnvVars,
			"GOBIN=/home/ccbox/go/bin NPM_CONFIG_PREFIX=/home/ccbox/.npm-global NPM_CONFIG_UPDATE_NOTIFIER=false" +
				" RUSTUP_HOME=/usr/local/share/mise/rustup",
		},
		{"cacheDirs", regions.CacheDirs, "/home/ccbox/go /home/ccbox/.npm /home/ccbox/.npm-global /home/ccbox/.cargo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.render(regions{runtimes: allSelection(t)}))
		})
	}
}

// TestRegions_Selection pins the regions narrowing to a subset selection.
func TestRegions_Selection(t *testing.T) {
	selected := goSelection(t)

	tests := []struct {
		name   string
		render func(regions) string
		want   string
	}{
		{"buildDeps", regions.AptBuildDeps, ""},
		{"buildEnv", regions.EnvBuildDeps, ""},
		{"systemPATHDirs", func(r regions) string { return r.PATHDirs(true) }, ""},
		{"userPATHDirs", func(r regions) string { return r.PATHDirs(false) }, ":/home/ccbox/go/bin:/home/ccbox/.npm-global/bin"},
		{"envVars", regions.EnvVars, "GOBIN=/home/ccbox/go/bin NPM_CONFIG_PREFIX=/home/ccbox/.npm-global NPM_CONFIG_UPDATE_NOTIFIER=false"},
		{"cacheDirs", regions.CacheDirs, "/home/ccbox/go /home/ccbox/.npm /home/ccbox/.npm-global"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.render(regions{runtimes: selected}))
		})
	}
}

func TestRender(t *testing.T) {
	golden, err := os.ReadFile(filepath.Join("testdata", "TestRender.Dockerfile")) // #nosec G304 -- the test's own fixture
	require.NoError(t, err)

	composed, err := render(allSelection(t), testImages)
	require.NoError(t, err)
	assert.Equal(t, string(golden), string(composed))
}

// TestRender_SubsetSelection pins a subset selection's render.
func TestRender_SubsetSelection(t *testing.T) {
	golden, err := os.ReadFile(filepath.Join("testdata", "TestRender_SubsetSelection.Dockerfile")) // #nosec G304 -- the test's own fixture
	require.NoError(t, err)

	composed, err := render(goSelection(t), testImages)
	require.NoError(t, err)
	assert.Equal(t, string(golden), string(composed))
}

func TestPatchFS(t *testing.T) {
	fsys := fstest.MapFS{"docker/desktop.sh": {Data: []byte("echo")}}
	merged, err := PatchFS(fsys, allSelection(t), testImages)
	require.NoError(t, err)

	patched, err := fs.ReadFile(merged, "Dockerfile")
	require.NoError(t, err)
	assert.Contains(t, string(patched), "RUN apt-get update")
	assert.Contains(t, string(patched), "ENV PATH=", "the render's regions are in")

	_, err = fs.ReadFile(merged, "docker/desktop.sh")
	require.NoError(t, err, "the rest of the fs stays untouched")
}

// stubMiseRelease stubs the mise side of LatestImages
func stubMiseRelease(t *testing.T, version string) {
	t.Helper()
	stubMiseReleaseWith(t, func(context.Context) (string, error) { return version, nil })
}

func stubMiseReleaseWith(t *testing.T, fetch func(context.Context) (string, error)) {
	t.Helper()
	orig := latestMiseRelease
	latestMiseRelease = fetch
	t.Cleanup(func() { latestMiseRelease = orig })
}

// stubBaseTag stubs the base tag side of LatestImages
func stubBaseTag(t *testing.T, tag string) {
	t.Helper()
	stubBaseTagWith(t, func(context.Context) (string, error) { return tag, nil })
}

func stubBaseTagWith(t *testing.T, fetch func(context.Context) (string, error)) {
	t.Helper()
	orig := latestBaseTag
	latestBaseTag = fetch
	t.Cleanup(func() { latestBaseTag = orig })
}

func TestLatestImages(t *testing.T) {
	stubMiseRelease(t, "2026.10.12")
	stubBaseTag(t, "trixie-20250929-slim")

	images, err := LatestImages(t.Context())

	require.NoError(t, err)
	assert.Equal(t, cfg.Images{
		Base: "debian:trixie-20250929-slim",
		Mise: "ghcr.io/jdx/mise:2026.10.12",
	}, images)
}

func TestLatestImages_Concurrent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	t.Cleanup(cancel)
	baseStarted, miseStarted := make(chan struct{}), make(chan struct{})

	stubBaseTagWith(t, func(ctx context.Context) (string, error) {
		close(baseStarted)
		select {
		case <-miseStarted:
			return "trixie-20250929-slim", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	stubMiseReleaseWith(t, func(ctx context.Context) (string, error) {
		close(miseStarted)
		select {
		case <-baseStarted:
			return "2026.10.12", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})

	images, err := LatestImages(ctx)

	require.NoError(t, err)
	assert.Equal(t, cfg.Images{
		Base: "debian:trixie-20250929-slim",
		Mise: "ghcr.io/jdx/mise:2026.10.12",
	}, images)
}

func TestLatestImages_CancelsSibling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	t.Cleanup(cancel)
	miseStarted, miseCanceled := make(chan struct{}), make(chan error, 1)

	stubBaseTagWith(t, func(ctx context.Context) (string, error) {
		select {
		case <-miseStarted:
			return "", errors.New("base boom")
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	stubMiseReleaseWith(t, func(ctx context.Context) (string, error) {
		close(miseStarted)
		<-ctx.Done()
		miseCanceled <- ctx.Err()
		return "", ctx.Err()
	})

	_, err := LatestImages(ctx)

	require.ErrorContains(t, err, "base boom")
	require.ErrorIs(t, <-miseCanceled, context.Canceled)
}

func TestLatestImages_Errors(t *testing.T) {
	t.Run("a failed mise fetch errors", func(t *testing.T) {
		stubBaseTag(t, "trixie-20250929-slim")
		stubMiseReleaseWith(t, func(context.Context) (string, error) {
			return "", errors.New("fetch boom")
		})

		_, err := LatestImages(t.Context())

		require.ErrorContains(t, err, "fetch boom")
	})

	t.Run("a failed base fetch errors", func(t *testing.T) {
		stubMiseRelease(t, "2026.10.12")
		stubBaseTagWith(t, func(context.Context) (string, error) {
			return "", errors.New("base boom")
		})

		_, err := LatestImages(t.Context())

		require.ErrorContains(t, err, "base boom")
	})
}
