package processing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"order-processor/internal/misapush"
	"order-processor/internal/processing/pricing"
	"order-processor/internal/processing/productdata"
)

// kingkongPricingRows mirrors the live "KingKong" price tab on
// 26/11/2026 for the sample's five products: list prices with the
// thousands dot, one undated "CTKM Q3" column the lookup ignores, and
// the dated campaign columns, two of which cover the 25/11 order date.
func kingkongPricingRows() [][]string {
	return [][]string{
		{"STT", "Mã hàng", "TÊN SẢN PHẨM", "ĐƠN GIÁ", "SĐBS\n08/10-31/12", "CTKM Q3", "CTKM T4\n01/04-30/04", "CTKM\n14/01-16/02", "KM Tháng 11\n19/11-31/12", "KM Tháng 11\n06/11-30/11"},
		{"", "", "", "", "", "", "", "", "", ""},
		{"10", "TP30886_02", "Nước giặt xả Blue Đậm đặc Hương Nước hoa túi 3,6L", "148.673", "Mua 1 tặng 1 nước giặt Blue 2,1L cùng loại ", "Mua 1 tặng 1 túi 2.1L bó kèm", "Mua 1 tặng 1 túi 2.1L bó kèm", "", "", "Giảm 15% Tặng túi 2.1L cùng loại"},
		{"11", "TP30879_02", "Nước giặt xả Blue Đậm đặc Hương Thảo Mộc túi 3.6L", "148.673", "Mua 1 tặng 1 nước giặt Blue 2,1L cùng loại ", "Mua 1 tặng 1 túi 2.1L bó kèm", "Mua 1 tặng 1 túi 2.1L bó kèm", "", "", "Giảm 15% Tặng túi 2.1L cùng loại"},
		{"13", "TP30329_02", "Nước giặt xả Blue Đậm đặc Hương Nước hoa túi 2,1L", "100.455", "", "", "Giảm 40%", "Giảm 35%", "Giảm 35%", ""},
		{"22", "TP31647", "Nước Rửa Chén Blue Phiên Bản Không Mùi 3.2L (QC *4)", "73.545", "Mua 1 NRC  tặng 1 nước rửa chén 2,1L", "Mua 1 tặng 1 nước rửa chén 2,1L", "Mua 1 tặng 1 túi nrc 2.1L", "", "", "Tặng túi gạo 2.1L"},
		{"23", "TP31630", "Nước Rửa Chén Blue Chiết Xuất Chanh  3.2L (QC *4)", "73.545", "Mua 1 NRC  tặng 1 nước rửa chén 2,1L", "Mua 1 tặng 1 nước rửa chén 2,1L", "Mua 1 tặng 1 túi nrc 2.1L", "", "", "Tặng túi gạo 2.1L"},
	}
}

func kingkongTestProcessor(t *testing.T, customerRows ...[]interface{}) (*RealProcessor, string) {
	t.Helper()
	data, err := os.ReadFile("productdata/testdata/data.xlsx")
	if err != nil {
		t.Fatalf("failed reading productdata fixture: %v", err)
	}
	dataPath := filepath.Join(t.TempDir(), "data.xlsx")
	if err := os.WriteFile(dataPath, data, 0o644); err != nil {
		t.Fatalf("failed writing temp productdata: %v", err)
	}
	f, err := excelize.OpenFile(dataPath)
	if err != nil {
		t.Fatalf("failed opening temp productdata: %v", err)
	}
	appendRow := func(sheet string, values ...interface{}) {
		rows, err := f.GetRows(sheet)
		if err != nil {
			t.Fatalf("GetRows(%s): %v", sheet, err)
		}
		cell, _ := excelize.CoordinatesToCellName(1, len(rows)+1)
		if err := f.SetSheetRow(sheet, cell, &values); err != nil {
			t.Fatalf("SetSheetRow(%s): %v", sheet, err)
		}
	}
	for _, row := range customerRows {
		appendRow("MaKH", row...)
	}
	appendRow("SanPham", "TP31647", "Nước rửa chén Blue Không Mùi túi 3.2L (QC*4)", 3.48, 4, nil, nil, nil, nil, nil, nil, "8936156731647")
	appendRow("SanPham", "TP31630", "Nước rửa chén Blue hương Chanh túi 3.2L (QC*4)", 3.48, 4, nil, nil, nil, nil, nil, nil, "8936156731630")
	appendRow("SanPham", "TP30879_02", "Nước giặt xả Blue Đậm đặc Hương Thảo Mộc túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730879")
	appendRow("SanPham", "TP30886_02", "Nước giặt xả Blue Đậm đặc Hương Nước Hoa túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730886")
	appendRow("SanPham", "TP30329_02", "Nước giặt xả Blue Đậm đặc Hương Nước Hoa túi 2.1L", 2.3, 8, nil, nil, nil, nil, nil, nil, "8936156730329")
	if err := f.Save(); err != nil {
		t.Fatalf("failed saving temp productdata: %v", err)
	}
	f.Close()

	store, err := productdata.Load(dataPath)
	if err != nil {
		t.Fatalf("Load productdata failed: %v", err)
	}
	excelPath := copyTestWorkbookForProcessor(t)
	return &RealProcessor{
		Store:     store,
		Pricing:   &fixturePricingSource{index: pricing.ParseIndex(kingkongPricingRows())},
		ExcelPath: excelPath,
	}, excelPath
}

func processKingkongRealOrder(t *testing.T, rp *RealProcessor) OrderRow {
	t.Helper()
	rows, err := rp.Process(context.Background(), filepath.Join("kingkong", "testdata", "OS260309442.xlsx"))
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1: %+v", len(rows), rows)
	}
	return rows[0]
}

func TestRealProcessor_ProcessesRealKingkongOrder(t *testing.T) {
	rp, excelPath := kingkongTestProcessor(t, []interface{}{"KingKong", "KINGKONG", "MN_MT_KINGKONG", ""})
	row := processKingkongRealOrder(t, rp)

	if row.StatusKind != StatusKindDone {
		t.Fatalf("StatusKind = %q (%s), want %q\nlog: %s", row.StatusKind, row.Status, StatusKindDone, strings.Join(row.SkuLog, "\n"))
	}
	if row.System != "KingKong" || row.MaKhachHang != "MN_MT_KINGKONG" || row.PO != "OS260309442" {
		t.Errorf("System/MaKhachHang/PO = %q/%q/%q", row.System, row.MaKhachHang, row.PO)
	}
	if row.EntryDate != "25/11/2026" || row.CancelDate != "25/11/2026" || row.ShipTo != "KINGKONGMART AN THỚI, An Thới" {
		t.Errorf("EntryDate/CancelDate/ShipTo = %q/%q/%q", row.EntryDate, row.CancelDate, row.ShipTo)
	}
	// Σ quantity × "Đơn giá" before VAT: 4,640,217.5.
	if row.DonGia != "4640218" {
		t.Errorf("DonGia = %q, want 4640218", row.DonGia)
	}

	f, err := excelize.OpenFile(excelPath)
	if err != nil {
		t.Fatalf("failed reopening workbook: %v", err)
	}
	defer f.Close()
	want := map[string]string{
		"A9": "25/11/2026", "B9": "ĐĐHKINGKONG-OS260309442", "D9": "25/11/2026", "G9": "MN_MT_KINGKONG",
		"V9": "LA_KHO2026", "AJ9": "MT_MN", "AM9": "LA",
		"Q10": "TP31647", "X10": "24",
	}
	for cell, w := range want {
		if got, _ := f.GetCellValue("Don dat hang", cell); got != w {
			t.Errorf("%s = %q, want %q", cell, got, w)
		}
	}
	t.Logf("sku log:\n%s\npromo items: %+v", strings.Join(row.SkuLog, "\n"), row.PromoItems)

	key := misapush.RouteKey(row.System, row.MaKhachHang, row.ShipTo)
	if branch := misapush.Lookup(misapush.SeedRouting(), key); branch != misapush.BranchHTLA {
		t.Errorf("routing key %q resolves to branch %q, want %q", key, branch, misapush.BranchHTLA)
	}
}

// A row keyed by the delivery warehouse beats the chain's first row.
func TestRealProcessor_PrefersAKingkongWarehouseRow(t *testing.T) {
	rp, _ := kingkongTestProcessor(t,
		[]interface{}{"KingKong", "KINGKONG", "MN_MT_KINGKONG", ""},
		[]interface{}{"KingKong", "KINGKONGMART AN THỚI", "MN_MT_KKANTHOI", ""},
	)
	row := processKingkongRealOrder(t, rp)
	if row.MaKhachHang != "MN_MT_KKANTHOI" {
		t.Fatalf("MaKhachHang = %q (%s), want the warehouse row's code", row.MaKhachHang, row.Status)
	}
}

func TestRealProcessor_FailsKingkongWithoutACustomerRow(t *testing.T) {
	rp, _ := kingkongTestProcessor(t)
	row := processKingkongRealOrder(t, rp)
	if row.StatusKind != StatusKindFailed || !strings.Contains(row.Status, "MAKH") || row.PO != "OS260309442" {
		t.Fatalf("row = %+v, want a failed row naming MAKH", row)
	}
}
