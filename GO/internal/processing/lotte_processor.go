package processing

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"order-processor/internal/driveupload"
	"order-processor/internal/pdfpage"
	"order-processor/internal/processing/coop"
	"order-processor/internal/processing/excelwriter"
	"order-processor/internal/processing/lotte"
)

// lotteOrderNumber mirrors write_to_dondathang_lotte's order-number
// field (xulydonhang.py:2018): f'ĐĐH{vendor}{STT_donhang_str}' where
// vendor is the uppercased literal "LOTTE" and STT_donhang_str is
// f"-{po_number}".
func lotteOrderNumber(poNumber string) string {
	return fmt.Sprintf("ĐĐHLOTTE-%s", poNumber)
}

// processLotteSegment mirrors the Lotte branch of process_file
// (xulydonhang.py:9079-9139) plus write_to_dondathang_lotte
// (:1968-2318). Structurally identical to processSegment's promo-
// matching/bonus-row logic — write_to_dondathang_lotte calls the exact
// same helper functions Coop's write_to_dondathang does
// (find_price_by_sku, find_all_promotions_by_sku_and_time,
// extract_discount, check_value_in_sanpham, laycachbo_khuyenmai,
// tachtien_khuyenmai, layduoi_mahang), just with vendor="LOTTE" instead
// of "COOPMART"/"COOPFOOD". Two confirmed differences from Coop's path:
// (1) Lotte's promo value is used as-is — no SplitPromoText (that's
// Coop's cm/cf-bundling convention only, write_to_dondathang_lotte never
// calls tachkhuyenmai_coop); (2) no ShipTo-address special-casing (no
// COOPFOOD-equivalent concept for Lotte).
func (p *RealProcessor) processLotteSegment(filePath string, realPageNum int, text, pageLabel string) (OrderRow, error) {
	// Normalize before handing text to the lotte package: this repo's Go
	// PDF library (github.com/ledongthuc/pdf, unlike the PyMuPDF the
	// original Python used) inserts spurious blank lines into
	// GetPlainText's output for real Lotte PDFs — confirmed on the sample
	// fixture (đơn hàng/08-2026/260727-01013-00057.pdf): raw extraction
	// yields "", "", "", "Ord sheet", "", "2607270101300057", ... instead
	// of PyMuPDF's clean "Ord sheet", "2607270101300057", ... with no
	// blank lines at all. lotte.ExtractCancelDate/ExtractStoreName/
	// ExtractProducts locate content by marker match so blank lines don't
	// affect them, but lotte.ParseOrderInfo indexes the raw second line
	// directly (mirroring Python's lines[1], which is only correct
	// against PyMuPDF-shaped text) — stripping blank lines here
	// reconstructs that exact shape without touching the already-shipped
	// lotte package or the shared, Coop-tested extractPageTexts.
	text = stripBlankLines(text)

	info, err := lotte.ParseOrderInfo(text)
	if err != nil {
		return OrderRow{}, err
	}

	cancelDate := lotte.ExtractCancelDate(text, info.PONumber)
	storeName := lotte.ExtractStoreName(text, info.PONumber)
	shipTo := "Lotte " + storeName

	extracted := lotte.ExtractProducts(text)
	if len(extracted) == 0 {
		return OrderRow{}, fmt.Errorf("không trích xuất được sản phẩm nào")
	}
	// Lines we confirmed as 0 delivered (Sply qty = 0, Sply amt = 0 —
	// out of stock) are dropped from the order entirely: no row, no SKU.
	products := make([]lotte.Product, 0, len(extracted))
	for _, prod := range extracted {
		if !prod.Unsupplied() {
			products = append(products, prod)
		}
	}
	if len(products) == 0 {
		return OrderRow{}, fmt.Errorf("tất cả mã hàng trong đơn đều xác nhận giao 0 (Sply qty = 0)")
	}

	// get_makhachhang_lotte(store_code[1:]) — the leading digit of the
	// 5-digit store code is dropped before matching (xulydonhang.py:9109).
	customerCode := ""
	if len(info.StoreCode) > 1 {
		customerCode = p.Store.GetCustomerCodeBySuffix("LOTTE", info.StoreCode[1:])
	}
	if customerCode == "" {
		// Applied here, before any row is built — earlier and more
		// defensively than Python, which never actually reaches a
		// placeholder substitution on this input; it crashes first
		// (xulydonhang.py:1992). Deliberate divergence, not a parity
		// gap — see GetCustomerCodeBySuffix's doc comment in
		// productdata/store.go for the full reasoning.
		customerCode = "Không xác định"
	}

	priceIndex, err := p.Pricing.FetchIndex("LOTTE")
	if err != nil {
		return OrderRow{}, fmt.Errorf("không tải được giá/khuyến mãi: %w", err)
	}

	region, statCode, warehouse := regionInfo(customerCode, p.Warehouses)
	description := fmt.Sprintf("LOTTE PO%s", info.PONumber)

	var rows []excelwriter.Row
	rows = append(rows, excelwriter.Row{
		EntryDate: info.EntryDate, DebtDays: coopDebtDays, OrderNumber: lotteOrderNumber(info.PONumber),
		Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: shipTo, CustomerCode: customerCode,
		Description: description, Warehouse: warehouse, VATPercent: 8, RegionCode: region,
		StatCode: statCode, IsNoteRow: true, ProductName: description,
	})

	saigia := 0
	totalWeight := 0.0
	totalPackages := 0
	totalValue := 0.0
	promoTotals := map[string]*PromoItemSummary{}
	var skuLog []string
	var mismatchDetails []PriceMismatchDetail

	for _, rawProduct := range products {
		barcode := p.Store.ResolveSku(rawProduct.Barcode)
		productInfo, _ := p.Store.GetProductInfo(barcode)
		qty := float64(rawProduct.QtyBox * rawProduct.BoxQty)
		lineWeight := productInfo.WeightKg * qty
		caseCount := 0
		if productInfo.PackSize > 0 {
			caseCount = int(math.Ceil(qty / productInfo.PackSize))
		}
		totalWeight += lineWeight
		totalPackages += caseCount

		invoicePrice := rawProduct.TotalPrice / qty
		realPriceStr, _ := priceIndex.FindPrice(barcode)
		realPrice, _ := strconv.ParseFloat(strings.ReplaceAll(realPriceStr, ",", ""), 64)

		promos := priceIndex.FindPromotions(barcode, info.EntryDate)
		lastExaminedPromo := ""
		lastExaminedPromoColumn := ""
		matched := false
		finalPrice := realPrice

		// No SplitPromoText here (see function doc): Lotte's promo cell
		// is used exactly as returned, not split into cm/cf variants.
		var leftmostPromo leftmostPromoFallback
		for _, promo := range promos {
			value := promo.Value
			lastExaminedPromo = value
			lastExaminedPromoColumn = promo.Column
			if value == "" {
				continue
			}
			candidatePrice := realPrice
			if discount := coop.ExtractDiscount(value); discount != 0 {
				candidatePrice = realPrice - (realPrice * discount / 100)
			}
			finalPrice = candidatePrice
			leftmostPromo.remember(value, promo.Column, candidatePrice)
			if closeEnough(invoicePrice, candidatePrice) {
				matched = true
				break
			}
		}
		leftmostPromo.apply(matched, &lastExaminedPromo, &lastExaminedPromoColumn, &finalPrice)
		if len(promos) == 0 && closeEnough(invoicePrice, realPrice) {
			matched = true
		}
		unitPrice := appliedUnitPrice(matched, invoicePrice, finalPrice)
		skuLog = append(skuLog, formatSkuLogLine(barcode, productInfo.Name, matched, invoicePrice, finalPrice, lastExaminedPromo, lastExaminedPromoColumn))

		productRow := excelwriter.Row{
			EntryDate: info.EntryDate, DebtDays: coopDebtDays, OrderNumber: lotteOrderNumber(info.PONumber),
			Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: shipTo, CustomerCode: customerCode,
			Description: description, SKU: barcode, Warehouse: warehouse, VATPercent: 8,
			RegionCode: region, StatCode: statCode, Qty: qty, UnitPrice: unitPrice,
			ProductName: productInfo.Name, CaseCount: caseCount, LineWeightKg: lineWeight, UseZFormula: true,
			PromoContent: lastExaminedPromo,
		}
		productRowIndex := len(rows)
		if !matched {
			productRow.PriceMismatch = true
			productRow.InvoicePrice = invoicePrice
			saigia++
			mismatchDetails = append(mismatchDetails, PriceMismatchDetail{
				SKU: barcode, ProductName: productInfo.Name,
				InvoicePrice: invoicePrice, SystemPrice: finalPrice, Qty: qty,
				ExcelRow: productRowIndex, PromoText: truncatePromoText(lastExaminedPromo),
				PromoDateRange: lastExaminedPromoColumn,
			})
		}
		rows = append(rows, productRow)
		totalValue += unitPrice * qty

		// Unlike Coop's write_to_dondathang (xulydonhang.py:1174,
		// "nhieuCtkm = khuyenmai.split('|')" followed by an
		// enumerate-loop), Lotte's write_to_dondathang_lotte
		// (xulydonhang.py:2196-2243, the single un-looped "if kiemtra:"
		// block) never splits the matched promo string on "|" — the
		// whole string is examined as one unit and at most one bonus
		// row is ever added per product. Some real promo values contain
		// a literal "|" as part of their own text (e.g.
		// "giảm 35% | 2+1 Nước lau sàn 1L TP30596 {KM Giao rời - Che
		// Barcode}" in đơn hàng/08-2026/260727-01013-00057.pdf's
		// matched CTKM cell). Splitting on "|" here (mirroring Coop's
		// pattern, as an earlier version of this function did)
		// misinterpreted that literal "|" as a multi-promo delimiter:
		// it wrote AO onto the bonus row (index i=1, "i>0" branch)
		// instead of the main product row, and evaluated the pre-"|"
		// fragment ("giảm 35% ") as a phantom promo segment on its own.
		// Passing the whole string through once, always as index 0 (so
		// buildPromoBonusRow's mainRowNote/mainRowBundleSku branch
		// applies), matches Python exactly: laycachbo_khuyenmai's `{...}`
		// extraction and the "X+1" regex both search the whole string
		// regardless of where "|" appears in it.
		// NOT gated on matched (see promoGiftOnMismatchRule) — this block
		// runs unconditionally, matching xulydonhang.py:2196's "if
		// kiemtra:" block, which ignores giakhop.
		bonusRow, mainRowNote, mainRowBundleSku, added := buildPromoBonusRow(p.Store, lastExaminedPromo,
			coop.Product{Barcode: barcode, Qty: qty}, 0, info.EntryDate, cancelDate, shipTo,
			customerCode, description, warehouse, region, statCode, lotteOrderNumber(info.PONumber))
		if added {
			totalWeight += bonusRow.LineWeightKg
			totalPackages += bonusRow.CaseCount
			accumulatePromoItem(promoTotals, bonusRow.SKU, bonusRow.ProductName, bonusRow.Qty)

			// buildPromoBonusRow's no-brace fallback ("KM Bó Kèm - Che
			// Barcode", which also flips isBundle true and writes AP)
			// is Coop's own default (xulydonhang.py:1198's "... or 'KM
			// Bó Kèm - Che Barcode'") and must stay unchanged there —
			// Coop's AP-writing behavior in that branch is verified,
			// already-shipped behavior from an earlier phase. Lotte's
			// write_to_dondathang_lotte has a different no-brace
			// branch (xulydonhang.py:2204-2217's "else:
			// sheet[f'AO{current_row}'] = 'KM Giao Rời - Không Che
			// Barcode'") that never writes AP at all in this case.
			// Override the shared helper's Coop-flavored result here,
			// scoped to Lotte only, rather than changing
			// buildPromoBonusRow itself.
			if coop.ExtractBraceContent(lastExaminedPromo) == "" {
				mainRowNote = "KM Giao Rời - Không Che Barcode"
				mainRowBundleSku = ""
				bonusRow.PromoBundleSku = ""
			}

			rows[productRowIndex].PromoNote = mainRowNote
			if mainRowBundleSku != "" {
				rows[productRowIndex].PromoBundleSku = mainRowBundleSku
			}
			rows = append(rows, bonusRow)
		}
	}

	if invoicePromo := priceIndex.FindInvoicePromotion(info.EntryDate); invoicePromo != "" {
		if bonusRow, added := buildInvoiceBonusRow(p.Store, invoicePromo, totalValue, info.EntryDate, cancelDate,
			shipTo, customerCode, description, warehouse, region, statCode, lotteOrderNumber(info.PONumber)); added {
			totalWeight += bonusRow.LineWeightKg
			totalPackages += bonusRow.CaseCount
			accumulatePromoItem(promoTotals, bonusRow.SKU, bonusRow.ProductName, bonusRow.Qty)
			rows = append(rows, bonusRow)
		}
	}

	totalWeightFormatted := coop.FormatWeightKg(totalWeight)
	headerDescription := fmt.Sprintf("%s (Tổng trọng lượng: %s)", description, totalWeightFormatted)
	startRow, err := excelwriter.WriteOrderRows(p.ExcelPath, rows, headerDescription)
	if err != nil {
		return OrderRow{}, err
	}
	for i := range mismatchDetails {
		mismatchDetails[i].ExcelRow += startRow
	}

	uploadPath := filePath
	if extractedPath, cleanup, extractErr := pdfpage.ExtractPage(filePath, realPageNum); extractErr == nil {
		uploadPath = extractedPath
		defer cleanup()
	} else if p.LogFunc != nil {
		p.LogFunc(fmt.Sprintf("⚠️ Không cắt được trang PDF để upload Drive (dùng nguyên file thay thế): %v", extractErr))
	}

	driveURL, uploadErr := driveupload.Upload(p.DriveClient, uploadPath, driveupload.Metadata{
		Vendor:       "LOTTE",
		EntryDate:    info.EntryDate,
		CustomerCode: customerCode,
		CancelDate:   cancelDate,
		OutputName:   info.PONumber,
	}, func(ok bool, err error) {
		if p.LogFunc == nil {
			return
		}
		if ok {
			p.LogFunc(fmt.Sprintf("✅ Đã upload file lên Drive: %s", filepath.Base(filePath)))
		} else {
			p.LogFunc(fmt.Sprintf("❌ Upload Drive thất bại (%s): %v", filepath.Base(filePath), err))
		}
	})
	if uploadErr != nil && p.LogFunc != nil {
		p.LogFunc(fmt.Sprintf("⚠️ Không đọc được file để upload Drive: %v", uploadErr))
	}

	statusKind := StatusKindDone
	statusText := StatusDone
	if saigia > 0 {
		statusKind = StatusKindWarning
		statusText = fmt.Sprintf("%s - Có %d mã sai giá", StatusWarning, saigia)
	}

	return OrderRow{
		FileName: filepath.Base(filePath), Page: pageLabel, System: "Lotte", MaKhachHang: customerCode,
		// So dong that cua don nay trong so dat hang - push MISA dua vao
		// day de tach file theo nhanh ke toan.
		ExcelRows: excelRowsFrom(startRow, len(rows)),
		PO:        info.PONumber, DonGia: fmt.Sprintf("%.0f", totalValue), Status: statusText, StatusKind: statusKind,
		DriveURL: driveURL,
		ShipTo:   shipTo, EntryDate: info.EntryDate, CancelDate: cancelDate,
		TotalWeightKg: totalWeightFormatted, TotalPackages: totalPackages,
		PromoItems: finalizePromoItems(promoTotals),
		SkuLog:     skuLog, PriceMismatchCount: saigia, PriceMismatchDetails: mismatchDetails,
	}, nil
}
