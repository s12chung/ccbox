package mise

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/must"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/slug"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

// The committed config fixture: the project config's body and the lock body
// commitLock writes for it.
const (
	fixtureConfig = "[tools]\nnode = \"26\"\n"
	fixtureLock   = "lock"
)

func TestLatestRelease(t *testing.T) {
	t.Run("the latest installable release, its v prefix trimmed", func(t *testing.T) {
		fresh := time.Now().Add(time.Hour).Format(time.RFC3339) // younger than the release age
		stubAqua(t, map[string]string{"/repos/jdx/mise/releases": fmt.Sprintf(
			`[{"tag_name":"v2026.11.0","prerelease":true,"published_at":%q},`+ // a flagged prerelease
				`{"tag_name":"v2026.10.15","published_at":%q},`+
				`{"tag_name":"v2026.10.12","published_at":%q}]`,
			fresh, fresh, agedPublished)})

		version, err := LatestRelease(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "2026.10.12", version)
	})

	t.Run("a fetch error carries the aqua source's label", func(t *testing.T) {
		stubAqua(t, nil)

		_, err := LatestRelease(t.Context())

		require.ErrorContains(t, err, "aqua: jdx/mise:")
	})
}

func TestLock_SkipFresh_NoConfig(t *testing.T) {
	testutil.Home(t)
	projectDir := t.TempDir()
	require.NoError(t, Lock(t.Context(), "image", ProjectConfigPath(projectDir), LockOptions{SkipFresh: true}))
	_, err := os.Stat(LockPath(ProjectConfigPath(projectDir)))
	require.ErrorIs(t, err, os.ErrNotExist, "no config, no lock")
}

func TestLock_SkipFresh_FreshLock(t *testing.T) {
	testutil.Home(t)
	configPath := ProjectConfigPath(t.TempDir())
	require.NoError(t, os.WriteFile(configPath, []byte(fixtureConfig), osutil.File))
	require.NoError(t, commitLock(t, configPath))

	// a fresh lock skips the docker run, so this passes without a daemon
	require.NoError(t, Lock(t.Context(), "image", configPath, LockOptions{SkipFresh: true}))
	lock, err := os.ReadFile(LockPath(configPath))
	require.NoError(t, err)
	assert.Equal(t, fixtureLock, string(lock), "a fresh lock is left untouched")
}

func TestLockExpander_SHAUnderTmp(t *testing.T) {
	testutil.Home(t)
	configPath := ProjectConfigPath(t.TempDir())
	require.NoError(t, os.WriteFile(configPath, []byte(fixtureConfig), osutil.File))
	require.NoError(t, commitLock(t, configPath))

	shaPath := filepath.Join(userdir.Tmp(), "misesha", slug.Path(configPath)+".sha256")
	require.FileExists(t, shaPath, "the sha lands under userdir's tmp")
	_, err := os.Stat(configPath + ".sha256")
	require.ErrorIs(t, err, os.ErrNotExist, "the config's dir carries no sha")
}

func TestLock_SkipFresh_UserConfig(t *testing.T) {
	seedUser(t)

	// a fresh lock skips the docker run, so this passes without a daemon
	require.NoError(t, Lock(t.Context(), "image", UserConfigPath(), LockOptions{SkipFresh: true}))
	lock, err := os.ReadFile(LockPath(UserConfigPath()))
	require.NoError(t, err)
	assert.Equal(t, fixtureLock, string(lock), "a fresh lock is left untouched")
}

// commitLock writes both lock artifacts for the config on disk — the state Lock
// leaves behind, without the docker run its test can't make.
func commitLock(t *testing.T, configPath string) error {
	t.Helper()
	expander := osutil.Expander{
		Source:    configPath,
		Expansion: LockPath(configPath),
		SHAPath:   filepath.Join(userdir.Tmp(), "misesha", slug.Path(configPath)+".sha256"),
	}
	return expander.Expand([]byte(fixtureLock))
}

func TestReplaceSidecars(t *testing.T) {
	testutil.Home(t)
	configPath := ProjectConfigPath(t.TempDir())

	t.Run("a generation replaces the previous one", func(t *testing.T) {
		require.NoError(t, replaceSidecars(configPath, map[string][]byte{
			"npm-tool/1.0.0/aube-lock.yaml": []byte("old"),
		}))
		require.NoError(t, replaceSidecars(configPath, map[string][]byte{
			"npm-tool/1.1.0/aube-lock.yaml": []byte("new"),
		}))

		body, err := os.ReadFile(filepath.Join(SidecarsPath(configPath), "npm-tool/1.1.0/aube-lock.yaml"))
		require.NoError(t, err)
		assert.Equal(t, "new", string(body))
		_, err = os.Stat(filepath.Join(SidecarsPath(configPath), "npm-tool/1.0.0"))
		require.ErrorIs(t, err, os.ErrNotExist, "the previous generation's dir is gone")
	})

	t.Run("an empty generation clears the sidecars", func(t *testing.T) {
		require.NoError(t, replaceSidecars(configPath, nil))
		_, err := os.Stat(SidecarsPath(configPath))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

// commitSidecars writes the config's sidecar files — the state replaceSidecars
// leaves behind
func commitSidecars(t *testing.T, configPath string, sidecars map[string][]byte) {
	t.Helper()
	for _, rel := range slices.Sorted(maps.Keys(sidecars)) {
		require.NoError(t, osutil.SafeWriteFile(filepath.Join(SidecarsPath(configPath), rel), sidecars[rel]))
	}
}

// seedUser seeds the user-level config and commits its lock
func seedUser(t *testing.T) {
	t.Helper()
	testutil.Home(t)
	require.NoError(t, SeedConfig(UserConfigPath(), ConfigSet{}))
	require.NoError(t, commitLock(t, UserConfigPath()))
}

// embedFSFixture mirrors the raw embed: no docker/mise — BuildFS injects it.
func embedFSFixture() fs.FS {
	return fstest.MapFS{
		"Dockerfile":                {Data: []byte("FROM base\nCOPY docker/mise/ /etc/mise/\n")},
		"docker/desktop/desktop.sh": {Data: []byte("echo")},
	}
}

func TestIndependentTools(t *testing.T) {
	assert.Equal(t, independentTools, IndependentTools())

	// a clone: mutating the answer doesn't leak into the next call
	tools := IndependentTools()
	tools[0] = Tool{Name: "bogus"}
	assert.Equal(t, independentTools, IndependentTools())
}

func TestAptTools(t *testing.T) {
	assert.Equal(t, aptTools, AptTools())

	// a clone: mutating the answer doesn't leak into the next call
	group := AptTools()
	group.Packages[0] = "bogus"
	assert.Equal(t, aptTools, AptTools())
}

func TestBuildFS(t *testing.T) {
	testutil.Home(t) // the user level starts empty, like a fresh host

	projectDir := t.TempDir()
	require.NoError(t, os.WriteFile(ProjectConfigPath(projectDir), []byte(fixtureConfig), osutil.File))
	require.NoError(t, commitLock(t, ProjectConfigPath(projectDir)))

	tests := []struct {
		name       string
		seedUser   bool
		projectDir string
		wantErr    bool
		wantConfig string
		wantLock   string
	}{
		// rootSeed seeds the user level on every ccbox invocation, so no config is
		// an error: there is nothing to build from
		{name: "no config", projectDir: t.TempDir(), wantErr: true},
		{name: "user", seedUser: true, projectDir: t.TempDir(), wantConfig: string(must.Get(renderConfig(ConfigSet{}))), wantLock: fixtureLock},
		// the user level is seeded here too: the project's own config wins
		{name: "project", seedUser: true, projectDir: projectDir, wantConfig: fixtureConfig, wantLock: fixtureLock},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.seedUser {
				seedUser(t)
			}
			merged, err := BuildFS(embedFSFixture(), tt.projectDir)
			if tt.wantErr {
				require.ErrorContains(t, err, "no mise config to build from")
				return
			}
			require.NoError(t, err)

			config, err := fs.ReadFile(merged, contextConfigPath)
			require.NoError(t, err)
			assert.Equal(t, tt.wantConfig, string(config), "the config at docker/mise/ is the flow's own")

			lock, err := fs.ReadFile(merged, contextLockPath)
			if tt.wantLock == "" {
				require.Error(t, err, "the default flow embeds no lock")
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantLock, string(lock))
			}

			_, err = fs.ReadFile(merged, "Dockerfile")
			require.NoError(t, err, "the rest of the embed stays untouched")
		})
	}
}

func TestBuildFS_Sidecars(t *testing.T) {
	t.Run("the committed sidecars land in the context", func(t *testing.T) {
		testutil.Home(t)
		configPath := ProjectConfigPath(t.TempDir())
		require.NoError(t, os.WriteFile(configPath, []byte(fixtureConfig), osutil.File))
		require.NoError(t, commitLock(t, configPath))
		commitSidecars(t, configPath, map[string][]byte{"npm-tool/1.0.0/aube-lock.yaml": []byte("graph")})

		merged, err := BuildFS(embedFSFixture(), filepath.Dir(configPath))
		require.NoError(t, err)
		body, err := fs.ReadFile(merged, contextSidecarsPath+"/npm-tool/1.0.0/aube-lock.yaml")
		require.NoError(t, err)
		assert.Equal(t, "graph", string(body))
	})

	t.Run("no sidecars, no context entries", func(t *testing.T) {
		seedUser(t)

		merged, err := BuildFS(embedFSFixture(), t.TempDir())
		require.NoError(t, err)
		_, err = fs.Stat(merged, contextSidecarsPath)
		require.ErrorIs(t, err, fs.ErrNotExist, "the context carries no sidecar tree")
	})
}

// toolsConfig is the fixture config: the shapes a [tools] table carries
const toolsConfig = `[tools]
go = "1.26"
python = { version = "3.13", postinstall = "python -m pip install --no-cache-dir setuptools==70.0.0" }

[tools."npm:playwright"]
version = "latest"

[bootstrap.packages]
"apt:build-essential" = "latest"
"apt:libatomic1" = "latest"
`

func TestPinFor(t *testing.T) {
	tests := []struct {
		name  string
		state ToolState
		want  string
	}{
		{"the written pin as-is", ToolState{Pins: map[string]string{"go": "1.26"}}, "1.26"},
		{"the unwritten pin fetched", ToolState{VersionFunc: pinned(map[string]string{"go": "1.27"})}, "1.27"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pin, err := tt.state.PinFor(t.Context(), "go")

			require.NoError(t, err)
			assert.Equal(t, tt.want, pin)
		})
	}
}

func TestPinFor_Errors(t *testing.T) {
	t.Run("a nil VersionFunc is the unresolved pin erroring", func(t *testing.T) {
		_, err := ToolState{}.PinFor(t.Context(), "go")

		require.ErrorContains(t, err, "mise: go: no pin resolved")
	})
}

func TestSeedToolState(t *testing.T) {
	state := SeedToolState()

	want := make(map[string]string, len(devTools))
	for _, tool := range devTools {
		want[tool.Name] = ""
	}
	assert.Equal(t, want, state.Pins, "the dev tools are the checks' prefill, unpinned")
}

func TestTargetConfigPath(t *testing.T) {
	t.Run("picks the project config over the user's", func(t *testing.T) {
		seedUser(t)
		projectDir := t.TempDir()
		require.NoError(t, os.WriteFile(ProjectConfigPath(projectDir), []byte("custom"), osutil.File))

		path, err := TargetConfigPath(projectDir, false)

		require.NoError(t, err)
		assert.Equal(t, ProjectConfigPath(projectDir), path)
	})

	t.Run("falls back to the user config", func(t *testing.T) {
		seedUser(t)

		path, err := TargetConfigPath(t.TempDir(), false)

		require.NoError(t, err)
		assert.Equal(t, UserConfigPath(), path)
	})

	t.Run("errors when neither is present", func(t *testing.T) {
		testutil.Home(t)

		_, err := TargetConfigPath(t.TempDir(), false)

		require.Error(t, err)
		assert.ErrorContains(t, err, "no mise config to update or lock")
	})

	t.Run("a user ask targets the user config over the picked project config", func(t *testing.T) {
		seedUser(t)
		projectDir := t.TempDir()
		require.NoError(t, os.WriteFile(ProjectConfigPath(projectDir), []byte("custom"), osutil.File))

		path, err := TargetConfigPath(projectDir, true)

		require.NoError(t, err)
		assert.Equal(t, UserConfigPath(), path)
	})

	t.Run("a user ask errors without a user config", func(t *testing.T) {
		testutil.Home(t)

		_, err := TargetConfigPath(t.TempDir(), true)

		require.Error(t, err)
		assert.ErrorContains(t, err, "no user config")
	})
}

func TestReadToolState(t *testing.T) {
	testutil.Home(t)
	configPath := ProjectConfigPath(t.TempDir())
	require.NoError(t, os.WriteFile(configPath, []byte(toolsConfig), osutil.File))

	state, err := ReadToolState(configPath)

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"go": "1.26", "python": "3.13", "npm:playwright": "latest"}, state.Pins,
		"the [tools] table's pins, sub-tables included")
	assert.Equal(t, map[string]string{"python": "python -m pip install --no-cache-dir setuptools==70.0.0"}, state.PostInstalls,
		"the inline table's postinstall is read too")
	assert.Equal(t, []string{"build-essential", "libatomic1"}, state.Packages,
		"the [bootstrap.packages] keys, bare and sorted")
}

func TestReadToolState_Errors(t *testing.T) {
	t.Run("broken toml", func(t *testing.T) {
		testutil.Home(t)
		configPath := ProjectConfigPath(t.TempDir())
		require.NoError(t, os.WriteFile(configPath, []byte("[tools\n"), osutil.File))

		_, err := ReadToolState(configPath)

		require.Error(t, err)
		assert.ErrorContains(t, err, "mise:")
	})
}

// stubPyPI serves the fixture indexes at PyPI's JSON paths
func stubPyPI(t *testing.T, indexes map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	for path, index := range indexes {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(index))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	pypiURL = server.URL
	t.Cleanup(func() { pypiURL = pypiBaseURL })
}

// stubAqua serves the fixture releases at the GitHub API's repo paths
func stubAqua(t *testing.T, releases map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	for path, body := range releases {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	aquaURL = server.URL
	t.Cleanup(func() { aquaURL = aquaBaseURL })
}

// pinned serves the map as the version func
func pinned(latests map[string]string) func(context.Context, string) (string, error) {
	return func(_ context.Context, name string) (string, error) { return latests[name], nil }
}

// resolvedConfig resolves the tools, wrapping them with the packages rows
func resolvedConfig(tools []Tool, state ToolState, packages []string) (ConfigSet, error) {
	rts, err := ResolvedTools(context.Background(), tools, state)
	if err != nil {
		return ConfigSet{}, err
	}
	return ConfigSet{Tools: rts, Packages: packages}, nil
}

// renderConfig executes the tmpl for the config set — SeedConfig's content
func renderConfig(configSet ConfigSet) ([]byte, error) {
	var b bytes.Buffer
	if err := configTmpl.Execute(&b, configSet); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
