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
	"order-processor/internal/processing/farmer"
	"order-processor/internal/processing/pricing"
	"order-processor/internal/processing/warehouse"
)

// farmerSystem là tên hệ thống của Farmers' Market: giá trị
// vendor.Identify trả về và khóa định tuyến MISA.
const farmerSystem = "Farmer"

// farmerCustomerSystems là các giá trị cột A của sheet MAKH được nhận cho
// Farmer. Dòng hiện có trong sheet viết "Famer" (thiếu chữ r); nhận cả
// hai để sửa chính tả bên sheet không làm hỏng đơn.
var farmerCustomerSystems = []string{"Famer", "Farmer"}

// farmerPricingSheet là khóa tab giá/khuyến mãi trong Cài đặt > Google
// Sheets (tên "FARMER" giống bản Python).
const farmerPricingSheet = "FARMER"

// farmerRegionInfo giữ hai nhánh của write_to_dondathang_farmer bên
// Python: mã KH bắt đầu bằng "MB" thì kho Hà Nội, còn lại kho Long An.
func farmerRegionInfo(wh *warehouse.Resolver, customerCode string) (region, statCode, warehouseCode string) {
	if strings.HasPrefix(strings.ToUpper(customerCode), "MB") {
		return "MT_MB", "HN", wh.Get("farmer/MB")
	}
	return "MT_MN", "LA", wh.Get("farmer/khac")
}

func farmerOrderNumber(poNumber string) string {
	return fmt.Sprintf("ĐĐHFARMER-%s", poNumber)
}

// farmerCustomerCode tìm mã KH theo mã chi nhánh trên PO ("DC01" →
// "MN_MT_FMDC01"). Bản Python gán cứng MN_MT_FMDC01 cho mọi đơn; bản này
// đọc từ sheet để chi nhánh mới chỉ cần thêm dòng MAKH, và báo lỗi thay vì
// ghi nhầm đơn của chi nhánh khác vào mã DC01.
func (p *RealProcessor) farmerCustomerCode(branchCode string) string {
	if branchCode == "" {
		return ""
	}
	for _, system := range farmerCustomerSystems {
		if code := p.Store.GetCustomerCodeBySuffix(system, branchCode); code != "" {
			return code
		}
	}
	return ""
}

// farmerDescription là cột L (và cột S dòng tiêu đề): "FARMER PO-125160",
// thêm ghi chú thật của PO nếu có.
func farmerDescription(info farmer.OrderInfo) string {
	description := "FARMER " + info.PONumber
	if info.Note != "" {
		description += " - " + info.Note
	}
	return description
}

// checkFarmerOrder dùng chính số liệu của PO làm phép thử: mỗi dòng phải
// có số lượng × đơn giá sau chiết khấu = thành tiền, và tổng các dòng phải
// bằng "TỔNG CỘNG TRƯỚC THUẾ VAT". Một dòng đọc lệch cột hay bị bỏ sót sẽ
// dừng ở đây thay vì được ghi vào sổ.
func checkFarmerOrder(products []farmer.Product, total float64) error {
	sum := 0.0
	for _, product := range products {
		if product.Qty <= 0 || product.UnitPrice <= 0 {
			return fmt.Errorf("không đọc được số lượng/đơn giá cho mã vạch %s", product.Barcode)
		}
		if math.Abs(product.Qty*product.UnitPrice-product.Amount) > 1 {
			return fmt.Errorf("số liệu trên PO không khớp nhau cho mã vạch %s: %v × %v ≠ thành tiền %v",
				product.Barcode, product.Qty, product.UnitPrice, product.Amount)
		}
		sum += product.Amount
	}
	if math.Abs(sum-total) > 1 {
		return fmt.Errorf("đọc được %d dòng hàng (%.0f đ) nhưng \"TỔNG CỘNG TRƯỚC THUẾ VAT\" của PO ghi %.0f đ — có dòng bị đọc thiếu hoặc lệch cột",
			len(products), sum, total)
	}
	return nil
}

// processFarmerSegment xử lý một trang PO Farmers' Market ("1 trang = 1
// đơn", cùng họ với Kingfood/JMart), đối chiếu giá và khuyến mãi với tab
// FARMER theo ngày chứng từ.
//
// Khi chưa tải được tab FARMER (chưa có tab, gid chết), đơn vẫn được ghi
// theo giá in trên PO nhưng mọi dòng bị đánh sai giá — trạng thái "cảnh
// báo" để không tự đẩy MISA khi chưa ai đối chiếu giá.
func (p *RealProcessor) processFarmerSegment(filePath string, realPageNum int, text, pageLabel string) (OrderRow, error) {
	info, ok := farmer.ParseOrderInfo(text)
	if !ok {
		return OrderRow{}, fmt.Errorf("không tách được số PO/ngày chứng từ")
	}
	products := farmer.ExtractProducts(text)
	if len(products) == 0 {
		return OrderRow{}, fmt.Errorf("không trích xuất được sản phẩm nào")
	}
	total, ok := farmer.TotalBeforeVAT(text)
	if !ok {
		return OrderRow{}, fmt.Errorf("không đọc được dòng \"TỔNG CỘNG TRƯỚC THUẾ VAT\" của PO")
	}
	if err := checkFarmerOrder(products, total); err != nil {
		return OrderRow{}, err
	}

	customerCode := p.farmerCustomerCode(info.BranchCode)
	if customerCode == "" {
		return OrderRow{}, fmt.Errorf("chưa có mã khách hàng cho chi nhánh Farmer \"%s\" trong sheet MAKH (dòng hệ thống \"Famer\"/\"Farmer\", mã KH kết thúc bằng mã chi nhánh)", info.BranchCode)
	}

	var priceIndex *pricing.Index
	priceErr := error(nil)
	if p.Pricing != nil {
		priceIndex, priceErr = p.Pricing.FetchIndex(farmerPricingSheet)
	} else {
		priceErr = fmt.Errorf("chưa cấu hình nguồn giá")
	}
	if priceErr != nil {
		priceIndex = nil
		if p.LogFunc != nil {
			p.LogFunc(fmt.Sprintf("⚠️ Farmer %s: không tải được tab giá %s (%v) — ghi theo giá trên PO, mọi dòng đánh dấu sai giá để kiểm tay",
				info.PONumber, farmerPricingSheet, priceErr))
		}
	}

	region, statCode, warehouseCode := farmerRegionInfo(p.Warehouses, customerCode)
	orderNum := farmerOrderNumber(info.PONumber)
	description := farmerDescription(info)
	entryDate := info.EntryDate
	cancelDate := info.ShipDate
	deliveryAddress := info.Branch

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

	for _, product := range products {
		qty := product.Qty
		invoicePrice := product.UnitPrice

		sku := p.Store.ResolveSku(product.Barcode)
		productInfo, _ := p.Store.GetProductInfo(sku)
		productName := productInfo.Name
		if productName == "" {
			productName = product.Name
		}

		lineWeight := productInfo.WeightKg * qty
		caseCount := 0
		if productInfo.PackSize > 0 {
			caseCount = int(math.Ceil(qty / productInfo.PackSize))
		}
		totalWeight += lineWeight
		totalPackages += caseCount

		realPrice := 0.0
		var promos []pricing.Promotion
		if priceIndex != nil {
			realPriceStr, _ := priceIndex.FindPrice(sku)
			realPrice = parseNumericField(realPriceStr)
			promos = priceIndex.FindPromotions(sku, entryDate)
		}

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
		if len(promos) == 0 && realPrice > 0 && closeEnough(invoicePrice, realPrice) {
			matched = true
		}
		unitPrice := appliedUnitPrice(matched, invoicePrice, finalPrice)
		if !matched && realPrice <= 0 {
			// Tab giá không có mã này (hoặc chưa tải được tab): giữ giá
			// trên PO, dòng vẫn bị đánh sai giá để người dùng kiểm.
			unitPrice = invoicePrice
		}
		skuLog = append(skuLog, formatSkuLogLine(sku, productName, matched, invoicePrice, finalPrice, khuyenmai, khuyenmaiColumn))

		productRow := excelwriter.Row{
			EntryDate: entryDate, DebtDays: coopDebtDays, OrderNumber: orderNum,
			Status: "Chưa thực hiện", CancelDate: cancelDate, ShipTo: deliveryAddress, CustomerCode: customerCode,
			Description: description, SKU: sku, Warehouse: warehouseCode, VATPercent: 8,
			RegionCode: region, StatCode: statCode, Qty: qty, UnitPrice: unitPrice,
			ProductName: productName, CaseCount: caseCount, LineWeightKg: lineWeight, UseZFormula: true,
			PromoContent: khuyenmai,
		}
		productRowIndex := len(rows)
		if !matched {
			productRow.PriceMismatch = true
			productRow.InvoicePrice = invoicePrice
			saigia++
			mismatchDetails = append(mismatchDetails, PriceMismatchDetail{
				SKU: sku, ProductName: productName,
				InvoicePrice: invoicePrice, SystemPrice: finalPrice, Qty: qty,
				ExcelRow: productRowIndex, PromoText: truncatePromoText(khuyenmai),
				PromoDateRange: khuyenmaiColumn,
			})
		}
		rows = append(rows, productRow)
		totalValue += unitPrice * qty

		// Hàng tặng theo CTKM của dòng — KHÔNG phụ thuộc matched, xem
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

	if priceIndex != nil {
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
	if realPageNum > 0 {
		if extractedPath, cleanup, extractErr := pdfpage.ExtractPage(filePath, realPageNum); extractErr == nil {
			uploadPath = extractedPath
			defer cleanup()
		} else if p.LogFunc != nil {
			p.LogFunc(fmt.Sprintf("⚠️ Không cắt được trang PDF để upload Drive (dùng nguyên file thay thế): %v", extractErr))
		}
	}
	driveURL, uploadErr := driveupload.Upload(p.DriveClient, uploadPath, driveupload.Metadata{
		Vendor:       "FARMER",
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
	switch {
	case priceIndex == nil:
		statusKind = StatusKindWarning
		statusText = fmt.Sprintf("%s - Chưa có tab giá %s, ghi theo giá PO (%d mã cần kiểm)", StatusWarning, farmerPricingSheet, saigia)
	case saigia > 0:
		statusKind = StatusKindWarning
		statusText = fmt.Sprintf("%s - Có %d mã sai giá", StatusWarning, saigia)
	}

	return OrderRow{
		FileName: filepath.Base(filePath), Page: pageLabel, System: farmerSystem, MaKhachHang: customerCode,
		ExcelRows: excelRowsFrom(startRow, len(rows)),
		PO:        info.PONumber, DonGia: fmt.Sprintf("%.0f", totalValue), Status: statusText, StatusKind: statusKind,
		DriveURL: driveURL,
		ShipTo:   deliveryAddress, EntryDate: entryDate, CancelDate: cancelDate,
		TotalWeightKg: totalWeightFormatted, TotalPackages: totalPackages,
		PromoItems: finalizePromoItems(promoTotals),
		SkuLog:     skuLog, PriceMismatchCount: saigia, PriceMismatchDetails: mismatchDetails,
	}, nil
}
