// Package pngutil validates PNGs before forwarding their original bytes.
package pngutil

import (
	"bytes"
	"errors"
	"image/png"
)

// Highly compressed PNGs can expand to gigabytes in memory.
const maxPixels = 1 << 25 // Up to 256 MiB at 16 bits per RGBA channel.

// Validate requires one complete PNG with no trailing data.
func Validate(data []byte) error {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid PNG header")
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return errors.New("PNG exceeds pixel limit")
	}

	r := bytes.NewReader(data)
	if _, err := png.Decode(r); err != nil || r.Len() != 0 {
		return errors.New("invalid PNG")
	}
	return nil
}
