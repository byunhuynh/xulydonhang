package farmer

import (
	"reflect"
	"testing"
)

// Chữ trích thật từ PO-125160 (10/12/2026), cắt bớt phần cuối.
const realPage = `CÔNG TY TNHH THƯƠNG MẠI LARIA - FARMERS' MARKET
ĐƠN MUA HÀNG
Địa chỉ giao hàng: 204 Nơ Trang Long, Phường Bình Thạnh, TP.HCMVN
Mã số thuế: 0312461711                     Email nhận hóa đơn: ketoan@farmersmarket.vn
Mã NCC:V0001626
Tên NCC:CÔNG TY TNHH TMDV XNK HÀ THÀNH
Số hiệu chứng từ: PO-125160 Số ĐT NCC:
Ngày chứng từ:  10/12/2026
Ngày giao hàng: 10/12/2026
Ghi chú:  
Chi nhánh yêu cầu:  DC01 - Nơ Trang Long, 204 Nơ Trang Long, Phường Bình Thạnh, TP.HCMVN
Kho:
Đơn giá chưa  Chiết  Đơn giá chưa  Thành tiền chưa 
Số  VAT
STT Internal Code Barcode/PLU Mặt hàng DVT VAT khấu VAT sau chiết  VAT Hạn SD
lượng (%)
(VND) (%) khấu (VND) (VND)
1 I0016051 8936156730879 Nước giặt xả đậm đặc Blue hương Thảo mộc 3.6 l 48,00 Túi 148.750,00 0,00  148.750,00 10,00 7.140.000,00
2 I0016052 8936156730886 Nước giặt xả đậm đặc Blue hương Nước hoa 3.6 l 48,00 Túi 148.750,00 0,00  148.750,00 10,00 7.140.000,00
3 I0016053 8936156730985 Nước giặt Blue Deep Clean hương Thanh xuân 3.6 l 48,00 Túi 159.200,00 0,00  159.200,00 10,00 7.641.600,00
4 I0016054 8936156730992 Nước giặt Blue Deep Clean hương Phấn Hồng 3.6 l 48,00 Túi 159.200,00 0,00  159.200,00 10,00 7.641.600,00
TỔNG CỘNG TRƯỚC THUẾ VAT
 29,563,200.00 
CHIẾT KHẤU ĐƠN HÀNG 0,00  (%) 0,00
`

func TestParseOrderInfo(t *testing.T) {
	info, ok := ParseOrderInfo(realPage)
	want := OrderInfo{
		PONumber: "PO-125160", EntryDate: "10/12/2026", ShipDate: "10/12/2026",
		Branch:     "DC01 - Nơ Trang Long, 204 Nơ Trang Long, Phường Bình Thạnh, TP.HCMVN",
		BranchCode: "DC01",
	}
	if !ok || info != want {
		t.Fatalf("ParseOrderInfo = %+v, %v\nwant %+v", info, ok, want)
	}
	if !IsFarmer(realPage) {
		t.Error("IsFarmer = false on a real Farmer PO")
	}
}

func TestExtractProducts(t *testing.T) {
	got := ExtractProducts(realPage)
	want := []Product{
		{"8936156730879", "Nước giặt xả đậm đặc Blue hương Thảo mộc 3.6 l", 48, 148750, 7140000},
		{"8936156730886", "Nước giặt xả đậm đặc Blue hương Nước hoa 3.6 l", 48, 148750, 7140000},
		{"8936156730985", "Nước giặt Blue Deep Clean hương Thanh xuân 3.6 l", 48, 159200, 7641600},
		{"8936156730992", "Nước giặt Blue Deep Clean hương Phấn Hồng 3.6 l", 48, 159200, 7641600},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractProducts =\n%+v\nwant\n%+v", got, want)
	}
	if total, ok := TotalBeforeVAT(realPage); !ok || total != 29563200 {
		t.Errorf("TotalBeforeVAT = %v, %v; want 29563200", total, ok)
	}
}

// Tên hàng dài bị ngắt xuống dòng vẫn phải đọc được.
func TestExtractProducts_WrappedName(t *testing.T) {
	page := "(VND) (%) khấu (VND) (VND)\n1 I0016051 8936156730879 Nước giặt xả đậm đặc Blue\nhương Thảo mộc 3.6 l 12,00 Túi 1.148.750,50 5,00  148.750,00 8,00 1.785.000,00\nTỔNG CỘNG TRƯỚC THUẾ VAT\n1.785.000,00\n"
	got := ExtractProducts(page)
	if len(got) != 1 || got[0].Name != "Nước giặt xả đậm đặc Blue hương Thảo mộc 3.6 l" || got[0].Qty != 12 || got[0].UnitPrice != 148750 {
		t.Fatalf("ExtractProducts = %+v", got)
	}
	if total, _ := TotalBeforeVAT(page); total != 1785000 {
		t.Errorf("TotalBeforeVAT VN format = %v", total)
	}
}
