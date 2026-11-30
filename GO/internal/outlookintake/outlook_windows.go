//go:build windows

package outlookintake

import (
	"errors"
	"fmt"
	"sync"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// olFolderInbox và olMail theo enum của Outlook Object Model.
const (
	olFolderInbox = 6
	olMail        = 43
)

// listUnreadBudget: ListUnread ngừng duyệt sau chừng này, phải nhỏ hơn
// comCallTimeout để lần quét luôn xong thay vì quá giờ rồi kẹt "bận".
const listUnreadBudget = 30 * time.Second

// COMMailbox nói chuyện với Outlook bản cài máy qua COM.
// COM theo mô hình STA: mọi lời gọi chạy trên một goroutine khoá luồng
// (callWorker), có timeout để hộp thoại bảo mật không treo cả app.
type COMMailbox struct {
	w callWorker

	skipMu      sync.Mutex
	lastSkipped []string

	// Chỉ được chạm từ goroutine COM.
	app *ole.IDispatch
	ns  *ole.IDispatch
	// store/storeID: kho mail của tài khoản đã chọn (SelectAccount); nil thì
	// dùng hộp thư mặc định của Outlook.
	store   *ole.IDispatch
	storeID string
}

// OpenOutlook gắn vào Outlook đang chạy; chưa chạy thì khởi động nó.
func OpenOutlook() (*COMMailbox, error) {
	m := &COMMailbox{}
	if err := m.w.start(comCallTimeout, m.initCOM, m.cleanupCOM); err != nil {
		return nil, err
	}
	return m, nil
}

// initCOM chạy trên goroutine COM; lỗi thì tự dọn sạch phần đã mở.
func (m *COMMailbox) initCOM() error {
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		// S_FALSE (đã init trên luồng này) vẫn coi là dùng được.
		var oe *ole.OleError
		if !errors.As(err, &oe) || oe.Code() != 1 {
			return fmt.Errorf("outlook: CoInitializeEx: %w", err)
		}
	}
	if err := m.attach(); err != nil {
		m.cleanupCOM()
		return err
	}
	return nil
}

func (m *COMMailbox) cleanupCOM() {
	m.releaseApp()
	ole.CoUninitialize()
}

// attach lấy Outlook.Application và Namespace MAPI.
func (m *COMMailbox) attach() error {
	unk, err := oleutil.GetActiveObject("Outlook.Application")
	if err != nil {
		// Outlook chưa mở (hoặc chưa đăng ký ROT) → tạo mới.
		unk, err = oleutil.CreateObject("Outlook.Application")
		if err != nil {
			return fmt.Errorf("outlook: không mở được Outlook.Application: %w", err)
		}
	}
	app, err := unk.QueryInterface(ole.IID_IDispatch)
	unk.Release()
	if err != nil {
		return fmt.Errorf("outlook: QueryInterface IDispatch: %w", err)
	}
	m.app = app

	ns, err := callDisp(app, "GetNamespace", "MAPI")
	if err != nil {
		return fmt.Errorf("outlook: GetNamespace(MAPI): %w", err)
	}
	m.ns = ns
	return nil
}

func (m *COMMailbox) releaseApp() {
	if m.store != nil {
		m.store.Release()
		m.store = nil
	}
	if m.ns != nil {
		m.ns.Release()
		m.ns = nil
	}
	if m.app != nil {
		m.app.Release()
		m.app = nil
	}
}

func (m *COMMailbox) do(f func() error) error { return m.w.do(f) }

// Close dừng goroutine COM và CoUninitialize. Gọi nhiều lần vô hại; nếu một
// lời gọi còn kẹt trong Outlook thì chờ có giới hạn rồi trả lỗi, không treo.
func (m *COMMailbox) Close() error { return m.w.close() }

// Accounts liệt kê các tài khoản đang đăng nhập trong Outlook.
func (m *COMMailbox) Accounts() ([]Account, error) {
	var out []Account
	err := m.do(func() error {
		accs, err := m.readAccounts()
		out = accs
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// readAccounts chạy trên goroutine COM. Thứ tự giữ đúng Session.Accounts để
// SelectAccount lấy lại được bằng chỉ số.
func (m *COMMailbox) readAccounts() ([]Account, error) {
	accs, err := getDisp(m.ns, "Accounts")
	if err != nil {
		return nil, fmt.Errorf("outlook: Session.Accounts: %w", err)
	}
	defer accs.Release()
	n, err := getInt(accs, "Count")
	if err != nil {
		return nil, fmt.Errorf("outlook: Accounts.Count: %w", err)
	}
	out := make([]Account, 0, n)
	for i := 1; i <= n; i++ {
		acc, err := callDisp(accs, "Item", i)
		if err != nil {
			return nil, fmt.Errorf("outlook: Accounts.Item(%d): %w", i, err)
		}
		var a Account
		a.Name, err = getString(acc, "DisplayName")
		if err == nil {
			// SmtpAddress có thể rỗng/lỗi với vài loại tài khoản: vẫn nhận
			// được qua tên hiển thị.
			a.Email, _ = getString(acc, "SmtpAddress")
		}
		acc.Release()
		if err != nil {
			return nil, fmt.Errorf("outlook: Account(%d).DisplayName: %w", i, err)
		}
		out = append(out, a)
	}
	return out, nil
}

// SelectAccount chọn tài khoản mà ListUnread/SaveAttachment/MarkRead làm việc
// (xem ChooseAccount cho luật khi chưa chọn hoặc không tìm thấy).
func (m *COMMailbox) SelectAccount(want string) error {
	return m.do(func() error {
		accounts, err := m.readAccounts()
		if err != nil {
			return err
		}
		idx, err := ChooseAccount(accounts, want)
		if err != nil || idx < 0 {
			return err
		}
		accs, err := getDisp(m.ns, "Accounts")
		if err != nil {
			return fmt.Errorf("outlook: Session.Accounts: %w", err)
		}
		defer accs.Release()
		acc, err := callDisp(accs, "Item", idx+1)
		if err != nil {
			return fmt.Errorf("outlook: Accounts.Item(%d): %w", idx+1, err)
		}
		defer acc.Release()
		store, err := getDisp(acc, "DeliveryStore")
		if err != nil {
			return fmt.Errorf("outlook: tài khoản %s: DeliveryStore: %w", accounts[idx].Key(), err)
		}
		storeID, err := getString(store, "StoreID")
		if err != nil {
			store.Release()
			return fmt.Errorf("outlook: tài khoản %s: StoreID: %w", accounts[idx].Key(), err)
		}
		if m.store != nil {
			m.store.Release()
		}
		m.store, m.storeID = store, storeID
		return nil
	})
}

// SendReceive kích "Gửi/Nhận tất cả" của Outlook. Tài khoản POP3/IMAP chỉ
// tải mail về khi Outlook đồng bộ — nếu không gọi, app chỉ thấy mail khi có
// người mở Outlook bấm Send/Receive. Lệnh chạy NỀN trong Outlook (trả về
// ngay), người gọi tự chờ một lúc trước khi đọc hộp thư.
func (m *COMMailbox) SendReceive() error {
	return m.do(func() error {
		err := callVoid(m.ns, "SendAndReceive", false)
		if err == nil {
			return nil
		}
		// Outlook cũ không có Namespace.SendAndReceive: chạy từng nhóm
		// Send/Receive trong SyncObjects.
		syncs, err2 := getDisp(m.ns, "SyncObjects")
		if err2 != nil {
			return fmt.Errorf("outlook: SendAndReceive: %v; SyncObjects: %w", err, err2)
		}
		defer syncs.Release()
		n, err2 := getInt(syncs, "Count")
		if err2 != nil {
			return fmt.Errorf("outlook: SyncObjects.Count: %w", err2)
		}
		for i := 1; i <= n; i++ {
			so, err2 := callDisp(syncs, "Item", i)
			if err2 != nil {
				return fmt.Errorf("outlook: SyncObjects.Item(%d): %w", i, err2)
			}
			err2 = callVoid(so, "Start")
			so.Release()
			if err2 != nil {
				return fmt.Errorf("outlook: SyncObject.Start: %w", err2)
			}
		}
		return nil
	})
}

// inbox lấy Hộp thư đến của tài khoản đã chọn, hoặc mặc định. Chạy trên
// goroutine COM; người gọi Release.
func (m *COMMailbox) inbox() (*ole.IDispatch, error) {
	if m.store != nil {
		return callDisp(m.store, "GetDefaultFolder", olFolderInbox)
	}
	return callDisp(m.ns, "GetDefaultFolder", olFolderInbox)
}

// itemByID mở mail theo EntryID trong đúng kho của tài khoản đã chọn.
func (m *COMMailbox) itemByID(entryID string) (*ole.IDispatch, error) {
	if m.storeID != "" {
		return callDisp(m.ns, "GetItemFromID", entryID, m.storeID)
	}
	return callDisp(m.ns, "GetItemFromID", entryID)
}

// LastSkipped trả mô tả các mail/đính kèm bị bỏ qua ở lần ListUnread thành
// công gần nhất, để người gọi ghi log. Mail bị bỏ vẫn chưa đọc, lần sau thử lại.
func (m *COMMailbox) LastSkipped() []string {
	m.skipMu.Lock()
	defer m.skipMu.Unlock()
	return append([]string(nil), m.lastSkipped...)
}

// ListUnread liệt kê mail chưa đọc trong Hộp thư đến của tài khoản đã chọn
// (chưa SelectAccount thì hộp thư mặc định). Chỉ lỗi cấp thư mục
// mới làm hỏng cả lần gọi; một mail đọc lỗi thì bỏ qua (ghi vào LastSkipped)
// để một mail xấu không chặn tự động mãi mãi.
func (m *COMMailbox) ListUnread() ([]Mail, error) {
	var out []Mail
	var skipped []string
	err := m.do(func() error {
		inbox, err := m.inbox()
		if err != nil {
			return fmt.Errorf("outlook: GetDefaultFolder: %w", err)
		}
		defer inbox.Release()
		items, err := getDisp(inbox, "Items")
		if err != nil {
			return fmt.Errorf("outlook: Inbox.Items: %w", err)
		}
		defer items.Release()
		unread, err := callDisp(items, "Restrict", "[UnRead] = True")
		if err != nil {
			return fmt.Errorf("outlook: Restrict: %w", err)
		}
		defer unread.Release()

		n, err := getInt(unread, "Count")
		if err != nil {
			return fmt.Errorf("outlook: Items.Count: %w", err)
		}
		start := time.Now()
		for i := 1; i <= n; i++ {
			// Hộp thư tồn nhiều mail: dừng trước khi chạm comCallTimeout, trả phần
			// đã đọc; mail còn lại vẫn chưa đọc nên lần quét sau sẽ lấy tiếp.
			if time.Since(start) > listUnreadBudget {
				skipped = append(skipped, fmt.Sprintf("dừng đọc sau %d/%d mail vì quá %v, phần còn lại để lần quét sau", i-1, n, listUnreadBudget))
				break
			}
			mail, ok, skips := readMailAt(unread, i)
			skipped = append(skipped, skips...)
			if ok {
				out = append(out, mail)
			}
		}
		return nil
	})
	if err != nil {
		// Hết giờ thì closure có thể vẫn đang ghi out/skipped: không đọc chúng.
		return nil, err
	}
	m.skipMu.Lock()
	m.lastSkipped = skipped
	m.skipMu.Unlock()
	return out, nil
}

// readMailAt đọc item thứ i. ok=false khi không phải olMail (lịch họp, báo
// cáo gửi...) hoặc đọc lỗi; skips mô tả những gì bị bỏ qua.
func readMailAt(items *ole.IDispatch, i int) (mail Mail, ok bool, skips []string) {
	skip := func(what string, err error) (Mail, bool, []string) {
		return Mail{}, false, append(skips, fmt.Sprintf("mail #%d: %s: %v", i, what, err))
	}
	// Collection co lại khi user đọc/xoá mail giữa chừng → Item(i) lỗi, bỏ qua.
	item, err := callDisp(items, "Item", i)
	if err != nil {
		return skip("Items.Item", err)
	}
	defer item.Release()

	class, err := getInt(item, "Class")
	if err != nil {
		return skip("Class", err)
	}
	if class != olMail {
		return Mail{}, false, nil
	}
	if mail.EntryID, err = getString(item, "EntryID"); err != nil {
		return skip("EntryID", err)
	}
	if mail.Subject, err = getString(item, "Subject"); err != nil {
		return skip("Subject", err)
	}
	if mail.Sender, err = getString(item, "SenderEmailAddress"); err != nil {
		return skip("SenderEmailAddress", err)
	}
	if mail.Received, err = getTime(item, "ReceivedTime"); err != nil {
		return skip("ReceivedTime", err)
	}

	// Không đọc được danh sách đính kèm thì phải bỏ cả mail: trả về mail
	// "không đính kèm" sẽ khiến Collect đánh dấu đã đọc và mất đơn.
	atts, err := getDisp(item, "Attachments")
	if err != nil {
		return skip("Attachments", err)
	}
	defer atts.Release()
	n, err := getInt(atts, "Count")
	if err != nil {
		return skip("Attachments.Count", err)
	}
	failed := 0
	for j := 1; j <= n; j++ {
		name, err := attachmentName(atts, j)
		if err != nil {
			failed++
			skips = append(skips, fmt.Sprintf("mail #%d: đính kèm #%d: %v", i, j, err))
			continue
		}
		mail.Attachments = append(mail.Attachments, Attachment{Index: j, FileName: name})
	}
	if failed > 0 {
		// Dù chỉ một đính kèm lỗi cũng bỏ cả mail: trả phần đọc được thì Collect
		// sẽ đánh dấu đọc và đính kèm lỗi bị nuốt im lặng. Mail giữ chưa đọc,
		// hiện trong LastSkipped mỗi lần quét để người xử lý tay.
		return skip("đính kèm", fmt.Errorf("%d/%d đính kèm không đọc được", failed, n))
	}
	return mail, true, skips
}

func attachmentName(atts *ole.IDispatch, j int) (string, error) {
	att, err := callDisp(atts, "Item", j)
	if err != nil {
		return "", fmt.Errorf("Attachments.Item: %w", err)
	}
	defer att.Release()
	name, err := getString(att, "FileName")
	if err != nil {
		return "", fmt.Errorf("FileName: %w", err)
	}
	return name, nil
}

// SaveAttachment lưu đính kèm thứ index (1-based) của mail ra dst.
func (m *COMMailbox) SaveAttachment(entryID string, index int, dst string) error {
	return m.do(func() error {
		item, err := m.itemByID(entryID)
		if err != nil {
			return fmt.Errorf("outlook: GetItemFromID: %w", err)
		}
		defer item.Release()
		atts, err := getDisp(item, "Attachments")
		if err != nil {
			return fmt.Errorf("outlook: Attachments: %w", err)
		}
		defer atts.Release()
		att, err := callDisp(atts, "Item", index)
		if err != nil {
			return fmt.Errorf("outlook: Attachments.Item(%d): %w", index, err)
		}
		defer att.Release()
		if err := callVoid(att, "SaveAsFile", dst); err != nil {
			return fmt.Errorf("outlook: SaveAsFile: %w", err)
		}
		return nil
	})
}

// MarkRead đặt UnRead=false rồi Save để Outlook ghi lại trạng thái.
func (m *COMMailbox) MarkRead(entryID string) error {
	return m.do(func() error {
		item, err := m.itemByID(entryID)
		if err != nil {
			return fmt.Errorf("outlook: GetItemFromID: %w", err)
		}
		defer item.Release()
		v, err := oleutil.PutProperty(item, "UnRead", false)
		if err != nil {
			return fmt.Errorf("outlook: UnRead=false: %w", err)
		}
		v.Clear()
		if err := callVoid(item, "Save"); err != nil {
			return fmt.Errorf("outlook: Save: %w", err)
		}
		return nil
	})
}

// --- tiện ích VARIANT: mỗi hàm tự Clear VARIANT trung gian ---

// toDisp lấy IDispatch ra khỏi VARIANT; người gọi phải Release kết quả.
// Không Clear v: quyền sở hữu tham chiếu chuyển sang con trỏ trả về.
func toDisp(v *ole.VARIANT, name string) (*ole.IDispatch, error) {
	d := v.ToIDispatch()
	if d == nil {
		v.Clear()
		return nil, fmt.Errorf("%s không trả về đối tượng", name)
	}
	return d, nil
}

func callDisp(d *ole.IDispatch, name string, args ...interface{}) (*ole.IDispatch, error) {
	v, err := oleutil.CallMethod(d, name, args...)
	if err != nil {
		return nil, err
	}
	return toDisp(v, name)
}

func getDisp(d *ole.IDispatch, name string) (*ole.IDispatch, error) {
	v, err := oleutil.GetProperty(d, name)
	if err != nil {
		return nil, err
	}
	return toDisp(v, name)
}

func callVoid(d *ole.IDispatch, name string, args ...interface{}) error {
	v, err := oleutil.CallMethod(d, name, args...)
	if err != nil {
		return err
	}
	v.Clear()
	return nil
}

func getString(d *ole.IDispatch, name string) (string, error) {
	v, err := oleutil.GetProperty(d, name)
	if err != nil {
		return "", err
	}
	defer v.Clear()
	if v.VT == ole.VT_NULL || v.VT == ole.VT_EMPTY {
		return "", nil
	}
	return v.ToString(), nil
}

func getInt(d *ole.IDispatch, name string) (int, error) {
	v, err := oleutil.GetProperty(d, name)
	if err != nil {
		return 0, err
	}
	defer v.Clear()
	switch x := v.Value().(type) {
	case int8:
		return int(x), nil
	case int16:
		return int(x), nil
	case int32:
		return int(x), nil
	case int64:
		return int(x), nil
	case uint8:
		return int(x), nil
	case uint16:
		return int(x), nil
	case uint32:
		return int(x), nil
	case uint64:
		return int(x), nil
	case int:
		return x, nil
	case uint:
		return int(x), nil
	}
	return 0, fmt.Errorf("%s không phải số (VT=%d)", name, v.VT)
}

func getTime(d *ole.IDispatch, name string) (time.Time, error) {
	v, err := oleutil.GetProperty(d, name)
	if err != nil {
		return time.Time{}, err
	}
	defer v.Clear()
	if t, ok := v.Value().(time.Time); ok {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%s không phải ngày giờ (VT=%d)", name, v.VT)
}

// Bảo đảm COMMailbox thoả Mailbox ngay lúc biên dịch.
var _ Mailbox = (*COMMailbox)(nil)
