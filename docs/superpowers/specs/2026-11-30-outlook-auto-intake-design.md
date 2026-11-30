# Thiết kế: tự động nhận đơn từ Outlook → xử lý → Zalo → MISA

## Mục đích

Hộp thư Outlook (bản cài trên máy) của user **chỉ nhận mail đơn hàng**. Hiện mỗi
đơn phải: mở mail, lưu file, chọn file trong app, bấm xử lý, chọn đơn gửi Zalo,
mở modal push MISA. Mục tiêu là app tự làm hết chuỗi đó cho mọi mail chưa đọc,
chỉ để lại cho user những đơn **thật sự cần mắt người** — gom trong thư mục
`chờ xử lý`.

Máy và app mở cả ngày. Chỉ cần xử lý mail **chưa đọc**.

## Mục tiêu

- Cứ mỗi chu kỳ, lấy mọi mail chưa đọc trong Hộp thư đến có file đính kèm hợp lệ.
- Chạy toàn bộ file qua bộ xử lý hiện có thành **một lô**.
- Gửi Zalo cho **mọi** đơn của lô (kể cả đơn sai giá).
- Tự push MISA **chỉ** cho đơn ✅ (StatusKindDone).
- Mọi file có ít nhất một đơn không "trót lọt" → chép vào `đơn hàng/chờ xử lý/`
  kèm lý do.

## Không làm

- Không hỗ trợ Outlook mới / Outlook.com / Microsoft 365 web (Graph/IMAP).
- Không chạy khi app đóng (không có service chạy ngầm).
- Không tự sửa giá, không tự force-push MISA, không tự chọn nhánh MISA khi bảng
  định tuyến không ra nhánh.
- Không tự dọn thư mục `chờ xử lý` sau khi user xử lý tay xong.

## Phản mục tiêu (chạy được mà vẫn là hỏng)

- **Đơn sai giá lọt lên MISA.** Mọi nhánh lỗi phải nghiêng về "không đẩy".
- **Khách nhận tin Zalo hai lần** cho cùng một đơn.
- **Lô tự động phá kết quả user đang làm dở** (mỗi lô xoá trắng `dondathang.xlsx`,
  mà `ConfirmPrice` ghi giá đã sửa vào chính file đó).
- **Đơn bị nuốt im lặng:** đơn nào không trót lọt mà không có mặt trong
  `chờ xử lý` (hoặc ít nhất trong nhật ký) là lỗi.
- Tin Zalo tự động **khác** tin bấm tay cho cùng một đơn.

## Hiện trạng liên quan (đã kiểm trong code)

- `App.ProcessFiles` → `runReservedBatch` (`GO/app.go`): xoá dòng cũ của
  `dondathang.xlsx`, nạp lại MaKH/SanPham, xử lý từng file, phát `process:row`.
  `reserveBatch()` đã chặn chạy song song với lô khác / push MISA.
- Mỗi `OrderRow` có `StatusKind` ∈ done / warning / failed. Warning = sai giá
  (`PriceMismatchDetails`), mã vạch lạ (`MissingItems`), tổng PO hụt (`POTotals`).
- **Tin Zalo được soạn ở frontend** (`frontend/src/lib/zaloMessage.ts`,
  `ZaloSendButton.tsx`), Go chỉ resolve nhóm và gửi (`SendZaloMessages` →
  `runZaloBatch`). Phiên Zalo hết hạn thì `EnsureLoggedIn` bật QR và chờ.
- **Push MISA** (`MisaPushModal.tsx` → `PushMisa`): gom nhóm bằng
  `buildMisaGroups`, chọn nhánh bằng `MisaResolveRoutes`, báo trạng thái từng
  đơn qua `misa:orders` (ok / exists / invalid / held / failed / unknown). Đơn
  thiếu `ExcelRows` không đẩy được. MISA nhận diện trùng theo số đơn → đẩy lại
  đơn đã có chỉ ra "exists".
- File TMĐT cần modal chọn khoảng ngày và có thể bật modal thiếu combo → **không
  chạy không người được**.
- `go-ole` đã có trong `go.mod` (gián tiếp).
- Máy này hiện **chưa khai cấu hình MISA** và phiên MISA đã hết hạn.

## Các cách đã cân nhắc

| Cách | Mô tả | Đánh đổi |
|---|---|---|
| **A (đã chọn)** | Gắn vào app. Go đọc Outlook qua COM + lưu file; frontend điều phối chuỗi xử lý → Zalo → MISA bằng đúng code đang dùng khi bấm tay. | Cửa sổ app phải đang mở (thu nhỏ vẫn chạy). Đổi lại tin Zalo và nhóm MISA đi qua **một** đường code duy nhất. |
| B | Gắn vào app, Go tự làm hết, không qua giao diện. | Phải port ~500 dòng soạn tin Zalo sang Go → hai bản logic sẽ lệch nhau. |
| C | Chương trình riêng chạy ngầm (Task Scheduler). | Nhược điểm của B + tranh chấp `dondathang.xlsx` với app. |

User chọn **A** (2026-11-30).

## Thiết kế

### 1. Đọc Outlook (Go, package mới `internal/outlookintake`)

- COM qua `go-ole` (chuyển thành phụ thuộc trực tiếp). Một goroutine riêng,
  `runtime.LockOSThread` + `CoInitialize` cho cả vòng đời; mọi lời gọi COM đi qua
  goroutine này.
- Lấy Outlook đang chạy (`GetActiveObject`), không có thì tự mở
  (`CreateObject("Outlook.Application")`).
- `Session.GetDefaultFolder(6)` (Hộp thư đến), `Items.Restrict("[UnRead] = True")`.
- Lấy đính kèm có đuôi hợp lệ theo `fileset.FilterValid` (pdf/xlsx/txt/docx/doc);
  bỏ ảnh nhúng chữ ký.
- Lưu vào `đơn hàng/Outlook/YYYY-MM-DD/HHmmss_<tên gốc>` — **không** lưu vào gốc
  `đơn hàng/` để `ScanOrderFolder` của luồng tay không nhặt lại.
- **Đánh dấu đã đọc ngay sau khi lưu xong file của mail đó** (không đợi hết
  chuỗi). Lý do: chuỗi có gửi Zalo; nếu app sập giữa chừng mà mail còn chưa đọc
  thì lần sau sẽ gửi Zalo lần hai. Thà "tối đa một lần" + có sổ để vớt lại.
- Sổ `outlook-intake.json` (gốc repo, cạnh `settings.bhconfig`, gitignore) ghi
  mỗi lô: EntryID mail, file đã lưu, trạng thái lô (`saved` → `running` → `done`).
  Khởi động app mà thấy lô kẹt ở `saved`/`running` → chép các file đó vào
  `chờ xử lý` với lý do "app tắt giữa chừng".
- Mail chưa đọc **không có file hợp lệ**: đánh dấu đã đọc + ghi nhật ký
  (`[call của Claude]`, hộp thư chỉ nhận đơn nên đây là bất thường cần thấy trong
  log, không phải việc lặp lại mỗi chu kỳ).

### 2. Lịch chạy và khoá

- Chu kỳ mặc định 5 phút, sửa được trong Cài đặt. Có nút "Kiểm tra ngay".
- Công tắc **Tự động nhận đơn Outlook** trong Cài đặt, mặc định **tắt**; có chỉ
  báo trên màn hình chính (bật/tắt, lần quét gần nhất, lỗi gần nhất).
- Đến chu kỳ mà đang có lô xử lý / đang push MISA / đang gửi Zalo / đang mở modal
  → **bỏ qua chu kỳ này**, không xếp hàng chen vào. Mail vẫn chưa đọc nên chu kỳ
  sau lấy.
- **Bảng đang giữ kết quả một lô tay → tự động tạm dừng** (user duyệt phương án
  này 2026-11-30). Lý do: lô mới xoá trắng `dondathang.xlsx`, giá user vừa
  `ConfirmPrice` mà chưa push sẽ mất. Màn hình hiện băng "Tự động đang tạm dừng vì
  có lô tay trên bảng" + nút **"Xong, cho chạy tiếp"**; bấm thì bảng được coi là
  đã xong và chu kỳ kế tiếp chạy. Kết quả của lô tự động trên bảng **không** gây
  tạm dừng (lô tự động sau cứ thay thế nó). Mail vẫn chưa đọc trong lúc tạm dừng
  nên không mất.

### 3. Chuỗi tự động (frontend, `useAutoIntake` hook + `lib/autoIntake.ts`)

Go phát `intake:batch` kèm danh sách file. Frontend:

1. **Lọc TMĐT:** file TMĐT (`InspectTMDTFiles`) không chạy, chép thẳng vào
   `chờ xử lý` lý do "file TMĐT cần chọn khoảng ngày".
2. **Xử lý:** gọi `ProcessFiles(files, {})`, đợi `process:done`.
3. **Zalo:** dựng job cho **mọi** nhóm đơn bằng đúng hàm của `ZaloSendButton`
   (tách phần dựng job ra hàm thuần dùng chung, nút tay gọi lại hàm đó). Giá cơ
   sở cho đơn sai giá dùng mặc định (chưa có lựa chọn của user). Gửi, đợi
   `zalo:done`, thu `zalo:sent` từng đơn.
   - Phiên Zalo hết hạn: QR vẫn bật như bấm tay + nhấp nháy taskbar. Hết 120s
     không quét → mọi đơn của lô coi như "chưa gửi Zalo".
4. **MISA:** nhóm bằng `buildMisaGroups` (tách hàm dùng chung với modal), chỉ
   giữ nhóm mà **mọi dòng** đều `done`; resolve nhánh bằng `MisaResolveRoutes`;
   gọi `PushMisa(jobs, false)` — **không bao giờ force**; đợi kết quả
   `misa:orders`.
5. **Phân loại & chép:** một file vào `đơn hàng/chờ xử lý/` nếu có bất kỳ đơn nào:
   | Lý do | Điều kiện |
   |---|---|
   | sai giá / thiếu mã / hụt tổng PO | `warning` |
   | lỗi xử lý | `failed` |
   | không ra nhánh MISA | route không có branch |
   | thiếu dòng sổ đặt hàng | không có `ExcelRows` |
   | MISA từ chối / lỗi | invalid / held / failed / unknown, hoặc MISA chưa cấu hình / hết phiên |
   | chưa gửi Zalo | `zalo:sent ok=false` hoặc hết giờ đăng nhập |
   `ok` và `exists` ở MISA đều là trót lọt.
   - Chép (không di chuyển) file gốc; trùng tên thì thêm hậu tố giờ.
   - Ghi `đơn hàng/chờ xử lý/_lý do.txt`: mỗi dòng = thời gian, tên file, PO, lý do.
6. Ghi tóm tắt lô vào log app + sổ `outlook-intake.json` → `done`.

File có nhiều PO lẫn đúng lẫn sai (BigC): PO ✅ vẫn được đẩy, file vẫn vào
`chờ xử lý`. User xử lý lại cả file thì MISA báo các PO đã đẩy là "exists".

### 4. Luồng xử lý tay với `chờ xử lý`

Thêm nút **"Mở chờ xử lý"** cạnh nút quét thư mục: liệt kê file trong
`đơn hàng/chờ xử lý/` vào danh sách file như luồng tay hiện có. Phần còn lại
(sửa giá, gửi Zalo, push) y như bây giờ.

## Để lại cho người dựng

- Cấu trúc package/hook, tên sự kiện Wails, cách tách hàm dùng chung từ
  `ZaloSendButton` và `MisaPushModal` (miễn nút tay và luồng tự động gọi chung).
- Cách giả lập Outlook trong test (interface quanh lớp COM, test chuỗi bằng fake).
- Kiểu báo động (nhấp nháy taskbar, banner, âm thanh).

## Rủi ro / phụ thuộc

- MISA chưa cấu hình trên máy này → cho đến khi khai, mọi đơn ✅ sẽ vào
  `chờ xử lý` lý do "MISA chưa cấu hình". Đây là hành vi đúng, không phải lỗi.
- Outlook bật hộp thoại bảo mật "chương trình khác đang truy cập" nếu máy không
  có antivirus được Windows ghi nhận → cần thử thật trên máy user ở bước đầu.
- Tin Zalo của đơn sai giá dùng giá cơ sở mặc định; user cần biết khách sẽ nhận
  tin trước khi họ kịp sửa giá.
