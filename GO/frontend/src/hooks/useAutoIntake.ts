import { useEffect } from 'react'
import { EventsOn, EventsOnce } from '../../wailsjs/runtime/runtime'
import {
  FinishIntakeBatch,
  InspectTMDTFiles,
  MisaResolveRoutes,
  OutlookIntakeStatus,
  PushMisa,
  SendZaloMessages,
  SetIntakeReady,
} from '../../wailsjs/go/main/App'
import { useAppStore, type IntakeStatus } from '../store/appStore'
import { startProcessing } from '../lib/startProcessing'
import { buildZaloJobs } from '../lib/zaloJobs'
import { groupKeyFor } from '../lib/zaloGrouping'
import { buildMisaGroups } from '../lib/misaBranch'
import { REASON, classifyBatch, cleanMisaGroups, type PendingItem } from '../lib/autoIntake'
import {
  buildMisaJobs,
  fileByName,
  filesWithoutRows,
  fillMissingAsFailed,
  heldRetryJobs,
  intakeReady,
  selectZaloKeys,
  shouldRunBatchNow,
  zaloWaitTimeoutMs,
  type ReadyInput,
} from '../lib/autoIntakeChain'

interface IntakeBatch { id: string; files: string[] }

type StoreState = ReturnType<typeof useAppStore.getState>

function readyInputOf(s: StoreState): ReadyInput {
  return {
    enabled: !!s.intakeStatus?.enabled,
    locked: s.lockStatus !== 'unlocked',
    tableOrigin: s.tableOrigin,
    isProcessing: s.isProcessing,
    isPushing: s.isPushing,
    zaloSending: s.zaloSending,
    misaModalOpen: s.misaModalOpen,
    settingsOpen: s.settingsTab !== null,
    tmdtMissingOpen: s.tmdtMissing !== null,
    tmdtRangeOpen: s.tmdtRangeOpen,
    autoRunning: s.autoRunning,
  }
}

// Lô tới lúc UI đang bận được giữ ở đây, chạy khi UI rảnh (xem
// shouldRunBatchNow). Chưa gọi FinishIntakeBatch nên Go vẫn giữ InFlight và
// không phát lô thứ hai. Biến cấp module vì App chỉ mount hook này một lần.
let heldBatch: IntakeBatch | null = null

// Rộng tay: lô lớn + đăng nhập Zalo/MISA có thể lâu. Chỉ để một sự kiện bị
// lạc không bao giờ làm chuỗi treo mãi mà bỏ qua FinishIntakeBatch.
const EVENT_TIMEOUT_MS = 30 * 60 * 1000

interface EventWait {
  done: Promise<boolean> // true = sự kiện tới, false = hết giờ / huỷ
  fired: () => boolean
  cancel: () => void
}

// waitEvent PHẢI được gọi TRƯỚC method Go tương ứng: Go phát sự kiện từ
// goroutine nền, có thể tới trước cả khi lời gọi bind trả về.
function waitEvent(name: string, timeoutMs = EVENT_TIMEOUT_MS): EventWait {
  let fired = false
  let settle: (v: boolean) => void = () => {}
  const done = new Promise<boolean>((resolve) => { settle = resolve })
  const off = EventsOnce(name, () => {
    fired = true
    clearTimeout(timer)
    settle(true)
  })
  const timer = setTimeout(() => {
    off()
    useAppStore.getState().appendLog(`⚠️ Tự động Outlook: quá ${Math.round(timeoutMs / 60000)} phút không thấy "${name}" — coi bước này là lỗi.`)
    settle(false)
  }, timeoutMs)
  return {
    done,
    fired: () => fired,
    cancel: () => { off(); clearTimeout(timer); settle(false) },
  }
}

// runChain chạy một lô Outlook: xử lý → Zalo → MISA → phân loại. Trả về
// danh sách file vào "chờ xử lý"; onItems cập nhật dần để nếu gãy giữa
// chừng thì phần đã biết (file TMĐT) vẫn giữ đúng lý do.
async function runChain(batch: IntakeBatch, onItems: (items: PendingItem[]) => void): Promise<PendingItem[]> {
  const store = useAppStore.getState

  // (1) TMĐT cần người chọn khoảng ngày → không chạy tự động.
  const tmdtFiles = await InspectTMDTFiles(batch.files)
  const tmdtSet = new Set(tmdtFiles)
  const rest = batch.files.filter((f) => !tmdtSet.has(f))
  onItems(tmdtFiles.map((f) => ({ file: f, po: '', reason: REASON.tmdt })))
  if (rest.length === 0) {
    return classifyBatch({
      rows: [], groupKey: groupKeyFor, fileByName: {}, zaloOk: {}, misaOrders: {},
      noBranchKeys: [], noExcelRowKeys: [], tmdtFiles,
    })
  }

  // (2) Xử lý.
  const processWait = waitEvent('process:done')
  await startProcessing(rest, {}, 'auto')
  if (!store().isProcessing && !processWait.fired()) {
    // ProcessFiles ném lỗi (startProcessing đã log) → không có process:done.
    processWait.cancel()
    throw new Error('ProcessFiles lỗi')
  }
  if (!(await processWait.done)) {
    // Mất process:done (hoặc Go từ chối lô mà không phát sự kiện): nhả nút
    // để UI không kẹt "ĐANG XỬ LÝ..." mãi. Nếu Go thật ra vẫn đang chạy thì
    // reserveBatch phía Go vẫn chặn lô chồng, và process:done tới muộn chỉ
    // đặt lại false lần nữa.
    store().setProcessing(false)
    throw new Error('không thấy process:done')
  }

  const rows = store().rows
  // Mốc giờ thường do ResultTable đóng dấu, nhưng nó chỉ chạy khi tab Xử lý
  // đang mở. Đóng dấu bù (stamp-once, không đè dấu đã có) để tin Zalo có giờ.
  const now = new Date().toLocaleTimeString('vi-VN', { hour12: false })
  rows.forEach((_, i) => store().stampReceivedAt(i, now))

  // (3) Zalo: mọi nhóm trừ nhóm toàn dòng lỗi, giá cơ sở mặc định.
  const zaloOk: Record<string, boolean> = {}
  const zaloKeys = selectZaloKeys(rows, groupKeyFor)
  if (zaloKeys.length > 0) {
    const jobs = buildZaloJobs(rows, zaloKeys, {
      resolvedChoice: {},
      receivedAt: store().receivedAt,
      jitPeriodBySource: store().jitPeriodState.periodBySource,
    })
    const offSent = EventsOn('zalo:sent', (d: { po: string; ok: boolean }) => {
      if (d?.po) zaloOk[d.po] = d.ok === true
    })
    const zaloWait = waitEvent('zalo:done', zaloWaitTimeoutMs(jobs.length))
    store().appendLog(`📨 Bắt đầu gửi ${jobs.length} tin Zalo...`)
    store().setZaloSending(true)
    try {
      await SendZaloMessages(jobs)
      await zaloWait.done
    } catch (err) {
      zaloWait.cancel()
      store().appendLog(`❌ Lỗi gửi Zalo: ${String(err)}`)
    } finally {
      offSent()
      store().setZaloSending(false)
    }
  }

  // (4) MISA: chỉ nhóm sạch hoàn toàn, không bao giờ force.
  const { groups: seeds, skipped } = buildMisaGroups(rows, groupKeyFor)
  const clean = cleanMisaGroups(seeds, rows, groupKeyFor)
  let noBranchKeys: string[] = []
  if (clean.length > 0) {
    let infos: { key: string; label: string; branch: string }[] = []
    try {
      infos = await MisaResolveRoutes(
        clean.map((s) => ({ system: s.system, customerCode: s.customerCode, shipTo: s.shipTo })),
      )
    } catch (err) {
      // Không phân giải được nhánh → coi như mọi nhóm chưa có nhánh.
      store().appendLog(`❌ Không phân giải được nhánh MISA: ${String(err)}`)
    }
    const built = buildMisaJobs(clean, infos)
    noBranchKeys = built.noBranchKeys
    const pushOnce = async (jobs: typeof built.jobs) => {
      const misaWait = waitEvent('misa:done')
      store().clearMisaResults()
      store().setPushing(true)
      try {
        await PushMisa(jobs, false)
        await misaWait.done
      } catch (err) {
        misaWait.cancel()
        store().appendLog(`❌ Lỗi đẩy MISA: ${String(err)}`)
        store().setPushing(false)
      }
    }
    if (built.jobs.length > 0) {
      await pushOnce(built.jobs)
      // Một đơn "đã tồn tại"/không hợp lệ làm MISA chặn ghi cả nhánh; đơn hợp
      // lệ còn lại bị 'held'. Đẩy lại riêng chúng đúng MỘT lần (không force)
      // — lượt thứ hai chỉ còn đơn MISA đã báo hợp lệ.
      const retry = heldRetryJobs(built.jobs, store().misaOrders)
      if (retry.length > 0) {
        store().appendLog(`🔁 MISA: đẩy lại ${retry.length} đơn hợp lệ bị giữ vì đơn khác cùng nhánh lỗi/đã tồn tại`)
        await pushOnce(retry)
      }
    }
  }

  // (5) Phân loại. File không ra dòng nào thì classifyBatch không thấy —
  // thêm riêng để không file nào của lô lọt im lặng.
  const classified = classifyBatch({
    rows,
    groupKey: groupKeyFor,
    fileByName: fileByName(rest),
    zaloOk,
    misaOrders: store().misaOrders,
    noBranchKeys,
    noExcelRowKeys: skipped.map((s) => s.key),
    tmdtFiles,
  })
  return [...classified, ...filesWithoutRows(rest, rows)]
}

async function handleBatch(batch: IntakeBatch) {
  const store = useAppStore.getState
  if (store().autoRunning) {
    store().appendLog(`⚠️ Bỏ qua lô Outlook ${batch.id}: đang chạy một lô tự động khác.`)
    return
  }
  if (!shouldRunBatchNow(readyInputOf(store()))) {
    if (heldBatch && heldBatch.id !== batch.id) {
      store().appendLog(`⚠️ Bỏ qua lô Outlook ${batch.id}: đã có lô ${heldBatch.id} đang chờ.`)
      return
    }
    heldBatch = batch
    store().appendLog(`⏸️ Lô Outlook ${batch.id} chờ tới khi app rảnh`)
    return
  }
  const files = batch.files ?? []
  store().setAutoRunning(true)
  let items: PendingItem[] = []
  let failed = false
  try {
    items = await runChain({ id: batch.id, files }, (partial) => { items = partial })
  } catch (err) {
    failed = true
    store().appendLog(`❌ Lô Outlook ${batch.id} gãy giữa chừng: ${String(err)}`)
  } finally {
    if (failed) items = fillMissingAsFailed(files, items)
    store().appendLog(`📬 Lô Outlook ${batch.id}: ${files.length} file, ${items.length} mục vào chờ xử lý`)
    try {
      await FinishIntakeBatch(batch.id, items)
    } catch (err) {
      store().appendLog(`❌ Không đóng được lô Outlook ${batch.id}: ${String(err)}`)
    }
    store().setAutoRunning(false)
  }
}

// useAutoIntake nối tự động Outlook phía Go với UI: báo Go lúc UI rảnh,
// nhận trạng thái/log, và chạy chuỗi cho mỗi intake:batch.
export function useAutoIntake() {
  const enabled = useAppStore((s) => !!s.intakeStatus?.enabled)
  const locked = useAppStore((s) => s.lockStatus !== 'unlocked')
  const tableOrigin = useAppStore((s) => s.tableOrigin)
  const isProcessing = useAppStore((s) => s.isProcessing)
  const isPushing = useAppStore((s) => s.isPushing)
  const zaloSending = useAppStore((s) => s.zaloSending)
  const misaModalOpen = useAppStore((s) => s.misaModalOpen)
  const settingsOpen = useAppStore((s) => s.settingsTab !== null)
  const tmdtMissingOpen = useAppStore((s) => s.tmdtMissing !== null)
  const autoRunning = useAppStore((s) => s.autoRunning)

  const tmdtRangeOpen = useAppStore((s) => s.tmdtRangeOpen)

  const input: ReadyInput = {
    enabled, locked, tableOrigin, isProcessing, isPushing, zaloSending,
    misaModalOpen, settingsOpen, tmdtMissingOpen, tmdtRangeOpen, autoRunning,
  }
  const ready = intakeReady(input)
  const canRunHeld = shouldRunBatchNow(input)

  useEffect(() => {
    SetIntakeReady(ready).catch(() => {})
  }, [ready])

  // Lô đang bị giữ: chạy ngay khi UI rảnh lại.
  useEffect(() => {
    if (!canRunHeld || !heldBatch) return
    const b = heldBatch
    heldBatch = null
    void handleBatch(b)
  }, [canRunHeld])

  useEffect(() => {
    const { setIntakeStatus, appendLog } = useAppStore.getState()
    const offStatus = EventsOn('intake:status', (s: IntakeStatus) => setIntakeStatus(s))
    const offLog = EventsOn('intake:log', (line: string) => appendLog(line))
    const offBatch = EventsOn('intake:batch', (b: IntakeBatch) => { void handleBatch(b) })
    OutlookIntakeStatus()
      .then((s) => setIntakeStatus(s))
      .catch((err) => appendLog(`⚠️ Không đọc được trạng thái tự động Outlook: ${String(err)}`))
    return () => {
      offStatus()
      offLog()
      offBatch()
    }
  }, [])
}
