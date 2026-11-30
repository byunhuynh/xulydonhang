import type { OrderRow } from '../types'
import {
  buildZaloMessageForPO,
  buildZaloMessageForJITFile,
  buildZaloMessageForTMDTShop,
  buildPriceBasisForPO,
  tmdtShopFromGroupKey,
} from './zaloMessage.ts'
import type { PriceBasis } from './zaloMessage.ts'
import { groupKeyFor } from './zaloGrouping.ts'

// Dựng job gửi Zalo là hàm THUẦN (không React, không store) để nút gửi tay
// và chuỗi tự động nhận Outlook ra cùng một tin, từng byte.
// Import có đuôi ".ts" để node --test nạp được (tsconfig bật
// allowImportingTsExtensions).

export interface ZaloJobInput {
  po: string
  system: string
  customerCode: string
  message: string
  displayLabel: string
}

export interface ZaloJobContext {
  resolvedChoice: Record<string, PriceBasis>
  receivedAt: Record<number, string>
  jitPeriodBySource: Record<string, string>
}

export function buildZaloJobs(rows: OrderRow[], keys: string[], ctx: ZaloJobContext): ZaloJobInput[] {
  // groupKeyFor quyết định po hay sourceId là khoá nhóm tuỳ vendor - PHẢI
  // dùng chung với ResultTable.tsx để dòng được tick và dòng đưa vào job khớp nhau.
  function rowsForGroupKey(key: string): number[] {
    return rows.reduce<number[]>((acc, row, idx) => {
      if (groupKeyFor(row) === key) acc.push(idx)
      return acc
    }, [])
  }

  return keys.map((key) => {
    const indices = rowsForGroupKey(key)
    const groupRows = indices.map((idx) => rows[idx])
    const isJIT = groupRows[0]?.system === 'JIT-CHOICE'
    // Nhóm TMĐT gom theo shop: key thô là "tmdt|{shop}".
    const tmdtShop = tmdtShopFromGroupKey(key)
    // Đúng mốc giờ đã đóng dấu lúc dòng đầu của nhóm xuất hiện trên bảng
    // (cùng giá trị OrderContentModal dùng). Không tính new Date() mới:
    // tin khách nhận sẽ lệch giờ so với tin người dùng đã duyệt.
    const processedAt = ctx.receivedAt[indices[0]] ?? ''
    const message = tmdtShop
      ? buildZaloMessageForTMDTShop(groupRows, processedAt)
      : isJIT
      ? buildZaloMessageForJITFile(
          groupRows,
          // Buổi giao THEO GIÁ TRỊ NGƯỜI DÙNG ĐANG CHỌN, không phải giá trị
          // lúc xử lý PDF (xem buildZaloMessageForJITFile).
          ctx.jitPeriodBySource[key] ?? groupRows[0]?.jitPeriod ?? '',
          processedAt,
        )
      : buildZaloMessageForPO(groupRows, processedAt, buildPriceBasisForPO(rows, indices, ctx.resolvedChoice))
    return {
      po: key,
      system: groupRows[0]?.system ?? '',
      // 2 ký tự đầu mã khách hàng là miền (MN/MB) - Go cần để ghép đúng key
      // Cài đặt > Zalo (xem zalosend.ResolveContact).
      customerCode: groupRows[0]?.maKhachHang ?? '',
      message,
      // po là sourceId (hash) với JIT, không đọc được - gửi kèm tên file để
      // log Go hiện thứ có nghĩa (xem ZaloJob.DisplayLabel, app.go).
      displayLabel: tmdtShop || (isJIT ? (groupRows[0]?.fileName ?? '') : ''),
    }
  })
}
