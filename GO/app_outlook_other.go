//go:build !windows

package main

import "order-processor/internal/outlookintake"

// openOutlookMailbox: COM Outlook chỉ có trên Windows; bản build khác vẫn
// biên dịch được, tick chỉ báo lỗi ở LastError.
func openOutlookMailbox(string) (outlookintake.Mailbox, func(), error) {
	return nil, nil, errOutlookUnsupported
}

func listOutlookAccounts() ([]outlookintake.Account, error) {
	return nil, errOutlookUnsupported
}
