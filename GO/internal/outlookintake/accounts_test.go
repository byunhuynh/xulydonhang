package outlookintake

import (
	"strings"
	"testing"
)

func TestChooseAccount(t *testing.T) {
	two := []Account{
		{Name: "Cá nhân", Email: "canhan@example.com"},
		{Name: "Đơn hàng", Email: "Donhang@Example.com"},
	}
	cases := []struct {
		name     string
		accounts []Account
		want     string
		idx      int
		errHas   string
	}{
		{"không có tài khoản → mặc định", nil, "", -1, ""},
		{"một tài khoản, chưa chọn → lấy nó", two[:1], "", 0, ""},
		{"hai tài khoản, chưa chọn → lỗi", two, "  ", -1, "chọn tài khoản"},
		{"khớp email không phân biệt hoa thường", two, "donhang@example.com", 1, ""},
		{"khớp tên hiển thị", two, "Cá nhân", 0, ""},
		{"đã chọn nhưng không còn → lỗi, không về mặc định", two, "cu@example.com", -1, "không thấy"},
		{"đã chọn, Outlook không liệt kê gì → lỗi", nil, "donhang@example.com", -1, "không thấy"},
	}
	for _, c := range cases {
		idx, err := ChooseAccount(c.accounts, c.want)
		if idx != c.idx {
			t.Errorf("%s: idx = %d, want %d", c.name, idx, c.idx)
		}
		if c.errHas == "" && err != nil {
			t.Errorf("%s: lỗi không mong muốn: %v", c.name, err)
		}
		if c.errHas != "" && (err == nil || !strings.Contains(err.Error(), c.errHas)) {
			t.Errorf("%s: err = %v, want chứa %q", c.name, err, c.errHas)
		}
	}
}

func TestAccountKey(t *testing.T) {
	if k := (Account{Name: "A", Email: " a@x.com "}).Key(); k != "a@x.com" {
		t.Errorf("Key = %q, want email", k)
	}
	if k := (Account{Name: "Chỉ tên"}).Key(); k != "Chỉ tên" {
		t.Errorf("Key = %q, want tên khi thiếu email", k)
	}
}
