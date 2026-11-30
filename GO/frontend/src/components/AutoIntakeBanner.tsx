import { useAppStore } from '../store/appStore'

// Băng báo của tự động Outlook — chỉ hiện khi có việc cần người dùng thấy
// (đang chạy lô, lô đang chờ, tạm dừng vì lô tay). Công tắc và trạng thái
// thường trực nằm ở OutlookToggle trên header.
export function AutoIntakeBanner() {
  const intakeStatus = useAppStore((s) => s.intakeStatus)
  const tableOrigin = useAppStore((s) => s.tableOrigin)
  const autoRunning = useAppStore((s) => s.autoRunning)
  const setTableOrigin = useAppStore((s) => s.setTableOrigin)

  if (!intakeStatus) return null
  const enabled = intakeStatus.enabled
  const paused = enabled && tableOrigin === 'manual'
  // Lô đã tải về (mail đã đánh dấu đọc) mà tự động bị tắt thì lô nằm chờ
  // — vẫn phải hiện để người dùng biết bật lại.
  const held = intakeStatus.inFlight && !autoRunning

  if (!autoRunning && !held && !paused) return null

  return (
    <div className="flex flex-col gap-2">
      {autoRunning && (
        <div className="rounded-xl border border-accent/40 bg-accent/10 px-3.5 py-2 text-xs font-semibold text-accent">
          Đang chạy lô tự động Outlook…
        </div>
      )}
      {held && (
        <div className="rounded-xl border border-border bg-panel px-3.5 py-2 text-xs text-muted">
          {enabled ? 'Có lô Outlook đang chờ app rảnh' : 'Có lô Outlook đã tải về đang chờ — bật lại tự động để chạy'}
        </div>
      )}
      {paused && (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-warning/40 bg-warning/10 px-3.5 py-2 text-xs">
          <span className="font-semibold text-warning">Tự động Outlook đang tạm dừng vì có lô tay trên bảng</span>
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
