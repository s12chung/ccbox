package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/pick"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/slicex"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

// TestSnapshots_InitialRun pins the initial run's two prompts to one golden.
func TestSnapshots_InitialRun(t *testing.T) {
	views := captureViews(t)

	_, err := HarnessCLI(cli.All())
	require.NoError(t, err)
	_, _, err = MiseTools(mise.UserConfigPath(), mise.SeedToolState())
	require.NoError(t, err)

	require.Len(t, *views, 2)
	got := snapshot("HarnessCLI", (*views)[0]) + "\n" + snapshot("MiseTools", (*views)[1])
	assert.Equal(t, golden(t, "TestSnapshots_InitialRun.txt", got), got)
}

// captureViews stubs the prompt run headless, returning each prompt's view as
// prompted; the answers it writes only satisfy the prompts' nothing-picked guards
func captureViews(t *testing.T) *[]string {
	t.Helper()
	views := &[]string{}
	runFn = func(r pick.Runner, ptrs ...any) error {
		*views = append(*views, r.View())
		for _, ptr := range ptrs {
			switch typed := ptr.(type) {
			case *cliModel:
				*typed = cliModel{cli.CLI{PkgInfo: pkginfo.PkgInfo{Name: "pi"}}}
			case *[]pick.Item[toolModel]:
				*typed = []pick.Item[toolModel]{} // non-nil: nil is the no-terminal read
			}
		}
		return nil
	}
	t.Cleanup(func() { runFn = pick.Runner.Run })
	return views
}

// snapshot labels a view's block in the golden, right-trimming the padding
// lipgloss gives a multi-line render
func snapshot(label, view string) string {
	lines := slicex.Map(strings.Split(view, "\n"), func(line string) string { return strings.TrimRight(line, " ") })
	return "# " + label + "\n\n" + strings.Join(lines, "\n") + "\n"
}

// golden reads the testdata fixture, which UPDATE_GOLDEN=1 first rewrites as got
func golden(t *testing.T, name, got string) string {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.WriteFile(path, []byte(got), osutil.File)) // #nosec G304 -- the test's own fixture
		return got
	}
	body, err := os.ReadFile(path) // #nosec G304 -- the test's own fixture
	require.NoError(t, err)
	return string(body)
}
