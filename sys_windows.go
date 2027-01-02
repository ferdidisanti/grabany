package main

import (
	"errors"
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

// cleanupScript deletes the .exe of the same name once it has closed, then itself.
// It gives up after about 15 minutes, as the window may stay open for a while.
const cleanupScript = `@echo off
set n=0
:again
ping -n 2 127.0.0.1 >nul
del /f /q "%~dpn0.exe" 2>nul
set /a n+=1
if %n% lss 900 if exist "%~dpn0.exe" goto again
del "%~f0"
`

// deleteAfterExit removes the program at exe, which is still running.
func deleteAfterExit(exe string) error {
	script := strings.TrimSuffix(exe, ".exe") + ".cmd"
	if err := os.WriteFile(script, []byte(strings.ReplaceAll(cleanupScript, "\n", "\r\n")), 0o600); err != nil {
		return err
	}
	// Started by its bare name, so odd characters in the folder's path don't matter.
	cmd := exec.Command("cmd", "/d", "/c", filepath.Base(script))
	cmd.Dir = filepath.Dir(script)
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
	cmd := exec.Command(exe, arg)
	hideWindow(cmd)
	cmd.Start()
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
