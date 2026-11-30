package misekit

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
)

var indexClient = &http.Client{Timeout: 30 * time.Second}

// Index is a release index served over HTTP — its impl decodes its own body,
// the fetch and Source binding staying here
type Index interface {
	// Label is the source's label — its errors' prefix
	Label() string
	ListURL(tool string) string
	BodyToEntries(body []byte) ([]VersionEntry, error)
	Paginator() Paginator
}

// Paginator defines an index's paginated listing.
type Paginator interface {
	PageURL(listURL string, page int) string
	NextPage(entries []VersionEntry, page int) (bool, error)
}

// FetchErrorHandler adds index-specific context to HTTP errors.
type FetchErrorHandler interface {
	FetchError(err error) error
}

// IndexSource binds an index as a Source — a nil pin rule keeps the full
// release
func IndexSource(index Index, pinRule func(version string) string) Source {
	return indexSource{index, pinRule}
}

// indexSource is an Index as its Source: the one place a list is fetched
type indexSource struct {
	index   Index
	pinRule func(version string) string
}

func (s indexSource) Name() string { return s.index.Label() }

const indexBodyLimit = 32 << 20

func (s indexSource) List(ctx context.Context, tool string) ([]VersionEntry, error) {
	paginator := s.index.Paginator()
	if paginator == nil {
		return s.listPage(ctx, s.index.ListURL(tool))
	}

	var entries []VersionEntry
	for page := 1; ; page++ {
		pageEntries, err := s.listPage(ctx, paginator.PageURL(s.index.ListURL(tool), page))
		if err != nil {
			return nil, err
		}
		entries = append(entries, pageEntries...)

		hasNext, err := paginator.NextPage(pageEntries, page)
		if err != nil {
			return nil, err
		}
		if !hasNext {
			return entries, nil
		}
	}
}

func (s indexSource) listPage(ctx context.Context, url string) ([]VersionEntry, error) {
	body, err := httputil.BodyLimit(ctx, indexClient, url, nil, indexBodyLimit)
	if err != nil {
		if handler, ok := s.index.(FetchErrorHandler); ok {
			return nil, handler.FetchError(err)
		}
		return nil, err
	}
	entries, err := s.index.BodyToEntries(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return entries, nil
}

// Pin truncates a release to the pin the config writes
func (s indexSource) Pin(version string) string {
	if s.pinRule == nil {
		return version
	}
	return s.pinRule(version)
}

// Entry is a release entry off its RFC3339 timestamp — an unreadable time reads undated
func Entry(version, at string) VersionEntry {
	entry := VersionEntry{Version: version}
	if createdAt, err := time.Parse(time.RFC3339, at); err == nil {
		entry.CreatedAt = &createdAt
	}
	return entry
}
