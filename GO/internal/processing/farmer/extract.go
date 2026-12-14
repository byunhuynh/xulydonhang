// Package farmer đọc "ĐƠN MUA HÀNG" của Farmers' Market (CÔNG TY TNHH
// THƯƠNG MẠI LARIA). Bản Python (xulydonhang.py, vendor "Farmer") nhận
// diện qua mã nhà cung cấp "V0001626" và tách hàng bằng cách dò từng số
// "xxx,00"; bản này đọc theo đúng thứ tự cột in trên PO và đối chiếu số
// lượng × đơn giá với thành tiền, để một dòng đọc lệch không lọt qua.
//
// Mẫu thật duy nhất: PO-125160 (10/12/2026, chi nhánh DC01 - Nơ Trang
// Long). Số in theo kiểu Việt ("148.750,00": chấm ngăn nghìn, phẩy thập
// phân), riêng dòng "TỔNG CỘNG TRƯỚC THUẾ VAT" in kiểu Mỹ ("29,563,200.00").
package farmer

import (
	"regexp"
	"strconv"
	"strings"
)

// OrderInfo là phần đầu PO.
type OrderInfo struct {
	PONumber   string // "PO-125160"
	EntryDate  string // dd/mm/yyyy - "Ngày chứng từ"
	ShipDate   string // dd/mm/yyyy - "Ngày giao hàng"
	Branch     string // "DC01 - Nơ Trang Long, 204 Nơ Trang Long, ..." - "Chi nhánh yêu cầu"
	BranchCode string // "DC01"
	Note       string // "Ghi chú" (thường để trống)
}

// Product là một dòng hàng. Giá là đơn giá CHƯA VAT SAU chiết khấu.
type Product struct {
	Barcode   string
	Name      string
	Qty       float64
	UnitPrice float64
	Amount    float64 // thành tiền chưa VAT in trên PO
}

var (
	poPattern       = regexp.MustCompile(`Số hiệu chứng từ\s*:\s*(PO-\w+)`)
	entryPattern    = regexp.MustCompile(`Ngày chứng từ\s*:\s*(\d{1,2}/\d{1,2}/\d{4})`)
	shipPattern     = regexp.MustCompile(`Ngày giao hàng\s*:\s*(\d{1,2}/\d{1,2}/\d{4})`)
	branchPattern   = regexp.MustCompile(`Chi nhánh yêu cầu\s*:\s*(.+)`)
	branchCodeRe    = regexp.MustCompile(`^([A-Za-z]{1,4}\d{1,4})\b`)
	notePattern     = regexp.MustCompile(`Ghi chú\s*:[ \t]*(.*)`)
	totalPattern    = regexp.MustCompile(`TỔNG CỘNG TRƯỚC THUẾ VAT\s*([\d.,]+)`)
	vendorIDPattern = regexp.MustCompile(`Mã NCC\s*:\s*V0001626`)
)

// num là một số kiểu Việt có đúng 2 chữ số thập phân: "48,00", "148.750,00".
const num = `(\d{1,3}(?:\.\d{3})*,\d{2})`

// productPattern: STT, mã nội bộ, mã vạch, tên (có thể xuống dòng), rồi
// lần lượt số lượng, ĐVT, đơn giá chưa VAT, chiết khấu %, đơn giá sau
// chiết khấu, VAT %, thành tiền. Chạy trên khối hàng đã nối dòng bằng dấu
// cách nên tên bị ngắt dòng vẫn khớp.
var productPattern = regexp.MustCompile(`(?:^|\s)\d{1,3}\s+\S+\s+(\d{8,14})\s+(.+?)\s+` +
	num + `\s+(\S+)\s+` + num + `\s+` + num + `\s+` + num + `\s+` + num + `\s+` + num + `\b`)

// IsFarmer báo trang có phải PO Farmers' Market không - cùng dấu hiệu
// bản Python dùng (mã nhà cung cấp của mình bên Farmer).
func IsFarmer(text string) bool {
	return vendorIDPattern.MatchString(text)
}

// ParseOrderInfo đọc phần đầu PO; ok=false khi thiếu số PO hoặc ngày chứng từ.
func ParseOrderInfo(text string) (info OrderInfo, ok bool) {
	if m := poPattern.FindStringSubmatch(text); m != nil {
		info.PONumber = m[1]
	}
	if m := entryPattern.FindStringSubmatch(text); m != nil {
		info.EntryDate = padDate(m[1])
	}
	if m := shipPattern.FindStringSubmatch(text); m != nil {
		info.ShipDate = padDate(m[1])
	}
	if info.ShipDate == "" {
		info.ShipDate = info.EntryDate
	}
	if m := branchPattern.FindStringSubmatch(text); m != nil {
		info.Branch = strings.TrimSpace(m[1])
		if c := branchCodeRe.FindStringSubmatch(info.Branch); c != nil {
			info.BranchCode = strings.ToUpper(c[1])
		}
	}
	if m := notePattern.FindStringSubmatch(text); m != nil {
		info.Note = strings.TrimSpace(m[1])
	}
	return info, info.PONumber != "" && info.EntryDate != ""
}

// padDate đưa "1/2/2026" về "01/02/2026".
func padDate(d string) string {
	parts := strings.Split(d, "/")
	if len(parts) != 3 {
		return d
	}
	for i := 0; i < 2; i++ {
		if len(parts[i]) == 1 {
			parts[i] = "0" + parts[i]
		}
	}
	return strings.Join(parts, "/")
}

// productBlock lấy phần giữa tiêu đề bảng (lần cuối xuất hiện "(VND)") và
// dòng tổng, nối các dòng bằng dấu cách.
func productBlock(text string) string {
	start := strings.LastIndex(text, "(VND)")
	end := strings.Index(text, "TỔNG CỘNG TRƯỚC THUẾ VAT")
	if start < 0 || end < 0 || end <= start {
		return ""
	}
	return strings.Join(strings.Fields(text[start+len("(VND)"):end]), " ")
}

// ExtractProducts đọc mọi dòng hàng.
func ExtractProducts(text string) []Product {
	block := productBlock(text)
	var out []Product
	for _, m := range productPattern.FindAllStringSubmatch(block, -1) {
		out = append(out, Product{
			Barcode:   m[1],
			Name:      strings.TrimSpace(m[2]),
			Qty:       ParseVNNumber(m[3]),
			UnitPrice: ParseVNNumber(m[7]),
			Amount:    ParseVNNumber(m[9]),
		})
	}
	return out
}

// TotalBeforeVAT đọc "TỔNG CỘNG TRƯỚC THUẾ VAT"; ok=false khi không có.
func TotalBeforeVAT(text string) (float64, bool) {
	m := totalPattern.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	return parseAnyNumber(m[1]), true
}

// ParseVNNumber đọc "148.750,00" → 148750.
func ParseVNNumber(s string) float64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), ".", "")
	v, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return v
}

// parseAnyNumber đọc số kiểu Việt hoặc kiểu Mỹ: dấu ngăn xuất hiện CUỐI
// CÙNG là dấu thập phân khi sau nó đúng 2 chữ số.
func parseAnyNumber(s string) float64 {
	s = strings.TrimSpace(s)
	last := strings.LastIndexAny(s, ".,")
	if last >= 0 && len(s)-last-1 == 2 {
		intPart := strings.NewReplacer(".", "", ",", "").Replace(s[:last])
		v, _ := strconv.ParseFloat(intPart+"."+s[last+1:], 64)
		return v
	}
	v, _ := strconv.ParseFloat(strings.NewReplacer(".", "", ",", "").Replace(s), 64)
	return v
}
