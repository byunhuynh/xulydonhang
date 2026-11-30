package outlookintake

import (
	"path/filepath"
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
