// Package httputil provides small HTTP request and response helpers.
package httputil

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
)

// IsSuccess reports whether statusCode is in the HTTP 2xx range.
func IsSuccess(statusCode int) bool {
	return statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices
}

// RoundTrip writes req and reads its response over rw. The caller closes the body.
func RoundTrip(rw io.ReadWriter, req *http.Request) (*http.Response, error) {
	if err := req.Write(rw); err != nil {
		return nil, err
	}
	return http.ReadResponse(bufio.NewReader(rw), req)
}

// Get is the client's GET — nil is the default — context-bound, sending headers
func Get(ctx context.Context, client *http.Client, url string, headers http.Header) (*http.Response, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	return client.Do(req)
}

// StatusError is a non-200 HTTP response with its headers preserved.
type StatusError struct {
	URL        string
	Status     string
	StatusCode int
	Header     http.Header
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s: %s", e.URL, e.Status) }

// GetOK GETs the url through the client — nil is the default — failing on
// non-200; the caller closes the body.
func GetOK(ctx context.Context, client *http.Client, url string, headers http.Header) (*http.Response, error) {
	resp, err := Get(ctx, client, url, headers)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close() //nolint:errcheck // failing is ok
		return nil, &StatusError{
			URL:        resp.Request.URL.String(),
			Status:     resp.Status,
			StatusCode: resp.StatusCode,
			Header:     resp.Header.Clone(),
		}
	}
	return resp, nil
}

// Body GETs the url through the client — nil is the default — and reads its body.
func Body(ctx context.Context, client *http.Client, url string, headers http.Header) ([]byte, error) {
	resp, err := GetOK(ctx, client, url, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // failing is ok
	return io.ReadAll(resp.Body)
}

// BodyLimit returns the response body unless it exceeds limit.
func BodyLimit(ctx context.Context, client *http.Client, url string, headers http.Header, limit int) ([]byte, error) {
	body, err := Body(ctx, client, url, headers)
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, fmt.Errorf("%s: response body exceeds %d-byte limit", url, limit)
	}
	return body, nil
}
