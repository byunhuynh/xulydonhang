package processing

import (
	"context"
	"path/filepath"
	"testing"

	"order-processor/internal/processing/productdata"
)

// Đơn Winmart thật 2 trang (02/12/2026): trang 1 là đơn, trang 2 chỉ lặp số
// PO + lưu ý NCC (4203523250) hoặc thêm khối chữ ký (4203523119). Trước đây
// trang 2 thành một dòng "Thất bại", khiến tự nhận mail giữ cả file trong
// "chờ xử lý" dù trang 1 đã ghi sổ và push MISA xong.
func TestRealProcessor_WinmartTrailerPageIsSkipped(t *testing.T) {
	store, err := productdata.Load("../../../data.xlsx")
	if err != nil {
		t.Fatalf("failed loading production data.xlsx: %v", err)
	}
	pricingSource := loadFrozenWinmartPricingSource(t)

	for _, po := range []string{"4203523119", "4203523250"} {
		t.Run(po, func(t *testing.T) {
			excelPath := filepath.Join(t.TempDir(), "dondathang.xlsx")
			copyFile(t, "excelwriter/testdata/dondathang.xlsx", excelPath)
			var logs []string
			rp := &RealProcessor{Store: store, Pricing: pricingSource, ExcelPath: excelPath,
				LogFunc: func(s string) { logs = append(logs, s) }}

			rows, err := rp.Process(context.Background(), filepath.Join("winmart", "testdata", "realpdfs", po+"-2trang.pdf"))
			if err != nil {
				t.Fatalf("Process returned error: %v", err)
			}
			if len(rows) != 1 {
				t.Fatalf("got %d result rows, want 1 (trailer page must not add a row): %+v", len(rows), rows)
			}
			if rows[0].StatusKind == StatusKindFailed || rows[0].PO != po {
				t.Fatalf("row = %q / PO %q, want a processed order %s", rows[0].Status, rows[0].PO, po)
			}
			if len(rows[0].ExcelRows) == 0 {
				t.Fatal("page 1 wrote no workbook rows")
			}
		})
	}
}

// Đơn Kingfood thật 2 trang (05/12/2026): trang 2 chỉ có "Page 2 / 2", lưu ý
// giao nhận cho NCC và ô ký xác nhận - cùng lỗi "chờ xử lý" như Winmart.
func TestRealProcessor_KingfoodTrailerPageIsSkipped(t *testing.T) {
	store, err := productdata.Load("../../../data.xlsx")
	if err != nil {
		t.Fatalf("failed loading production data.xlsx: %v", err)
	}
	excelPath := filepath.Join(t.TempDir(), "dondathang.xlsx")
	copyFile(t, "excelwriter/testdata/dondathang.xlsx", excelPath)
	rp := &RealProcessor{Store: store, Pricing: loadFrozenKingfoodPricingSource(t), ExcelPath: excelPath}

	rows, err := rp.Process(context.Background(), filepath.Join("kingfood", "testdata", "realpdfs", "PO1002730837-2trang.pdf"))
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d result rows, want 1 (trailer page must not add a row): %+v", len(rows), rows)
	}
	if rows[0].StatusKind == StatusKindFailed || len(rows[0].ExcelRows) == 0 {
		t.Fatalf("row = %q (PO %q), want page 1 processed and written", rows[0].Status, rows[0].PO)
	}
}
