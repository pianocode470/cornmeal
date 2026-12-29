package desktop

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows folder picker is the standard "Select folder" window
// (IFileOpenDialog), called through COM directly so nothing extra is needed:
// no PowerShell, no new dependency. The numbers come from the Windows SDK
// (shobjidl_core.h).
var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}

	ole32                       = syscall.NewLazyDLL("ole32.dll")
	coCreateInstance            = ole32.NewProc("CoCreateInstance")
	shell32                     = syscall.NewLazyDLL("shell32.dll")
	shCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	createWindowExW             = user32.NewProc("CreateWindowExW")
	destroyWindow               = user32.NewProc("DestroyWindow")
)

// Places of the methods used, counted in each interface's table of
// functions (IUnknown's three come first).
const (
	vtRelease        = 2
	vtShow           = 3
	vtSetOptions     = 9
	vtGetOptions     = 10
	vtSetFolder      = 12
	vtSetTitle       = 17
	vtSetOkLabel     = 18
	vtGetResult      = 20
	vtGetDisplayName = 5 // IShellItem

	fosPickFolders      = 0x20
	fosForceFileSystem  = 0x40
	sigdnFileSysPath    = 0x80058000
	coinitApartmentThrd = 0x2
)

// comObject is a COM interface pointer: its first word points at the
// table of functions.
type comObject struct{ vtbl *[32]uintptr }

// call runs a method. uintptrescapes keeps whatever the arguments point at
// alive and in place until the call returns, as syscall.SyscallN does.
//
//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

func (o *comObject) release() { o.call(vtRelease) }

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// chooseFolder shows the Windows "Select folder" window, opened in def.
func chooseFolder(def string) (string, bool) {
	// COM objects belong to the thread that made them.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := windows.CoInitializeEx(0, coinitApartmentThrd); err != nil && err != syscall.Errno(windows.S_FALSE) {
		return "", false
	}
	defer windows.CoUninitialize()

	var dlg *comObject
	if r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, windows.CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)), uintptr(unsafe.Pointer(&dlg))); r != 0 || dlg == nil {
		return "", false
	}
	defer dlg.release()

	var opts uint32
	dlg.call(vtGetOptions, uintptr(unsafe.Pointer(&opts)))
	dlg.call(vtSetOptions, uintptr(opts|fosPickFolders|fosForceFileSystem))
	title, okLabel, defPath := utf16("Where should Cornmeal keep your recipes?"), utf16("Use this folder"), utf16(def)
	dlg.call(vtSetTitle, uintptr(unsafe.Pointer(title)))
	dlg.call(vtSetOkLabel, uintptr(unsafe.Pointer(okLabel)))

	var start *comObject
	if r, _, _ := shCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(defPath)), 0, uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&start))); r == 0 && start != nil {
		dlg.call(vtSetFolder, uintptr(unsafe.Pointer(start)))
		start.release()
	}

	// The window is asked for from the browser, so Cornmeal isn't the app
	// in front and Windows would open it behind the browser. A hidden
	// always-on-top owner keeps it in front.
	owner := topmostOwner()
	if owner != 0 {
		defer destroyWindow.Call(owner)
	}
	// Show returns an error code when the person cancels.
	if hr := dlg.call(vtShow, owner); uint32(hr) != 0 {
		return "", false
	}
	var item *comObject
	if hr := dlg.call(vtGetResult, uintptr(unsafe.Pointer(&item))); uint32(hr) != 0 || item == nil {
		return "", false
	}
	defer item.release()
	var name *uint16
	if hr := item.call(vtGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); uint32(hr) != 0 || name == nil {
		return "", false
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), true
}

// topmostOwner makes an invisible always-on-top window to own the folder
// window. The built-in "STATIC" class means nothing has to be registered.
func topmostOwner() uintptr {
	const wsExTopmost, wsExToolWindow, wsPopup = 0x8, 0x80, 0x80000000
	class := utf16("STATIC")
	h, _, _ := createWindowExW.Call(wsExTopmost|wsExToolWindow, uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 0, 0, 0, 0, 0, 0)
	return h
}
