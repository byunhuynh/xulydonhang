package kingkong

import (
	"path/filepath"
	"testing"
)

const realSample = "OS260309442.xlsx"

func TestIsWorkbook_RecognisesTheRealOrder(t *testing.T) {
	if !IsWorkbook(filepath.Join("testdata", realSample)) {
		t.Fatal("IsWorkbook = false for the real KingKong order")
	}
	if IsWorkbook(filepath.Join("testdata", "missing.xlsx")) {
		t.Error("IsWorkbook = true for a file that does not exist")
	}
}

func TestLoadWorkbook_ReadsTheRealOrder(t *testing.T) {
	order, err := LoadWorkbook(filepath.Join("testdata", realSample))
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}
	if order.PONumber != "OS260309442" || order.EntryDate != "25/11/2026" || order.ExpectedDate != "" {
		t.Errorf("PO/EntryDate/ExpectedDate = %q/%q/%q", order.PONumber, order.EntryDate, order.ExpectedDate)
	}
	if order.Warehouse != "KINGKONGMART AN THỚI" || order.WarehouseAddress != "An Thới" {
		t.Errorf("Warehouse/Address = %q/%q", order.Warehouse, order.WarehouseAddress)
	}
	if order.InvoiceName != "CÔNG TY TNHH KINGKONG PQ" || order.TaxCode != "1702329333" || order.Buyer != "Công ty KingKong PQ" {
		t.Errorf("InvoiceName/TaxCode/Buyer = %q/%q/%q", order.InvoiceName, order.TaxCode, order.Buyer)
	}
	want := []Line{
		{Barcode: "8936156731647", Qty: 24, Price: 73545, VATPercent: 8, Total: 1906286},
		{Barcode: "8936156731630", Qty: 10, Price: 73545, VATPercent: 8, Total: 794286},
		{Barcode: "8936156730879", Qty: 5, Price: 148673, VATPercent: 8, Total: 802834},
		{Barcode: "8936156730886", Qty: 5, Price: 148673, VATPercent: 8, Total: 802834},
		{Barcode: "8936156730329", Qty: 10, Price: 65295.75, VATPercent: 8, Total: 705194},
	}
	if len(order.Lines) != len(want) {
		t.Fatalf("len(Lines) = %d, want %d: %+v", len(order.Lines), len(want), order.Lines)
	}
	for i, w := range want {
		got := order.Lines[i]
		if got.Barcode != w.Barcode || got.Qty != w.Qty || got.Price != w.Price || got.VATPercent != w.VATPercent || got.Total != w.Total {
			t.Errorf("Lines[%d] = %+v, want %+v", i, got, w)
		}
		if got.Unit != "Túi" || got.Name == "" {
			t.Errorf("Lines[%d] unit/name = %q/%q", i, got.Unit, got.Name)
		}
	}
	if !order.HasGoodsTotal || order.GoodsTotal != 4640216.6 || order.Discount != 0 || !order.HasPayable || order.Payable != 5011434 {
		t.Errorf("GoodsTotal/Discount/Payable = %v(%v)/%v/%v(%v)", order.GoodsTotal, order.HasGoodsTotal, order.Discount, order.Payable, order.HasPayable)
	}
}

// The delivery date is taken when the buyer fills it in.
func TestParseRows_ReadsAnExpectedDate(t *testing.T) {
	rows := [][]string{
		{"", "", "", "KINGKONG MART"},
		{"", "", "", "PHIẾU ĐẶT NHẬP HÀNG"},
		{"", "", "", "Mã phiếu: OS1"},
		{"", "", "", "Ngày: 3/12/2026 09:00"},
		{"Ngày nhập dự kiến", "", "", "", ":", "05/12/2026"},
		{"STT", "Ảnh", "", "Mã hàng", "", "", "", "Sản phẩm", "", "", "Số lượng", "ĐVT", "Đơn giá", "Thuế suất (%)", "Tiền thuế", "", "", "Thành tiền"},
		{"1", "", "", "8936156731647", "", "", "", "x", "", "", "2", "Túi", "100", "8", "16", "", "", "216"},
		{"Thuế suất", "", "", "", "", "", "", "", "", "Tổng tiền hàng", "", "", "", "", "200"},
	}
	if !looksLikeOrder(rows) {
		t.Fatal("looksLikeOrder = false")
	}
	order, err := parseRows(rows)
	if err != nil {
		t.Fatalf("parseRows: %v", err)
	}
	if order.EntryDate != "03/12/2026" || order.ExpectedDate != "05/12/2026" || len(order.Lines) != 1 || order.GoodsTotal != 200 {
		t.Errorf("order = %+v", order)
	}
}
