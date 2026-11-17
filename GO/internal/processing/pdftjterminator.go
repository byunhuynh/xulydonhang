package processing

import (
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// contentRuns is page.Content().Text without the runs the library made up.
//
// ledongthuc/pdf's Content() ends every TJ operator with showText("\n"),
// and showText decodes that byte through the CURRENT FONT like any drawn
// glyph. Where the font maps code 0x0A to nothing printable the run comes
// out as "\n" and the row builders already skip it (see buildTextFromRows).
// But a subset font numbers its glyphs in order of first use, so 0x0A can
// be any real character: on real PO 105040155-00 (a JDA report printed
// through Ghostscript, Consolas subset) it is the digit '7', and a stray
// '7' landed at every 51-column block boundary — "Currency- V7ND Viet Nam
// Dong", "Vendor: 228567" — which broke the VND header cut and let the PO
// number "105040155-00" be read as SKU 5040155-0.
//
// Such a run is told apart from a real '7' by WHERE it came from, not by
// what it says or where it sits: syntheticTJTerminators replays the
// content stream and marks the exact run each TJ's terminator produced.
// Only runs that did NOT decode to "\n" are dropped here, so every page
// whose terminators already read as "\n" — all other archived PDFs,
// including the ones whose redecodeRuns logic depends on seeing those
// "\n" runs — gets exactly the runs it got before.
func contentRuns(page pdf.Page) []pdf.Text {
	runs := page.Content().Text
	synthetic, ok := syntheticTJTerminators(page, len(runs))
	if !ok {
		return runs
	}
	out := runs[:0:0]
	for i, run := range runs {
		if synthetic[i] && run.S != "\n" {
			continue
		}
		out = append(out, run)
	}
	return out
}

// syntheticTJTerminators replays page's content stream the way Content()
// does — same operators producing runs, same font switching on Tf, one
// run per decoded rune — and marks the index of the run each TJ's trailing
// showText("\n") produced. ok=false when the replay does not account for
// exactly runCount runs (or the stream panics part-way, as Content() would
// too); callers then keep the runs untouched rather than drop the wrong
// ones.
func syntheticTJTerminators(page pdf.Page, runCount int) (synthetic []bool, ok bool) {
	defer func() {
		if recover() != nil {
			synthetic, ok = nil, false
		}
	}()
	if page.V.IsNull() || page.V.Key("Contents").Kind() == pdf.Null {
		return nil, false
	}

	var enc pdf.TextEncoding
	decodedLen := func(s string) int {
		if enc != nil {
			s = enc.Decode(s)
		}
		return utf8.RuneCountInString(s)
	}

	synthetic = make([]bool, runCount)
	n := 0
	overflow := false
	pdf.Interpret(page.V.Key("Contents"), func(stk *pdf.Stack, op string) {
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}
		switch op {
		case "Tf":
			if len(args) == 2 {
				enc = page.Font(args[0].Name()).Encoder()
			}
		case "\"", "'", "Tj":
			if len(args) > 0 {
				n += decodedLen(args[len(args)-1].RawString())
			}
		case "TJ":
			if len(args) != 1 {
				return
			}
			v := args[0]
			for i := 0; i < v.Len(); i++ {
				if x := v.Index(i); x.Kind() == pdf.String {
					n += decodedLen(x.RawString())
				}
			}
			for k := 0; k < decodedLen("\n"); k++ {
				if n >= runCount {
					overflow = true
					return
				}
				synthetic[n] = true
				n++
			}
		}
	})
	if overflow || n != runCount {
		return nil, false
	}
	return synthetic, true
}
