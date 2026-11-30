import { useState } from 'react'
import { CheckOutlookNow, SetOutlookIntakeEnabled } from '../../wailsjs/go/main/App'
import { useAppStore } from '../store/appStore'

// Băng trạng thái nhận đơn Outlook tự động, kèm công tắc bật/tắt nhanh để
// không phải mở Cài đặt. Khi tắt chỉ còn một dòng gọn với công tắc.
export function AutoIntakeBanner() {
  const intakeStatus = useAppStore((s) => s.intakeStatus)
  const tableOrigin = useAppStore((s) => s.tableOrigin)
  const autoRunning = useAppStore((s) => s.autoRunning)
  const setTableOrigin = useAppStore((s) => s.setTableOrigin)
  const appendLog = useAppStore((s) => s.appendLog)
  const [checking, setChecking] = useState(false)
  const [toggling, setToggling] = useState(false)

  // Chưa đọc được trạng thái từ Go thì chưa biết bật hay tắt — không vẽ
  // công tắc sai.
  if (!intakeStatus) return null
  const enabled = intakeStatus.enabled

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

  // Go phát intake:status ngay sau khi lưu nên công tắc tự cập nhật theo
  // trạng thái thật, không đổi cờ lạc quan ở đây.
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

  const paused = enabled && tableOrigin === 'manual'
  // Lô đã tải về (mail đã đánh dấu đọc) mà tự động bị tắt thì lô nằm chờ
  // — vẫn phải hiện để người dùng biết bật lại.
  const held = intakeStatus.inFlight && !autoRunning

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-3 rounded-xl border border-border bg-panel px-3.5 py-2 text-xs">
        <button
          type="button"
          role="switch"
          aria-checked={enabled}
          onClick={toggle}
          disabled={toggling}
          title={enabled ? 'Tắt tự động nhận đơn Outlook' : 'Bật tự động nhận đơn Outlook'}
          className={`relative h-5 w-9 flex-shrink-0 rounded-full border transition-colors disabled:opacity-50 ${
            enabled ? 'border-success/60 bg-success/30' : 'border-border bg-bg'
          }`}
        >
          <span
            className={`absolute top-1/2 h-3.5 w-3.5 -translate-y-1/2 rounded-full transition-all ${
              enabled ? 'left-[18px] bg-success' : 'left-[2px] bg-muted'
            } ${paused ? '!bg-warning' : ''}`}
          />
        </button>
        <span className={`flex-shrink-0 font-semibold ${enabled ? 'text-ink' : 'text-muted'}`}>
          Tự động Outlook: {enabled ? 'bật' : 'tắt'}
        </span>
        {enabled && intakeStatus.account && (
          <span className="flex-shrink-0 font-mono text-muted" title="Tài khoản nhận đơn">
            {intakeStatus.account}
          </span>
        )}
        {enabled && intakeStatus.lastCheck && (
          <span className="flex-shrink-0 font-mono text-muted">Quét lúc {intakeStatus.lastCheck}</span>
        )}
        {enabled && intakeStatus.lastError && (
          <span className="min-w-0 flex-1 truncate font-mono text-danger" title={intakeStatus.lastError}>
            {intakeStatus.lastError}
          </span>
        )}
        {enabled && (
          <button
            type="button"
            onClick={checkNow}
            disabled={checking}
            className="ml-auto flex-shrink-0 rounded-lg border border-border px-3 py-1 font-medium text-ink transition-colors hover:border-accent hover:text-accent disabled:opacity-40"
          >
            Kiểm tra ngay
          </button>
        )}
      </div>
      {autoRunning && (
        <div className="rounded-xl border border-accent/40 bg-accent/10 px-3.5 py-2 text-xs font-semibold text-accent">
          Đang chạy lô tự động…
        </div>
      )}
      {held && (
        <div className="rounded-xl border border-border bg-panel px-3.5 py-2 text-xs text-muted">
          {enabled ? 'Có lô Outlook đang chờ app rảnh' : 'Có lô Outlook đã tải về đang chờ — bật lại tự động để chạy'}
        </div>
      )}
      {paused && (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-warning/40 bg-warning/10 px-3.5 py-2 text-xs">
          <span className="font-semibold text-warning">Tự động đang tạm dừng vì có lô tay trên bảng</span>
          {/* Chỉ đổi cờ, không xoá bảng: kết quả lô tay vẫn còn để xem. */}
          <button
            type="button"
            onClick={() => setTableOrigin('released')}
            className="flex-shrink-0 rounded-lg border border-warning/60 px-3 py-1 font-medium text-warning transition-colors hover:bg-warning/20"
          >
            Xong, cho chạy tiếp
          </button>
        </div>
      )}
    </div>
  )
}
