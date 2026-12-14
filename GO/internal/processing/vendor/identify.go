package vendor

import (
	"regexp"
	"strings"
)

var (
	whitespacePattern = regexp.MustCompile(`\s+`)
	// Coop's two internal vendor IDs, exactly as in
	// xulydonhang.py:identify_vendor's first branch (checked first
	// because it's checked first there — order matters for the other
	// ~18 vendor branches that exist in Python but aren't ported here).
	coopPattern = regexp.MustCompile(`Vendor\s*[-:]\s*(21569|22856)`)
	// BigC's identify pattern (xulydonhang.py:99): either a literal
	// "3005382" substring, or "CTY TNHH DV EB" case-insensitive, in the
	// whitespace-normalized page text. Confirmed on real BigC PDFs that
	// "CTY TNHH DV EB" alone appears on EVERY page (not just page 0) —
	// "3005382" is the page-0-exclusive one. Both are checked via one
	// combined regex here, matching Python's `or`.
	bigcPattern = regexp.MustCompile(`(?i)3005382|CTY TNHH DV EB`)
	// Lotte's two tax-ID forms, mirroring identify_vendor's second
	// branch (xulydonhang.py:102-103): either of two ID pairs appearing
	// anywhere in the (whitespace-normalized) page text.
	lottePattern = regexp.MustCompile(`0107889783\s*009333|1102018142\s*010544`)
	// Satra's two VD-code forms, mirroring identify_vendor's third
	// branch (xulydonhang.py:105-109): either literal substring
	// appearing anywhere in the (whitespace-normalized) page text.
	satraPattern = regexp.MustCompile(`VD-00002345|VD-00002547`)
	// Emart's identify pattern (xulydonhang.py:111-112): either a literal
	// ASCII company-name substring, or "THISO RETAIL COMPANY LIMITED"
	// (the actual PO issuer's letterhead name), in the whitespace-
	// normalized page text. Confirmed on a real sample (4501866956.PDF):
	// the real PDF text uses the ACCENTED Vietnamese form of the first
	// company name ("CÔNG TY TNHH TMDV XNK HÀ THÀNH  (101017)"), so
	// Python's plain-ASCII first alternative never actually matches real
	// PDFs — only "THISO RETAIL COMPANY LIMITED" does the real work.
	// Both are mirrored here for fidelity with Python (the ASCII form
	// costs nothing to keep and guards against a future PDF that happens
	// to use it).
	emartPattern = regexp.MustCompile(`CONG TY TNHH TMDV XNK HA THANH \(101017\)|THISO RETAIL COMPANY LIMITED`)
	// Kingfood's identify pattern (xulydonhang.py:114-115): a single
	// literal numeric substring (the vendor's own tax code), no
	// alternation. Real Python order places Kingfood immediately after
	// Emart and before CN-HCM (unported)/Winmart — see Identify's own
	// doc comment for the full chain.
	kingfoodPattern = regexp.MustCompile(`0313403198`)
	// Winmart's identify pattern (xulydonhang.py:121-122): a single
	// literal regex against the whitespace-normalized page text, no
	// alternation, no case-insensitivity flag in Python (the supplier
	// code string itself is fixed, so case sensitivity is moot).
	winmartPattern = regexp.MustCompile(`Nhà cung cấp \(Supplier\): (0002011398|0002011974)`)
	
	// FujiMart's identify pattern (xulydonhang.py:128-129): a single
	// literal numeric substring (the vendor's own tax code), no
	// alternation.
	fujimartPattern = regexp.MustCompile(`251000000161`)
	// JMart's identify pattern (xulydonhang.py:145-146): a single
	// literal string substring, no alternation. Real Python order places
	// JMart after Tiktok/KOC (both unported) and after FujiMart — see
	// Identify's own doc comment for the full chain.
	jmartPattern = regexp.MustCompile(`Đơn vị : HỆ THỐNG SIÊU THỊ JMART`)
	// MR.DIY's identify pattern (xulydonhang.py:149-150): the issuer's
	// tax code ("Company ID: 0317734828", CÔNG TY TNHH CÚC TÂY TRADING),
	// checked after JMart and before BHX as in Python. Confirmed on four
	// real orders (PO 0000021183, 0000023458, its _v2, 0000025795). They
	// also carry our own tax code 1102018142 without Lotte's 010544
	// suffix, so Lotte's pattern does not steal them.
	mrdiyPattern = regexp.MustCompile(`0317734828`)
	// Bách Hóa Xanh's identify pattern (xulydonhang.py:152-153): the
	// retailer's own company name, printed in the "VP:" block of every
	// order. Python checks it after JMart and MR.DIY, and
	// before BC Mart/Farmer (unported) — so it sits right after JMart
	// here. Confirmed on the real sample
	// (BHX_HCM_Q12 - 31 Vuon Lai-07300PO2611606019...pdf), whose text
	// also carries our own tax code 1102018142 without Lotte's 010544
	// suffix, so Lotte's pattern does not steal it.
	bhxPattern = regexp.MustCompile(`Công Ty Cổ Phần Thương Mại Bách Hóa Xanh`)
	// Maxidi has NO counterpart in xulydonhang.py at all — it is the
	// first vendor in this project implemented directly in Go with no
	// Python original to mirror, so there is no "real Python order" to
	// preserve for it and appending last is simply correct. The marker is
	// the supplier's own company name, which appears in the letterhead of
	// BOTH branches that issue these delivery notes (Bình Dương, tax code
	// 0317899481-002, and Đồng Nai, -001) — deliberately NOT the tax code
	// itself, since that differs per branch and would need two
	// alternatives to cover the same one vendor. Matched against the
	// whitespace-normalized text (see Identify), so it still fires when
	// text extraction happens to break the name across lines.
	maxidiPattern = regexp.MustCompile(`CÔNG TY TNHH MAXIDI VIỆT NAM`)
	// Osifood, like Maxidi, has no counterpart in xulydonhang.py and is
	// appended last. Its name appears on the order only as a logo image,
	// never as text, so the marker is the supplier code Osifood assigned
	// to us (00758), as chosen by the project owner — anchored to the
	// order's own title ("ĐƠN ĐẶT HÀNG NCC 00758 DH-HÀ THÀNH LA1") rather
	// than matched bare, since five digits on their own turn up inside
	// barcodes and amounts on other vendors' pages.
	osifoodPattern = regexp.MustCompile(`ĐƠN ĐẶT HÀNG NCC\s*00758\b`)
	// Farmers' Market (CÔNG TY TNHH THƯƠNG MẠI LARIA): mã nhà cung cấp
	// Farmer cấp cho mình, đúng dấu hiệu identify_vendor của Python
	// ("Mã NCC:V0001626").
	farmerPattern = regexp.MustCompile(`Mã NCC\s*:\s*V0001626\b`)
)

// Identify tries to recognize which retail vendor produced this
// page/PO text, mirroring xulydonhang.py's identify_vendor. Coop, BigC,
// Lotte, Satra, Emart, Kingfood, Winmart, FujiMart, JMart, MR.DIY and BHX are implemented in
// that order (order is load-bearing and mirrors Python's real
// identify_vendor precedence). Python's real order still has CN-HCM between
// Kingfood and Winmart, SHOPEE-CHOICE between Winmart and FujiMart, and Tiktok/KOC
// between FujiMart and JMart, that aren't ported yet — a future implementer adding one of those must
// insert it at the correct relative position, not simply append. Identify
// returns "" for anything that isn't one of the implemented vendors
// (Maxidi and Osifood, which have no Python original, come last).
func Identify(text string) string {
	cleaned := strings.TrimSpace(whitespacePattern.ReplaceAllString(text, " "))
	if coopPattern.MatchString(cleaned) {
		return "Coop"
	}
	if bigcPattern.MatchString(cleaned) {
		return "BigC"
	}
	if lottePattern.MatchString(cleaned) {
		return "Lotte"
	}
	if satraPattern.MatchString(cleaned) {
		return "Satra"
	}
	if emartPattern.MatchString(cleaned) {
		return "Emart"
	}
	if kingfoodPattern.MatchString(cleaned) {
		return "Kingfood"
	}
	if winmartPattern.MatchString(cleaned) {
		return "Winmart"
	}
	if fujimartPattern.MatchString(cleaned) {
		return "FujiMart"
	}
	if jmartPattern.MatchString(cleaned) {
		return "JMart"
	}
	if mrdiyPattern.MatchString(cleaned) {
		return "MR.DIY"
	}
	if bhxPattern.MatchString(cleaned) {
		return "BHX"
	}
	// Python đặt Farmer ngay sau BHX (BC Mart ở giữa chưa port).
	if farmerPattern.MatchString(cleaned) {
		return "Farmer"
	}
	if maxidiPattern.MatchString(cleaned) {
		return "Maxidi"
	}
	if osifoodPattern.MatchString(cleaned) {
		return "Osifood"
	}
	return ""
}
