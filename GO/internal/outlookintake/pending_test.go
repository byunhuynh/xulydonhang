package outlookintake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var testNow = time.Date(2026, 11, 30, 14, 5, 9, 0, time.Local)

func TestCopyToPending_CopiesOnceAndAppendsReasons(t *testing.T) {
	dir := t.TempDir()
	src := writeFile(t, dir, "a.pdf", "x")
	got, err := CopyToPending(dir, []PendingItem{
		{File: src, PO: "PO1", Reason: "sai giá / thiếu mã / hụt tổng PO"},
		{File: src, PO: "PO1", Reason: "chưa gửi Zalo"},
	}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "chờ xử lý", "a.pdf")
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want [%s]", got, want)
	}
	if readFile(t, want) != "x" {
		t.Fatal("nội dung file chép sai")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("file gốc phải còn nguyên")
	}
	wantReason := "2026-11-30 14:05:09\ta.pdf\tPO1\tsai giá / thiếu mã / hụt tổng PO\n" +
		"2026-11-30 14:05:09\ta.pdf\tPO1\tchưa gửi Zalo\n"
	if r := readFile(t, filepath.Join(dir, "chờ xử lý", "_lý do.txt")); r != wantReason {
		t.Fatalf("lý do sai: %q", r)
	}
}

func TestCopyToPending_NameCollisionGetsTimeSuffix(t *testing.T) {
	dir := t.TempDir()
	src := writeFile(t, dir, "a.pdf", "new")
	pend := filepath.Join(dir, PendingDirName)
	if err := os.MkdirAll(pend, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, pend, "a.pdf", "old")
	got, err := CopyToPending(dir, []PendingItem{{File: src, PO: "P", Reason: "r"}}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(pend, "a_140509.pdf")
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want [%s]", got, want)
	}
	if readFile(t, filepath.Join(pend, "a.pdf")) != "old" || readFile(t, want) != "new" {
		t.Fatal("nội dung sai")
	}
	if r := readFile(t, filepath.Join(pend, ReasonFileName)); r != "2026-11-30 14:05:09\ta_140509.pdf\tP\tr\n" {
		t.Fatalf("lý do sai: %q", r)
	}
}

func TestCopyToPending_AppendsToExistingReasonFile(t *testing.T) {
	dir := t.TempDir()
	src := writeFile(t, dir, "a.pdf", "x")
	pend := filepath.Join(dir, PendingDirName)
	if err := os.MkdirAll(pend, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, pend, ReasonFileName, "dòng cũ\n")
	if _, err := CopyToPending(dir, []PendingItem{{File: src, PO: "P", Reason: "r"}}, testNow); err != nil {
		t.Fatal(err)
	}
	r := readFile(t, filepath.Join(pend, ReasonFileName))
	if r != "dòng cũ\n2026-11-30 14:05:09\ta.pdf\tP\tr\n" {
		t.Fatalf("lý do sai: %q", r)
	}
}

func TestCopyToPending_MissingSourceReturnsError(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "ok.pdf", "x")
	got, err := CopyToPending(dir, []PendingItem{
		{File: filepath.Join(dir, "missing.pdf"), PO: "P", Reason: "r"},
		{File: good, PO: "P", Reason: "r"},
	}, testNow)
	if err == nil {
		t.Fatal("phải trả lỗi")
	}
	if len(got) != 1 || filepath.Base(got[0]) != "ok.pdf" {
		t.Fatalf("got %v", got)
	}
	if readFile(t, got[0]) != "x" {
		t.Fatal("file còn lại phải được chép")
	}
	r := readFile(t, filepath.Join(dir, PendingDirName, ReasonFileName))
	if strings.Contains(r, "missing.pdf") || !strings.Contains(r, "ok.pdf") {
		t.Fatalf("lý do sai: %q", r)
	}
}
