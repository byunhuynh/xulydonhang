package outlookintake

import "time"

// Attachment là một file đính kèm; Index theo Outlook (1-based).
type Attachment struct {
	Index    int
	FileName string
}

// Mail là một thư chưa đọc.
type Mail struct {
	EntryID     string
	Subject     string
	Sender      string
	Received    time.Time
	Attachments []Attachment
}

// Mailbox che lớp COM Outlook để Collect test được bằng bản giả.
type Mailbox interface {
	ListUnread() ([]Mail, error)
	SaveAttachment(entryID string, index int, dst string) error
	MarkRead(entryID string) error
}
