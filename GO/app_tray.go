package main

import (
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Thu xuống khay hệ thống: khi tự động Outlook đang bật, nút thu nhỏ / nút
// đóng / Alt+F4 chỉ ẩn cửa sổ (app vẫn chạy, vẫn nhận đơn). Muốn thoát hẳn
// thì chọn "Thoát" ở biểu tượng khay. Tự động tắt thì mọi thứ như cũ.

// cfgOutlookOrEmpty: lỗi đọc cài đặt thì coi như rỗng (tự động tắt).
func (a *App) cfgOutlookOrEmpty() map[string]string {
	if a.appSettingsStore == nil {
		return nil
	}
	cfg, _ := a.outlookSettings()
	return cfg
}

// showWindow hiện lại cửa sổ (đang ẩn dưới khay hay đang thu nhỏ đều được).
// ctx nil = startup chưa xong; runtime.WindowShow(nil) sẽ panic.
func (a *App) showWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}

// shouldHideToTray: chỉ ẩn xuống khay khi tự động Outlook đang bật và người
// dùng không chủ động chọn "Thoát" ở khay.
func (a *App) shouldHideToTray() bool {
	return !a.trayQuitting.Load() && intakeEnabled(a.cfgOutlookOrEmpty())
}

// HideToTray ẩn cửa sổ xuống khay; frontend gọi từ nút thu nhỏ / đóng khi
// tự động Outlook đang bật.
func (a *App) HideToTray() {
	if a.ctx == nil {
		return
	}
	runtime.WindowHide(a.ctx)
	a.intakeMu.Lock()
	first := !a.intake.trayHinted
	a.intake.trayHinted = true
	a.intakeMu.Unlock()
	if first {
		a.intakeLog("🗕 App đã thu xuống khay hệ thống (cạnh đồng hồ) và vẫn tự nhận đơn Outlook. Muốn thoát hẳn: chuột phải biểu tượng → Thoát.")
	}
}
