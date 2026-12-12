package pngutil

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))))
	data := buf.Bytes()
	require.NoError(t, Validate(data))

	// Change only the IHDR width and checksum to avoid allocating a large image.
	oversized := bytes.Clone(data)
	binary.BigEndian.PutUint32(oversized[16:20], maxPixels+1)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))

	for _, tt := range []struct {
		name    string
		data    []byte
		wantErr string
	}{
		{"malformed", []byte("not an image"), "invalid PNG header"},
		{"oversized", oversized, "pixel limit"},
		{"truncated", data[:len(data)-1], "invalid PNG"},
		{"trailing", append(data, 0), "invalid PNG"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorContains(t, Validate(tt.data), tt.wantErr)
		})
	}
}
