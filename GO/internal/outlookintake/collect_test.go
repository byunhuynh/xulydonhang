package outlookintake

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeMailbox struct {
	mails      []Mail
	content    map[string]string // entryID/index -> nội dung ghi ra
	failSave   map[string]bool   // entryID/index
	failMark   map[string]bool   // entryID
	markErr    map[string]error  // entryID -> lỗi MarkRead cụ thể
	listErr    error
	markedRead []string
}

func key(id string, idx int) string { return id + "/" + string(rune('0'+idx)) }

func (f *fakeMailbox) ListUnread() ([]Mail, error) { return f.mails, f.listErr }

// SaveAttachment ghi file thật tại dst để test đúng hành vi đặt tên/xoá.
func (f *fakeMailbox) SaveAttachment(id string, idx int, dst string) error {
	if err := os.WriteFile(dst, []byte(f.content[key(id, idx)]), 0o644); err != nil {
		return err
	}
	if f.failSave[key(id, idx)] {
		return errors.New("disk full")
	}
	return nil
}

func (f *fakeMailbox) MarkRead(id string) error {
	if err := f.markErr[id]; err != nil {
		return err
	}
	if f.failMark[id] {
		return errors.New("outlook busy")
	}
	f.markedRead = append(f.markedRead, id)
	return nil
}

var collectNow = time.Date(2026, 11, 30, 9, 7, 3, 0, time.Local)

func isPDF(n string) bool { return strings.HasSuffix(strings.ToLower(n), ".pdf") }

func TestCollect_SavesValidAttachmentsAndMarksRead(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:   []Mail{{EntryID: "M1", Subject: "PO", Attachments: []Attachment{{1, "PO 123.pdf"}, {2, "logo.png"}}}},
		content: map[string]string{"M1/1": "x"},
	}
	res, err := Collect(fb, dir, collectNow, isPDF, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "Outlook", "2026-11-30", "090703_PO 123.pdf")
	if _, err := os.Stat(want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Batch.Files, []string{want}) || !reflect.DeepEqual(res.Batch.MailIDs, []string{"M1"}) {
		t.Fatalf("batch = %+v", res.Batch)
	}
	if res.Batch.ID != "20261130-090703" || res.Batch.State != StateSaved {
		t.Fatalf("batch = %+v", res.Batch)
	}
	if !reflect.DeepEqual(fb.markedRead, []string{"M1"}) {
		t.Fatalf("markedRead = %v", fb.markedRead)
	}
	if entries, _ := os.ReadDir(filepath.Dir(want)); len(entries) != 1 {
		t.Fatalf("logo.png không được lưu: %d file", len(entries))
	}
}

func TestCollect_SameNameSameSecondDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails: []Mail{
			{EntryID: "M1", Attachments: []Attachment{{1, "don.pdf"}}},
			{EntryID: "M2", Attachments: []Attachment{{1, "don.pdf"}}},
		},
		content: map[string]string{"M1/1": "một", "M2/1": "hai"},
	}
	res, _ := Collect(fb, dir, collectNow, isPDF, nil)
	if len(res.Batch.Files) != 2 || res.Batch.Files[0] == res.Batch.Files[1] {
		t.Fatalf("files = %v", res.Batch.Files)
	}
	if filepath.Base(res.Batch.Files[0]) != "090703_don.pdf" || filepath.Base(res.Batch.Files[1]) != "090703_don_2.pdf" {
		t.Fatalf("files = %v", res.Batch.Files)
	}
	for i, w := range []string{"một", "hai"} {
		b, _ := os.ReadFile(res.Batch.Files[i])
		if string(b) != w {
			t.Fatalf("file %d = %q", i, b)
		}
	}
}

func TestCollect_SaveFailureLeavesMailUnreadAndRemovesPartialFiles(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:    []Mail{{EntryID: "M1", Subject: "Đơn A", Attachments: []Attachment{{1, "a.pdf"}, {2, "b.pdf"}}}},
		content:  map[string]string{"M1/1": "a", "M1/2": "b"},
		failSave: map[string]bool{"M1/2": true},
	}
	res, _ := Collect(fb, dir, collectNow, isPDF, nil)
	if len(fb.markedRead) != 0 || len(res.Batch.Files) != 0 || len(res.Batch.MailIDs) != 0 {
		t.Fatalf("res = %+v read = %v", res, fb.markedRead)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "Đơn A") || !strings.Contains(res.Errors[0], "disk full") {
		t.Fatalf("errors = %v", res.Errors)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "Outlook", "2026-11-30")); len(entries) != 0 {
		t.Fatalf("còn file dở: %v", entries)
	}
}

func TestCollect_MarkReadFailureDropsFilesFromBatch(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:    []Mail{{EntryID: "M1", Subject: "Đơn B", Attachments: []Attachment{{1, "a.pdf"}}}},
		content:  map[string]string{"M1/1": "a"},
		failMark: map[string]bool{"M1": true},
	}
	res, _ := Collect(fb, dir, collectNow, isPDF, nil)
	if len(res.Batch.Files) != 0 || len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "Đơn B") {
		t.Fatalf("res = %+v", res)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "Outlook", "2026-11-30")); len(entries) != 0 {
		t.Fatalf("file chưa bị xoá: %v", entries)
	}
}

// MarkRead quá giờ: lời gọi COM có thể vẫn chạy xong và đánh dấu đọc, nên
// không được xoá file (xoá là mất đơn); để riêng ở Uncertain cho người xem.
func TestCollect_MarkReadTimeoutKeepsFilesAsUncertain(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:   []Mail{{EntryID: "M1", Subject: "Đơn C", Attachments: []Attachment{{1, "a.pdf"}}}},
		content: map[string]string{"M1/1": "a"},
		markErr: map[string]error{"M1": fmt.Errorf("MarkRead: %w", ErrMailboxTimeout)},
	}
	res, err := Collect(fb, dir, collectNow, isPDF, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "Outlook", "2026-11-30", "090703_a.pdf")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("file phải còn trên đĩa: %v", err)
	}
	if !reflect.DeepEqual(res.Uncertain, []string{want}) {
		t.Fatalf("uncertain = %v", res.Uncertain)
	}
	if len(res.Batch.Files) != 0 || len(res.Batch.MailIDs) != 0 || len(fb.markedRead) != 0 || len(res.NoAttachment) != 0 {
		t.Fatalf("res = %+v read = %v", res, fb.markedRead)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "Đơn C") {
		t.Fatalf("errors = %v", res.Errors)
	}
}

func TestCollect_NoValidAttachmentIsMarkedReadAndReported(t *testing.T) {
	fb := &fakeMailbox{mails: []Mail{{EntryID: "M1", Attachments: []Attachment{{1, "logo.png"}}}}}
	res, _ := Collect(fb, t.TempDir(), collectNow, isPDF, nil)
	if !reflect.DeepEqual(fb.markedRead, []string{"M1"}) || len(res.NoAttachment) != 1 || len(res.Batch.Files) != 0 {
		t.Fatalf("res = %+v read = %v", res, fb.markedRead)
	}
}

func TestCollect_ListErrorReturnsError(t *testing.T) {
	fb := &fakeMailbox{listErr: errors.New("no outlook")}
	if _, err := Collect(fb, t.TempDir(), collectNow, isPDF, nil); err == nil {
		t.Fatal("want error")
	}
}

func TestCollect_OnSavedErrorKeepsMailUnread(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:   []Mail{{EntryID: "M1", Subject: "Đơn D", Attachments: []Attachment{{1, "a.pdf"}}}},
		content: map[string]string{"M1/1": "a"},
	}
	hook := func(string, []string) error { return errors.New("sổ hỏng") }
	res, err := Collect(fb, dir, collectNow, isPDF, hook)
	if err != nil {
		t.Fatal(err)
	}
	if len(fb.markedRead) != 0 || len(res.Batch.Files) != 0 || len(res.Uncertain) != 0 {
		t.Fatalf("res = %+v read = %v", res, fb.markedRead)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "Đơn D") || !strings.Contains(res.Errors[0], "sổ hỏng") {
		t.Fatalf("errors = %v", res.Errors)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "Outlook", "2026-11-30")); len(entries) != 0 {
		t.Fatalf("file chưa bị xoá: %v", entries)
	}
}

// orderMailbox ghi thứ tự lời gọi để kiểm onSaved chạy trước MarkRead.
type orderMailbox struct {
	fakeMailbox
	calls *[]string
}

func (o *orderMailbox) MarkRead(id string) error {
	*o.calls = append(*o.calls, "mark:"+id)
	return o.fakeMailbox.MarkRead(id)
}

func TestCollect_OnSavedCalledBeforeMarkRead(t *testing.T) {
	var calls []string
	fb := &orderMailbox{
		fakeMailbox: fakeMailbox{
			mails: []Mail{
				{EntryID: "M1", Attachments: []Attachment{{1, "a.pdf"}}},
				{EntryID: "M2", Attachments: []Attachment{{1, "logo.png"}}}, // không file → không gọi hook
			},
		},
		calls: &calls,
	}
	hook := func(id string, files []string) error {
		calls = append(calls, fmt.Sprintf("saved:%s:%d", id, len(files)))
		for _, f := range files {
			if _, err := os.Stat(f); err != nil {
				t.Errorf("hook chạy khi file chưa lưu: %v", err)
			}
		}
		return nil
	}
	if _, err := Collect(fb, t.TempDir(), collectNow, isPDF, hook); err != nil {
		t.Fatal(err)
	}
	want := []string{"saved:M1:1", "mark:M1", "mark:M2"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}
