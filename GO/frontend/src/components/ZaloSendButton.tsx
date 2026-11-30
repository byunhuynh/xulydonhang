import { FaPaperPlane, FaSpinner } from 'react-icons/fa6'
import { useAppStore } from '../store/appStore'
import { SendZaloMessages } from '../../wailsjs/go/main/App'
import { buildZaloJobs } from '../lib/zaloJobs'

// Nút gửi Zalo nằm RIÊNG trong thanh "Đã chọn N đơn" của bảng kết quả.
// Trước đây nó thế chỗ nút XỬ LÝ ĐƠN HÀNG ngay khi có đơn được tick:
// cùng vị trí, cùng cỡ, nên bấm theo thói quen để xử lý lô mới là gửi
// tin thật vào nhóm Zalo của khách.
export function ZaloSendButton() {
  const rows = useAppStore((s) => s.rows)
  const selectedPOs = useAppStore((s) => s.selectedPOs)
  const resolvedChoice = useAppStore((s) => s.resolvedChoice)
  const receivedAt = useAppStore((s) => s.receivedAt)
  const jitPeriodState = useAppStore((s) => s.jitPeriodState)
  const appendLog = useAppStore((s) => s.appendLog)
  // Chặn bấm lần hai khi lượt trước chưa trả về: mỗi lần bấm là một lượt
  // gửi thật, bấm đúp là khách nhận hai tin. Ở store vì chuỗi tự động
  // Outlook cũng bật cờ này lúc gửi, và cần đọc nó để biết UI có rảnh.
  const sending = useAppStore((s) => s.zaloSending)
  const setSending = useAppStore((s) => s.setZaloSending)
  // Chuỗi tự động đang đọc/ghi bảng: gửi tay lúc này dễ gửi trùng nhóm mà
  // chuỗi cũng đang gửi.
  const autoRunning = useAppStore((s) => s.autoRunning)

  async function handleSendZalo() {
    // Dựng job ở lib/zaloJobs.ts để chuỗi tự động nhận Outlook dùng chung.
    const jobs = buildZaloJobs(rows, [...selectedPOs], {
      resolvedChoice,
      receivedAt,
      jitPeriodBySource: jitPeriodState.periodBySource,
    })
    appendLog(`📨 Bắt đầu gửi ${jobs.length} tin Zalo...`)
    setSending(true)
    try {
      await SendZaloMessages(jobs)
    } catch (err) {
      appendLog(`❌ Lỗi gửi Zalo: ${String(err)}`)
    } finally {
      setSending(false)
    }
  }

  return (
    <button
      type="button"
      onClick={handleSendZalo}
      disabled={sending || selectedPOs.size === 0 || autoRunning}
      title={autoRunning ? 'Đang chạy lô tự động từ Outlook' : undefined}
      className="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-sans text-xs font-bold text-white transition-[filter] hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:brightness-100"
      style={{ backgroundColor: '#0068FF' }}
    >
      {sending ? <FaSpinner size={11} className="animate-spin" /> : <FaPaperPlane size={11} />}
      {sending ? 'Đang gửi Zalo...' : `Gửi ${selectedPOs.size} tin Zalo`}
    </button>
  )
}
