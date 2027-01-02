package main

import (
	"errors"
	"fmt"
	"os"
	"time"
)

func runUninstall() {
	fmt.Print("GrabAny uninstaller\n===================\n\n")
	home := ""
	for _, d := range []string{os.Getenv("GRABANY_HOME"), exeDir(), registeredHome(), oldHome()} {
		if isHome(d) {
			home = d
			break
		}
	}
	if home == "" {
		finish(errors.New("GrabAny isn't installed, or its folder was moved. In that case, just delete the folder"))
		return
	}
	chosenHome = home
	fmt.Printf(`This removes GrabAny and everything it downloaded to work (yt-dlp, gallery-dl, Deno, FFmpeg) from

  %s

The videos and images you saved are kept, and so is anything else you put in that folder.

Press Enter to uninstall, or close this window to cancel.`, home)
	if _, err := stdin.ReadString('\n'); err != nil {
		return // no answer isn't a yes
	}

	err := uninstall(home)
	if err == nil {
		fmt.Print(`
GrabAny is uninstalled. Its folder goes away when you close this window, unless other files are in it.

One thing only you can do: open  chrome://extensions  in your browser and
click Remove on GrabAny.
`)
	}
	finish(err)
}

func uninstall(home string) error {
	unregisterHost()
	stopProcesses(home)
	os.Chdir(os.TempDir()) // the current folder can't be deleted

	// Windows won't delete a running program, so this one goes after it closes.
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !sameDir(exeDir(), home) {
		exe = ""
	}
	// Files can stay locked for a moment after their program stops.
	for range 10 {
		if err = removeApp(home, exe); err == nil {
			unregisterApp()
			if exe != "" {
				return deleteAfterExit(exe)
			}
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("some files are still in use. Close your browser and try again (%w)", err)
}
