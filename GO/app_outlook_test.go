package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"order-processor/internal/appsettings"
	"order-processor/internal/outlookintake"
)

// fakeIntakeMailbox thay Outlook thật: SaveAttachment ghi file giả ra đĩa.
type fakeIntakeMailbox struct {
	mails   []outlookintake.Mail
	listErr error
	markErr map[string]error
}

func (f *fakeIntakeMailbox) ListUnread() ([]outlookintake.Mail, error) { return f.mails, f.listErr }
func (f *fakeIntakeMailbox) SaveAttachment(_ string, _ int, dst string) error {
	return os.WriteFile(dst, []byte("x"), 0o644)
}
func (f *fakeIntakeMailbox) MarkRead(id string) error { return f.markErr[id] }

// skippingMailbox giả lập COMMailbox có LastSkipped.
type skippingMailbox struct {
	fakeIntakeMailbox
	skipped []string
}

func (s *skippingMailbox) LastSkipped() []string { return s.skipped }

type intakeHarness struct {
	app     *App
	em      *fakeEmitter
	dir     string
	opens   int
	closes  int
	mailbox outlookintake.Mailbox
	openErr error
	account string // tài khoản lần mở gần nhất
}

var intakeTestNow = time.Date(2026, 11, 30, 9, 15, 30, 0, time.Local)

func newIntakeHarness(t *testing.T, outlook map[string]string) *intakeHarness {
	t.Helper()
	dir := t.TempDir()
	store := appsettings.NewStore(filepath.Join(dir, "settings.bhconfig"))
	if err := store.Save(appsettings.Settings{Outlook: outlook}); err != nil {
		t.Fatal(err)
	}
	ledger, err := outlookintake.OpenLedger(filepath.Join(dir, "outlook-intake.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := &intakeHarness{em: &fakeEmitter{}, dir: dir, mailbox: &fakeIntakeMailbox{}}
	h.app = &App{
		appSettingsStore: store,
		orderDir:         filepath.Join(dir, orderFolderName),
		emitter:          h.em,
		intakeLedger:     ledger,
		intakeNow:        func() time.Time { return intakeTestNow },
		intakeWake:       make(chan struct{}, 1),
	}
	h.app.mailboxOpener = func(account string) (outlookintake.Mailbox, func(), error) {
		h.opens++
		h.account = account
		if h.openErr != nil {
			return nil, nil, h.openErr
		}
		return h.mailbox, func() { h.closes++ }, nil
	}
	h.app.intakeReady.Store(true)
	return h
}

func enabledOutlook() map[string]string { return map[string]string{"enabled": "true"} }

func (h *intakeHarness) events(name string) []emittedEvent {
	var out []emittedEvent
	for _, e := range h.em.events {
		if e.name == name {
			out = append(out, e)
		}
	}
	return out
}

func (h *intakeHarness) logs() []string {
	var out []string
	for _, e := range h.events("intake:log") {
		out = append(out, e.data[0].(string))
	}
	return out
}

func onePDFMail(id string) outlookintake.Mail {
	return outlookintake.Mail{
		EntryID:     id,
		Subject:     "PO " + id,
		Attachments: []outlookintake.Attachment{{Index: 1, FileName: "don.pdf"}},
	}
}

// syncingMailbox giả lập COMMailbox có SendReceive; ghi thứ tự lời gọi.
type syncingMailbox struct {
	fakeIntakeMailbox
	calls   *[]string
	syncErr error
}

func (s *syncingMailbox) SendReceive() error {
	*s.calls = append(*s.calls, "sync")
	return s.syncErr
}
func (s *syncingMailbox) ListUnread() ([]outlookintake.Mail, error) {
	*s.calls = append(*s.calls, "list")
	return s.fakeIntakeMailbox.ListUnread()
}

func TestIntakeTick_SendReceiveThenWaitBeforeListing(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	var calls []string
	h.mailbox = &syncingMailbox{calls: &calls}
	h.app.intakeSleep = func(d time.Duration) { calls = append(calls, "wait "+d.String()) }
	h.app.intakeTick()
	want := []string{"sync", "wait 20s", "list"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestIntakeTick_SendReceiveErrorStillListsAndLogsOnce(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	var calls []string
	h.mailbox = &syncingMailbox{calls: &calls, syncErr: errors.New("boom")}
	h.app.intakeSleep = func(time.Duration) { calls = append(calls, "wait") }
	h.app.intakeTick()
	h.app.intakeTick()
	if strings.Join(calls, ",") != "sync,list,sync,list" {
		t.Fatalf("calls = %v (lỗi Gửi/Nhận thì không chờ, vẫn đọc hộp thư)", calls)
	}
	n := 0
	for _, l := range h.logs() {
		if strings.Contains(l, "Gửi/Nhận") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("log lỗi Gửi/Nhận %d lần, want 1: %v", n, h.logs())
	}
}

func TestBeforeClose_HidesToTrayOnlyWhenIntakeEnabled(t *testing.T) {
	on := newIntakeHarness(t, enabledOutlook())
	if !on.app.beforeClose(nil) {
		t.Error("tự động bật: đóng cửa sổ phải bị chặn (thu xuống khay)")
	}
	on.app.trayQuitting.Store(true)
	if on.app.beforeClose(nil) {
		t.Error("đã chọn Thoát ở khay: phải cho thoát")
	}
	off := newIntakeHarness(t, map[string]string{"enabled": "false"})
	if off.app.beforeClose(nil) {
		t.Error("tự động tắt: đóng cửa sổ phải thoát như cũ")
	}
}

func TestIntakeTick_OpensConfiguredAccount(t *testing.T) {
	h := newIntakeHarness(t, map[string]string{"enabled": "true", "account": "  donhang@example.com "})
	h.app.intakeTick()
	if h.opens != 1 || h.account != "donhang@example.com" {
		t.Fatalf("opens=%d account=%q, want 1 lần với donhang@example.com", h.opens, h.account)
	}
	if st := h.app.OutlookIntakeStatus(); st.Account != "donhang@example.com" {
		t.Errorf("status.Account = %q", st.Account)
	}
}

func TestSetOutlookIntakeEnabled_KeepsOtherKeysAndPublishes(t *testing.T) {
	h := newIntakeHarness(t, map[string]string{"enabled": "false", "interval_minutes": "3", "account": "a@x.com"})
	if err := h.app.SetOutlookIntakeEnabled(true); err != nil {
		t.Fatal(err)
	}
	s, err := h.app.appSettingsStore.Load("")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"enabled": "true", "interval_minutes": "3", "account": "a@x.com"}
	for k, v := range want {
		if s.Outlook[k] != v {
			t.Errorf("Outlook[%q] = %q, want %q", k, s.Outlook[k], v)
		}
	}
	ev := h.events("intake:status")
	if len(ev) == 0 || !ev[len(ev)-1].data[0].(IntakeStatus).Enabled {
		t.Errorf("không phát intake:status enabled=true: %+v", ev)
	}
	if len(h.app.intakeWake) != 1 {
		t.Errorf("không đánh thức vòng lặp")
	}

	if err := h.app.SetOutlookIntakeEnabled(false); err != nil {
		t.Fatal(err)
	}
	if st := h.app.OutlookIntakeStatus(); st.Enabled {
		t.Errorf("tắt rồi mà status vẫn enabled")
	}
}

func TestIntakeTick_DisabledDoesNothing(t *testing.T) {
	for _, val := range []string{"", "false", "1"} {
		h := newIntakeHarness(t, map[string]string{"enabled": val})
		h.app.intakeTick()
		if h.opens != 0 {
			t.Errorf("enabled=%q: opener gọi %d lần, want 0", val, h.opens)
		}
		if len(h.events("intake:batch")) != 0 {
			t.Errorf("enabled=%q: có intake:batch", val)
		}
	}
}

func TestIntakeTick_SkipsWhenNotReadyOrBusy(t *testing.T) {
	cases := []struct {
		name string
		set  func(a *App)
	}{
		{"not ready", func(a *App) { a.intakeReady.Store(false) }},
		{"in flight", func(a *App) { a.intakeInFlight.Store(true) }},
		{"processing", func(a *App) { a.processing.Store(true) }},
		{"pushing", func(a *App) { a.pushing.Store(true) }},
		{"sending", func(a *App) { a.sending.Store(true) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newIntakeHarness(t, enabledOutlook())
			c.set(h.app)
			h.app.intakeTick()
			if h.opens != 0 {
				t.Errorf("opener gọi %d lần, want 0", h.opens)
			}
		})
	}
}

func TestIntakeTick_EmitsBatchAndMarksRunning(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1")}}

	h.app.intakeTick()

	batches := h.events("intake:batch")
	if len(batches) != 1 {
		t.Fatalf("intake:batch = %d lần, want 1", len(batches))
	}
	b := batches[0].data[0].(IntakeBatch)
	want := filepath.Join(h.app.orderDir, "Outlook", "2026-11-30", "091530_don.pdf")
	if len(b.Files) != 1 || b.Files[0] != want {
		t.Fatalf("Files = %v, want [%s]", b.Files, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("file chưa được lưu: %v", err)
	}
	stuck := h.app.intakeLedger.Stuck()
	if len(stuck) != 1 || stuck[0].ID != b.ID || stuck[0].State != outlookintake.StateRunning {
		t.Fatalf("sổ = %+v, want 1 lô %s running", stuck, b.ID)
	}
	if !h.app.intakeInFlight.Load() {
		t.Error("intakeInFlight = false, want true")
	}
	if h.closes != 1 {
		t.Errorf("mailbox đóng %d lần, want 1", h.closes)
	}
	st := h.app.OutlookIntakeStatus()
	if !st.InFlight || st.LastCheck != "09:15:30" || st.LastError != "" {
		t.Errorf("status = %+v", st)
	}
	if len(h.events("intake:status")) == 0 {
		t.Error("không emit intake:status")
	}
}

func TestIntakeTick_EmptyCollectEmitsNoBatch(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())

	h.app.intakeTick()

	if h.opens != 1 || h.closes != 1 {
		t.Errorf("opens=%d closes=%d, want 1/1", h.opens, h.closes)
	}
	if len(h.events("intake:batch")) != 0 {
		t.Error("có intake:batch khi không có mail")
	}
	if len(h.app.intakeLedger.Stuck()) != 0 {
		t.Error("sổ có lô khi không có mail")
	}
	if _, err := os.Stat(filepath.Join(h.dir, "outlook-intake.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sổ bị ghi ra đĩa: %v", err)
	}
	st := h.app.OutlookIntakeStatus()
	if st.InFlight {
		t.Error("InFlight = true")
	}
	if st.LastCheck != "09:15:30" {
		t.Errorf("LastCheck = %q", st.LastCheck)
	}
	if !st.Enabled || st.IntervalMinutes != 5 {
		t.Errorf("status = %+v", st)
	}
}

func TestIntakeTick_MailboxErrorSetsLastError(t *testing.T) {
	t.Run("opener", func(t *testing.T) {
		h := newIntakeHarness(t, enabledOutlook())
		h.openErr = errors.New("Outlook chưa cài")
		h.app.intakeTick()
		st := h.app.OutlookIntakeStatus()
		if !strings.Contains(st.LastError, "Outlook chưa cài") {
			t.Errorf("LastError = %q", st.LastError)
		}
		if len(h.events("intake:batch")) != 0 || h.app.intakeInFlight.Load() {
			t.Error("có lô khi opener lỗi")
		}
	})
	t.Run("ListUnread", func(t *testing.T) {
		h := newIntakeHarness(t, enabledOutlook())
		h.mailbox = &fakeIntakeMailbox{listErr: errors.New("hộp thoại bảo mật")}
		h.app.intakeTick()
		st := h.app.OutlookIntakeStatus()
		if !strings.Contains(st.LastError, "hộp thoại bảo mật") {
			t.Errorf("LastError = %q", st.LastError)
		}
		if h.closes != 1 {
			t.Errorf("mailbox đóng %d lần, want 1", h.closes)
		}
		if len(h.events("intake:batch")) != 0 {
			t.Error("có lô khi ListUnread lỗi")
		}
		// Lần quét sau thành công thì xoá lỗi cũ.
		h.mailbox = &fakeIntakeMailbox{}
		h.app.intakeTick()
		if st := h.app.OutlookIntakeStatus(); st.LastError != "" {
			t.Errorf("LastError sau lần quét tốt = %q, want rỗng", st.LastError)
		}
	})
}

func TestIntakeTick_LogsNoAttachmentAndErrors(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{
		mails: []outlookintake.Mail{
			{EntryID: "a", Subject: "Chào"},
			{EntryID: "b", Subject: "Ảnh", Attachments: []outlookintake.Attachment{{Index: 1, FileName: "x.png"}}},
			onePDFMail("c"),
		},
		markErr: map[string]error{"c": errors.New("bị khoá")},
	}

	h.app.intakeTick()

	logs := h.logs()
	if len(logs) != 3 {
		t.Fatalf("intake:log = %v, want 3 dòng (2 không đính kèm + 1 lỗi)", logs)
	}
	if !strings.Contains(logs[0], "Chào") || !strings.Contains(logs[1], "Ảnh") || !strings.Contains(logs[2], "bị khoá") {
		t.Errorf("logs = %v", logs)
	}
	if len(h.events("intake:batch")) != 0 {
		t.Error("có lô dù mail duy nhất có file bị lỗi đánh dấu đọc")
	}
}

func TestIntakeTick_UncertainFilesGoToPending(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{
		mails:   []outlookintake.Mail{onePDFMail("u"), onePDFMail("ok")},
		markErr: map[string]error{"u": fmt.Errorf("MarkRead: %w", outlookintake.ErrMailboxTimeout)},
	}

	h.app.intakeTick()

	batches := h.events("intake:batch")
	if len(batches) != 1 {
		t.Fatalf("intake:batch = %d, want 1", len(batches))
	}
	b := batches[0].data[0].(IntakeBatch)
	if len(b.Files) != 1 {
		t.Fatalf("lô có %v, want đúng 1 file của mail ok", b.Files)
	}
	// Sổ khớp đúng lô đã phát: file chưa rõ không nằm trong sổ, kẻo khôi
	// phục chép nó vào chờ xử lý lần thứ hai.
	stuck := h.app.intakeLedger.Stuck()
	if len(stuck) != 1 || len(stuck[0].Files) != 1 || stuck[0].Files[0] != b.Files[0] {
		t.Errorf("sổ = %+v, want chỉ %v", stuck, b.Files)
	}
	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	reasons, err := os.ReadFile(filepath.Join(pend, outlookintake.ReasonFileName))
	if err != nil {
		t.Fatalf("không có _lý do.txt: %v", err)
	}
	if !strings.Contains(string(reasons), "\tkhông rõ mail đã được đánh dấu đọc chưa — kiểm tra tay\n") {
		t.Errorf("_lý do.txt = %q", reasons)
	}
	entries, _ := os.ReadDir(pend)
	if len(entries) != 2 { // file uncertain + _lý do.txt
		t.Errorf("chờ xử lý có %d mục, want 2", len(entries))
	}
	found := false
	for _, l := range h.logs() {
		if strings.Contains(l, "chờ xử lý") {
			found = true
		}
	}
	if !found {
		t.Errorf("không có intake:log báo chép chờ xử lý: %v", h.logs())
	}
}

func TestIntakeTick_LogsSkippedOnlyWhenChanged(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	mb := &skippingMailbox{skipped: []string{"mail 1 lỗi", "mail 2 lỗi"}}
	h.mailbox = mb

	h.app.intakeTick()
	if n := len(h.logs()); n != 2 {
		t.Fatalf("lần 1: %d dòng log, want 2", n)
	}
	mb.skipped = []string{"mail 2 lỗi", "mail 1 lỗi"} // cùng tập, khác thứ tự
	h.app.intakeTick()
	if n := len(h.logs()); n != 2 {
		t.Fatalf("lần 2 (không đổi): %d dòng log, want vẫn 2", n)
	}
	mb.skipped = []string{"mail 3 lỗi"}
	h.app.intakeTick()
	if n := len(h.logs()); n != 3 {
		t.Fatalf("lần 3 (đổi): %d dòng log, want 3", n)
	}
}

func TestFinishIntakeBatch_CopiesPendingAndMarksDone(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1")}}
	h.app.intakeTick()
	b := h.events("intake:batch")[0].data[0].(IntakeBatch)

	err := h.app.FinishIntakeBatch(b.ID, []outlookintake.PendingItem{{File: b.Files[0], PO: "PO1", Reason: "lỗi xử lý"}})
	if err != nil {
		t.Fatalf("FinishIntakeBatch: %v", err)
	}
	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	if _, err := os.Stat(filepath.Join(pend, filepath.Base(b.Files[0]))); err != nil {
		t.Errorf("file chưa vào chờ xử lý: %v", err)
	}
	if len(h.app.intakeLedger.Stuck()) != 0 {
		t.Errorf("sổ còn lô chưa done: %+v", h.app.intakeLedger.Stuck())
	}
	if h.app.intakeInFlight.Load() || h.app.OutlookIntakeStatus().InFlight {
		t.Error("InFlight vẫn true")
	}
}

func TestStartupRecoversStuckBatches(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	src := filepath.Join(h.dir, "a.pdf")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.app.intakeLedger.Add(outlookintake.Batch{ID: "b1", Created: time.Now(), State: outlookintake.StateRunning, Files: []string{src}}); err != nil {
		t.Fatal(err)
	}

	h.app.recoverStuckIntake()

	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	if _, err := os.Stat(filepath.Join(pend, "a.pdf")); err != nil {
		t.Errorf("file chưa vào chờ xử lý: %v", err)
	}
	reasons, _ := os.ReadFile(filepath.Join(pend, outlookintake.ReasonFileName))
	if !strings.Contains(string(reasons), "\tapp tắt giữa chừng — chưa rõ đã gửi Zalo/MISA chưa\n") {
		t.Errorf("_lý do.txt = %q", reasons)
	}
	if len(h.app.intakeLedger.Stuck()) != 0 {
		t.Error("lô vẫn chưa done")
	}
}

func TestIntakeInterval_DefaultsAndMinimum(t *testing.T) {
	cases := map[string]int{"": 5, "0": 1, "abc": 5, "10": 10, "-3": 1}
	for in, want := range cases {
		if got := intakeIntervalMinutes(map[string]string{"interval_minutes": in}); got != want {
			t.Errorf("interval %q = %d, want %d", in, got, want)
		}
	}
}

func TestListPendingFiles_CreatesDirAndSkipsReasonFile(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	files, err := h.app.ListPendingFiles()
	if err != nil || len(files) != 0 {
		t.Fatalf("lần đầu = %v, %v", files, err)
	}
	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	os.WriteFile(filepath.Join(pend, outlookintake.ReasonFileName), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(pend, "don.pdf"), []byte("x"), 0o644)
	files, err = h.app.ListPendingFiles()
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "don.pdf" {
		t.Fatalf("files = %v, %v; want chỉ don.pdf", files, err)
	}
}

// hookMailbox cho test chen việc vào giữa Collect: onMark chạy ngay trước
// khi mail bị đánh dấu đọc, panicOnSave giả lập app sập khi lưu mail đó.
type hookMailbox struct {
	fakeIntakeMailbox
	onMark      func(id string)
	panicOnSave string
}

func (h *hookMailbox) SaveAttachment(id string, idx int, dst string) error {
	if id == h.panicOnSave {
		panic("app sập giữa lần quét")
	}
	return h.fakeIntakeMailbox.SaveAttachment(id, idx, dst)
}

func (h *hookMailbox) MarkRead(id string) error {
	if h.onMark != nil {
		h.onMark(id)
	}
	return h.fakeIntakeMailbox.MarkRead(id)
}

func TestIntakeTick_LedgerHasFilesBeforeMarkRead(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	ledgerPath := filepath.Join(h.dir, "outlook-intake.json")
	var onDisk []outlookintake.Batch
	h.mailbox = &hookMailbox{
		fakeIntakeMailbox: fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1")}},
		onMark: func(string) {
			// Đọc lại từ đĩa: đó là thứ còn lại nếu app tắt đúng lúc này.
			l, err := outlookintake.OpenLedger(ledgerPath)
			if err != nil {
				t.Fatalf("OpenLedger: %v", err)
			}
			onDisk = l.Stuck()
		},
	}

	h.app.intakeTick()

	if len(onDisk) != 1 || len(onDisk[0].Files) != 1 || onDisk[0].MailIDs[0] != "m1" {
		t.Fatalf("sổ trên đĩa lúc MarkRead = %+v, want lô có file của m1", onDisk)
	}
}

func TestIntakeTick_CrashMidCollectIsRecovered(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &hookMailbox{
		fakeIntakeMailbox: fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1"), onePDFMail("m2")}},
		panicOnSave:       "m2",
	}

	h.app.safeIntakeTick() // m1 đã lưu + đánh dấu đọc, sập ở m2

	if len(h.events("intake:batch")) != 0 {
		t.Fatal("không được phát lô khi tick sập")
	}
	// "Khởi động lại": sổ mở lại từ đĩa.
	ledger, err := outlookintake.OpenLedger(filepath.Join(h.dir, "outlook-intake.json"))
	if err != nil {
		t.Fatal(err)
	}
	restarted := &App{orderDir: h.app.orderDir, emitter: &fakeEmitter{}, intakeLedger: ledger, intakeNow: time.Now}
	restarted.recoverStuckIntake()

	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	if _, err := os.Stat(filepath.Join(pend, "091530_don.pdf")); err != nil {
		t.Fatalf("file của m1 chưa vào chờ xử lý: %v", err)
	}
	if len(ledger.Stuck()) != 0 {
		t.Errorf("lô vẫn chưa done: %+v", ledger.Stuck())
	}
}

func TestIntakeTick_LedgerWriteFailureKeepsMailUnread(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	// Thư mục cha không tồn tại → mọi lần ghi sổ đều lỗi.
	ledger, err := outlookintake.OpenLedger(filepath.Join(h.dir, "không-có", "outlook-intake.json"))
	if err != nil {
		t.Fatal(err)
	}
	h.app.intakeLedger = ledger
	var marked []string
	h.mailbox = &hookMailbox{
		fakeIntakeMailbox: fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1")}},
		onMark:            func(id string) { marked = append(marked, id) },
	}

	h.app.intakeTick()

	if len(marked) != 0 {
		t.Errorf("mail bị đánh dấu đọc dù sổ không ghi được: %v", marked)
	}
	if len(h.events("intake:batch")) != 0 {
		t.Error("có lô dù sổ không ghi được")
	}
	if st := h.app.OutlookIntakeStatus(); !strings.Contains(st.LastError, "sổ lô") {
		t.Errorf("LastError = %q", st.LastError)
	}
	if entries, _ := os.ReadDir(filepath.Join(h.app.orderDir, "Outlook", "2026-11-30")); len(entries) != 0 {
		t.Errorf("file chưa bị xoá: %v", entries)
	}
}

func TestIntakeTick_UncertainCopyFailureSetsLastError(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	// "chờ xử lý" là một file → MkdirAll lỗi.
	if err := os.MkdirAll(h.app.orderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.app.orderDir, outlookintake.PendingDirName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h.mailbox = &fakeIntakeMailbox{
		mails:   []outlookintake.Mail{onePDFMail("u")},
		markErr: map[string]error{"u": fmt.Errorf("MarkRead: %w", outlookintake.ErrMailboxTimeout)},
	}

	h.app.intakeTick()

	if st := h.app.OutlookIntakeStatus(); !strings.Contains(st.LastError, "chờ xử lý") {
		t.Errorf("LastError = %q, want báo lỗi chép chờ xử lý", st.LastError)
	}
}

func TestFinishIntakeBatch_RejectsUnknownBatch(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1")}}
	h.app.intakeTick()
	b := h.events("intake:batch")[0].data[0].(IntakeBatch)

	if err := h.app.FinishIntakeBatch("lô-lạ", nil); err == nil {
		t.Fatal("FinishIntakeBatch với id lạ phải lỗi")
	}
	if !h.app.intakeInFlight.Load() {
		t.Fatal("id lạ không được nhả InFlight")
	}
	if err := h.app.FinishIntakeBatch(b.ID, nil); err != nil {
		t.Fatalf("id đúng: %v", err)
	}
	if h.app.intakeInFlight.Load() {
		t.Error("InFlight vẫn true sau khi đóng đúng lô")
	}
	if err := h.app.FinishIntakeBatch(b.ID, nil); err == nil {
		t.Error("đóng lại lô đã xong phải lỗi")
	}
}

func TestCheckOutlookNow_DoesNotBlock(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.app.CheckOutlookNow()
	h.app.CheckOutlookNow() // kênh đầy vẫn không chặn
	if len(h.app.intakeWake) != 1 {
		t.Errorf("intakeWake có %d tín hiệu, want 1", len(h.app.intakeWake))
	}
}

func TestSetIntakeReady_WakesLoopOnFalseToTrue(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook()) // harness bắt đầu ready=true
	h.app.SetIntakeReady(true)
	if n := len(h.app.intakeWake); n != 0 {
		t.Fatalf("true→true đánh thức %d lần, want 0", n)
	}
	h.app.SetIntakeReady(false)
	if n := len(h.app.intakeWake); n != 0 {
		t.Fatalf("true→false đánh thức %d lần, want 0", n)
	}
	h.app.SetIntakeReady(true)
	if n := len(h.app.intakeWake); n != 1 {
		t.Fatalf("false→true: intakeWake có %d tín hiệu, want 1", n)
	}
	// Kênh đầy: lần false→true tiếp theo không được chặn.
	h.app.SetIntakeReady(false)
	h.app.SetIntakeReady(true)
	if n := len(h.app.intakeWake); n != 1 {
		t.Errorf("kênh đầy: intakeWake có %d tín hiệu, want 1", n)
	}
	if !h.app.intakeReady.Load() {
		t.Error("intakeReady = false, want true")
	}
}

func TestStartupRecovery_SummaryVisibleInStatus(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.app.recoverStuckIntake()
	if st := h.app.OutlookIntakeStatus(); st.LastError != "" {
		t.Fatalf("không có lô kẹt mà LastError = %q", st.LastError)
	}

	src := filepath.Join(h.dir, "a.pdf")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.app.intakeLedger.Add(outlookintake.Batch{ID: "b1", Created: time.Now(), State: outlookintake.StateRunning, Files: []string{src}}); err != nil {
		t.Fatal(err)
	}
	h.app.recoverStuckIntake()

	st := h.app.OutlookIntakeStatus()
	if !strings.Contains(st.LastError, "1 file vào chờ xử lý") {
		t.Fatalf("LastError = %q, want tóm tắt khôi phục", st.LastError)
	}
	ev := h.events("intake:status")
	if len(ev) == 0 || !strings.Contains(ev[len(ev)-1].data[0].(IntakeStatus).LastError, "chờ xử lý") {
		t.Errorf("intake:status không mang tóm tắt khôi phục: %+v", ev)
	}
	// Lỗi thật được ưu tiên; hết lỗi thì tóm tắt hiện lại.
	h.app.setIntakeError("mở Outlook lỗi")
	if st := h.app.OutlookIntakeStatus(); st.LastError != "mở Outlook lỗi" {
		t.Errorf("LastError = %q, want lỗi thật", st.LastError)
	}
	h.app.setIntakeError("")
	if st := h.app.OutlookIntakeStatus(); !strings.Contains(st.LastError, "chờ xử lý") {
		t.Errorf("LastError = %q, want tóm tắt khôi phục", st.LastError)
	}
}

func TestIntakeTick_ErrorsLoggedOnlyWhenNew(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	mb := &fakeIntakeMailbox{
		mails:   []outlookintake.Mail{onePDFMail("c")},
		markErr: map[string]error{"c": errors.New("bị khoá")},
	}
	h.mailbox = mb

	h.app.intakeTick()
	if n := len(h.logs()); n != 1 {
		t.Fatalf("lần 1: %v, want 1 dòng", h.logs())
	}
	h.app.intakeTick()
	if n := len(h.logs()); n != 1 {
		t.Fatalf("lần 2 (cùng lỗi): %v, want vẫn 1 dòng", h.logs())
	}
	mb.mails = append(mb.mails, onePDFMail("d"))
	mb.markErr["d"] = errors.New("bị khoá")
	h.app.intakeTick()
	logs := h.logs()
	if len(logs) != 2 || !strings.Contains(logs[1], "PO d") {
		t.Fatalf("lần 3 (thêm mail d lỗi): %v, want thêm đúng dòng của d", logs)
	}
	// Lỗi biến mất một lần rồi quay lại thì log lại.
	mb.mails, mb.markErr = nil, nil
	h.app.intakeTick()
	mb.mails = []outlookintake.Mail{onePDFMail("c")}
	mb.markErr = map[string]error{"c": errors.New("bị khoá")}
	h.app.intakeTick()
	if n := len(h.logs()); n != 3 {
		t.Errorf("lỗi quay lại: %v, want 3 dòng", h.logs())
	}
}

func TestSafeIntakeTick_PanicRecoversStuckBatchExceptInFlight(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	// Lô "X" đang chạy ở frontend (giả lập: thành in-flight trong lúc quét).
	inflightFile := filepath.Join(h.dir, "dang-chay.pdf")
	if err := os.WriteFile(inflightFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.app.intakeLedger.Add(outlookintake.Batch{ID: "X", Created: time.Now(), State: outlookintake.StateRunning, Files: []string{inflightFile}}); err != nil {
		t.Fatal(err)
	}
	h.mailbox = &hookMailbox{
		fakeIntakeMailbox: fakeIntakeMailbox{mails: []outlookintake.Mail{onePDFMail("m1"), onePDFMail("m2")}},
		panicOnSave:       "m2",
		onMark: func(string) {
			h.app.intakeMu.Lock()
			h.app.intake.inFlightID = "X"
			h.app.intakeMu.Unlock()
			h.app.intakeInFlight.Store(true)
		},
	}

	h.app.safeIntakeTick() // m1 đã lưu + đánh dấu đọc, sập ở m2

	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	if _, err := os.Stat(filepath.Join(pend, "091530_don.pdf")); err != nil {
		t.Fatalf("file của m1 chưa vào chờ xử lý ngay sau panic: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pend, "dang-chay.pdf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lô đang chạy bị chép vào chờ xử lý: %v", err)
	}
	stuck := h.app.intakeLedger.Stuck()
	if len(stuck) != 1 || stuck[0].ID != "X" {
		t.Errorf("sổ còn = %+v, want chỉ lô X đang chạy", stuck)
	}
	if st := h.app.OutlookIntakeStatus(); !strings.Contains(st.LastError, "lỗi không mong muốn") {
		t.Errorf("LastError = %q", st.LastError)
	}
}

// File .zip đính kèm không giải nén được (fake ghi "x", không phải zip):
// mail vẫn đánh dấu đọc nên file nén phải vào chờ xử lý kèm lý do, không
// được nằm im trong thư mục Outlook.
func TestIntakeTick_BadZipGoesToPending(t *testing.T) {
	h := newIntakeHarness(t, enabledOutlook())
	h.mailbox = &fakeIntakeMailbox{
		mails: []outlookintake.Mail{{EntryID: "z", Subject: "Đơn nén", Attachments: []outlookintake.Attachment{{Index: 1, FileName: "don.zip"}}}},
	}

	h.app.intakeTick()

	if len(h.events("intake:batch")) != 0 {
		t.Error("có lô dù file nén không có đơn nào")
	}
	pend := filepath.Join(h.app.orderDir, outlookintake.PendingDirName)
	reasons, err := os.ReadFile(filepath.Join(pend, outlookintake.ReasonFileName))
	if err != nil {
		t.Fatalf("không có _lý do.txt: %v", err)
	}
	if !strings.Contains(string(reasons), "don.zip") || !strings.Contains(string(reasons), "file nén hỏng") {
		t.Errorf("_lý do.txt = %q", reasons)
	}
	for _, l := range h.logs() {
		if strings.Contains(l, "không có file đơn hợp lệ — đã đánh dấu đọc") {
			t.Errorf("mail có file nén lỗi bị báo nhầm là không đính kèm: %q", l)
		}
	}
}
