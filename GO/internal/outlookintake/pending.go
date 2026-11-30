// Package outlookintake gom các bước tự động nhận đơn từ Outlook.
package outlookintake

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// PendingDirName là thư mục chứa file có vấn đề, nằm trong thư mục đơn hàng.
	PendingDirName = "chờ xử lý"
	// ReasonFileName ghi nối tiếp lý do từng file bị đưa vào chờ xử lý.
	ReasonFileName = "_lý do.txt"
)

// PendingItem là một file có vấn đề kèm PO và lý do.
type PendingItem struct {
	File   string `json:"file"` // đường dẫn tuyệt đối file gốc
	PO     string `json:"po"`
	Reason string `json:"reason"`
}

// CopyToPending chép (không di chuyển) các file có vấn đề vào "chờ xử lý" và
// ghi nối tiếp từng lý do vào _lý do.txt. Mỗi file nguồn chỉ chép một lần dù có
// nhiều lý do. Lỗi từng file được gộp lại, file còn lại vẫn được xử lý.
func CopyToPending(orderDir string, items []PendingItem, now time.Time) ([]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	pendDir := filepath.Join(orderDir, PendingDirName)
	if err := os.MkdirAll(pendDir, 0o755); err != nil {
		return nil, err
	}

	stamp := now.Format("2006-01-02 15:04:05")
	copied := map[string]string{} // nguồn -> đích; "" nghĩa là chép lỗi
	var dests []string
	var errs []error
	var lines strings.Builder

	for _, it := range items {
		dest, seen := copied[it.File]
		if !seen {
			var err error
			dest, err = copyUnique(it.File, pendDir, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", it.File, err))
				dest = ""
			} else {
				dests = append(dests, dest)
			}
			copied[it.File] = dest
		}
		if dest == "" {
			continue // chép lỗi thì không ghi lý do cho file không tồn tại ở đích
		}
		fmt.Fprintf(&lines, "%s\t%s\t%s\t%s\n", stamp, filepath.Base(dest), it.PO, it.Reason)
	}

	if lines.Len() > 0 {
		f, err := os.OpenFile(filepath.Join(pendDir, ReasonFileName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			errs = append(errs, err)
		} else {
			if _, err := f.WriteString(lines.String()); err != nil {
				errs = append(errs, err)
			}
			if err := f.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return dests, errors.Join(errs...)
}

// copyUnique chép src vào dir; trùng tên thì thêm hậu tố giờ _HHmmss để không đè file cũ.
func copyUnique(src, dir string, now time.Time) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()

	base := filepath.Base(src)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	suffix := "_" + now.Format("150405")

	candidate := base
	for i := 0; ; i++ {
		dest := filepath.Join(dir, candidate)
		out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, cerr := io.Copy(out, in)
			if clerr := out.Close(); cerr == nil {
				cerr = clerr
			}
			if cerr != nil {
				os.Remove(dest)
				return "", cerr
			}
			return dest, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		// Vẫn trùng sau hậu tố giờ (cùng giây) thì đánh số thêm.
		candidate = stem + suffix + ext
		if i > 0 {
			candidate = fmt.Sprintf("%s%s_%d%s", stem, suffix, i+1, ext)
		}
	}
}
