import { useCallback, useEffect, useState } from 'react'
import { ListOutlookAccounts } from '../../wailsjs/go/main/App'

interface OutlookSettingsProps {
  entries: Record<string, string> | undefined
  onChange: (outlook: Record<string, string>) => void
}

interface OutlookAccount {
  name: string
  email: string
}

// Giống Account.Key() bên Go: ưu tiên email vì tên hiển thị có thể trùng.
function accountKey(a: OutlookAccount): string {
  return (a.email || a.name).trim()
}

// Các khoá lưu dạng chuỗi trong settings.outlook: enabled ("true"/"false"),
// interval_minutes (số nguyên >= 1, mặc định 5) và account (email/tên tài
// khoản Outlook nhận đơn; rỗng chỉ chạy được khi Outlook có đúng 1 tài khoản).
export function OutlookSettings({ entries, onChange }: OutlookSettingsProps) {
  const cur = entries ?? {}
  const enabled = cur.enabled === 'true'
  const interval = cur.interval_minutes ?? '5'
  const account = (cur.account ?? '').trim()

  const [accounts, setAccounts] = useState<OutlookAccount[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState('')

  function patch(next: Record<string, string>) {
    onChange({ ...cur, ...next })
  }

  const loadAccounts = useCallback(async () => {
    setLoading(true)
    setLoadError('')
    try {
      setAccounts((await ListOutlookAccounts()) ?? [])
    } catch (err) {
      setLoadError(String(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadAccounts()
  }, [loadAccounts])

  // Tài khoản đã lưu mà Outlook không còn liệt kê vẫn phải hiện trong ô chọn,
  // nếu không ô sẽ nhảy sang lựa chọn khác và người dùng tưởng đã đổi.
  const known = accounts ?? []
  const savedMissing = account !== '' && !known.some((a) => accountKey(a).toLowerCase() === account.toLowerCase())

  return (
    <div className="flex flex-col gap-4 p-1">
      <label className="flex cursor-pointer items-center gap-2 font-sans text-xs font-semibold text-ink">
        <input
          type="checkbox"
          checked={enabled}
          onChange={(e) => patch({ enabled: e.target.checked ? 'true' : 'false' })}
          className="accent-accent"
        />
        Tự động nhận đơn Outlook
      </label>

      <div className="flex flex-col gap-1.5">
        <div className="flex items-center gap-2 font-sans text-xs text-ink">
          <span className="font-semibold">Tài khoản nhận đơn</span>
          <select
            value={account}
            onChange={(e) => patch({ account: e.target.value })}
            className="min-w-0 flex-1 rounded-lg border border-border bg-bg px-2 py-1 font-mono text-xs text-ink outline-none focus:border-accent"
          >
            <option value="">— Chưa chọn —</option>
            {known.map((a) => (
              <option key={accountKey(a)} value={accountKey(a)}>
                {a.email && a.name && a.name !== a.email ? `${a.name} <${a.email}>` : accountKey(a)}
              </option>
            ))}
            {savedMissing && <option value={account}>{account} (không thấy trong Outlook)</option>}
          </select>
          <button
            type="button"
            onClick={() => void loadAccounts()}
            disabled={loading}
            className="flex-shrink-0 rounded-lg border border-border px-2.5 py-1 font-medium text-ink transition-colors hover:border-accent hover:text-accent disabled:opacity-40"
          >
            {loading ? 'Đang đọc…' : 'Tải lại'}
          </button>
        </div>
        {loadError && <p className="font-mono text-[11px] text-danger">Không đọc được tài khoản Outlook: {loadError}</p>}
        <p className="font-sans text-[11px] text-muted">
          Chỉ Hộp thư đến của tài khoản này được quét. Outlook có từ 2 tài khoản trở lên mà chưa chọn thì tự động
          sẽ không chạy.
        </p>
      </div>

      <label className="flex items-center gap-2 font-sans text-xs text-ink">
        <span className="font-semibold">Quét mỗi (phút)</span>
        <input
          type="number"
          min={1}
          step={1}
          value={interval}
          onChange={(e) => patch({ interval_minutes: e.target.value })}
          // Rời ô thì ép về số nguyên >= 1 để không lưu giá trị rác.
          onBlur={() => {
            const n = Math.floor(Number(interval))
            patch({ interval_minutes: String(Number.isFinite(n) && n >= 1 ? n : 5) })
          }}
          className="w-20 rounded-lg border border-border bg-bg px-2 py-1 font-mono text-xs text-ink outline-none focus:border-accent"
        />
      </label>
      <p className="font-sans text-[11px] text-muted">
        Chỉ dùng Outlook bản cài trên máy. Mail chưa đọc trong Hộp thư đến sẽ được tải file đính kèm và xử lý tự động.
      </p>
    </div>
  )
}
