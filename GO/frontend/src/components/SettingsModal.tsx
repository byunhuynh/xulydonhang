// GO/frontend/src/components/SettingsModal.tsx
import { useEffect, useRef, useState } from 'react'
import { FaXmark } from 'react-icons/fa6'
import { CheckOutlookNow, GetAppSettings, SaveAppSettings } from '../../wailsjs/go/main/App'
import { useAppStore } from '../store/appStore'
import type { AppSettings } from '../types'
import { KeyValueEditor } from './KeyValueEditor'
import { MisaRoutingEditor } from './MisaRoutingEditor'
import { WarehouseEditor } from './WarehouseEditor'
import { OutlookSettings } from './OutlookSettings'
import { useModalEntrance } from '../lib/useModalEntrance'
import type { SettingsTab } from '../lib/settingsTabs'

interface SettingsModalProps {
  onClose: () => void
  // Tab mở sẵn khi popup bật lên. Nút bánh răng vẫn mở tab 'gid' như
  // trước; bản xem trước tin Zalo mở thẳng tab 'zalo' để người dùng gán
  // nhóm còn thiếu ngay tại chỗ thay vì phải tự đi tìm.
  initialTab: SettingsTab
}

export function SettingsModal({ onClose, initialTab }: SettingsModalProps) {
  const [tab, setTab] = useState<SettingsTab>(initialTab)
  const [settings, setSettings] = useState<AppSettings | null>(null)
  const [saved, setSaved] = useState(false)
  const [dupState, setDupState] = useState({ gid: false, zalo: false, reminder: false, haravan: false, misa: false })
  const appendLog = useAppStore((s) => s.appendLog)
  const backdropRef = useRef<HTMLDivElement>(null)
  const cardRef = useRef<HTMLDivElement>(null)
  useModalEntrance(backdropRef, cardRef, [!!settings])

  useEffect(() => {
    GetAppSettings()
      .then((s) => setSettings(s))
      .catch((err) => appendLog(`❌ Lỗi tải cấu hình: ${String(err)}`))
  }, [appendLog])

  if (!settings) {
    return (
      <div ref={backdropRef} className="fixed inset-0 z-[70] flex items-center justify-center bg-black/60" onClick={onClose}>
        <div ref={cardRef} className="rounded-xl border border-border bg-panel p-6 text-sm text-muted">
          Đang tải...
        </div>
      </div>
    )
  }

  const hasDuplicates = dupState.gid || dupState.zalo || dupState.reminder || dupState.haravan || dupState.misa

  async function handleSave() {
    if (!settings) return
    try {
      await SaveAppSettings(settings)
      setSaved(true)
      // Quét ngay để băng trạng thái phản ánh cài đặt mới; lỗi quét không
      // làm hỏng việc lưu.
      CheckOutlookNow().catch((err) => appendLog(`❌ Lỗi kiểm tra Outlook: ${String(err)}`))
    } catch (err) {
      appendLog(`❌ Lỗi lưu cấu hình: ${String(err)}`)
    }
  }

  const tabs: { key: SettingsTab; label: string }[] = [
    { key: 'gid', label: 'Google Sheets (GID)' },
    { key: 'zalo', label: 'Zalo' },
    { key: 'reminder', label: 'Nhắc nhở' },
    { key: 'haravan', label: 'Haravan (TMĐT)' },
    { key: 'misa', label: 'MISA' },
    { key: 'misaRouting', label: 'MISA – Nhánh' },
    { key: 'warehouse', label: 'Kho' },
    { key: 'outlook', label: 'Outlook' },
  ]

  return (
    <div ref={backdropRef} className="fixed inset-0 z-[70] flex items-center justify-center bg-black/60" onClick={onClose}>
      <div
        ref={cardRef}
        className="flex max-h-[80vh] w-[min(760px,calc(100vw-32px))] flex-col rounded-xl border border-border bg-panel p-4"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-3 flex items-center justify-between">
          <h2 className="font-sans text-sm font-bold text-ink">Cấu hình app</h2>
          <button type="button" onClick={onClose} className="text-muted hover:text-ink">
            <FaXmark size={16} />
          </button>
        </div>
        {/* flex-wrap: font thật của WebView rộng hơn dự tính nên 8 tab không
            vừa một hàng — cho xuống dòng thay vì tràn ra ngoài khung. */}
        <div className="mb-3 flex flex-wrap gap-x-0.5 border-b border-border">
          {tabs.map((t) => (
            <button
              key={t.key}
              type="button"
              onClick={() => setTab(t.key)}
              className={`whitespace-nowrap px-2.5 py-2 font-sans text-xs font-semibold transition-colors ${
                tab === t.key ? 'border-b-2 border-accent text-accent' : 'text-muted hover:text-ink'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
        <div className="flex-1 overflow-y-auto">
          {tab === 'gid' && (
            <KeyValueEditor
              entries={settings.gid}
              onChange={(gid) => setSettings({ ...settings, gid })}
              onDuplicateChange={(hasDup) => setDupState((d) => ({ ...d, gid: hasDup }))}
              keyLabel="Hệ thống"
              valueLabel="Gid"
              valueType="number"
            />
          )}
          {tab === 'zalo' && (
            <KeyValueEditor
              entries={settings.zalo}
              onChange={(zalo) => setSettings({ ...settings, zalo })}
              onDuplicateChange={(hasDup) => setDupState((d) => ({ ...d, zalo: hasDup }))}
              keyLabel="Nhóm"
              valueLabel="Tên hiển thị"
              valueType="text"
            />
          )}
          {tab === 'reminder' && (
            <KeyValueEditor
              entries={settings.reminder}
              onChange={(reminder) => setSettings({ ...settings, reminder })}
              onDuplicateChange={(hasDup) => setDupState((d) => ({ ...d, reminder: hasDup }))}
              keyLabel="Nhóm"
              valueLabel="Bật"
              valueType="toggle"
            />
          )}
          {tab === 'haravan' && (
            <KeyValueEditor
              entries={settings.haravan}
              onChange={(haravan) => setSettings({ ...settings, haravan })}
              onDuplicateChange={(hasDup) => setDupState((d) => ({ ...d, haravan: hasDup }))}
              keyLabel="Khoá"
              valueLabel="Giá trị"
              valueType="text"
              // Chỉ access_token là bí mật; exclude_shops vẫn hiện bình
              // thường để người dùng đọc lại danh sách shop đang bỏ qua.
              secretKeys={['access_token']}
            />
          )}
          {tab === 'misa' && (
            <KeyValueEditor
              entries={settings.misa}
              onChange={(misa) => setSettings({ ...settings, misa })}
              onDuplicateChange={(hasDup) => setDupState((d) => ({ ...d, misa: hasDup }))}
              keyLabel="Khoá"
              valueLabel="Giá trị"
              valueType="text"
              // sid_url mang secret trên query string — ai có nó lấy được
              // phiên MISA. Tên bộ dữ liệu thì hiện bình thường để đọc lại
              // được mình đang đẩy vào sổ nào.
              secretKeys={['sid_url']}
            />
          )}
          {tab === 'misaRouting' && (
            <MisaRoutingEditor
              entries={settings.misa_routing}
              onChange={(misa_routing) => setSettings({ ...settings, misa_routing })}
            />
          )}
          {tab === 'warehouse' && (
            <WarehouseEditor
              entries={settings.warehouse}
              onChange={(warehouse) => setSettings({ ...settings, warehouse })}
            />
          )}
          {tab === 'outlook' && (
            <OutlookSettings
              entries={settings.outlook}
              onChange={(outlook) => setSettings({ ...settings, outlook })}
            />
          )}
        </div>
        <div className="mt-3 flex items-center justify-between border-t border-border pt-3">
          {saved ? (
            <span className="font-sans text-xs text-success">Đã lưu và áp dụng ngay.</span>
          ) : (
            <span />
          )}
          <button
            type="button"
            onClick={handleSave}
            disabled={hasDuplicates}
            className="rounded-lg bg-accent px-4 py-2 font-sans text-xs font-bold text-[#0a1620] transition-opacity disabled:cursor-not-allowed disabled:opacity-40"
          >
            Lưu
          </button>
        </div>
      </div>
    </div>
  )
}
