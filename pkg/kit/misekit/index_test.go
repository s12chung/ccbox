package misekit

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIndexSource(t *testing.T) {
	t.Run("the label, list url and pin rule bind", func(t *testing.T) {
		stubVersions(t, map[string]string{"/releases.json": `{"releases":{"1.2.3":{"at":"2026-01-01T00:00:00Z"}}}`})
		src := IndexSource(stubIndex{}, MinorPin)

		assert.Equal(t, "stub", src.Name())

		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		entries, err := src.List(t.Context(), "wheel")
		require.NoError(t, err)
		assert.Equal(t, []VersionEntry{{Version: "1.2.3", CreatedAt: &at}}, entries)

		assert.Equal(t, "1.2", src.Pin("1.2.3"))
	})

	t.Run("a decode error carries the list url", func(t *testing.T) {
		stubVersions(t, map[string]string{"/releases.json": `{"releases":`})
		src := IndexSource(stubIndex{}, nil)

		_, err := src.List(t.Context(), "wheel")

		require.ErrorContains(t, err, "/releases.json")
	})

	t.Run("a fetch error passes through", func(t *testing.T) {
		stubVersions(t, nil)
		src := IndexSource(stubIndex{}, nil)

		_, err := src.List(t.Context(), "wheel")

		require.ErrorContains(t, err, "404 Not Found")
	})

	t.Run("fetch errors include index context", func(t *testing.T) {
		stubVersions(t, nil)
		src := IndexSource(enrichingStubIndex{}, nil)

		_, err := src.List(t.Context(), "wheel")

		require.ErrorContains(t, err, "enriched: "+VersionsURL+"/releases.json: 404 Not Found")
	})

	t.Run("a nil pin rule keeps the full release", func(t *testing.T) {
		src := IndexSource(stubIndex{}, nil)

		assert.Equal(t, "1.2.3", src.Pin("1.2.3"))
	})
}

func TestIndexSource_Paginates(t *testing.T) {
	t.Run("pages retain listing order", func(t *testing.T) {
		stubPages(t, map[int]string{
			1: `{"releases":{"2.0.0":{}}}`,
			2: `{"releases":{"1.0.0":{}}}`,
		})

		entries, err := IndexSource(pagedStubIndex{forceRequestPages: 2}, nil).List(t.Context(), "wheel")

		require.NoError(t, err)
		assert.Equal(t, []VersionEntry{Entry("2.0.0", ""), Entry("1.0.0", "")}, entries)
	})

	t.Run("a failed page returns no partial listing", func(t *testing.T) {
		stubPages(t, map[int]string{1: `{"releases":{"2.0.0":{}}}`})

		entries, err := IndexSource(pagedStubIndex{forceRequestPages: 2}, nil).List(t.Context(), "wheel")

		require.ErrorContains(t, err, "404 Not Found")
		assert.Nil(t, entries)
	})

	t.Run("a pagination failure is returned", func(t *testing.T) {
		stubPages(t, map[int]string{1: `{"releases":{"2.0.0":{}}}`})

		_, err := IndexSource(pagedStubIndex{forceRequestPages: 2, nextErr: errors.New("pagination exhausted")}, nil).List(t.Context(), "wheel")

		require.ErrorContains(t, err, "pagination exhausted")
	})
}

// stubIndex is an IndexSource test's index — its body one dated release
type stubIndex struct{}

func (stubIndex) Label() string { return "stub" }

func (stubIndex) Paginator() Paginator { return nil }

func (stubIndex) ListURL(string) string { return VersionsURL + "/releases.json" }

func (stubIndex) BodyToEntries(body []byte) ([]VersionEntry, error) {
	var decoded struct {
		Releases map[string]struct {
			At string `json:"at"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	entries := make([]VersionEntry, 0, len(decoded.Releases))
	for version, release := range decoded.Releases {
		entries = append(entries, Entry(version, release.At))
	}
	return entries, nil
}

type enrichingStubIndex struct{ stubIndex }

func (enrichingStubIndex) FetchError(err error) error { return fmt.Errorf("enriched: %w", err) }

type pagedStubIndex struct {
	stubIndex

	forceRequestPages int
	nextErr           error
}

func (i pagedStubIndex) Paginator() Paginator {
	return pagedStubPaginator{pages: i.forceRequestPages, err: i.nextErr}
}

type pagedStubPaginator struct {
	pages int
	err   error
}

func (pagedStubPaginator) PageURL(listURL string, page int) string {
	return fmt.Sprintf("%s?page=%d", listURL, page)
}

func (p pagedStubPaginator) NextPage(_ []VersionEntry, page int) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	return page < p.pages, nil
}

func stubPages(t *testing.T, pages map[int]string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if !assert.NoError(t, err) {
			return
		}
		body, ok := pages[page]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	VersionsURL = server.URL
	t.Cleanup(func() { VersionsURL = VersionsBaseURL })
}

func TestEntry(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	assert.Equal(t, &at, Entry("1.14.0", at.Format(time.RFC3339)).CreatedAt)
	assert.Nil(t, Entry("1.14.0", "not-a-time").CreatedAt, "an unreadable time reads undated")
}
