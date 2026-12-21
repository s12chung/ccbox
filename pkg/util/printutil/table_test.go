package printutil

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

func TestTable_Print(t *testing.T) {
	for _, tt := range []struct {
		name string
		rows [][]any
	}{
		{"HeaderOnly", nil},
		{"Rows", [][]any{
			{"api", 3, true},
			{"worker", 1200, ""},
			{"db", "", false},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			table := NewTable("NAME", "JOBS", "READY")
			for _, row := range tt.rows {
				table.Row(row...)
			}

			var out bytes.Buffer
			restore := log.SwapInfoWriter(&out)
			defer restore()

			require.NoError(t, table.Print())
			assert.Equal(t, golden(t, "TestTable_Print_"+tt.name+".txt"), out.String())
		})
	}
}

func TestTable_Print_Error(t *testing.T) {
	for _, tt := range []struct {
		name string
		row  []any
	}{
		{"Row", []any{"api"}}, // tabwriter immediately flushes lines without tabs
		{"Flush", []any{"api", 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reader, writer := io.Pipe()
			require.NoError(t, reader.Close())
			defer func() { assert.NoError(t, writer.Close()) }()

			table := NewTable("NAME", "JOBS")
			table.rows.Init(writer, 0, 4, 2, ' ', 0)
			table.Row(tt.row...)
			require.ErrorIs(t, table.Print(), io.ErrClosedPipe)
		})
	}
}
