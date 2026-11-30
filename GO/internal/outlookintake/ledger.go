package outlookintake

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

const (
	StateSaved   = "saved"
	StateRunning = "running"
	StateDone    = "done"
)

// doneRetention: lô đã xong giữ lại bấy lâu rồi mới bỏ, để sổ không phình mãi.
const doneRetention = 30 * 24 * time.Hour

// Batch là một lô file tải từ Outlook.
type Batch struct {
	ID      string    `json:"id"` // now.Format("20060102-150405")
	Created time.Time `json:"created"`
	State   string    `json:"state"`
	MailIDs []string  `json:"mailIds"` // EntryID
	Files   []string  `json:"files"`   // đường dẫn tuyệt đối
}

// Ledger là sổ lô lưu bằng file JSON; an toàn khi gọi đồng thời.
type Ledger struct {
	path    string
	mu      sync.Mutex
	batches []Batch
}

// OpenLedger mở sổ; file chưa có thì trả sổ rỗng.
func OpenLedger(path string) (*Ledger, error) {
	l := &Ledger{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &l.batches); err != nil {
			return nil, fmt.Errorf("đọc sổ lô %s: %w", path, err)
		}
	}
	return l, nil
}

// Add thêm lô, bỏ lô done quá 30 ngày rồi ghi đĩa ngay.
func (l *Ledger) Add(b Batch) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-doneRetention)
	kept := make([]Batch, 0, len(l.batches)+1)
	for _, old := range l.batches {
		if old.State == StateDone && old.Created.Before(cutoff) {
			continue
		}
		kept = append(kept, old)
	}
	l.batches = append(kept, b)
	return l.saveLocked()
}

// SetState đổi trạng thái lô; id lạ thì lỗi.
func (l *Ledger) SetState(id, state string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.batches {
		if l.batches[i].ID == id {
			l.batches[i].State = state
			return l.saveLocked()
		}
	}
	return fmt.Errorf("không có lô %q trong sổ", id)
}

// AppendFiles thêm file của một mail vào lô và ghi đĩa ngay — gọi trước khi
// mail bị đánh dấu đọc để app tắt giữa lần quét vẫn không mất dấu file.
func (l *Ledger) AppendFiles(id, mailID string, files []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.batches {
		if l.batches[i].ID == id {
			l.batches[i].MailIDs = append(l.batches[i].MailIDs, mailID)
			l.batches[i].Files = append(l.batches[i].Files, files...)
			return l.saveLocked()
		}
	}
	return fmt.Errorf("không có lô %q trong sổ", id)
}

// SetFiles thay danh sách mail/file của lô bằng kết quả cuối của lần quét
// (bỏ file đã bị xoá hoặc chưa rõ đã đọc), để khôi phục không chép thừa.
func (l *Ledger) SetFiles(id string, mailIDs, files []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.batches {
		if l.batches[i].ID == id {
			l.batches[i].MailIDs = append([]string(nil), mailIDs...)
			l.batches[i].Files = append([]string(nil), files...)
			return l.saveLocked()
		}
	}
	return fmt.Errorf("không có lô %q trong sổ", id)
}

// Stuck trả bản sao các lô chưa done (không chia sẻ slice với sổ).
func (l *Ledger) Stuck() []Batch {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Batch
	for _, b := range l.batches {
		if b.State == StateDone {
			continue
		}
		b.MailIDs = append([]string(nil), b.MailIDs...)
		b.Files = append([]string(nil), b.Files...)
		out = append(out, b)
	}
	return out
}

// saveLocked ghi file tạm rồi đổi tên để sập giữa chừng không để lại JSON dở.
func (l *Ledger) saveLocked() error {
	data, err := json.MarshalIndent(l.batches, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}
