// Package spreadsheet reads Excel workbooks (.xlsx, .xlsm, .xltx, .xltm) as plain text cells for
// the table view. It never writes to the workbook, runs its macros or follows its links.
package spreadsheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Limits keep a huge or hostile workbook (a zip bomb, millions of cells) from taking all memory.
type Limits struct {
	Cells     int   // cells returned for one sheet, blank ones between filled ones included
	Bytes     int   // text returned for one sheet
	UnzipSize int64 // unpacked size of the whole workbook
}

// DefaultLimits are used by the table view.
var DefaultLimits = Limits{Cells: 1_000_000, Bytes: 32 << 20, UnzipSize: 1 << 30}

// Larger workbook parts are unpacked to temporary files (removed on close) instead of memory.
const unzipToDiskAbove = 16 << 20

// SheetInfo is one sheet tab of a workbook.
type SheetInfo struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden"`
}

// Sheet is the text of one sheet. Rows are as wide as their last filled cell.
type Sheet struct {
	Sheets []SheetInfo `json:"sheets"`
	Name   string      `json:"name"`
	Rows   [][]string  `json:"rows"`
	// Truncated: the sheet has more rows than the limits allow.
	Truncated bool `json:"truncated"`
	// Error tells why this sheet has no cells to show (a chart sheet, for example), while the
	// other sheets of the workbook can still be opened.
	Error string `json:"error,omitempty"`
}

// Read returns the sheet called name, or the one that was active when the workbook was saved
// if there is no such sheet.
func Read(file string, name string, lim Limits) (sheet *Sheet, err error) {
	// The library can panic on a damaged workbook; that must not take Scarp down.
	defer func() {
		if r := recover(); r != nil {
			sheet, err = nil, fmt.Errorf("read workbook: the file is damaged (%v)", r)
		}
	}()
	if err := checkFormat(file); err != nil {
		return nil, err
	}
	f, err := excelize.OpenFile(file, excelize.Options{
		UnzipSizeLimit:    lim.UnzipSize,
		UnzipXMLSizeLimit: min(unzipToDiskAbove, lim.UnzipSize),
		// Excel shows the built-in short date in the format of the computer's region. ISO
		// cannot be misread.
		ShortDatePattern: "yyyy-mm-dd",
	})
	if err != nil {
		return nil, fmt.Errorf("read workbook: %w", err)
	}
	defer func() { _ = f.Close() }()

	out := &Sheet{Sheets: []SheetInfo{}, Rows: [][]string{}}
	for _, n := range f.GetSheetList() {
		visible, err := f.GetSheetVisible(n)
		out.Sheets = append(out.Sheets, SheetInfo{Name: n, Hidden: err == nil && !visible})
		if n == name {
			out.Name = n
		}
	}
	if len(out.Sheets) == 0 {
		return nil, errors.New("the workbook has no sheets")
	}
	if out.Name == "" {
		out.Name = f.GetSheetName(f.GetActiveSheetIndex())
	}
	if out.Name == "" {
		out.Name = out.Sheets[0].Name
	}

	if err := readRows(f, out, lim); err != nil {
		out.Rows, out.Truncated, out.Error = [][]string{}, false, err.Error()
		return out, nil
	}
	fillUncalculated(file, out, lim)
	return out, nil
}

// checkFormat explains the files that look like workbooks but are not zip packages.
func checkFormat(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("open workbook: %w", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 8)
	n, err := io.ReadFull(f, head)
	switch {
	case n == 0:
		return errors.New("the file is empty")
	case err != nil && !errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("open workbook: %w", err)
	case bytes.Equal(head, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}):
		return errors.New("the workbook is password-protected or in the old .xls format")
	case !bytes.HasPrefix(head, []byte("PK")):
		return errors.New("the file is not an Excel workbook")
	}
	return nil
}

func readRows(f *excelize.File, out *Sheet, lim Limits) error {
	rows, err := f.Rows(out.Name)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	cells, size, filled := 0, 0, 0
	for rows.Next() {
		cols, err := rows.Columns()
		if err != nil {
			return err
		}
		// Blank rows count as a cell: a single value in the last row makes a million of them.
		cells += max(len(cols), 1)
		for _, c := range cols {
			size += len(c)
		}
		if cells > lim.Cells || size > lim.Bytes {
			out.Truncated = true
			break
		}
		if cols == nil {
			cols = []string{}
		}
		out.Rows = append(out.Rows, cols)
		if len(cols) > 0 {
			filled = len(out.Rows)
		}
	}
	if err := rows.Error(); err != nil {
		return err
	}
	out.Rows = out.Rows[:filled]
	return nil
}

// fillUncalculated shows the formula itself in cells saved without a result. Libraries that
// write workbooks leave the calculation to Excel, and a total would look like an empty cell.
// Best effort: on any problem the cells just stay blank.
func fillUncalculated(file string, out *Sheet, lim Limits) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return
	}
	defer func() { _ = zr.Close() }()
	part := sheetPart(&zr.Reader, out.Name)
	if part == nil {
		return
	}
	rc, err := part.Open()
	if err != nil {
		return
	}
	defer func() { _ = rc.Close() }()

	cells := 0
	for _, r := range out.Rows {
		cells += max(len(r), 1)
	}
	dec := xml.NewDecoder(io.LimitReader(rc, lim.UnzipSize))
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		el, ok := tok.(xml.StartElement)
		if !ok || el.Name.Local != "c" {
			continue
		}
		var c struct {
			Ref     string    `xml:"r,attr"`
			Formula string    `xml:"f"`
			Value   string    `xml:"v"`
			Inline  *struct{} `xml:"is"`
		}
		if err := dec.DecodeElement(&c, &el); err != nil {
			return
		}
		if c.Formula == "" || c.Value != "" || c.Inline != nil {
			continue
		}
		col, row, err := excelize.CellNameToCoordinates(c.Ref)
		if err != nil {
			continue
		}
		// Trailing blanks were cut from the rows, so a formula can lie outside of them.
		if row > len(out.Rows) {
			if out.Truncated || cells+row-len(out.Rows) > lim.Cells {
				return
			}
			cells += row - len(out.Rows)
			for len(out.Rows) < row {
				out.Rows = append(out.Rows, []string{})
			}
		}
		line := out.Rows[row-1]
		if col > len(line) {
			if cells += col - len(line); cells > lim.Cells {
				return
			}
			line = append(line, make([]string, col-len(line))...)
			out.Rows[row-1] = line
		}
		if line[col-1] == "" {
			line[col-1] = "=" + c.Formula
		}
	}
}

// sheetPart finds the zip entry of a sheet through the workbook's relationships.
func sheetPart(zr *zip.Reader, name string) *zip.File {
	var root struct {
		Rels []struct {
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if !decodePart(zr, "_rels/.rels", &root) {
		return nil
	}
	workbook := ""
	for _, r := range root.Rels {
		if strings.HasSuffix(r.Type, "/officeDocument") {
			workbook = strings.TrimPrefix(path.Clean("/"+r.Target), "/")
		}
	}
	var wb struct {
		Sheets []struct {
			Name  string     `xml:"name,attr"`
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"sheets>sheet"`
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	dir, base := path.Split(workbook)
	if !decodePart(zr, workbook, &wb) || !decodePart(zr, dir+"_rels/"+base+".rels", &rels) {
		return nil
	}
	for _, sh := range wb.Sheets {
		if sh.Name != name {
			continue
		}
		for _, a := range sh.Attrs {
			// r:id, in the transitional or the strict relationships namespace.
			if a.Name.Local != "id" {
				continue
			}
			for _, r := range rels.Rels {
				if r.ID != a.Value {
					continue
				}
				target := r.Target
				if !strings.HasPrefix(target, "/") {
					target = "/" + dir + target
				}
				return findPart(zr, strings.TrimPrefix(path.Clean(target), "/"))
			}
		}
	}
	return nil
}

func findPart(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, name) {
			return f
		}
	}
	return nil
}

func decodePart(zr *zip.Reader, name string, into any) bool {
	f := findPart(zr, name)
	if f == nil {
		return false
	}
	rc, err := f.Open()
	if err != nil {
		return false
	}
	defer func() { _ = rc.Close() }()
	return xml.NewDecoder(io.LimitReader(rc, unzipToDiskAbove)).Decode(into) == nil
}
