import type { OrderRow } from '../types.ts'
import type { MisaGroupSeed } from './misaBranch.ts'
import { REASON, type PendingItem } from './autoIntake.ts'

// Các bước thuần của chuỗi tự động Outlook (hooks/useAutoIntake.ts), tách
// ra để test bằng node:test — hook chỉ còn việc nối sự kiện Wails.

export type TableOrigin = 'empty' | 'manual' | 'auto' | 'released'

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p
}

// fileByName: OrderRow.fileName là tên gốc, classifyBatch cần đường dẫn
// tuyệt đối để Go chép đúng file. Đường dẫn Windows nên tách cả \ lẫn /.
export function fileByName(paths: string[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const p of paths) out[baseName(p)] = p
  return out
}

// selectZaloKeys: gửi Zalo MỌI nhóm (kể cả sai giá) trừ nhóm toàn dòng lỗi —
// trang không đọc được thì không có gì để báo khách, và classifyBatch cũng
// không gắn lý do Zalo cho nhóm đó.
export function selectZaloKeys(rows: OrderRow[], groupKey: (r: OrderRow) => string): string[] {
  const order: string[] = []
  const hasLive = new Set<string>()
  for (const r of rows) {
    const k = groupKey(r)
    if (!order.includes(k)) order.push(k)
    if (r.statusKind !== 'failed') hasLive.add(k)
  }
  return order.filter((k) => hasLive.has(k))
}

export interface MisaRouteInfoLike { key: string; label: string; branch: string }
export interface MisaJob { key: string; po: string; routeKey: string; branch: string; excelRows: number[] }

// buildMisaJobs dựng job đúng dạng MisaPushModal.handlePush gửi. infos khớp
// seeds theo chỉ số (MisaResolveRoutes trả cùng thứ tự). Không đoán nhánh:
// nhóm chưa map nhánh vào noBranchKeys để người dùng tự đẩy tay.
export function buildMisaJobs(
  seeds: MisaGroupSeed[],
  infos: MisaRouteInfoLike[],
): { jobs: MisaJob[]; noBranchKeys: string[] } {
  const jobs: MisaJob[] = []
  const noBranchKeys: string[] = []
  seeds.forEach((s, i) => {
    const branch = infos[i]?.branch ?? ''
    if (!branch) {
      noBranchKeys.push(s.key)
      return
    }
    jobs.push({ key: s.key, po: s.po, routeKey: infos[i]?.key ?? s.system, branch, excelRows: s.excelRows })
  })
  return { jobs, noBranchKeys }
}

// heldRetryJobs: MISA chặn ghi CẢ nhánh khi một đơn trong nhánh không hợp
// lệ — hay gặp nhất là đơn "đã tồn tại" (đã đẩy tay trước đó). Các đơn còn
// lại khi đó ở trạng thái 'held' (hợp lệ nhưng chưa ghi). Đẩy lại riêng
// chúng, vẫn KHÔNG force: đúng việc người dùng làm khi bấm tay lần nữa.
export function heldRetryJobs(jobs: MisaJob[], statuses: Record<string, { status: string }>): MisaJob[] {
  return jobs.filter((j) => statuses[j.key]?.status === 'held')
}

// fillMissingAsFailed: chuỗi gãy giữa chừng thì không biết file nào đã ổn —
// mọi file của lô chưa có mục nào đều vào chờ xử lý với lý do lỗi xử lý,
// thà kiểm tay thừa còn hơn mất đơn.
export function fillMissingAsFailed(files: string[], items: PendingItem[]): PendingItem[] {
  const have = new Set(items.map((it) => it.file))
  const out = [...items]
  for (const f of files) if (!have.has(f)) out.push({ file: f, po: '', reason: REASON.failed })
  return out
}

// filesWithoutRows: classifyBatch chỉ thấy file có dòng trên bảng. File của
// lô mà xử lý không ra dòng nào (kể cả dòng lỗi) sẽ lọt im lặng — đưa nó
// vào chờ xử lý với lý do lỗi xử lý.
export function filesWithoutRows(files: string[], rows: OrderRow[]): PendingItem[] {
  const seen = new Set(rows.map((r) => r.fileName))
  return files
    .filter((f) => !seen.has(baseName(f)))
    .map((f) => ({ file: f, po: '', reason: REASON.failed }))
}

export interface ReadyInput {
  enabled: boolean
  locked: boolean // giấy phép chưa mở khoá (LockOverlay đang che app)
  tableOrigin: TableOrigin
  isProcessing: boolean
  isPushing: boolean
  zaloSending: boolean
  misaModalOpen: boolean
  settingsOpen: boolean
  tmdtMissingOpen: boolean
  tmdtRangeOpen: boolean // modal chọn khoảng ngày TMĐT của lô tay đang mở
  autoRunning: boolean
}

// intakeReady: Go chỉ quét Outlook khi UI rảnh hẳn. Bảng đang giữ kết quả
// lô tay thì dừng — chạy lô tự động sẽ xoá kết quả người dùng đang xem.
export function intakeReady(s: ReadyInput): boolean {
  return (
    s.enabled &&
    !s.locked &&
    s.tableOrigin !== 'manual' &&
    !s.isProcessing &&
    !s.isPushing &&
    !s.zaloSending &&
    !s.misaModalOpen &&
    !s.settingsOpen &&
    !s.tmdtMissingOpen &&
    !s.tmdtRangeOpen &&
    !s.autoRunning
  )
}

// shouldRunBatchNow: Go chỉ xét ready lúc BẮT ĐẦU tick rồi mất vài giây tải
// mail, nên intake:batch có thể tới khi UI vừa bận (người dùng bấm xử lý
// tay). Khi đó phải GIỮ lô lại chứ không chạy đè lên bảng/sự kiện của lô
// tay. Bỏ qua enabled: file đã tải và mail đã đánh dấu đọc, tắt tự động
// giữa chừng vẫn phải xử lý nốt lô này. Giấy phép khoá thì vẫn giữ lô: app
// bị khoá không được tải/gửi Zalo/đẩy MISA thay người dùng.
export function shouldRunBatchNow(s: ReadyInput): boolean {
  return intakeReady({ ...s, enabled: true })
}

// zaloWaitTimeoutMs: Go gửi tuần tự, mỗi job tối đa 2 lần × zaloJobTimeout
// (90 giây). Lô nhiều tin mà chờ cố định 30 phút thì có thể hết giờ trong
// khi Go vẫn đang gửi — bước MISA/phân loại sẽ chạy với zaloOk thiếu. Cộng
// thêm 5 phút cho đăng nhập/mở Chrome, không bao giờ dưới 30 phút.
const ZALO_JOB_TIMEOUT_MS = 90 * 1000
export function zaloWaitTimeoutMs(jobCount: number): number {
  return Math.max(30 * 60 * 1000, jobCount * 2 * ZALO_JOB_TIMEOUT_MS + 5 * 60 * 1000)
}
