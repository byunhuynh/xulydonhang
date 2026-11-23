package processing

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"order-processor/internal/misapush"
	"order-processor/internal/processing/pricing"
	"order-processor/internal/processing/productdata"
)

// mrdiyPricingRows mirrors the live MR.DIY ("DIY") price tab: list
// prices with the thousands dot, a campaign column whose 38% carries a
// 10+1 gift, and a year-round 38% column.
func mrdiyPricingRows() [][]string {
	return [][]string{
		{"NO", "Mã hàng", "TÊN SẢN PHẨM", "ĐƠN GIÁ", "15/07-30/09", "01/01-01/12"},
		{"16", "TP30671", "BỘT TẨY LỒNG MÁY GIẶT 450G", "37.091", "38% 10+1 {KM Giao rời - Che barcode}", ""},
		{"18", "HH00138", "CHAI THẢ TOILET BLUE 180G HOA", "38.500", "38% 12+1 {KM Giao rời - Che barcode}", ""},
		{"", "TP32279_02", "Nước lau kính Blue 560ml Hương Ngàn hoa", "19.364", "", "38%"},
		{"", "TP32118", "Nước giặt đồ lót Blue chai 510ml", "130.591", "", "38%"},
	}
}

// mrdiyTestProcessor builds a processor over the shared data.xlsx
// fixture plus the four products of PO 0000023458, mapped by barcode
// (TP32118 only by its MR.DIY PLU, to cover the PLU fallback).
func mrdiyTestProcessor(t *testing.T, customerRow bool) (*RealProcessor, string) {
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
	if customerRow {
		appendRow("MaKH", "MR.DIY", "MRDIY", "MN_MT_MRDIY_SHEET", "")
	}
	appendRow("SanPham", "TP30671", "Bột tẩy lồng Smile Mom 450g", 0.5, 20, nil, nil, nil, nil, nil, nil, "8936156730671")
	appendRow("SanPham", "HH00138", "Chai tẩy vệ sinh toilet Chung Blue 180g", 0.42, 24, nil, nil, nil, nil, nil, nil, "8809174900138")
	appendRow("SanPham", "TP32279_02", "Nước lau kính Blue 560ml Hương Ngàn hoa", 0.56, 12, nil, nil, nil, nil, nil, nil, "8936156732279")
	appendRow("SanPham", "TP32118", "Nước giặt đồ lót Blue chai 510ml", 0.51, 12, nil, nil, nil, nil, nil, nil, nil, nil, nil, "3201891")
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
		Pricing:   &fixturePricingSource{index: pricing.ParseIndex(mrdiyPricingRows())},
		ExcelPath: excelPath,
	}, excelPath
}

func processMrdiyRealOrder(t *testing.T, rp *RealProcessor, name string) OrderRow {
	t.Helper()
	rows, err := rp.Process(context.Background(), filepath.Join("mrdiy", "testdata", "realpdfs", name))
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1: %+v", len(rows), rows)
	}
	return rows[0]
}

func TestRealProcessor_ProcessesRealMrdiyOrder(t *testing.T) {
	rp, excelPath := mrdiyTestProcessor(t, false)
	row := processMrdiyRealOrder(t, rp, "PO_0000023458.pdf")

	if row.StatusKind != StatusKindDone {
		t.Fatalf("StatusKind = %q (%s), want %q\nlog: %s", row.StatusKind, row.Status, StatusKindDone, strings.Join(row.SkuLog, "\n"))
	}
	if row.System != "MR.DIY" || row.MaKhachHang != "MN_MT_MRDIY" || row.PO != "0000023458" {
		t.Errorf("System/MaKhachHang/PO = %q/%q/%q", row.System, row.MaKhachHang, row.PO)
	}
	if row.EntryDate != "15/09/2026" || row.CancelDate != "16/10/2026" {
		t.Errorf("EntryDate/CancelDate = %q/%q", row.EntryDate, row.CancelDate)
	}
	// The PO's own Subtotal VATABLE.
	if row.DonGia != "86163920" {
		t.Errorf("DonGia = %q, want 86163920", row.DonGia)
	}
	// 980 ÷ 10 and 960 ÷ 12 gift units from the 15/07-30/09 campaign.
	gifts := map[string]float64{}
	for _, p := range row.PromoItems {
		gifts[p.SKU] = p.Qty
	}
	if gifts["TP30671"] != 98 || gifts["HH00138"] != 80 || len(gifts) != 2 {
		t.Errorf("PromoItems = %+v, want TP30671×98 and HH00138×80", row.PromoItems)
	}

	f, err := excelize.OpenFile(excelPath)
	if err != nil {
		t.Fatalf("failed reopening workbook: %v", err)
	}
	defer f.Close()
	want := map[string]string{
		"A9": "15/09/2026", "B9": "ĐĐHMR.DIY-0000023458", "D9": "16/10/2026", "G9": "MN_MT_MRDIY",
		"V9": "LA_KHO2026", "AJ9": "MT_MN", "AM9": "LA",
		"Q10": "TP30671", "X10": "980",
	}
	for cell, w := range want {
		if got, _ := f.GetCellValue("Don dat hang", cell); got != w {
			t.Errorf("%s = %q, want %q", cell, got, w)
		}
	}
	var skus []string
	for r := 10; r <= 15; r++ {
		v, _ := f.GetCellValue("Don dat hang", "Q"+strconv.Itoa(r))
		skus = append(skus, v)
	}
	if !strings.Contains(strings.Join(skus, ","), "TP32118") {
		t.Errorf("SKUs %v: TP32118 should resolve through its MR.DIY PLU 3201891", skus)
	}

	key := misapush.RouteKey(row.System, row.MaKhachHang, row.ShipTo)
	if branch := misapush.Lookup(misapush.SeedRouting(), key); branch != misapush.BranchHTLA {
		t.Errorf("routing key %q resolves to branch %q, want %q", key, branch, misapush.BranchHTLA)
	}
}

// PO 0000021183 prints M/D/YYYY dates.
func TestRealProcessor_ReadsMonthFirstMrdiyDates(t *testing.T) {
	rp, _ := mrdiyTestProcessor(t, false)
	row := processMrdiyRealOrder(t, rp, "PO_0000021183.pdf")
	if row.EntryDate != "22/06/2026" || row.CancelDate != "17/07/2026" {
		t.Fatalf("EntryDate/CancelDate = %q/%q, want 22/06/2026 and 17/07/2026 (%s)", row.EntryDate, row.CancelDate, row.Status)
	}
}

// The revised PO lowered the glass cleaner to 10,684 against 19,364 −38%.
func TestRealProcessor_FlagsTheRevisedMrdiyPrice(t *testing.T) {
	rp, _ := mrdiyTestProcessor(t, false)
	row := processMrdiyRealOrder(t, rp, "PO_0000023458_v2.pdf")
	if row.StatusKind != StatusKindWarning || row.PriceMismatchCount != 1 || row.PriceMismatchDetails[0].SKU != "TP32279_02" {
		t.Fatalf("StatusKind = %q (%s), mismatches = %+v, want only TP32279_02", row.StatusKind, row.Status, row.PriceMismatchDetails)
	}
}

func TestRealProcessor_PrefersAMrdiyCustomerRowInTheSheet(t *testing.T) {
	rp, _ := mrdiyTestProcessor(t, true)
	row := processMrdiyRealOrder(t, rp, "PO_0000023458.pdf")
	if row.MaKhachHang != "MN_MT_MRDIY_SHEET" {
		t.Fatalf("MaKhachHang = %q, want the MaKH row's code", row.MaKhachHang)
	}
}
