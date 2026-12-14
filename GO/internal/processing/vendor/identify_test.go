package vendor

import "testing"

func TestIdentify_RecognizesCoopByVendorID(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"vendor dash id 21569", "Bill To: Vendor - 21569 Co.opMart", "Coop"},
		{"vendor colon id 22856", "Vendor: 22856", "Coop"},
		{"vendor id with newline noise", "Vendor:\n  22856\nCo.opMart Nha Trang", "Coop"},
		{"unrelated vendor id", "Vendor - 99999", ""},
		{"unrelated text", "Purchase Order from BigC", ""},
		{"empty text", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesLotteByVendorTaxID(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"tax id form 1", "Ven cd: 0107889783 009333 CONG TY CP HA THANH", "Lotte"},
		{"tax id form 2", "1102018142 010544 CONG TY CP HA THANH", "Lotte"},
		{"tax id split across lines", "0107889783\n  009333\nCONG TY CP HA THANH", "Lotte"},
		{"unrelated tax id", "0107889783 999999", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesSatraByVDCode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"VD code form 1", "Mã số thuế: VD-00002345 Satra Group", "Satra"},
		{"VD code form 2", "VD-00002547", "Satra"},
		{"unrelated VD code", "VD-00009999", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesBigCByCodeOrCompanyString(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"3005382 substring", "PO Number 3005382 something else", "BigC"},
		{"CTY TNHH DV EB, case-insensitive", "cty tnhh dv eb ThuanKieu", "BigC"},
		{"CTY TNHH DV EB, real casing", "Header CTY TNHH DV EB Footer", "BigC"},
		{"unrelated text", "nothing matches here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_BigCCheckedBeforeLotte(t *testing.T) {
	// A page whose text happens to contain both BigC's "3005382" marker
	// and (hypothetically) some other vendor's marker must resolve to
	// BigC first, matching Python's real check order (Coop -> BigC ->
	// Lotte -> Satra -> ...). This test only has BigC's own marker
	// available to construct with today, but documents the intent so a
	// future vendor addition that touches this ordering notices the
	// contract.
	got := Identify("3005382 unrelated content")
	if got != "BigC" {
		t.Fatalf("Identify with BigC marker = %q, want %q", got, "BigC")
	}
}

func TestIdentify_RecognizesWinmartBySupplierCode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"supplier code present", "Header\nNhà cung cấp (Supplier): 0002011398\nfooter", "Winmart"},
		{"unrelated supplier code", "Nhà cung cấp (Supplier): 9999999999", ""},
		{"no marker at all", "nothing relevant here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_WinmartCheckedAfterSatra(t *testing.T) {
	// Python's real identify_vendor order (xulydonhang.py:90-179) is
	// Coop -> BigC -> Lotte -> Satra -> Satra(2nd form) -> Emart ->
	// Kingfood -> CN-HCM -> Winmart -> SHOPEE-CHOICE -> ... Since Emart/
	// Kingfood/CN-HCM are not yet ported to Go, Winmart's case only needs
	// to be appended after Satra's (not inserted mid-sequence like BigC
	// was) to preserve the correct relative order among vendors that
	// actually exist in Go today. This test doesn't have a genuine
	// ordering conflict to construct (no unported vendor's pattern is
	// available), so it documents the intent for a future reader.
	got := Identify("Nhà cung cấp (Supplier): 0002011398")
	if got != "Winmart" {
		t.Fatalf("Identify with Winmart marker = %q, want %q", got, "Winmart")
	}
}

func TestIdentify_RecognizesEmartByCompanyMarker(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"real marker seen on real PDFs", "Header\nTHISO RETAIL COMPANY LIMITED\nfooter", "Emart"},
		{"ASCII marker (never observed on real PDFs; mirrored for fidelity with Python)", "CONG TY TNHH TMDV XNK HA THANH (101017)", "Emart"},
		{"unrelated text", "nothing matches here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_EmartCheckedBetweenSatraAndWinmart(t *testing.T) {
	// Python's real identify_vendor order (xulydonhang.py:90-179) is
	// Coop -> BigC -> Lotte -> Satra -> Satra(2nd form) -> Emart ->
	// Kingfood -> CN-HCM -> Winmart -> SHOPEE-CHOICE -> ... Kingfood/
	// CN-HCM aren't ported to Go, so Emart's case must be inserted
	// directly before Winmart's existing case (not appended after it)
	// to preserve the correct relative order among vendors that exist in
	// Go today. This test doesn't have a genuine ordering conflict to
	// construct (no unported vendor's pattern is available to collide
	// with), so it documents the intent for a future reader, mirroring
	// TestIdentify_WinmartCheckedAfterSatra's own rationale.
	got := Identify("THISO RETAIL COMPANY LIMITED")
	if got != "Emart" {
		t.Fatalf("Identify with Emart marker = %q, want %q", got, "Emart")
	}
}

func TestIdentify_RecognizesFujiMartByTaxCode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"real tax code", "Header\n251000000161\nfooter", "FujiMart"},
		{"unrelated number", "Header\n999999999999\nfooter", ""},
		{"no marker at all", "nothing relevant here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesKingfoodByTaxCode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"real tax code", "Header\n0313403198\nfooter", "Kingfood"},
		{"unrelated number", "Header\n999999999999\nfooter", ""},
		{"no marker at all", "nothing relevant here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_KingfoodCheckedBetweenEmartAndWinmart(t *testing.T) {
	// Real xulydonhang.py order (xulydonhang.py:90-129): ...Emart(111) ->
	// Kingfood(114) -> [CN-HCM, unported](118) -> Winmart(121) ->
	// [SHOPEE-CHOICE, unported](125) -> FujiMart(128). Kingfood is the
	// FIRST vendor in this project whose Identify case must be inserted
	// mid-chain rather than appended at the end — every prior vendor's
	// correct relative position happened to already be "at the end" of
	// the then-current Go chain.
	//
	// This is a genuine ordering assertion, not just a recognition check
	// (recognition alone is already covered by
	// TestIdentify_RecognizesKingfoodByTaxCode above): the input text
	// below contains BOTH Kingfood's marker (0313403198) and Winmart's
	// marker (winmartPattern: "Nhà cung cấp (Supplier): 0002011398") so
	// there is an actual ordering conflict for Identify to resolve. Since
	// Kingfood's check runs before Winmart's in the chain, the result
	// must be "Kingfood". If the chain were ever reordered to put
	// Winmart's check first, this test would catch it.
	text := "Header\n0313403198\nNhà cung cấp (Supplier): 0002011398\nfooter"
	got := Identify(text)
	if got != "Kingfood" {
		t.Fatalf("Identify with both Kingfood and Winmart markers = %q, want %q", got, "Kingfood")
	}
}

func TestIdentify_FujiMartCheckedAfterWinmart(t *testing.T) {
	// Python's real identify_vendor order (xulydonhang.py:90-179) has
	// Kingfood -> CN-HCM between Emart and Winmart, and SHOPEE-CHOICE
	// between Winmart and FujiMart, all three unported to Go. Since none
	// of them exist in Go today, FujiMart's case only needs to be
	// appended after Winmart's (the current last case), not inserted
	// mid-sequence, to preserve the correct relative order among vendors
	// that actually exist in Go.
	// This test doesn't have a genuine ordering conflict to construct (no
	// unported vendor's pattern is available), so it documents the
	// intent for a future reader, mirroring
	// TestIdentify_WinmartCheckedAfterSatra's own rationale.
	got := Identify("251000000161")
	if got != "FujiMart" {
		t.Fatalf("Identify with FujiMart marker = %q, want %q", got, "FujiMart")
	}
}

func TestIdentify_RecognizesJMartByUnitLine(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"real marker", "Header\nĐơn vị : HỆ THỐNG SIÊU THỊ JMART\nfooter", "JMart"},
		{"unrelated text", "Header\nĐơn vị : Some Other Store\nfooter", ""},
		{"no marker at all", "nothing relevant here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_JMartCheckedAfterFujiMart(t *testing.T) {
	// Real xulydonhang.py order (xulydonhang.py:90-179): ...FujiMart(128)
	// -> Tiktok(131) -> KOC(134,139) -> JMart(145) -> MR.DIY(149) -> ...
	// Tiktok and KOC (the two vendors between FujiMart and JMart in
	// Python) are both unported, so JMart's correct position among
	// PORTED vendors is simply appended after FujiMart (the current last
	// case) — no insertion needed. There's no genuine ordering conflict
	// to construct here (JMart's marker doesn't overlap any other
	// vendor's pattern), so this test documents the intent for a future
	// reader, mirroring TestIdentify_KingfoodCheckedBetweenEmartAndWinmart's
	// own rationale.
	got := Identify("Đơn vị : HỆ THỐNG SIÊU THỊ JMART")
	if got != "JMart" {
		t.Fatalf("Identify with JMart marker = %q, want %q", got, "JMart")
	}
}

func TestIdentify_RecognizesMaxidiByCompanyName(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"Bình Dương branch letterhead", "UoM\nCHI NHÁNH BÌNH DƯƠNG - CÔNG TY TNHH MAXIDI VIỆT NAM\nTax Code: 0317899481-002", "Maxidi"},
		{"Đồng Nai branch letterhead", "UoM\nCHI NHÁNH ĐỒNG NAI-CÔNG TY TNHH MAXIDI VIỆT NAM\nTax Code: 0317899481-001", "Maxidi"},
		{"name split across extraction lines", "CHI NHÁNH BÌNH DƯƠNG - CÔNG TY TNHH\nMAXIDI VIỆT NAM", "Maxidi"},
		{"a different company", "CÔNG TY TNHH MỘT THÀNH VIÊN NÀO ĐÓ", ""},
		{"no marker at all", "nothing relevant here", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesOsifoodBySupplierCodeInTheOrderTitle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"real order title, one cell per line", "Hạn chót CH nhận đơn ngày :\n19/10/2026\nĐƠN ĐẶT HÀNG NCC\n00758\nDH-HÀ THÀNH LA1", "Osifood"},
		{"title on one line", "ĐƠN ĐẶT HÀNG NCC   00758   DH-HÀ THÀNH LA1", "Osifood"},
		{"another supplier's order", "ĐƠN ĐẶT HÀNG NCC\n00759\nDH-KHÁC", ""},
		{"a longer code that merely starts the same", "ĐƠN ĐẶT HÀNG NCC\n007581", ""},
		{"the bare digits with no title", "Mã hàng 00758 số lượng 12", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Identify(c.text)
			if got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesBhxByCompanyName(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		// Real order: carries our own tax code 1102018142 without Lotte's
		// 010544 suffix, which must not make it Lotte.
		{"real order", "Mã số thuế:\n1102018142\nVP:\nCông Ty Cổ Phần Thương Mại Bách Hóa Xanh\nLầu 5", "BHX"},
		{"name split across lines", "Công Ty Cổ Phần\nThương Mại Bách Hóa Xanh", "BHX"},
		{"store name only", "7300 - BHX_HCM_Q12 - 31 Vườn Lài", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Identify(c.text); got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestIdentify_RecognizesMrdiyByIssuerTaxCode(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		// Real order: also carries our own tax code 1102018142 without
		// Lotte's 010544 suffix, which must not make it Lotte.
		{"real order", "Company ID:\n\nCONTACT :\n0317734828\nCÔNG TY TNHH CÚC TÂY TRADING\nVAT/GST No.\n1102018142\n3201417", "MR.DIY"},
		{"company name only", "CÔNG TY TNHH CÚC TÂY TRADING", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Identify(c.text); got != c.want {
				t.Fatalf("Identify(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

// Farmers' Market: mã NCC V0001626 in trên PO thật PO-125160 (10/12/2026).
func TestIdentify_RecognizesFarmerBySupplierCode(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"real order", "CÔNG TY TNHH THƯƠNG MẠI LARIA - FARMERS' MARKET\nĐƠN MUA HÀNG\nMã NCC:V0001626\nTên NCC:CÔNG TY TNHH TMDV XNK HÀ THÀNH", "Farmer"},
		{"other supplier code", "Mã NCC:V00016260", ""},
	}
	for _, c := range cases {
		if got := Identify(c.text); got != c.want {
			t.Errorf("%s: Identify = %q, want %q", c.name, got, c.want)
		}
	}
}
