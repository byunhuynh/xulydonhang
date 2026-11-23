package processing

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"order-processor/internal/driveupload"
	"order-processor/internal/pdfpage"
	"order-processor/internal/processing/coop"
	"order-processor/internal/processing/excelwriter"
	"order-processor/internal/processing/mrdiy"
	"order-processor/internal/processing/warehouse"
)

// mrdiySystem is the system name MR.DIY rows carry — vendor.Identify's
// return value, the MISA branch-routing key, and the MaKH column-A key a
// customer row for it would use.
const mrdiySystem = "MR.DIY"

// mrdiyPricingSheet is the key of this vendor's price/promotion tab in
// Cài đặt > Google Sheets (the "DIY" tab, gid 1923663603 in
// settings.ini's original <gid> block).
const mrdiyPricingSheet = "MR.DIY"

// mrdiyDefaultCustomerCode is the code Python hardcodes for every MR.DIY
// order. A MaKH row of system "MR.DIY" overrides it, so it can be changed
// without rebuilding the app.
const mrdiyDefaultCustomerCode = "MN_MT_MRDIY"

// mrdiyDeliveryAddress is Python's hardcoded delivery address. The PO
// prints the same warehouse ("14 Phan Đăng Lưu, Khu phố 7, Phường Long
// Bình, ... Biên Hòa, ... Đồng Nai") but in a font whose text loses the
// Vietnamese accents, so the printed form is not used.
const mrdiyDeliveryAddress = "14 Phan Đăng Lưu, Khu phố 7, Biên Hòa, Đồng Nai"

// mrdiyRegionInfo mirrors write_to_dondathang_kingfood, which Python
// reuses for MR.DIY: a customer code starting with "MB" ships from Hà
// Nội, anything else from LA_KHO2026.
func mrdiyRegionInfo(customerCode string, wh *warehouse.Resolver) (region, statCode, warehouseCode string) {
	if strings.HasPrefix(customerCode, "MB") {
		return "MT_MB", "HN", wh.Get("mrdiy/MB")
	}
	return "MT_MN", "LA", wh.Get("mrdiy/khac")
}

// mrdiyOrderNumber mirrors write_to_dondathang_kingfood's column B,
// f'ĐĐH{vendor.upper()}-{po_number}' with vendor "MR.DIY".
func mrdiyOrderNumber(poNumber string) string {
	return fmt.Sprintf("ĐĐHMR.DIY-%s", poNumber)
}

// processMrdiySegment turns one MR.DIY order page into one order, porting
// the MR.DIY branch of xulydonhang.py's process_file (which writes
// through write_to_dondathang_kingfood): "1 page = 1 order", prices and
// promotions reconciled against the MR.DIY tab by the order date.
//
// The unit price reconciled is line total ÷ quantity. The PO's own
// "UNIT COST" is printed rounded to the đồng and agrees with it on every
// real order; both are checked against each other, and the rows against
// the PO's "Subtotal VATABLE", so a misread row fails the order instead
// of being written.
func (p *RealProcessor) processMrdiySegment(filePath string, realPageNum int, text, pageLabel string) (OrderRow, error) {
	info, ok := mrdiy.ParseOrderInfo(text)
	if !ok {
		return OrderRow{}, fmt.Errorf("không tách được số PO/ngày đặt hàng/ngày giao hàng")
	}
	products := mrdiy.ExtractProducts(text)
	if len(products) == 0 {
		return OrderRow{}, fmt.Errorf("không trích xuất được sản phẩm nào")
	}
	subtotal, ok := mrdiy.ParseSubtotal(text)
	if !ok {
		return OrderRow{}, fmt.Errorf("không đọc được dòng Subtotal VATABLE của đơn (đơn nhiều trang chưa được hỗ trợ)")
	}

	type mrdiyLine struct {
		barcode string
		plu     string
		qty     float64
		price   float64
	}
	var lines []mrdiyLine
	poAmount := 0.0
	for _, raw := range products {
		qty := parseNumericField(raw.Qty)
		total := parseNumericField(raw.Total)
		if qty <= 0 || total <= 0 {
			return OrderRow{}, fmt.Errorf("không đọc được số lượng/thành tiền cho mã vạch %s", raw.Barcode)
		}
		printed := parseNumericField(raw.UnitCost)
		if printed > 0 && math.Abs(total/qty-printed) > 1 {
			return OrderRow{}, fmt.Errorf(
				"số liệu trên PO không khớp nhau cho mã vạch %s: %s × %s ≠ thành tiền %s",
				raw.Barcode, raw.Qty, raw.UnitCost, raw.Total)
		}
		poAmount += total
		lines = append(lines, mrdiyLine{barcode: raw.Barcode, plu: raw.PLU, qty: qty, price: total / qty})
	}
	if math.Abs(poAmount-parseNumericField(subtotal)) > 1 {
		return OrderRow{}, fmt.Errorf(
			"đọc được %d dòng hàng (%.0f đ) nhưng Subtotal VATABLE của PO ghi %s đ — có dòng bị đọc thiếu hoặc lệch cột",
			len(products), poAmount, subtotal)
	}

	customerCode, found := p.Store.GetCustomerCodeForSystem(mrdiySystem)
	if !found {
		customerCode = mrdiyDefaultCustomerCode
	}

	priceIndex, err := p.Pricing.FetchIndex(mrdiyPricingSheet)
	if err != nil {
		return OrderRow{}, fmt.Errorf("không tải được giá/khuyến mãi: %w", err)
	}

	region, statCode, warehouseCode := mrdiyRegionInfo(customerCode, p.Warehouses)
	orderNum := mrdiyOrderNumber(info.PONumber)
	description := fmt.Sprintf("MR.DIY %s", info.PONumber)
	entryDate, cancelDate, deliveryAddress := info.EntryDate, info.CancelDate, mrdiyDeliveryAddress

	var rows []excelwriter.Row
	rows = append(rows, excelwriter.Row{
		EntryDate: entryDate, DebtDays: coopDebtDays, OrderNumber: orderNum,
		Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: deliveryAddress, CustomerCode: customerCode,
		Description: description, Warehouse: warehouseCode, VATPercent: 8, RegionCode: region,
		StatCode: statCode, IsNoteRow: true, ProductName: description,
	})

	saigia := 0
	totalWeight := 0.0
	totalPackages := 0
	totalValue := 0.0
	promoTotals := map[string]*PromoItemSummary{}
	var skuLog []string
	var mismatchDetails []PriceMismatchDetail

	for _, line := range lines {
		qty := line.qty
		invoicePrice := line.price

		// The barcode maps to our code through any SanPham column (the
		// BigC column carries these EANs); MR.DIY's own PLU, kept in the
		// SanPham "DIY" column, is the fallback.
		barcode := p.Store.ResolveSku(line.barcode)
		productInfo, known := p.Store.GetProductInfo(barcode)
		if !known {
			if sku, ok := p.Store.ResolveSkuAlias(line.plu); ok {
				barcode = sku
				productInfo, _ = p.Store.GetProductInfo(barcode)
			}
		}

		lineWeight := productInfo.WeightKg * qty
		caseCount := 0
		if productInfo.PackSize > 0 {
			caseCount = int(math.Ceil(qty / productInfo.PackSize))
		}
		totalWeight += lineWeight
		totalPackages += caseCount

		realPriceStr, _ := priceIndex.FindPrice(barcode)
		realPrice := parseNumericField(realPriceStr)

		promos := priceIndex.FindPromotions(barcode, entryDate)
		khuyenmai := ""
		khuyenmaiColumn := ""
		matched := false
		finalPrice := realPrice

		var leftmostPromo leftmostPromoFallback
		for _, promo := range promos {
			value := strings.ReplaceAll(promo.Value, "\r", "\n")
			if value == "" {
				continue
			}
			khuyenmai = value
			khuyenmaiColumn = promo.Column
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
		leftmostPromo.apply(matched, &khuyenmai, &khuyenmaiColumn, &finalPrice)
		if len(promos) == 0 && closeEnough(invoicePrice, realPrice) {
			matched = true
		}
		unitPrice := appliedUnitPrice(matched, invoicePrice, finalPrice)
		if !matched && realPrice <= 0 {
			// Keep the order's own price when the price tab has none for
			// this item; the mismatch below still alerts the operator.
			unitPrice = invoicePrice
		}
		skuLog = append(skuLog, formatSkuLogLine(barcode, productInfo.Name, matched, invoicePrice, finalPrice, khuyenmai, khuyenmaiColumn))

		productRow := excelwriter.Row{
			EntryDate: entryDate, DebtDays: coopDebtDays, OrderNumber: orderNum,
			Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: deliveryAddress, CustomerCode: customerCode,
			Description: description, SKU: barcode, Warehouse: warehouseCode, VATPercent: 8,
			RegionCode: region, StatCode: statCode, Qty: qty, UnitPrice: unitPrice,
			ProductName: productInfo.Name, CaseCount: caseCount, LineWeightKg: lineWeight, UseZFormula: true,
			PromoContent: khuyenmai,
		}
		productRowIndex := len(rows)
		if !matched {
			productRow.PriceMismatch = true
			productRow.InvoicePrice = invoicePrice
			saigia++
			mismatchDetails = append(mismatchDetails, PriceMismatchDetail{
				SKU: barcode, ProductName: productInfo.Name,
				InvoicePrice: invoicePrice, SystemPrice: finalPrice, Qty: qty,
				ExcelRow: productRowIndex, PromoText: truncatePromoText(khuyenmai),
				PromoDateRange: khuyenmaiColumn,
			})
		}
		rows = append(rows, productRow)
		totalValue += unitPrice * qty

		// Per-item promo bonus row. NOT gated on matched — see
		// promoGiftOnMismatchRule.
		bonusRow, mainRowNote, mainRowBundleSku, added := buildPromoBonusRow(p.Store, khuyenmai,
			coop.Product{Barcode: barcode, Qty: qty}, 0, entryDate, cancelDate, deliveryAddress,
			customerCode, description, warehouseCode, region, statCode, orderNum)
		if added {
			totalWeight += bonusRow.LineWeightKg
			totalPackages += bonusRow.CaseCount
			accumulatePromoItem(promoTotals, bonusRow.SKU, bonusRow.ProductName, bonusRow.Qty)

			rows[productRowIndex].PromoNote = mainRowNote
			if mainRowBundleSku != "" {
				rows[productRowIndex].PromoBundleSku = mainRowBundleSku
			}
			rows = append(rows, bonusRow)
		}
	}

	if invoicePromo := priceIndex.FindInvoicePromotion(entryDate); invoicePromo != "" {
		invoicePromo = strings.ReplaceAll(invoicePromo, "\r", "\n")
		if invoiceRow, added := buildInvoiceBonusRow(p.Store, invoicePromo, totalValue,
			entryDate, cancelDate, deliveryAddress, customerCode, description, warehouseCode, region, statCode, orderNum); added {
			totalWeight += invoiceRow.LineWeightKg
			totalPackages += invoiceRow.CaseCount
			accumulatePromoItem(promoTotals, invoiceRow.SKU, invoiceRow.ProductName, invoiceRow.Qty)
			rows = append(rows, invoiceRow)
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
		Vendor:       mrdiySystem,
		EntryDate:    entryDate,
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
		FileName: filepath.Base(filePath), Page: pageLabel, System: mrdiySystem, MaKhachHang: customerCode,
		ExcelRows: excelRowsFrom(startRow, len(rows)),
		PO:        info.PONumber, DonGia: fmt.Sprintf("%.0f", totalValue), Status: statusText, StatusKind: statusKind,
		DriveURL: driveURL,
		ShipTo:   deliveryAddress, EntryDate: entryDate, CancelDate: cancelDate,
		TotalWeightKg: totalWeightFormatted, TotalPackages: totalPackages,
		PromoItems: finalizePromoItems(promoTotals),
		SkuLog:     skuLog, PriceMismatchCount: saigia, PriceMismatchDetails: mismatchDetails,
	}, nil
}
