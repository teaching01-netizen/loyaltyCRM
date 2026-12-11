// Package xlsx reads and writes the first sheet of a spreadsheet, using only
// the standard library. School uploads are small and simple — a header row of
// text steps — so a full spreadsheet library would be weight the import path
// does not need. Reading handles shared strings, inline strings, and plain
// numbers, which covers files saved by Excel, LibreOffice, and Google Sheets.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const maxUncompressedBytes = 20 << 20 // 20 MiB across the whole workbook

// Shape caps for parseSheet. The uncompressed-size ceiling bounds bytes,
// not expansion: a tiny sheet XML can name a cell at column XFD (16383)
// and the row builder would happily allocate 16k empty strings -- or a
// million junk rows. School sheets are a header plus at most the
// importer's 5,000 data rows and a few dozen columns; these ceilings sit
// far above that and turn structural abuse into a read error.
const (
	maxSheetRows    = 20_000
	maxSheetColumns = 128
	maxSheetCells   = 1_000_000
)

// Read returns the first sheet as rows of cell text. Row 1 is the header.
// Trailing wholly-empty rows are dropped; missing cells are "".
func Read(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("xlsx: not a spreadsheet file: %w", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	var total uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		total += f.UncompressedSize64
		if total > maxUncompressedBytes {
			return nil, fmt.Errorf("xlsx: workbook is too large")
		}
		files[f.Name] = f
	}

	shared, err := readSharedStrings(files)
	if err != nil {
		return nil, err
	}
	sheetName, err := firstSheetPath(files)
	if err != nil {
		return nil, err
	}
	f, ok := files[sheetName]
	if !ok {
		return nil, fmt.Errorf("xlsx: first sheet %q is missing from the file", sheetName)
	}
	raw, err := readZipFile(f)
	if err != nil {
		return nil, err
	}
	rows, err := parseSheet(raw, shared)
	if err != nil {
		return nil, err
	}
	for len(rows) > 0 && isEmptyRow(rows[len(rows)-1]) {
		rows = rows[:len(rows)-1]
	}
	return rows, nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("xlsx: %w", err)
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxUncompressedBytes))
}

func isEmptyRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func readSharedStrings(files map[string]*zip.File) ([]string, error) {
	f, ok := files["xl/sharedStrings.xml"]
	if !ok {
		return nil, nil
	}
	raw, err := readZipFile(f)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Items []struct {
			Texts []string `xml:"t"`
		} `xml:"si"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("xlsx: shared strings: %w", err)
	}
	out := make([]string, len(doc.Items))
	for i, item := range doc.Items {
		out[i] = strings.Join(item.Texts, "")
	}
	return out, nil
}

func firstSheetPath(files map[string]*zip.File) (string, error) {
	wb, ok := files["xl/workbook.xml"]
	if !ok {
		return "xl/worksheets/sheet1.xml", nil
	}
	raw, err := readZipFile(wb)
	if err != nil {
		return "", err
	}
	var doc struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil || len(doc.Sheets) == 0 {
		return "xl/worksheets/sheet1.xml", nil
	}
	relsRaw, ok := files["xl/_rels/workbook.xml.rels"]
	if !ok {
		return "xl/worksheets/sheet1.xml", nil
	}
	relBytes, err := readZipFile(relsRaw)
	if err != nil {
		return "", err
	}
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(relBytes, &rels); err != nil {
		return "", fmt.Errorf("xlsx: workbook relations: %w", err)
	}
	want := doc.Sheets[0].RID
	for _, rel := range rels.Items {
		if rel.ID == want {
			target := rel.Target
			if strings.HasPrefix(target, "/") {
				return strings.TrimPrefix(target, "/"), nil
			}
			if strings.HasPrefix(target, "xl/") {
				return target, nil
			}
			return "xl/" + target, nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

func parseSheet(raw []byte, shared []string) ([][]string, error) {
	var doc struct {
		Rows []struct {
			Cells []struct {
				Ref  string   `xml:"r,attr"`
				Type string   `xml:"t,attr"`
				V    string   `xml:"v"`
				Is   []string `xml:"is>t"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("xlsx: sheet: %w", err)
	}
	if len(doc.Rows) > maxSheetRows {
		return nil, fmt.Errorf("xlsx: sheet has %d rows, over the %d row ceiling", len(doc.Rows), maxSheetRows)
	}
	rows := make([][]string, 0, len(doc.Rows))
	cells := 0
	for _, r := range doc.Rows {
		row := make([]string, 0, len(r.Cells))
		nextCol := 0
		for _, c := range r.Cells {
			col := nextCol
			if c.Ref != "" {
				if parsed, ok := columnIndex(c.Ref); ok {
					col = parsed
				}
			}
			if col >= maxSheetColumns {
				return nil, fmt.Errorf("xlsx: cell %q is beyond the %d column ceiling", c.Ref, maxSheetColumns)
			}
			cells++
			if cells > maxSheetCells {
				return nil, fmt.Errorf("xlsx: sheet has over %d cells", maxSheetCells)
			}
			for len(row) <= col {
				row = append(row, "")
			}
			value := c.V
			switch c.Type {
			case "s":
				idx, err := strconv.Atoi(strings.TrimSpace(c.V))
				if err == nil && idx >= 0 && idx < len(shared) {
					value = shared[idx]
				}
			case "inlineStr":
				value = strings.Join(c.Is, "")
			}
			row[col] = value
			nextCol = col + 1
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// columnIndex converts a cell reference ("BC12") to its zero-based column.
func columnIndex(ref string) (int, bool) {
	col := 0
	seen := false
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			if seen {
				break
			}
			if r >= 'a' && r <= 'z' {
				r = r - 'a' + 'A'
			} else {
				return 0, false
			}
		}
		seen = true
		col = col*26 + int(r-'A'+1)
	}
	if !seen {
		return 0, false
	}
	return col - 1, true
}

// Write renders rows as a one-sheet workbook. Cells are inline strings, so
// numbers and dates stay exactly the text the template author typed — the
// importer parses them, never Excel's display formats.
func Write(sheet string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", rootRels},
		{"xl/workbook.xml", workbookXML(sheet)},
		{"xl/_rels/workbook.xml.rels", workbookRels},
		{"xl/worksheets/sheet1.xml", sheetXML(rows)},
	}
	for _, p := range parts {
		w, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, p.body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const contentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`

const rootRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`

const workbookRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`

func workbookXML(sheet string) string {
	if sheet == "" {
		sheet = "Sheet1"
	}
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` +
		escapeAttr(sheet) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`
}

func sheetXML(rows [][]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&b, `<row r="%d">`, i+1)
		for j, cell := range row {
			fmt.Fprintf(&b, `<c r="%s%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`,
				columnName(j), i+1, escapeText(cell))
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

func columnName(idx int) string {
	name := ""
	for n := idx + 1; n > 0; n = (n - 1) / 26 {
		name = string(rune('A'+(n-1)%26)) + name
	}
	return name
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escapeText(s string) string { return xmlEscaper.Replace(s) }

func escapeAttr(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// ParseDateCell reads a date typed into a spreadsheet: ISO text, dd/mm/yyyy
// text (the source system's format), or an Excel serial number from a cell
// formatted as a date. Anything else is not a date.
func ParseDateCell(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", "02/01/2006", "2/1/2006", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	if serial, err := strconv.ParseFloat(s, 64); err == nil && serial > 20000 && serial < 90000 {
		epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		return epoch.Add(time.Duration(serial * 24 * float64(time.Hour))), true
	}
	return time.Time{}, false
}
