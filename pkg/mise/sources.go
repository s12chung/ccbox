package mise

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/s12chung/ccbox/pkg/kit/misekit"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
)

const (
	pypiPrefix  = "pypi:"
	pypiBaseURL = "https://pypi.org"

	aquaPrefix  = "aqua:"
	aquaBaseURL = "https://api.github.com"
)

// pypiURL and aquaURL are indirected so tests can point at a fixture server
var (
	pypiURL = pypiBaseURL
	aquaURL = aquaBaseURL
)

// init registers the release sources beside the versions service's default —
// each backend prefix its own index
func init() {
	misekit.RegisterSource(pypiPrefix, misekit.IndexSource(pypiIndex{}, nil))
	misekit.RegisterSource(aquaPrefix, misekit.IndexSource(aquaIndex{}, misekit.MinorPin))
}

// pypiIndex is PyPI's JSON index as the pypi: tools' source — a nil pin rule
// keeps the full release, pip's == matching an exact version
type pypiIndex struct{}

func (pypiIndex) Label() string { return "pypi" }

func (pypiIndex) Paginator() misekit.Paginator { return nil }

// ListURL is the package's index path
func (pypiIndex) ListURL(tool string) string {
	return pypiURL + "/pypi/" + strings.TrimPrefix(tool, pypiPrefix) + "/json"
}

// BodyToEntries lists the index's releases, the yanked ones dropping
func (pypiIndex) BodyToEntries(body []byte) ([]misekit.VersionEntry, error) {
	var decoded pypiReleases
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	entries := make([]misekit.VersionEntry, 0, len(decoded.Releases))
	for version, files := range decoded.Releases {
		if len(files) == 0 { // yanked — nothing to install
			continue
		}
		entries = append(entries, misekit.Entry(version, files[0].UploadTime))
	}
	return entries, nil
}

// pypiReleases is a package's PyPI JSON index
type pypiReleases struct {
	Releases map[string][]pypiFile `json:"releases"`
}

// pypiFile is one release artifact
type pypiFile struct {
	UploadTime string `json:"upload_time_iso_8601"`
}

type aquaIndex struct{}

func (aquaIndex) Label() string { return "aqua" }

// ListURL is the repo's releases path
func (aquaIndex) ListURL(tool string) string {
	return aquaURL + "/repos/" + strings.TrimPrefix(tool, aquaPrefix) + "/releases"
}

// BodyToEntries lists the repo's releases, tags reading as versions
func (aquaIndex) BodyToEntries(body []byte) ([]misekit.VersionEntry, error) {
	var decoded []aquaRelease
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	entries := make([]misekit.VersionEntry, 0, len(decoded))
	for _, release := range decoded {
		entry := misekit.Entry(strings.TrimPrefix(release.TagName, "v"), release.PublishedAt)
		if release.PreRelease {
			entry.PreRelease = &release.PreRelease
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

const (
	aquaPageSize = 100
	aquaMaxPages = 3
)

type aquaPaginator struct{}

func (aquaIndex) Paginator() misekit.Paginator { return aquaPaginator{} }

func (aquaPaginator) PageURL(listURL string, page int) string {
	return fmt.Sprintf("%s?per_page=%d&page=%d", listURL, aquaPageSize, page)
}

func (aquaPaginator) NextPage(entries []misekit.VersionEntry, page int) (bool, error) {
	if misekit.HasInstallable(entries) || len(entries) < aquaPageSize {
		return false, nil
	}
	if page == aquaMaxPages {
		return false, fmt.Errorf("GitHub releases pagination exhausted after %d pages (%d entries)", aquaMaxPages, aquaMaxPages*aquaPageSize)
	}
	return true, nil
}

func (aquaIndex) FetchError(err error) error {
	var statusErr *httputil.StatusError
	if !errors.As(err, &statusErr) {
		return err
	}

	if statusErr.StatusCode == http.StatusForbidden && statusErr.Header.Get("X-Ratelimit-Remaining") == "0" {
		reset, parseErr := strconv.ParseInt(statusErr.Header.Get("X-Ratelimit-Reset"), 10, 64)
		if parseErr == nil {
			return fmt.Errorf("%w: GitHub rate limit exhausted until %s", err, time.Unix(reset, 0).UTC().Format(time.RFC3339))
		}
	}
	if statusErr.StatusCode == http.StatusTooManyRequests {
		if retryAfter := statusErr.Header.Get("Retry-After"); retryAfter != "" {
			return fmt.Errorf("%w: GitHub rate limited; retry after %s", err, retryAfter)
		}
	}
	return err
}

// aquaRelease is one repo release
type aquaRelease struct {
	TagName     string `json:"tag_name"`
	PreRelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
}
