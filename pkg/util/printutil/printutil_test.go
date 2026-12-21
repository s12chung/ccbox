package printutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSection_Lines(t *testing.T) {
	assert.Equal(t, goldenLines(t, "TestSection_Lines_HeaderOnly.txt"), Section{Header: "alias:"}.lines())
	assert.Equal(t,
		goldenLines(t, "TestSection_Lines_Items.txt"),
		Section{Header: "alias:", Items: []string{"a.dev", "b.dev"}}.lines(),
	)
	assert.Equal(t,
		goldenLines(t, "TestSection_Lines_Nested.txt"),
		Section{Header: "field:", Items: []string{"a"}, Depth: 1}.lines(),
	)
}

func TestRender(t *testing.T) {
	assert.Nil(t, Render(nil))

	// top-level sections blank-line apart; nested ones hug the section above them
	assert.Equal(t, goldenLines(t, "TestRender.txt"), Render([]Section{
		{Header: "parent:", Items: []string{"a"}},
		{Header: "child:", Items: []string{"b"}, Depth: 1},
		{Header: "other:"},
	}))
}

func goldenLines(t *testing.T, name string) []string {
	t.Helper()
	return strings.Split(strings.TrimSuffix(golden(t, name), "\n"), "\n")
}

func golden(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name)) // #nosec G304 -- the test's own fixture
	require.NoError(t, err)
	return string(body)
}
