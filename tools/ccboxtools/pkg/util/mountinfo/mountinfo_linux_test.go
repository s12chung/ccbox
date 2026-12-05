//go:build linux

package mountinfo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsReadOnly(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		path    string
		want    bool
		wantErr string
	}{
		{
			"exact file bind",
			"20 1 0:1 / / rw - ext4 /dev/root rw\n21 20 0:1 /allow.txt /usr/share/tinyproxy/allow.txt ro - ext4 /dev/root rw\n",
			"/usr/share/tinyproxy/allow.txt",
			true,
			"",
		},
		{
			"most specific mount",
			"20 1 0:1 / / ro - ext4 /dev/root ro\n21 20 0:1 /share /usr/share rw - ext4 /dev/root rw\n",
			"/usr/share/tinyproxy/allow.txt",
			false,
			"",
		},
		{
			"escaped mount point",
			"20 1 0:1 / / rw - ext4 /dev/root rw\n21 20 0:1 /allow /usr/share/tinyproxy\\040files ro - ext4 /dev/root rw\n",
			"/usr/share/tinyproxy files/allow.txt",
			true,
			"",
		},
		{"missing mount", "21 20 0:1 /other /other rw - ext4 /dev/root rw\n", "/usr/share/tinyproxy/allow.txt", false, "no mount covers"},
		{"malformed mount info", "malformed\n", "/usr/share/tinyproxy/allow.txt", false, "malformed line"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mountinfo")
			require.NoError(t, os.WriteFile(path, []byte(tt.body), 0o600))
			mountInfoPath = path
			t.Cleanup(func() { mountInfoPath = "/proc/self/mountinfo" })

			got, err := IsReadOnly(tt.path)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
