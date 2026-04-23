package output

import (
	"fmt"
	"io"
	"strings"

	"github.com/caicancai/kubernetes-sql-engine/internal/k8s"
)

// WriteTable prints a result set as a left-aligned fixed-width table.
// The format matches `kubectl get` output so users can visually compare.
func WriteTable(w io.Writer, rs *k8s.ResultSet) error {
	if len(rs.Rows) == 0 {
		_, err := fmt.Fprintln(w, "No pods found.")
		return err
	}

	widths := make([]int, len(rs.Columns))
	for i, c := range rs.Columns {
		widths[i] = len(strings.ToUpper(c))
	}
	for _, row := range rs.Rows {
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	if _, err := fmt.Fprintln(w, formatRow(upperAll(rs.Columns), widths)); err != nil {
		return err
	}
	for _, row := range rs.Rows {
		if _, err := fmt.Fprintln(w, formatRow(row, widths)); err != nil {
			return err
		}
	}
	return nil
}

func formatRow(cells []string, widths []int) string {
	var b strings.Builder
	for i, cell := range cells {
		if i > 0 {
			b.WriteString("   ")
		}
		b.WriteString(cell)
		if i < len(cells)-1 {
			b.WriteString(strings.Repeat(" ", widths[i]-len(cell)))
		}
	}
	return b.String()
}

func upperAll(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = strings.ToUpper(c)
	}
	return out
}
