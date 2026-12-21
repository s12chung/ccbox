package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

func TestPrintImageStatuses(t *testing.T) {
	statuses := []docker.ImageStatus{
		{ID: "abc", Tags: []string{"ccbox:latest"}},
		{ID: "def"},
		{ID: "ghi", SkipReason: "in use"},
	}
	for _, tt := range []struct {
		name     string
		action   string
		statuses []docker.ImageStatus
	}{
		{"Ls", "", statuses},
		{"Clean", "deleted", statuses[:2]},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			restore := log.SwapInfoWriter(&out)
			defer restore()

			require.NoError(t, printImageStatuses(tt.action, tt.statuses))
			assert.Equal(t, golden(t, "TestPrintImageStatuses_"+tt.name+".txt"), out.String())
		})
	}
}
