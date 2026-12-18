package urihandling

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/util/osutil"
)

func TestOpener_Open_OneArgument(t *testing.T) {
	bin := fakeOpener(t, `[ "$#" = 1 ] && [ "$1" = "$EXPECTED_URI" ]`)
	uri := `my.app:open this/%2F?q=$HOME&x='two'#frag`
	t.Setenv("EXPECTED_URI", uri)
	require.NoError(t, bin.open(t.Context(), uri))
}

func TestOpener_Open_MissingExecutable(t *testing.T) {
	require.ErrorIs(t, opener(filepath.Join(t.TempDir(), "missing")).open(t.Context(), "app:open"), os.ErrNotExist)
}

func TestOpener_Open_LauncherFailure(t *testing.T) {
	const uri = "app:private"

	err := fakeOpener(t, `echo "$1" >&2; exit 1`).open(t.Context(), uri)
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Empty(t, exitErr.Stderr)
	assert.NotContains(t, err.Error(), uri)
}

func TestOpener_Open_Deadline(t *testing.T) {
	bin := fakeOpener(t, `exec /bin/sleep 30`)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, bin.open(ctx, "app:open"), context.DeadlineExceeded)
}

func fakeOpener(t *testing.T, script string) opener {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opener")
	// #nosec G306 -- executable fixture in the test's private directory.
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), osutil.ExecFile))
	return opener(path)
}
