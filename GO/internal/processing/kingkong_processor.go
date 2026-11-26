package processing

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"order-processor/internal/driveupload"
	"order-processor/internal/processing/coop"
	"order-processor/internal/processing/excelwriter"
	"order-processor/internal/processing/kingkong"
	"order-processor/internal/processing/warehouse"
)

// kingkongSystem is the system name KingKong Mart rows carry — the MaKH
// column-A key of its customer rows and the MISA branch-routing key.
const kingkongSystem = "KingKong"

// kingkongPricingSheet is the key of this vendor's price/promotion tab in
// Cài đặt > Google Sheets (the "KingKong" tab, gid 43748023 when this was
// written).
const kingkongPricingSheet = "KINGKONG"

// kingkongRegionInfo: KingKong Mart is a Phú Quốc chain, so there is no
// northern branch; the warehouse code lives in Cài đặt.
func kingkongRegionInfo(wh *warehouse.Resolver) (region, statCode, warehouseCode string) {
	return "MT_MN", "LA", wh.Get("kingkong")
}

func kingkongOrderNumber(poNumber string) string {
	return fmt.Sprintf("ĐĐHKINGKONG-%s", poNumber)
}

// kingkongCustomerCode resolves the MISA customer code from MaKH rows of
// system "KingKong": a row whose store key (column B) is the order's
// delivery warehouse ("KINGKONGMART AN THỚI") wins, otherwise the chain's
// first row. The chain invoices every warehouse to one company, so a
// single row is enough until a warehouse needs its own code.
func (p *RealProcessor) kingkongCustomerCode(warehouseName string) (string, bool) {
	if code := p.Store.GetCustomerCodeByStoreKey(kingkongSystem, warehouseName); code != "" {
		return code, true
	}
	return p.Store.GetCustomerCodeForSystem(kingkongSystem)
}

// checkKingkongOrder applies the order's own arithmetic as a parse check:
// each line's "Thành tiền" must be quantity × "Đơn giá" plus VAT, and the
// lines must add up to the order's "Tổng tiền hàng". A row read into the
// wrong column, or one the table scan stopped short of, fails here
// instead of being written.
func checkKingkongOrder(order kingkong.Order) error {
	if len(order.Lines) == 0 {
		return fmt.Errorf("không có dòng hàng nào trong bảng")
	}
	if order.Discount != 0 {
		return fmt.Errorf("đơn có \"Giảm giá\" %.0f đ trên tổng đơn — app chưa hỗ trợ giảm giá cấp đơn, cần xử lý tay", order.Discount)
	}
	if !order.HasGoodsTotal {
		return fmt.Errorf("không đọc được dòng \"Tổng tiền hàng\" của đơn")
	}
	sum := 0.0
	for _, line := range order.Lines {
		if line.Qty <= 0 || line.Price <= 0 {
			return fmt.Errorf("số lượng/đơn giá không hợp lệ cho mã %s", line.Barcode)
		}
		net := line.Qty * line.Price
		if line.Total > 0 && math.Abs(net*(1+line.VATPercent/100)-line.Total) > 1 {
			return fmt.Errorf("số liệu trên đơn không khớp nhau cho mã %s: %v × %v + %v%% VAT ≠ thành tiền %v",
				line.Barcode, line.Qty, line.Price, line.VATPercent, line.Total)
		}
		sum += net
	}
	// The export rounds its own totals oddly (4,640,216.6 printed against
	// 4,640,217.5 summed on the sample), so allow a little per line.
	if math.Abs(sum-order.GoodsTotal) > 1+0.5*float64(len(order.Lines)) {
		return fmt.Errorf("đọc được %d dòng hàng (%.0f đ) nhưng \"Tổng tiền hàng\" của đơn ghi %.0f đ — có dòng bị đọc thiếu hoặc lệch cột",
			len(order.Lines), sum, order.GoodsTotal)
	}
	return nil
}

// processKingkongWorkbook handles one KingKong Mart purchase order
// (.xlsx, one order per file), reconciling prices and promotions against
// the KINGKONG tab by the order date, the way Kingfood and JMart do.
func (p *RealProcessor) processKingkongWorkbook(filePath string, emit func(OrderRow)) ([]OrderRow, error) {
	order, err := kingkong.LoadWorkbook(filePath)
	if err != nil {
		return nil, err
	}
	row, err := p.writeKingkongOrder(filePath, order)
	if err != nil {
		row = OrderRow{
			FileName: filepath.Base(filePath), Page: "1/1", System: kingkongSystem, PO: order.PONumber,
			ShipTo: kingkongShipTo(order), EntryDate: order.EntryDate,
			Status: fmt.Sprintf("%s - %v", StatusFailed, err), StatusKind: StatusKindFailed,
		}
	}
	return []OrderRow{emitIdentifiedOrderRow(emit, filePath, "file", row)}, nil
}

func kingkongShipTo(order kingkong.Order) string {
	parts := []string{}
	for _, s := range []string{order.Warehouse, order.WarehouseAddress} {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

func (p *RealProcessor) writeKingkongOrder(filePath string, order kingkong.Order) (OrderRow, error) {
	if err := checkKingkongOrder(order); err != nil {
		return OrderRow{}, err
	}
	customerCode, found := p.kingkongCustomerCode(order.Warehouse)
	if !found {
		return OrderRow{}, fmt.Errorf("chưa có mã khách hàng KingKong trong sheet MAKH (thêm dòng hệ thống \"%s\")", kingkongSystem)
	}

	priceIndex, err := p.Pricing.FetchIndex(kingkongPricingSheet)
	if err != nil {
		return OrderRow{}, fmt.Errorf("không tải được giá/khuyến mãi: %w", err)
	}

	region, statCode, warehouseCode := kingkongRegionInfo(p.Warehouses)
	orderNum := kingkongOrderNumber(order.PONumber)
	description := fmt.Sprintf("KINGKONG %s", order.PONumber)
	entryDate := order.EntryDate
	// "Ngày nhập dự kiến" is the delivery date when the buyer fills it
	// in; the sample leaves it blank, and then the order date stands in,
	// as for Kingfood and JMart.
	cancelDate := order.ExpectedDate
	if cancelDate == "" {
		cancelDate = entryDate
	}
	deliveryAddress := kingkongShipTo(order)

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

	for _, line := range order.Lines {
		qty := line.Qty
		invoicePrice := line.Price
		vat := int(math.Round(line.VATPercent))
		if vat <= 0 {
			vat = 8
		}

		sku := p.Store.ResolveSku(line.Barcode)
		productInfo, _ := p.Store.GetProductInfo(sku)

		lineWeight := productInfo.WeightKg * qty
		caseCount := 0
		if productInfo.PackSize > 0 {
			caseCount = int(math.Ceil(qty / productInfo.PackSize))
		}
		totalWeight += lineWeight
		totalPackages += caseCount

		realPriceStr, _ := priceIndex.FindPrice(sku)
		realPrice := parseNumericField(realPriceStr)

		promos := priceIndex.FindPromotions(sku, entryDate)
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
		skuLog = append(skuLog, formatSkuLogLine(sku, productInfo.Name, matched, invoicePrice, finalPrice, khuyenmai, khuyenmaiColumn))

		productRow := excelwriter.Row{
			EntryDate: entryDate, DebtDays: coopDebtDays, OrderNumber: orderNum,
			Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: deliveryAddress, CustomerCode: customerCode,
			Description: description, SKU: sku, Warehouse: warehouseCode, VATPercent: vat,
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
				SKU: sku, ProductName: productInfo.Name,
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
			coop.Product{Barcode: sku, Qty: qty}, 0, entryDate, cancelDate, deliveryAddress,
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

	driveURL, uploadErr := driveupload.Upload(p.DriveClient, filePath, driveupload.Metadata{
		Vendor:       "KINGKONG",
		EntryDate:    entryDate,
		CustomerCode: customerCode,
		CancelDate:   cancelDate,
		OutputName:   order.PONumber,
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
		FileName: filepath.Base(filePath), Page: "1/1", System: kingkongSystem, MaKhachHang: customerCode,
		ExcelRows: excelRowsFrom(startRow, len(rows)),
		PO:        order.PONumber, DonGia: fmt.Sprintf("%.0f", totalValue), Status: statusText, StatusKind: statusKind,
		DriveURL: driveURL,
		ShipTo:   deliveryAddress, EntryDate: entryDate, CancelDate: cancelDate,
		TotalWeightKg: totalWeightFormatted, TotalPackages: totalPackages,
		PromoItems: finalizePromoItems(promoTotals),
		SkuLog:     skuLog, PriceMismatchCount: saigia, PriceMismatchDetails: mismatchDetails,
	}, nil
}
