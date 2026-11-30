//go:build windows

package main

import "order-processor/internal/outlookintake"

// openOutlookMailbox gắn vào Outlook bản cài máy cho một tick. Lỗi Close
// (lời gọi COM còn kẹt) bỏ qua: tick sau mở phiên mới, goroutine kẹt tự
// chết theo app.
func openOutlookMailbox() (outlookintake.Mailbox, func(), error) {
	mb, err := outlookintake.OpenOutlook()
	if err != nil {
		return nil, nil, err
	}
	return mb, func() { _ = mb.Close() }, nil
}
