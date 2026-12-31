package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	miniUser32      = windows.NewLazySystemDLL("user32.dll")
	monitorFromRect = miniUser32.NewProc("MonitorFromRect")
	getMonitorInfo  = miniUser32.NewProc("GetMonitorInfoW")
)

// WindowSetPosition はモニターの作業領域を起点にする。左右や上下のタスクバーの分を除く。
func miniWorkArea(x, y, w, h int) (int, int) {
	const monitorDefaultToNearest = 2
	rect := windows.Rect{Left: int32(x), Top: int32(y), Right: int32(x + w), Bottom: int32(y + h)}
	handle, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&rect)), monitorDefaultToNearest)
	if handle == 0 {
		return 0, 0
	}
	var info struct {
		Size          uint32
		Monitor, Work windows.Rect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getMonitorInfo.Call(handle, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return 0, 0
	}
	return int(info.Work.Right - info.Work.Left), int(info.Work.Bottom - info.Work.Top)
}
