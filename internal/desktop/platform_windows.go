package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows process flags (from the Windows SDK).
const (
	createNoWindow  = 0x08000000 // run a console tool without flashing a window
	detachedProcess = 0x00000008 // the server keeps running after the installer exits
)

const (
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Cornmeal`
	runValue     = "Cornmeal"
	shortcut     = "Cornmeal.url"

	// The names used when the app was called Foods Day.
	oldUninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\FoodsDay`
	oldRunValue     = "Foods Day"
	oldShortcut     = "Foods Day.url"
)

// windowsService starts Cornmeal at sign-in through the current user's Run
// key and lists it under Settings > Apps, so it can be removed like any
// other app. Everything is under HKEY_CURRENT_USER, so no administrator
// rights are needed.
type windowsService struct {
	paths Paths
	self  string
}

func newService(p Paths, self string) (service, error) {
	return &windowsService{paths: p, self: self}, nil
}

func (w *windowsService) Register(version string, s Settings) error {
	if err := w.writeShortcut(s); err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = k.SetStringValue(runValue, quoteArg(w.paths.Bin)+" serve --desktop")
	k.Close()
	if err != nil {
		return err
	}

	u, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer u.Close()
	for name, value := range map[string]string{
		"DisplayName":     "Cornmeal",
		"DisplayVersion":  strings.TrimPrefix(version, "v"),
		"Publisher":       "Cornmeal",
		"DisplayIcon":     w.paths.Bin,
		"InstallLocation": w.paths.Home,
		"UninstallString": quoteArg(w.paths.Bin) + " uninstall",
	} {
		if err := u.SetStringValue(name, value); err != nil {
			return err
		}
	}
	for _, name := range []string{"NoModify", "NoRepair"} {
		if err := u.SetDWordValue(name, 1); err != nil {
			return err
		}
	}
	return nil
}

// shortcutPath is the Start menu entry. It is an Internet Shortcut (.url),
// a plain text file that opens the app in the browser: the server already
// runs from sign-in, and a real .lnk would need COM calls.
func shortcutPath(name string) string {
	return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", name)
}

func (w *windowsService) writeShortcut(s Settings) error {
	if os.Getenv("APPDATA") == "" {
		return nil
	}
	return os.WriteFile(shortcutPath(shortcut), []byte(internetShortcut(LocalURL(s.Port), w.paths.Bin)), 0o644)
}

func (w *windowsService) Unregister() error {
	return unregister(shortcut, runValue, uninstallKey)
}

func (w *windowsService) RemoveOld() error {
	if err := unregister(oldShortcut, oldRunValue, oldUninstallKey); err != nil {
		return err
	}
	return w.removeProgram(w.paths.OldBin)
}

// unregister removes a Start menu entry, a startup entry and an entry in
// the list of installed apps.
func unregister(shortcut, runValue, uninstallKey string) error {
	if os.Getenv("APPDATA") != "" {
		os.Remove(shortcutPath(shortcut))
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		err = k.DeleteValue(runValue)
		k.Close()
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, uninstallKey); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (w *windowsService) Start() error { return startApart(w.paths.Bin, "serve", "--desktop") }

func (w *windowsService) RunApart(program string, args ...string) error {
	return startApart(program, args...)
}

// startApart starts a program that has no window and keeps running after
// this one ends.
func startApart(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Stop ends the installed server. It has no window to close, so it is
// stopped the way Task Manager would. SQLite's write-ahead log keeps the
// database safe when that happens.
func (w *windowsService) Stop() error {
	stop(w.paths.OldBin)
	return stop(w.paths.Bin)
}

func stop(bin string) error {
	return hidden("taskkill", "/F", "/IM", filepath.Base(bin),
		"/FI", "PID ne "+strconv.Itoa(os.Getpid())).Run()
}

func (w *windowsService) RemoveProgram() error { return w.removeProgram(w.paths.Bin) }

func (w *windowsService) removeProgram(bin string) error {
	if !samePath(w.self, bin) {
		return removeIfThere(bin)
	}
	// This is the running program (Settings > Apps runs "cornmeal.exe
	// uninstall"), so a hidden command deletes it after it exits.
	// The command line is set whole because cmd.exe does not follow the
	// usual Windows quoting rules that exec would apply.
	cmd := hidden("cmd.exe")
	cmd.SysProcAttr.CmdLine = selfDeleteCommand(bin)
	return cmd.Start()
}

func hidden(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func quietCommand(name string, args ...string) *exec.Cmd { return hidden(name, args...) }

func quoteArg(s string) string { return `"` + s + `"` }

func openBrowser(url string) error {
	return hidden("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	messageBoxW = user32.NewProc("MessageBoxW")
	kernel32    = syscall.NewLazyDLL("kernel32.dll")
	attachCons  = kernel32.NewProc("AttachConsole")
)

// showMessage shows a standard Windows message box. It asks to come to the
// front and stay on top: on a real PC the box opened minimized behind other
// windows, so people never saw it.
func showMessage(text string) {
	const (
		mbOK              = 0x0
		mbIconInformation = 0x40
		mbSetForeground   = 0x10000
		mbTopmost         = 0x40000
	)
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString("Cornmeal")
	if err1 != nil || err2 != nil {
		return
	}
	messageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbOK|mbIconInformation|mbSetForeground|mbTopmost)
}

// AttachConsole lets "cornmeal.exe version" and friends print when run from
// a Command Prompt. The Windows download is built as a windowed program, so
// double-clicking it or starting it at sign-in never opens a black console
// window, which also means it has no console of its own.
func AttachConsole() {
	if _, err := os.Stdout.Stat(); err == nil {
		return // output already goes somewhere, such as a file
	}
	const attachParentProcess = ^uintptr(0)
	if r, _, _ := attachCons.Call(attachParentProcess); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
		fmt.Fprintln(f)
	}
}

// documentsDir asks Windows where Documents is. It is often not
// home\Documents: OneDrive's folder backup moves it into the OneDrive folder,
// and that is the Documents folder File Explorer shows.
func documentsDir(home string) string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DEFAULT); err == nil && dir != "" {
		return dir
	}
	return filepath.Join(home, "Documents")
}

// canBrowse: this system has a folder window setup can show.
const canBrowse = true
