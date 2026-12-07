package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"order-processor/internal/fileset"
	"order-processor/internal/outlookintake"
)

const (
	intakeLedgerFileName  = "outlook-intake.json"
	defaultIntakeInterval = 5
	reasonIntakeRecovered = "app tắt giữa chừng — chưa rõ đã gửi Zalo/MISA chưa"
	reasonIntakeUncertain = "không rõ mail đã được đánh dấu đọc chưa — kiểm tra tay"
	intakeLastCheckLayout = "15:04:05"
	intakeStatusEventName = "intake:status"
	intakeLogEventName    = "intake:log"
	intakeBatchEventName  = "intake:batch"
)

// IntakeStatus là trạng thái tự động Outlook cho băng trạng thái ở frontend.
type IntakeStatus struct {
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"intervalMinutes"`
	LastCheck       string `json:"lastCheck"` // "15:04:05", rỗng = chưa quét
	LastError       string `json:"lastError"`
	InFlight        bool   `json:"inFlight"`
	Account         string `json:"account"` // tài khoản Outlook đã chọn, rỗng = chưa chọn
}

// IntakeBatch là một lô file vừa tải từ Outlook, frontend chạy chuỗi xử lý
// → Zalo → MISA rồi gọi FinishIntakeBatch.
type IntakeBatch struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
}

// intakeState là phần trạng thái đọc/ghi từ nhiều goroutine (vòng lặp nền
// và các lời gọi bind từ frontend), nên đi chung một mutex.
type intakeState struct {
	lastCheck     string
	lastError     string
	published     IntakeStatus
	hasPublished  bool
	lastSkipped   string          // tập LastSkipped của lần trước (đã sắp xếp, nối \n) để không log lặp
	ledgerOpenErr string          // sổ không mở được thì tự động tắt, giữ lỗi để báo mãi
	inFlightID    string          // lô đang chạy; FinishIntakeBatch chỉ nhận đúng lô này
	lastErrors    map[string]bool // res.Errors của lần quét trước, để mail hỏng mãi không log lặp
	recoveryNote  string          // tóm tắt khôi phục chép vào chờ xử lý, hiện khi không có lỗi khác
	lastSyncErr   string          // lỗi Gửi/Nhận lần trước, để không log lặp mỗi chu kỳ
	trayHinted    bool            // đã báo một lần "app đang ở khay hệ thống"
}

func intakeEnabled(cfg map[string]string) bool {
	return strings.TrimSpace(cfg["enabled"]) == "true"
}

// intakeAccount: khoá "account" = địa chỉ mail (hoặc tên hiển thị) của tài
// khoản Outlook nhận đơn; rỗng thì chỉ chạy được khi Outlook có đúng một
// tài khoản (xem outlookintake.ChooseAccount).
func intakeAccount(cfg map[string]string) string {
	return strings.TrimSpace(cfg["account"])
}

// intakeIntervalMinutes: thiếu hoặc không phải số thì 5; nhỏ hơn 1 thì 1 để
// không quét Outlook liên tục.
func intakeIntervalMinutes(cfg map[string]string) int {
	n, err := strconv.Atoi(strings.TrimSpace(cfg["interval_minutes"]))
	if err != nil {
		return defaultIntakeInterval
	}
	if n < 1 {
		return 1
	}
	return n
}

// outlookSettings đọc lại cài đặt từ đĩa mỗi lần: người dùng bật/tắt hay đổi
// chu kỳ trong popup Cài đặt phải có hiệu lực ngay vòng sau.
func (a *App) outlookSettings() (map[string]string, error) {
	s, err := a.appSettingsStore.Load(resolveRepoFile("settings.ini"))
	if err != nil {
		return nil, err
	}
	return s.Outlook, nil
}

func (a *App) intakeTime() time.Time {
	if a.intakeNow != nil {
		return a.intakeNow()
	}
	return time.Now()
}

func (a *App) emitIntake(name string, data interface{}) {
	if a.emitter != nil {
		a.emitter.Emit(name, data)
	}
}

func (a *App) intakeLog(msg string) { a.emitIntake(intakeLogEventName, msg) }

// OutlookIntakeStatus trả trạng thái hiện tại; frontend gọi lúc mount.
func (a *App) OutlookIntakeStatus() IntakeStatus {
	cfg, err := a.outlookSettings()
	a.intakeMu.Lock()
	defer a.intakeMu.Unlock()
	st := IntakeStatus{
		Enabled:         intakeEnabled(cfg),
		IntervalMinutes: intakeIntervalMinutes(cfg),
		LastCheck:       a.intake.lastCheck,
		LastError:       a.intake.lastError,
		InFlight:        a.intakeInFlight.Load(),
		Account:         intakeAccount(cfg),
	}
	// Log khôi phục phát lúc khởi động, trước khi frontend kịp nghe — giữ
	// tóm tắt trong trạng thái (frontend đọc lúc mount) để người dùng biết
	// có file cần kiểm tay. Lỗi thật thì ưu tiên hiện lỗi.
	if st.LastError == "" {
		st.LastError = a.intake.recoveryNote
	}
	if err != nil {
		st.LastError = "đọc cài đặt lỗi: " + err.Error()
	}
	return st
}

// publishIntakeStatus emit "intake:status" khi trạng thái khác lần emit trước,
// để vòng 5 phút không bắn sự kiện thừa.
func (a *App) publishIntakeStatus() {
	st := a.OutlookIntakeStatus()
	a.intakeMu.Lock()
	changed := !a.intake.hasPublished || a.intake.published != st
	a.intake.published, a.intake.hasPublished = st, true
	a.intakeMu.Unlock()
	if changed {
		a.emitIntake(intakeStatusEventName, st)
		a.traySetIntake(st.Enabled)
	}
}

// setIntakeCheck ghi kết quả một lần quét thật (có mở Outlook).
func (a *App) setIntakeCheck(now time.Time, err error) {
	a.intakeMu.Lock()
	a.intake.lastCheck = now.Format(intakeLastCheckLayout)
	if err != nil {
		a.intake.lastError = err.Error()
	} else {
		a.intake.lastError = ""
	}
	a.intakeMu.Unlock()
}

func (a *App) setIntakeError(msg string) {
	a.intakeMu.Lock()
	a.intake.lastError = msg
	a.intakeMu.Unlock()
}

// CheckOutlookNow đánh thức vòng lặp để quét ngay; không chặn. Điều kiện chạy
// (đã bật, frontend sẵn sàng, không bận) vẫn áp dụng như lần quét theo lịch.
func (a *App) CheckOutlookNow() {
	if a.intakeWake == nil {
		return
	}
	select {
	case a.intakeWake <- struct{}{}:
	default: // đã có tín hiệu chờ, gộp lại
	}
}

// SetOutlookIntakeEnabled là công tắc nhanh trên màn hình chính: chỉ đổi khoá
// "enabled", giữ nguyên chu kỳ/tài khoản, lưu qua SaveAppSettings (đánh thức
// vòng lặp) rồi phát trạng thái ngay để công tắc phản hồi tức thì.
func (a *App) SetOutlookIntakeEnabled(enabled bool) error {
	s, err := a.appSettingsStore.Load(resolveRepoFile("settings.ini"))
	if err != nil {
		return err
	}
	outlook := make(map[string]string, len(s.Outlook)+1)
	for k, v := range s.Outlook {
		outlook[k] = v
	}
	outlook["enabled"] = strconv.FormatBool(enabled)
	s.Outlook = outlook
	if err := a.SaveAppSettings(s); err != nil {
		return err
	}
	a.publishIntakeStatus()
	return nil
}

// ListOutlookAccounts liệt kê tài khoản đăng nhập trong Outlook cho ô chọn
// trong Cài đặt › Outlook.
func (a *App) ListOutlookAccounts() ([]outlookintake.Account, error) {
	if a.accountLister == nil {
		return nil, errOutlookUnsupported
	}
	return a.accountLister()
}

// SetIntakeReady do frontend báo: chỉ chạy tự động khi bảng không giữ lô tay,
// không mở popup, không bận gì khác.
// Vừa chuyển từ bận sang rảnh thì quét ngay, khỏi đợi trọn một chu kỳ.
func (a *App) SetIntakeReady(ready bool) {
	if was := a.intakeReady.Swap(ready); ready && !was {
		a.CheckOutlookNow()
	}
}

// ListPendingFiles liệt kê file trong "chờ xử lý" (tự tạo thư mục) để nút
// "Mở chờ xử lý" nạp vào danh sách như quét thư mục. Bỏ _lý do.txt vì đuôi
// .txt hợp lệ nhưng nó không phải đơn.
func (a *App) ListPendingFiles() ([]string, error) {
	dir := filepath.Join(a.orderDir, outlookintake.PendingDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files, err := fileset.ListFiles(dir)
	if err != nil {
		return nil, err
	}
	out := files[:0]
	for _, f := range files {
		if filepath.Base(f) != outlookintake.ReasonFileName {
			out = append(out, f)
		}
	}
	return out, nil
}

// FinishIntakeBatch đóng lô tự động: chép file có vấn đề vào chờ xử lý rồi
// đánh dấu lô done. Chép lỗi thì GIỮ lô ở running để lần khởi động sau
// recoverStuckIntake chép lại toàn bộ — thà trùng còn hơn mất đơn. InFlight
// luôn được nhả để tự động không kẹt mãi. Mã lô khác lô đang chạy thì từ
// chối và KHÔNG nhả InFlight: lời gọi lạc không được mở đường cho lô mới
// chạy chồng lên lô thật còn dở.
func (a *App) FinishIntakeBatch(batchID string, items []outlookintake.PendingItem) error {
	a.intakeMu.Lock()
	current := a.intake.inFlightID
	if !a.intakeInFlight.Load() || batchID != current {
		a.intakeMu.Unlock()
		return fmt.Errorf("lô %q không phải lô tự động đang chạy (%q)", batchID, current)
	}
	a.intake.inFlightID = ""
	a.intakeMu.Unlock()

	defer a.publishIntakeStatus()
	defer a.intakeInFlight.Store(false)

	if _, err := outlookintake.CopyToPending(a.orderDir, items, a.intakeTime()); err != nil {
		a.intakeLog(fmt.Sprintf("❌ Lô %s: chép file vào chờ xử lý lỗi: %v", batchID, err))
		return err
	}
	if a.intakeLedger == nil {
		return nil
	}
	if err := a.intakeLedger.SetState(batchID, outlookintake.StateDone); err != nil {
		a.intakeLog(fmt.Sprintf("⚠️ Lô %s: không ghi được sổ lô: %v", batchID, err))
		return err
	}
	return nil
}

// recoverStuckIntake chạy lúc khởi động: lô chưa done nghĩa là app tắt giữa
// chừng, không biết đã gửi Zalo/MISA tới đâu, nên chép mọi file vào chờ xử lý
// cho người kiểm tay thay vì chạy lại (có thể gửi trùng).
func (a *App) recoverStuckIntake() { a.recoverStuckIntakeExcept("") }

// recoverStuckIntakeExcept bỏ qua lô skipID: sau một tick panic, lô đang
// chạy ở frontend vẫn sống và sẽ tự đóng bằng FinishIntakeBatch.
func (a *App) recoverStuckIntakeExcept(skipID string) {
	if a.intakeLedger == nil {
		return
	}
	copied, batches := 0, 0
	for _, b := range a.intakeLedger.Stuck() {
		if skipID != "" && b.ID == skipID {
			continue
		}
		items := make([]outlookintake.PendingItem, 0, len(b.Files))
		for _, f := range b.Files {
			// Sập giữa lần quét thì sổ có thể còn file của mail đã bị xoá do
			// đánh dấu đọc hỏng (mail đó vẫn chưa đọc, lần sau tải lại). Bỏ
			// qua file không còn, kẻo lô kẹt mãi vì chép lỗi.
			if _, err := os.Stat(f); errors.Is(err, os.ErrNotExist) {
				continue
			}
			items = append(items, outlookintake.PendingItem{File: f, Reason: reasonIntakeRecovered})
		}
		if _, err := outlookintake.CopyToPending(a.orderDir, items, a.intakeTime()); err != nil {
			// Giữ lô chưa done để lần khởi động sau thử lại.
			a.intakeLog(fmt.Sprintf("❌ Lô %s dở dang: chép vào chờ xử lý lỗi: %v", b.ID, err))
			continue
		}
		if err := a.intakeLedger.SetState(b.ID, outlookintake.StateDone); err != nil {
			a.intakeLog(fmt.Sprintf("⚠️ Lô %s dở dang: không ghi được sổ lô: %v", b.ID, err))
			continue
		}
		if len(items) > 0 {
			copied += len(items)
			batches++
			a.intakeLog(fmt.Sprintf("⚠️ Lô %s dở dang: đã chép %d file vào chờ xử lý", b.ID, len(items)))
		}
	}
	if copied > 0 {
		a.intakeMu.Lock()
		a.intake.recoveryNote = fmt.Sprintf("%d lô dở dang: đã chép %d file vào chờ xử lý — %s", batches, copied, reasonIntakeRecovered)
		a.intakeMu.Unlock()
		a.publishIntakeStatus()
	}
}

// startIntake mở sổ lô, xử lý lô dở dang rồi chạy vòng lặp nền tới khi ctx
// bị huỷ. Không mở Outlook ở đây: mỗi tick tự mở/đóng.
func (a *App) startIntake(ctx context.Context) {
	if a.intakeLedger == nil && a.intakeLedgerPath != "" {
		ledger, err := outlookintake.OpenLedger(a.intakeLedgerPath)
		if err != nil {
			msg := fmt.Sprintf("không mở được sổ lô %s — tự động Outlook tạm tắt: %v", a.intakeLedgerPath, err)
			a.intakeMu.Lock()
			a.intake.ledgerOpenErr = msg
			a.intakeMu.Unlock()
			a.setIntakeError(msg)
			a.intakeLog("❌ " + msg)
		} else {
			a.intakeLedger = ledger
		}
	}
	a.recoverStuckIntake()
	// Quét lần đầu ngay khi frontend sẵn sàng, không đợi trọn một chu kỳ.
	a.CheckOutlookNow()
	go a.runIntakeLoop(ctx)
}

func (a *App) runIntakeLoop(ctx context.Context) {
	for {
		cfg, _ := a.outlookSettings()
		interval := time.Duration(intakeIntervalMinutes(cfg)) * time.Minute
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		case <-a.intakeWake:
		}
		if ctx.Err() != nil {
			return
		}
		a.safeIntakeTick()
	}
}

// safeIntakeTick: panic trong một tick không được giết vòng lặp nền (và app).
func (a *App) safeIntakeTick() {
	defer func() {
		if r := recover(); r != nil {
			a.setIntakeError(fmt.Sprintf("lỗi không mong muốn: %v", r))
			// App chạy cả ngày: lô bị bỏ dở bởi panic (sổ còn saved/running)
			// phải vào chờ xử lý ngay, không đợi lần khởi động sau. Trừ lô
			// frontend đang chạy — nó vẫn sẽ được đóng bằng FinishIntakeBatch.
			a.recoverStuckIntakeExcept(a.inFlightBatchID())
			a.publishIntakeStatus()
		}
	}()
	a.intakeTick()
}

// intakeTick là một lần quét: đủ điều kiện thì mở Outlook, tải file, đánh dấu
// đọc, ghi sổ và phát "intake:batch". Chỉ vòng lặp nền (và test) gọi nên
// không chạy chồng nhau.
func (a *App) intakeTick() {
	defer a.publishIntakeStatus()

	cfg, err := a.outlookSettings()
	if err != nil {
		a.setIntakeError("đọc cài đặt lỗi: " + err.Error())
		return
	}
	if !intakeEnabled(cfg) {
		return
	}
	if !a.intakeReady.Load() || a.intakeInFlight.Load() ||
		a.processing.Load() || a.pushing.Load() || a.sending.Load() {
		return
	}
	a.intakeMu.Lock()
	openErr := a.intake.ledgerOpenErr
	a.intakeMu.Unlock()
	if a.intakeLedger == nil || a.mailboxOpener == nil {
		if openErr == "" {
			openErr = "tự động Outlook chưa được khởi tạo"
		}
		a.setIntakeError(openErr)
		return
	}

	now := a.intakeTime()
	mb, closeMailbox, err := a.mailboxOpener(intakeAccount(cfg))
	if err != nil {
		a.setIntakeCheck(now, fmt.Errorf("mở Outlook lỗi: %w", err))
		return
	}
	// Đóng sau mỗi tick: Outlook có thể bị tắt giữa hai lần quét.
	defer closeMailbox()

	a.intakeSendReceive(mb)

	// Ghi sổ dần theo từng mail, TRƯỚC khi mail bị đánh dấu đọc: app tắt hay
	// sập giữa lần quét thì khôi phục lúc khởi động vẫn thấy file đã tải.
	// Lô chỉ được thêm vào sổ khi có mail đầu tiên có file, để lần quét rỗng
	// (mỗi 5 phút) không ghi đĩa và sổ không phình.
	batchID := outlookintake.BatchID(now)
	added := false
	var ledgerErr error
	onSaved := func(mailID string, files []string) error {
		if !added {
			if err := a.intakeLedger.Add(outlookintake.Batch{ID: batchID, Created: now, State: outlookintake.StateSaved}); err != nil {
				ledgerErr = err
				return err
			}
			added = true
		}
		if err := a.intakeLedger.AppendFiles(batchID, mailID, files); err != nil {
			ledgerErr = err
			return err
		}
		return nil
	}

	res, err := outlookintake.Collect(mb, a.orderDir, now, fileset.IsAllowed, onSaved)
	a.logIntakeSkipped(mb)
	if err != nil {
		a.setIntakeCheck(now, fmt.Errorf("đọc hộp thư Outlook lỗi: %w", err))
		return
	}
	if ledgerErr != nil {
		// Mail liên quan vẫn chưa đọc (Collect đã xoá file), lần sau thử lại.
		a.setIntakeCheck(now, fmt.Errorf("không ghi được sổ lô, mail để chưa đọc: %w", ledgerErr))
	} else {
		a.setIntakeCheck(now, nil)
	}

	for _, m := range res.NoAttachment {
		a.intakeLog(fmt.Sprintf("📭 Mail \"%s\" (%s) không có file đơn hợp lệ — đã đánh dấu đọc", m.Subject, m.Sender))
	}
	a.logIntakeErrors(res.Errors)
	// File .zip không lấy được đơn nào (hỏng, có mật khẩu, không có file
	// đơn bên trong): mail đã đọc, nên phải nằm ở chờ xử lý cho người xem.
	for _, zp := range res.ZipProblems {
		a.pendIntakeFiles([]string{zp.File}, filepath.Base(zp.File)+": "+zp.Reason, now)
	}
	if len(res.Uncertain) > 0 {
		a.pendIntakeFiles(res.Uncertain, reasonIntakeUncertain, now)
	}
	if !added {
		return
	}

	b := res.Batch
	// Đồng bộ sổ với kết quả cuối: file của mail đánh dấu đọc hỏng đã bị xoá,
	// file "chưa rõ" đã vào chờ xử lý — cả hai không được nằm lại trong lô.
	if err := a.intakeLedger.SetFiles(b.ID, b.MailIDs, b.Files); err != nil {
		a.intakeLedgerFailed(b, err, now)
		return
	}
	if len(b.Files) == 0 {
		if err := a.intakeLedger.SetState(b.ID, outlookintake.StateDone); err != nil {
			a.setIntakeError(fmt.Sprintf("không ghi được sổ lô: %v", err))
		}
		return
	}
	if err := a.intakeLedger.SetState(b.ID, outlookintake.StateRunning); err != nil {
		a.intakeLedgerFailed(b, err, now)
		return
	}
	a.intakeMu.Lock()
	a.intake.inFlightID = b.ID
	a.intakeMu.Unlock()
	a.intakeInFlight.Store(true)
	a.intakeLog(fmt.Sprintf("📥 Outlook: lô %s có %d file từ %d mail", b.ID, len(b.Files), len(b.MailIDs)))
	a.emitIntake(intakeBatchEventName, IntakeBatch{ID: b.ID, Files: append([]string(nil), b.Files...)})
}

// intakeSyncWait: thời gian chờ sau khi kích Gửi/Nhận. Outlook tải mail nền;
// mail tải chưa xong lúc này thì lượt quét sau sẽ lấy, không mất.
const intakeSyncWait = 20 * time.Second

// intakeSendReceive kích Outlook Gửi/Nhận rồi chờ, vì tài khoản POP3/IMAP
// không tự tải mail nếu không ai mở Outlook bấm Send/Receive. Lỗi chỉ ghi
// log (một lần cho mỗi nội dung lỗi) rồi vẫn đọc hộp thư như cũ.
func (a *App) intakeSendReceive(mb outlookintake.Mailbox) {
	sr, ok := mb.(interface{ SendReceive() error })
	if !ok {
		return
	}
	err := sr.SendReceive()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	a.intakeMu.Lock()
	changed := msg != a.intake.lastSyncErr
	a.intake.lastSyncErr = msg
	a.intakeMu.Unlock()
	if err != nil {
		if changed {
			a.intakeLog("⚠️ Không kích được Gửi/Nhận của Outlook (vẫn đọc mail đã có): " + msg)
		}
		return
	}
	sleep := a.intakeSleep
	if sleep == nil {
		sleep = time.Sleep
	}
	sleep(intakeSyncWait)
}

// intakeLedgerFailed: mail đã đánh dấu đọc, file đã nằm trên đĩa nhưng không
// cập nhật được sổ thì không dám chạy tự động (sập giữa chừng sẽ không ai
// biết) — đưa cả lô vào chờ xử lý để không đơn nào bị nuốt im lặng.
func (a *App) intakeLedgerFailed(b outlookintake.Batch, err error, now time.Time) {
	msg := fmt.Sprintf("không ghi được sổ lô: %v", err)
	a.setIntakeError(msg)
	if a.pendIntakeFiles(b.Files, msg+" — kiểm tra tay", now) {
		// Cố đóng lô để khôi phục lúc khởi động không chép lần nữa; sổ đang
		// hỏng thì lỗi này là bình thường, cùng lắm có bản trùng ở chờ xử lý.
		_ = a.intakeLedger.SetState(b.ID, outlookintake.StateDone)
	}
}

// pendIntakeFiles chép file vào chờ xử lý với cùng một lý do và ghi log;
// trả false (và đặt LastError) khi chép lỗi.
func (a *App) pendIntakeFiles(files []string, reason string, now time.Time) bool {
	items := make([]outlookintake.PendingItem, 0, len(files))
	for _, f := range files {
		items = append(items, outlookintake.PendingItem{File: f, Reason: reason})
	}
	if _, err := outlookintake.CopyToPending(a.orderDir, items, now); err != nil {
		msg := fmt.Sprintf("chép %d file vào chờ xử lý lỗi (file gốc vẫn ở thư mục Outlook): %v", len(files), err)
		a.setIntakeError(msg)
		a.intakeLog("❌ " + msg)
		return false
	}
	a.intakeLog(fmt.Sprintf("⚠️ %d file đã chép vào chờ xử lý: %s", len(files), reason))
	return true
}

// logIntakeSkipped ghi các mail Outlook bỏ qua (chỉ mailbox thật có), nhưng
// chỉ khi tập dòng khác lần trước — mail xấu nằm im sẽ không lặp log mỗi 5 phút.
func (a *App) logIntakeSkipped(mb outlookintake.Mailbox) {
	sk, ok := mb.(interface{ LastSkipped() []string })
	if !ok {
		return
	}
	lines := sk.LastSkipped()
	sorted := append([]string(nil), lines...)
	sort.Strings(sorted)
	key := strings.Join(sorted, "\n")

	a.intakeMu.Lock()
	same := key == a.intake.lastSkipped
	a.intake.lastSkipped = key
	a.intakeMu.Unlock()
	if same {
		return
	}
	for _, l := range lines {
		a.intakeLog("⚠️ Outlook bỏ qua: " + l)
	}
}

// inFlightBatchID trả mã lô frontend đang chạy, rỗng nếu không có.
func (a *App) inFlightBatchID() string {
	if !a.intakeInFlight.Load() {
		return ""
	}
	a.intakeMu.Lock()
	defer a.intakeMu.Unlock()
	return a.intake.inFlightID
}

// logIntakeErrors chỉ log dòng lỗi chưa có ở lần quét trước: mail hỏng
// vĩnh viễn (không đánh dấu đọc được) sẽ lặp lại mỗi chu kỳ.
func (a *App) logIntakeErrors(lines []string) {
	cur := make(map[string]bool, len(lines))
	var fresh []string
	a.intakeMu.Lock()
	prev := a.intake.lastErrors
	for _, l := range lines {
		if !prev[l] && !cur[l] {
			fresh = append(fresh, l)
		}
		cur[l] = true
	}
	a.intake.lastErrors = cur
	a.intakeMu.Unlock()
	for _, l := range fresh {
		a.intakeLog("⚠️ Outlook: " + l)
	}
}

// errOutlookUnsupported dùng cho bản build không phải Windows.
var errOutlookUnsupported = errors.New("tự động Outlook chỉ chạy trên Windows có cài Outlook")
