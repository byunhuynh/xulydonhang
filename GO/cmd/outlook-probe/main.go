//go:build windows

// Command outlook-probe liệt kê mail chưa đọc trong Inbox Outlook bản cài máy,
// để thử lớp COM trên máy thật. Chỉ ĐỌC: không lưu đính kèm, không đánh dấu đã đọc.
//
//	go run ./cmd/outlook-probe
package main

import (
	"fmt"
	"log"
	"strings"

	"order-processor/internal/outlookintake"
)

func main() {
	mb, err := outlookintake.OpenOutlook()
	if err != nil {
		log.Fatal(err)
	}
	defer mb.Close()

	mails, err := mb.ListUnread()
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range mails {
		names := make([]string, 0, len(m.Attachments))
		for _, a := range m.Attachments {
			names = append(names, a.FileName)
		}
		fmt.Printf("%s | %s | %s | %s\n",
			m.Received.Format("2006-01-02 15:04:05"), m.Sender, m.Subject, strings.Join(names, ", "))
	}
	fmt.Printf("Tổng: %d mail chưa đọc\n", len(mails))
}
