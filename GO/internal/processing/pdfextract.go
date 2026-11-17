package processing

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"

	"order-processor/internal/processing/vendor"
)

// extractPageTexts returns each non-null page's extracted text, plus a
// parallel slice of the real, 1-based PDF page number for each entry.
// The two slices are the same length and the same order; pages[i]
// corresponds to real PDF page pageNumbers[i]. This second slice exists
// because the returned pages slice is COMPACTED — a null page (see the
// page.V.IsNull() check below) is skipped, not appended as an empty
// entry — so pages[i] does NOT in general equal PDF page i+1 once any
// earlier page has been null. Callers that need to re-open this same PDF
// and re-fetch a specific page by its real PDF page number (rather than
// just consuming pages[i] as opaque text) must use pageNumbers[i], not i,
// for that lookup — see extractWinmartPageTextFromFile's caller in
// coop_processor.go for a concrete case this matters for.
func extractPageTexts(path string) ([]string, []int, error) {
	// Bao cao dang .txt khong phai PDF - doc thang bang textextract.go.
	if isTextReport(path) {
		return extractTextFilePages(path)
	}
	// Bao cao JDA luu bang Word (.docx) - doc chu bang docxextract.go.
	if isWordReport(path) {
		return extractDocxFilePages(path)
	}

	file, r, err := pdfOpen(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()

	numPages := r.NumPage()
	pages := make([]string, 0, numPages)
	pageNumbers := make([]int, 0, numPages)
	for i := 1; i <= numPages; i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := extractPageText(page)
		if err != nil {
			return nil, nil, fmt.Errorf("trang %d: %w", i, err)
		}
		pages = append(pages, text)
		pageNumbers = append(pageNumbers, i)
	}
	if len(pages) == 0 {
		return nil, nil, fmt.Errorf("không đọc được nội dung trang nào")
	}
	return pages, pageNumbers, nil
}

// minPlausibleLines is the newline-count floor below which
// GetPlainText's output is treated as structurally broken rather than
// a genuinely short page. Every real Coop invoice page has dozens of
// visual lines (header fields, column headers, one line per product,
// totals); a handful of archived PDFs (confirmed: PO numbers around
// 103157888/103231*/103311304 — all sharing the same "JDA Software
// Version 7.7.0 (PDN_DC)" generator string visible in their own text)
// collapse to exactly ONE newline from GetPlainText, because that
// library method only inserts a newline on the PDF content stream's
// "BT" (begin text object) and "T*" (next-line) operators — and this
// particular generator apparently lays out every line of the page
// using direct positioning (Td/Tm) inside a single text object instead
// of "T*", so the naive heuristic never fires. See
// reconstructLinesFromContent for the fallback.
const minPlausibleLines = 5

// lineCountDivergenceTolerance bounds how far GetPlainText's own newline
// count may drift from trueVisualLineCount's independent, position-based
// line estimate before GetPlainText's text is distrusted outright (see
// the nl >= minPlausibleLines branch in extractPageText). Real,
// correctly-extracted pages measured a diff of -1 in 87/98 sampled
// passing Coop fixtures (a small, consistent, harmless undercount — one
// fewer newline than visual row, most likely a missing trailing blank
// line); the smallest genuinely-broken divergence measured, across both
// of this generator's failure shapes, was +30 (missing line breaks
// entirely — GetPlainText glues two real lines together with no
// separator) and -145 (spurious mid-token line breaks — GetPlainText
// splits a single number like "103226908-00" across 4 separate lines).
// 15 sits with real margin on both sides of that gap.
const lineCountDivergenceTolerance = 15

// trueVisualLineCount estimates the real number of visual text rows on
// a page directly from each text run's own Y position — the same
// Y-bucketing reconstructLinesFromContent uses to rebuild line
// structure, but here only the row COUNT is needed, not the rebuilt
// text itself. Independent of GetPlainText's own (for some generators,
// unreliable — see lineCountDivergenceTolerance) newline count, so
// comparing the two catches cases GetPlainText's newline count alone
// can't: both too FEW newlines (real lines glued together) and too MANY
// (a real line's content spuriously split across several "lines").
func trueVisualLineCount(page pdf.Page) int {
	content := page.Content()
	if len(content.Text) == 0 {
		return 0
	}
	return len(clusterRowsByY(rotateForReading(content.Text, pageRotation(page))))
}

// isCoopGeneratedPage reports whether text was produced by Coop's own
// "JDA Software Version 7.7.0 (PDN_DC)" report generator — the same
// signature already used to identify this generator family elsewhere in
// this file's doc comments. Strips ALL whitespace (not just runs of it)
// before matching so a spurious mid-token newline landing inside the
// signature string itself still can't hide it — the same resilience the
// line-count-divergence check needs from its own gate (see the call
// site's doc comment for why vendor.Identify alone isn't robust enough
// here).
func isCoopGeneratedPage(text string) bool {
	stripped := strings.Join(strings.Fields(text), "")
	return strings.Contains(stripped, "JDASoftwareVersion")
}

// extractPageText mirrors process_coop_invoice's page.get_text("text")
// call, with a fallback for the small subset of archived PDFs where
// this Go PDF library's naive BT/T*-based line detection produces a
// single unbroken blob (see minPlausibleLines) instead of real lines.
// Downstream parsing (coop.ExtractProducts in particular) depends on
// one-line-per-visual-row structure the same way the ported Python
// original does against PyMuPDF's much more robust text extraction;
// without this fallback, those PDFs' product lists silently
// mis-parse (SKU-anchor blocks merge together) even though nothing in
// the ported business logic itself is wrong.
func extractPageText(page pdf.Page) (string, error) {
	text, err := extractPageTextRaw(page)
	if err != nil {
		return "", err
	}
	// A real subset of archived Coop PDFs (confirmed: PO numbers around
	// 103256391/103340115) render their field labels' spacing using
	// U+00A0 (NBSP) instead of a normal U+0020 space — invisible to the
	// eye, but Go's RE2 \s is ASCII-only and does not match it, so any
	// downstream regex expecting ordinary whitespace between a label and
	// its value silently fails to match on these specific pages. NBSP
	// carries no meaningful distinction from a normal space for this
	// project's plain-text field extraction, so normalizing it here is
	// safe for every vendor, not just Coop.
	return strings.ReplaceAll(text, "\u00a0", " "), nil
}

func extractPageTextRaw(page pdf.Page) (string, error) {
	text, err := page.GetPlainText(nil)
	if err != nil {
		return "", err
	}
	// Some real FujiMart PDFs (confirmed: a subset using the ".VnArial"/
	// ".VnTime" simple TrueType font family instead of the CID/Identity-H
	// fonts most real FujiMart PDFs use) embed a malformed ToUnicode CMap
	// whose /CMapType 2 begincodespacerange declares 2-byte character
	// codes (e.g. "<0020><00f9>") while every actual beginbfrange entry
	// underneath uses 1-byte codes (e.g. "<00><00><0020>") — a real bug
	// in whatever tool generated these specific PDFs, confirmed present
	// identically across all font resources on the affected pages. This
	// vendored PDF library's own CMap reader trusts the (wrong) 2-byte
	// declaration, so its codespace-range membership check never matches
	// a real 1-byte code, and every single character — not just
	// Vietnamese diacritics, ALL of it, digits and ASCII letters
	// included — decodes to U+FFFD. See pdfcmapfallback.go for the fix:
	// a from-scratch content-stream walk (mirroring this library's own
	// GetPlainText operator-by-operator, but built on this package's
	// exported API) that ignores the bad codespacerange declaration and
	// just trusts each simple font's bfrange/bfchar entries' own 1-byte
	// code width — correct per the PDF spec, since simple (non-Type0)
	// fonts always use 1-byte codes regardless of what a malformed CMap
	// claims.
	//
	// A SECOND, narrower trigger covers a failure the U+FFFD-ratio gate
	// cannot see. Real archived Maxidi delivery notes (Crystal Reports)
	// declare a codespace range that excludes codes their own CMap goes
	// on to map — see cmapCodespaceExcludesOwnCodes — which destroys
	// every digit on the page while leaving its Vietnamese prose intact.
	// Only ~40% of such a page's runes are U+FFFD, under isGarbledText's
	// >50% threshold, yet the PO number, both dates, the barcode and all
	// quantities are gone. The extra condition that the page already
	// contains at least one U+FFFD keeps this from ever re-extracting a
	// page that decodes cleanly today, so no already-working vendor's
	// output can move: a self-contradictory CMap alone is not enough,
	// something must actually have failed to decode as well.
	var correctedRunTables map[string]map[byte]rune
	if isGarbledText(text) || (strings.ContainsRune(text, utf8.RuneError) && pageHasSelfContradictoryCmap(page)) {
		if corrected, ok := extractPageTextViaCorrectedCmap(page); ok {
			// Every other vendor needing this fallback (FujiMart, Maxidi)
			// is done here, byte for byte as before. Coop's own generator
			// is not: it positions each visual row with Td/Tm inside ONE
			// BT block, and this fallback breaks lines only on BT/T* —
			// so a page like 103823984-00 comes back with correct
			// characters but all six of its product rows on a single
			// line, which coop.ExtractProducts (it anchors on lines
			// carrying a SKU) then reads as ONE product, pairing the
			// first SKU with the last row's cost. Let such a page fall
			// through to the same line-count divergence check the
			// non-garbled path already runs, carrying the tables so the
			// reconstruction can decode the positioned runs correctly.
			if !isCoopGeneratedPage(corrected) {
				return corrected, nil
			}
			// Only the "rows glued together" shape is worth distrusting,
			// i.e. materially FEWER lines than the page really has. The
			// opposite divergence — corrected text carrying spurious
			// EXTRA breaks — parses fine and must be left alone: real
			// archived 103346096-00 comes back from this fallback with
			// 210 newlines against 32 true rows and every one of its
			// golden-fixture cells correct, while reconstructing it
			// instead loses word spacing ("Co.opMartBaoLoc") and
			// scrambles its quantities. So this is deliberately NOT the
			// symmetric |diff| > tolerance test used further down.
			trueLines := trueVisualLineCount(page)
			if trueLines == 0 || strings.Count(corrected, "\n") >= trueLines-lineCountDivergenceTolerance {
				return corrected, nil
			}
			text = corrected
			if byResource, ok := correctedFontTables(page); ok {
				correctedRunTables = correctedTablesByRunFont(page, byResource)
			}
		}
	}
	nl := strings.Count(text, "\n")
	if nl >= minPlausibleLines {
		// The line-count-divergence check below is scoped to pages from
		// Coop's own "JDA Software" report generator only. Tried applying
		// it to every vendor's pages; a real archived JMart PDF
		// (testdata/sample_jmart_order.pdf) has real diff=-54 (86 raw
		// newlines, 32 true visual rows — this generator wraps a single
		// field's value across several GetPlainText lines, not a bug),
		// and reconstructLinesFromContent's Y/X-based reading order does
		// NOT reproduce this specific generator's true reading order
		// (same known failure class already documented below for
		// 103231203-00) — switching to reconstruction for it turned a
		// working extraction into zero products found. Scoping to this
		// generator keeps every other vendor's extraction byte-for-byte
		// unchanged from before this check existed.
		//
		// Deliberately NOT gated via vendor.Identify(text): this exact
		// generator's own spurious-newline bug (see the "\n" skip inside
		// reconstructLinesFromContent) can land mid-token in the Vendor-ID
		// digits vendor.Identify's own coopPattern requires contiguous
		// (confirmed: 103226984-00's raw text fails vendor.Identify
		// entirely because of this, even though it's a genuine Coop page)
		// — the exact unreliability this whole check exists to route
		// around would then make the check whether to APPLY the check
		// unreliable too. isCoopGeneratedPage strips ALL whitespace
		// (spaces and any newline, spurious or real) before matching, so
		// a spurious mid-token break can't hide the signature either.
		if !isCoopGeneratedPage(text) {
			return text, nil
		}
		trueLines := trueVisualLineCount(page)
		diff := trueLines - nl
		if diff < 0 {
			diff = -diff
		}
		if trueLines == 0 || diff <= lineCountDivergenceTolerance {
			return text, nil
		}
		// nl clears the old bare line-count floor but still doesn't look
		// plausible against the position-based estimate — same "GetPlainText's
		// newline count can't be trusted for this page" situation
		// minPlausibleLines exists to catch, just the opposite shape (too
		// many/too few relative to trueLines rather than too few in
		// absolute terms). Fall through to the same reconstruction attempt
		// and safety net used below.
	}
	runs := contentRuns(page)
	if correctedRunTables != nil {
		runs = redecodeRuns(runs, correctedRunTables)
	}
	reconstructed, ok := reconstructLinesFromRuns(page, runs)
	if !ok {
		return text, nil
	}
	// Guard against the reconstruction itself scrambling character
	// order for PDFs whose content-stream text-positioning this
	// per-character Y-bucketing doesn't handle correctly. Confirmed on
	// a real archived PDF (103231203-00): the same approach that
	// correctly reconstructs 103157888-00 into readable lines instead
	// turned this one's "Vendor: 22856" into scrambled, unrecognizable
	// character soup — apparently some PDF generators lay out text in
	// an order where naive per-character Y/X sorting doesn't reproduce
	// true reading order. GetPlainText's OWN character order is always
	// correct even on the pages this whole fallback exists for (it only
	// fails to insert line breaks, never reorders characters), so only
	// trust the reconstruction when it's at least as recognizable as
	// the original: if the original text identifies as a known vendor
	// but the reconstruction no longer does, prefer the original
	// (accepting that file's line-dependent parsing, e.g.
	// coop.ExtractProducts, stays as limited as it would have been
	// without this fallback at all) over silently feeding corrupted
	// text into every downstream parser.
	if vendor.Identify(text) != "" && vendor.Identify(reconstructed) == "" {
		return text, nil
	}
	return reconstructed, nil
}

// rowYJitterTolerance: points. Two text runs belong to the same visual
// row if their Y positions are within this distance of the row's own
// reference Y (its first, topmost run). Confirmed necessary on a real
// archived Coop PDF (103145712-00): individual glyphs of the SAME word
// ("SKU", "S"/"K"/"U") reported Y values only ~0.05-0.15pt apart, but
// straddling different sides of an integer boundary (608.966/609.015/
// 609.065) — hard int64-truncated bucketing (the original approach)
// split them into 2 different "rows", scrambling reading order once
// those fragments got sorted alongside every other row on the page. Real
// row-to-row spacing on this same PDF measured ~6.8pt (591.24 -> 584.4),
// nearly 50x this tolerance, so genuinely distinct rows are never at
// risk of merging.
const rowYJitterTolerance = 1.5

// clusterRowsByY groups text runs into visual rows by Y proximity (see
// rowYJitterTolerance), ordered top-to-bottom (PDF Y increases upward).
// Shared by reconstructLinesFromContent (which also needs each row's own
// members, in original run order) and trueVisualLineCount (which only
// needs the row count) so both agree on what counts as one visual row.
func clusterRowsByY(texts []pdf.Text) [][]pdf.Text {
	sorted := make([]pdf.Text, len(texts))
	copy(sorted, texts)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Y > sorted[j].Y })

	var rows [][]pdf.Text
	var rowRefY float64
	for _, t := range sorted {
		if len(rows) == 0 || rowRefY-t.Y > rowYJitterTolerance {
			rows = append(rows, nil)
			rowRefY = t.Y
		}
		last := len(rows) - 1
		rows[last] = append(rows[last], t)
	}
	return rows
}

// pageRotation reads a page's inherited /Rotate entry (PDF spec: MAY be
// inherited from an ancestor Pages node, not always present directly on
// the page dict), normalized to one of 0/90/180/270. Returns 0 (no
// rotation) if absent anywhere in the chain — the overwhelmingly common
// case, and the correct default per spec.
func pageRotation(page pdf.Page) int {
	for v := page.V; !v.IsNull(); v = v.Key("Parent") {
		r := v.Key("Rotate")
		if r.IsNull() {
			continue
		}
		n := int(r.Int64()) % 360
		if n < 0 {
			n += 360
		}
		return n
	}
	return 0
}

// rotateForReading returns texts with X/Y replaced by reading-order
// coordinates: Y for row clustering (largest Y first, matching Rotate
// 0's own convention), X for measuring within-row DISTANCE only — see
// reconstructRotatedPage's own doc comment for why within-row ORDER
// comes from original stream order rather than sorting by this X value,
// even though the value itself is still needed to size gaps between
// stream-adjacent runs.
//
// Confirmed empirically against a real archived Coop PDF with /Rotate
// 90 (103145712-00): "POM343"'s own 6 characters, read in stream (and
// visual reading) order, had CONSTANT raw X and raw Y increasing by the
// font's own per-glyph advance — i.e. in raw content-stream space, the
// WITHIN-row axis is raw Y, not raw X — and successive visual ROWS
// (confirmed via distinct field labels appearing later in the content
// stream) had raw X increasing by roughly one line height per row, so
// -rawX (descending for later rows, matching Rotate 0's own convention)
// is the correct row-clustering key. Before this transform,
// clusterRowsByY bucketed by raw Y directly, treating what is actually
// the WITHIN-row axis as if it were the ROW axis — every row split into
// fragments interleaved with fragments of every OTHER row once naively
// sorted (confirmed: output like "KU Discounts -\nS" for what should
// read "SKU Discounts -" on one line).
func rotateForReading(texts []pdf.Text, rotation int) []pdf.Text {
	if rotation == 0 {
		return texts
	}
	out := make([]pdf.Text, len(texts))
	copy(out, texts)
	for i, t := range out {
		switch rotation {
		case 90:
			out[i].X, out[i].Y = t.Y, -t.X
		case 180:
			out[i].X, out[i].Y = -t.X, -t.Y
		case 270:
			out[i].X, out[i].Y = -t.Y, t.X
		}
	}
	return out
}

// indexedText carries a text run's original position in
// Page.Content().Text — the order the PDF generator actually drew it in
// — alongside the run itself, for reconstructRotatedPage's stream-order
// reconstruction (see its own doc comment for why original draw order,
// not spatial X, is the reliable within-row ordering for a rotated
// page).
type indexedText struct {
	pdf.Text
	idx int
}

// clusterRowsByYIndexed is clusterRowsByY's sibling for callers that
// need each row's members in ORIGINAL STREAM ORDER rather than opaque
// pdf.Text values — see reconstructRotatedPage.
func clusterRowsByYIndexed(texts []pdf.Text) [][]indexedText {
	indexed := make([]indexedText, len(texts))
	for i, t := range texts {
		indexed[i] = indexedText{t, i}
	}
	sort.SliceStable(indexed, func(i, j int) bool { return indexed[i].Y > indexed[j].Y })

	var rows [][]indexedText
	var rowRefY float64
	for _, t := range indexed {
		if len(rows) == 0 || rowRefY-t.Y > rowYJitterTolerance {
			rows = append(rows, nil)
			rowRefY = t.Y
		}
		last := len(rows) - 1
		rows[last] = append(rows[last], t)
	}
	return rows
}

// reconstructRotatedPage rebuilds a rotated page's text using each row's
// members in ORIGINAL CONTENT-STREAM ORDER, not spatial X position —
// deliberately different from buildTextFromRows (used for Rotate-0
// pages), which sorts by X. Two things specific to rotated pages make
// stream order necessary, discovered empirically on two real archived
// Coop /Rotate 90 PDFs:
//
//  1. X-sorting needs a reliable sign for "which direction is rightward"
//     on the within-row axis, and that sign is NOT predictable from
//     /Rotate alone — 103145712-00 and 103269932-00 share the same
//     /Rotate 90 value but read in opposite raw-axis directions. Stream
//     order sidesteps the question entirely: whichever direction the
//     generator drew characters in IS reading order, no sign to guess.
//  2. Some of this generator's fields are drawn with SPURIOUS padding
//     space runs positioned earlier in Y than they "should" be relative
//     to the field's real content (confirmed: 103269932-00's SKU
//     "3547984-5" has 2 extra space runs positioned mid-digit in raw Y,
//     landing between real digits once X/Y-sorted, producing corrupted
//     output like "3 5 47984-5" instead of "3547984-5 "). These padding
//     runs are emitted in the CORRECT position in the content stream
//     (immediately after the real field content, before the next
//     field's), so stream order places them correctly while spatial
//     sorting does not.
//
// Word-gap detection still needs a distance check, measured between
// STREAM-adjacent runs' transformed X (via rotateForReading), not
// sorted-adjacent ones — needed because this generator sometimes has NO
// glyph at all (not even a drawn space) between two fields with a real
// visual gap (confirmed: "...Time: 18:16:19Purchase OrderP/O Number:..."
// — "Time:" ends and "Purchase" begins with zero characters, drawn or
// otherwise, between them; stream order alone glues these together,
// which broke coop.CountPOsOnPage's own regex on "OrderP/O").
//
// The threshold itself is computed PER PAGE (rotatedPageGapThreshold),
// not the fixed gapThreshold buildTextFromRows uses — a third real
// archived Coop PDF (103231217-00) confirmed a fixed threshold cannot
// serve every page: its own per-character advance is a uniform 4.21pt
// (vs. 103145712-00's uniform 0.05pt), so gapThreshold=2.0 sits BETWEEN
// two different real pages' normal character spacing, correctly
// distinguishing one page's real word gaps from noise while
// misclassifying the other page's every single character AS a word gap
// ("P O M 3 4 3" instead of "POM343"). This generator's own per-page
// character advance is otherwise remarkably uniform (confirmed via raw
// per-run gap dumps: the same 3-4 decimal-place value repeats for
// hundreds of consecutive runs on a given page), which is exactly what
// makes a per-page MEDIAN gap a reliable proxy for "one normal character
// step" on THAT page — see gapThresholdMultiplier for how far above that
// step the threshold sits, and why the answer is "half a step", not the
// order of magnitude an earlier, narrower sample suggested.
func reconstructRotatedPage(texts []pdf.Text, rotation int) string {
	rotated := rotateForReading(texts, rotation)
	rows := clusterRowsByYIndexed(rotated)
	for _, items := range rows {
		sort.SliceStable(items, func(i, j int) bool { return items[i].idx < items[j].idx })
	}
	threshold := rotatedPageGapThreshold(rows)

	var b strings.Builder
	for _, items := range rows {
		lastX, lastW := -1.0, 0.0
		for _, it := range items {
			if it.S == "\n" {
				continue
			}
			if lastX >= 0 {
				gap := it.X - (lastX + lastW)
				if gap < 0 {
					gap = -gap
				}
				if gap > threshold {
					b.WriteString(" ")
				}
			}
			lastX, lastW = it.X, it.W
			b.WriteString(it.S)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// gapThresholdMultiplier scales a page's own median stream-adjacent gap
// (rotatedPageGapThreshold's "one normal character step" estimate) up
// to a word-gap threshold.
//
// 1.5 means "more than one and a half character steps of empty space",
// i.e. room for at least one character that was not drawn — which on
// this generator is exactly what a space IS. Some of its pages draw no
// space glyph at all and simply advance past the slot, so every gap on
// such a page is a whole number of steps: one step inside a word, two or
// more wherever the text really has a space. 1.5 is the midpoint between
// those two, and nothing on such a page ever lands in between.
//
// This was 10.0, chosen when the only rotated pages sampled were ones
// whose median stream-adjacent gap is a near-zero TOUCHING distance
// (0.05pt on 103145712-00) rather than a character step, making their
// real word gaps ~74x the median and any multiplier in between look
// equally safe. It is not: on 103909234-00 the median gap is one full
// 3.602pt advance and the real column gaps are only 4-10x it, so 10x
// swallowed them and ran four numeric columns into one token. Pages of
// the touching-distance kind are unaffected either way — 1.5 x 0.05 is
// far below the fixed gapThreshold floor rotatedPageGapThreshold applies
// underneath, so they keep the same 2.0pt threshold they always had.
const gapThresholdMultiplier = 1.5

// rotatedPageGapThreshold estimates a word-gap distance threshold
// specific to THIS page, rather than trusting one fixed value (see
// reconstructRotatedPage's doc comment for why a fixed value provably
// cannot serve every page this generator produces). Collects every
// stream-adjacent, same-row gap on the page, takes the median as a proxy
// for "one normal character step" on this specific page, and scales it
// up by gapThresholdMultiplier. Falls back to the fixed gapThreshold
// (buildTextFromRows' own calibrated value) when there's not enough data
// to compute a meaningful median, or when the scaled value would
// actually be SMALLER than that floor — never make word-gap detection
// more trigger-happy than the already-proven-safe baseline.
func rotatedPageGapThreshold(rows [][]indexedText) float64 {
	var gaps []float64
	for _, items := range rows {
		lastX, lastW := -1.0, 0.0
		started := false
		for _, it := range items {
			if it.S == "\n" {
				continue
			}
			if started {
				gap := it.X - (lastX + lastW)
				if gap < 0 {
					gap = -gap
				}
				if gap > 0 {
					gaps = append(gaps, gap)
				}
			}
			lastX, lastW = it.X, it.W
			started = true
		}
	}
	if len(gaps) == 0 {
		return gapThreshold
	}
	sort.Float64s(gaps)
	median := gaps[len(gaps)/2]
	threshold := median * gapThresholdMultiplier
	if threshold < gapThreshold {
		return gapThreshold
	}
	return threshold
}

// reconstructLinesFromContent rebuilds a line-structured page text
// directly from each text run's own (X, Y) position — bypassing
// GetPlainText's/GetTextByRow's content-stream-operator-based line
// detection (both of which report every run on this PDF family at the
// same Y position, apparently because the library's BT/T*/Td state
// tracking used by walkTextBlocks doesn't handle this generator's
// positioning operators, even though Page.Content()'s lower-level walk
// does compute distinct per-run Y coordinates correctly — confirmed by
// inspecting both against the same real archived PDF). For a rotated
// page (pageRotation != 0), delegates to reconstructRotatedPage — see
// its own doc comment for why stream order, not spatial sorting, is
// needed there. Otherwise (the overwhelmingly common Rotate-0 case),
// runs are clustered into rows by Y proximity (see rowYJitterTolerance),
// rows ordered top-to-bottom (PDF Y increases upward), and within a row,
// runs ordered left-to-right by X with a space inserted wherever there's
// a visible horizontal gap (mirrors normal word spacing; a small
// negative/zero gap between two runs already means they're touching,
// e.g. mid-word kerning splits).
func reconstructLinesFromContent(page pdf.Page) (string, bool) {
	return reconstructLinesFromRuns(page, contentRuns(page))
}

// reconstructLinesFromRuns is reconstructLinesFromContent over runs the
// caller supplies rather than page.Content()'s own. Split out for pages
// whose CMap is broken: their runs carry the right coordinates but the
// wrong characters, so extractPageText re-decodes them through
// correctedFontTables first and passes the result here. The geometry —
// rotation, row clustering, gap-to-space — is identical either way.
func reconstructLinesFromRuns(page pdf.Page, texts []pdf.Text) (string, bool) {
	if len(texts) == 0 {
		return "", false
	}

	if rotation := pageRotation(page); rotation != 0 {
		return reconstructRotatedPage(texts, rotation), true
	}
	return buildTextFromRows(clusterRowsByY(texts)), true
}

// redecodeRuns replaces every run's text with the same bytes decoded
// through the corrected per-font table (see correctedFontTables), leaving
// its position untouched. A run whose font has no table, or whose text is
// not raw single-byte codes, is passed through unchanged rather than
// mangled.
func redecodeRuns(texts []pdf.Text, byFont map[string]map[byte]rune) []pdf.Text {
	out := make([]pdf.Text, len(texts))
	copy(out, texts)
	step := medianAdjacentStep(texts)
	for i := range out {
		// Runs the broken CMap decoded to U+000A need care. On
		// 103823984-00 that code is the LETTER 'e', so re-decoding all of
		// them restores "Vendor" and "Software" — but the page also
		// carries 77 copies of the same code as layout artifacts (a
		// second glyph drawn on a slot already taken) and one at the end
		// of each visual row, and re-decoding those sprinkles a stray
		// letter through the text ("Currency- VeND Viet Nam Dong"). The
		// two are told apart by geometry, not by code: a real letter is
		// followed by the next glyph exactly one step along, while an
		// artifact's successor sits on the same spot and a row-ending
		// marker's is a whole row away. Measured on this page, that rule
		// selects exactly 47 runs — precisely the number of 'e'
		// characters in the page's true text.
		//
		// An artifact keeps its U+000A so the row builders' existing skip
		// still drops it, rather than teaching them a second rule for the
		// same thing.
		if out[i].S == "\n" && !advancesOneStep(texts, i, step) {
			continue
		}
		table, ok := byFont[out[i].Font]
		if !ok {
			continue
		}
		var b strings.Builder
		for _, r := range out[i].S {
			if r > 0xFF {
				b.WriteRune(r)
				continue
			}
			if ch, ok := table[byte(r)]; ok {
				b.WriteRune(ch)
			} else {
				b.WriteRune(utf8.RuneError)
			}
		}
		out[i].S = b.String()
	}
	return out
}

// gapThreshold: points; separates real word gaps from touching/kerned
// runs within the same word. Calibrated against two real archived
// PDFs with different font-width behavior: one (103157888-00) where
// this library reports W=0 for every glyph (word gaps then come only
// from literal " " glyphs, so this threshold is moot there), and one
// (103311304-00) where real per-glyph widths ARE reported and
// same-word adjacent-glyph gaps measured up to ~2.0pt while the
// smallest real word-to-word gap measured ~9.7pt.
//
// Note: some archived PDFs render certain field LABELS (seen: "P/O
// Number", "Sub Total", "Total") with deliberately wide letter
// tracking baked into the glyph positions themselves — no threshold
// distinguishes that from a real word gap, since the gap magnitude
// is genuinely the same either way for those specific labels. Tried
// raising this to 4.0 to chase that case; it neither fixed nor broke
// anything across all 155 golden fixtures (verified empirically), so
// left at the value with the clearer direct justification above.
// coop.CountPOsOnPage tolerates the result via spacedPattern (see
// dispatch.go) rather than this threshold trying to fully solve it.
const gapThreshold = 2.0

// buildTextFromRows concatenates each row's runs left-to-right by X,
// inserting a space at visible horizontal gaps (see gapThreshold),
// joining rows with a newline. Shared by reconstructLinesFromContent's
// primary and rotation-mirrored candidates so both go through identical
// gap/skip logic.
func buildTextFromRows(rows [][]pdf.Text) string {
	for _, items := range rows {
		sort.SliceStable(items, func(i, j int) bool { return items[i].X < items[j].X })
	}
	pitch := medianGlyphPitch(rows)
	var b strings.Builder
	for _, items := range rows {
		items = dropOverdrawnSpaces(items, pitch)
		lastX, lastW := -1.0, 0.0
		for _, it := range items {
			// Some real archived PDFs from this same generator family embed
			// a literal U+000A (newline) as its own zero-width glyph run —
			// confirmed present mid-token, e.g. between the "1" and "0" of
			// a P/O number's digit run in 103226908-00 — apparently an
			// artifact of whatever internal text-substitution process
			// generated the report, not a real drawn character. Trusting
			// it (as both GetPlainText and an earlier version of this
			// function did) splits a single token across output lines; it
			// carries no visual position of its own worth preserving, so
			// skip it entirely rather than writing it into the row or
			// letting it perturb the next glyph's gap calculation.
			if it.S == "\n" {
				continue
			}
			// A glyph that starts no more than one ordinary character
			// step after the previous one is the next character of the
			// same word, whatever the gap after the previous glyph's own
			// width says (see monospaceStepSlack).
			if lastX >= 0 && it.X-(lastX+lastW) > gapThreshold &&
				(pitch <= 0 || it.X-lastX > pitch*monospaceStepSlack) {
				b.WriteString(" ")
			}
			b.WriteString(it.S)
			lastX, lastW = it.X, it.W
		}
		b.WriteString("\n")
	}
	return b.String()
}

// monospaceStepSlack: how many ordinary character steps (see
// medianGlyphPitch) a glyph may start after the previous one and still
// count as the next character of the same word.
//
// Needed for terminal screens printed to PDF (confirmed: Coop PO
// 105384592-00, "Session B - [24 x 80]" printed by pdfFactory Pro). The
// screen is a fixed character grid, but the PDF draws it in proportional
// Arial and fakes the grid with per-character spacing (Tc), so every glyph
// STARTS exactly one pitch (3.79pt) after the previous one while a narrow
// glyph like "i" or "1" ENDS 2pt or more before the next starts. The
// width-based gap alone therefore put a space after every narrow letter
// ("V endor:   22856", "Bi l l  To"), which broke Coop's own Vendor
// marker and with it the whole order. Real spaces on such a page are
// literal " " glyphs, so dropping width-based gaps up to 1.5 steps loses
// none of them; and on a proportional page a real word gap without a
// space glyph is several steps wide, far past this limit.
const monospaceStepSlack = 1.5

// overdrawnSlack: fraction of one character step within which a space
// glyph and a visible glyph count as drawn on the same spot.
const overdrawnSlack = 0.3

// dropOverdrawnSpaces removes space glyphs drawn on the same spot as a
// visible glyph of the same row (items sorted by X).
//
// The same terminal-screen PDFs monospaceStepSlack describes draw a
// blank cell and then the first letter of the next field on top of it,
// the letter starting 0.05pt EARLIER than the space. Sorted by X, the
// letter then comes first and the space after it — "V endor:", "D ate:",
// "E ntry Date" — splitting the very labels the parsers look for. The
// letter is what is visible there, so the space is dropped. pitch 0 (no
// step could be measured) leaves the row untouched.
func dropOverdrawnSpaces(items []pdf.Text, pitch float64) []pdf.Text {
	if pitch <= 0 {
		return items
	}
	slack := pitch * overdrawnSlack
	overdrawn := func(i int) bool {
		if items[i].S != " " {
			return false
		}
		for _, j := range []int{i - 1, i + 1} {
			if j >= 0 && j < len(items) && strings.TrimSpace(items[j].S) != "" && math.Abs(items[j].X-items[i].X) <= slack {
				return true
			}
		}
		return false
	}
	out := items[:0:0]
	for i := range items {
		if !overdrawn(i) {
			out = append(out, items[i])
		}
	}
	return out
}

// medianGlyphPitch is the median start-to-start distance between
// horizontally adjacent glyphs within rows (already sorted by X) — one
// ordinary character step. 0 when there are no such pairs.
func medianGlyphPitch(rows [][]pdf.Text) float64 {
	var steps []float64
	for _, items := range rows {
		lastX := math.NaN()
		for _, it := range items {
			if it.S == "\n" {
				continue
			}
			if !math.IsNaN(lastX) {
				if d := it.X - lastX; d > 0 {
					steps = append(steps, d)
				}
			}
			lastX = it.X
		}
	}
	if len(steps) == 0 {
		return 0
	}
	sort.Float64s(steps)
	return steps[len(steps)/2]
}

// medianAdjacentStep estimates one normal glyph step on a page: the
// median distance between stream-adjacent text runs. A report page is
// overwhelmingly ordinary character-after-character advances, so the
// median lands on that step and ignores the artifacts and row jumps
// mixed in. Same idea as rotatedPageGapThreshold's own median, kept
// separate because that one measures gaps WITHIN an already-built row.
func medianAdjacentStep(texts []pdf.Text) float64 {
	if len(texts) < 2 {
		return 0
	}
	steps := make([]float64, 0, len(texts)-1)
	for i := 0; i+1 < len(texts); i++ {
		steps = append(steps, math.Hypot(texts[i+1].X-texts[i].X, texts[i+1].Y-texts[i].Y))
	}
	sort.Float64s(steps)
	return steps[len(steps)/2]
}

// stepTolerance: fraction of one normal step a real advance may differ
// by. The measured spread on 103823984-00 is under 0.01% (every ordinary
// step is 3.3612 to four decimals), so 10% is loose enough to survive a
// page whose steps are less uniform while still nowhere near either
// thing it must exclude: an artifact advances ~0, a row jump many steps.
const stepTolerance = 0.1

// advancesOneStep reports whether the run at i is followed by a glyph
// exactly one normal step along — i.e. whether it occupies a slot of its
// own in the text rather than being an artifact drawn on top of its
// neighbour or a marker at the end of a row.
func advancesOneStep(texts []pdf.Text, i int, step float64) bool {
	if step <= 0 || i+1 >= len(texts) {
		return false
	}
	d := math.Hypot(texts[i+1].X-texts[i].X, texts[i+1].Y-texts[i].Y)
	return math.Abs(d-step) <= step*stepTolerance
}
