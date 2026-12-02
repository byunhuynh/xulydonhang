package winmart

import (
	"regexp"
	"strings"
)

// ParseOrderInfo mirrors the PO-number/date/note extraction inline in
// process_file's Winmart branch (xulydonhang.py:8989-9004ish — line-scan
// logic, not a regex function). Each of "Ngày đặt hàng (PO date)", "Số
// đơn hàng (PO No.)", and "Ngày giao (Delivery Date)" is a marker line;
// the value is the LINE IMMEDIATELY AFTER it. Dates are returned with
// "." replaced by "/" (Python's raw `.replace('.', '/')` — no reordering
// of month/day/year components, a literal character substitution only).
// ok=false only when the PO-number marker/line isn't found — mirrors
// Python's real crash-on-None behavior (a missing PO number makes
// several downstream string operations fail) with a clean failure
// instead, per this codebase's established error-handling policy.
//
// note mirrors `ghichu` (xulydonhang.py:8994-9000): the text between the
// literal "Ghi chú" marker and the literal supplier-ID string "Nhà cung
// cấp (Supplier): 0002011398", with the LAST line of that block dropped
// (Python's `.splitlines()[:-1]`) and the rest joined with a single
// space (Python's `.replace('\n', ' ')` after a `"\n".join(...)` —
// equivalent to joining with spaces directly). Returns "" (not a failure)
// if the "Ghi chú"/supplier-ID markers aren't found — Python's real code
// would raise an IndexError in that case (`text.split("Ghi chú")[1]` on
// a list of length 1); a missing note is not itself fatal in Go's port.
func ParseOrderInfo(text string) (poNumber, entryDate, cancelDate, note string, ok bool) {
	lines := strings.Split(text, "\n")

	entryDate, entryOk := lineAfterMarker(lines, "Ngày đặt hàng (PO date)")
	if entryOk {
		entryDate = strings.ReplaceAll(entryDate, ".", "/")
	}

	poNumber, poOk := lineAfterMarker(lines, "Số đơn hàng (PO No.)")
	if !poOk {
		return "", "", "", "", false
	}

	cancelDate, cancelOk := lineAfterMarker(lines, "Ngày giao (Delivery Date)")
	if cancelOk {
		cancelDate = strings.ReplaceAll(cancelDate, ".", "/")
	}

	note = parseNote(text)

	return poNumber, entryDate, cancelDate, note, true
}

// lineAfterMarker mirrors the repeated
// "idx = next(...); value = lines[idx+1].strip() if idx != -1 ... else None"
// pattern used for entry_date/po_number/cancel_date (xulydonhang.py:8989-9008).
func lineAfterMarker(lines []string, marker string) (string, bool) {
	for i, line := range lines {
		if strings.Contains(line, marker) {
			if i+1 < len(lines) {
				return strings.TrimSpace(lines[i+1]), true
			}
			return "", false
		}
	}
	return "", false
}

// supplierIDMarker ends the note block. Winmart issues orders to us under
// two supplier codes — the same pair vendor.Identify accepts — so a note
// is cut at whichever one the page carries.
var supplierIDMarker = regexp.MustCompile(`Nhà cung cấp \(Supplier\): (?:0002011398|0002011974)`)

// noteContactPattern matches the buyer contact Winmart prints at the head
// of every "Ghi chú" block — "<họ tên>_<SĐT>_<email>" — up to the end of
// the email. The PDF wraps it anywhere, even mid-word ("phinq@winmart.m\n
// asangroup.com", "tungnt4@sup\nra.masangroup.com"), so line breaks are
// allowed inside the email. The name before the phone is matched by
// "everything from the block start", since it wraps too ("Nguyễn Quang\n
// Phi_0396035541_...").
var noteContactPattern = regexp.MustCompile(`(?s)^.*?_\+?\d[\d.\s]{7,13}\d_[A-Za-z0-9._%+\-\n]*@[A-Za-z0-9.\-\n]*?\.\n?c\n?o\n?m\b`)

// noteDocCodePattern matches the system document code ("IN8D356FCB1A")
// that always closes the "Ghi chú" block.
var noteDocCodePattern = regexp.MustCompile(`\s*\bIN[0-9A-F]{10}\s*$`)

// parseNote returns only the note a Winmart buyer actually wrote (e.g.
// "NSO_CHKT"). The "Ghi chú" block on real orders always starts with the
// buyer's "<họ tên>_<SĐT>_<email>" and ends with a system code
// ("IN410EC42A76"), with any real note in between ("... @supra.masangroup
// .com - NSO_CHKT\nINC93CE091A2"). Python (xulydonhang.py:8994-9000) only
// dropped the last line, so the contact landed in column L of nearly
// every order — the user does not want it there.
//
// When the block carries neither the contact nor the system code, it is
// not the shape above, and the original Python rule (drop the last line,
// join the rest) still applies.
func parseNote(text string) string {
	parts := strings.SplitN(text, "Ghi chú", 2)
	if len(parts) != 2 {
		return ""
	}
	block := parts[1]
	if loc := supplierIDMarker.FindStringIndex(block); loc != nil {
		block = block[:loc[0]]
	}
	block = strings.TrimSpace(block)
	if block == "" {
		return ""
	}

	contact := noteContactPattern.FindStringIndex(block)
	docCode := noteDocCodePattern.FindStringIndex(block)
	if contact != nil || docCode != nil {
		if docCode != nil {
			block = block[:docCode[0]]
		}
		if contact != nil {
			block = block[contact[1]:]
		}
		note := strings.Join(strings.Fields(block), " ")
		return strings.TrimSpace(strings.TrimLeft(note, "-–_:;, "))
	}

	// Split on newlines, drop the LAST line (Python's `.splitlines()[:-1]`),
	// then join the rest with spaces. If only 0 or 1 line remains after
	// trimming, dropping the last line yields an empty slice and this
	// correctly returns "" — matching Python's real behavior, not a bug.
	lines := strings.Split(block, "\n")
	if len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, " ")
}

const (
	deliveryAddressMarker = "Địa chỉ giao hàng (Delivery Address)"
	deliveryAddressStop   = "Thông tin đơn hàng (Information)"
)

// ParseDeliveryAddress mirrors xulydonhang.py:9013-9041 (the
// diachigiaohang block, written to Excel column E — NOT the same as
// ParseFuzzyMatchAddress below, a genuinely separate scan over the same
// page text). The line immediately after the marker is a warehouse code
// ("ma_kho"); subsequent lines up to (not including) the stop marker are
// joined with " ", skipping any line containing the literal substring
// "WM+" (a duplicate-line artifact in the real PDF template,
// xulydonhang.py:9031-9033's comment gives the example
// "6863 - WM+ HCM 60 Liên khu 10-11"). Final result is
// "<ma_kho> - <joined address lines>". Returns ("", false) if the marker
// isn't found — mirrors Python's diachigiaohang staying None.
func ParseDeliveryAddress(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	idx := -1
	for i, line := range lines {
		if strings.Contains(line, deliveryAddressMarker) {
			idx = i
			break
		}
	}
	if idx == -1 || idx+1 >= len(lines) {
		return "", false
	}
	maKho := strings.TrimSpace(lines[idx+1])

	var addressLines []string
	for _, line := range lines[idx+2:] {
		if strings.Contains(line, deliveryAddressStop) {
			break
		}
		line = strings.TrimSpace(line)
		if strings.Contains(line, "WM+") {
			continue
		}
		if line != "" {
			addressLines = append(addressLines, line)
		}
	}
	return maKho + " - " + strings.Join(addressLines, " "), true
}

// ParseFuzzyMatchAddress mirrors xulydonhang.py:9062-9087 — a
// SEPARATE scan from ParseDeliveryAddress over the same page text,
// producing the address string used ONLY as fuzzy-match input to
// productdata.Store.GetCustomerCodeByFuzzyAddress("WINMART", ...) — this
// value is never written to any Excel column directly. Anchors on
// either two consecutive lines where the first contains "tổng hợp"
// (case-insensitive) and the second contains "wincommerce", OR a single
// line containing "wincommerce" alone — whichever is found first
// scanning top to bottom. From the line after the anchor, collects
// lines until (not including) the first line containing "mst" or
// "địa chỉ giao hàng" (both checked case-insensitively, matching
// Python's `.lower()` comparisons), joined with " ". Returns ("", false)
// if no anchor is found — mirrors Python's diachi staying None.
func ParseFuzzyMatchAddress(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	idx := -1
	for i := 0; i < len(lines)-1; i++ {
		lineLower := strings.ToLower(lines[i])
		nextLower := strings.ToLower(lines[i+1])
		if strings.Contains(lineLower, "tổng hợp") && strings.Contains(nextLower, "wincommerce") {
			idx = i // Anchor on the "tổng hợp" line itself (Python: idx = i,
			// "Lấy dòng đầu tiên làm mốc" = "take the first line as anchor").
			// Collection starts at idx+1, i.e. the WINCOMMERCE line, which
			// IS included in the collected block.
			break
		}
		if strings.Contains(lineLower, "wincommerce") {
			idx = i
			break
		}
	}
	if idx == -1 {
		return "", false
	}

	var collected []string
	for _, line := range lines[idx+1:] {
		lineLower := strings.ToLower(line)
		if strings.Contains(lineLower, "mst") || strings.Contains(lineLower, "địa chỉ giao hàng") {
			break
		}
		collected = append(collected, strings.TrimSpace(line))
	}
	return strings.Join(collected, " "), true
}

// Product is one row of Winmart's product table. Only the 3 fields
// trichxuatsanpham_winmart actually returns (xulydonhang.py:6794-6798) —
// "no" (STT), "article", and "unit_price" are matched by the regex but
// deliberately discarded, matching Python's returned dict shape exactly
// (no per-unit-price field survives extraction; Task 4 derives a unit
// price from TotalPrice/OUQty for Winmart specifically, per the
// giahoadon formula at xulydonhang.py:4347-4351).
type Product struct {
	Barcode    string
	OUQty      string
	TotalPrice string
}

var horizontalWhitespaceRunPattern = regexp.MustCompile(`[ \t]+`)

// productLinePattern mirrors trichxuatsanpham_winmart's re.VERBOSE
// pattern (xulydonhang.py:6779-6789) exactly: 7 fields, each on its own
// line — STT, article code, barcode, quantity, a 2-4 character unit code
// (uppercase letters/digits), unit price, and amount. Go's regexp
// package has no re.VERBOSE mode (which lets Python's pattern span
// multiple source lines with embedded whitespace/comments ignored) — the
// pattern below is the same shape with the VERBOSE-only whitespace
// removed, with no other change: Python's pattern has no "^" anchor and
// is not compiled with re.MULTILINE, so a match may begin anywhere
// (including mid-line) that the 7-field shape occurs — this pattern
// intentionally does not add a "^"/(?m) anchor either, to stay a true,
// unnarrowed mirror.
var productLinePattern = regexp.MustCompile(`(\d+)\s*\n(\d+)\s*\n(\d+)\s*\n([\d,]+)\s*\n[A-Z0-9]{2,4}\s*\n([\d,]+)\s*\n([\d,]+)`)

// ExtractProducts mirrors trichxuatsanpham_winmart (xulydonhang.py:6774-6805):
// collapses runs of spaces/tabs to a single space (re.sub(r"[ \t]+", " ", text),
// NOT touching newlines), then extracts every matching 7-field block.
// Group 1 (STT/"no"), group 2 ("article"), and group 5 ("unit_price")
// are matched but discarded — only Barcode (group 3), OUQty (group 4,
// commas stripped), and TotalPrice (group 6, commas stripped) survive
// into the returned Product, exactly matching Python's returned dict
// keys ("Barcode", "OU Qty", "Total Price").
func ExtractProducts(text string) []Product {
	collapsed := horizontalWhitespaceRunPattern.ReplaceAllString(text, " ")

	var products []Product
	for _, m := range productLinePattern.FindAllStringSubmatch(collapsed, -1) {
		products = append(products, Product{
			Barcode:    m[3],
			OUQty:      strings.ReplaceAll(m[4], ",", ""),
			TotalPrice: strings.ReplaceAll(m[6], ",", ""),
		})
	}
	return products
}

var continuationPagePattern = regexp.MustCompile(`(?m)^\s*Trang\s+0*([2-9]|[1-9]\d+)\s*/`)

// IsTrailerPage reports whether text is the trailing page Winmart's PO
// layout spills onto after the order itself (first seen on real 2-page
// orders, 01-02/12/2026): it repeats the PO number, says "Trang 2 /", and
// carries only the supplier notes ("Nhà cung cấp lưu ý") and, sometimes,
// the signature block — no Winmart identify marker and no product rows.
// The shared dispatch loop used to report it as an unrecognized page,
// which made Outlook auto-intake park the whole file in "chờ xử lý" even
// though page 1 had already been written and pushed.
//
// poNumber is the PO of the Winmart page right before this one in the same
// file; requiring the same PO keeps a stray page from some other document
// from being swallowed. A continuation page that DOES carry product rows
// (a long order) is not a trailer: it returns false so the page still
// fails loudly instead of its products being dropped.
func IsTrailerPage(text, poNumber string) bool {
	poNumber = strings.TrimSpace(poNumber)
	if poNumber == "" || !continuationPagePattern.MatchString(text) {
		return false
	}
	hasPO := false
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == poNumber {
			hasPO = true
			break
		}
	}
	return hasPO && len(ExtractProducts(text)) == 0
}
