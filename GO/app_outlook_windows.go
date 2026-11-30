//go:build windows

package main

import "order-processor/internal/outlookintake"

// openOutlookMailbox gắn vào Outlook bản cài máy cho một tick và chọn tài
// khoản nhận đơn. Lỗi Close (lời gọi COM còn kẹt) bỏ qua: tick sau mở phiên
// mới, goroutine kẹt tự chết theo app.
func openOutlookMailbox(account string) (outlookintake.Mailbox, func(), error) {
	mb, err := outlookintake.OpenOutlook()
	if err != nil {
		return nil, nil, err
	}
	if err := mb.SelectAccount(account); err != nil {
		_ = mb.Close()
		return nil, nil, err
	}
	return mb, func() { _ = mb.Close() }, nil
}

// listOutlookAccounts mở một phiên COM riêng chỉ để đọc danh sách tài khoản
// cho ô chọn trong Cài đặt; không đụng tới mail.
func listOutlookAccounts() ([]outlookintake.Account, error) {
	mb, err := outlookintake.OpenOutlook()
	if err != nil {
		return nil, err
	}
	defer func() { _ = mb.Close() }()
	return mb.Accounts()
}
