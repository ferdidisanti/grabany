// GrabAny: downloads the video, image or GIF you Ctrl+Alt+right-click in your browser.
//
// The same program is used three ways:
//   - double-clicked: installs itself (see install.go)
//   - started by the browser: receives clicks from the extension (see host.go)
//   - "uninstall": removes everything
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	hostName    = "com.grabany.host"
	extensionID = "bepkcfdapdmhfhnabcofhgkgmcmplhlg" // fixed by "key" in extension/manifest.json
)

func main() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	switch {
	case strings.HasPrefix(arg, "chrome-extension://"):
		if arg != "chrome-extension://"+extensionID+"/" {
			os.Exit(1)
		}
		runHost(os.Stdin, os.Stdout)
	case arg == "update":
		updateYtDlp()
	case arg == "uninstall":
		finish(uninstall())
	case arg == "" || arg == "install":
		finish(install())
	default:
		fmt.Println("Usage: GrabAny [install|uninstall]")
	}
}

func finish(err error) {
	if err != nil {
		fmt.Println("\nSomething went wrong:", err)
	}
	fmt.Print("\nPress Enter to close this window.")
	bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		os.Exit(1)
	}
}

// homeDir is where the app, extension and tools live.
func homeDir() string {
	if d := os.Getenv("GRABANY_HOME"); d != "" {
		return d
	}
	d, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "GrabAny")
}

func toolPath(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(homeDir(), "tools", name)
}
