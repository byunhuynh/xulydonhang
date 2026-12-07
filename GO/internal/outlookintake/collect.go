package outlookintake

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CollectResult là kết quả một lần thu mail.
type CollectResult struct {
	Batch        Batch    // Files rỗng = không có gì để chạy; State = StateSaved
	NoAttachment []Mail   // đã đánh dấu đọc, chỉ để ghi log
	Errors       []string // mỗi mail lỗi một dòng; mail đó không (hoặc chưa chắc) được đánh dấu đọc
	// Uncertain: đường dẫn tuyệt đối các file đã lưu của mail mà MarkRead quá
	// giờ (ErrMailboxTimeout). Lời gọi COM có thể vẫn chạy xong và đánh dấu
	// đọc, nên file được GIỮ trên đĩa nhưng không vào Batch.Files.
	Uncertain []string
	// ZipProblems: file .zip đính kèm không lấy được file đơn nào. File nén
	// được giữ trên đĩa (không vào Batch.Files) để người gọi đưa vào chờ xử
	// lý; mail vẫn được đánh dấu đọc như thường.
	ZipProblems []ZipProblem
}

// safeName thay ký tự cấm của Windows để tên file luôn tạo được.
func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
}

// uniquePath chọn đường dẫn chưa có trên đĩa: thêm _2, _3… trước đuôi để
// hai mail cùng tên file trong cùng một giây không đè nhau.
func uniquePath(dir, base string) string {
	p := filepath.Join(dir, base)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 2; ; n++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, n, ext))
	}
}

func removeAll(paths []string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

// BatchID là mã lô Collect gán cho lần quét lúc now.
func BatchID(now time.Time) string { return now.Format("20060102-150405") }

// Collect lưu file hợp lệ của các mail chưa đọc vào orderDir/Outlook/<ngày>/
// (file .zip được giải nén, chỉ lấy file hợp lệ bên trong - xem extractZip)
// rồi đánh dấu đọc từng mail ngay sau khi file của mail đó đã lưu xong.
// Lưu hoặc đánh dấu hỏng thì xoá file dở của mail đó và để mail chưa đọc,
// lần sau thử lại mà không sinh file trùng; riêng MarkRead quá giờ thì giữ
// file và báo ở Uncertain. error chỉ khi ListUnread lỗi.
//
// onSaved (nil = bỏ qua) được gọi khi mọi file của một mail đã lưu xong và
// TRƯỚC MarkRead, để người gọi ghi sổ trước khi mail thành "đã đọc": app tắt
// giữa chừng thì sổ vẫn biết file nào đã tải. onSaved lỗi thì xử lý như lưu
// hỏng — xoá file, để mail chưa đọc.
func Collect(mb Mailbox, orderDir string, now time.Time, valid func(name string) bool, onSaved func(mailID string, files []string) error) (CollectResult, error) {
	res := CollectResult{Batch: Batch{
		ID:      BatchID(now),
		Created: now,
		State:   StateSaved,
	}}
	mails, err := mb.ListUnread()
	if err != nil {
		return res, err
	}
	dir := filepath.Join(orderDir, "Outlook", now.Format("2006-01-02"))
	prefix := now.Format("150405") + "_"

	for _, m := range mails {
		var saved []string
		var problems []ZipProblem // file .zip giữ lại để đưa vào chờ xử lý
		var failure error
		// cleanup xoá mọi file của mail này, kể cả file nén giữ lại.
		cleanup := func() {
			removeAll(saved)
			for _, pr := range problems {
				_ = os.Remove(pr.File)
			}
		}
		for _, a := range m.Attachments {
			zipped := isZip(a.FileName)
			if !zipped && !valid(a.FileName) {
				continue
			}
			if failure = os.MkdirAll(dir, 0o755); failure != nil {
				break
			}
			dst := uniquePath(dir, prefix+safeName(a.FileName))
			if !zipped {
				// thêm dst trước khi lưu: file ghi dở cũng phải bị xoá khi lỗi
				saved = append(saved, dst)
				if failure = mb.SaveAttachment(m.EntryID, a.Index, dst); failure != nil {
					break
				}
				continue
			}
			// File nén: lưu, giải nén file đơn bên trong, rồi bỏ file nén.
			if failure = mb.SaveAttachment(m.EntryID, a.Index, dst); failure != nil {
				_ = os.Remove(dst)
				break
			}
			inner, problem, err := extractZip(dst, dir, prefix, valid)
			if err != nil {
				_ = os.Remove(dst)
				failure = fmt.Errorf("giải nén %s: %w", a.FileName, err)
				break
			}
			if problem != "" {
				problems = append(problems, ZipProblem{File: dst, Reason: problem})
				continue
			}
			_ = os.Remove(dst)
			saved = append(saved, inner...)
		}
		if failure != nil {
			cleanup()
			res.Errors = append(res.Errors, fmt.Sprintf("%s: lưu file đính kèm lỗi: %v", m.Subject, failure))
			continue
		}
		if onSaved != nil && len(saved) > 0 {
			if err := onSaved(m.EntryID, saved); err != nil {
				cleanup()
				res.Errors = append(res.Errors, fmt.Sprintf("%s: ghi sổ lô lỗi, để mail chưa đọc: %v", m.Subject, err))
				continue
			}
		}
		if err := mb.MarkRead(m.EntryID); err != nil {
			if errors.Is(err, ErrMailboxTimeout) {
				// Không xoá: nếu mail rốt cuộc vẫn bị đánh dấu đọc thì file này là bản duy nhất.
				res.Uncertain = append(res.Uncertain, saved...)
				for _, pr := range problems {
					res.Uncertain = append(res.Uncertain, pr.File)
				}
				res.Errors = append(res.Errors, fmt.Sprintf("%s: đánh dấu đã đọc quá giờ, chưa rõ đã đọc chưa — giữ file để kiểm tra: %v", m.Subject, err))
				continue
			}
			cleanup()
			res.Errors = append(res.Errors, fmt.Sprintf("%s: đánh dấu đã đọc lỗi: %v", m.Subject, err))
			continue
		}
		res.ZipProblems = append(res.ZipProblems, problems...)
		if len(saved) == 0 && len(problems) > 0 {
			continue // file nén lỗi đã được báo qua ZipProblems
		}
		if len(saved) == 0 {
			res.NoAttachment = append(res.NoAttachment, m)
			continue
		}
		res.Batch.MailIDs = append(res.Batch.MailIDs, m.EntryID)
		res.Batch.Files = append(res.Batch.Files, saved...)
	}
	return res, nil
}
