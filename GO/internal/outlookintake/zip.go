package outlookintake

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Giới hạn để một file nén lỗi/độc (zip bomb) không làm đầy ổ đĩa.
const (
	maxZipEntryBytes = 200 << 20 // một file bên trong
	maxZipTotalBytes = 500 << 20 // cả file nén
)

// ZipProblem là một file nén không lấy được file đơn nào (hỏng, có mật
// khẩu, hoặc bên trong không có file hợp lệ). File nén được giữ nguyên trên
// đĩa để người gọi đưa vào "chờ xử lý" - không được nuốt im lặng.
type ZipProblem struct {
	File   string // đường dẫn tuyệt đối file .zip đã lưu
	Reason string
}

func isZip(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".zip")
}

// extractZip giải nén các file hợp lệ (valid) trong zipPath vào dir, đặt tên
// prefix + tên file gốc (bỏ thư mục con). Trả các file đã tạo. Lỗi khi đọc
// hoặc ghi giữa chừng thì xoá hết file đã tạo. Trả (nil, reason, nil) khi
// file nén đọc được nhưng không dùng được - lý do để báo người dùng.
func extractZip(zipPath, dir, prefix string, valid func(name string) bool) (files []string, problem string, err error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Sprintf("file nén hỏng, không mở được: %v", err), nil
	}
	defer r.Close()

	var total int64
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := zipEntryName(f)
		base := path.Base(name)
		// Rác macOS (__MACOSX/, ._file) đi kèm file thật, không phải đơn.
		if strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(base, "._") || !valid(base) {
			continue
		}
		if f.Flags&0x1 != 0 {
			removeAll(files)
			return nil, "file nén có mật khẩu, cần giải nén tay", nil
		}
		if f.UncompressedSize64 > maxZipEntryBytes {
			removeAll(files)
			return nil, fmt.Sprintf("file %s trong file nén quá lớn (%d MB)", base, f.UncompressedSize64>>20), nil
		}
		dst := uniquePath(dir, prefix+safeName(base))
		files = append(files, dst)
		n, werr := writeZipEntry(f, dst, maxZipTotalBytes-total)
		total += n
		if werr != nil {
			removeAll(files)
			var bad badZipEntry
			if errors.As(werr, &bad) {
				return nil, fmt.Sprintf("không giải nén được %s: %v", base, bad.err), nil
			}
			return nil, "", werr // lỗi ghi đĩa: để mail chưa đọc, lần sau thử lại
		}
	}
	if len(files) == 0 {
		return nil, "file nén không có file đơn hợp lệ (.pdf, .xlsx, .txt, .docx, .doc)", nil
	}
	return files, "", nil
}

// badZipEntry: dữ liệu trong file nén hỏng/quá giới hạn - lỗi của file, không
// phải của máy, thử lại cũng vậy.
type badZipEntry struct{ err error }

func (b badZipEntry) Error() string { return b.err.Error() }

func writeZipEntry(f *zip.File, dst string, budget int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, badZipEntry{err}
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	limit := int64(maxZipEntryBytes)
	if budget < limit {
		limit = budget
	}
	n, cerr := io.Copy(out, io.LimitReader(in, limit+1))
	if clerr := out.Close(); cerr == nil {
		cerr = clerr
	}
	if cerr != nil {
		// Lỗi đọc từ file nén (checksum, dữ liệu hỏng) khác lỗi ghi đĩa.
		var pe *os.PathError
		if errors.As(cerr, &pe) {
			return n, cerr
		}
		return n, badZipEntry{cerr}
	}
	if n > limit {
		return n, badZipEntry{fmt.Errorf("vượt giới hạn dung lượng giải nén")}
	}
	return n, nil
}

// zipEntryName trả tên file trong zip với dấu "/" chuẩn. Zip tạo bằng
// Windows Explorer không bật cờ UTF-8, tên tiếng Việt khi đó có thể bị lỗi
// font - chỉ ảnh hưởng tên file lưu ra, không ảnh hưởng nội dung đơn; ký tự
// không hợp lệ được thay để tên luôn tạo được.
func zipEntryName(f *zip.File) string {
	name := strings.ReplaceAll(f.Name, "\\", "/")
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "_")
	}
	return name
}
