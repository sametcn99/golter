package converter

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type yieldRow func([]string) error
type rowSource func(yieldRow) error

func scanCSV(ctx context.Context, src string, yield yieldRow) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	in := bufio.NewReader(contextReader{ctx, f})
	if b, _ := in.Peek(3); string(b) == "\xef\xbb\xbf" {
		_, _ = in.Discard(3)
	}
	r := csv.NewReader(in)
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, err := r.Read()
		if err == io.EOF {
			if n == 0 {
				return errors.New("empty CSV")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("CSV row %d: %w", n+1, err)
		}
		for _, v := range row {
			if !utf8.ValidString(v) {
				return fmt.Errorf("invalid UTF-8 in CSV row %d", n+1)
			}
		}
		if err = yield(row); err != nil {
			return err
		}
	}
}

func scanSheet(ctx context.Context, f *excelize.File, sheet string, yield yieldRow) (err error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err = ctx.Err(); err != nil {
			return err
		}
		row, e := rows.Columns()
		if e != nil {
			return e
		}
		if e = yield(row); e != nil {
			return e
		}
	}
	return rows.Error()
}

func convertTable(ctx context.Context, src, dst string) (err error) {
	if normalizeExt(filepath.Ext(src)) == ".csv" {
		return writeTable(ctx, dst, func(y yieldRow) error { return scanCSV(ctx, src, y) })
	}
	f, err := excelize.OpenFile(src)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return errors.New("no worksheets")
	}
	// Excel omits trailing empty cells. Inspect every row before assigning keys.
	width := 0
	if err = scanSheet(ctx, f, sheets[0], func(row []string) error { width = max(width, len(row)); return nil }); err != nil {
		return err
	}
	if width == 0 {
		return errors.New("empty first worksheet")
	}
	return writeTable(ctx, dst, func(y yieldRow) error {
		return scanSheet(ctx, f, sheets[0], func(row []string) error {
			if len(row) > width {
				return errors.New("worksheet changed during export")
			}
			return y(append(row, make([]string, width-len(row))...))
		})
	})
}

// streamJSONTable decodes one row at a time. A table can exceed the tree
// budget, but each record must fit. RawMessage keeps invalid UTF-8 visible
// to the same strict parser used for other JSON conversions.
func streamJSONTable(ctx context.Context, src, dst string) error {
	f, e := os.Open(src)
	if e != nil {
		return e
	}
	defer f.Close()
	in := bufio.NewReader(contextReader{ctx, f})
	if b, _ := in.Peek(3); string(b) == "\xef\xbb\xbf" {
		_, _ = in.Discard(3)
	}
	for {
		b, e := in.Peek(1)
		if e != nil {
			return e
		}
		if !strings.ContainsRune(" \t\r\n", rune(b[0])) {
			break
		}
		_, _ = in.Discard(1)
	}
	b, _ := in.Peek(1)
	array := b[0] == '['
	window := &io.LimitedReader{R: in, N: maxDocument + 1}
	d := json.NewDecoder(window)
	if array {
		if _, e := d.Token(); e != nil {
			return e
		}
	}
	return writeTable(ctx, dst, func(y yieldRow) error {
		var keys []string
		var raw json.RawMessage
		for n := 1; ; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			// Bound new reads even when a malformed record has no terminator.
			window.N = maxDocument + 1
			if array && !d.More() {
				break
			}
			if err := d.Decode(&raw); err != nil {
				if window.N == 0 {
					return fmt.Errorf("JSON row %d exceeds document limit", n)
				}
				return fmt.Errorf("JSON row %d: %w", n, err)
			}
			if len(raw) > maxDocument {
				return fmt.Errorf("JSON row %d exceeds document limit", n)
			}
			item, e := readJSON(ctx, raw)
			if e != nil {
				return fmt.Errorf("JSON row %d: %w", n, e)
			}
			row, ok := item.(map[string]any)
			if !ok {
				row = map[string]any{"value": item}
			}
			if n == 1 {
				for k := range row {
					if strings.TrimSpace(k) == "" {
						return errors.New("blank JSON column name")
					}
					keys = append(keys, k)
				}
				if len(keys) == 0 {
					return errors.New("empty JSON record")
				}
				sort.Strings(keys)
				if err := y(keys); err != nil {
					return err
				}
			}
			if len(row) != len(keys) {
				return fmt.Errorf("row %d: inconsistent columns", n)
			}
			values := make([]string, len(keys))
			for j, k := range keys {
				v := row[k]
				if v == nil {
					return fmt.Errorf("row %d column %q: missing or null value", n, k)
				}
				if s, ok := v.(string); ok {
					values[j] = s
				} else {
					val, err := json.Marshal(v)
					if err != nil {
						return err
					}
					values[j] = string(val)
				}
			}
			if err := y(values); err != nil {
				return err
			}
			if !array {
				break
			}
		}
		if array {
			if end, e := d.Token(); e != nil || end != json.Delim(']') {
				return errors.New("unterminated JSON array")
			}
			if keys == nil {
				return errors.New("cannot infer columns from empty array")
			}
		}
		if _, err := d.Token(); err != io.EOF || window.N == 0 {
			return errors.New("trailing JSON or excess whitespace")
		}
		return nil
	})
}

func writeTable(ctx context.Context, dst string, rows rowSource) error {
	if normalizeExt(filepath.Ext(dst)) == ".xlsx" {
		return writeSheet(ctx, dst, rows)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if normalizeExt(filepath.Ext(dst)) == ".csv" {
		return streamCSV(f, rows)
	}
	w := bufio.NewWriter(f)
	_, err = w.WriteString("[")
	var keys []string
	n := 0
	if err == nil {
		err = rows(func(row []string) error {
			if keys == nil {
				var e error
				keys, e = normalizeHeaders(row)
				return e
			}
			if len(row) != len(keys) {
				return errors.New("inconsistent row width")
			}
			data := make(map[string]string, len(keys))
			for i, k := range keys {
				data[k] = row[i]
			}
			if n > 0 {
				if _, e := w.WriteString(","); e != nil {
					return e
				}
			}
			n++
			return json.NewEncoder(w).Encode(data)
		})
	}
	if err == nil {
		_, err = w.WriteString("]")
	}
	return errors.Join(err, w.Flush(), f.Close())
}

func streamCSV(f io.WriteCloser, rows rowSource) error {
	b := bufio.NewWriter(f)
	w := csv.NewWriter(b)
	err := rows(func(row []string) error {
		// encoding/csv ignores blank lines on read. Quote a single empty field.
		if len(row) == 1 && row[0] == "" {
			w.Flush()
			if e := w.Error(); e != nil {
				return e
			}
			_, e := b.WriteString("\"\"\n")
			return e
		}
		return w.Write(row)
	})
	w.Flush()
	return errors.Join(err, w.Error(), b.Flush(), f.Close())
}

func writeCSV(f io.WriteCloser, rows [][]string) error {
	return streamCSV(f, func(y yieldRow) error {
		for _, row := range rows {
			if err := y(row); err != nil {
				return err
			}
		}
		return nil
	})
}

func writeSheet(ctx context.Context, dst string, rows rowSource) (err error) {
	f := excelize.NewFile()
	defer func() { err = errors.Join(err, f.Close()) }()
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"#E0E0E0"}, Pattern: 1}})
	if err != nil {
		return err
	}
	w, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	n := 0
	err = rows(func(row []string) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		n++
		if len(row) > 16384 || n > 1048576 {
			return fmt.Errorf("row %d exceeds XLSX dimensions", n)
		}
		cells := make([]any, len(row))
		for i, s := range row {
			if !excelText(s) {
				return fmt.Errorf("row %d column %d: invalid character or XLSX cell exceeds 32767 UTF-16 units", n, i+1)
			}
			cells[i] = s
			if n == 1 {
				if e := w.SetColWidth(i+1, i+1, min(50, max(10, float64(utf8.RuneCountInString(s))*1.2))); e != nil {
					return e
				}
				cells[i] = excelize.Cell{StyleID: style, Value: s}
			}
		}
		return w.SetRow(fmt.Sprint("A", n), cells)
	})
	if err != nil {
		return err
	}
	if err = w.Flush(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return f.SaveAs(dst)
}

// Excel counts supplementary characters as two UTF-16 code units.
func excelText(s string) bool {
	if len(s) > 32767 {
		units := 0
		for _, r := range s {
			units++
			if r > 0xffff {
				units++
			}
			if units > 32767 {
				return false
			}
		}
	}
	return validXMLString(s)
}
