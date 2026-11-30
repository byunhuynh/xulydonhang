import type { OrderRow } from '../types.ts'
import type { MisaGroupSeed, MisaOrderStatus } from './misaBranch.ts'

// Chuỗi lý do ghi vào _lý do.txt — giữ nguyên văn theo thiết kế.
export const REASON = {
  warning: 'sai giá / thiếu mã / hụt tổng PO',
  failed: 'lỗi xử lý',
  noBranch: 'không ra nhánh MISA',
  noExcelRows: 'thiếu dòng sổ đặt hàng',
  misa: 'MISA từ chối / lỗi',
  zalo: 'chưa gửi Zalo',
  tmdt: 'file TMĐT cần chọn khoảng ngày',
  // Đi kèm lý do khác: người xử lý tay đơn này không được gửi Zalo lần nữa.
  // "(giá hệ thống)" chỉ đúng với đơn sai giá — đơn đúng giá bị lỗi MISA thì
  // tin Zalo đã đúng giá, ghi thêm chữ đó chỉ gây hiểu nhầm.
  zaloSent: 'đã gửi Zalo — đừng gửi lại',
  zaloSentSystemPrice: 'đã gửi Zalo (giá hệ thống) — đừng gửi lại',
} as const

// Khớp outlookintake.PendingItem phía Go (json: file, po, reason).
export interface PendingItem { file: string; po: string; reason: string }

// Chia dòng theo khoá nhóm, giữ thứ tự xuất hiện đầu tiên.
function groupRows(rows: OrderRow[], groupKey: (r: OrderRow) => string): Map<string, OrderRow[]> {
  const byKey = new Map<string, OrderRow[]>()
  for (const r of rows) {
    const k = groupKey(r)
    const list = byKey.get(k)
    if (list) list.push(r)
    else byKey.set(k, [r])
  }
  return byKey
}

// cleanMisaGroups chỉ giữ nhóm mà MỌI dòng đều 'done': tự động không bao
// giờ đẩy MISA đơn đang có cảnh báo/lỗi (không force).
export function cleanMisaGroups(
  seeds: MisaGroupSeed[],
  rows: OrderRow[],
  groupKey: (r: OrderRow) => string,
): MisaGroupSeed[] {
  const byKey = groupRows(rows, groupKey)
  return seeds.filter((s) => {
    const list = byKey.get(s.key)
    return !!list && list.length > 0 && list.every((r) => r.statusKind === 'done')
  })
}

export interface ClassifyInput {
  rows: OrderRow[]
  groupKey: (r: OrderRow) => string
  fileByName: Record<string, string> // OrderRow.fileName → đường dẫn tuyệt đối trong lô
  zaloOk: Record<string, boolean> // khoá nhóm → kết quả zalo:sent
  misaOrders: Record<string, MisaOrderStatus>
  noBranchKeys: string[]
  noExcelRowKeys: string[] // skipped của buildMisaGroups
  tmdtFiles: string[]
}

// classifyBatch quyết định file nào của lô vào "chờ xử lý" và vì sao.
// Thứ tự ra: theo lần xuất hiện đầu của nhóm trong rows, lý do theo thứ tự
// luật, file TMĐT đứng cuối. Không bao giờ bỏ im một nhóm: thiếu đường dẫn
// trong fileByName thì dùng chính fileName của dòng.
export function classifyBatch(input: ClassifyInput): PendingItem[] {
  const { rows, groupKey, fileByName, zaloOk, misaOrders, tmdtFiles } = input
  const noBranch = new Set(input.noBranchKeys)
  const noExcel = new Set(input.noExcelRowKeys)
  const out: PendingItem[] = []
  const seen = new Set<string>()
  const add = (file: string, po: string, reason: string) => {
    const id = `${file}\u0000${po}\u0000${reason}`
    if (seen.has(id)) return
    seen.add(id)
    out.push({ file, po, reason })
  }

  for (const [key, list] of groupRows(rows, groupKey)) {
    const po = list[0].po
    const reasons: string[] = []
    if (list.some((r) => r.statusKind === 'failed')) reasons.push(REASON.failed)
    else if (list.some((r) => r.statusKind === 'warning')) reasons.push(REASON.warning)
    else if (list.every((r) => r.statusKind === 'done')) {
      if (noExcel.has(key)) reasons.push(REASON.noExcelRows)
      else if (noBranch.has(key)) reasons.push(REASON.noBranch)
      else {
        // Thiếu trạng thái MISA của nhóm đã done = chưa đẩy hoặc đẩy lỗi.
        const s = misaOrders[key]?.status
        if (s !== 'ok' && s !== 'exists') reasons.push(REASON.misa)
      }
    } else {
      // processing / trạng thái lạ: chưa xong thì không được lọt im lặng.
      reasons.push(REASON.failed)
    }
    // Nhóm toàn dòng lỗi không bao giờ được gửi Zalo → không thêm lý do zalo.
    const allFailed = list.every((r) => r.statusKind === 'failed')
    if (!allFailed && zaloOk[key] !== true) reasons.push(REASON.zalo)
    // Nhóm vào chờ xử lý vì lý do khác nhưng Zalo ĐÃ gửi: ghi rõ để lúc xử lý
    // tay không gửi Zalo lần hai. Nhóm sạch thì không vào chờ xử lý nên thôi.
    if (reasons.length > 0 && zaloOk[key] === true) {
      const mismatch = list.some((r) => r.statusKind === 'warning')
      reasons.push(mismatch ? REASON.zaloSentSystemPrice : REASON.zaloSent)
    }

    const names: string[] = []
    for (const r of list) if (!names.includes(r.fileName)) names.push(r.fileName)
    for (const reason of reasons) {
      for (const name of names) add(fileByName[name] ?? name, po, reason)
    }
  }

  for (const f of tmdtFiles) add(f, '', REASON.tmdt)
  return out
}
