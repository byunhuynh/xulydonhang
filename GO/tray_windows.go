//go:build windows

package main

import (
	_ "embed"
	"runtime"

	"github.com/getlantern/systray"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

// trayUI giữ các mục menu khay hệ thống để cập nhật dấu tick Tự động Outlook.
type trayUI struct {
	intake *systray.MenuItem
}

// startTray dựng biểu tượng ở khay hệ thống (cạnh đồng hồ). Wails v2 không
// có khay riêng nên dùng getlantern/systray trên một luồng OS riêng: nó tự
// tạo cửa sổ ẩn và vòng nhận message của mình, không đụng vòng của Wails.
func (a *App) startTray() {
	go func() {
		runtime.LockOSThread()
		systray.Run(a.onTrayReady, nil)
	}()
}

func (a *App) onTrayReady() {
	systray.SetIcon(trayIcon)
	systray.SetTitle("Blue Hà Thành")
	systray.SetTooltip("Blue Hà Thành - Xử lý đơn hàng")

	open := systray.AddMenuItem("Mở cửa sổ", "Hiện lại cửa sổ app")
	intake := systray.AddMenuItemCheckbox("Tự động nhận đơn Outlook", "Bật/tắt tự động Outlook", intakeEnabled(a.cfgOutlookOrEmpty()))
	systray.AddSeparator()
	quit := systray.AddMenuItem("Thoát", "Thoát hẳn app")

	a.trayMu.Lock()
	a.tray = &trayUI{intake: intake}
	a.trayMu.Unlock()

	for {
		select {
		case <-open.ClickedCh:
			a.showWindow()
		case <-intake.ClickedCh:
			// Dấu tick cập nhật qua publishIntakeStatus → traySetIntake, theo
			// đúng trạng thái đã lưu chứ không lật lạc quan ở đây.
			if err := a.SetOutlookIntakeEnabled(!intake.Checked()); err != nil {
				a.intakeLog("❌ Lỗi bật/tắt tự động Outlook từ khay: " + err.Error())
			}
		case <-quit.ClickedCh:
			a.trayQuitting.Store(true)
			if a.ctx != nil {
				wruntime.Quit(a.ctx)
			}
			return
		}
	}
}

// traySetIntake đồng bộ dấu tick trên menu khay với trạng thái thật.
func (a *App) traySetIntake(enabled bool) {
	a.trayMu.Lock()
	t := a.tray
	a.trayMu.Unlock()
	if t == nil {
		return
	}
	if enabled {
		t.intake.Check()
	} else {
		t.intake.Uncheck()
	}
}

func (a *App) stopTray() { systray.Quit() }
