package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

func TestPrintVolumeStatuses(t *testing.T) {
	statuses := []docker.VolumeStatus{
		{Name: "cache", Size: 1500000},
		{Name: "empty", Size: 0},
		{Name: "other", Size: -1},
	}
	for _, tt := range []struct {
		name   string
		header string
	}{
		{"Ls", "NAME"},
		{"Clean", "DELETED VOLUME"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			restore := log.SwapInfoWriter(&out)
			defer restore()

			require.NoError(t, printVolumeStatuses(tt.header, statuses))
			assert.Equal(t, golden(t, "TestPrintVolumeStatuses_"+tt.name+".txt"), out.String())
		})
	}
}
