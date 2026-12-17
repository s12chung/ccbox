// Package clipboard serves on-demand host clipboard images to devboxes.
package clipboard

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// A reader reports an empty or non-image clipboard as false or nil, without an error.
type reader interface {
	// HasImage checks the advertised formats without fetching image bytes.
	HasImage(ctx context.Context) (bool, error)
	// ReadPNG can return nil even after HasImage succeeds — the clipboard may have changed.
	ReadPNG(ctx context.Context) ([]byte, error)
}

// Routes serves clipboard probes and reads.
type Routes struct{ reader reader }

// NewRoutes uses the host's native clipboard tools.
func NewRoutes() Routes { return Routes{reader: toolReader{toolForOS()}} }

// SetRoutes registers the clipboard endpoints.
func (rs Routes) SetRoutes(r chi.Router) {
	r.Get("/clipboard", rs.getClipboard)
	r.Head("/clipboard", rs.headClipboard)
}

func (rs Routes) getClipboard(w http.ResponseWriter, r *http.Request) {
	data, err := rs.reader.ReadPNG(r.Context())
	writeImageHeader(w, data != nil, err)
	if err == nil && data != nil {
		_, err = w.Write(data)
		log.WarnErr("write clipboard image", err)
	}
}

func (rs Routes) headClipboard(w http.ResponseWriter, r *http.Request) {
	ok, err := rs.reader.HasImage(r.Context())
	writeImageHeader(w, ok, err)
}

func writeImageHeader(w http.ResponseWriter, hasImage bool, err error) {
	switch {
	case err != nil:
		w.WriteHeader(http.StatusInternalServerError)
	case !hasImage:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
	}
}
