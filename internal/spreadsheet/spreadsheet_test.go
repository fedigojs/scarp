package spreadsheet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// save writes a workbook built by fill and returns its path.
func save(t *testing.T, fill func(f *excelize.File) error) string {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := fill(f); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func cell(s *Sheet, row, col int) string {
	if row > len(s.Rows) || col > len(s.Rows[row-1]) {
		return ""
	}
	return s.Rows[row-1][col-1]
}

func TestReadShowsCellsAsExcelDoes(t *testing.T) {
	path := save(t, func(f *excelize.File) error {
		for ref, v := range map[string]any{
			"A1": "Підрозділ", "B1": "Date", "C1": "Share", "D1": "Sum",
			"A3": "Центр, \"цифровий\"", "B3": time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC),
			"C3": 0.125, "D3": 1234567.5,
		} {
			if err := f.SetCellValue("Sheet1", ref, v); err != nil {
				return err
			}
		}
		for ref, format := range map[string]int{"B3": 14, "C3": 10, "D3": 4} {
			style, err := f.NewStyle(&excelize.Style{NumFmt: format})
			if err != nil {
				return err
			}
			if err := f.SetCellStyle("Sheet1", ref, ref, style); err != nil {
				return err
			}
		}
		return nil
	})
	got, err := Read(path, "", DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	// The blank second row must stay, or the row numbers would be wrong.
	if len(got.Rows) != 3 || len(got.Rows[1]) != 0 {
		t.Fatalf("rows = %q", got.Rows)
	}
	want := []string{"Центр, \"цифровий\"", "2026-06-02", "12.50%", "1,234,567.50"}
	for i, w := range want {
		if g := cell(got, 3, i+1); g != w {
			t.Errorf("cell %d = %q, want %q", i+1, g, w)
		}
	}
}

func TestReadPicksSheet(t *testing.T) {
	path := save(t, func(f *excelize.File) error {
		for _, n := range []string{"Active", "Secret"} {
			if _, err := f.NewSheet(n); err != nil {
				return err
			}
			if err := f.SetCellValue(n, "A1", n+" cell"); err != nil {
				return err
			}
		}
		f.SetActiveSheet(1)
		return f.SetSheetVisible("Secret", false)
	})
	for ask, want := range map[string]string{"": "Active", "Secret": "Secret", "Renamed since": "Active"} {
		got, err := Read(path, ask, DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != want || cell(got, 1, 1) != want+" cell" {
			t.Errorf("Read(%q) = sheet %q %q, want %q", ask, got.Name, got.Rows, want)
		}
		if len(got.Sheets) != 3 || got.Sheets[1].Hidden || !got.Sheets[2].Hidden {
			t.Errorf("sheets = %+v", got.Sheets)
		}
	}
}

// A workbook written by a library has formulas without results. Blank totals would mislead.
func TestReadShowsFormulasWithoutResult(t *testing.T) {
	path := save(t, func(f *excelize.File) error {
		if _, err := f.NewSheet("Other"); err != nil {
			return err
		}
		if err := f.SetSheetRow("Sheet1", "A1", &[]any{1, 2}); err != nil {
			return err
		}
		// Below and to the right of every cell that has a value.
		if err := f.SetCellFormula("Sheet1", "D3", "SUM(A1:B1)"); err != nil {
			return err
		}
		return f.SetCellFormula("Other", "A1", "1+1")
	})
	got, err := Read(path, "Sheet1", DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if g := cell(got, 3, 4); g != "=SUM(A1:B1)" {
		t.Fatalf("D3 = %q, rows %q", g, got.Rows)
	}
	if cell(got, 1, 1) != "1" {
		t.Fatalf("a formula of another sheet replaced a value: %q", got.Rows)
	}
}

func TestReadStopsAtLimits(t *testing.T) {
	path := save(t, func(f *excelize.File) error {
		for r := 1; r <= 50; r++ {
			ref, _ := excelize.CoordinatesToCellName(1, r)
			if err := f.SetSheetRow("Sheet1", ref, &[]any{"abcd", "efgh"}); err != nil {
				return err
			}
		}
		return nil
	})
	lim := DefaultLimits
	lim.Cells = 20
	got, err := Read(path, "", lim)
	if err != nil || !got.Truncated || len(got.Rows) != 10 {
		t.Fatalf("cell limit: %d rows, truncated %v, %v", len(got.Rows), got.Truncated, err)
	}
	lim = DefaultLimits
	lim.Bytes = 40
	got, err = Read(path, "", lim)
	if err != nil || !got.Truncated || len(got.Rows) != 5 {
		t.Fatalf("text limit: %d rows, truncated %v, %v", len(got.Rows), got.Truncated, err)
	}
	lim = DefaultLimits
	lim.UnzipSize = 1000
	if _, err = Read(path, "", lim); err == nil {
		t.Fatal("a workbook that unpacks past the limit was read")
	}
}

// One value or formula in the last row of an empty sheet must not cost a million rows per file.
func TestReadSparseSheetStaysWithinLimit(t *testing.T) {
	for name, put := range map[string]func(f *excelize.File) error{
		"value":   func(f *excelize.File) error { return f.SetCellValue("Sheet1", "A90000", "x") },
		"formula": func(f *excelize.File) error { return f.SetCellFormula("Sheet1", "A90000", "1+1") },
	} {
		lim := DefaultLimits
		lim.Cells = 100
		got, err := Read(save(t, put), "", lim)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got.Rows) > 100 {
			t.Errorf("%s: %d rows", name, len(got.Rows))
		}
	}
}

func TestReadExplainsBadFiles(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct{ data, want string }{
		"empty.xlsx": {"", "empty"},
		"old.xlsx":   {"\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1rest", "password-protected"},
		"text.xlsx":  {"a,b\n1,2\n", "not an Excel workbook"},
		"cut.xlsx":   {"PK\x03\x04garbage", "read workbook"},
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(tc.data), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path, "", DefaultLimits); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}
