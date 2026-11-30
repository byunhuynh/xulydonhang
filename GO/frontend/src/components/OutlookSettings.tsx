interface OutlookSettingsProps {
  entries: Record<string, string> | undefined
  onChange: (outlook: Record<string, string>) => void
}

// Hai khoá lưu dạng chuỗi trong settings.outlook: enabled ("true"/"false")
// và interval_minutes (số nguyên >= 1, mặc định 5).
export function OutlookSettings({ entries, onChange }: OutlookSettingsProps) {
  const cur = entries ?? {}
  const enabled = cur.enabled === 'true'
  const interval = cur.interval_minutes ?? '5'

  function patch(next: Record<string, string>) {
    onChange({ ...cur, ...next })
  }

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
