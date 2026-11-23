// Package mrdiy parses MR.DIY purchase orders ("P U R C H A S E   O R D E R",
// issued by CÔNG TY TNHH CÚC TÂY TRADING, tax code 0317734828).
//
// It ports xulydonhang.py's MR.DIY branch (process_file's
// `vendor == "MR.DIY"` and tach_san_pham_DIY), reading the same values
// but checking each row's shape instead of trusting fixed offsets. The
// four real orders available when this was written (PO 0000021183,
// 0000023458 and its revised _v2, 0000025795, all for supplier AV091 /
// HTLA1) show the layout this repo's extractPageTexts produces: every
// table cell on its own line, each row printed as
//
//	PLU code, description, size ("1/20"), quantity, line total,
//	"N)" row marker, barcode, unit cost
//
// so the "N)" marker anchors a row and its neighbours are validated by
// pattern. The table is closed by "Subtotal VATABLE  :", whose value the
// caller compares with the sum of the rows.
//
// The orders do not agree on a date format: PO 0000021183 prints
// "6/22/2026" (M/D/YYYY) while the others print "17/11/2026"
// (DD/MM/YYYY). ParseOrderInfo works out which one a page uses from all
// of its dates together (see resolveDateOrder).
package mrdiy

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	rowMarkerPattern = regexp.MustCompile(`^(\d{1,3})\)$`)
	pluPattern       = regexp.MustCompile(`^\d{5,10}$`)
	sizePattern      = regexp.MustCompile(`^\d+\s*/\s*\d+$`)
	barcodePattern   = regexp.MustCompile(`^\d{8,14}$`)
	numberPattern    = regexp.MustCompile(`^\d{1,3}(?:,\d{3})*(?:\.\d+)?$|^\d+(?:\.\d+)?$`)
	poPattern        = regexp.MustCompile(`^\d{6,12}$`)
	datePattern      = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`)
)

// OrderInfo is everything the page header carries about the order.
type OrderInfo struct {
	PONumber string
	// EntryDate is the "DATE :" value, normalized to DD/MM/YYYY.
	EntryDate string
	// CancelDate is the "DELIVERY DATE" value, normalized to DD/MM/YYYY —
	// the same field Python reads as the order's deadline.
	CancelDate string
}

// Product is one table row, numeric cells kept as printed.
type Product struct {
	PLU         string
	Description string
	Barcode     string
	Qty         string
	Total       string
	UnitCost    string
}

func splitLines(text string) []string {
	raw := strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func indexOf(lines []string, label string) int {
	for i, line := range lines {
		if strings.Contains(line, label) {
			return i
		}
	}
	return -1
}

// firstAfter returns the first of the next lookahead lines after label's
// line that matches pattern, or "".
func firstAfter(lines []string, label string, lookahead int, pattern *regexp.Regexp) string {
	idx := indexOf(lines, label)
	if idx < 0 {
		return ""
	}
	for i := idx + 1; i < len(lines) && i <= idx+lookahead; i++ {
		if pattern.MatchString(lines[i]) {
			return lines[i]
		}
	}
	return ""
}

// ParseOrderInfo reads the order header. The PO number and order date
// are the two lines after "OUR REF NO :" (Python's lines[i+1] and
// lines[i+2]); the deadline is the first date after "DELIVERY DATE".
// ok is false when any of them is missing or the dates cannot be read.
func ParseOrderInfo(text string) (OrderInfo, bool) {
	lines := splitLines(text)
	var info OrderInfo

	rawEntry := ""
	if idx := indexOf(lines, "OUR REF NO"); idx >= 0 {
		if idx+1 < len(lines) && poPattern.MatchString(lines[idx+1]) {
			info.PONumber = lines[idx+1]
		}
		if idx+2 < len(lines) && datePattern.MatchString(lines[idx+2]) {
			rawEntry = lines[idx+2]
		}
	}
	rawCancel := firstAfter(lines, "DELIVERY DATE", 3, datePattern)
	if info.PONumber == "" || rawEntry == "" || rawCancel == "" {
		return info, false
	}

	var allDates []string
	for _, line := range lines {
		if datePattern.MatchString(line) {
			allDates = append(allDates, line)
		}
	}
	monthFirst, ok := resolveDateOrder(rawEntry, rawCancel, allDates)
	if !ok {
		return info, false
	}
	entry, ok1 := parseDate(rawEntry, monthFirst)
	cancel, ok2 := parseDate(rawCancel, monthFirst)
	if !ok1 || !ok2 {
		return info, false
	}
	info.EntryDate = entry.Format("02/01/2006")
	info.CancelDate = cancel.Format("02/01/2006")
	return info, true
}

// parseDate reads a D/M/YYYY (or M/D/YYYY when monthFirst) date,
// rejecting impossible days such as 31/02.
func parseDate(s string, monthFirst bool) (time.Time, bool) {
	m := datePattern.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	day, month := a, b
	if monthFirst {
		day, month = b, a
	}
	if month < 1 || month > 12 || day < 1 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month {
		return time.Time{}, false
	}
	return t, true
}

// resolveDateOrder decides whether this page prints M/D/YYYY
// (monthFirst) or D/M/YYYY, in order of certainty:
//
//  1. A date that is only valid one way (a part above 12) settles it for
//     the whole page — "6/22/2026" can only be month-first.
//  2. Otherwise the reading under which the delivery date falls 0–120
//     days after the order date wins, if only one reading does.
//  3. Otherwise zero-padded dates ("05/09/2026") are taken as D/M — the
//     form every D/M order seen so far uses — and unpadded ones as M/D,
//     the form the one M/D order uses.
//
// ok is false only when the dates contradict each other (one only valid
// as D/M, another only as M/D).
func resolveDateOrder(entry, cancel string, all []string) (monthFirst, ok bool) {
	dmOnly, mdOnly := false, false
	for _, d := range all {
		_, dm := parseDate(d, false)
		_, md := parseDate(d, true)
		if dm && !md {
			dmOnly = true
		}
		if md && !dm {
			mdOnly = true
		}
	}
	switch {
	case dmOnly && mdOnly:
		return false, false
	case mdOnly:
		return true, true
	case dmOnly:
		return false, true
	}

	plausible := func(monthFirst bool) bool {
		e, ok1 := parseDate(entry, monthFirst)
		c, ok2 := parseDate(cancel, monthFirst)
		if !ok1 || !ok2 {
			return false
		}
		days := c.Sub(e).Hours() / 24
		return days >= 0 && days <= 120
	}
	dm, md := plausible(false), plausible(true)
	if dm != md {
		return md, true
	}

	m := datePattern.FindStringSubmatch(entry)
	padded := m != nil && len(m[1]) == 2 && len(m[2]) == 2
	return !padded, true
}

// ExtractProducts reads every product row between "VAT/GST No." and
// "Subtotal VATABLE" (the same window Python cuts with lamsachdonhang).
// A row is anchored on its "N)" marker: the barcode and unit cost follow
// it, and the quantity, line total and size precede it, with the PLU code
// above the (possibly wrapped) description.
func ExtractProducts(text string) []Product {
	lines := splitLines(text)
	start := indexOf(lines, "VAT/GST No.")
	if start < 0 {
		start = 0
	}
	end := len(lines)
	if idx := indexOf(lines, "Subtotal VATABLE"); idx >= 0 {
		end = idx
	}
	if start >= end {
		return nil
	}
	lines = lines[start:end]

	var products []Product
	for i, line := range lines {
		if !rowMarkerPattern.MatchString(line) || i < 5 || i+2 >= len(lines) {
			continue
		}
		total, qty, size := lines[i-1], lines[i-2], lines[i-3]
		barcode, unitCost := lines[i+1], lines[i+2]
		if !numberPattern.MatchString(total) || !numberPattern.MatchString(qty) || !sizePattern.MatchString(size) ||
			!barcodePattern.MatchString(barcode) || !numberPattern.MatchString(unitCost) {
			continue
		}
		// The PLU sits above the description, which may wrap.
		plu := -1
		for j := i - 4; j >= 0 && j >= i-7; j-- {
			if pluPattern.MatchString(lines[j]) {
				plu = j
				break
			}
		}
		if plu < 0 || plu == i-4 {
			continue
		}
		products = append(products, Product{
			PLU:         lines[plu],
			Description: strings.Join(lines[plu+1:i-3], " "),
			Barcode:     barcode,
			Qty:         qty,
			Total:       total,
			UnitCost:    unitCost,
		})
	}
	return products
}

// ParseSubtotal reads the "Subtotal VATABLE  :" value — the order's
// pre-VAT total. ok is false when the page has none (a page of a
// multi-page order that is not the last).
func ParseSubtotal(text string) (string, bool) {
	lines := splitLines(text)
	idx := indexOf(lines, "Subtotal VATABLE")
	if idx < 0 || idx+1 >= len(lines) || !numberPattern.MatchString(lines[idx+1]) {
		return "", false
	}
	return lines[idx+1], true
}
