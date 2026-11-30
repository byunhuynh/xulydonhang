package outlookintake

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLedger_RoundTripAcrossReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "outlook-intake.json")
	l, err := OpenLedger(p)
	if err != nil {
		t.Fatal(err)
	}
	b := Batch{ID: "20261130-101500", Created: time.Now(), State: StateSaved, MailIDs: []string{"m1"}, Files: []string{"/a/b.pdf"}}
	if err := l.Add(b); err != nil {
		t.Fatal(err)
	}
	if err := l.SetState(b.ID, StateRunning); err != nil {
		t.Fatal(err)
	}
	l2, err := OpenLedger(p)
	if err != nil {
		t.Fatal(err)
	}
	st := l2.Stuck()
	if len(st) != 1 || st[0].ID != b.ID || st[0].State != StateRunning || st[0].MailIDs[0] != "m1" || st[0].Files[0] != "/a/b.pdf" {
		t.Fatalf("stuck = %+v", st)
	}
}

func TestLedger_DoneIsNotStuck(t *testing.T) {
	l, _ := OpenLedger(filepath.Join(t.TempDir(), "l.json"))
	_ = l.Add(Batch{ID: "x", Created: time.Now(), State: StateSaved})
	_ = l.SetState("x", StateDone)
	if st := l.Stuck(); len(st) != 0 {
		t.Fatalf("stuck = %+v", st)
	}
}

func TestLedger_PrunesOldDone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l.json")
	l, _ := OpenLedger(p)
	old := time.Now().Add(-31 * 24 * time.Hour)
	_ = l.Add(Batch{ID: "oldDone", Created: old, State: StateDone})
	_ = l.Add(Batch{ID: "oldSaved", Created: old, State: StateSaved})
	_ = l.Add(Batch{ID: "new", Created: time.Now(), State: StateSaved})
	l2, _ := OpenLedger(p)
	ids := map[string]bool{}
	for _, b := range l2.Stuck() {
		ids[b.ID] = true
	}
	if ids["oldDone"] || !ids["oldSaved"] || !ids["new"] {
		t.Fatalf("ids = %v", ids)
	}
	if len(l2.batches) != 2 {
		t.Fatalf("batches = %d", len(l2.batches))
	}
}

func TestLedger_UnknownIDErrors(t *testing.T) {
	l, _ := OpenLedger(filepath.Join(t.TempDir(), "l.json"))
	if err := l.SetState("nope", StateDone); err == nil {
		t.Fatal("want error")
	}
}

func TestLedger_MissingFileIsEmpty(t *testing.T) {
	l, err := OpenLedger(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(l.Stuck()) != 0 {
		t.Fatalf("err=%v stuck=%v", err, l.Stuck())
	}
}

func TestLedger_AppendFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "outlook-intake.json")
	l, _ := OpenLedger(p)
	if err := l.Add(Batch{ID: "b", Created: time.Now(), State: StateSaved}); err != nil {
		t.Fatal(err)
	}
	if err := l.AppendFiles("b", "m1", []string{"/x/1.pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := l.AppendFiles("b", "m2", []string{"/x/2.pdf", "/x/3.pdf"}); err != nil {
		t.Fatal(err)
	}
	l2, err := OpenLedger(p)
	if err != nil {
		t.Fatal(err)
	}
	st := l2.Stuck()
	if len(st) != 1 || !reflect.DeepEqual(st[0].MailIDs, []string{"m1", "m2"}) || !reflect.DeepEqual(st[0].Files, []string{"/x/1.pdf", "/x/2.pdf", "/x/3.pdf"}) {
		t.Fatalf("stuck = %+v", st)
	}
	if err := l.AppendFiles("lạ", "m", []string{"/y.pdf"}); err == nil {
		t.Fatal("id lạ phải lỗi")
	}
}

func TestLedger_SetFilesReplacesAndPersists(t *testing.T) {
	p := filepath.Join(t.TempDir(), "outlook-intake.json")
	l, _ := OpenLedger(p)
	_ = l.Add(Batch{ID: "b", Created: time.Now(), State: StateSaved, MailIDs: []string{"m1", "m2"}, Files: []string{"/1", "/2"}})
	if err := l.SetFiles("b", []string{"m2"}, []string{"/2"}); err != nil {
		t.Fatal(err)
	}
	l2, _ := OpenLedger(p)
	st := l2.Stuck()
	if len(st) != 1 || !reflect.DeepEqual(st[0].MailIDs, []string{"m2"}) || !reflect.DeepEqual(st[0].Files, []string{"/2"}) {
		t.Fatalf("stuck = %+v", st)
	}
	if err := l.SetFiles("lạ", nil, nil); err == nil {
		t.Fatal("id lạ phải lỗi")
	}
}
