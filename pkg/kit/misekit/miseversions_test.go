package misekit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"text/template"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	VersionsURL = server.URL
	t.Cleanup(func() { VersionsURL = VersionsBaseURL })
}

// versionListTmpl renders a versions-service TOML list — every release dated
var versionListTmpl = template.Must(template.New("versionList").Funcs(template.FuncMap{
	"rfc3339": func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) },
}).Parse(`[versions]
{{ range $version, $at := . }}{{ printf "%q" $version }} = { created_at = {{ rfc3339 $at }} }
{{ end }}`))

// versionList renders a versions-service TOML list dating every release
func versionList(versions map[string]time.Time) string {
	return renderTmpl(versionListTmpl, versions)
}

func TestToolURL(t *testing.T) {
	assert.Equal(t, VersionsBaseURL+"/data/playwright.toml", toolURL("npm:playwright"))
	assert.Equal(t, VersionsBaseURL+"/data/ruff.toml", toolURL("aqua:astral-sh/ruff"))
	assert.Equal(t, VersionsBaseURL+"/data/go.toml", toolURL("go"))
}

func TestMinorPin(t *testing.T) {
	assert.Equal(t, "1.27", MinorPin("1.27.2"))
	assert.Equal(t, "26.12", MinorPin("26.12.0"))
	assert.Equal(t, "0.11", MinorPin("0.11.0"))
	assert.Equal(t, "3.13", MinorPin("3.13"))
	assert.Equal(t, "4", MinorPin("4"))
}

func TestVersionsSource_List(t *testing.T) {
	t.Run("a backend prefix and its owner path drop off the tool's name", func(t *testing.T) {
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		stubVersions(t, map[string]string{
			"/data/playwright.toml": versionList(map[string]time.Time{"1.64.1": at}),
			"/data/ruff.toml":       versionList(map[string]time.Time{"0.17.1": at}),
		})

		entries, err := versionsSource{}.List(t.Context(), "npm:playwright")
		require.NoError(t, err)
		assert.Equal(t, []VersionEntry{{Version: "1.64.1", CreatedAt: &at}}, entries)

		entries, err = versionsSource{}.List(t.Context(), "aqua:astral-sh/ruff")
		require.NoError(t, err)
		assert.Equal(t, []VersionEntry{{Version: "0.17.1", CreatedAt: &at}}, entries)
	})

	t.Run("an unlisted tool errors", func(t *testing.T) {
		stubVersions(t, nil)

		_, err := versionsSource{}.List(t.Context(), "bats")

		require.ErrorContains(t, err, "404 Not Found")
	})

	t.Run("a malformed list errors, carrying its url", func(t *testing.T) {
		stubVersions(t, map[string]string{"/data/bats.toml": `not [toml`})

		_, err := versionsSource{}.List(t.Context(), "bats")

		require.ErrorContains(t, err, "/data/bats.toml")
	})

	t.Run("the client timeout bounds a request", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			time.Sleep(200 * time.Millisecond)
		}))
		defer server.Close()
		VersionsURL = server.URL
		t.Cleanup(func() { VersionsURL = VersionsBaseURL })
		original := versionsClient
		versionsClient = &http.Client{Timeout: 20 * time.Millisecond}
		t.Cleanup(func() { versionsClient = original })

		started := time.Now()
		_, err := versionsSource{}.List(t.Context(), "bats")

		require.Error(t, err)
		assert.Less(t, time.Since(started), 150*time.Millisecond)
	})
}
