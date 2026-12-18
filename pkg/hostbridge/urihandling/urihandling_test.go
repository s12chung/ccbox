package urihandling

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
)

func TestRoutes_OpenURI(t *testing.T) {
	boundary := "app:" + strings.Repeat("a", 8192-len("app:"))
	for _, tc := range []struct {
		name, method, body string
		openErr            error
		status             int
		wantOpen           bool
	}{
		{"verbatim", "POST", "app:open this/%2F?q=1&b=2#frag", nil, 200, true},
		{"at limit", "POST", boundary, nil, 200, true},
		{"too large", "POST", boundary + "a", nil, 400, false},
		{"path", "POST", "/tmp/a", nil, 400, false},
		{"file", "POST", "FiLe:/tmp/a", nil, 400, false},
		{"multiple", "POST", "app:one\napp:two", nil, 400, false},
		{"wrong method", "GET", "app:open", nil, 405, false},
		{"launcher failure", "POST", "app:private", errors.New("failed to open app:private"), 500, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []string
			rs := Routes{open: func(_ context.Context, uri string) error {
				opened = append(opened, uri)
				return tc.openErr
			}}
			r := chi.NewRouter()
			rs.SetRoutes(r)

			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tc.method, "/", strings.NewReader(tc.body)))
			assert.Equal(t, tc.status, w.Code)
			assert.Empty(t, w.Body.Bytes())
			if tc.wantOpen {
				assert.Equal(t, []string{tc.body}, opened)
			} else {
				assert.Empty(t, opened)
			}
		})
	}
}
