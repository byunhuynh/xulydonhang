package outlookintake

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// zipBytes dựng một file .zip trong bộ nhớ; tên kết thúc "/" là thư mục.
func zipBytes(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(entries[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func baseNames(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = filepath.Base(p)
	}
	sort.Strings(out)
	return out
}

func TestCollect_ExtractsOrderFilesFromZip(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails: []Mail{{EntryID: "M1", Subject: "Đơn tuần", Attachments: []Attachment{{1, "don hang.zip"}, {2, "PO 9.pdf"}}}},
		content: map[string]string{
			"M1/1": zipBytes(t, map[string]string{
				"PO 1.pdf":            "a",
				"thu muc/PO 2.pdf":    "b",
				"thu muc/":            "",
				"anh.png":             "c",
				"__MACOSX/._PO 1.pdf": "rac",
			}),
			"M1/2": "z",
		},
	}
	res, err := Collect(fb, dir, collectNow, isPDF, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := baseNames(res.Batch.Files), []string{"090703_PO 1.pdf", "090703_PO 2.pdf", "090703_PO 9.pdf"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("batch files = %v, want %v", got, want)
	}
	for _, f := range res.Batch.Files {
		if filepath.Base(f) == "090703_PO 2.pdf" {
			if b, _ := os.ReadFile(f); string(b) != "b" {
				t.Errorf("PO 2.pdf content = %q, want %q", b, "b")
			}
		}
	}
	if len(res.ZipProblems) != 0 || len(res.NoAttachment) != 0 {
		t.Fatalf("unexpected problems %v / no-attachment %v", res.ZipProblems, res.NoAttachment)
	}
	// Không để lại file .zip trong thư mục Outlook khi đã giải nén được.
	zips, _ := filepath.Glob(filepath.Join(dir, "Outlook", "*", "*.zip"))
	if len(zips) != 0 {
		t.Fatalf("zip left on disk: %v", zips)
	}
	if !reflect.DeepEqual(fb.markedRead, []string{"M1"}) {
		t.Fatalf("markedRead = %v", fb.markedRead)
	}
}

func TestCollect_BadZipIsKeptAsProblemAndMailMarkedRead(t *testing.T) {
	cases := map[string]string{
		"corrupt": "day khong phai file zip",
		"no pdf":  zipBytes(t, map[string]string{"anh.png": "c"}),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			fb := &fakeMailbox{
				mails:   []Mail{{EntryID: "M1", Subject: "Đơn", Attachments: []Attachment{{1, "don.zip"}}}},
				content: map[string]string{"M1/1": content},
			}
			res, err := Collect(fb, dir, collectNow, isPDF, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Batch.Files) != 0 || len(res.NoAttachment) != 0 {
				t.Fatalf("files %v / no-attachment %v, want none", res.Batch.Files, res.NoAttachment)
			}
			if len(res.ZipProblems) != 1 || res.ZipProblems[0].Reason == "" {
				t.Fatalf("ZipProblems = %+v, want one with a reason", res.ZipProblems)
			}
			if _, err := os.Stat(res.ZipProblems[0].File); err != nil {
				t.Fatalf("problem zip must stay on disk: %v", err)
			}
			if !reflect.DeepEqual(fb.markedRead, []string{"M1"}) {
				t.Fatalf("markedRead = %v", fb.markedRead)
			}
		})
	}
}

func TestCollect_ZipFilesRemovedWhenMarkReadFails(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeMailbox{
		mails: []Mail{{EntryID: "M1", Subject: "Đơn", Attachments: []Attachment{{1, "a.zip"}, {2, "b.zip"}}}},
		content: map[string]string{
			"M1/1": zipBytes(t, map[string]string{"PO 1.pdf": "a"}),
			"M1/2": "hong",
		},
		failMark: map[string]bool{"M1": true},
	}
	res, _ := Collect(fb, dir, collectNow, isPDF, nil)
	if len(res.Batch.Files) != 0 || len(res.ZipProblems) != 0 || len(res.Errors) != 1 {
		t.Fatalf("got files %v problems %v errors %v", res.Batch.Files, res.ZipProblems, res.Errors)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "Outlook", "*", "*"))
	if len(left) != 0 {
		t.Fatalf("files left behind for an unread mail: %v", left)
	}
}

func TestCollect_EncryptedZipIsAProblem(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	fw, _ := w.CreateHeader(&zip.FileHeader{Name: "PO 1.pdf", Method: zip.Store, Flags: 0x1})
	fw.Write([]byte("ma hoa"))
	w.Close()

	dir := t.TempDir()
	fb := &fakeMailbox{
		mails:   []Mail{{EntryID: "M1", Subject: "Đơn", Attachments: []Attachment{{1, "don.zip"}}}},
		content: map[string]string{"M1/1": buf.String()},
	}
	res, _ := Collect(fb, dir, collectNow, isPDF, nil)
	if len(res.ZipProblems) != 1 || len(res.Batch.Files) != 0 {
		t.Fatalf("ZipProblems %+v files %v, want the zip reported as a problem", res.ZipProblems, res.Batch.Files)
	}
}
