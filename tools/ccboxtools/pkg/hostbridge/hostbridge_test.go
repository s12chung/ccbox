package hostbridge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParser_Run(t *testing.T) {
	var stdout bytes.Buffer
	parse := Parser(func(args []string) (Command, error) {
		if len(args) == 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return echoCmd(args[0]), nil
	})
	require.ErrorIs(t, parse.Run(t.Context(), nil, &stdout), io.ErrUnexpectedEOF)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, parse.Run(ctx, []string{"partial"}, &stdout), context.Canceled)

	require.NoError(t, parse.Run(t.Context(), []string{"output"}, &stdout))
	assert.Equal(t, "output", stdout.String())

	reader, broken := io.Pipe()
	require.NoError(t, reader.Close())
	require.NoError(t, parse.Run(t.Context(), []string{""}, broken))
	require.ErrorIs(t, parse.Run(t.Context(), []string{"output"}, broken), io.ErrClosedPipe)
}

type echoCmd string

func (c echoCmd) Run(ctx context.Context) ([]byte, error) { return []byte(c), ctx.Err() }

func TestClient_Request_Post(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/fixture/submit", r.URL.Path)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "Bearer "+string(body), r.Header.Get("Authorization"))
	}))
	defer s.Close()

	client := fixtureClient(t, s.URL)
	path := client.Mount + "/fixture/token"
	for _, token := range []string{"first", "second"} {
		require.NoError(t, os.WriteFile(path, []byte(token), 0o600))
		_, err := client.Request(t.Context(), http.MethodPost, "/submit", strings.NewReader(token), nil)
		require.NoError(t, err)
	}
}

func TestClient_Request_RejectsRedirect(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/fixture/probe", r.URL.Path)
		http.Redirect(w, r, "/redirect", http.StatusFound)
	}))
	defer s.Close()

	client := fixtureClient(t, s.URL)
	_, err := client.Request(t.Context(), http.MethodGet, "/probe", nil, nil)
	require.ErrorContains(t, err, "302")
}

func TestClient_Request_MissingToken(t *testing.T) {
	client := fixtureClient(t, "")
	client.Capability = "missing"
	got, err := client.Request(t.Context(), http.MethodGet, "/fixture", nil, nil)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Nil(t, got)
}

func TestClient_Request_Timeout(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer s.Close()

	client := fixtureClient(t, s.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	got, err := client.Request(ctx, http.MethodHead, "/probe", nil, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Nil(t, got)
}

func TestClient_Request_Unavailable(t *testing.T) {
	s := httptest.NewServer(nil)
	s.Close()

	client := fixtureClient(t, s.URL)
	got, err := client.Request(t.Context(), http.MethodGet, "/probe", nil, nil)
	require.Error(t, err)
	assert.Nil(t, got)
}

func fixtureClient(t *testing.T, url string) *Client {
	t.Helper()
	client := &Client{Capability: "fixture", BaseURL: url, Mount: t.TempDir()}
	require.NoError(t, os.Mkdir(client.Mount+"/fixture", 0o700))
	require.NoError(t, os.WriteFile(client.Mount+"/fixture/token", []byte("fixture"), 0o600))
	return client
}
