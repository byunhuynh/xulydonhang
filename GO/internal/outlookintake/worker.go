package outlookintake

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
)

// comCallTimeout giới hạn mỗi lời gọi Outlook: hộp thoại bảo mật hay Outlook
// bận có thể chặn COM vô hạn, không được để tự động treo im lặng.
const comCallTimeout = 60 * time.Second

var (
	ErrMailboxClosed  = errors.New("outlook: mailbox đã đóng")
	ErrMailboxBusy    = errors.New("outlook: lời gọi trước còn kẹt (Outlook đang bận hoặc hiện hộp thoại)")
	ErrMailboxTimeout = errors.New("outlook: quá thời gian chờ Outlook trả lời")
)

// callWorker chạy mọi việc trên một goroutine khoá luồng OS (COM STA cần
// đúng một luồng). Tách khỏi COM để test được cơ chế timeout/đóng.
type callWorker struct {
	calls   chan func()
	quit    chan struct{}
	done    chan struct{}
	timeout time.Duration

	mu     sync.Mutex
	closed bool
	busy   bool // có lời gọi chưa xong (kể cả đã timeout phía người gọi)
}

// start chạy init trên goroutine worker rồi vào vòng nhận việc.
// init lỗi thì tự dọn phần của nó; cleanup chỉ chạy khi init thành công.
func (w *callWorker) start(timeout time.Duration, init func() error, cleanup func()) error {
	w.calls = make(chan func())
	w.quit = make(chan struct{})
	w.done = make(chan struct{})
	w.timeout = timeout
	initErr := make(chan error, 1) // có đệm: init xong muộn vẫn gửi được rồi đi tiếp

	go func() {
		defer close(w.done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := safeCall(init); err != nil {
			initErr <- err
			return
		}
		initErr <- nil
		defer cleanup()
		for {
			select {
			case f := <-w.calls:
				f()
			case <-w.quit:
				return
			}
		}
	}()

	select {
	case err := <-initErr:
		return err
	case <-time.After(timeout):
		// Đánh dấu đóng: nếu init xong muộn, goroutine thấy quit rồi tự dọn.
		w.mu.Lock()
		w.closed = true
		close(w.quit)
		w.mu.Unlock()
		return fmt.Errorf("outlook: mở Outlook quá %v: %w", timeout, ErrMailboxTimeout)
	}
}

// safeCall đổi panic thành error để goroutine worker không chết.
func safeCall(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("outlook: panic: %v", r)
		}
	}()
	return f()
}

// do chạy f trên goroutine worker, chờ tối đa timeout. Hết giờ thì trả lỗi
// ngay, f tự chạy nốt; trong lúc đó mọi lời gọi khác báo ErrMailboxBusy.
func (w *callWorker) do(f func() error) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrMailboxClosed
	}
	if w.busy {
		w.mu.Unlock()
		return ErrMailboxBusy
	}
	w.busy = true
	w.mu.Unlock()

	res := make(chan error, 1)
	job := func() {
		err := safeCall(f)
		w.mu.Lock()
		w.busy = false
		w.mu.Unlock()
		res <- err
	}

	timer := time.NewTimer(w.timeout)
	defer timer.Stop()
	select {
	case w.calls <- job:
	case <-w.quit:
		w.clearBusy()
		return ErrMailboxClosed
	case <-timer.C:
		w.clearBusy()
		return ErrMailboxTimeout
	}
	select {
	case err := <-res:
		return err
	case <-timer.C:
		return ErrMailboxTimeout
	}
}

func (w *callWorker) clearBusy() {
	w.mu.Lock()
	w.busy = false
	w.mu.Unlock()
}

// close báo worker dừng và chờ có giới hạn; gọi nhiều lần vô hại.
func (w *callWorker) close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.quit)
	}
	w.mu.Unlock()
	select {
	case <-w.done:
		return nil
	case <-time.After(w.timeout):
		return fmt.Errorf("outlook: goroutine COM chưa dừng sau %v (lời gọi còn kẹt): %w", w.timeout, ErrMailboxTimeout)
	}
}
