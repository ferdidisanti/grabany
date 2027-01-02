package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func runUninstall() {
	home := homeDir()
	fmt.Printf(`GrabAny uninstaller
===================

This removes GrabAny and everything it downloaded to work (yt-dlp, gallery-dl, Deno, FFmpeg),
including this whole folder:

  %s

The videos and images you saved are kept.

Press Enter to uninstall, or close this window to cancel.`, home)
	if _, err := stdin.ReadString('\n'); err != nil {
		return // no answer isn't a yes
	}

	err := uninstall(home)
	if err == nil {
		fmt.Print(`
GrabAny is uninstalled.

One thing only you can do: open  chrome://extensions  in your browser and
click Remove on GrabAny.
`)
	}
	finish(err)
}

func uninstall(home string) error {
	// Never delete a folder that isn't clearly GrabAny's own.
	if !filepath.IsAbs(home) || !strings.EqualFold(filepath.Base(home), "GrabAny") {
		return errors.New("unexpected install folder: " + home)
	}
	unregisterHost()
	stopProcesses(home)

	os.Chdir(os.TempDir()) // the current folder can't be deleted
	if err := stepOutOf(home); err != nil {
		return fmt.Errorf("moving the uninstaller out of the way: %w", err)
	}
	// Files can stay locked for a moment after their program stops.
	var err error
	for range 10 {
		if err = os.RemoveAll(home); err == nil {
			unregisterApp()
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("some files are still in use. Close your browser and try again (%w)", err)
}

// stepOutOf moves this program to the temp folder if it runs from home. Windows
// won't delete a running program, but does let it be moved.
func stepOutOf(home string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(home, exe); err != nil || strings.HasPrefix(rel, "..") {
		return nil // running from somewhere else, such as the unzipped folder
	}
	moved := filepath.Join(os.TempDir(), fmt.Sprintf("grabany-uninstall-%d.exe", os.Getpid()))
	if err := os.Rename(exe, moved); err != nil {
		return err
	}
	return deleteAfterExit(moved)
}
