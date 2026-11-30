import { ProcessFiles } from '../../wailsjs/go/main/App'
import { useAppStore } from '../store/appStore'
import type { TMDTDateRange } from './tmdtDateRange'

// startProcessing là MỘT đường bắt đầu lô cho cả nút tay (ControlPanel) lẫn
// chuỗi tự động Outlook, để hai bên reset bảng và ghi log y hệt nhau.
// Trả về khi Go đã NHẬN lô (ProcessFiles chạy nền); kết thúc thật là
// sự kiện process:done.
export async function startProcessing(
  files: string[],
  ranges: Record<string, TMDTDateRange>,
  origin: 'manual' | 'auto',
): Promise<void> {
  const s = useAppStore.getState()
  if (origin === 'manual' && s.autoRunning) {
    // Lối vào tay còn sót (vd. modal khoảng ngày TMĐT mở từ trước khi lô tự
    // động bắt đầu): resetRows lúc này xoá bảng mà chuỗi tự động đang đọc.
    s.appendLog('⚠️ Đang chạy lô tự động từ Outlook — đợi xong rồi bấm xử lý lại.')
    return
  }
  s.resetRows()
  if (origin === 'auto') {
    // ResultTable tự dọn các thứ này khi bảng rỗng, nhưng chỉ khi nó đang
    // được mount (tab Xử lý). Lô tự động có thể chạy lúc đang ở tab khác:
    // mốc giờ theo chỉ số dòng của lô trước mà còn sót sẽ lọt vào tin Zalo.
    s.clearReceivedAt()
    s.clearResolvedChoice()
    s.clearSelection()
  }
  s.setTableOrigin(origin)
  s.setProcessing(true)
  s.appendLog('🚀 Bắt đầu xử lý...')
  try {
    await ProcessFiles(files, ranges)
  } catch (err) {
    s.appendLog(`❌ Lỗi xử lý: ${String(err)}`)
    s.setProcessing(false)
  }
}
