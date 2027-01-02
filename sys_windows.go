package main

import (
	"errors"
	"fmt"
	"log"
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

// Vivaldi, Opera and most other Chromium browsers read Chrome's key.
var browserKeys = []string{
	`Software\Google\Chrome\NativeMessagingHosts\`,
	`Software\Microsoft\Edge\NativeMessagingHosts\`,
	`Software\BraveSoftware\Brave-Browser\NativeMessagingHosts\`,
	`Software\Chromium\NativeMessagingHosts\`,
}

func registerHost(manifest string) error {
	for _, base := range browserKeys {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, base+hostName, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = k.SetStringValue("", manifest)
		k.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func unregisterHost() {
	for _, base := range browserKeys {
		registry.DeleteKey(registry.CURRENT_USER, base+hostName)
	}
}

const appKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\GrabAny`

// registerApp lists GrabAny under Settings > Apps, with a working Uninstall button.
func registerApp(home, exe, version string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, value := range map[string]string{
		"DisplayName": "GrabAny", "DisplayVersion": version, "Publisher": "ferdidisanti",
		"InstallLocation": home, "UninstallString": `"` + exe + `" uninstall`,
	} {
		if err := k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	return errors.Join(k.SetDWordValue("NoModify", 1), k.SetDWordValue("NoRepair", 1))
}

// registeredHome is where GrabAny was last installed, if anywhere.
func registeredHome() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, appKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	d, _, _ := k.GetStringValue("InstallLocation")
	return d
}

func unregisterApp() { registry.DeleteKey(registry.CURRENT_USER, appKey) }

// stopProcesses ends programs running from dir (downloads, updates), since
// Windows can't delete a program that is running.
func stopProcesses(dir string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	prefix := strings.ToLower(dir) + `\`
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == uint32(os.Getpid()) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, e.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil &&
			strings.HasPrefix(strings.ToLower(windows.UTF16ToString(buf[:n])), prefix) {
			windows.TerminateProcess(h, 1)
			windows.WaitForSingleObject(h, 3000)
		}
		windows.CloseHandle(h)
	}
}

// cleanupScript deletes the program once it has closed, its folder if that is then empty,
// and itself. It gives up after about 15 minutes, as the window may stay open for a while.
// The paths come from variables, so odd characters in them don't matter.
const cleanupScript = `@echo off
set n=0
:again
ping -n 2 127.0.0.1 >nul
del /f /q "%GRABANY_EXE%" 2>nul
set /a n+=1
if %n% lss 900 if exist "%GRABANY_EXE%" goto again
rmdir "%GRABANY_DIR%" 2>nul
del "%~f0"
`

// deleteAfterExit removes the program at exe, which is still running.
func deleteAfterExit(exe string) error {
	script := filepath.Join(os.TempDir(), fmt.Sprintf("grabany-uninstall-%d.cmd", os.Getpid()))
	if err := os.WriteFile(script, []byte(strings.ReplaceAll(cleanupScript, "\n", "\r\n")), 0o600); err != nil {
		return err
	}
	cmd := exec.Command("cmd", "/d", "/c", filepath.Base(script))
	cmd.Dir = filepath.Dir(script)
	cmd.Env = append(os.Environ(), "GRABANY_EXE="+exe, "GRABANY_DIR="+filepath.Dir(exe))
	hideWindow(cmd)
	return cmd.Start()
}

func downloadsDir() string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// killTree also stops the child processes yt-dlp starts.
func killTree(p *os.Process) error {
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid))
	hideWindow(cmd)
	return errors.Join(cmd.Run(), ignoreDone(p.Kill()))
}

func ignoreDone(err error) error {
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

func startDetached(arg string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// Browsers end everything they started, unless it breaks away.
	for _, flags := range []uint32{windows.CREATE_BREAKAWAY_FROM_JOB, 0} {
		cmd := exec.Command(exe, arg)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP | flags}
		if cmd.Start() == nil {
			return
		}
	}
	log.Print("couldn't start: ", arg)
}

func copyText(s string) {
	cmd := exec.Command("clip")
	cmd.Stdin = strings.NewReader(s)
	cmd.Run()
}

// systemProxy returns the proxy set in Windows Settings, and the addresses that skip it.
func systemProxy() (server, bypass string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer k.Close()
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return "", ""
	}
	server, _, _ = k.GetStringValue("ProxyServer")
	bypass, _, _ = k.GetStringValue("ProxyOverride")
	return server, bypass
}

func openFile(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), p, nil, nil, windows.SW_SHOWNORMAL)
}

// showFile opens the folder with the file selected.
func showFile(path string) error {
	cmd := exec.Command("explorer.exe")
	// Explorer wants the quotes around the path only. A file name can't contain any.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd.Start()
}

var shFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// recycle moves a file to the Recycle Bin. On a drive without one, Windows asks first.
func recycle(path string) error {
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // the list of files ends with an empty name
	op := struct {
		hwnd      uintptr
		function  uint32
		from, to  *uint16
		flags     uint16
		aborted   int32
		mappings  uintptr
		progTitle *uint16
	}{function: 3 /* FO_DELETE */, from: &from[0],
		flags: 0x0040 | 0x0010 | 0x0004 | 0x0400 | 0x4000} // undo, no confirmation, silent, no error window, but warn if it would be gone for good
	r, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if _, err := os.Stat(path); err == nil || r != 0 {
		return errors.New("Windows couldn't delete the file. It may be open in another program.")
	}
	return nil
}

// lockFile marks a folder as in use, until the file is closed or the program ends in any way.
func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
