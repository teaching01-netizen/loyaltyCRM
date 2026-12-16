package httpapi

import (
	"encoding/csv"
	"net/http"
	"strings"
)

// writeCSV writes a download through encoding/csv.
//
// Quoting a cell is the writer's job, not each caller's. Two hand-rolled
// writers quoted with Go's %q, which is not CSV: a quote in a description
// became \" and a comma split the row, so a spreadsheet opened the export with
// its columns shifted. One writer means one quoting rule.
func writeCSV(w http.ResponseWriter, filename string, header []string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	if err := cw.Write(neutralizeRow(header)); err != nil {
		// The status is already written, so a failure here cannot become a
		// problem response. A partial download is visible in the browser.
		return
	}
	if err := cw.WriteAll(neutralizeRows(rows)); err != nil {
		return
	}
	cw.Flush()
}

func neutralizeRows(rows [][]string) [][]string {
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = neutralizeRow(row)
	}
	return out
}

func neutralizeRow(row []string) []string {
	out := make([]string, len(row))
	for i, cell := range row {
		out[i] = neutralizeCell(cell)
	}
	return out
}

// neutralizeCell defuses spreadsheet formula injection (SEC-007, OWASP
// cheatsheet): a cell whose first character -- after optional spaces, tabs
// or carriage returns, which spreadsheets trim before evaluating -- starts
// a formula (=, +, -, @, |, %) is escaped with a leading single quote, which
// spreadsheets display as text marker and never evaluate. A leading + or -
// that is a plain number (a negative points adjustment, say) is legitimate
// data and passes through untouched.
func neutralizeCell(cell string) string {
	trimmed := strings.TrimLeft(cell, " \t\r")
	if trimmed == "" {
		return cell
	}
	switch trimmed[0] {
	case '=', '@', '|', '%':
		return "'" + cell
	case '+', '-':
		if !isPlainNumber(trimmed) {
			return "'" + cell
		}
	}
	return cell
}

// isPlainNumber reports whether s is an optionally signed decimal literal:
// digits with at most one fraction part, nothing else.
func isPlainNumber(s string) bool {
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	seenDigit, seenDot := false, false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			seenDigit = true
		case r == '.' && !seenDot:
			seenDot = true
		default:
			return false
		}
	}
	return seenDigit
}
