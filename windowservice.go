package main

import "github.com/wailsapp/wails/v3/pkg/application"

// WindowService 窗口操作绑定（大屏头部全屏按钮调用）。
type WindowService struct {
	win *application.WebviewWindow
}

// NewWindowService 须在窗口创建后建立。
func NewWindowService(win *application.WebviewWindow) *WindowService {
	return &WindowService{win: win}
}

// ToggleFullscreen 沉浸全屏/窗口切换（无边框，区别于 WindowControls 的最大化）。
func (s *WindowService) ToggleFullscreen() {
	s.win.ToggleFullscreen()
}
