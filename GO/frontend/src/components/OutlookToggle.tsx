import { useEffect, useRef, useState } from 'react'
import { FaChevronDown, FaEnvelope, FaRotateRight } from 'react-icons/fa6'
import { CheckOutlookNow, SetOutlookIntakeEnabled } from '../../wailsjs/go/main/App'
import { useAppStore } from '../store/appStore'

// Công tắc tự động Outlook gọn trên header, cạnh nút Cài đặt. Chi tiết (tài
// khoản, lần quét, lỗi, "Kiểm tra ngay") nằm trong bảng nhỏ bấm mũi tên mới
// mở, để header không phình. Chấm màu cho biết tình trạng nhanh:
// xanh = chạy, vàng = tạm dừng vì lô tay, đỏ = có lỗi.
export function OutlookToggle() {
  const intakeStatus = useAppStore((s) => s.intakeStatus)
  const tableOrigin = useAppStore((s) => s.tableOrigin)
  const autoRunning = useAppStore((s) => s.autoRunning)
  const appendLog = useAppStore((s) => s.appendLog)
  const openSettings = useAppStore((s) => s.openSettings)
  const [toggling, setToggling] = useState(false)
  const [checking, setChecking] = useState(false)
  const [open, setOpen] = useState(false)
  const rootRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  // Chưa đọc được trạng thái từ Go thì chưa biết bật hay tắt — không vẽ
  // công tắc sai.
  if (!intakeStatus) return null
  const enabled = intakeStatus.enabled
  const hasError = !!intakeStatus.lastError
  const paused = tableOrigin === 'manual'

  // Go phát intake:status ngay sau khi lưu nên công tắc theo trạng thái thật,
  // không đổi cờ lạc quan ở đây.
  async function toggle() {
    setToggling(true)
    try {
      await SetOutlookIntakeEnabled(!enabled)
      appendLog(enabled ? '⏸️ Đã tắt tự động nhận đơn Outlook.' : '▶️ Đã bật tự động nhận đơn Outlook.')
    } catch (err) {
      appendLog(`❌ Lỗi bật/tắt tự động Outlook: ${String(err)}`)
    } finally {
      setToggling(false)
    }
  }

  async function checkNow() {
    setChecking(true)
    try {
      await CheckOutlookNow()
    } catch (err) {
      appendLog(`❌ Lỗi kiểm tra Outlook: ${String(err)}`)
    } finally {
      setChecking(false)
    }
  }

  const dot = !enabled
    ? ''
    : hasError
      ? 'bg-danger shadow-[0_0_6px_theme(colors.danger)]'
      : paused
        ? 'bg-warning'
        : autoRunning
          ? 'animate-pulse bg-accent shadow-[0_0_6px_theme(colors.accent)]'
          : 'bg-success shadow-[0_0_6px_theme(colors.success)]'

  const stateText = !enabled
    ? 'Đang tắt'
    : autoRunning
      ? 'Đang chạy lô tự động'
      : paused
        ? 'Tạm dừng — có lô tay trên bảng'
        : 'Đang bật'

  return (
    <div ref={rootRef} className="relative ml-1.5">
      <div
        className={`flex items-center gap-2 rounded-lg border py-1 pl-2 pr-1 transition-colors ${
          open ? 'border-accent' : 'border-border'
        }`}
      >
        <button
          type="button"
          role="switch"
          aria-checked={enabled}
          onClick={toggle}
          disabled={toggling}
          title={enabled ? 'Tắt tự động nhận đơn Outlook' : 'Bật tự động nhận đơn Outlook'}
          className={`relative h-[18px] w-8 flex-shrink-0 rounded-full border transition-colors disabled:opacity-50 ${
            enabled ? 'border-success/60 bg-success/25' : 'border-border bg-bg'
          }`}
        >
          <span
            className={`absolute top-1/2 h-3 w-3 -translate-y-1/2 rounded-full transition-all ${
              enabled ? 'left-[16px] bg-success' : 'left-[2px] bg-muted'
            }`}
          />
        </button>
        <button
          type="button"
          onClick={() => setOpen((o) => !o)}
          aria-expanded={open}
          title="Chi tiết tự động Outlook"
          className="flex items-center gap-1.5 rounded-md px-1 py-0.5 text-xs font-semibold text-muted transition-colors hover:text-ink"
        >
          <FaEnvelope size={11} className={enabled ? 'text-ink' : ''} />
          <span className={enabled ? 'text-ink' : ''}>Outlook</span>
          {dot && <span className={`h-1.5 w-1.5 rounded-full ${dot}`} />}
          <FaChevronDown size={9} className={`transition-transform ${open ? 'rotate-180' : ''}`} />
        </button>
      </div>

      {open && (
        <div className="absolute left-0 top-[calc(100%+6px)] z-50 w-72 rounded-xl border border-border bg-panel p-3 text-xs shadow-2xl shadow-black/50">
          <div className="mb-2 font-semibold text-ink">Tự động nhận đơn Outlook</div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5">
            <dt className="text-muted">Trạng thái</dt>
            <dd className="text-ink">{stateText}</dd>
            <dt className="text-muted">Tài khoản</dt>
            <dd className={`truncate font-mono ${intakeStatus.account ? 'text-ink' : 'text-warning'}`}>
              {intakeStatus.account || 'chưa chọn'}
            </dd>
            <dt className="text-muted">Quét lúc</dt>
            <dd className="font-mono text-ink">{intakeStatus.lastCheck || '—'}</dd>
            <dt className="text-muted">Chu kỳ</dt>
            <dd className="text-ink">{intakeStatus.intervalMinutes} phút</dd>
          </dl>
          {hasError && (
            <p className="mt-2 break-words rounded-lg border border-danger/40 bg-danger/10 px-2 py-1.5 font-mono text-[11px] text-danger">
              {intakeStatus.lastError}
            </p>
          )}
          <div className="mt-3 flex gap-2">
            <button
              type="button"
              onClick={checkNow}
              disabled={checking || !enabled}
              className="flex flex-1 items-center justify-center gap-1.5 rounded-lg border border-border px-2 py-1.5 font-medium text-ink transition-colors hover:border-accent hover:text-accent disabled:opacity-40"
            >
              <FaRotateRight size={10} /> Kiểm tra ngay
            </button>
            <button
              type="button"
              onClick={() => {
                setOpen(false)
                openSettings('outlook')
              }}
              className="flex-1 rounded-lg border border-border px-2 py-1.5 font-medium text-ink transition-colors hover:border-accent hover:text-accent"
            >
              Cài đặt…
            </button>
          </div>
        </div>
      )}
    </div>
  )
}
