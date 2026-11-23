package mrdiy

import (
	"reflect"
	"strings"
	"testing"
)

// header builds the part of a real order's page text (as this repo's
// extractPageTexts returns it) that ParseOrderInfo reads.
func header(po, date, validDate, deliveryDate, printDate string) string {
	return "\nP U R C H A S E   O R D E R\nPLU\nCODE\n\nDESCRIPTION\nSIZE\nQTY\nTOTAL\n\nAV091\nCTY CP HA THANH LONG AN 1\n" +
		"[ SUPPLIER ]\nCONTACT :\nMR.NHAN\nREMARK\nRe_Order_Regular\nDATE :\nOUR REF NO :\n" + po + "\n" + date + "\nPAGE :\n1\nORDER BY\n\n" +
		"VALID DATE\n\n" + validDate + "\n\nMARDYN\n\nDELIVERY DATE\n\n" + deliveryDate + "\n\n[ SHIP TO ]\nVNHQ\n" + printDate + "\nPRINT DATE :\n\n30 DAYS\n" +
		"Company ID:\n\nCONTACT :\n0317734828\nCÔNG TY TNHH CÚC TÂY TRADING\nVAT/GST No.\n1102018142\n"
}

// realTable25795 is PO 0000025795's table, verbatim.
const realTable25795 = "3201407\nBLUE HERBAL LAUNDRY SOFTENER 2.1L\n1/8\n\n184\n\n11,459,888.00\n\n1)\n8936156730244\n62,282\n\n" +
	"3201417\nBLUE WM DRUM CLEANER POWDER 450G\n1/20\n\n720\n\n16,557,120.00\n\n2)\n8936156730671\n22,996\n\n" +
	"3201419\nBLUE TOILET DROP-IN BOTTLE 180G FLORAL\n1/24\n\n2,136\n\n50,986,320.00\n\n3)\n8809174900138\n23,870\n\n" +
	"3201890\nBLUE GLASS CLEANER 560ML\n1/24\n\n840\n\n10,084,200.00\n\n4)\n8936156732279\n12,005\n\n" +
	"Subtotal VATABLE  :\n\n89,087,528.00\n\nSUB TOTAL DISCOUNT :\n\n0.00\n\nGrand Total Inclusive of VAT :\n\n96,214,531.00\n"

func TestParseOrderInfo_ReadsDayFirstDates(t *testing.T) {
	got, ok := ParseOrderInfo(header("0000025795", "17/11/2026", "10/12/2026", "10/12/2026", "18/11/2026") + realTable25795)
	want := OrderInfo{PONumber: "0000025795", EntryDate: "17/11/2026", CancelDate: "10/12/2026"}
	if !ok || got != want {
		t.Fatalf("ParseOrderInfo = %+v, %v; want %+v", got, ok, want)
	}
}

// PO 0000021183 prints its dates month-first.
func TestParseOrderInfo_ReadsMonthFirstDates(t *testing.T) {
	got, ok := ParseOrderInfo(header("0000021183", "6/22/2026", "7/17/2026", "7/17/2026", "6/22/2026"))
	want := OrderInfo{PONumber: "0000021183", EntryDate: "22/06/2026", CancelDate: "17/07/2026"}
	if !ok || got != want {
		t.Fatalf("ParseOrderInfo = %+v, %v; want %+v", got, ok, want)
	}
}

func TestParseOrderInfo_ResolvesAmbiguousDatesByTheDeliveryGap(t *testing.T) {
	cases := []struct {
		name                  string
		date, delivery        string
		wantEntry, wantCancel string
	}{
		// Day-first: 10 Jan → 5 Feb. Month-first would deliver before ordering.
		{"day-first", "10/01/2026", "05/02/2026", "10/01/2026", "05/02/2026"},
		// Month-first: Jan 10 → Feb 5. Day-first would be 1 Oct → 2 May.
		{"month-first", "1/10/2026", "2/5/2026", "10/01/2026", "05/02/2026"},
		// Both readings plausible: padded is taken as day-first.
		{"padded tie", "06/07/2026", "07/08/2026", "06/07/2026", "07/08/2026"},
		// Unpadded tie is taken as month-first, like PO 0000021183.
		{"unpadded tie", "6/7/2026", "7/8/2026", "07/06/2026", "08/07/2026"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseOrderInfo(header("0000000001", c.date, c.delivery, c.delivery, c.date))
			if !ok || got.EntryDate != c.wantEntry || got.CancelDate != c.wantCancel {
				t.Fatalf("got %+v, %v; want %s → %s", got, ok, c.wantEntry, c.wantCancel)
			}
		})
	}
}

func TestParseOrderInfo_RejectsContradictoryDates(t *testing.T) {
	if got, ok := ParseOrderInfo(header("0000000001", "6/22/2026", "17/07/2026", "17/07/2026", "6/22/2026")); ok {
		t.Fatalf("ParseOrderInfo = %+v, want ok=false for a page mixing M/D and D/M", got)
	}
}

func TestExtractProducts_ReadsTheRealOrderTable(t *testing.T) {
	got := ExtractProducts(header("0000025795", "17/11/2026", "10/12/2026", "10/12/2026", "18/11/2026") + realTable25795)
	want := []Product{
		{PLU: "3201407", Description: "BLUE HERBAL LAUNDRY SOFTENER 2.1L", Barcode: "8936156730244", Qty: "184", Total: "11,459,888.00", UnitCost: "62,282"},
		{PLU: "3201417", Description: "BLUE WM DRUM CLEANER POWDER 450G", Barcode: "8936156730671", Qty: "720", Total: "16,557,120.00", UnitCost: "22,996"},
		{PLU: "3201419", Description: "BLUE TOILET DROP-IN BOTTLE 180G FLORAL", Barcode: "8809174900138", Qty: "2,136", Total: "50,986,320.00", UnitCost: "23,870"},
		{PLU: "3201890", Description: "BLUE GLASS CLEANER 560ML", Barcode: "8936156732279", Qty: "840", Total: "10,084,200.00", UnitCost: "12,005"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractProducts =\n%+v\nwant\n%+v", got, want)
	}
}

func TestExtractProducts_JoinsAWrappedDescription(t *testing.T) {
	table := strings.Replace(realTable25795, "BLUE GLASS CLEANER 560ML", "BLUE GLASS CLEANER\n560ML", 1)
	got := ExtractProducts(header("0000025795", "17/11/2026", "10/12/2026", "10/12/2026", "18/11/2026") + table)
	if len(got) != 4 || got[3].PLU != "3201890" || got[3].Description != "BLUE GLASS CLEANER 560ML" {
		t.Fatalf("ExtractProducts = %+v", got)
	}
}

func TestParseSubtotal(t *testing.T) {
	if got, ok := ParseSubtotal(realTable25795); !ok || got != "89,087,528.00" {
		t.Fatalf("ParseSubtotal = %q, %v", got, ok)
	}
	if _, ok := ParseSubtotal(strings.Split(realTable25795, "Subtotal")[0]); ok {
		t.Fatal("ParseSubtotal ok=true on a page with no subtotal")
	}
}
