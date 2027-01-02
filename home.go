package main

// The folder GrabAny lives in: the one it was unzipped to.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const uninstaller = "Uninstall GrabAny.exe"

// ownItems is everything GrabAny puts in its folder. Only these are ever removed,
// as people may keep other things there.
var ownItems = []string{"GrabAny.exe", "GrabAny.exe.old", "GrabAny.exe.*.old", uninstaller, "README.md",
	"host.json", "log.txt", "history.jsonl", "history.jsonl.new", "extension", "tools", "cache", "partial"}

var chosenHome string // set while installing or uninstalling

func homeDir() string {
	if d := os.Getenv("GRABANY_HOME"); d != "" {
		return d
	}
	if chosenHome != "" {
		return chosenHome
	}
	return exeDir()
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// oldHome is where versions before 0.7.0 were installed.
func oldHome() string {
	d, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		return ""
	}
	return filepath.Join(d, "GrabAny")
}

// isHome tells whether GrabAny is installed in dir, by the file browsers find it with.
func isHome(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	var m struct{ Name string }
	b, err := os.ReadFile(filepath.Join(dir, "host.json"))
	return err == nil && json.Unmarshal(b, &m) == nil && m.Name == hostName
}

func sameDir(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// installFolder picks where to install for a program that was started from dir.
func installFolder(dir string) (string, error) {
	if isHome(dir) {
		return dir, nil
	}
	if rel, err := filepath.Rel(os.TempDir(), dir); err == nil && filepath.IsLocal(rel) {
		return "", errors.New("GrabAny was started from inside the zip.\n" +
			"Right-click the zip, choose \"Extract All\", and run GrabAny.exe from the new folder")
	}
	if !holdsOthers(dir) {
		return dir, nil
	}
	// Loose in a folder with other things, such as Downloads: keep them apart.
	sub := filepath.Join(dir, "GrabAny")
	if !isHome(sub) && holdsOthers(sub) {
		return "", fmt.Errorf("there are other files in %s. Move GrabAny.exe to an empty folder and run it there", sub)
	}
	return sub, nil
}

// holdsOthers tells whether dir has anything that doesn't come from the zip.
func holdsOthers(dir string) bool {
	exe, _ := os.Executable()
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		switch strings.ToLower(f.Name()) {
		case "grabany.exe", strings.ToLower(uninstaller), "readme.md", "desktop.ini", strings.ToLower(filepath.Base(exe)):
			if !f.IsDir() {
				continue
			}
		}
		return true
	}
	return false
}

// moveHome takes along what was downloaded (and the Pixiv login), then removes the old installation.
func moveHome(from, to string) error {
	stopProcesses(from)
	for _, name := range []string{"tools", "cache", "history.jsonl"} {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue // already there from an earlier try
		}
		if os.Rename(src, dst) == nil {
			continue
		}
		var err error // another drive
		if st, e := os.Stat(src); e == nil && st.IsDir() {
			err = os.CopyFS(dst, os.DirFS(src))
		} else {
			err = copyFile(src, dst)
		}
		if err != nil {
			os.RemoveAll(dst)
			return err
		}
	}
	return removeApp(from, "")
}

// removeApp deletes GrabAny's own things from home, and home itself if nothing else is in it.
// The program at except is left alone.
func removeApp(home, except string) error {
	if !isHome(home) {
		return errors.New("GrabAny isn't installed in " + home)
	}
	var errs []error
	for _, item := range ownItems {
		if item == "host.json" {
			continue // last, so that it can be tried again
		}
		files := []string{filepath.Join(home, item)}
		if strings.Contains(item, "*") {
			files = nil
			if all, err := os.ReadDir(home); err == nil {
				for _, f := range all {
					if ok, _ := filepath.Match(item, f.Name()); ok {
						files = append(files, filepath.Join(home, f.Name()))
					}
				}
			}
		}
		for _, f := range files {
			if except == "" || !strings.EqualFold(f, except) {
				errs = append(errs, os.RemoveAll(f))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(home, "host.json")); err != nil {
		return err
	}
	os.Remove(home) // fails if something else is in it, as it should
	return nil
}
