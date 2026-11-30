package mise

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/misekit"
)

func TestResolvedTools(t *testing.T) {
	t.Run("a tool new to the config fetches its latest, pinned to the minor", func(t *testing.T) {
		stubs := map[string]string{
			"/data/go.toml": versionList(map[string]time.Time{
				"1.26.5": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "1.27.2": time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			}),
			"/data/node.toml": versionList(map[string]time.Time{
				"26.11.0": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "26.12.0": time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			}),
		}
		stubVersions(t, stubs)

		rts, err := ResolvedTools(t.Context(), []Tool{{Name: "node"}, {Name: "go"}}, ToolState{
			VersionFunc: misekit.LatestVersion,
		})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"go": "1.27", "node": "26.12"}, pins(rts))
	})

	t.Run("a tool pinned in the config keeps its pin as written", func(t *testing.T) {
		rts, err := ResolvedTools(t.Context(), []Tool{{Name: "go"}, {Name: "node"}}, ToolState{
			Pins: map[string]string{"go": "1.24.1"}, VersionFunc: pinned(map[string]string{"node": "26.12"}),
		})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"go": "1.24.1", "node": "26.12"}, pins(rts))
	})

	t.Run("an all-pinned config never fetches", func(t *testing.T) {
		rts, err := ResolvedTools(t.Context(), []Tool{{Name: "go"}}, ToolState{Pins: map[string]string{"go": "1.25"}})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"go": "1.25"}, pins(rts))
	})

	t.Run("the postinstall's packages fill their full release", func(t *testing.T) {
		rts, err := ResolvedTools(t.Context(), []Tool{
			{Name: "node"},
			{Name: "python", PostInstallCmdTmpl: pipCmdTmpl, PostInstallTools: pipTools},
		}, ToolState{
			Pins: map[string]string{"python": "3.13"}, // python keeps its pin
			VersionFunc: pinned(map[string]string{
				"node": "26.12", "pypi:setuptools": "84.0.0", "pypi:wheel": "0.48.0",
			}),
		})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"node": "26.12", "python": "3.13"}, pins(rts))
		assert.Equal(t, "python -m pip install --no-cache-dir setuptools==84.0.0 wheel==0.48.0", rts[1].PostInstall,
			"the full releases — pip's == matches an exact version")
	})

	t.Run("a written postinstall is used as-is — its packages never fetch", func(t *testing.T) {
		rts, err := ResolvedTools(t.Context(), []Tool{{Name: "python", PostInstallCmdTmpl: pipCmdTmpl, PostInstallTools: pipTools}},
			ToolState{
				Pins:         map[string]string{"python": "3.13"},
				PostInstalls: map[string]string{"python": "python -m pip install --no-cache-dir setuptools==70.0.0"},
			})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"python": "3.13"}, pins(rts))
		assert.Equal(t, "python -m pip install --no-cache-dir setuptools==70.0.0", rts[0].PostInstall,
			"the written postinstall carries its pins — none resolve")
	})
}

// pins maps the resolved tools to their pins
func pins(rts []ResolvedTool) map[string]string {
	m := make(map[string]string, len(rts))
	for _, rt := range rts {
		m[rt.Name] = rt.Pin
	}
	return m
}

// versionList renders a versions-service TOML list dating every release
func versionList(versions map[string]time.Time) string {
	var list strings.Builder
	list.WriteString("[versions]\n")
	for _, version := range slices.Sorted(maps.Keys(versions)) {
		fmt.Fprintf(&list, "%q = { created_at = %s }\n", version, versions[version].UTC().Format(time.RFC3339Nano))
	}
	return list.String()
}

// stubVersions serves the fixture lists at the versions service's data paths
func stubVersions(t *testing.T, lists map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	for path, list := range lists {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(list))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	misekit.VersionsURL = server.URL
	t.Cleanup(func() { misekit.VersionsURL = misekit.VersionsBaseURL })
}

func TestResolvedTools_Errors(t *testing.T) {
	t.Run("a fetch error propagates", func(t *testing.T) {
		_, err := ResolvedTools(t.Context(), []Tool{{Name: "go"}}, ToolState{VersionFunc: func(context.Context, string) (string, error) {
			return "", errors.New("the versions service is down")
		}})

		require.ErrorContains(t, err, "the versions service is down")
	})
}

func TestResolvedTools_Concurrency(t *testing.T) {
	t.Run("results retain input order despite completion order", func(t *testing.T) {
		tools := []Tool{{Name: "slow"}, {Name: "fast"}}
		resolved, err := ResolvedTools(t.Context(), tools, ToolState{VersionFunc: func(_ context.Context, name string) (string, error) {
			if name == "slow" {
				time.Sleep(20 * time.Millisecond)
			}
			return "1.0", nil
		}})

		require.NoError(t, err)
		assert.Equal(t, []string{"slow", "fast"}, []string{resolved[0].Name, resolved[1].Name})
	})

	t.Run("resolutions are concurrent and bounded by the limit", func(t *testing.T) {
		started, release := make(chan struct{}, 8), make(chan struct{})
		active, maximum := atomic.Int32{}, atomic.Int32{}
		tools := make([]Tool, 8)
		for i := range tools {
			tools[i].Name = fmt.Sprintf("tool-%d", i)
		}
		done := make(chan error, 1)
		go func() {
			_, err := ResolvedTools(t.Context(), tools,
				ToolState{VersionFunc: func(ctx context.Context, _ string) (string, error) {
					current := active.Add(1)
					defer active.Add(-1)
					updateMaximum(&maximum, current)
					started <- struct{}{}

					select {
					case <-release:
						return "1.0", nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				}})
			done <- err
		}()
		for range resolutionConcurrency {
			<-started
		}
		select {
		case <-started:
			t.Fatal("started more than the concurrency limit")
		case <-time.After(20 * time.Millisecond):
		}
		close(release)

		require.NoError(t, <-done)
		assert.Equal(t, int32(resolutionConcurrency), maximum.Load())
	})

	t.Run("the first error cancels in-flight resolutions", func(t *testing.T) {
		started, allStarted := make(chan struct{}, resolutionConcurrency), make(chan struct{})
		var count atomic.Int32

		_, err := ResolvedTools(t.Context(), []Tool{{Name: "fail"}, {Name: "one"}, {Name: "two"}, {Name: "three"}},
			ToolState{VersionFunc: func(ctx context.Context, name string) (string, error) {
				started <- struct{}{}
				if count.Add(1) == resolutionConcurrency {
					close(allStarted)
				}
				<-allStarted
				if name == "fail" {
					return "", errors.New("failed")
				}
				<-ctx.Done()
				return "", ctx.Err()
			}})

		require.ErrorContains(t, err, "failed")
		assert.Len(t, started, resolutionConcurrency)
	})

	t.Run("caller deadline bounds the entire resolution", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()
		started := time.Now()

		_, err := ResolvedTools(ctx, []Tool{{Name: "one"}, {Name: "two"}, {Name: "three"}, {Name: "four"}, {Name: "five"}},
			ToolState{VersionFunc: func(ctx context.Context, _ string) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			}})

		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Less(t, time.Since(started), 500*time.Millisecond)
	})
}

func updateMaximum(maximum *atomic.Int32, current int32) {
	previous := maximum.Load()
	if current <= previous || maximum.CompareAndSwap(previous, current) {
		return
	}
	updateMaximum(maximum, current)
}

const pipCmdTmpl = `python -m pip install --no-cache-dir{{range .}} {{.Name}}=={{.Version}}{{end}}`

var pipTools = []Tool{{Name: "pypi:setuptools"}, {Name: "pypi:wheel"}}

func TestNewResolvedTool(t *testing.T) {
	python := Tool{Name: "python", PostInstallCmdTmpl: pipCmdTmpl, PostInstallTools: pipTools}
	tests := []struct {
		name  string
		tool  Tool
		state ToolState
		want  ResolvedTool
	}{
		{
			"the written pins range into the cmd",
			python,
			ToolState{Pins: map[string]string{
				"python": "3.13", "pypi:setuptools": "82.0.1", "pypi:wheel": "0.47.0",
			}},
			ResolvedTool{
				Name: "python", Pin: "3.13",
				PostInstall: "python -m pip install --no-cache-dir setuptools==82.0.1 wheel==0.47.0",
			},
		},
		{
			"the unwritten pins fill off the version func",
			python,
			ToolState{
				Pins:        map[string]string{"python": "3.13"},
				VersionFunc: pinned(map[string]string{"pypi:setuptools": "84.0.0", "pypi:wheel": "0.48.0"}),
			},
			ResolvedTool{
				Name: "python", Pin: "3.13",
				PostInstall: "python -m pip install --no-cache-dir setuptools==84.0.0 wheel==0.48.0",
			},
		},
		{
			"the name renders sans its backend prefix",
			Tool{Name: "python", PostInstallCmdTmpl: "pip index versions {{range .}}{{.Name}}{{end}}", PostInstallTools: []Tool{{Name: "pypi:wheel"}}},
			ToolState{VersionFunc: pinned(map[string]string{"python": "3.13", "pypi:wheel": "0.47.0"})},
			ResolvedTool{Name: "python", Pin: "3.13", PostInstall: "pip index versions wheel"},
		},
		{
			"a static cmd — no names — stays as written",
			Tool{Name: "npm:playwright", PostInstallCmdTmpl: "playwright install-deps chromium && playwright install chromium", PostInstallAlways: true},
			ToolState{Pins: map[string]string{"npm:playwright": "1.64"}},
			ResolvedTool{
				Name: "npm:playwright", Pin: "1.64",
				PostInstall: "playwright install-deps chromium && playwright install chromium",
			},
		},
		{
			"the config's written postinstall is used as-is — its packages never fetch",
			python,
			ToolState{
				Pins:         map[string]string{"python": "3.13", "pypi:setuptools": "82.0.1"}, // present yet bypassed
				PostInstalls: map[string]string{"python": "python -m pip install setuptools==70.0.0"},
			},
			ResolvedTool{Name: "python", Pin: "3.13", PostInstall: "python -m pip install setuptools==70.0.0"},
		},
		{
			"no packages and no static — the plain pin",
			Tool{Name: "python", PostInstallCmdTmpl: pipCmdTmpl},
			ToolState{Pins: map[string]string{"python": "3.13"}},
			ResolvedTool{Name: "python", Pin: "3.13"},
		},
		{
			"no postinstall — the plain pin, the comment kept",
			Tool{Name: "go", Comment: "# the toolchain"},
			ToolState{Pins: map[string]string{"go": "1.26"}},
			ResolvedTool{Name: "go", Pin: "1.26", Comment: "# the toolchain"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, err := newResolvedTool(t.Context(), tt.tool, tt.state)

			require.NoError(t, err)
			assert.Equal(t, tt.want, rt)
		})
	}
}

func TestNewResolvedTool_Errors(t *testing.T) {
	python := Tool{Name: "python", PostInstallCmdTmpl: pipCmdTmpl, PostInstallTools: pipTools}

	t.Run("a fetch error propagates", func(t *testing.T) {
		_, err := newResolvedTool(t.Context(), python, ToolState{VersionFunc: func(context.Context, string) (string, error) {
			return "", errors.New("the versions service is down")
		}})

		require.ErrorContains(t, err, "the versions service is down")
	})

	t.Run("a fetch coming back empty is the unresolved pin erroring", func(t *testing.T) {
		_, err := newResolvedTool(t.Context(), python, ToolState{
			Pins:        map[string]string{"python": "3.13"},
			VersionFunc: func(context.Context, string) (string, error) { return "", nil },
		})

		require.ErrorContains(t, err, "mise: pypi:setuptools: no pin resolved")
	})

	// the tmpl is user-authored in a runtime yaml — it fails as an error, never a panic
	t.Run("an unparseable tmpl errors", func(t *testing.T) {
		tool := Tool{Name: "ruby", PostInstallCmdTmpl: "{{bogus", PostInstallTools: []Tool{{Name: "rubygems:bundler"}}}
		_, err := newResolvedTool(t.Context(), tool, ToolState{Pins: map[string]string{"ruby": "3.3", "rubygems:bundler": "2.5"}})

		require.ErrorContains(t, err, "mise: ruby: postinstall_cmd_tmpl")
	})

	t.Run("a tmpl field no package carries errors", func(t *testing.T) {
		tool := Tool{Name: "ruby", PostInstallCmdTmpl: "{{.Bogus}}", PostInstallTools: []Tool{{Name: "rubygems:bundler"}}}
		_, err := newResolvedTool(t.Context(), tool, ToolState{Pins: map[string]string{"ruby": "3.3", "rubygems:bundler": "2.5"}})

		require.ErrorContains(t, err, "mise: ruby: postinstall_cmd_tmpl")
	})
}
