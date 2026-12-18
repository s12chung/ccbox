package httputil

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsSuccess(t *testing.T) {
	tests := []struct {
		statusCode int
		want       bool
	}{
		{http.StatusContinue, false},
		{http.StatusOK, true},
		{http.StatusNoContent, true},
		{http.StatusMultipleChoices - 1, true},
		{http.StatusMultipleChoices, false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, IsSuccess(tt.statusCode))
	}
}

func TestRoundTrip(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://example.test/path", nil)
	require.NoError(t, err)
	buffer := bytes.Buffer{}

	resp, err := RoundTrip(splitReadWriter{Reader: strings.NewReader("HTTP/1.1 204 No Content\r\n\r\n"), Writer: &buffer}, req)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, resp.Body.Close()) })

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Contains(t, buffer.String(), "GET /path HTTP/1.1")
}

func TestRoundTrip_WriteError(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://example.test", nil)
	require.NoError(t, err)

	wantErr := errors.New("write")
	_, err = RoundTrip( //nolint:bodyclose // error path returns no response
		splitReadWriter{Reader: strings.NewReader(""), Writer: errorReadWriter{wantErr}},
		req,
	)
	require.ErrorIs(t, err, wantErr)
}

func TestRoundTrip_ReadError(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://example.test", nil)
	require.NoError(t, err)

	wantErr := errors.New("read")
	_, err = RoundTrip(splitReadWriter{Reader: errorReadWriter{wantErr}, Writer: io.Discard}, req) //nolint:bodyclose // error path returns no response
	require.ErrorIs(t, err, wantErr)
}

func TestGetOK(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("1.0.5"))
		}))
		defer srv.Close()

		resp, err := GetOK(t.Context(), nil, srv.URL, nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, resp.Body.Close()) })

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "1.0.5", string(body))
	})

	for _, status := range []int{http.StatusNoContent, http.StatusPartialContent, http.StatusNotFound} {
		t.Run("non-200/"+http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer srv.Close()

			_, err := GetOK(t.Context(), nil, srv.URL, nil) //nolint:bodyclose // the error path closes it
			var statusErr *StatusError
			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, status, statusErr.StatusCode)
		})
	}

	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
		srv.Close()

		_, err := GetOK(t.Context(), nil, srv.URL, nil) //nolint:bodyclose // the error path closes it
		assert.Error(t, err)
	})

	t.Run("headers go out with the request", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("ok"))
		}))
		defer srv.Close()

		headers := http.Header{"Authorization": []string{"Bearer stub"}}
		resp, err := GetOK(t.Context(), nil, srv.URL, headers)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, resp.Body.Close()) })
	})
}

func TestRequestOK_Head(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodHead, r.Method)
		assert.Equal(t, "image/png", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "image/png")
	}))
	defer srv.Close()

	headers := http.Header{"Accept": {"image/png"}}
	resp, err := RequestOK(t.Context(), srv.Client(), http.MethodHead, srv.URL, headers, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, resp.Body.Close()) })
	assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
}

func TestRequestOK_PostBody(t *testing.T) {
	const payload = "a+b%20c\n"
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, payload, string(body))
	}))
	defer srv.Close()

	resp, err := RequestOK(t.Context(), srv.Client(), http.MethodPost, srv.URL, nil, strings.NewReader(payload))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
}

func TestBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("1.0.5"))
	}))
	defer srv.Close()

	body, err := Body(t.Context(), nil, srv.URL, nil)
	require.NoError(t, err)
	assert.Equal(t, "1.0.5", string(body))

	_, err = Body(t.Context(), nil, srv.URL+"/missing", nil)
	assert.ErrorContains(t, err, "404 Not Found")
}

func TestBodyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, err := w.Write([]byte("12345"))
		assert.NoError(t, err)
	}))
	defer srv.Close()

	body, err := BodyLimit(t.Context(), nil, srv.URL, nil, 5)
	require.NoError(t, err)
	assert.Equal(t, "12345", string(body))

	_, err = BodyLimit(t.Context(), nil, srv.URL, nil, 4)
	require.ErrorContains(t, err, "4-byte limit")
	assert.Contains(t, err.Error(), srv.URL)

	_, err = BodyLimit(t.Context(), nil, srv.URL+"/missing", nil, 5)
	require.ErrorContains(t, err, "404 Not Found")
}

func TestBodyLimit_StopsBeforeEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("12345"))
		assert.NoError(t, err)
		assert.NoError(t, http.NewResponseController(w).Flush())
		<-r.Context().Done() // A chunked stream need not ever finish.
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	body, err := BodyLimit(ctx, nil, srv.URL, nil, 4)
	require.ErrorContains(t, err, "4-byte limit")
	assert.Contains(t, err.Error(), srv.URL)
	assert.Nil(t, body)
}

func TestBodyLimit_Truncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "5")
		_, err := w.Write([]byte("123"))
		assert.NoError(t, err)
	}))
	defer srv.Close()

	body, err := BodyLimit(t.Context(), nil, srv.URL, nil, 5)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Contains(t, err.Error(), srv.URL)
	assert.Nil(t, body)
}

func TestReadBodyLimit(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		limit       int
	}{
		{"empty", "", 0},
		{"below limit", "abc", 4},
		{"exact fit", "abc", 3},
		{"unlimited", "abc", math.MaxInt},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, err := ReadBodyLimit(strings.NewReader(tt.input), tt.limit)
			require.NoError(t, err)
			assert.Equal(t, tt.input, string(body))
		})
	}
}

func TestReadBodyLimit_Oversized(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		limit       int
	}{
		{"zero limit", "abc", 0},
		{"one byte over", "abcd", 3},
		{"unread remainder", "abcdef", 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := strings.NewReader(tt.input)
			body, err := ReadBodyLimit(r, tt.limit)
			require.ErrorContains(t, err, "byte limit")
			assert.Nil(t, body)
			assert.Equal(t, tt.limit+1, len(tt.input)-r.Len())
		})
	}
}

func TestReadBodyLimit_ReadError(t *testing.T) {
	wantErr := errors.New("read")
	r := io.MultiReader(strings.NewReader("abc"), errorReadWriter{wantErr})
	body, err := ReadBodyLimit(r, 3)
	require.ErrorIs(t, err, wantErr)
	assert.Nil(t, body)
}

type splitReadWriter struct {
	io.Reader
	io.Writer
}

type errorReadWriter struct{ err error }

func (rw errorReadWriter) Read([]byte) (int, error)  { return 0, rw.err }
func (rw errorReadWriter) Write([]byte) (int, error) { return 0, rw.err }
