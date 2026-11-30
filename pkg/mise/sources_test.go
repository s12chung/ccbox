package mise

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/misekit"
)

const agedPublished = "2026-01-01T00:00:00Z"

// TestPypiListURL pins the tool's index path
func TestPypiListURL(t *testing.T) {
	assert.Equal(t, pypiBaseURL+"/pypi/setuptools/json", pypiIndex{}.ListURL("pypi:setuptools"))
}

func TestPypiBodyToEntries(t *testing.T) {
	t.Run("reads the package's releases off its index", func(t *testing.T) {
		agedAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

		entries, err := pypiIndex{}.BodyToEntries([]byte(`{"releases":{"0.48.0":[{"upload_time_iso_8601":"2026-01-01T00:00:00Z"}]}}`))

		require.NoError(t, err)
		assert.Equal(t, []misekit.VersionEntry{{Version: "0.48.0", CreatedAt: &agedAt}}, entries)
	})

	t.Run("the yanked releases drop, each remaining one dated by its first file", func(t *testing.T) {
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		body := `{"releases":{` +
			`"82.0.1":[{"upload_time_iso_8601":"` + at.Format(time.RFC3339) + `"}],` +
			`"82.0.0":[],` + // its files all deleted
			`"81.3.0":[{"upload_time_iso_8601":"bogus"}]}}` // an undatable file

		entries, err := pypiIndex{}.BodyToEntries([]byte(body))

		require.NoError(t, err)
		require.Len(t, entries, 2, "an empty release — nothing to install — drops")
		byVersion := map[string]misekit.VersionEntry{}
		for _, e := range entries {
			byVersion[e.Version] = e
		}
		assert.Equal(t, &at, byVersion["82.0.1"].CreatedAt, "dated by its first file")
		assert.Nil(t, byVersion["81.3.0"].CreatedAt, "an undatable file reads undated — aged")
	})

	t.Run("a malformed body errors", func(t *testing.T) {
		_, err := pypiIndex{}.BodyToEntries([]byte(`{"releases":`))

		require.Error(t, err)
	})
}

// TestPypiRegistration covers the init wiring
func TestPypiRegistration(t *testing.T) {
	t.Run("a pypi: tool resolves off PyPI's index", func(t *testing.T) {
		stubPyPI(t, map[string]string{"/pypi/setuptools/json": fmt.Sprintf(`{"releases":{`+
			`"84.0.0":[{"upload_time_iso_8601":%q}],`+ // younger than the release age
			`"83.0.0rc1":[{"upload_time_iso_8601":%q}],`+ // an unflagged prerelease
			`"82.0.1":[{"upload_time_iso_8601":%q}]}}`,
			time.Now().Add(time.Hour).Format(time.RFC3339), agedPublished, agedPublished,
		)})

		pin, err := misekit.LatestVersion(t.Context(), "pypi:setuptools")

		require.NoError(t, err)
		assert.Equal(t, "82.0.1", pin, "the full release — the nil pin rule keeps it untruncated")
	})

	t.Run("a fetch error carries the pypi source's label", func(t *testing.T) {
		stubPyPI(t, nil)

		_, err := misekit.LatestVersion(t.Context(), "pypi:bogus")

		require.ErrorContains(t, err, "pypi: pypi:bogus:")
		require.ErrorContains(t, err, "404 Not Found")
	})
}

// TestAquaListURL pins the repo's releases path
func TestAquaListURL(t *testing.T) {
	assert.Equal(t, aquaBaseURL+"/repos/quarylabs/sqruff/releases", aquaIndex{}.ListURL("aqua:quarylabs/sqruff"))
}

func TestAquaBodyToEntries(t *testing.T) {
	t.Run("tags read as versions, dated off their publish time", func(t *testing.T) {
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

		entries, err := aquaIndex{}.BodyToEntries([]byte(fmt.Sprintf(
			`[{"tag_name":"v0.43.0","published_at":%q},{"tag_name":"v1.2","published_at":%q}]`,
			at.Format(time.RFC3339), at.Format(time.RFC3339))))

		require.NoError(t, err)
		assert.Equal(t, []misekit.VersionEntry{
			{Version: "0.43.0", CreatedAt: &at},
			{Version: "1.2", CreatedAt: &at},
		}, entries)
	})

	t.Run("a flagged prerelease stays flagged", func(t *testing.T) {
		flag := true

		entries, err := aquaIndex{}.BodyToEntries([]byte(`[{"tag_name":"v1.0.0-rc1","prerelease":true}]`))

		require.NoError(t, err)
		assert.Equal(t, []misekit.VersionEntry{{Version: "1.0.0-rc1", PreRelease: &flag}}, entries)
	})

	t.Run("a malformed body errors", func(t *testing.T) {
		_, err := aquaIndex{}.BodyToEntries([]byte(`[`))

		require.Error(t, err)
	})
}

// TestAquaRegistration covers the init wiring
func TestAquaRegistration(t *testing.T) {
	t.Run("an aqua: tool resolves off its repo's releases", func(t *testing.T) {
		stubAqua(t, map[string]string{"/repos/quarylabs/sqruff/releases": fmt.Sprintf(
			`[{"tag_name":"v0.43.0","published_at":%q},`+ // younger than the release age
				`{"tag_name":"v0.42.0","published_at":%q}]`,
			time.Now().Add(time.Hour).Format(time.RFC3339), agedPublished)})

		pin, err := misekit.LatestVersion(t.Context(), "aqua:quarylabs/sqruff")

		require.NoError(t, err)
		assert.Equal(t, "0.42", pin, "the pin truncates to its minor")
	})

	t.Run("a fetch error carries the aqua source's label", func(t *testing.T) {
		stubAqua(t, nil)

		_, err := misekit.LatestVersion(t.Context(), "aqua:bogus")

		require.ErrorContains(t, err, "aqua: aqua:bogus:")
		require.ErrorContains(t, err, "404 Not Found")
	})
}

func TestAquaSource_PaginatesUntilInstallable(t *testing.T) {
	pages := map[int][]aquaRelease{1: youngAquaPage(), 2: {{TagName: "v1.9.0", PublishedAt: agedPublished}}}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, strconv.Itoa(aquaPageSize), r.URL.Query().Get("per_page"))
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if !assert.NoError(t, err) {
			return
		}
		calls.Add(1)
		assert.NoError(t, json.NewEncoder(w).Encode(pages[page]))
	}))
	defer server.Close()
	original := aquaURL
	aquaURL = server.URL
	t.Cleanup(func() { aquaURL = original })

	pin, err := misekit.LatestVersion(t.Context(), "aqua:owner/tool")

	require.NoError(t, err)
	assert.Equal(t, "1.9", pin)
	assert.Equal(t, int32(2), calls.Load())
}

func TestAquaSource_Errors(t *testing.T) {
	t.Run("an all-young listing fails at the page limit", func(t *testing.T) {
		var calls atomic.Int32
		stubAquaHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			assert.NoError(t, json.NewEncoder(w).Encode(youngAquaPage()))
		})

		_, err := misekit.LatestVersion(t.Context(), "aqua:owner/tool")

		require.ErrorContains(t, err, "pagination exhausted")
		assert.Equal(t, int32(aquaMaxPages), calls.Load())
	})

	t.Run("a primary rate-limit error includes its reset", func(t *testing.T) {
		reset := time.Now().Add(time.Hour).Unix()
		stubAquaHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Ratelimit-Remaining", "0")
			w.Header().Set("X-Ratelimit-Reset", strconv.FormatInt(reset, 10))
			w.WriteHeader(http.StatusForbidden)
		})

		_, err := misekit.LatestVersion(t.Context(), "aqua:owner/tool")

		require.ErrorContains(t, err, "GitHub rate limit exhausted until")
	})

	t.Run("a 429 error includes retry-after", func(t *testing.T) {
		stubAquaHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		})

		_, err := misekit.LatestVersion(t.Context(), "aqua:owner/tool")

		require.ErrorContains(t, err, "retry after 30")
	})

	t.Run("a rate-limit status without details stays unchanged", func(t *testing.T) {
		stubAquaHandler(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		})

		_, err := misekit.LatestVersion(t.Context(), "aqua:owner/tool")

		require.ErrorContains(t, err, "403 Forbidden")
		assert.NotContains(t, err.Error(), "rate limit")
	})

	t.Run("caller cancellation reaches the request", func(t *testing.T) {
		requested := make(chan struct{})
		stubAquaHandler(t, func(_ http.ResponseWriter, r *http.Request) {
			close(requested)
			<-r.Context().Done()
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := misekit.LatestVersion(ctx, "aqua:owner/tool")
			done <- err
		}()
		<-requested
		cancel()

		require.ErrorIs(t, <-done, context.Canceled)
	})
}

func youngAquaPage() []aquaRelease {
	young := time.Now().Add(time.Hour).Format(time.RFC3339)
	return slices.Repeat([]aquaRelease{{TagName: "v2.0.0", PublishedAt: young}}, aquaPageSize)
}

func stubAquaHandler(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	original := aquaURL
	aquaURL = server.URL
	t.Cleanup(func() { aquaURL = original })
}
