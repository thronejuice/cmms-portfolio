// Package export writes a report as CSV, Excel or PDF.
package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// Column is one column of the job list. The PDF leaves out those without a width in millimetres.
type Column struct {
	Head  string
	Width float64
}

// Document is a report in any format. A cell is a string, a number, a time on the plant's clock, or nil.
type Document struct {
	Title, Subtitle string
	Summary         [][3]any // label, this period, the period before
	Columns         []Column
	Rows            [][]any
}

var summaryHead = [3]any{"KPI", "ช่วงนี้", "ช่วงก่อน"}

var Formats = map[string]func(io.Writer, Document) error{"csv": CSV, "xlsx": XLSX, "pdf": PDF}

func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case time.Time:
		return v.Format("2006-01-02 15:04")
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// CSV holds the job list only, so that the first line is always the header.
func CSV(w io.Writer, d Document) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil { // tells Excel that this is UTF-8
		return err
	}
	c := csv.NewWriter(w)
	c.UseCRLF = true
	line := make([]string, len(d.Columns))
	for i, col := range d.Columns {
		line[i] = col.Head
	}
	if err := c.Write(line); err != nil {
		return err
	}
	for _, row := range d.Rows {
		for i, v := range row {
			line[i] = text(v)
			// A spreadsheet would run this as a formula.
			if _, typed := v.(string); typed && line[i] != "" && strings.ContainsRune("=+-@\t\r", rune(line[i][0])) {
				line[i] = "'" + line[i]
			}
		}
		if err := c.Write(line); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func XLSX(w io.Writer, d Document) (err error) {
	f := excelize.NewFile()
	defer f.Close()
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return err
	}
	format := "yyyy-mm-dd hh:mm"
	date, err := f.NewStyle(&excelize.Style{CustomNumFmt: &format})
	if err != nil {
		return err
	}
	heading := func(v any) any { return excelize.Cell{StyleID: bold, Value: v} }

	if err := f.SetSheetName("Sheet1", "สรุป"); err != nil {
		return err
	}
	summary := [][]any{{heading(d.Title)}, {d.Subtitle}, {}, {heading(summaryHead[0]), heading(summaryHead[1]), heading(summaryHead[2])}}
	for _, r := range d.Summary {
		summary = append(summary, r[:])
	}
	if err := sheet(f, "สรุป", summary, func(s *excelize.StreamWriter) error { return s.SetColWidth(1, 1, 32) }); err != nil {
		return err
	}

	if _, err := f.NewSheet("ใบงาน"); err != nil {
		return err
	}
	head := make([]any, len(d.Columns))
	for i, c := range d.Columns {
		head[i] = heading(c.Head)
	}
	rows := make([][]any, 1, len(d.Rows)+1)
	rows[0] = head
	for _, r := range d.Rows {
		row := make([]any, len(r))
		for i, v := range r {
			if t, ok := v.(time.Time); ok {
				// Excel has no time zones: keep what the clock on the wall showed.
				v = excelize.Cell{StyleID: date, Value: time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)}
			}
			row[i] = v
		}
		rows = append(rows, row)
	}
	if err := sheet(f, "ใบงาน", rows, func(s *excelize.StreamWriter) error {
		if err := s.SetColWidth(1, len(d.Columns), 18); err != nil {
			return err
		}
		return s.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	}); err != nil {
		return err
	}
	return f.Write(w)
}

func sheet(f *excelize.File, name string, rows [][]any, layout func(*excelize.StreamWriter) error) error {
	s, err := f.NewStreamWriter(name)
	if err != nil {
		return err
	}
	if err := layout(s); err != nil {
		return err
	}
	for i, r := range rows {
		if err := s.SetRow("A"+strconv.Itoa(i+1), r); err != nil {
			return err
		}
	}
	return s.Flush()
}
