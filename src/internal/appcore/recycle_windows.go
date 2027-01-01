//go:build windows

package appcore

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	recycleShell      = windows.NewLazySystemDLL("shell32.dll")
	createShellItem   = recycleShell.NewProc("SHCreateItemFromParsingName")
	knownFolderItem   = recycleShell.NewProc("SHGetKnownFolderItem")
	iidShellItem      = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	bhidTransfer      = windows.GUID{Data1: 0xd5e346a1, Data2: 0xf753, Data3: 0x4932, Data4: [8]byte{0xb4, 0x03, 0x45, 0x74, 0x80, 0x0e, 0x24, 0x98}}
	iidTransferSource = windows.GUID{Data1: 0x00adb003, Data2: 0xbde9, Data3: 0x45c6, Data4: [8]byte{0x8e, 0x29, 0xd0, 0x9f, 0x93, 0x53, 0xe1, 0x08}}
)

// IUnknown, IShellItem and ITransferSource method indices in ShObjIdl_core.h.
type shellObject struct{ vtable *[9]uintptr }

func (o *shellObject) release() {
	syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o)))
}

// Use the dedicated ITransferSource::RecycleItem operation. Do not call
// RemoveItem or fall back to permanent deletion when recycling is unavailable.
func moveToRecycleBin(path string, verify func() bool) error {
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || len(volume) != 2 || volume[1] != ':' {
		return fmt.Errorf("ローカルドライブの写真だけをごみ箱に移せます")
	}
	root, err := windows.UTF16PtrFromString(volume + "\\")
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return fmt.Errorf("ごみ箱を利用できる固定ドライブではありません")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) { // S_FALSE also requires CoUninitialize
		return err
	}
	defer windows.CoUninitialize()

	var item, parent, transfer, bin, recycled *shellObject
	hr, _, _ := createShellItem.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if hr != 0 || item == nil {
		return fmt.Errorf("SHCreateItemFromParsingName: 0x%x", uint32(hr))
	}
	defer item.release()
	hr, _, _ = syscall.SyscallN(item.vtable[4], uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(&parent)))
	if hr != 0 || parent == nil {
		return fmt.Errorf("IShellItem.GetParent: 0x%x", uint32(hr))
	}
	defer parent.release()
	hr, _, _ = syscall.SyscallN(parent.vtable[3], uintptr(unsafe.Pointer(parent)), 0, uintptr(unsafe.Pointer(&bhidTransfer)), uintptr(unsafe.Pointer(&iidTransferSource)), uintptr(unsafe.Pointer(&transfer)))
	if hr != 0 || transfer == nil {
		return fmt.Errorf("IShellItem.BindToHandler: 0x%x", uint32(hr))
	}
	defer transfer.release()
	hr, _, _ = knownFolderItem.Call(uintptr(unsafe.Pointer(windows.FOLDERID_RecycleBinFolder)), 0, 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&bin)))
	if hr != 0 || bin == nil {
		return fmt.Errorf("SHGetKnownFolderItem: 0x%x", uint32(hr))
	}
	defer bin.release()
	if verify == nil || !verify() {
		return fmt.Errorf("移動直前の原本の確認に失敗しました")
	}
	hr, _, _ = syscall.SyscallN(transfer.vtable[8], uintptr(unsafe.Pointer(transfer)), uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(bin)), 0, uintptr(unsafe.Pointer(&recycled)))
	if recycled != nil {
		defer recycled.release()
	}
	// The local file system reports COPYENGINE_S_DONT_PROCESS_CHILDREN
	// for a recycled leaf (ShErrors.h). Still require the returned shell item.
	const recycledLeaf = 0x00270008
	if (hr != 0 && hr != recycledLeaf) || recycled == nil {
		return fmt.Errorf("ITransferSource.RecycleItem: 0x%x", uint32(hr))
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("ごみ箱への移動を確認できません")
	}
	return nil
}
