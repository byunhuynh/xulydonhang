package winmart

import (
	"strings"
	"testing"
)

func TestParseOrderInfo_ExtractsPONumberDatesAndNote(t *testing.T) {
	text := "header\n" +
		"Ngày đặt hàng (PO date)\n07.31.2026\n" +
		"Số đơn hàng (PO No.)\n4194002858\n" +
		"Ngày giao (Delivery Date)\n08.08.2026\n" +
		"Ghi chú\nNguyễn Quang Phi_0396035541\nphinq@winmart.m\nNhà cung cấp (Supplier): 0002011398\nfooter"
	po, entry, cancel, note, ok := ParseOrderInfo(text)
	if !ok {
		t.Fatal("ParseOrderInfo: no match, want match")
	}
	if po != "4194002858" {
		t.Fatalf("po = %q, want %q", po, "4194002858")
	}
	if entry != "07/31/2026" {
		t.Fatalf("entry = %q, want %q (dots converted to slashes, no reordering)", entry, "07/31/2026")
	}
	if cancel != "08/08/2026" {
		t.Fatalf("cancel = %q, want %q", cancel, "08/08/2026")
	}
	// The Ghi chú block has TWO lines before the supplier marker
	// ("Nguyễn Quang Phi_0396035541" and "phinq@winmart.m") -- Python's
	// .splitlines()[:-1] drops the LAST one ("phinq@winmart.m"), so only
	// the first line survives into the joined note. This matches the
	// real sample PDF's actual behavior (confirmed during planning: the
	// real file's note field renders as "Nguyễn Quang
	// Phi_0396035541_phinq@winmart.m" as raw PDF text on what is
	// apparently 2 logical lines in the extracted text, and Python's
	// real output drops the trailing one).
	if note != "Nguyễn Quang Phi_0396035541" {
		t.Fatalf("note = %q, want %q", note, "Nguyễn Quang Phi_0396035541")
	}
}

func TestParseOrderInfo_MissingPOMarkerReturnsFalse(t *testing.T) {
	_, _, _, _, ok := ParseOrderInfo("no PO marker anywhere in this text")
	if ok {
		t.Fatal("ParseOrderInfo: matched, want no match")
	}
}

func TestParseOrderInfo_NoteWithMultipleLinesIsJoinedWithSpaces(t *testing.T) {
	text := "Ngày đặt hàng (PO date)\n07.31.2026\n" +
		"Số đơn hàng (PO No.)\n4194002858\n" +
		"Ngày giao (Delivery Date)\n08.08.2026\n" +
		"Ghi chú\nline one\nline two\nline three\nNhà cung cấp (Supplier): 0002011398\n"
	_, _, _, note, ok := ParseOrderInfo(text)
	if !ok {
		t.Fatal("ParseOrderInfo: no match, want match")
	}
	// 3 lines before the marker ("line one", "line two", "line three");
	// .splitlines()[:-1] drops "line three", leaving "line one"+"line two"
	// joined with a space -- this is the test that actually exercises
	// the multi-surviving-line join behavior (the previous test only
	// ever has exactly 1 surviving line after the drop).
	if note != "line one line two" {
		t.Fatalf("note = %q, want %q", note, "line one line two")
	}
}

// Winmart also issues orders under supplier code 0002011974 (the second
// code vendor.Identify accepts); the note must stop at that marker too.
func TestParseOrderInfo_NoteStopsAtSecondSupplierCode(t *testing.T) {
	text := "Ngày đặt hàng (PO date)\n07.31.2026\n" +
		"Số đơn hàng (PO No.)\n4194002858\n" +
		"Ngày giao (Delivery Date)\n08.08.2026\n" +
		"Ghi chú\nline one\nline two\nline three\nNhà cung cấp (Supplier): 0002011974\n"
	_, _, _, note, ok := ParseOrderInfo(text)
	if !ok {
		t.Fatal("ParseOrderInfo: no match, want match")
	}
	if note != "line one line two" {
		t.Fatalf("note = %q, want %q", note, "line one line two")
	}
}

func TestParseDeliveryAddress_JoinsLinesFilteringWMPlusDuplicates(t *testing.T) {
	text := "header\n" +
		"Địa chỉ giao hàng (Delivery Address)\n" +
		"1357-WMT_AMBIENT_HAIPHONG\n" +
		"1357-WMT_AMBIENT_HAIPHONG Lô CN4.1L\n" +
		"Khu Công Nghiệp Đình Vũ\n" +
		"Thông tin đơn hàng (Information)\n" +
		"footer"
	got, ok := ParseDeliveryAddress(text)
	if !ok {
		t.Fatal("ParseDeliveryAddress: no match, want match")
	}
	// The 2nd line contains "WM+"? No -- it contains "WMT_AMBIENT" not
	// "WM+". Use a case that actually has the literal "WM+" duplicate
	// marker the real Python filters on, per xulydonhang.py:9032's
	// comment example ("6863 - WM+ HCM 60 Liên khu 10-11"):
	want := "1357-WMT_AMBIENT_HAIPHONG - 1357-WMT_AMBIENT_HAIPHONG Lô CN4.1L Khu Công Nghiệp Đình Vũ"
	if got != want {
		t.Fatalf("ParseDeliveryAddress = %q, want %q", got, want)
	}
}

func TestParseDeliveryAddress_FiltersWMPlusDuplicateLines(t *testing.T) {
	text := "Địa chỉ giao hàng (Delivery Address)\n" +
		"6863\n" +
		"Real address line one\n" +
		"6863 - WM+ HCM 60 Liên khu 10-11\n" +
		"Real address line two\n" +
		"Thông tin đơn hàng (Information)\n"
	got, ok := ParseDeliveryAddress(text)
	if !ok {
		t.Fatal("ParseDeliveryAddress: no match, want match")
	}
	want := "6863 - Real address line one Real address line two"
	if got != want {
		t.Fatalf("ParseDeliveryAddress = %q, want %q (the WM+ line must be filtered out)", got, want)
	}
}

func TestParseDeliveryAddress_NoMarkerReturnsFalse(t *testing.T) {
	if _, ok := ParseDeliveryAddress("no delivery address marker here"); ok {
		t.Fatal("ParseDeliveryAddress: matched, want no match")
	}
}

func TestParseFuzzyMatchAddress_FindsBlockAfterWincommerceMarker(t *testing.T) {
	text := "header\n" +
		"TỔNG HỢP\n" +
		"WINCOMMERCE\n" +
		"Khu trung tâm thương mại Vincom Lê Thánh Tông\n" +
		"Số 5 Đường Lê Thánh Tông\n" +
		"MST: 0100109106\n" +
		"footer"
	got, ok := ParseFuzzyMatchAddress(text)
	if !ok {
		t.Fatal("ParseFuzzyMatchAddress: no match, want match")
	}
	// The anchor is the "TỔNG HỢP" line (idx=i, matching Python's real
	// `idx = i` -- NOT i+1), so collection starts at idx+1, which is the
	// "WINCOMMERCE" line itself -- it IS included in the collected
	// block, unlike what an earlier (incorrect) version of this test
	// assumed. Verified by hand-tracing real xulydonhang.py:9068-9083.
	want := "WINCOMMERCE Khu trung tâm thương mại Vincom Lê Thánh Tông Số 5 Đường Lê Thánh Tông"
	if got != want {
		t.Fatalf("ParseFuzzyMatchAddress = %q, want %q", got, want)
	}
}

func TestParseFuzzyMatchAddress_WincommerceAloneOnOneLineAlsoMatches(t *testing.T) {
	text := "header\n" +
		"Some Wincommerce Branch Line\n" +
		"Address line one\n" +
		"Address line two\n" +
		"Địa chỉ giao hàng: somewhere\n"
	got, ok := ParseFuzzyMatchAddress(text)
	if !ok {
		t.Fatal("ParseFuzzyMatchAddress: no match, want match")
	}
	want := "Address line one Address line two"
	if got != want {
		t.Fatalf("ParseFuzzyMatchAddress = %q, want %q", got, want)
	}
}

func TestParseFuzzyMatchAddress_StopsAtMSTOrDiaChiGiaoHangCaseInsensitive(t *testing.T) {
	text := "wincommerce\n" +
		"line a\n" +
		"line b\n" +
		"Địa Chỉ Giao Hàng: ignored from here\n" +
		"line c\n"
	got, ok := ParseFuzzyMatchAddress(text)
	if !ok {
		t.Fatal("ParseFuzzyMatchAddress: no match, want match")
	}
	want := "line a line b"
	if got != want {
		t.Fatalf("ParseFuzzyMatchAddress = %q, want %q (must stop before the case-insensitive marker)", got, want)
	}
}

func TestParseFuzzyMatchAddress_NoMarkerReturnsFalse(t *testing.T) {
	if _, ok := ParseFuzzyMatchAddress("no wincommerce marker here"); ok {
		t.Fatal("ParseFuzzyMatchAddress: matched, want no match")
	}
}

func TestExtractProducts_ParsesSevenFieldBlocks(t *testing.T) {
	// Shape mirrors trichxuatsanpham_winmart's expectation: STT, article
	// code, barcode, qty, unit code (2-4 uppercase letters/digits), unit
	// price, amount -- each on its own line.
	text := "1\n" +
		"100234\n" +
		"8936156731203\n" +
		"4\n" +
		"CS\n" +
		"162,272\n" +
		"649,088\n" +
		"2\n" +
		"100567\n" +
		"8936156732767\n" +
		"12\n" +
		"PC\n" +
		"71,600\n" +
		"859,200\n"
	got := ExtractProducts(text)
	want := []Product{
		{Barcode: "8936156731203", OUQty: "4", TotalPrice: "649088"},
		{Barcode: "8936156732767", OUQty: "12", TotalPrice: "859200"},
	}
	if len(got) != len(want) {
		t.Fatalf("ExtractProducts returned %d products, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ExtractProducts()[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestExtractProducts_CollapsesRunsOfSpacesAndTabsFirst(t *testing.T) {
	// Python does re.sub(r"[ \t]+", " ", text) before matching -- confirm
	// the Go port does the same (this does NOT collapse newlines, only
	// horizontal whitespace runs within a line).
	text := "1\n100234\n8936156731203\n4\nCS\n162,272\n649,088\n"
	// Inject extra horizontal whitespace mid-line (should not break the match).
	text = "1  \n100234\t\n8936156731203\n4\nCS\n162,272\n649,088\n"
	got := ExtractProducts(text)
	if len(got) != 1 || got[0].Barcode != "8936156731203" {
		t.Fatalf("ExtractProducts(extra horizontal whitespace) = %+v, want 1 product with barcode 8936156731203", got)
	}
}

func TestExtractProducts_NoMatchesReturnsEmpty(t *testing.T) {
	if got := ExtractProducts("no product-shaped lines here"); len(got) != 0 {
		t.Fatalf("ExtractProducts = %+v, want empty", got)
	}
}

func TestExtractProducts_AcceptsJoinedMultiPageText(t *testing.T) {
	// trichxuatsanpham_winmart accepts either a string or a list of page
	// strings (joined with "\n" first) -- xulydonhang.py:6774-6776. This
	// Go port only takes a single string; callers are responsible for
	// joining multi-page text themselves before calling ExtractProducts
	// (Task 4's processWinmartSegment operates per-page, per this plan's
	// confirmed "1 page = 1 order" architecture, so joining is not
	// actually needed in practice -- this test just confirms the
	// underlying regex has no per-page assumption baked in).
	text := "1\n100234\n8936156731203\n4\nCS\n162,272\n649,088\n" +
		"2\n100567\n8936156732767\n12\nPC\n71,600\n859,200\n"
	got := ExtractProducts(text)
	if len(got) != 2 {
		t.Fatalf("ExtractProducts(joined text) returned %d products, want 2: %+v", len(got), got)
	}
}

// Trang đuôi thật của đơn 4203523119 (02/12/2026), đúng như extractPageTexts trả về.
const realTrailerPage = "\n\n\n4203523119\nTrang 2 /\n\nNgười lập đơn hàng(Created By)_______________\nQuản lý ngành hàng(Department Manager)_______________\nQuản lý siêu thị(Store Manager)_______________\nGiám đốc cấp 2(Regional Director)_______________\nNhà cung cấp lưu ý:- Giá mua trên đơn đặt hàng là giá mua chính thức, nếu có chênh lệch so với báo giá thì báo lại nhân viên đặt hàng để điều chỉnh giátrước khi giao hàng.- Vui lòng điền số đơn đặt hàng và mã nhà cung cấp vào hóa đơn và phiếu giao hàng."

func TestIsTrailerPage(t *testing.T) {
	if !IsTrailerPage(realTrailerPage, "4203523119") {
		t.Error("real trailer page of the same PO must be recognized")
	}
	if IsTrailerPage(realTrailerPage, "4203523250") {
		t.Error("trailer page of a different PO must not be swallowed")
	}
	if IsTrailerPage(realTrailerPage, "") {
		t.Error("no preceding Winmart PO means no trailer")
	}
	firstPage := strings.Replace(realTrailerPage, "Trang 2 /", "Trang 1 /", 1)
	if IsTrailerPage(firstPage, "4203523119") {
		t.Error("page 1 is never a trailer")
	}
}

// Trang 2 còn dòng hàng (đơn dài) không phải trang đuôi: bỏ qua nó là mất hàng.
func TestIsTrailerPage_PageWithProductsIsNotATrailer(t *testing.T) {
	longOrderPage2 := "4203523119\nTrang 2 /\n15\n100234\n8936156731203\n4\nCS\n162,272\n649,088\n"
	if IsTrailerPage(longOrderPage2, "4203523119") {
		t.Error("a continuation page with product rows must not be skipped")
	}
}

// Khối "Ghi chú" thật (đúng như trích chữ trả về): đầu là họ tên_SĐT_email
// của người đặt, cuối là mã IN... của hệ thống - cả hai không phải ghi chú.
func TestParseNote_KeepsOnlyTheRealNote(t *testing.T) {
	const supplier = "\nNhà cung cấp (Supplier): 0002011398\nTHNN TMDV XNK HÀ THÀNH\n"
	cases := []struct{ name, block, want string }{
		{"contact only", "\nNguyễn Quang\nPhi_0396035541_phinq@winmart.m\nasangroup.com IN703361257E", ""},
		{"contact wrapped in email", "\nHuỳnh Thanh\nXuân_0931333166_xuanht@winma\nrt.masangroup.com IN5A56A20389", ""},
		{"admin contact", "\nPhạm Thị Đan\n(Admin)_0985291338_danpt@supra\n.masangroup.com IN4F10606A17", ""},
		{"no contact", "\n IN410EC42A76", ""},
		{"real note after contact", "\nNguyễn Trọng Tùng\n(Admin)_0855004420_tungnt4@sup\nra.masangroup.com - NSO_CHKT\nINC93CE091A2", "NSO_CHKT"},
		{"multi-line real note", "\nNguyễn Quang\nPhi_0396035541_phinq@winmart.masangroup.com - Giao trước\n10h sáng\nIN703361257E", "Giao trước 10h sáng"},
		{"legacy placeholder", "\nNormal Normal", ""},
	}
	for _, c := range cases {
		if got := parseNote("Ghi chú" + c.block + supplier); got != c.want {
			t.Errorf("%s: parseNote = %q, want %q", c.name, got, c.want)
		}
	}
}
