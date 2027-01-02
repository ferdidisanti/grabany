// GrabAny: downloads the video, image or GIF you Ctrl+Alt+right-click in your browser.
//
// The same program is used three ways:
//   - double-clicked: installs itself (see install.go)
//   - started by the browser: receives clicks from the extension (see host.go)
//   - "uninstall", or renamed to "Uninstall ...exe": removes everything (see uninstall.go)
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
	if arg == "" && strings.HasPrefix(strings.ToLower(filepath.Base(os.Args[0])), "uninstall") {
		arg = "uninstall"
	}
	switch {
	case strings.HasPrefix(arg, "chrome-extension://"):
		if arg != "chrome-extension://"+extensionID+"/" {
			os.Exit(1)
		}
		runHost(os.Stdin, os.Stdout)
	case arg == "update":
		updateTools()
	case arg == "uninstall":
		runUninstall()
	case arg == "" || arg == "install":
		finish(install())
	default:
		fmt.Println("Usage: GrabAny [install|uninstall]")
	}
}

var stdin = bufio.NewReader(os.Stdin)

func finish(err error) {
	if err != nil {
		fmt.Println("\nSomething went wrong:", err)
	}
	fmt.Print("\nPress Enter to close this window.")
	stdin.ReadString('\n')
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
