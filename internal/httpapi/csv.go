package httpapi

import (
	"encoding/csv"
	"net/http"
)

// writeCSV writes a download through encoding/csv.
//
// Quoting a cell is the writer's job, not each caller's. Two hand-rolled
// writers quoted with Go's %q, which is not CSV: a quote in a description
// became \" and a comma split the row, so a spreadsheet opened the export with
// its columns shifted. One writer means one quoting rule.
func writeCSV(w http.ResponseWriter, filename string, header []string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		// The status is already written, so a failure here cannot become a
		// problem response. A partial download is visible in the browser.
		return
	}
	if err := cw.WriteAll(rows); err != nil {
		return
	}
	cw.Flush()
}
