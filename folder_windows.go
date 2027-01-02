package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	shellItemFrom    = windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")
	coCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

	fileOpenDialog  = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iShellItem      = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
	iFileOpenDialog = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
)

// comObject is a COM interface pointer: its first field is the method table.
type comObject struct{ methods *[32]uintptr }

func (o *comObject) call(method int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r & 0xFFFFFFFF
}

// Positions in the method tables, as declared in shobjidl_core.h.
const (
	comRelease         = 2
	dialogShow         = 3
	dialogSetOptions   = 9
	dialogSetDefault   = 11
	dialogSetTitle     = 17
	dialogGetResult    = 20
	itemGetDisplayName = 5

	pickFolders = 0x20 | 0x40 // FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM
	fileSysPath = 0x80058000  // SIGDN_FILESYSPATH
	cancelled   = 0x800704C7  // HRESULT for ERROR_CANCELLED
)

// pickFolder shows Windows' own folder window, where folders can also be
// created. It returns "" if the user cancels.
func pickFolder() (string, error) {
	runtime.LockOSThread() // the window belongs to this thread
	defer runtime.UnlockOSThread()
	if p := user32.NewProc("SetThreadDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // per monitor v2: sharp text on scaled screens
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil {
		return "", err
	}
	defer windows.CoUninitialize()

	var dialog *comObject
	if r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&fileOpenDialog)), 0, windows.CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iFileOpenDialog)), uintptr(unsafe.Pointer(&dialog))); dialog == nil {
		return "", fmt.Errorf("Windows can't show its folder window (%#x)", uint32(r))
	}
	defer dialog.call(comRelease)
	title, _ := windows.UTF16PtrFromString("Choose or create a folder for GrabAny")
	dialog.call(dialogSetOptions, pickFolders)
	dialog.call(dialogSetTitle, uintptr(unsafe.Pointer(title)))

	// Where it opens the first time; afterwards Windows remembers the last place.
	if start, err := windows.UTF16PtrFromString(downloadsDir()); err == nil {
		var folder *comObject
		shellItemFrom.Call(uintptr(unsafe.Pointer(start)), 0, uintptr(unsafe.Pointer(&iShellItem)), uintptr(unsafe.Pointer(&folder)))
		if folder != nil {
			dialog.call(dialogSetDefault, uintptr(unsafe.Pointer(folder)))
			folder.call(comRelease)
		}
	}

	// Owned by the browser window in front, or it would open behind it.
	owner, _, _ := user32.NewProc("GetForegroundWindow").Call()
	if r := dialog.call(dialogShow, owner); r == cancelled {
		return "", nil
	} else if r != 0 {
		return "", fmt.Errorf("the folder window failed (%#x)", r)
	}
	var item *comObject
	if r := dialog.call(dialogGetResult, uintptr(unsafe.Pointer(&item))); item == nil {
		return "", fmt.Errorf("no folder was returned (%#x)", r)
	}
	defer item.call(comRelease)
	var path *uint16
	if r := item.call(itemGetDisplayName, fileSysPath, uintptr(unsafe.Pointer(&path))); path == nil {
		return "", fmt.Errorf("that isn't a normal folder (%#x)", r)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}
