package outlookintake

import (
	"fmt"
	"strings"
)

// Account là một tài khoản mail đăng nhập trong Outlook (Session.Accounts).
type Account struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Key là giá trị lưu trong cài đặt để nhận lại tài khoản: ưu tiên địa chỉ
// mail vì tên hiển thị có thể trùng giữa hai tài khoản.
func (a Account) Key() string {
	if strings.TrimSpace(a.Email) != "" {
		return strings.TrimSpace(a.Email)
	}
	return strings.TrimSpace(a.Name)
}

// ChooseAccount chọn tài khoản để đọc Hộp thư đến. Trả -1 (không lỗi) nghĩa
// là dùng hộp thư mặc định — chỉ khi Outlook không liệt kê tài khoản nào.
//
// Có từ hai tài khoản trở lên mà chưa chọn thì BÁO LỖI thay vì lấy mặc định:
// tự động đánh dấu đọc + gửi Zalo, đọc nhầm hộp thư là làm hỏng mail của
// tài khoản kia. Tài khoản đã chọn không còn trong Outlook cũng báo lỗi, không
// lặng lẽ quay về mặc định.
func ChooseAccount(accounts []Account, want string) (int, error) {
	want = strings.TrimSpace(want)
	if want == "" {
		switch len(accounts) {
		case 0:
			return -1, nil
		case 1:
			return 0, nil
		}
		return -1, fmt.Errorf("Outlook đang có %d tài khoản (%s) — chọn tài khoản nhận đơn trong Cài đặt › Outlook", len(accounts), accountList(accounts))
	}
	for i, a := range accounts {
		if strings.EqualFold(strings.TrimSpace(a.Email), want) || strings.EqualFold(strings.TrimSpace(a.Name), want) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("không thấy tài khoản %q trong Outlook (đang có: %s) — chọn lại trong Cài đặt › Outlook", want, accountList(accounts))
}

func accountList(accounts []Account) string {
	if len(accounts) == 0 {
		return "không có"
	}
	keys := make([]string, len(accounts))
	for i, a := range accounts {
		keys[i] = a.Key()
	}
	return strings.Join(keys, ", ")
}
