package processing

import (
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"

	"order-processor/internal/processing/coop"
	"order-processor/internal/processing/vendor"
)

// TestIsCoopGeneratedPage_DetectsSignatureAcrossSpuriousNewline covers the
// exact reason isCoopGeneratedPage strips ALL whitespace (not just
// whitespace runs) before matching: a genuine Coop page's own generator
// bug (see reconstructLinesFromContent's "\n"-glyph skip) can land a
// spurious newline anywhere, including mid-signature. A check that only
// collapses whitespace runs (like vendor.Identify's own normalization)
// would still see two separate words either side of that spurious break
// and could, depending on exactly where the break lands, fail to match a
// pattern expecting the words joined — this test locks in that
// whitespace of any kind, anywhere, still lets the signature match.
func TestIsCoopGeneratedPage_DetectsSignatureAcrossSpuriousNewline(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"clean signature", "POM343 Date: 1/01/26 JDA Software Version 7.7.0 (PDN_DC) Page: 1", true},
		{"signature split by a spurious newline mid-word", "POM343\nJDA Software\nVersion 7.7.0 (PDN_DC)\nPage: 1", true},
		{"signature split character-by-character", "J\nD\nA\n \nS\no\nf\nt\nw\na\nr\ne\n \nV\ne\nr\ns\ni\no\nn", true},
		{"unrelated JMart page", "Đơn vị : HỆ THỐNG SIÊU THỊ JMART\nPHIẾU ĐẶT HÀNG NHÀ CUNG CẤP", false},
		{"empty text", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isCoopGeneratedPage(c.text); got != c.want {
				t.Errorf("isCoopGeneratedPage(%q) = %v, want %v", c.text, got, c.want)
			}
		})
	}
}

// TestExtractPageText_CoopSpuriousNewlineGlyph_KeepsPONumberIntact is the
// core regression test for this whole fix: 103226908-00.pdf is a real
// archived Coop PDF whose content stream embeds a literal U+000A
// (newline) as its own zero-width glyph run positioned mid-token, inside
// the P/O number's own digit sequence — confirmed by direct inspection
// of page.Content().Text (X≈75.6/104.4, Y=584.4, S="\n", W=0, sitting
// between the "1"/"0" and "-"/"0" runs of "103226908-00"). Before this
// fix, GetPlainText's raw output (trusted outright once past the old
// bare nl>=5 floor) contained this same embedded break, splitting the PO
// number across lines and making downstream regex-based extraction fail
// silently. Requires golden fixture PDFs to be present.
func TestExtractPageText_CoopSpuriousNewlineGlyph_KeepsPONumberIntact(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103226908-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if !containsSubstring(text, "103226908-00") {
		t.Errorf("extracted text does not contain the intact PO number %q — got: %.300s", "103226908-00", text)
	}
}

// TestExtractPageText_NonCoopVendor_UnaffectedByLineCountCheck locks in
// the fix for a real regression this whole line-count-divergence
// mechanism caused before it was scoped to Coop pages only: JMart's real
// sample order (a legitimately different generator that wraps a single
// field's value across several GetPlainText lines — 86 raw newlines
// against only 32 true Y-distinct rows, a real diff of 54, easily past
// lineCountDivergenceTolerance) got switched to
// reconstructLinesFromContent, whose Y/X reading order does NOT
// reproduce this generator's true reading order, corrupting the
// extracted text into zero recognizable products. isCoopGeneratedPage's
// gate exists specifically to keep this vendor (and every vendor besides
// Coop) on the exact extraction path it had before this whole mechanism
// existed — this test asserts extractPageText's output for JMart's real
// sample is byte-identical to GetPlainText's own raw output.
func TestExtractPageText_NonCoopVendor_UnaffectedByLineCountCheck(t *testing.T) {
	file, r, err := pdfOpen("testdata/sample_jmart_order.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	raw, err := page.GetPlainText(nil)
	if err != nil {
		t.Fatalf("GetPlainText returned error: %v", err)
	}
	got, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if got != raw {
		t.Errorf("extractPageText changed a non-Coop page's text (JMart's own generator quirk was mistaken for the Coop line-count bug this check exists for)\nraw:  %.300s\ngot:  %.300s", raw, got)
	}
}

// TestExtractPageText_CoopExistingReconstructionCase_StillWorks is an
// inertness check for the "\n"-glyph skip added to
// reconstructLinesFromContent: 103157888-00.pdf is the PDF this whole
// fallback was originally calibrated against (see minPlausibleLines'
// doc comment — GetPlainText collapses it to a single line, W=0 for
// every glyph so word gaps come only from literal " " runs), and it was
// already passing before this change. Confirms skipping "\n"-glyph runs
// doesn't disturb a page that has none.
func TestExtractPageText_CoopExistingReconstructionCase_StillWorks(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103157888-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if !containsSubstring(text, "P/O Number") && !containsSubstring(text, "P / O") {
		t.Errorf("extracted text doesn't look like a reconstructed Coop PO page — got: %.300s", text)
	}
	nl := 0
	for _, c := range text {
		if c == '\n' {
			nl++
		}
	}
	if nl < minPlausibleLines {
		t.Errorf("extracted text has only %d newlines, want at least %d (reconstruction should still produce multiple real lines)", nl, minPlausibleLines)
	}
}

// TestExtractPageText_NBSPNormalizedToRegularSpace covers a real subset
// of archived Coop PDFs (confirmed: 103256391-00, 103340115-00) that
// render field-label spacing using U+00A0 (NBSP) instead of a normal
// space — invisible visually, but Go's RE2 \s is ASCII-only and does not
// match it, silently breaking downstream regex extraction. Requires the
// real fixture PDF; if it's ever regenerated without this quirk, this
// test degrades gracefully to confirming no NBSP survives regardless.
func TestExtractPageText_NBSPNormalizedToRegularSpace(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103256391-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	const nbsp = rune(0x00a0)
	for i, ch := range text {
		if ch == nbsp {
			t.Fatalf("extracted text still contains NBSP (U+00A0) at byte offset %d — want it normalized to a regular space", i)
		}
	}
}

// TestPageRotation_ReadsInheritedRotateEntry covers pageRotation against
// two real fixtures: 103145712-00 (a real archived Coop PDF confirmed via
// direct inspection of its raw /Rotate entry to declare 90) and
// 103226908-00 (a real Coop PDF with no rotation, used elsewhere in this
// file — the overwhelmingly common case). Locks in that pageRotation
// reads the real value rather than defaulting to 0 unconditionally.
func TestPageRotation_ReadsInheritedRotateEntry(t *testing.T) {
	cases := []struct {
		file string
		want int
	}{
		{"coop/testdata/realpdfs/103145712-00.pdf", 90},
		{"coop/testdata/realpdfs/103226908-00.pdf", 0},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			file, r, err := pdfOpen(c.file)
			if err != nil {
				t.Skipf("fixture not available: %v", err)
			}
			defer file.Close()
			if r.NumPage() < 1 {
				t.Fatal("expected at least 1 page")
			}
			got := pageRotation(r.Page(1))
			if got != c.want {
				t.Errorf("pageRotation(%s) = %d, want %d", c.file, got, c.want)
			}
		})
	}
}

// TestExtractPageText_RotatedCoopPage_ReadsInCorrectOrder is the core
// regression test for the rotation-handling fix: 103145712-00.pdf has a
// real /Rotate 90 entry, and before this fix, reconstructLinesFromContent
// bucketed rows by raw (unrotated) Y — the WITHIN-row axis for this
// page, not the row axis — scrambling every row into fragments
// interleaved with fragments of every other row (confirmed: output like
// "KU Discounts -\nS" for what should read "SKU Discounts -" on one
// line). Asserts the PO number, a product description, and the totals
// label all appear as intact, correctly-ordered substrings.
func TestExtractPageText_RotatedCoopPage_ReadsInCorrectOrder(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103145712-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	if rot := pageRotation(page); rot != 90 {
		t.Fatalf("fixture's own rotation = %d, want 90 (fixture assumption changed?)", rot)
	}
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	for _, want := range []string{
		"P/O Number:", "103145712-00",
		"3547985-0", "NG BLUE huong nuoc hoa 3kg",
		"Sub Total -",
	} {
		if !containsSubstring(text, want) {
			t.Errorf("extracted text missing intact substring %q — got: %.500s", want, text)
		}
	}
}

// TestExtractPageText_RotatedCoopPage_StreamOrderHandlesOppositeAxisSign
// covers the OTHER real /Rotate 90 shape found in this Coop generator's
// corpus: 103269932-00.pdf's reading order runs the OPPOSITE direction
// along the same raw axis as 103145712-00 (confirmed: "POM343"'s own raw
// Y values DEcrease in reading order here, vs increase there — the same
// /Rotate 90 value does not by itself predict this sign). An earlier,
// since-replaced version of this fix sorted by a transformed X value and
// had to guess that sign, trying a "mirrored" candidate and keeping
// whichever vendor.Identify accepted; reconstructRotatedPage instead
// orders each row by ORIGINAL CONTENT-STREAM index, which is correct
// regardless of which raw-axis direction happens to be reading order for
// a given file — no sign to guess. This test also covers a second, at
// the time separate bug this same fixture exposed: this generator can
// draw SPURIOUS padding-space runs positioned earlier in Y than the
// field's real content, which spatial X-sorting placed mid-token
// (producing "3 5 47984-5" instead of "3547984-5"); stream order places
// them in their correct position since they're emitted in the right
// place in the content stream itself.
func TestExtractPageText_RotatedCoopPage_StreamOrderHandlesOppositeAxisSign(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103269932-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	if rot := pageRotation(page); rot != 90 {
		t.Fatalf("fixture's own rotation = %d, want 90 (fixture assumption changed?)", rot)
	}
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if got := vendor.Identify(text); got != "Coop" {
		t.Fatalf("vendor.Identify(extracted text) = %q, want %q", got, "Coop")
	}
	for _, want := range []string{
		"P/O Number:", "103269932-00",
		"3547984-5", "NG BLUE huong thao moc 3kg",
		"Sub Total -",
	} {
		if !containsSubstring(text, want) {
			t.Errorf("extracted text missing intact substring %q (reversed reading order or spurious mid-token padding space) — got: %.500s", want, text)
		}
	}
}

// TestExtractPageText_RotatedCoopPage_GluedFieldsStillGetASpace covers a
// regression the stream-order fix (above) introduced and then had to fix
// again: without ANY gap detection, stream order alone glues together
// fields this generator draws with NO glyph — not even a space — between
// them despite a real visual gap (confirmed on 103145712-00: "...Time:
// 18:16:19Purchase OrderP/O Number:..." — "Time:"'s value and "Purchase
// Order" have zero characters, drawn or otherwise, between them). This
// broke coop.CountPOsOnPage's own regex on the glued "OrderP/O" sequence
// (the whole real-fixture-corpus golden test regressed before this gap
// detection was added back, scoped to STREAM-adjacent runs rather than
// spatially-sorted-adjacent ones). Locks in that a real space character
// still separates these two fields in the final output.
func TestExtractPageText_RotatedCoopPage_GluedFieldsStillGetASpace(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103145712-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if containsSubstring(text, "OrderP/O") {
		t.Error("extracted text glues \"Purchase Order\" and \"P/O Number\" together with no separator — gap detection between stream-adjacent runs did not fire")
	}
}

// TestExtractPageText_RotatedCoopPage_AdaptiveThresholdHandlesWideFont
// covers a THIRD real archived Coop /Rotate 90 shape found in this
// generator's corpus: 103231217-00.pdf has a uniform per-character
// advance of ~4.21pt (confirmed via raw per-run gap dumps — the same
// value repeats for hundreds of consecutive stream-adjacent runs on this
// page), well ABOVE buildTextFromRows' fixed gapThreshold (2.0pt,
// calibrated against two DIFFERENT real PDFs whose own normal advance is
// smaller). Using that fixed threshold for this page's own word-gap
// detection synthesized a space between every single character
// ("P O M 3 4 3" instead of "POM343"). rotatedPageGapThreshold computes
// a threshold specific to THIS page (a multiple of its own median
// stream-adjacent gap) instead of trusting one fixed value across every
// page this generator produces. Confirms both extremes stay correct on
// real data: normal same-word character spacing does NOT get a
// synthesized space, and a real field-to-field gap (P/O Number to
// Purchase Order, drawn with zero glyphs between them on this same
// page) still does.
func TestExtractPageText_RotatedCoopPage_AdaptiveThresholdHandlesWideFont(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103231217-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	if r.NumPage() < 1 {
		t.Fatal("expected at least 1 page")
	}
	page := r.Page(1)
	if rot := pageRotation(page); rot != 90 {
		t.Fatalf("fixture's own rotation = %d, want 90 (fixture assumption changed?)", rot)
	}
	// Test reconstructLinesFromContent's OWN return value directly, not
	// extractPageText's — extractPageText has a safety net (vendor.Identify
	// rejects an unreadable reconstruction and falls back to the original,
	// already-decent-enough-for-this-specific-file raw text), which would
	// silently mask a broken reconstruction here: this particular fixture's
	// raw GetPlainText text already keeps "POM343"/"103231217-00" intact on
	// its own, so asserting only against extractPageText's final output
	// cannot tell "reconstruction worked" apart from "reconstruction failed
	// and the safety net quietly covered for it" — confirmed by mutation
	// (temporarily shrinking gapThresholdMultiplier to 0.1 still passed an
	// earlier, weaker version of this test that asserted against
	// extractPageText instead of reconstructLinesFromContent).
	recon, ok := reconstructLinesFromContent(page)
	if !ok {
		t.Fatal("reconstructLinesFromContent returned ok=false")
	}
	if containsSubstring(recon, "P O M") {
		t.Error("reconstructed text spaces out individual characters (\"P O M\" instead of \"POM\") — the fixed gapThreshold was used instead of a per-page adaptive one")
	}
	for _, want := range []string{"POM343", "103231217-00", "3591312-3", "NX BLUE Huong Thanh Xuan T3.2L"} {
		if !containsSubstring(recon, want) {
			t.Errorf("reconstructed text missing intact substring %q — got: %.500s", want, recon)
		}
	}
	// Also confirm extractPageText's own output stays correct end-to-end.
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}
	if got := vendor.Identify(text); got != "Coop" {
		t.Errorf("vendor.Identify(extractPageText result) = %q, want %q", got, "Coop")
	}
}

// TestExtractPageText_RotatedCoopPage_KeepsNumericColumnsApart is the
// regression test for a fourth real /Rotate 90 shape: 103909234-00.pdf
// draws NO space glyphs at all, so every gap on the page is a whole
// number of its uniform 3.602pt character advance (measured: 742 gaps of
// one step, 94 of two, 11 of three). Its median stream-adjacent gap is
// therefore one CHARACTER STEP, not the near-zero touching distance the
// original 10x multiplier was calibrated against — real column gaps here
// run only 4-10x that median, so a 10x threshold swallowed every one of
// them and ran the four numeric columns together as
// "341640.00341640.007.0028.00.00".
//
// coop.ExtractProducts then read "007.0028" as the quantity, because
// 2,391,480 / 7.0028 = 341,502 passes its unit-price sanity check just
// as convincingly as the true 2,391,480 / 28 = 85,410 does. Reported
// live as "quantity is 28, why does it come out 7.0028".
func TestExtractPageText_RotatedCoopPage_KeepsNumericColumnsApart(t *testing.T) {
	file, r, err := pdfOpen("coop/testdata/realpdfs/103909234-00.pdf")
	if err != nil {
		t.Skipf("fixture not available: %v", err)
	}
	defer file.Close()
	page := r.Page(1)
	if rot := pageRotation(page); rot != 90 {
		t.Fatalf("fixture's own rotation = %d, want 90 (fixture assumption changed?)", rot)
	}
	text, err := extractPageText(page)
	if err != nil {
		t.Fatalf("extractPageText returned error: %v", err)
	}

	if containsSubstring(text, "341640.00341640.00") {
		t.Error("the two unit-cost columns are still run together with no separator")
	}
	if !containsSubstring(text, "7.00 28.00") {
		t.Errorf("the Qty Ord/CS and Qty Ord/Pcs columns are not separated — got: %.800s", text)
	}

	products, err := coop.ExtractProducts(text)
	if err != nil {
		t.Fatalf("coop.ExtractProducts returned error: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("got %d products, want 1: %+v", len(products), products)
	}
	if products[0].Qty != 28 {
		t.Errorf("Qty = %v, want 28 (the Qty Ord/Pcs column)", products[0].Qty)
	}
	if products[0].Cost != 2391480 {
		t.Errorf("Cost = %v, want 2391480", products[0].Cost)
	}
}

// TestRotatedPageGapThreshold_SeparatesOneStepFromTwoStepGaps states the
// rule the multiplier has to satisfy on a page that draws no space
// glyphs, where every gap is a whole number of character steps: one step
// is inside a word, two steps means a character's worth of empty space,
// i.e. a real space. The threshold must therefore land strictly between
// them - the property the original 10x multiplier, calibrated on pages
// whose median gap is a near-zero touching distance instead of a
// character step, does not have.
func TestRotatedPageGapThreshold_SeparatesOneStepFromTwoStepGaps(t *testing.T) {
	const step = 3.602
	// One row of runs whose gaps are mostly one step, with a couple of
	// two-step (word) and eight-step (column) gaps - the measured shape
	// of 103909234-00's own page.
	gapsInSteps := []float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 1, 1, 1, 2, 8, 1, 1}
	var row []indexedText
	x := 0.0
	row = append(row, indexedText{Text: pdf.Text{S: "a", X: x, Y: 100}, idx: 0})
	for i, g := range gapsInSteps {
		x += g * step
		row = append(row, indexedText{Text: pdf.Text{S: "a", X: x, Y: 100}, idx: i + 1})
	}

	got := rotatedPageGapThreshold([][]indexedText{row})
	if got <= step {
		t.Errorf("threshold = %v, want above one character step (%v) so same-word runs do not get a synthesized space", got, step)
	}
	if got >= 2*step {
		t.Errorf("threshold = %v, want below two character steps (%v) so a real space still gets one", got, 2*step)
	}
}

// TestExtractPageText_TJTerminatorDecodedAsDigit_IsDropped is real PO
// 105040155-00 (Rạch Giá), a JDA report printed to PDF through
// Ghostscript. ledongthuc/pdf's Content() appends a synthetic "\n" run
// after every TJ and decodes it through the current font; this page's
// Consolas subset maps code 0x0A to the digit '7', so a stray '7' landed
// at every 51-column block boundary ("Currency- V7ND Viet Nam Dong").
// With "VND" broken the header was never cut away and the PO number
// "105040155-00" was read as SKU 5040155-0.
func TestExtractPageText_TJTerminatorDecodedAsDigit_IsDropped(t *testing.T) {
	pages, _, err := extractPageTexts("testdata/sample_coop_ghostscript_consolas.pdf")
	if err != nil {
		t.Fatalf("extractPageTexts: %v", err)
	}
	text := pages[0]
	for _, want := range []string{"Currency- VND Viet Nam Dong", "P/O Number:   105040155-00", "1,563,656.00\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}
	products, err := coop.ExtractProducts(text)
	if err != nil {
		t.Fatalf("ExtractProducts: %v", err)
	}
	var got []string
	for _, p := range products {
		got = append(got, p.Barcode)
	}
	if strings.Join(got, ",") != "3591312-3,3596736-6" {
		t.Errorf("barcodes = %v, want [3591312-3 3596736-6]", got)
	}
}
