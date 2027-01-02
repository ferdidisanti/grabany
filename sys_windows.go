package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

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
