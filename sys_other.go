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
func startDetached(string)      {}
func unregisterApp()            {}
func registeredHome() string    { return "" }
func stopProcesses(string)      {}

func registerApp(home, exe, version string) error { return nil }
func deleteAfterExit(string) error                { return nil }

// The tests choose the folder.
func pickFolder() (string, error) { return os.Getenv("GRABANY_PICK"), nil }

func copyText(string)          {}
func downloadsDir() string     { return filepath.Join(homeDir(), "Downloads") }
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func killTree(p *os.Process) error {
	return syscall.Kill(-p.Pid, syscall.SIGKILL)
}

func systemProxy() (server, bypass string) { return "", "" }
