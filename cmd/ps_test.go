package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

func TestPrintDevboxStatuses(t *testing.T) {
	tests := []struct {
		name     string
		statuses []docker.DevboxStatus
	}{
		{
			name:     "None",
			statuses: nil,
		},
		{
			name: "Rows",
			statuses: []docker.DevboxStatus{
				{Name: "ccbox-proj", State: "running", Execs: 2, Foreground: true},
				{Name: "ccbox-proj-plain", State: "exited"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			restore := log.SwapInfoWriter(&out)
			defer restore()

			require.NoError(t, printDevboxStatuses(tt.statuses))
			assert.Equal(t, golden(t, "TestPrintDevboxStatuses_"+tt.name+".txt"), out.String())
		})
	}
}
