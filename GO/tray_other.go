//go:build !windows

package main

// Khay hệ thống chỉ làm cho Windows (máy chạy thật); bản khác bỏ qua.
type trayUI struct{}

func (a *App) startTray()         {}
func (a *App) traySetIntake(bool) {}
func (a *App) stopTray()          {}
