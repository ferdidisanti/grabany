package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func put(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		text := "x"
		if filepath.Base(f) == "host.json" {
			text = `{"name":"` + hostName + `"}`
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func list(root string) string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, " ")
}

func TestInstallFolder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(root, "temp"))
	t.Setenv("TMP", filepath.Join(root, "temp")) // the same on Windows
	put(t, root, "clean/GrabAny.exe", "clean/Uninstall GrabAny.exe", "clean/README.md",
		"downloads/GrabAny.exe", "downloads/holiday.jpg",
		"tools-of-mine/GrabAny.exe", "tools-of-mine/tools/hammer",
		"again/GrabAny.exe", "again/host.json", "again/tools/a", "again/my.mp4",
		"taken/GrabAny.exe", "taken/a.txt", "taken/GrabAny/mine.txt",
		"temp/Temp1_GrabAny.zip/GrabAny.exe")
	for dir, want := range map[string]string{
		"clean": "clean", "downloads": "downloads/GrabAny", "tools-of-mine": "tools-of-mine/GrabAny",
		"again": "again", "taken": "", "temp/Temp1_GrabAny.zip": "",
	} {
		got, err := installFolder(filepath.Join(root, dir))
		if want != "" {
			want = filepath.Join(root, want)
		}
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: got %q, %v", dir, got, err)
		}
	}
}

func TestRemoveApp(t *testing.T) {
	root := t.TempDir()
	app := []string{"GrabAny.exe", "GrabAny.exe.123.old", "Uninstall GrabAny.exe", "README.md", "host.json", "log.txt",
		"extension/a.js", "tools/x/y.exe", "cache/c", "partial/p"}
	home := filepath.Join(root, "[a] b")
	put(t, home, app...)
	put(t, home, "my video.mp4", "sub/kept.jpg")
	if err := removeApp(home, filepath.Join(home, "GrabAny.exe")); err != nil || list(home) != "GrabAny.exe my video.mp4 sub/kept.jpg" {
		t.Error(err, list(home))
	}
	if removeApp(home, "") == nil {
		t.Error("removed from a folder that isn't GrabAny's")
	}
	home = filepath.Join(root, "b")
	put(t, home, app...)
	if err := removeApp(home, ""); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(home); err == nil {
		t.Error("the empty folder is still there")
	}
}

func TestMoveHome(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old"), filepath.Join(root, "new")
	put(t, from, "host.json", "GrabAny.exe", "tools/yt", "cache/login", "extension/a", "mine.mp4")
	put(t, to, "GrabAny.exe")
	if err := moveHome(from, to); err != nil || list(from) != "mine.mp4" || list(to) != "GrabAny.exe cache/login tools/yt" {
		t.Error(err, list(from), "|", list(to))
	}
}
