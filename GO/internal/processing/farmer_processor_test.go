package processing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"order-processor/internal/processing/pricing"
	"order-processor/internal/processing/productdata"
)

// farmerPricingRows là tab FARMER giả định cho 4 mã của PO-125160 (tab
// thật chưa có trong file giá lúc viết): giá niêm yết trùng giá trên PO.
func farmerPricingRows() [][]string {
	return [][]string{
		{"STT", "Mã hàng", "TÊN SẢN PHẨM", "ĐƠN GIÁ"},
		{"", "", "", ""},
		{"1", "TP30879_02", "Nước giặt xả Blue Đậm đặc Hương Thảo Mộc túi 3.6L", "148.750"},
		{"2", "TP30886_02", "Nước giặt xả Blue Đậm đặc Hương Nước hoa túi 3.6L", "148.750"},
		{"3", "TP30985_02", "Nước giặt Blue Deep Clean hương Thanh xuân 3.6L", "159.200"},
		{"4", "TP30992_02", "Nước giặt Blue Deep Clean hương Phấn Hồng 3.6L", "159.200"},
	}
}

type failingPricingSource struct{}

func (failingPricingSource) FetchIndex(string) (*pricing.Index, error) {
	return nil, errors.New("Không tìm thấy trang")
}

func farmerTestProcessor(t *testing.T, source PricingSource, customerRows ...[]interface{}) (*RealProcessor, string) {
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
	appendRow("SanPham", "TP30879_02", "Nước giặt xả Blue Đậm đặc Hương Thảo Mộc túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730879")
	appendRow("SanPham", "TP30886_02", "Nước giặt xả Blue Đậm đặc Hương Nước Hoa túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730886")
	appendRow("SanPham", "TP30985_02", "Nước giặt Blue Deep Clean hương Thanh xuân túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730985")
	appendRow("SanPham", "TP30992_02", "Nước giặt Blue Deep Clean hương Phấn Hồng túi 3.6L", 3.8, 4, nil, nil, nil, nil, nil, nil, "8936156730992")
	if err := f.Save(); err != nil {
		t.Fatalf("failed saving temp productdata: %v", err)
	}
	f.Close()

	store, err := productdata.Load(dataPath)
	if err != nil {
		t.Fatalf("Load productdata failed: %v", err)
	}
	excelPath := copyTestWorkbookForProcessor(t)
	return &RealProcessor{Store: store, Pricing: source, ExcelPath: excelPath}, excelPath
}

func processFarmerRealOrder(t *testing.T, rp *RealProcessor) OrderRow {
	t.Helper()
	rows, err := rp.Process(context.Background(), filepath.Join("farmer", "testdata", "PO-125160.pdf"))
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1: %+v", len(rows), rows)
	}
	return rows[0]
}

// Dòng MAKH thật ghi hệ thống là "Famer" (thiếu r).
var farmerMakhRow = []interface{}{"Famer", "FM06QT", "MN_MT_FMDC01", ""}

func TestRealProcessor_ProcessesRealFarmerOrder(t *testing.T) {
	rp, excelPath := farmerTestProcessor(t, &fixturePricingSource{index: pricing.ParseIndex(farmerPricingRows())}, farmerMakhRow)
	row := processFarmerRealOrder(t, rp)

	if row.StatusKind != StatusKindDone {
		t.Fatalf("StatusKind = %q (%s), want %q\nlog: %s", row.StatusKind, row.Status, StatusKindDone, strings.Join(row.SkuLog, "\n"))
	}
	if row.System != "Farmer" || row.MaKhachHang != "MN_MT_FMDC01" || row.PO != "PO-125160" {
		t.Errorf("System/MaKhachHang/PO = %q/%q/%q", row.System, row.MaKhachHang, row.PO)
	}
	if row.EntryDate != "10/12/2026" || row.CancelDate != "10/12/2026" || !strings.HasPrefix(row.ShipTo, "DC01 - Nơ Trang Long") {
		t.Errorf("EntryDate/CancelDate/ShipTo = %q/%q/%q", row.EntryDate, row.CancelDate, row.ShipTo)
	}
	if row.DonGia != "29563200" {
		t.Errorf("DonGia = %q, want 29563200", row.DonGia)
	}
	if row.TotalPackages != 48 {
		t.Errorf("TotalPackages = %d, want 48 (4 × 48 túi / QC 4)", row.TotalPackages)
	}

	f, err := excelize.OpenFile(excelPath)
	if err != nil {
		t.Fatalf("failed reopening workbook: %v", err)
	}
	defer f.Close()
	want := map[string]string{
		"A9": "10/12/2026", "B9": "ĐĐHFARMER-PO-125160", "D9": "10/12/2026", "G9": "MN_MT_FMDC01",
		"V9": "LA_KHO2026", "AE9": "8", "AJ9": "MT_MN", "AM9": "LA",
		"Q10": "TP30879_02", "X10": "48", "Q11": "TP30886_02", "Q12": "TP30985_02", "Q13": "TP30992_02",
	}
	for cell, expected := range want {
		got, _ := f.GetCellValue("Don dat hang", cell)
		if got != expected {
			t.Errorf("%s = %q, want %q", cell, got, expected)
		}
	}
	for _, c := range []string{"L9", "S9"} {
		if v, _ := f.GetCellValue("Don dat hang", c); !strings.HasPrefix(v, "FARMER PO-125160") {
			t.Errorf("%s = %q, want prefix FARMER PO-125160", c, v)
		}
	}
	if b14, _ := f.GetCellValue("Don dat hang", "B14"); b14 != "" {
		t.Errorf("B14 = %q, want empty (only 4 product rows)", b14)
	}
}

// Tab FARMER chưa có (gid chết): đơn vẫn ghi theo giá PO nhưng ở trạng
// thái cảnh báo, để không tự đẩy MISA khi chưa ai đối chiếu giá.
func TestRealProcessor_FarmerWithoutPriceTabWarnsAndKeepsPOPrice(t *testing.T) {
	rp, _ := farmerTestProcessor(t, failingPricingSource{}, farmerMakhRow)
	row := processFarmerRealOrder(t, rp)

	if row.StatusKind != StatusKindWarning {
		t.Fatalf("StatusKind = %q (%s), want %q", row.StatusKind, row.Status, StatusKindWarning)
	}
	if !strings.Contains(row.Status, "FARMER") {
		t.Errorf("Status = %q, want it to name the missing FARMER tab", row.Status)
	}
	if row.DonGia != "29563200" || row.PriceMismatchCount != 4 {
		t.Errorf("DonGia/PriceMismatchCount = %q/%d, want 29563200/4", row.DonGia, row.PriceMismatchCount)
	}
}

func TestRealProcessor_FarmerUnknownBranchFails(t *testing.T) {
	rp, _ := farmerTestProcessor(t, &fixturePricingSource{index: pricing.ParseIndex(farmerPricingRows())},
		[]interface{}{"Famer", "FM06QT", "MN_MT_FMDC09", ""})
	row := processFarmerRealOrder(t, rp)

	if row.StatusKind != StatusKindFailed || !strings.Contains(row.Status, "DC01") {
		t.Fatalf("StatusKind/Status = %q/%q, want failed naming branch DC01", row.StatusKind, row.Status)
	}
}
