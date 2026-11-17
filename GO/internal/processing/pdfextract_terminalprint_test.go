package processing

import (
	"strings"
	"testing"

	"order-processor/internal/processing/coop"
	"order-processor/internal/processing/vendor"
)

// TestExtractPageTexts_TerminalScreenPrintedByPdfFactory locks the real
// Coop PO 105384592-00 (Co.opMart Dong Ha, 17/11/2026): a JDA terminal
// session ("Session B - [24 x 80]") printed to PDF by pdfFactory Pro,
// which fakes the screen's character grid with proportional Arial plus
// per-glyph spacing and overdraws blank cells. Before the fix every
// narrow letter was followed by a stray space ("V endor:   22856"), the
// Vendor marker no longer matched and the page failed to split into POs.
func TestExtractPageTexts_TerminalScreenPrintedByPdfFactory(t *testing.T) {
	pages, _, err := extractPageTexts("testdata/sample_coop_pdffactory_terminal.pdf")
	if err != nil {
		t.Fatalf("extractPageTexts: %v", err)
	}
	if len(pages) != 1 {
		t.Fatalf("len(pages) = %d, want 1", len(pages))
	}
	text := pages[0]
	if got := vendor.Identify(text); got != "Coop" {
		t.Fatalf("vendor.Identify = %q, want Coop\n%s", got, text)
	}
	for _, want := range []string{
		"Vendor:   22856", "P/O Location:     167", "Entry Date           - 17/11/26",
		"Currency- VND Viet Nam Dong", "Co.opMart Dong Ha",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	segments, ok := splitPageIntoPOs(text)
	if !ok || len(segments) != 1 {
		t.Fatalf("splitPageIntoPOs = %d segments, ok=%v; want one PO", len(segments), ok)
	}
	products, err := coop.ExtractProducts(segments[0])
	if err != nil || len(products) != 5 {
		t.Fatalf("ExtractProducts found %d products, want 5: %+v", len(products), products)
	}
}
