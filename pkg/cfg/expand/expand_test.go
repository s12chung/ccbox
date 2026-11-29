package expand

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlice(t *testing.T) {
	expansions := map[string][]string{"ccbox-defaults": {".idea", ".vscode"}}

	testcases := []struct {
		name    string
		entries []string
		want    []string
	}{
		{
			name:    "keyed entries expand in place, the rest keep as-is",
			entries: []string{"dist", "ccbox-defaults", "example.com"},
			want:    []string{"dist", ".idea", ".vscode", "example.com"},
		},
		{
			name:    "repeats drop, keeping the first occurrence's order",
			entries: []string{"ccbox-defaults", ".idea", "dist", "ccbox-defaults", ".idea"},
			want:    []string{".idea", ".vscode", "dist"},
		},
		{
			name:    "repeated entries drop",
			entries: []string{"dist", "dist"},
			want:    []string{"dist"},
		},
		{
			name:    "no entries expand to nil",
			entries: []string{},
			want:    nil,
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Slice(tc.entries, expansions))
		})
	}
}
