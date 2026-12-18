package xdgopen

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge"
)

func TestParse(t *testing.T) {
	for _, raw := range []string{
		"http://example.org",
		"HtTpS://example.org/a%20b?q=x#frag",
		"HTTP:bad",
		"https://",
		"http://user@host",
		"file:/tmp/a",
		"FILE:///tmp/a",
		"mailto:a@example.org",
		"https+v2.0-test:foo",
	} {
		command, err := Parse([]string{raw})
		require.NoError(t, err)
		assert.Equal(t, openURICmd(raw), command)
	}
	for _, args := range [][]string{
		nil,
		{""},
		{"https://host", "extra"},
		{"file:///tmp/a"},
		{"a b"},
		{"dir/"},
		{"./https:local"},
		{"http"},
		{"1abc:local"},
		{"a_b:local"},
		{"--help"},
		{"--", "a b"},
	} {
		command, err := Parse(args)
		require.NoError(t, err)
		assert.Equal(t, nativeCmd{Bin: "/usr/bin/xdg-open", Args: args}, command)
	}
}

func TestOpenURICmd_Run(t *testing.T) {
	const raw = "HtTpS://example.org/a%2Fb?q=x&y=2#frag"
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/uri-handling", r.RequestURI)
		assert.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, raw, string(body))
	}))
	defer s.Close()

	old := client
	t.Cleanup(func() { client = old })
	client = &hostbridge.Client{Capability: old.Capability, BaseURL: s.URL, Mount: t.TempDir()}
	require.NoError(t, os.Mkdir(client.Mount+"/uri-handling", 0o700))
	require.NoError(t, os.WriteFile(client.Mount+"/uri-handling/token", []byte("fixture"), 0o600))

	got, err := openURICmd(raw).Run(t.Context())
	require.NoError(t, err)
	assert.Nil(t, got)
}
