package printutil

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// Table buffers rows until their column widths are known.
type Table struct {
	out  strings.Builder
	rows *tabwriter.Writer
	err  error
}

// NewTable starts a table with the given column headings.
func NewTable(header ...any) *Table {
	w := &Table{}
	w.rows = tabwriter.NewWriter(&w.out, 0, 4, 2, ' ', 0)
	w.Row(header...)
	return w
}

// Row appends a row using the default formatting for each value.
func (w *Table) Row(cells ...any) {
	if w.err != nil {
		return
	}
	sprintCells := make([]string, len(cells))
	for i, column := range cells {
		sprintCells[i] = fmt.Sprint(column)
	}
	_, w.err = fmt.Fprintln(w.rows, strings.Join(sprintCells, "\t"))
}

// Print logs the aligned table or returns the first write error.
func (w *Table) Print() error {
	if w.err != nil {
		return w.err
	}
	if err := w.rows.Flush(); err != nil {
		return err
	}
	for line := range strings.Lines(w.out.String()) {
		log.Info(strings.TrimRight(line, " \n"))
	}
	return nil
}
