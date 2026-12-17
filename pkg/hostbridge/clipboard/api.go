package clipboard

import (
	"net/http"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

const healthzReady = "ccbox-clipboard-ready"

func (rs routes) healthz(w http.ResponseWriter, _ *http.Request) {
	_, err := w.Write([]byte(healthzReady))
	log.WarnErr("write clipboard health", err)
}

func (rs routes) getClipboard(w http.ResponseWriter, r *http.Request) {
	data, err := rs.reader.ReadPNG(r.Context())
	writeImageHeader(w, data != nil, err)
	if err == nil && data != nil {
		_, err = w.Write(data)
		log.WarnErr("write clipboard image", err)
	}
}

func (rs routes) headClipboard(w http.ResponseWriter, r *http.Request) {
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
