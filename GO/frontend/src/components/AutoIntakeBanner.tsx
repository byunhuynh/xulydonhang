import { useState } from 'react'
import { CheckOutlookNow } from '../../wailsjs/go/main/App'
import { useAppStore } from '../store/appStore'

// Băng trạng thái nhận đơn Outlook tự động. Ẩn hẳn khi tính năng tắt để
// không chiếm chỗ của người không dùng.
export function AutoIntakeBanner() {
  const intakeStatus = useAppStore((s) => s.intakeStatus)
  const tableOrigin = useAppStore((s) => s.tableOrigin)
  const autoRunning = useAppStore((s) => s.autoRunning)
  const setTableOrigin = useAppStore((s) => s.setTableOrigin)
  const appendLog = useAppStore((s) => s.appendLog)
  const [checking, setChecking] = useState(false)

  if (!intakeStatus?.enabled) return null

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

  const paused = tableOrigin === 'manual'
  const held = intakeStatus.inFlight && !autoRunning

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-3 rounded-xl border border-border bg-panel px-3.5 py-2 text-xs">
        <span
          className={`h-2 w-2 flex-shrink-0 rounded-full ${
            paused ? 'bg-warning' : 'bg-success shadow-[0_0_6px_theme(colors.success)]'
          }`}
        />
        <span className="font-semibold text-ink">Tự động Outlook: bật</span>
        {intakeStatus.lastCheck && (
          <span className="font-mono text-muted">Quét lúc {intakeStatus.lastCheck}</span>
        )}
        {intakeStatus.lastError && (
          <span className="min-w-0 flex-1 truncate font-mono text-danger" title={intakeStatus.lastError}>
            {intakeStatus.lastError}
          </span>
        )}
        <button
          type="button"
          onClick={checkNow}
          disabled={checking}
          className="ml-auto flex-shrink-0 rounded-lg border border-border px-3 py-1 font-medium text-ink transition-colors hover:border-accent hover:text-accent disabled:opacity-40"
        >
          Kiểm tra ngay
        </button>
      </div>
      {autoRunning && (
        <div className="rounded-xl border border-accent/40 bg-accent/10 px-3.5 py-2 text-xs font-semibold text-accent">
          Đang chạy lô tự động…
        </div>
      )}
      {held && (
        <div className="rounded-xl border border-border bg-panel px-3.5 py-2 text-xs text-muted">
          Có lô Outlook đang chờ app rảnh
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
