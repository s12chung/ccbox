package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTarGz_Install(t *testing.T) {
	const content = "#!/bin/sh\necho mycli\n"

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	// The tar is responsible for marking the bin executable
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "mycli", Mode: 0o755, Size: int64(len(content))}))
	_, err := tw.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "resources", Typeflag: tar.TypeDir, Mode: 0o700}))
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "resources/config", Mode: 0o600, Size: 6}))
	_, err = tw.Write([]byte("config"))
	require.NoError(t, err)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "config-link", Typeflag: tar.TypeSymlink, Linkname: "resources/config"}))
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	d := NewTarGz("mycli")
	dir := t.TempDir()
	installErr := func() error {
		oldUmask := syscall.Umask(0o077)
		defer syscall.Umask(oldUmask)
		return d.Install(t.Context(), dir, bytes.NewReader(buf.Bytes()))
	}()
	require.NoError(t, installErr)

	binPath := filepath.Join(dir, "mycli")
	assert.Equal(t, []byte(content), readFile(t, binPath))
	assert.Equal(t, os.FileMode(0o755), stat(t, binPath).Mode().Perm())
	assert.Equal(t, os.FileMode(0o755), stat(t, filepath.Join(dir, "resources")).Mode().Perm())
	assert.Equal(t, os.FileMode(0o644), stat(t, filepath.Join(dir, "resources", "config")).Mode().Perm())
	link, err := os.Lstat(filepath.Join(dir, "config-link"))
	require.NoError(t, err)
	assert.NotZero(t, link.Mode()&os.ModeSymlink)

	t.Run("bad gzip", func(t *testing.T) {
		err := d.Install(t.Context(), t.TempDir(), bytes.NewReader([]byte("not a tar.gz")))
		assert.ErrorContains(t, err, "extract tar.gz")
	})
}

func TestNewTarGz(t *testing.T) {
	d := NewTarGz("mycli")
	assert.Equal(t, "mycli", d.RelBin())
}
