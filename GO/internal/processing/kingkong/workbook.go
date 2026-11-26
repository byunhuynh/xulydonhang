// Package kingkong reads KingKong Mart's purchase orders ("PHIẾU ĐẶT
// NHẬP HÀNG"), which arrive as an .xlsx exported from their purchasing
// system, one order per file:
//
//	KINGKONG MART / PHIẾU ĐẶT NHẬP HÀNG
//	Mã phiếu: OS260309442
//	Ngày: 25/11/2026 15:00
//	label : value rows (Nhà cung cấp, Đơn vị đặt hàng, Thông tin xuất hóa
//	        đơn, Kho giao hàng, Địa chỉ kho nhận, Ngày nhập dự kiến…)
//	STT | Ảnh | Mã hàng | Sản phẩm | Số lượng | ĐVT | Đơn giá | Thuế suất (%) | Tiền thuế | Thành tiền
//	one product per row, STT numbered 1, 2, 3…
//	totals block (Tổng tiền hàng, Giảm giá, … Cần trả)
//
// "Đơn giá" is the unit price before VAT; "Thành tiền" includes VAT.
//
// Built from ONE real order (OS260309442, 25/11/2026). Nothing below
// depends on row or column numbers — labels, the header row and every
// column are found by their captions, since the export merges cells
// freely and a longer order simply pushes the totals block down.
package kingkong

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

var (
	whitespacePattern = regexp.MustCompile(`\s+`)
	poPattern         = regexp.MustCompile(`(?i)Mã phiếu\s*:\s*(\S+)`)
	datePattern       = regexp.MustCompile(`(\d{1,2})/(\d{1,2})/(\d{4})`)
)

// Line is one ordered product, with the order's own figures.
type Line struct {
	Barcode string
	Name    string
	Unit    string
	Qty     float64
	// Price is "Đơn giá", before VAT, unrounded (65295.75 on the sample).
	Price float64
	// VATPercent is "Thuế suất (%)".
	VATPercent float64
	// Total is "Thành tiền", VAT included.
	Total float64
}

// Order is one parsed purchase order.
type Order struct {
	PONumber string
	// EntryDate is the order's "Ngày", DD/MM/YYYY.
	EntryDate string
	// ExpectedDate is "Ngày nhập dự kiến", DD/MM/YYYY, or "" when the
	// order leaves it blank (as the sample does).
	ExpectedDate string
	// Buyer is "Đơn vị đặt hàng" (e.g. "Công ty KingKong PQ").
	Buyer string
	// InvoiceName/TaxCode come from "Thông tin xuất hóa đơn".
	InvoiceName string
	TaxCode     string
	// Warehouse is "Kho giao hàng" (e.g. "KINGKONGMART AN THỚI") and
	// WarehouseAddress the first line of "Địa chỉ kho nhận".
	Warehouse        string
	WarehouseAddress string
	Lines            []Line

	// GoodsTotal is "Tổng tiền hàng" (before VAT), Discount "Giảm giá"
	// and Payable "Cần trả"; the Has* flags say whether each was found.
	GoodsTotal    float64
	HasGoodsTotal bool
	Discount      float64
	Payable       float64
	HasPayable    bool
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(whitespacePattern.ReplaceAllString(s, " ")))
}

func cellAt(rows [][]string, r, c int) string {
	if r < 0 || r >= len(rows) || c < 0 || c >= len(rows[r]) {
		return ""
	}
	return strings.TrimSpace(rows[r][c])
}

// parseNumber reads both raw numbers ("73545") and the export's
// pre-formatted text cells ("4,640,216.6", "141,206").
func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func firstSheetRows(f *excelize.File) ([][]string, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("workbook không có sheet nào")
	}
	// RawCellValue: a displayed price is rounded to its number format,
	// and these prices carry fractions (65,295.75).
	return f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
}

// looksLikeOrder reports whether the sheet is a KingKong Mart purchase
// order: the retailer's name and the form's title, both printed as text
// in the letterhead.
func looksLikeOrder(rows [][]string) bool {
	hasName, hasTitle := false, false
	for r := 0; r < len(rows) && r < 15; r++ {
		for _, cell := range rows[r] {
			switch n := normalize(cell); {
			case strings.Contains(n, "kingkong mart"):
				hasName = true
			case strings.Contains(n, "phiếu đặt nhập hàng"):
				hasTitle = true
			}
		}
	}
	return hasName && hasTitle
}

// IsWorkbook reports whether path is a KingKong Mart purchase order. A
// file that cannot be opened is simply not one, so the caller falls
// through to its ordinary handling and reports the real problem there.
func IsWorkbook(path string) bool {
	if !strings.EqualFold(filepath.Ext(path), ".xlsx") {
		return false
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return false
	}
	defer f.Close()
	rows, err := firstSheetRows(f)
	if err != nil {
		return false
	}
	return looksLikeOrder(rows)
}

// labelValue returns the value of a "label : value" row: the first
// non-empty cell after the ":" cell. ok is false when the label is not on
// the sheet at all; a label that is present but blank returns "", true.
func labelValue(rows [][]string, label string, before int) (value string, row int, ok bool) {
	for r := 0; r < len(rows) && r < before; r++ {
		if len(rows[r]) == 0 || normalize(rows[r][0]) != label {
			continue
		}
		seenColon := false
		for c := 1; c < len(rows[r]); c++ {
			cell := cellAt(rows, r, c)
			if !seenColon {
				seenColon = cell == ":"
				continue
			}
			if cell != "" {
				return cell, r, true
			}
		}
		return "", r, true
	}
	return "", -1, false
}

// continuationLines returns the values on the unlabelled rows right
// below a label row — the further lines of a multi-line value such as
// "Thông tin xuất hóa đơn" (MST, address, email).
func continuationLines(rows [][]string, labelRow int) []string {
	var lines []string
	for r := labelRow + 1; r < len(rows); r++ {
		if cellAt(rows, r, 0) != "" {
			break
		}
		for c := 1; c < len(rows[r]); c++ {
			if cell := cellAt(rows, r, c); cell != "" && cell != ":" {
				lines = append(lines, cell)
				break
			}
		}
	}
	return lines
}

func ddmmyyyy(s string) string {
	m := datePattern.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	if day < 1 || day > 31 || month < 1 || month > 12 {
		return ""
	}
	return fmt.Sprintf("%02d/%02d/%s", day, month, m[3])
}

// headerRow returns the index of the product table's header row (first
// cell "STT" and a "Mã hàng" caption), or -1.
func headerRow(rows [][]string) int {
	for r := range rows {
		if normalize(cellAt(rows, r, 0)) != "stt" {
			continue
		}
		for _, cell := range rows[r] {
			if normalize(cell) == "mã hàng" {
				return r
			}
		}
	}
	return -1
}

// totalValue finds a totals-block caption at or below row from and
// returns the first number to its right on the same row.
func totalValue(rows [][]string, from int, caption string) (float64, bool) {
	for r := from; r < len(rows); r++ {
		for c := range rows[r] {
			if normalize(rows[r][c]) != caption {
				continue
			}
			for k := c + 1; k < len(rows[r]); k++ {
				if v, ok := parseNumber(rows[r][k]); ok {
					return v, true
				}
			}
		}
	}
	return 0, false
}

// LoadWorkbook reads the purchase order out of path.
func LoadWorkbook(path string) (Order, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return Order{}, fmt.Errorf("không mở được file: %w", err)
	}
	defer f.Close()
	rows, err := firstSheetRows(f)
	if err != nil {
		return Order{}, fmt.Errorf("không đọc được sheet: %w", err)
	}
	return parseRows(rows)
}

func parseRows(rows [][]string) (Order, error) {
	header := headerRow(rows)
	if header < 0 {
		return Order{}, fmt.Errorf("không tìm thấy dòng tiêu đề bảng hàng (STT … Mã hàng)")
	}

	var order Order
	for r := 0; r < header; r++ {
		for _, cell := range rows[r] {
			if m := poPattern.FindStringSubmatch(cell); m != nil && order.PONumber == "" {
				order.PONumber = m[1]
			}
			if n := normalize(cell); strings.HasPrefix(n, "ngày:") && order.EntryDate == "" {
				order.EntryDate = ddmmyyyy(cell)
			}
		}
	}
	if order.PONumber == "" {
		return Order{}, fmt.Errorf("không đọc được \"Mã phiếu\"")
	}
	if order.EntryDate == "" {
		return Order{}, fmt.Errorf("không đọc được ngày đặt hàng (dòng \"Ngày:\")")
	}

	order.Buyer, _, _ = labelValue(rows, "đơn vị đặt hàng", header)
	order.Warehouse, _, _ = labelValue(rows, "kho giao hàng", header)
	order.WarehouseAddress, _, _ = labelValue(rows, "địa chỉ kho nhận", header)
	if expected, _, ok := labelValue(rows, "ngày nhập dự kiến", header); ok {
		order.ExpectedDate = ddmmyyyy(expected)
	}
	if name, invoiceRow, ok := labelValue(rows, "thông tin xuất hóa đơn", header); ok {
		order.InvoiceName = name
		for _, line := range continuationLines(rows, invoiceRow) {
			if strings.HasPrefix(strings.ToUpper(line), "MST") {
				order.TaxCode = strings.TrimSpace(strings.TrimLeft(line[3:], " :"))
			}
		}
	}

	// Product columns, by caption.
	cols := map[string]int{}
	for c, cell := range rows[header] {
		switch n := normalize(cell); {
		case n == "mã hàng":
			cols["barcode"] = c
		case n == "sản phẩm":
			cols["name"] = c
		case n == "số lượng":
			cols["qty"] = c
		case n == "đvt":
			cols["unit"] = c
		case n == "đơn giá":
			cols["price"] = c
		case strings.HasPrefix(n, "thuế suất"):
			cols["vat"] = c
		case n == "thành tiền":
			cols["total"] = c
		}
	}
	for _, need := range []struct{ key, caption string }{
		{"barcode", "Mã hàng"}, {"qty", "Số lượng"}, {"price", "Đơn giá"}, {"total", "Thành tiền"},
	} {
		if _, ok := cols[need.key]; !ok {
			return Order{}, fmt.Errorf("không tìm thấy cột %q", need.caption)
		}
	}

	// Product rows: every row right below the header whose STT is a
	// number. The first row that is not ends the table.
	end := header + 1
	for ; end < len(rows); end++ {
		if _, ok := parseNumber(cellAt(rows, end, 0)); !ok {
			break
		}
		barcode := cellAt(rows, end, cols["barcode"])
		qty, qtyOK := parseNumber(cellAt(rows, end, cols["qty"]))
		price, priceOK := parseNumber(cellAt(rows, end, cols["price"]))
		total, _ := parseNumber(cellAt(rows, end, cols["total"]))
		if barcode == "" || !qtyOK || !priceOK {
			return Order{}, fmt.Errorf("dòng STT %s: không đọc được mã hàng/số lượng/đơn giá", cellAt(rows, end, 0))
		}
		line := Line{Barcode: barcode, Qty: qty, Price: price, Total: total}
		if c, ok := cols["name"]; ok {
			line.Name = cellAt(rows, end, c)
		}
		if c, ok := cols["unit"]; ok {
			line.Unit = cellAt(rows, end, c)
		}
		if c, ok := cols["vat"]; ok {
			line.VATPercent, _ = parseNumber(cellAt(rows, end, c))
		}
		order.Lines = append(order.Lines, line)
	}

	order.GoodsTotal, order.HasGoodsTotal = totalValue(rows, end, "tổng tiền hàng")
	order.Discount, _ = totalValue(rows, end, "giảm giá")
	order.Payable, order.HasPayable = totalValue(rows, end, "cần trả")
	return order, nil
}
