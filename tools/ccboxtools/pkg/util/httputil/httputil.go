// Package httputil provides small HTTP request and response helpers.
package httputil

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
)

// IsSuccess reports whether statusCode is in the HTTP 2xx range
func IsSuccess(statusCode int) bool {
	return statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices
}

// RoundTrip writes req and reads its response over rw. The caller closes the body
func RoundTrip(rw io.ReadWriter, req *http.Request) (*http.Response, error) {
	if err := req.Write(rw); err != nil {
		return nil, err
	}
	return http.ReadResponse(bufio.NewReader(rw), req)
}

// StatusError is a non-200 HTTP response with its headers preserved
type StatusError struct {
	URL        string
	Status     string
	StatusCode int
	Header     http.Header
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s: %s", e.URL, e.Status) }

// GetOK GETs the url through the client — nil is the default — failing on
// non-200; the caller closes the body
func GetOK(ctx context.Context, client *http.Client, url string, headers http.Header) (*http.Response, error) {
	return RequestOK(ctx, client, http.MethodGet, url, headers, nil)
}

// RequestOK fails on non-200. The caller closes the response body.
func RequestOK(ctx context.Context, client *http.Client, method, url string, headers http.Header, body io.Reader) (*http.Response, error) {
	resp, err := request(ctx, client, method, url, headers, body)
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

func request(ctx context.Context, client *http.Client, method, url string, headers http.Header, body io.Reader) (*http.Response, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	return client.Do(req)
}

// Body GETs the url through the client — nil is the default — and reads its body
func Body(ctx context.Context, client *http.Client, url string, headers http.Header) ([]byte, error) {
	return BodyLimit(ctx, client, url, headers, math.MaxInt)
}

// BodyLimit returns the response body unless it exceeds limit
func BodyLimit(ctx context.Context, client *http.Client, url string, headers http.Header, limit int) ([]byte, error) {
	resp, err := GetOK(ctx, client, url, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // failing is ok
	body, err := ReadBodyLimit(resp.Body, limit)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return body, nil
}

// ReadBodyLimit reads at most limit+1 bytes and returns an error if the body exceeds limit
func ReadBodyLimit(r io.Reader, limit int) ([]byte, error) {
	if limit == math.MaxInt { // No byte slice can exceed this, and limit+1 would overflow.
		return io.ReadAll(r)
	}
	body, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, fmt.Errorf("response body exceeds %d-byte limit", limit)
	}
	return body, nil
}
