package outlookintake

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testTimeout = 100 * time.Millisecond

func startWorker(t *testing.T) (*callWorker, *atomic.Int32) {
	t.Helper()
	w := &callWorker{}
	var cleaned atomic.Int32
	if err := w.start(testTimeout, func() error { return nil }, func() { cleaned.Add(1) }); err != nil {
		t.Fatalf("start: %v", err)
	}
	return w, &cleaned
}

func TestWorkerDoRunsAndReturnsError(t *testing.T) {
	w, cleaned := startWorker(t)
	want := errors.New("boom")
	if err := w.do(func() error { return want }); err != want {
		t.Fatalf("do = %v, want %v", err, want)
	}
	if err := w.do(func() error { return nil }); err != nil {
		t.Fatalf("do = %v, want nil", err)
	}
	if err := w.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if cleaned.Load() != 1 {
		t.Fatalf("cleanup chạy %d lần, want 1", cleaned.Load())
	}
	if err := w.close(); err != nil {
		t.Fatalf("close lần 2: %v", err)
	}
	if err := w.do(func() error { return nil }); err != ErrMailboxClosed {
		t.Fatalf("do sau close = %v, want ErrMailboxClosed", err)
	}
}

func TestWorkerDoRecoversPanic(t *testing.T) {
	w, _ := startWorker(t)
	defer w.close()
	err := w.do(func() error { panic("hỏng") })
	if err == nil || !strings.Contains(err.Error(), "hỏng") {
		t.Fatalf("do = %v, want lỗi chứa panic", err)
	}
	if err := w.do(func() error { return nil }); err != nil {
		t.Fatalf("worker phải sống sau panic: %v", err)
	}
}

func TestWorkerTimeoutThenBusyThenRecovers(t *testing.T) {
	w, cleaned := startWorker(t)
	release := make(chan struct{})

	start := time.Now()
	err := w.do(func() error { <-release; return nil })
	if err != ErrMailboxTimeout {
		t.Fatalf("do kẹt = %v, want ErrMailboxTimeout", err)
	}
	if d := time.Since(start); d > 5*testTimeout {
		t.Fatalf("do chờ %v, quá lâu", d)
	}

	// Lời gọi kế tiếp phải báo bận ngay, không chờ.
	start = time.Now()
	if err := w.do(func() error { return nil }); err != ErrMailboxBusy {
		t.Fatalf("do khi kẹt = %v, want ErrMailboxBusy", err)
	}
	if d := time.Since(start); d > testTimeout/2 {
		t.Fatalf("do khi kẹt chờ %v, phải trả ngay", d)
	}

	// Close khi còn kẹt: trả lỗi sau thời gian giới hạn, không treo.
	start = time.Now()
	if err := w.close(); !errors.Is(err, ErrMailboxTimeout) {
		t.Fatalf("close khi kẹt = %v, want ErrMailboxTimeout", err)
	}
	if d := time.Since(start); d > 5*testTimeout {
		t.Fatalf("close chờ %v, quá lâu", d)
	}

	// Lời gọi kẹt xong → goroutine tự dừng và dọn.
	close(release)
	select {
	case <-w.done:
	case <-time.After(time.Second):
		t.Fatal("goroutine không dừng sau khi lời gọi kẹt xong")
	}
	if cleaned.Load() != 1 {
		t.Fatalf("cleanup chạy %d lần, want 1", cleaned.Load())
	}
}

func TestWorkerBusyClearsAfterSlowCallFinishes(t *testing.T) {
	w, _ := startWorker(t)
	defer w.close()
	release := make(chan struct{})
	if err := w.do(func() error { <-release; return nil }); err != ErrMailboxTimeout {
		t.Fatalf("do kẹt = %v", err)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for {
		err := w.do(func() error { return nil })
		if err == nil {
			return
		}
		if err != ErrMailboxBusy || time.Now().After(deadline) {
			t.Fatalf("do sau khi hết kẹt = %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWorkerStartInitError(t *testing.T) {
	w := &callWorker{}
	cleaned := false
	want := errors.New("không mở được")
	if err := w.start(testTimeout, func() error { return want }, func() { cleaned = true }); err != want {
		t.Fatalf("start = %v, want %v", err, want)
	}
	<-w.done
	if cleaned {
		t.Fatal("cleanup không được chạy khi init lỗi")
	}
}

func TestWorkerStartInitTimeoutCleansUpLater(t *testing.T) {
	w := &callWorker{}
	release := make(chan struct{})
	var cleaned atomic.Int32
	err := w.start(testTimeout, func() error { <-release; return nil }, func() { cleaned.Add(1) })
	if !errors.Is(err, ErrMailboxTimeout) {
		t.Fatalf("start = %v, want ErrMailboxTimeout", err)
	}
	close(release)
	select {
	case <-w.done:
	case <-time.After(time.Second):
		t.Fatal("goroutine không dừng sau init muộn")
	}
	if cleaned.Load() != 1 {
		t.Fatalf("init muộn thành công phải được dọn, cleanup = %d", cleaned.Load())
	}
}
