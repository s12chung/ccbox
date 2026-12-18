// Package urihandling delegates non-file URIs to the host's registered handlers.
package urihandling

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/s12chung/firm"

	"github.com/s12chung/ccbox/pkg/kit/firmrule"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
)

// Routes serves URI requests through the host launcher.
type Routes struct {
	open func(context.Context, string) error
}

// NewRoutes uses the host's default opener.
func NewRoutes() Routes { return Routes{open: defaultOpener.open} }

// SetRoutes registers the URI endpoint.
func (rs Routes) SetRoutes(r chi.Router) {
	r.Post("/", rs.openURI)
}

var uriValidator = firm.Value[string](firmrule.NonFileURI)

const maxURIBytes = 8 << 10

func (rs Routes) openURI(w http.ResponseWriter, r *http.Request) {
	body, err := httputil.ReadBodyLimit(r.Body, maxURIBytes)
	uri := string(body)
	switch {
	case err != nil || uriValidator.Validate(uri).ToNil() != nil:
		w.WriteHeader(http.StatusBadRequest)
	case rs.open(r.Context(), uri) != nil:
		w.WriteHeader(http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusOK)
	}
}
