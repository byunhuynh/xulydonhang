# Outlook Auto-Intake Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** App tự lấy file đính kèm của mail chưa đọc trong Outlook (bản cài máy), chạy xử lý đơn, gửi Zalo mọi đơn, push MISA đơn ✅, chép file có vấn đề vào `đơn hàng/chờ xử lý/`.

**Architecture:** Go (package mới `internal/outlookintake` + `GO/app_outlook.go`) đọc Outlook qua COM, lưu file, giữ sổ lô, chép file chờ xử lý, và phát sự kiện `intake:batch`. Frontend (`hooks/useAutoIntake.ts`) điều phối chuỗi xử lý → Zalo → MISA bằng **chính các hàm** nút tay đang dùng (tách ra hàm thuần dùng chung), rồi gọi `FinishIntakeBatch` để Go chép file chờ xử lý và đóng lô.

**Tech Stack:** Go 1.26 + Wails v2, `github.com/go-ole/go-ole` (đã có, gián tiếp → trực tiếp), React + zustand, test frontend bằng `node --test`.

**Spec:** `docs/superpowers/specs/2026-11-30-outlook-auto-intake-design.md`

## Global Constraints

- Chỉ Outlook bản cài máy (COM). Hộp thư: `Session.GetDefaultFolder(6)`, lọc `[UnRead] = True`.
- Đuôi hợp lệ = `fileset.FilterValid` (pdf/xlsx/txt/docx/doc).
- File tải về: `đơn hàng/Outlook/YYYY-MM-DD/HHmmss_<tên gốc>` — không bao giờ ở gốc `đơn hàng/`.
- Thư mục chờ: `đơn hàng/chờ xử lý/`, file lý do `_lý do.txt`, dòng = `YYYY-MM-DD HH:mm:ss\t<tên file>\t<PO>\t<lý do>`.
- Mail đánh dấu đã đọc **ngay sau khi lưu xong file của chính mail đó**; lưu hỏng thì không đánh dấu.
- Sổ lô `outlook-intake.json` ở thư mục gốc repo (cùng chỗ `settings.bhconfig`, dùng `resolveRepoDir`); thêm vào `.gitignore`.
- Cài đặt: `Settings.Outlook map[string]string`, khoá `enabled` (`"true"`/khác), `interval_minutes` (mặc định 5, tối thiểu 1). Mặc định **tắt**.
- MISA: `PushMisa(jobs, false)` — **không bao giờ force**. Chỉ đẩy nhóm mà mọi dòng `statusKind === 'done'`.
- Zalo: gửi **mọi** nhóm đơn; giá cơ sở dùng `resolvedChoice` rỗng.
- File TMĐT không chạy tự động → thẳng `chờ xử lý`.
- Bảng đang giữ kết quả lô tay → tự động tạm dừng tới khi user bấm "Xong, cho chạy tiếp".
- Chuỗi chữ hiển thị/lý do (giữ nguyên văn):
  - `sai giá / thiếu mã / hụt tổng PO`, `lỗi xử lý`, `không ra nhánh MISA`, `thiếu dòng sổ đặt hàng`, `MISA từ chối / lỗi`, `chưa gửi Zalo`, `file TMĐT cần chọn khoảng ngày`, `app tắt giữa chừng — chưa rõ đã gửi Zalo/MISA chưa`
  - Băng tạm dừng: `Tự động đang tạm dừng vì có lô tay trên bảng`; nút: `Xong, cho chạy tiếp`; nút `Kiểm tra ngay`; nút `Mở chờ xử lý`.
- Repo dùng chung với các phiên agent khác: stage bằng đường dẫn tường minh, kiểm `git diff --cached --name-only` trước mỗi commit. Không dùng `git apply`.

## Review Focus

1. **Outlook không chạy / bị đóng giữa chừng / hộp thoại bảo mật chặn** → tick ghi `LastError`, không panic, không có lô, mail vẫn chưa đọc. (Task 5: `TestIntakeTick_MailboxErrorSetsLastError`.)
2. **Hai mail cùng giây có đính kèm trùng tên** → hai file khác nhau, không ghi đè. (Task 3: `TestCollect_SameNameSameSecondDoesNotOverwrite`.)
3. **MISA chưa cấu hình / hết phiên** → `misa:done` về mà không có `misa:orders` cho đơn đã gửi đi → mọi nhóm ✅ vào chờ với lý do MISA. (Task 7: `classifyBatch: pushed group without status is misa failure`.)
4. **Zalo hết phiên, không ai quét QR** → `zalo:done` về mà không có `zalo:sent` → mọi nhóm thêm lý do `chưa gửi Zalo`. (Task 7: `classifyBatch: missing zalo result counts as not sent`.)
5. **User bấm "Xử lý đơn hàng" trong lúc chuỗi tự động đang ở giữa (sau xử lý, trước Zalo/MISA)** → `resetRows` sẽ xoá bảng mà chuỗi đang đọc. Nút xử lý tay và nút Push MISA phải khoá khi `autoRunning`. (Task 8, bước khoá nút + kiểm tay ở Task 10.)

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `GO/internal/outlookintake/mailbox.go` | Kiểu `Mail`, `Attachment`, interface `Mailbox` |
| `GO/internal/outlookintake/collect.go` | `Collect`: lưu đính kèm, đánh dấu đã đọc, dựng `Batch` |
| `GO/internal/outlookintake/ledger.go` | Sổ lô JSON |
| `GO/internal/outlookintake/pending.go` | Chép file + ghi `_lý do.txt` |
| `GO/internal/outlookintake/outlook_windows.go` | `Mailbox` thật qua COM (build tag windows) |
| `GO/cmd/outlook-probe/main.go` | Công cụ CHỈ ĐỌC liệt kê mail chưa đọc, để thử trên máy thật |
| `GO/app_outlook.go` | Lịch chạy, điều kiện chạy, các method bind cho frontend, khôi phục lô kẹt |
| `GO/internal/appsettings/store.go` | Thêm `Outlook` |
| `GO/frontend/src/lib/zaloJobs.ts` | Dựng job Zalo (tách từ `ZaloSendButton`) |
| `GO/frontend/src/lib/autoIntake.ts` | Lọc nhóm MISA sạch, phân loại file chờ xử lý |
| `GO/frontend/src/lib/startProcessing.ts` | Bắt đầu lô (tách từ `ControlPanel.startBatch`) |
| `GO/frontend/src/hooks/useAutoIntake.ts` | Điều phối chuỗi + báo `SetIntakeReady` |
| `GO/frontend/src/components/AutoIntakeBanner.tsx` | Trạng thái, băng tạm dừng, nút |
| `GO/frontend/src/components/OutlookSettings.tsx` | Tab Cài đặt Outlook |

---

### Task 1: Chép file chờ xử lý (`pending.go`)

**Files:**
- Create: `GO/internal/outlookintake/pending.go`
- Test: `GO/internal/outlookintake/pending_test.go`

**Interfaces:**
- Produces:
  ```go
  const PendingDirName = "chờ xử lý"
  const ReasonFileName = "_lý do.txt"
  type PendingItem struct {
      File   string `json:"file"`   // đường dẫn tuyệt đối file gốc
      PO     string `json:"po"`
      Reason string `json:"reason"`
  }
  func CopyToPending(orderDir string, items []PendingItem, now time.Time) ([]string, error)
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestCopyToPending_CopiesOnceAndAppendsReasons(t *testing.T) {
    dir := t.TempDir(); src := writeFile(t, dir, "a.pdf", "x")
    now := time.Date(2026, 11, 30, 14, 5, 9, 0, time.Local)
    got, err := CopyToPending(dir, []PendingItem{
        {File: src, PO: "PO1", Reason: "sai giá / thiếu mã / hụt tổng PO"},
        {File: src, PO: "PO1", Reason: "chưa gửi Zalo"},
    }, now)
    // err == nil; len(got) == 1; got[0] == filepath.Join(dir, "chờ xử lý", "a.pdf"); nội dung == "x"
    // _lý do.txt == "2026-11-30 14:05:09\ta.pdf\tPO1\tsai giá / thiếu mã / hụt tổng PO\n" +
    //               "2026-11-30 14:05:09\ta.pdf\tPO1\tchưa gửi Zalo\n"
}
func TestCopyToPending_NameCollisionGetsTimeSuffix(t *testing.T)   // đã có "chờ xử lý/a.pdf" → bản mới "a_140509.pdf", dòng lý do ghi tên mới
func TestCopyToPending_AppendsToExistingReasonFile(t *testing.T)   // dòng cũ còn nguyên, dòng mới nối sau
func TestCopyToPending_MissingSourceReturnsError(t *testing.T)     // vẫn chép các file còn lại, trả lỗi gộp
```

- [ ] **Step 2:** `cd GO && go test ./internal/outlookintake/ -run CopyToPending` → FAIL (chưa định nghĩa).
- [ ] **Step 3:** Cài `CopyToPending`. Tạo thư mục nếu thiếu; chép theo nội dung (không di chuyển); mỗi `File` chép một lần; dùng `errors.Join` cho lỗi từng file.
- [ ] **Step 4:** Chạy lại → PASS.
- [ ] **Step 5:** Commit `feat(outlookintake): copy problem files into chờ xử lý with reasons`.

---

### Task 2: Sổ lô (`ledger.go`)

**Files:**
- Create: `GO/internal/outlookintake/ledger.go`
- Test: `GO/internal/outlookintake/ledger_test.go`

**Interfaces:**
- Produces:
  ```go
  const (StateSaved = "saved"; StateRunning = "running"; StateDone = "done")
  type Batch struct {
      ID      string    `json:"id"`      // now.Format("20060102-150405")
      Created time.Time `json:"created"`
      State   string    `json:"state"`
      MailIDs []string  `json:"mailIds"` // EntryID
      Files   []string  `json:"files"`   // đường dẫn tuyệt đối
  }
  type Ledger struct { /* path, mu, batches */ }
  func OpenLedger(path string) (*Ledger, error) // file chưa có → sổ rỗng, không lỗi
  func (l *Ledger) Add(b Batch) error           // ghi đĩa ngay; bỏ lô done cũ hơn 30 ngày
  func (l *Ledger) SetState(id, state string) error // id lạ → lỗi
  func (l *Ledger) Stuck() []Batch              // State != done
  ```

- [ ] **Step 1: Write the failing tests** — `TestLedger_RoundTripAcrossReopen` (Add, SetState running, mở lại → Stuck trả đúng lô với State running), `TestLedger_DoneIsNotStuck`, `TestLedger_PrunesOldDone` (lô done `Created` 31 ngày trước biến mất sau Add mới; lô saved cũ vẫn còn), `TestLedger_UnknownIDErrors`, `TestLedger_MissingFileIsEmpty`.
- [ ] **Step 2:** Chạy → FAIL.
- [ ] **Step 3:** Cài. Ghi bằng file tạm + `os.Rename` để không để lại JSON dở khi sập.
- [ ] **Step 4:** Chạy → PASS.
- [ ] **Step 5:** Commit `feat(outlookintake): batch ledger`.

---

### Task 3: Thu mail (`mailbox.go` + `collect.go`)

**Files:**
- Create: `GO/internal/outlookintake/mailbox.go`, `GO/internal/outlookintake/collect.go`
- Test: `GO/internal/outlookintake/collect_test.go` (kèm `fakeMailbox`)

**Interfaces:**
- Produces:
  ```go
  type Attachment struct { Index int; FileName string } // Index theo Outlook (1-based)
  type Mail struct { EntryID, Subject, Sender string; Received time.Time; Attachments []Attachment }
  type Mailbox interface {
      ListUnread() ([]Mail, error)
      SaveAttachment(entryID string, index int, dst string) error
      MarkRead(entryID string) error
  }
  type CollectResult struct {
      Batch        Batch    // Files rỗng = không có gì để chạy; State = StateSaved
      NoAttachment []Mail   // đã đánh dấu đọc, chỉ để ghi log
      Errors       []string // mỗi mail lỗi một dòng, mail đó KHÔNG đánh dấu đọc
  }
  func Collect(mb Mailbox, orderDir string, now time.Time, valid func(name string) bool) (CollectResult, error)
  ```
  `error` chỉ khi `ListUnread` lỗi. `valid` ở app là `func(n string) bool { return len(fileset.FilterValid([]string{n})) == 1 }`.

- [ ] **Step 1: Write the failing tests**

```go
func TestCollect_SavesValidAttachmentsAndMarksRead(t *testing.T)
// mail M1 có "PO 123.pdf" (1) + "logo.png" (2); now = 2026-11-30 09:07:03
// → file tồn tại tại orderDir/Outlook/2026-11-30/090703_PO 123.pdf; logo.png không lưu
// → fake.markedRead == ["M1"]; Batch.Files == [path đó]; Batch.MailIDs == ["M1"]; Batch.ID == "20261130-090703"
func TestCollect_SameNameSameSecondDoesNotOverwrite(t *testing.T)
// M1 và M2 đều có "don.pdf" nội dung khác → hai đường dẫn khác nhau ("090703_don.pdf", "090703_don_2.pdf"), cả hai nội dung còn nguyên
func TestCollect_SaveFailureLeavesMailUnreadAndRemovesPartialFiles(t *testing.T)
// M1 có 2 file, file 2 lưu lỗi → file 1 đã xoá, M1 không trong markedRead, không trong Batch.Files, Errors có 1 dòng chứa Subject
func TestCollect_MarkReadFailureDropsFilesFromBatch(t *testing.T)
// lưu OK nhưng MarkRead lỗi → file của M1 bị xoá, không vào Batch (tránh lần sau chạy lại → Zalo trùng), Errors có dòng
func TestCollect_NoValidAttachmentIsMarkedReadAndReported(t *testing.T)
// M1 chỉ có ảnh → markedRead == ["M1"], NoAttachment == [M1], Batch.Files rỗng
func TestCollect_ListErrorReturnsError(t *testing.T)
```

- [ ] **Step 2:** `go test ./internal/outlookintake/ -run Collect` → FAIL.
- [ ] **Step 3:** Cài `Collect`. Tên lưu = `now.Format("150405") + "_" + tên gốc` (tên gốc qua `filepath.Base`, thay ký tự cấm Windows `<>:"/\|?*` bằng `_`); trùng → chèn `_2`, `_3`… trước đuôi.
- [ ] **Step 4:** Chạy → PASS.
- [ ] **Step 5:** Commit `feat(outlookintake): collect unread mail attachments`.

---

### Task 4: Outlook thật qua COM + công cụ thử

**Files:**
- Create: `GO/internal/outlookintake/outlook_windows.go`, `GO/cmd/outlook-probe/main.go`
- Modify: `GO/go.mod` (go-ole thành trực tiếp: `go mod tidy`)

**Interfaces:**
- Consumes: `Mailbox`, `Mail`, `Attachment` (Task 3)
- Produces:
  ```go
  //go:build windows
  type COMMailbox struct { /* calls chan func() */ }
  func OpenOutlook() (*COMMailbox, error) // GetActiveObject("Outlook.Application"), không có → CreateObject
  func (m *COMMailbox) Close() error       // dừng goroutine COM, CoUninitialize
  // + 3 method của Mailbox
  ```

- [ ] **Step 1:** Cài `COMMailbox`: một goroutine `runtime.LockOSThread()` + `ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)` sống suốt đời đối tượng; mọi method gửi closure qua channel và chờ kết quả. `ListUnread`: `GetNamespace("MAPI").GetDefaultFolder(6).Items.Restrict("[UnRead] = True")`, chỉ lấy item có `Class == 43` (olMail); đọc `EntryID`, `Subject`, `SenderEmailAddress`, `ReceivedTime`, `Attachments(i).FileName`. `SaveAttachment`: `Namespace.GetItemFromID(id).Attachments(i).SaveAsFile(dst)`. `MarkRead`: `UnRead = false` rồi `Save()`. Giải phóng mọi `IDispatch` (`Release`).
- [ ] **Step 2:** `GO/cmd/outlook-probe/main.go`: mở Outlook, in mỗi mail chưa đọc một dòng `Received | Sender | Subject | tên các đính kèm`; **không** gọi `SaveAttachment`/`MarkRead`.
- [ ] **Step 3:** `cd GO && go build ./... && go vet ./internal/outlookintake/ ./cmd/outlook-probe/` → không lỗi.
- [ ] **Step 4:** Chạy `go run ./cmd/outlook-probe` trên máy user (Outlook đang mở). Kỳ vọng: liệt kê đúng các mail chưa đọc đang thấy trong Outlook; nếu Outlook bật hộp thoại bảo mật thì ghi lại và báo user (rủi ro ghi trong spec). Không có Outlook trên máy chạy task → ghi rõ "chưa thử thật" trong báo cáo task, không được coi là đạt.
- [ ] **Step 5:** Commit `feat(outlookintake): Outlook COM mailbox and read-only probe`.

---

### Task 5: Go — cài đặt, lịch chạy, method bind (`app_outlook.go`)

**Files:**
- Create: `GO/app_outlook.go`, `GO/app_outlook_test.go`
- Modify: `GO/internal/appsettings/store.go` (thêm `Outlook map[string]string \`json:"outlook"\``, khởi tạo map rỗng như các nhóm khác), `GO/app.go` (field mới trên `App`, khởi tạo trong `NewApp`, gọi `a.startIntake(ctx)` trong `startup`, dừng trong `shutdown`), `.gitignore` (thêm `outlook-intake.json`)

**Interfaces:**
- Consumes: `Collect`, `OpenLedger`/`Ledger`, `CopyToPending`, `PendingItem`, `OpenOutlook` (Task 1–4)
- Produces (bind cho frontend; sự kiện):
  ```go
  type IntakeStatus struct {
      Enabled         bool   `json:"enabled"`
      IntervalMinutes int    `json:"intervalMinutes"`
      LastCheck       string `json:"lastCheck"` // "15:04:05", rỗng = chưa quét
      LastError       string `json:"lastError"`
      InFlight        bool   `json:"inFlight"`
  }
  type IntakeBatch struct { ID string `json:"id"`; Files []string `json:"files"` }

  func (a *App) OutlookIntakeStatus() IntakeStatus
  func (a *App) CheckOutlookNow()                       // đánh thức vòng lặp (không chặn)
  func (a *App) SetIntakeReady(ready bool)
  func (a *App) FinishIntakeBatch(batchID string, items []outlookintake.PendingItem) error
  func (a *App) ListPendingFiles() ([]string, error)    // fileset.ListFiles(orderDir/"chờ xử lý"), tự tạo thư mục

  func (a *App) intakeTick()                            // lõi, test gọi thẳng
  // Field mới: mailboxOpener func() (outlookintake.Mailbox, func(), error); intakeLedger *outlookintake.Ledger;
  //            intakeReady, intakeInFlight atomic.Bool; intakeNow func() time.Time; intakeWake chan struct{}
  // Sự kiện: "intake:batch" (IntakeBatch), "intake:status" (IntakeStatus), "intake:log" (string)
  ```

- [ ] **Step 1: Write the failing tests** (dùng `fakeEmitter` có sẵn ở `app_test.go`, fake mailbox, `t.TempDir()` làm orderDir + đường dẫn sổ)

```go
func TestIntakeTick_DisabledDoesNothing(t *testing.T)            // enabled="" → opener không được gọi
func TestIntakeTick_SkipsWhenNotReadyOrBusy(t *testing.T)        // bảng con: !intakeReady, intakeInFlight, processing, pushing, sending → opener không được gọi
func TestIntakeTick_EmitsBatchAndMarksRunning(t *testing.T)      // 1 mail 1 pdf → emit "intake:batch" với đúng Files; ledger lô State running; intakeInFlight true
func TestIntakeTick_EmptyCollectEmitsNoBatch(t *testing.T)       // không mail → không "intake:batch", không ghi sổ, InFlight false, LastCheck có giá trị
func TestIntakeTick_MailboxErrorSetsLastError(t *testing.T)      // opener lỗi hoặc ListUnread lỗi → LastError chứa lỗi, không panic, không batch
func TestIntakeTick_LogsNoAttachmentAndErrors(t *testing.T)      // mỗi NoAttachment/Errors → một "intake:log"
func TestFinishIntakeBatch_CopiesPendingAndMarksDone(t *testing.T) // file vào chờ xử lý, ledger done, InFlight false
func TestStartupRecoversStuckBatches(t *testing.T)               // sổ có lô running → recoverStuckIntake() chép mọi Files với lý do "app tắt giữa chừng — chưa rõ đã gửi Zalo/MISA chưa", lô thành done
func TestIntakeInterval_DefaultsAndMinimum(t *testing.T)         // "" → 5, "0" → 1, "abc" → 5, "10" → 10
```

- [ ] **Step 2:** `cd GO && go test . -run 'Intake|StartupRecovers'` → FAIL.
- [ ] **Step 3:** Cài. Vòng lặp `startIntake`: `select` giữa `time.After(interval)` (đọc lại cài đặt mỗi vòng) / `intakeWake` / `ctx.Done()`. `intakeTick` chạy khi đủ: enabled ∧ ready ∧ ¬inFlight ∧ ¬processing ∧ ¬pushing ∧ ¬sending; mở mailbox qua `mailboxOpener` mỗi tick và đóng sau tick (Outlook có thể bị tắt giữa các tick). Có file → `Ledger.Add` (saved) → `SetState(running)` → `intakeInFlight=true` → emit `intake:batch`. Mọi thay đổi trạng thái emit `intake:status`. `recoverStuckIntake()` gọi trong `startup` trước khi chạy vòng lặp. Mailbox thật: `mailboxOpener` gói `OpenOutlook`/`Close`.
- [ ] **Step 4:** `go test ./...` (cả repo Go) → PASS, trừ 5 test JIT air-waybill vốn đỏ do thiếu PDF mẫu (nhiễu nền đã biết, không phải regression).
- [ ] **Step 5:** `cd GO && wails generate module` để cập nhật `frontend/wailsjs` bindings. Commit `feat(app): Outlook intake scheduler and bindings`.

---

### Task 6: Frontend — tách dựng job Zalo (`zaloJobs.ts`)

**Files:**
- Create: `GO/frontend/src/lib/zaloJobs.ts`, `GO/frontend/src/lib/zaloJobs.test.ts`
- Modify: `GO/frontend/src/components/ZaloSendButton.tsx` (thân `handleSendZalo` gọi `buildZaloJobs`; cờ `sending` chuyển sang store `zaloSending` — Task 8 thêm field, nên ở task này giữ state cục bộ), `GO/frontend/package.json` (thêm file test vào script `test`)

**Interfaces:**
- Produces:
  ```ts
  export interface ZaloJobInput { po: string; system: string; customerCode: string; message: string; displayLabel: string }
  export interface ZaloJobContext {
    resolvedChoice: Record<string, PriceBasis>
    receivedAt: Record<number, string>
    jitPeriodBySource: Record<string, string>
  }
  export function buildZaloJobs(rows: OrderRow[], keys: string[], ctx: ZaloJobContext): ZaloJobInput[]
  ```
  Logic = nguyên văn `handleSendZalo` hiện tại (TMĐT → `buildZaloMessageForTMDTShop`; JIT → `buildZaloMessageForJITFile` với `ctx.jitPeriodBySource[key] ?? groupRows[0].jitPeriod ?? ''`; còn lại → `buildZaloMessageForPO(..., buildPriceBasisForPO(rows, indices, ctx.resolvedChoice))`; `processedAt = ctx.receivedAt[indices[0]] ?? ''`).

- [ ] **Step 1: Write the failing tests** — `buildZaloJobs: PO group message equals buildZaloMessageForPO` (so sánh nguyên chuỗi), `buildZaloJobs: JIT job uses fileName as displayLabel and sourceId as po`, `buildZaloJobs: TMĐT job uses shop as displayLabel`, `buildZaloJobs: customerCode comes from first row of group`.
- [ ] **Step 2:** `cd GO/frontend && npm test` → FAIL ở file mới.
- [ ] **Step 3:** Cài + cho `ZaloSendButton` gọi lại.
- [ ] **Step 4:** `npm test` và `npx tsc --noEmit` → PASS.
- [ ] **Step 5:** Commit `refactor(frontend): share Zalo job building between manual and auto send`.

---

### Task 7: Frontend — phân loại lô tự động (`autoIntake.ts`)

**Files:**
- Create: `GO/frontend/src/lib/autoIntake.ts`, `GO/frontend/src/lib/autoIntake.test.ts`
- Modify: `GO/frontend/package.json` (script test)

**Interfaces:**
- Consumes: `MisaGroupSeed`, `MisaOrderStatus` (`lib/misaBranch.ts`)
- Produces:
  ```ts
  export const REASON = {
    warning: 'sai giá / thiếu mã / hụt tổng PO',
    failed: 'lỗi xử lý',
    noBranch: 'không ra nhánh MISA',
    noExcelRows: 'thiếu dòng sổ đặt hàng',
    misa: 'MISA từ chối / lỗi',
    zalo: 'chưa gửi Zalo',
    tmdt: 'file TMĐT cần chọn khoảng ngày',
  } as const
  export interface PendingItem { file: string; po: string; reason: string } // khớp outlookintake.PendingItem
  export function cleanMisaGroups(seeds: MisaGroupSeed[], rows: OrderRow[], groupKey: (r: OrderRow) => string): MisaGroupSeed[]
  export interface ClassifyInput {
    rows: OrderRow[]
    groupKey: (r: OrderRow) => string
    fileByName: Record<string, string>        // OrderRow.fileName → đường dẫn tuyệt đối trong lô
    zaloOk: Record<string, boolean>           // khoá nhóm → kết quả zalo:sent
    misaPushedKeys: string[]                  // nhóm đã đưa vào PushMisa
    misaOrders: Record<string, MisaOrderStatus>
    noBranchKeys: string[]
    noExcelRowKeys: string[]                  // skipped của buildMisaGroups
    tmdtFiles: string[]
  }
  export function classifyBatch(input: ClassifyInput): PendingItem[]
  ```
  Luật mỗi nhóm (theo `groupKey`): có dòng `failed` → `failed`; có `warning` → `warning`; toàn `done` thì lần lượt `noExcelRows` / `noBranch` / (`misaOrders[key]?.status` không phải `ok`|`exists` → `misa`). Độc lập: `zaloOk[key] !== true` → thêm `zalo`. Mỗi file TMĐT → `{file, po: '', reason: tmdt}`. `po` = `rows[0].po` của nhóm (rỗng với dòng lỗi file).

- [ ] **Step 1: Write the failing tests**
  - `cleanMisaGroups: drops group with any warning row`
  - `classifyBatch: all done, zalo ok, misa ok → no items`
  - `classifyBatch: misa exists counts as success`
  - `classifyBatch: warning group gets warning and still zalo reason when unsent`
  - `classifyBatch: pushed group without status is misa failure` (Review Focus #3)
  - `classifyBatch: missing zalo result counts as not sent` (Review Focus #4)
  - `classifyBatch: no branch and no excel rows reasons`
  - `classifyBatch: failed file row maps to its file path via fileByName`
  - `classifyBatch: TMĐT files listed with tmdt reason`
- [ ] **Step 2:** `npm test` → FAIL.
- [ ] **Step 3:** Cài.
- [ ] **Step 4:** `npm test` → PASS.
- [ ] **Step 5:** Commit `feat(frontend): classify auto-intake batch results`.

---

### Task 8: Frontend — điều phối chuỗi (`useAutoIntake.ts`) + store

**Files:**
- Create: `GO/frontend/src/hooks/useAutoIntake.ts`, `GO/frontend/src/lib/startProcessing.ts`
- Modify: `GO/frontend/src/store/appStore.ts`, `GO/frontend/src/components/ControlPanel.tsx`, `GO/frontend/src/components/MisaPushModal.tsx`, `GO/frontend/src/components/ZaloSendButton.tsx`, `GO/frontend/src/App.tsx` (gọi `useAutoIntake()` cạnh `useWailsEvents()`)

**Interfaces:**
- Consumes: `buildZaloJobs` (Task 6), `classifyBatch`/`cleanMisaGroups`/`PendingItem` (Task 7), bindings `SetIntakeReady`, `FinishIntakeBatch`, `OutlookIntakeStatus`, sự kiện `intake:*` (Task 5)
- Produces (store):
  ```ts
  tableOrigin: 'empty' | 'manual' | 'auto' | 'released'; setTableOrigin(o)
  misaModalOpen: boolean; setMisaModalOpen(b)
  zaloSending: boolean; setZaloSending(b)
  autoRunning: boolean; setAutoRunning(b)
  intakeStatus: IntakeStatus | null; setIntakeStatus(s)
  ```
  ```ts
  // lib/startProcessing.ts
  export async function startProcessing(files: string[], ranges: Record<string, TMDTDateRange>, origin: 'manual' | 'auto'): Promise<void>
  // = resetRows + setTableOrigin(origin) + setProcessing(true) + log '🚀 Bắt đầu xử lý...' + ProcessFiles; lỗi → log + setProcessing(false)
  ```

- [ ] **Step 1:** Store: thêm field trên. `ControlPanel.startBatch` → `startProcessing(files, ranges, 'manual')`; khoá nút "Xử lý đơn hàng" và "Push MISA" khi `autoRunning` (Review Focus #5), title `Đang chạy lô tự động từ Outlook`. `MisaPushModal` set `misaModalOpen` true khi mount, false khi unmount. `ZaloSendButton` dùng `zaloSending` của store thay state cục bộ.
- [ ] **Step 2:** `useAutoIntake`:
  - Effect tính `ready = !!intakeStatus?.enabled && tableOrigin !== 'manual' && !isProcessing && !isPushing && !zaloSending && !misaModalOpen && settingsTab === null && tmdtMissing === null && !autoRunning` → `SetIntakeReady(ready)` mỗi khi đổi.
  - `intake:status` → `setIntakeStatus`; `intake:log` → `appendLog`; lúc mount gọi `OutlookIntakeStatus()`.
  - `intake:batch` → `runChain(batch)` với `setAutoRunning(true)` và `finally { FinishIntakeBatch(batch.id, items); setAutoRunning(false) }` (lỗi giữa chừng → mọi file của lô vào `items` với lý do `lỗi xử lý` nếu chưa có).
  - `runChain`: (1) `InspectTMDTFiles` → tách TMĐT; còn lại rỗng → bỏ qua tới bước 5. (2) `startProcessing(rest, {}, 'auto')`, chờ `process:done` (`EventsOnce`). (3) Lấy `rows` từ store; `keys` = khoá nhóm duy nhất theo `groupKeyFor`; `buildZaloJobs(rows, keys, {resolvedChoice: {}, receivedAt, jitPeriodBySource: jitPeriodState.periodBySource})`; ghi `zaloOk` từ `zalo:sent`; `setZaloSending(true)` → `SendZaloMessages` → chờ `zalo:done` → `setZaloSending(false)`. (4) `buildMisaGroups(rows, groupKeyFor)` → `cleanMisaGroups` → `MisaResolveRoutes` → nhóm không `branch` vào `noBranchKeys`; còn lại `PushMisa(jobs, false)` (job như `MisaPushModal.handlePush`), `setPushing(true)`, chờ `misa:done`; đọc `misaOrders` từ store. Không có job nào → bỏ qua gọi MISA. (5) `classifyBatch` → items. Log tóm tắt `📬 Lô Outlook <id>: <n> file, <m> mục vào chờ xử lý`.
  - Lưu ý chờ sự kiện: đăng ký `EventsOnce` **trước** khi gọi method Go tương ứng.
- [ ] **Step 3:** `cd GO/frontend && npx tsc --noEmit && npm test` → PASS.
- [ ] **Step 4:** Commit `feat(frontend): orchestrate auto-intake chain`.

---

### Task 9: Frontend — giao diện (băng trạng thái, nút, tab Cài đặt)

**Files:**
- Create: `GO/frontend/src/components/AutoIntakeBanner.tsx`, `GO/frontend/src/components/OutlookSettings.tsx`
- Modify: `GO/frontend/src/components/ProcessTab.tsx` (đặt banner trên cùng), `GO/frontend/src/components/FileListPanel.tsx` (nút `Mở chờ xử lý`), `GO/frontend/src/lib/settingsTabs.ts` (thêm `'outlook'`), `GO/frontend/src/components/SettingsModal.tsx` (tab `{ key: 'outlook', label: 'Outlook' }`)

**Interfaces:**
- Consumes: store `intakeStatus`, `tableOrigin`, `autoRunning`; bindings `CheckOutlookNow`, `ListPendingFiles`, `GetAppSettings`/`SaveAppSettings` (`settings.outlook`)

- [ ] **Step 1:** `AutoIntakeBanner`: ẩn khi `intakeStatus?.enabled` false. Hiện: chấm trạng thái + `Tự động Outlook: bật` · `Quét lúc <lastCheck>` · lỗi gần nhất (màu danger) · nút `Kiểm tra ngay`. Khi `tableOrigin === 'manual'`: băng `Tự động đang tạm dừng vì có lô tay trên bảng` + nút `Xong, cho chạy tiếp` → `setTableOrigin('released')`. Khi `autoRunning`: `Đang chạy lô tự động…`.
- [ ] **Step 2:** Nút `Mở chờ xử lý` → `ListPendingFiles()` → `setFiles(...)` (thay danh sách, giống quét thư mục).
- [ ] **Step 3:** `OutlookSettings`: checkbox `Tự động nhận đơn Outlook` (`enabled` = `"true"`/`"false"`), ô số `Quét mỗi (phút)` min 1, lưu qua `SaveAppSettings({...settings, outlook: {...}})`; lưu xong gọi `CheckOutlookNow()` để status cập nhật.
- [ ] **Step 4:** `npx tsc --noEmit && npm test` → PASS. Xem giao diện bằng harness trình duyệt (memory: giả lập `window.runtime`/`window.go` trên bản `dist`) cho 3 trạng thái: tắt, bật-rảnh, tạm dừng vì lô tay.
- [ ] **Step 5:** Commit `feat(frontend): auto-intake banner, pending folder button, Outlook settings tab`.

---

### Task 10: Nghiệm thu thật trên máy user

**Files:** không sửa code (trừ khi phát hiện lỗi → quay lại task sở hữu).

- [ ] **Step 1:** `cd GO && go test ./... && cd frontend && npm test` — toàn xanh trừ 5 test JIT đã biết.
- [ ] **Step 2:** `wails dev`. Bật tự động, chu kỳ 1 phút. Gửi tới hộp thư 1 mail có 1 PDF đơn đã biết đúng giá + 1 mail có PDF đã biết sai giá. Kỳ vọng: file ở `đơn hàng/Outlook/<ngày>/`; 2 mail thành đã đọc; bảng hiện kết quả; Zalo gửi 2 tin (hoặc QR bật nếu hết phiên); MISA: đơn đúng đẩy được nếu đã cấu hình, chưa cấu hình thì vào chờ với `MISA từ chối / lỗi`; đơn sai giá ở `chờ xử lý/` với dòng `sai giá / thiếu mã / hụt tổng PO` trong `_lý do.txt`.
- [ ] **Step 3:** Chạy một lô tay → xác nhận băng tạm dừng hiện, gửi thêm mail → không bị xử lý cho tới khi bấm `Xong, cho chạy tiếp`.
- [ ] **Step 4:** Tắt app giữa lúc lô đang chạy (sau xử lý, trước Zalo) → mở lại → file của lô nằm trong `chờ xử lý` với lý do `app tắt giữa chừng — chưa rõ đã gửi Zalo/MISA chưa`.
- [ ] **Step 5:** Báo user kết quả từng bước, nói rõ bước nào chưa thử được (vd MISA chưa cấu hình).
