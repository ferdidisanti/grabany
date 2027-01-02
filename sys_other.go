//go:build !windows

package main

// Just enough to run the browser tests on Linux; the app itself is for Windows.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func registerHost(string) error { return errors.New("only Windows is supported") }
func unregisterHost()           {}
func unregisterApp()            {}
func registeredHome() string    { return "" }
func stopProcesses(string)      {}

func registerApp(home, exe, version string) error { return nil }
func deleteAfterExit(string) error                { return nil }

func startDetached(arg string) {
	if exe, err := os.Executable(); err == nil && arg == "continue" {
		cmd := exec.Command(exe, arg)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Start()
	}
}

// The tests choose the folder.
func pickFolder() (string, error) { return os.Getenv("GRABANY_PICK"), nil }

func copyText(string)          {}
func downloadsDir() string     { return filepath.Join(homeDir(), "Downloads") }
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func killTree(p *os.Process) error {
	return syscall.Kill(-p.Pid, syscall.SIGKILL)
}

func systemProxy() (server, bypass string) { return "", "" }

// The tests look at this file to see what would have been opened.
func opened(how, path string) error {
	f, err := os.OpenFile(filepath.Join(homeDir(), "opened.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(how + " " + path + "\n")
	return err
}
func openFile(path string) error { return opened("open", path) }
func showFile(path string) error { return opened("show", path) }
func recycle(path string) error  { return os.Remove(path) }

func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
