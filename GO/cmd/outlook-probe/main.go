//go:build windows

// Command outlook-probe liệt kê tài khoản Outlook và mail chưa đọc trong Hộp
// thư đến của một tài khoản, để thử lớp COM trên máy thật. Chỉ ĐỌC: không lưu
// đính kèm, không đánh dấu đã đọc.
//
//	go run ./cmd/outlook-probe                         # liệt kê tài khoản
//	go run ./cmd/outlook-probe -account don@congty.vn  # mail chưa đọc của tài khoản đó
package main

import (
	"flag"
	"fmt"
	"log"
	"strings"

	"order-processor/internal/outlookintake"
)

func main() {
	account := flag.String("account", "", "địa chỉ mail hoặc tên hiển thị của tài khoản cần đọc")
	flag.Parse()

	mb, err := outlookintake.OpenOutlook()
	if err != nil {
		log.Fatal(err)
	}
	defer mb.Close()

	accounts, err := mb.Accounts()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Tài khoản trong Outlook:")
	for _, a := range accounts {
		fmt.Printf("  - %s <%s>\n", a.Name, a.Email)
	}

	if err := mb.SelectAccount(*account); err != nil {
		log.Fatal(err)
	}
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
