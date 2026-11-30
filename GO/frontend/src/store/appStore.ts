import { create } from 'zustand'
import type { LogEntry, OrderRow } from '../types'
import type { PriceBasis } from '../lib/zaloMessage'
import type { SettingsTab } from '../lib/settingsTabs'
import { upsertOrderRow } from '../lib/orderRowUpsert'
import {
  beginJITPeriodUpdate as beginJITPeriodUpdateState,
  completeJITPeriodUpdate as completeJITPeriodUpdateState,
  createJITPeriodState,
  resetJITPeriodState,
  type JITPeriodRequest,
  type JITPeriodState,
} from '../lib/jitPeriodState'
import { createBatchProgress, type BatchProgress } from '../lib/batchProgress'
import type { TMDTMissingCombo } from '../lib/tmdtMissing'
import type { MisaOrderStatus } from '../lib/misaBranch'
import type { TableOrigin } from '../lib/autoIntakeChain'
import type { main } from '../../wailsjs/go/models'

export type IntakeStatus = main.IntakeStatus

export type LockStatus = 'checking' | 'unlocked' | 'locked'

export interface MisaPushResult {
  branch: string
  ok: boolean
  valid: number
  invalid: number
  message: string
  // canForce chỉ bật khi MISA ĐÃ đọc được file, chỉ ra dòng nào hỏng, và
  // còn dòng hợp lệ để ghi. Lỗi đăng nhập hay sai bộ dữ liệu thì ghi phần
  // hợp lệ không cứu được gì nên backend để false — đừng suy ra từ
  // invalid > 0 ở đây.
  canForce?: boolean
}

interface AppState {
  files: string[]
  isProcessing: boolean
  batchProgress: BatchProgress
  logLines: LogEntry[]
  rows: OrderRow[]
  lockStatus: LockStatus
  isPushing: boolean
  misaResults: MisaPushResult[]
  setPushing: (pushing: boolean) => void
  appendMisaResult: (result: MisaPushResult) => void
  clearMisaResults: () => void
  misaOrders: Record<string, MisaOrderStatus>
  mergeMisaOrders: (statuses: MisaOrderStatus[]) => void
  selectedPOs: Set<string>
  resolvedChoice: Record<string, PriceBasis>
  receivedAt: Record<number, string>
  jitPeriodState: JITPeriodState
  togglePOSelection: (po: string) => void
  toggleAllPOs: (allPOs: string[], checked: boolean) => void
  clearSelection: () => void
  deselectPO: (po: string) => void
  setResolvedChoice: (key: string, choice: PriceBasis) => void
  clearResolvedChoice: () => void
  stampReceivedAt: (rowIndex: number, time: string) => void
  clearReceivedAt: () => void
  zaloQR: string | null
  setZaloQR: (svgMarkup: string | null) => void
  settingsTab: SettingsTab | null
  openSettings: (tab: SettingsTab) => void
  closeSettings: () => void
  tmdtMissing: TMDTMissingCombo[] | null
  setTMDTMissing: (list: TMDTMissingCombo[] | null) => void
  setFiles: (files: string[]) => void
  addFiles: (files: string[]) => void
  removeFiles: (files: string[]) => void
  setProcessing: (processing: boolean) => void
  setBatchProgress: (progress: BatchProgress) => void
  appendLog: (line: string) => void
  clearLog: () => void
  appendRow: (row: OrderRow) => void
  upsertRow: (row: OrderRow) => void
  resetRows: () => void
  beginJITPeriodUpdate: (sourceId: string) => JITPeriodRequest | null
  completeJITPeriodUpdate: (request: JITPeriodRequest, period?: string) => boolean
  adjustRowDonGia: (rowIndex: number, delta: number) => void
  setLockStatus: (status: LockStatus) => void
  tableOrigin: TableOrigin
  setTableOrigin: (origin: TableOrigin) => void
  misaModalOpen: boolean
  setMisaModalOpen: (open: boolean) => void
  tmdtRangeOpen: boolean
  setTmdtRangeOpen: (open: boolean) => void
  zaloSending: boolean
  setZaloSending: (sending: boolean) => void
  autoRunning: boolean
  setAutoRunning: (running: boolean) => void
  intakeStatus: IntakeStatus | null
  setIntakeStatus: (status: IntakeStatus | null) => void
}

export const useAppStore = create<AppState>((set, get) => ({
  files: [],
  isProcessing: false,
  batchProgress: createBatchProgress(),
  logLines: [],
  rows: [],
  // Blocks the UI by default until the first "applock:status" event
  // arrives from the backend (see useWailsEvents.ts) - fail-safe: never
  // briefly render as unlocked before the license has actually been
  // verified.
  lockStatus: 'checking',
  isPushing: false,
  // Kết quả từng nhánh của lượt đẩy MISA hiện tại. Modal KHÔNG tự đóng
  // khi xong - nó chuyển sang màn hình kết quả, và nhánh đã vào sổ bị
  // khoá lại để bấm đẩy lại chỉ gửi nhánh còn lỗi.
  misaResults: [],
  // Trạng thái từng đơn (khoá theo groupKeyFor) qua MỌI lượt đẩy của lô
  // hiện tại. Sống ở store chứ không trong modal: đóng modal giữa lúc đẩy
  // thì backend vẫn chạy nốt, mở lại phải thấy đúng đơn nào đã vào sổ —
  // và không được cho đẩy lại đơn đó. Chỉ xoá khi sang lô mới (resetRows).
  misaOrders: {},
  selectedPOs: new Set(),
  resolvedChoice: {},
  // Wall-clock moment each row FIRST appeared in the results table, keyed
  // by row index - the frontend's stand-in for a server-side "finished
  // processing at" timestamp. Shared state (not a ResultTable ref) because
  // TWO places must show the SAME instant for one PO: the "Xem nội dung
  // Zalo" preview modal and the message ControlPanel actually sends. When
  // ControlPanel stamped its own new Date() at send time, the customer
  // received a different (and mislabelled - "processed at", but really
  // "sent at") time than the one the user reviewed in the preview.
  receivedAt: {},
  jitPeriodState: createJITPeriodState(),
  // Mã QR đăng nhập Zalo hiện tại (chuỗi markup SVG lấy trực tiếp từ
  // trang, đọc trong EnsureLoggedIn - xem GO/internal/zalosend) - null
  // nghĩa là không cần hiện popup QR (chưa tới lúc cần, hoặc đã đăng
  // nhập xong). Đẩy lên zalo:log/zalo:qr qua useWailsEvents.ts.
  zaloQR: null,
  // Tab Cài đặt đang mở, null = popup đóng. Nằm ở store chứ không phải
  // useState trong App.tsx vì OrderContentModal (bản xem trước tin Zalo)
  // cũng cần mở được popup này - nó hiện nút "Mở Cài đặt > Zalo" cho đơn
  // chưa gán nhóm, mà nó lại được mount sâu trong ProcessTab, không với
  // tới state cục bộ của App.
  settingsTab: null,
  // Danh sách mã chưa khai báo mà nhánh TMĐT đang chờ người dùng bổ
  // sung. null = không có modal. Backend đang CHỜ trên channel khi khác
  // null, nên mọi đường đóng modal phải gọi Resolve hoặc Cancel.
  tmdtMissing: null,
  // Bảng đang chứa kết quả của ai: 'manual' = lô tay, tự động Outlook phải
  // tạm dừng tới khi người dùng bấm "Xong, cho chạy tiếp" ('released') —
  // chạy lô tự động là resetRows, xoá mất kết quả người dùng đang xem.
  tableOrigin: 'empty',
  // Các cờ dưới đây nằm ở store (không phải state cục bộ) vì useAutoIntake
  // cần đọc chúng để báo Go "UI đang rảnh" (SetIntakeReady).
  misaModalOpen: false,
  // Modal chọn khoảng ngày TMĐT của lô tay: bấm xác nhận là resetRows, nên
  // tự động không được chạy chen khi nó đang mở.
  tmdtRangeOpen: false,
  zaloSending: false,
  // true suốt chuỗi tự động (xử lý → Zalo → MISA → FinishIntakeBatch):
  // khoá nút tay để người dùng không chen một lô tay vào giữa.
  autoRunning: false,
  intakeStatus: null,
  setFiles: (files) => set({ files }),
  addFiles: (newFiles) =>
    set((state) => ({
      files: Array.from(new Set([...state.files, ...newFiles])),
    })),
  removeFiles: (toRemove) =>
    set((state) => ({
      files: state.files.filter((f) => !toRemove.includes(f)),
    })),
  setProcessing: (isProcessing) => set({ isProcessing }),
  setBatchProgress: (batchProgress) => set({ batchProgress }),
  appendLog: (line) =>
    set((state) => ({
      logLines: [
        ...state.logLines,
        { time: new Date().toLocaleTimeString('vi-VN', { hour12: false }), text: line },
      ],
    })),
  clearLog: () => set({ logLines: [] }),
  appendRow: (row) => set((state) => ({ rows: [...state.rows, row] })),
  upsertRow: (row) => set((state) => ({ rows: upsertOrderRow(state.rows, row) })),
  resetRows: () => set((state) => ({
    rows: [],
    misaOrders: {},
    misaResults: [],
    jitPeriodState: resetJITPeriodState(state.jitPeriodState),
  })),
  beginJITPeriodUpdate: (sourceId) => {
    const transition = beginJITPeriodUpdateState(get().jitPeriodState, sourceId)
    if (transition.request) set({ jitPeriodState: transition.state })
    return transition.request
  },
  completeJITPeriodUpdate: (request, period) => {
    const transition = completeJITPeriodUpdateState(get().jitPeriodState, request, period)
    if (transition.accepted) set({ jitPeriodState: transition.state })
    return transition.accepted
  },
  // Applied after ConfirmPrice succeeds for one mismatched SKU: donGia is
  // the order's total (sum of unitPrice * qty across every product line,
  // computed once on the Go side - see PriceMismatchDetail's own doc
  // comment), and SystemPrice is already the price counted in that total
  // by default, so only the delta between the newly confirmed price and
  // whichever price was previously in effect needs to be added - not a
  // full recomputation from scratch, which the frontend has no way to do
  // (it never receives the order's other, non-mismatched line items).
  adjustRowDonGia: (rowIndex, delta) =>
    set((state) => {
      const row = state.rows[rowIndex]
      if (!row) return state
      const current = Number(row.donGia)
      if (Number.isNaN(current)) return state
      const rows = [...state.rows]
      rows[rowIndex] = { ...row, donGia: String(Math.round(current + delta)) }
      return { rows }
    }),
  setLockStatus: (lockStatus) => set({ lockStatus }),
  setPushing: (isPushing) => set({ isPushing }),
  appendMisaResult: (result) =>
    set((state) => ({ misaResults: [...state.misaResults, result] })),
  clearMisaResults: () => set({ misaResults: [] }),
  mergeMisaOrders: (statuses) =>
    set((state) => {
      const next = { ...state.misaOrders }
      for (const s of statuses) next[s.key] = s
      return { misaOrders: next }
    }),
  togglePOSelection: (po) =>
    set((state) => {
      const next = new Set(state.selectedPOs)
      if (next.has(po)) next.delete(po)
      else next.add(po)
      return { selectedPOs: next }
    }),
  toggleAllPOs: (allPOs, checked) => set({ selectedPOs: checked ? new Set(allPOs) : new Set() }),
  clearSelection: () => set({ selectedPOs: new Set() }),
  // Unconditional removal of exactly one PO, unlike togglePOSelection.
  // Driven by the backend's zalo:sent event for POs that ACTUALLY sent, so
  // the ones that failed stay ticked and can be retried without re-sending
  // to the groups that already received the message.
  deselectPO: (po) =>
    set((state) => {
      if (!state.selectedPOs.has(po)) return state
      const next = new Set(state.selectedPOs)
      next.delete(po)
      return { selectedPOs: next }
    }),
  setResolvedChoice: (key, choice) =>
    set((state) => ({ resolvedChoice: { ...state.resolvedChoice, [key]: choice } })),
  clearResolvedChoice: () => set({ resolvedChoice: {} }),
  // Stamp-once semantics: the first sighting of a row index wins and later
  // calls are a no-op, so a row's timestamp never drifts on re-render.
  // Returning the untouched state (not a fresh object) means zustand skips
  // notifying subscribers at all for those no-op calls.
  stampReceivedAt: (rowIndex, time) =>
    set((state) =>
      state.receivedAt[rowIndex] ? state : { receivedAt: { ...state.receivedAt, [rowIndex]: time } },
    ),
  clearReceivedAt: () => set({ receivedAt: {} }),
  // Chuỗi rỗng từ backend (zalo:qr) cũng coi như null - "không cần hiện
  // QR nữa" (đã đăng nhập, hoặc hết giờ chờ).
  setZaloQR: (svgMarkup) => set({ zaloQR: svgMarkup || null }),
  openSettings: (tab) => set({ settingsTab: tab }),
  closeSettings: () => set({ settingsTab: null }),
  // Danh sách rỗng cũng coi như "không có gì cần khai" để modal không bật
  // với một form trống — backend chỉ phát sự kiện khi thực sự thiếu, đây
  // là lớp phòng vệ thứ hai.
  setTMDTMissing: (list) => set({ tmdtMissing: list && list.length > 0 ? list : null }),
  setTableOrigin: (tableOrigin) => set({ tableOrigin }),
  setMisaModalOpen: (misaModalOpen) => set({ misaModalOpen }),
  setTmdtRangeOpen: (tmdtRangeOpen) => set({ tmdtRangeOpen }),
  setZaloSending: (zaloSending) => set({ zaloSending }),
  setAutoRunning: (autoRunning) => set({ autoRunning }),
  setIntakeStatus: (intakeStatus) => set({ intakeStatus }),
}))
